//go:build integration

package extensionpkg

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func withHostAPIHooks(hooks *hookspkg.Hooks) hostAPITestEnvOption {
	return func(cfg *hostAPITestEnvConfig) {
		cfg.hooks = hooks
	}
}

func (d *hostAPIFakeDriver) promptCalls() []acp.PromptRequest {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]acp.PromptRequest(nil), d.promptLog...)
}

func TestHostAPIIntegrationSessionLifecycleThroughHostAPI(t *testing.T) {
	t.Run("Should project the prompt-selected runtime through session status", func(t *testing.T) {
		env := newHostAPITestEnv(t)
		env.grant(
			"ext-integration",
			[]string{"sessions/create", "sessions/prompt", "sessions/status", "sessions/events"},
			[]string{"session.write", "session.read"},
		)

		createResult, err := env.call(t, "ext-integration", "sessions/create", map[string]string{
			"agent":     "coder",
			"workspace": env.workspaceID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/create) error = %v", err)
		}

		var created hostAPISessionCreateResult
		decodeResult(t, createResult, &created)
		if created.SessionID == "" {
			t.Fatal("sessions/create session_id = empty, want non-empty")
		}
		prompt, err := env.submitPromptWithRuntime(
			t,
			"ext-integration",
			created.SessionID,
			"integration prompt",
			&apicontract.PromptRuntimeSelectionPayload{Provider: "fake-alt"},
		)
		if err != nil {
			t.Fatalf("submitPrompt() error = %v", err)
		}
		if prompt.TurnID == "" {
			t.Fatal("sessions/prompt turn_id = empty, want non-empty")
		}

		statusResult, err := env.call(t, "ext-integration", "sessions/status", map[string]string{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/status) error = %v", err)
		}

		var status hostAPISessionStatus
		decodeResult(t, statusResult, &status)
		if status.State == "" {
			t.Fatal("sessions/status state = empty, want non-empty")
		}
		if status.Runtime.Effective == nil || status.Runtime.Effective.Provider != "fake-alt" {
			t.Fatalf(
				"sessions/status runtime = %#v effective = %#v, want effective fake-alt provider",
				status.Runtime,
				status.Runtime.Effective,
			)
		}

		eventsResult, err := env.call(t, "ext-integration", "sessions/events", map[string]any{
			"workspace_id": env.workspaceID,
			"session_id":   created.SessionID,
			"turn_id":      prompt.TurnID,
			"limit":        10,
		})
		if err != nil {
			t.Fatalf("Handle(sessions/events) error = %v", err)
		}

		var events []hostAPISessionEvent
		decodeResult(t, eventsResult, &events)
		if len(events) == 0 {
			t.Fatal("sessions/events len = 0, want prompt events")
		}
	})
}

func TestHostAPIIntegrationSecondResourceSessionInvalidatesOlderNonce(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/snapshot"},
		[]string{"resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	firstNonce := "nonce-first"
	env.activateResourceSession(t, "ext-resources", firstNonce)
	if _, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	secondNonce := "nonce-second"
	env.activateResourceSession(t, "ext-resources", secondNonce)

	if _, err := env.callResource(t, "ext-resources", secondNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace v2", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	_, err := env.callResource(t, "ext-resources", firstNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "stale workspace search", "extension"),
			},
		},
	})
	assertRPCErrorCode(t, err, 409)
}

func TestHostAPIIntegrationResourceSnapshotReplacesToolSetAndRemovesStaleTools(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grantWithResources(
		t,
		"ext-resources",
		[]string{"resources/list", "resources/snapshot"},
		[]string{"resources.read", "resources.write"},
		[]string{"tools"},
		resources.ResourceScopeKindWorkspace,
	)

	sessionNonce := "nonce-replace"
	env.activateResourceSession(t, "ext-resources", sessionNonce)

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 1,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "grep",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("grep", "search workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("first Handle(resources/snapshot) error = %v", err)
	}

	if _, err := env.callResource(t, "ext-resources", sessionNonce, "resources/snapshot", map[string]any{
		"source_version": 2,
		"records": []map[string]any{
			{
				"kind":  "tool",
				"id":    "lookup",
				"scope": map[string]any{"kind": "workspace", "id": env.workspaceID},
				"spec":  hostAPITestToolSpec("lookup", "lookup workspace", "extension"),
			},
		},
	}); err != nil {
		t.Fatalf("second Handle(resources/snapshot) error = %v", err)
	}

	listResult, err := env.callResource(t, "ext-resources", sessionNonce, "resources/list", map[string]any{
		"kind": "tool",
	})
	if err != nil {
		t.Fatalf("Handle(resources/list) error = %v", err)
	}

	var listed []hostAPIResourceRecord
	decodeResult(t, listResult, &listed)
	if got, want := len(listed), 1; got != want {
		t.Fatalf("len(resources/list) = %d, want %d", got, want)
	}
	if got, want := listed[0].ID, "lookup"; got != want {
		t.Fatalf("resources/list[0].ID = %q, want %q", got, want)
	}
}

func decodeIntegrationResult(result any, target any) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("json.Marshal(result): %w", err)
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		return fmt.Errorf("json.Unmarshal(result): %w", err)
	}
	return nil
}

