//go:build integration

package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestExtensionToolProviderSubprocessIntegration(t *testing.T) {
	t.Run("Should reconcile a tool batch with one live subprocess request", func(t *testing.T) {
		env, fixture, _, manager := startExtensionToolSubprocess(t, "ext-batch-rpc", "tool_provider", true)
		const toolCount = 32
		addExtensionToolFixtureTools(t, &fixture, toolCount)
		runtime := &countedExtensionToolRuntime{Manager: manager}
		provider, err := NewExtensionToolProvider(env.registry, func() ExtensionToolRuntime { return runtime })
		if err != nil {
			t.Fatalf("NewExtensionToolProvider() error = %v", err)
		}
		scope := toolspkg.Scope{SessionID: "batch-session"}
		descriptors, err := provider.List(t.Context(), scope)
		if err != nil || len(descriptors) != toolCount {
			t.Fatalf("List() = %d descriptors, %v, want %d", len(descriptors), err, toolCount)
		}
		ids := make([]toolspkg.ToolID, 0, len(descriptors))
		individual := make(map[toolspkg.ToolID]toolspkg.Availability, len(descriptors))
		for _, descriptor := range descriptors {
			ids = append(ids, descriptor.ID)
			handle, found, resolveErr := provider.Resolve(t.Context(), scope, descriptor.ID)
			if resolveErr != nil || !found {
				t.Fatalf("Resolve(%q) = %t, %v, want handle", descriptor.ID, found, resolveErr)
			}
			individual[descriptor.ID] = handle.Availability(t.Context(), scope)
		}
		if runtime.provideCalls != toolCount || runtime.getCalls != toolCount {
			t.Fatalf("individual runtime calls = %d provide, %d state, want %d each",
				runtime.provideCalls, runtime.getCalls, toolCount)
		}
		runtime.provideCalls, runtime.getCalls = 0, 0
		var batch toolspkg.ProjectionAvailabilityProvider = provider
		if got := batch.ProjectionAvailability(t.Context(), scope, ids); !reflect.DeepEqual(got, individual) {
			t.Fatalf("batch availability = %#v, want individual availability %#v", got, individual)
		}
		if runtime.provideCalls != 1 || runtime.getCalls != 1 {
			t.Fatalf("batch runtime calls = %d provide, %d state, want 1 each", runtime.provideCalls, runtime.getCalls)
		}
		registry := newExtensionToolRegistry(t, env.registry, runtime, extensionToolPolicyAllowAll())
		runtime.provideCalls, runtime.getCalls = 0, 0
		views, err := registry.SessionProjection(t.Context(), scope)
		if err != nil || len(views) != 1 || !views[0].Availability.Executable {
			t.Fatalf("SessionProjection() = %#v, %v, want one executable tool", views, err)
		}
		if runtime.provideCalls != 1 || runtime.getCalls != 1 {
			t.Fatalf("projection runtime calls = %d provide, %d state, want 1 each",
				runtime.provideCalls, runtime.getCalls)
		}
		if runtime.cloneCalls != 0 {
			t.Fatalf("tool availability copied the whole extension %d times, want none", runtime.cloneCalls)
		}
		t.Log("fixture: 32 manifest tools, 1 valid runtime descriptor and 31 missing runtime descriptors")
		t.Logf("live subprocess projection: %d -> %d provide_tools RPCs and %d -> %d state snapshots",
			toolCount, runtime.provideCalls, toolCount, runtime.getCalls)
	})

	t.Run("Should dispatch a read-only tool through a real subprocess", func(t *testing.T) {
		env, fixture, descriptor, manager := startExtensionToolSubprocess(t, "ext-tool", "tool_provider", true)
		registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())

		result, err := registry.Call(testutil.Context(t), toolspkg.Scope{SessionID: "session-1"}, toolspkg.CallRequest{
			ToolID: descriptor.Tool.ID,
			Input:  json.RawMessage(`{"query":"alpha"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call() error = %v", err)
		}
		if len(result.Content) != 1 || result.Content[0].Type != "text" {
			t.Fatalf("Result.Content = %#v, want text content", result.Content)
		}
		if _, err := manager.Get(fixture.manifest.Name); err != nil {
			t.Fatalf("Manager.Get(%q) error = %v", fixture.manifest.Name, err)
		}
	})

	testCases := []struct {
		name     string
		scenario string
		want     toolspkg.ReasonCode
	}{
		{
			name:     "Should surface subprocess schema mismatch availability",
			scenario: "tool_runtime_schema_mismatch",
			want:     toolspkg.ReasonRuntimeDescriptorMismatch,
		},
		{
			name:     "Should surface subprocess handler mismatch availability",
			scenario: "tool_runtime_handler_mismatch",
			want:     toolspkg.ReasonExtensionRuntimeMismatch,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env, _, descriptor, manager := startExtensionToolSubprocess(t, "ext-tool", tc.scenario, true)
			registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())

			view, err := registry.Get(testutil.Context(t), toolspkg.Scope{Operator: true}, descriptor.Tool.ID)
			if err != nil {
				t.Fatalf("Registry.Get() error = %v", err)
			}
			if !slices.Contains(view.Availability.ReasonCodes, tc.want) {
				t.Fatalf("Availability reasons = %#v, want %q", view.Availability.ReasonCodes, tc.want)
			}
		})
	}

	t.Run("Should surface subprocess handler errors through Registry.Call", func(t *testing.T) {
		env, _, descriptor, manager := startExtensionToolSubprocess(t, "ext-tool", "tool_call_error", true)
		registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())

		_, err := registry.Call(testutil.Context(t), toolspkg.Scope{SessionID: "session-1"}, toolspkg.CallRequest{
			ToolID: descriptor.Tool.ID,
			Input:  json.RawMessage(`{"query":"alpha"}`),
		})
		if !errors.Is(err, toolspkg.ErrToolBackendFailed) {
			t.Fatalf("Registry.Call() error = %v, want ErrToolBackendFailed", err)
		}
		if detail, ok := errors.AsType[*toolspkg.ToolError](err); !ok || detail.PublicMessage != "handler failed" {
			t.Fatalf("Registry.Call() lost the public reason: %#v", detail)
		}
	})

	t.Run("Should propagate cancellation to subprocess tool calls", func(t *testing.T) {
		env, _, descriptor, manager := startExtensionToolSubprocess(t, "ext-tool", "tool_call_slow", true)
		registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())
		ctx, cancel := context.WithTimeout(testutil.Context(t), 20*time.Millisecond)
		defer cancel()

		_, err := registry.Call(ctx, toolspkg.Scope{SessionID: "session-1"}, toolspkg.CallRequest{
			ToolID: descriptor.Tool.ID,
			Input:  json.RawMessage(`{"query":"alpha"}`),
		})
		if !errors.Is(err, toolspkg.ErrToolTimedOut) {
			t.Fatalf("Registry.Call() error = %v, want ErrToolTimedOut", err)
		}
	})
}

func TestExtensionToolProviderGoSDKSubprocessIntegration(t *testing.T) {
	binary := buildGoSDKToolProviderBinary(t)

	t.Run("Should dispatch a read-only Go SDK tool through Registry.Call", func(t *testing.T) {
		env, fixture, descriptor, manager := startCompiledGoSDKToolSubprocess(t, "go-sdk-tool", binary, true)
		registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())

		result, err := registry.Call(testutil.Context(t), toolspkg.Scope{SessionID: "session-1"}, toolspkg.CallRequest{
			ToolID: descriptor.Tool.ID,
			Input:  json.RawMessage(`{"query":"alpha"}`),
		})
		if err != nil {
			t.Fatalf("Registry.Call() error = %v", err)
		}
		if len(result.Content) != 1 || result.Content[0].Text != "go-sdk:alpha" {
			t.Fatalf("Result.Content = %#v, want go-sdk:alpha", result.Content)
		}
		if _, err := manager.Get(fixture.manifest.Name); err != nil {
			t.Fatalf("Manager.Get(%q) error = %v", fixture.manifest.Name, err)
		}
	})

	t.Run("Should stamp caller and subject for agent, operator, and automation scopes", func(t *testing.T) {
		env, _, descriptor, manager := startCompiledGoSDKToolSubprocess(t, "go-sdk-caller", binary, true)
		registry := newExtensionToolRegistry(t, env.registry, manager, extensionToolPolicyAllowAll())
		for _, tc := range []struct {
			name  string
			scope toolspkg.Scope
			want  string
		}{
			{"Should identify an agent session", toolspkg.Scope{SessionID: "agent-1"}, "agent_session:agent-1:"},
			{"Should identify an operator", toolspkg.Scope{Operator: true}, "human::"},
			{"Should preserve the operator's subject", toolspkg.Scope{Operator: true, SessionID: "subject-1"},
				"human::subject-1"},
			{"Should identify an automation", toolspkg.Scope{Automation: true, SessionID: "automation-1"},
				"automation::"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				result, err := registry.Call(t.Context(), tc.scope, toolspkg.CallRequest{
					ToolID: descriptor.Tool.ID, Input: json.RawMessage(`{"query":"caller"}`),
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Content) != 1 || result.Content[0].Text != tc.want {
					t.Fatalf("provider caller = %+v, want %q", result.Content, tc.want)
				}
			})
		}
	})

	t.Run("Should gate a mutating Go SDK tool on approval policy", func(t *testing.T) {
		env, _, descriptor, manager := startCompiledGoSDKToolSubprocess(t, "go-sdk-mutating", binary, false)
		registry := newExtensionToolRegistry(t, env.registry, manager, toolspkg.PolicyInputs{
			SystemPermissionMode: toolspkg.PermissionModeApproveReads,
			ExternalDefault:      toolspkg.ExternalDefaultEnabled,
			ApprovalAvailable:    true,
		})

		view, err := registry.Get(testutil.Context(t), toolspkg.Scope{Operator: true}, descriptor.Tool.ID)
		if err != nil {
			t.Fatalf("Registry.Get() error = %v", err)
		}
		if !view.Decision.ApprovalRequired {
			t.Fatalf("Decision.ApprovalRequired = false, want true")
		}
	})
}

type countedExtensionToolRuntime struct {
	*Manager
	provideCalls int
	getCalls     int
	cloneCalls   int
}

var _ extensionScopedToolRuntime = (*countedExtensionToolRuntime)(nil)

func (r *countedExtensionToolRuntime) GetForInstance(key InstanceKey) (*Extension, error) {
	r.cloneCalls++
	return r.Manager.GetForInstance(key)
}

func (r *countedExtensionToolRuntime) toolRuntimeState(key InstanceKey) (ExtensionToolRuntimeState, error) {
	r.getCalls++
	return r.Manager.toolRuntimeState(key)
}

func (r *countedExtensionToolRuntime) ProvideToolsForInstance(
	ctx context.Context,
	key InstanceKey,
) ([]toolspkg.ExtensionToolRuntimeDescriptor, error) {
	r.provideCalls++
	return r.Manager.ProvideToolsForInstance(ctx, key)
}

func startExtensionToolSubprocess(
	t *testing.T,
	name string,
	scenario string,
	readOnly bool,
) (registryTestEnv, managerFixture, ManifestToolDescriptor, *Manager) {
	t.Helper()

	env := newRegistryTestEnv(t)
	markerPath := filepath.Join(t.TempDir(), "tool-helper.log")
	fixture := createExtensionToolTestExtension(
		t,
		name,
		helperCommand(t),
		helperArgs(),
		helperEnv(scenario, markerPath),
		readOnly,
	)
	installManagerFixture(t, env.registry, fixture, SourceUser, true)
	manager := NewManager(
		env.registry,
		WithHealthCheckTimeout(20*time.Millisecond),
		WithSubprocessSignalGrace(15*time.Millisecond),
	)
	if err := manager.Start(testutil.Context(t)); err != nil {
		t.Fatalf("Manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Stop(testutil.Context(t)); err != nil {
			t.Fatalf("Manager.Stop() cleanup error = %v", err)
		}
	})
	waitForManagerCondition(t, time.Second, func() bool {
		extension, err := manager.Get(name)
		return err == nil && extension.Status.Active && extension.Status.Healthy
	})

	descriptors, err := ResolveManifestToolDescriptors(fixture.manifest)
	if err != nil {
		t.Fatalf("ResolveManifestToolDescriptors() error = %v", err)
	}
	if len(descriptors) != 1 {
		t.Fatalf("manifest tool descriptors = %d, want 1", len(descriptors))
	}
	return env, fixture, descriptors[0], manager
}

func startCompiledGoSDKToolSubprocess(
	t *testing.T,
	name string,
	command string,
	readOnly bool,
) (registryTestEnv, managerFixture, ManifestToolDescriptor, *Manager) {
	t.Helper()

	env := newRegistryTestEnv(t)
	fixture := createExtensionToolTestExtension(t, name, command, []string{name, fmt.Sprint(readOnly)}, nil, readOnly)
	installManagerFixture(t, env.registry, fixture, SourceUser, true)
	manager := NewManager(
		env.registry,
		WithHealthCheckTimeout(20*time.Millisecond),
		WithSubprocessSignalGrace(15*time.Millisecond),
	)
	if err := manager.Start(testutil.Context(t)); err != nil {
		t.Fatalf("Manager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Stop(testutil.Context(t)); err != nil {
			t.Fatalf("Manager.Stop() cleanup error = %v", err)
		}
	})
	waitForManagerCondition(t, time.Second, func() bool {
		extension, err := manager.Get(name)
		return err == nil && extension.Status.Active && extension.Status.Healthy
	})

	descriptors, err := ResolveManifestToolDescriptors(fixture.manifest)
	if err != nil {
		t.Fatalf("ResolveManifestToolDescriptors() error = %v", err)
	}
	if len(descriptors) != 1 {
		t.Fatalf("manifest tool descriptors = %d, want 1", len(descriptors))
	}
	return env, fixture, descriptors[0], manager
}

func buildGoSDKToolProviderBinary(t *testing.T) string {
	t.Helper()

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("filepath.Abs(repo root) error = %v", err)
	}
	dir := t.TempDir()
	writeFile(
		t,
		filepath.Join(dir, "go.mod"),
		"module example.com/go-sdk-tool-fixture\n\ngo 1.26.4\n\nrequire github.com/compozy/compozy/sdk/go v0.0.0\n",
	)
	writeFile(t, filepath.Join(dir, "main.go"), goSDKToolProviderSource())

	edit := exec.CommandContext(
		testutil.Context(t),
		"go",
		"mod",
		"edit",
		"-replace",
		"github.com/compozy/compozy/sdk/go="+filepath.Join(repoRoot, "sdk", "go"),
	)
	edit.Dir = dir
	if output, err := edit.CombinedOutput(); err != nil {
		t.Fatalf("go mod edit -replace error = %v\n%s", err, string(output))
	}

	binary := filepath.Join(dir, "extension-bin")
	build := exec.CommandContext(testutil.Context(t), "go", "build", "-o", binary, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build Go SDK extension error = %v\n%s", err, string(output))
	}
	return binary
}

func goSDKToolProviderSource() string {
	return fmt.Sprintf(`package main

import (
	"context"
	"fmt"
	"os"

	compozysdk "github.com/compozy/compozy/sdk/go"
)

type searchInput struct {
	Query string %[1]q
}

func main() {
	extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
		Name:    os.Args[1],
		Version: "0.1.0",
		Capabilities: compozysdk.CapabilitiesConfig{
			Provides: []string{"tool.provider"},
		},
	})
	if err := compozysdk.Tool[searchInput](
		extension,
		"search",
		compozysdk.ToolOptions{
			ReadOnly: os.Args[2] == "true",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"query"},
				"properties": map[string]any{
					"query": map[string]any{"type": "string"},
				},
			},
		},
		func(_ context.Context, req compozysdk.ToolRequest[searchInput]) (compozysdk.ToolResult, error) {
			if req.Input.Query == "caller" {
				return compozysdk.TextResult(req.Caller.Kind + ":" + req.Caller.SessionID + ":" + req.SubjectSessionID), nil
			}
			return compozysdk.TextResult("go-sdk:" + req.Input.Query), nil
		},
	); err != nil {
		fmt.Fprintf(os.Stderr, "register tool: %%v\n", err)
		os.Exit(1)
	}
	if err := extension.Run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "run extension: %%v\n", err)
		os.Exit(1)
	}
}
`, `json:"query"`)
}