func TestHostAPIIntegrationUnauthorizedExtensionIsDeniedForEveryMethod(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant("ext-denied", nil, nil)

	session := env.createSession(t)
	tests := []struct {
		method string
		params any
	}{
		{method: "sessions/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "sessions/create", params: map[string]any{"agent": "coder", "workspace": env.workspaceID}},
		{
			method: "sessions/prompt",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "message": "hello"},
		},
		{method: "sessions/stop", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{method: "sessions/status", params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID}},
		{
			method: "sessions/events",
			params: map[string]any{"workspace_id": env.workspaceID, "session_id": session.ID, "limit": 1},
		},
		{method: "observe/health", params: nil},
		{method: "logs/list", params: map[string]any{"session_id": session.ID, "limit": 1}},
		{method: "skills/list", params: map[string]any{"workspace": env.workspaceID}},
		{method: "automation/jobs", params: map[string]any{"scope": "workspace", "workspace_id": env.workspaceID}},
		{method: "automation/jobs/create", params: map[string]any{
			"name":         "integration-job",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
			"agent_name":   "coder",
			"prompt":       "run integration job",
			"schedule": map[string]any{
				"mode":     "every",
				"interval": "5m",
			},
		}},
		{method: "automation/triggers/fire", params: map[string]any{
			"event":        "ext.github.push",
			"scope":        "workspace",
			"workspace_id": env.workspaceID,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			_, err := env.call(t, "ext-denied", tt.method, tt.params)
			assertCapabilityDenied(t, err, tt.method)
		})
	}
}

func TestHostAPIIntegrationAutomationTriggerFireDispatchesThroughTriggerEngine(t *testing.T) {
	env := newHostAPITestEnv(t)
	env.grant(
		"ext-automation",
		[]string{"automation/triggers/create", "automation/triggers/fire"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/triggers/create", map[string]any{
		"name":         "review-push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"event":        "ext.github.push",
		"prompt":       `Review push to {{ index .Data "repo" }} by {{ index .Data "author" }}`,
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/create) error = %v", err)
	}

	var trigger automationpkg.Trigger
	decodeResult(t, createResult, &trigger)
	if trigger.ID == "" {
		t.Fatal("automation/triggers/create id = empty, want non-empty")
	}

	fireResult, err := env.call(t, "ext-automation", "automation/triggers/fire", map[string]any{
		"event":        "ext.github.push",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"payload": map[string]any{
			"repo":   "acme/api",
			"author": "dev@acme.com",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/triggers/fire) error = %v", err)
	}

	var result automationpkg.TriggerResult
	decodeResult(t, fireResult, &result)
	if result.Matched != 1 {
		t.Fatalf("automation/triggers/fire matched = %d, want 1", result.Matched)
	}
	if len(result.Runs) != 1 {
		t.Fatalf("automation/triggers/fire runs = %d, want 1", len(result.Runs))
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want trigger dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Review push to acme/api by dev@acme.com"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}

func TestHostAPIIntegrationAutomationPreFireHookMutatesPrompt(t *testing.T) {
	hooks := hookspkg.NewHooks(
		hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{{
			Name:         "mutate-automation-prompt",
			Event:        hookspkg.HookAutomationJobPreFire,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}}),
		hookspkg.WithExecutorResolver(func(decl hookspkg.HookDecl) (hookspkg.Executor, error) {
			return hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.AutomationJobPreFirePayload) (hookspkg.AutomationFirePatch, error) {
					return hookspkg.AutomationFirePatch{Prompt: new(payload.Prompt + " with hook mutation")}, nil
				},
			), nil
		}),
	)
	if err := hooks.Rebuild(t.Context()); err != nil {
		t.Fatalf("hooks.Rebuild() error = %v", err)
	}
	t.Cleanup(hooks.Close)

	env := newHostAPITestEnv(t, withHostAPIHooks(hooks))
	env.grant(
		"ext-automation",
		[]string{"automation/jobs/create", "automation/jobs/trigger"},
		[]string{"automation.write"},
	)

	createResult, err := env.call(t, "ext-automation", "automation/jobs/create", map[string]any{
		"name":         "hooked-job",
		"scope":        "workspace",
		"workspace_id": env.workspaceID,
		"agent_name":   "coder",
		"prompt":       "Original prompt",
		"schedule": map[string]any{
			"mode":     "every",
			"interval": "5m",
		},
	})
	if err != nil {
		t.Fatalf("Handle(automation/jobs/create) error = %v", err)
	}

	var created automationpkg.Job
	decodeResult(t, createResult, &created)

	if _, err := env.call(
		t,
		"ext-automation",
		"automation/jobs/trigger",
		map[string]any{"id": created.ID},
	); err != nil {
		t.Fatalf("Handle(automation/jobs/trigger) error = %v", err)
	}

	prompts := env.driver.promptCalls()
	if len(prompts) == 0 {
		t.Fatal("driver prompt calls = 0, want job dispatch prompt")
	}
	if got, want := prompts[len(prompts)-1].Message, "Original prompt with hook mutation"; got != want {
		t.Fatalf("last prompt message = %q, want %q", got, want)
	}
}
