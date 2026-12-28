//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type hookBindingIntegrationHarness struct {
	db       *globaldb.GlobalDB
	store    resources.Store[hookspkg.HookDecl]
	driver   resources.ReconcileDriver
	hooks    *hookspkg.Hooks
	notifier *hooksNotifier
	actor    resources.MutationActor
}

func TestHookBindingResourceReconcileFiresToolHookThroughSessionNotifier(t *testing.T) {
	t.Run(
		"Should dispatch workspace installations and development overrides exactly once in their profile",
		func(t *testing.T) {
			t.Parallel()
			h := newHookBindingIntegrationHarness(t, nil)
			ctx := t.Context()
			home := testHomePaths(t)
			profiles, err := profilepkg.NewManager(profilepkg.WithStore(h.db), profilepkg.WithHomePaths(home))
			if err != nil {
				t.Fatal(err)
			}
			alpha, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "alpha"})
			if err != nil {
				t.Fatal(err)
			}
			beta, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "beta"})
			if err != nil {
				t.Fatal(err)
			}
			workspaceRoot := t.TempDir()
			if _, err := h.db.DB().ExecContext(ctx, `INSERT INTO workspaces (id,root_dir,name,created_at,updated_at)
			VALUES ('ws-hooks',?,'Hook workspace','2026-09-14T00:00:00Z','2026-09-14T00:00:00Z')`, workspaceRoot); err != nil {
				t.Fatal(err)
			}
			resolver, err := workspacepkg.NewResolver(
				h.db,
				workspacepkg.WithHomePaths(home),
				workspacepkg.WithLogger(discardLogger()),
			)
			if err != nil {
				t.Fatal(err)
			}
			capture := filepath.Join(t.TempDir(), "hook-executions")
			writePackage := func(root, label string) string {
				t.Helper()
				manifest := fmt.Sprintf(`[extension]
name = "scoped-hook-kit"
version = "1.0.0"
min_compozy_version = "0.5.0"
[[resources.hooks]]
name = "record-call"
event = "tool.pre_call"
mode = "sync"
command = "/bin/sh"
args = ["-c", 'cat >/dev/null; printf "%%s\n" "$1" >> "$2"; printf "{}"', "hook", %q, %q]
`, label, capture)
				if label == "" {
					manifest, _, _ = strings.Cut(manifest, "[[resources.hooks]]")
				}
				writeAgentSkillIntegrationFile(t, filepath.Join(root, "extension.toml"), manifest)
				digest, err := extensionpkg.ComputeDirectoryChecksum(root)
				if err != nil {
					t.Fatal(err)
				}
				return digest
			}
			packageRoot := t.TempDir()
			digest := writePackage(packageRoot, "installed")
			manifest, err := extensionpkg.LoadManifest(packageRoot)
			if err != nil {
				t.Fatal(err)
			}
			registry := extensionpkg.NewRegistry(h.db.DB())
			workspaceScope := extensionpkg.InstallationScope{ProfileID: alpha.ID, WorkspaceID: "ws-hooks"}
			if err := registry.Install(
				manifest,
				packageRoot,
				digest,
				extensionpkg.WithInstallScope(workspaceScope),
			); err != nil {
				t.Fatal(err)
			}
			manager := extensionpkg.NewManager(
				registry,
				extensionpkg.WithHomePaths(home),
				extensionpkg.WithWorkspaceResolver(resolver),
			)
			if err := manager.Start(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := manager.Stop(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			codec, err := newHookBindingCodec()
			if err != nil {
				t.Fatal(err)
			}
			syncer := newHookBindingSourceSyncer(
				h.store,
				codec,
				h.actor,
				discardLogger(),
				func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
					ticket, err := h.driver.Trigger(ctx, kind, reason)
					if err != nil {
						return err
					}
					return h.driver.WaitForIdle(ctx, ticket)
				},
				completeHookDeclarations(
					extensionDeclarationProvider(func() extensionRuntime { return manager }, profiles),
				),
			)
			syncHooks := func(wantRecords int) {
				t.Helper()
				if err := syncer.Sync(ctx); err != nil {
					t.Fatal(err)
				}
				rows, err := h.store.List(ctx, h.actor, resources.ResourceFilter{})
				if err != nil || len(rows) != wantRecords {
					t.Fatalf("persisted hook bindings = %d, want %d: %v", len(rows), wantRecords, err)
				}
				for _, row := range rows {
					if row.Spec.PlacementProfileID() == "" {
						t.Fatal("hook binding lost its profile during persistence")
					}
				}
			}
			dispatch := func(runtime *hookspkg.Hooks, profileID, workspaceID, want string) {
				t.Helper()
				if err := os.WriteFile(capture, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				_, err := runtime.DispatchToolPreCall(ctx, hookspkg.ToolPreCallPayload{
					Event:       hookspkg.HookToolPreCall,
					Timestamp:   time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
					SessionID:   "session-hooks",
					ProfileID:   profileID,
					WorkspaceID: workspaceID,
					AgentName:   "default",
					ToolCallID:  "call-hooks", ToolID: "Read",
				})
				if err != nil {
					t.Fatal(err)
				}
				content, err := os.ReadFile(capture)
				if err != nil || string(content) != want {
					t.Fatalf("hook executions for %s/%s = %q, want %q: %v", profileID, workspaceID, content, want, err)
				}
			}
			syncHooks(1)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "installed\n")
			dispatch(h.hooks, beta.ID, "ws-hooks", "")
			dispatch(h.hooks, alpha.ID, "ws-foreign", "")
			if err := registry.AttachInstallation(ctx, manifest.Name, extensionpkg.InstallationScope{}); err != nil {
				t.Fatal(err)
			}
			if err := manager.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			syncHooks(4)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "installed\n")
			dispatch(h.hooks, beta.ID, "ws-hooks", "installed\n")
			dispatch(h.hooks, alpha.ID, "ws-foreign", "installed\n")
			origin := filepath.Join(workspaceRoot, "hook-development")
			staging := filepath.Join(origin, "dist", "staging")
			generation := writePackage(staging, "development")
			if err := os.Rename(staging, filepath.Join(origin, "dist", "gen-"+generation)); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.LinkDevelopmentFromOrigin(ctx, "ws-hooks", origin, generation); err != nil {
				t.Fatal(err)
			}
			syncHooks(6)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "development\n")
			dispatch(h.hooks, alpha.ID, "ws-foreign", "installed\n")
			if err := registry.SetEnabledForProfile(manifest.Name, beta.ID, false); err != nil {
				t.Fatal(err)
			}
			syncHooks(4)
			dispatch(h.hooks, beta.ID, "ws-hooks", "")
			rebuilt := newHookBindingIntegrationHarness(t, nil, h.db)
			if err := rebuilt.driver.RunBoot(ctx); err != nil {
				t.Fatal(err)
			}
			dispatch(rebuilt.hooks, alpha.ID, "ws-hooks", "development\n")
			dispatch(rebuilt.hooks, beta.ID, "ws-hooks", "")
			// A development package without hooks still replaces the inherited package.
			emptyGeneration := writePackage(staging, "")
			if err := os.Rename(staging, filepath.Join(origin, "dist", "gen-"+emptyGeneration)); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.ReloadExtension(
				ctx,
				extensionpkg.InstanceKey{Name: manifest.Name, WorkspaceID: "ws-hooks"},
				emptyGeneration,
			); err != nil {
				t.Fatal(err)
			}
			syncHooks(2)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "")
			dispatch(h.hooks, alpha.ID, "ws-foreign", "installed\n")
			if err := manager.UnlinkDevelopment(
				ctx,
				extensionpkg.InstanceKey{Name: manifest.Name, WorkspaceID: "ws-hooks"},
			); err != nil {
				t.Fatal(err)
			}
			syncHooks(3)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "installed\n")
			if err := registry.DetachInstallation(ctx, manifest.Name, workspaceScope); err != nil {
				t.Fatal(err)
			}
			if err := manager.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			syncHooks(2)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "installed\n")
			if err := registry.SetEnabledForProfile(manifest.Name, alpha.ID, false); err != nil {
				t.Fatal(err)
			}
			syncHooks(1)
			dispatch(h.hooks, alpha.ID, "ws-hooks", "")
		},
	)
}

// Invariant: a declared hook runs one time for each event of the profile and project that it names.
// Owner: daemon hook projection; canonical suite: resource-backed hook dispatch.
func TestConfigHooksRunForTheirProfileAndProject(t *testing.T) {
	t.Run("Should run config hooks once with and without a project", func(t *testing.T) {
		t.Parallel()

		h := newHookBindingIntegrationHarness(t, nil)
		ctx := t.Context()
		home := testHomePaths(t)
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(h.db), profilepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		alpha, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "alpha"})
		if err != nil {
			t.Fatal(err)
		}
		beta, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "beta"})
		if err != nil {
			t.Fatal(err)
		}
		const (
			plainProject = "ws_0000000000000001"
			namedProject = "ws_0000000000000002"
		)
		for _, id := range []string{plainProject, namedProject} {
			if err := h.db.InsertWorkspace(
				ctx,
				workspacepkg.Workspace{ID: id, Name: id, RootDir: t.TempDir()},
			); err != nil {
				t.Fatal(err)
			}
		}

		capture := filepath.Join(t.TempDir(), "hook-executions")
		declare := func(name, extra string) string {
			return fmt.Sprintf(`[[hooks.declarations]]
name = %[1]q
event = "tool.pre_call"
mode = "sync"
command = "/bin/sh"
args = ["-c", 'cat >/dev/null; printf "%%s\n" "$1" >> "$2"; printf "{}"', "hook", %[1]q, %[2]q]
%[3]s
`, name, capture, extra)
		}
		const pushHook = `[[hooks.declarations]]
name = "push"
event = "remote.push.sent"
command = "/bin/sh"
`
		writeAgentSkillIntegrationFile(t, home.ConfigFile, declare("everywhere", "")+
			declare("muted-by-alpha", "")+
			declare("named-project", "[hooks.declarations.matcher]\nworkspace_id = \""+namedProject+"\"\n")+
			pushHook)
		writeAgentSkillIntegrationFile(t, filepath.Join(home.ProfilesDir, "alpha", "config.toml"),
			declare("alpha-only", "")+declare("muted-by-alpha", "enabled = false\n"))

		state := &bootState{registry: h.db}
		resolver, err := workspacepkg.NewResolver(
			h.db,
			workspacepkg.WithHomePaths(home),
			workspacepkg.WithOperatorHomeDir(t.TempDir()),
			workspacepkg.WithLogger(discardLogger()),
			workspacepkg.WithProfileAvailabilityChecker(profiles),
			workspacepkg.WithProjectConsent(state.resolveProjectConsent),
			workspacepkg.WithConfigLoader(func(root string) (compozyconfig.Config, error) {
				return compozyconfig.LoadForHome(home, compozyconfig.WithWorkspaceRoot(root))
			}),
			workspacepkg.WithProfileConfigLoader(func(root, profile string) (compozyconfig.Config, error) {
				return compozyconfig.LoadForHome(
					home, compozyconfig.WithWorkspaceRoot(root), compozyconfig.WithProfile(profile),
				)
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		state.workspaceResolver = resolver
		plain, err := h.db.GetWorkspace(ctx, plainProject)
		if err != nil {
			t.Fatal(err)
		}
		writeAgentSkillIntegrationFile(t, filepath.Join(plain.RootDir, ".compozy", "config.toml"), pushHook)
		view, err := resolver.ResolveForProfile(ctx, plainProject, beta.Name)
		if err != nil {
			t.Fatal(err)
		}
		items := view.Config.ProjectDeclarations(view.RootDir)
		if len(items) != 1 || items[0].Name != "push" {
			t.Fatalf("project copy of global hook = %+v", items)
		}
		if err := state.ChangeProjectConsent(ctx, beta.ID, plainProject, items[0], false); err != nil {
			t.Fatal(err)
		}
		view, err = resolver.ResolveForProfile(ctx, plainProject, beta.Name)
		if err != nil {
			t.Fatal(err)
		}
		if approved := view.Config.ProjectDeclarations(
			view.RootDir,
		); len(approved) != 1 ||
			approved[0].State != "approved" {
			t.Fatalf("expected an approved project copy, got %+v", approved)
		}
		codec, err := newHookBindingCodec()
		if err != nil {
			t.Fatal(err)
		}
		if err := newHookBindingSourceSyncer(
			h.store,
			codec,
			h.actor,
			discardLogger(),
			nil,
			workspaceDeclarationProvider(nil, h.db, resolver, profiles, nil, discardLogger()),
		).Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.RunBoot(ctx); err != nil {
			t.Fatal(err)
		}

		for _, tc := range []struct {
			name, profileID, projectID, want string
		}{
			{"alpha without a project", alpha.ID, "", "alpha-only\neverywhere\n"},
			{"beta without a project", beta.ID, "", "everywhere\nmuted-by-alpha\n"},
			{"alpha in a project", alpha.ID, plainProject, "alpha-only\neverywhere\n"},
			{"beta in a project", beta.ID, plainProject, "everywhere\nmuted-by-alpha\n"},
			{"beta in the named project", beta.ID, namedProject, "everywhere\nmuted-by-alpha\nnamed-project\n"},
		} {
			if err := os.WriteFile(capture, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			payload := hookspkg.ToolPreCallPayload{
				Event:       hookspkg.HookToolPreCall,
				Timestamp:   time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC),
				SessionID:   "session-hooks",
				ProfileID:   tc.profileID,
				WorkspaceID: tc.projectID,
				AgentName:   "default",
				ToolCallID:  "call-hooks", ToolID: "Read",
			}
			if tc.projectID != "" {
				project, err := resolver.Resolve(ctx, tc.projectID)
				if err != nil {
					t.Fatal(err)
				}
				payload.Workspace = project.RootDir
			}
			if _, err := h.hooks.DispatchToolPreCall(ctx, payload); err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(capture)
			if err != nil || string(content) != tc.want {
				t.Fatalf("%s: executions = %q, want %q: %v", tc.name, content, tc.want, err)
			}
		}

		push, err := h.hooks.Catalog(hookspkg.CatalogFilter{Event: hookspkg.HookRemotePushSent})
		if err != nil || len(push) != 1 {
			t.Fatalf("hooks for one push event with an approved project copy = %d, want 1: %v", len(push), err)
		}
		inProject, err := h.hooks.Catalog(hookspkg.CatalogFilter{
			ProfileID: beta.ID, WorkspaceID: plainProject, Event: hookspkg.HookToolPreCall,
		})
		if err != nil || len(inProject) != 2 {
			t.Fatalf("catalog of beta in a project = %#v, want the two hooks that run there: %v", inProject, err)
		}
	})
}

func TestHookBindingResourceReconcileFiresPermissionHooksThroughSessionNotifier(t *testing.T) {
	requests := make(chan hookspkg.PermissionRequestPayload, 1)
	resolved := make(chan hookspkg.PermissionResolvedPayload, 1)
	denied := make(chan hookspkg.PermissionDeniedPayload, 1)

	h := newHookBindingIntegrationHarness(t, map[string]hookspkg.Executor{
		"perm-request": hookspkg.NewTypedNativeExecutor(
			func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.PermissionRequestPayload) (hookspkg.PermissionRequestPatch, error) {
				requests <- payload
				return hookspkg.PermissionRequestPatch{}, nil
			},
		),
		"perm-resolved": hookspkg.NewTypedNativeExecutor(
			func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.PermissionResolvedPayload) (hookspkg.PermissionResolvedPatch, error) {
				resolved <- payload
				return hookspkg.PermissionResolvedPatch{}, nil
			},
		),
		"perm-denied": hookspkg.NewTypedNativeExecutor(
			func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.PermissionDeniedPayload) (hookspkg.PermissionDeniedPatch, error) {
				denied <- payload
				return hookspkg.PermissionDeniedPatch{}, nil
			},
		),
	})

	h.putBinding(t, "perm-request", 0, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "perm-request",
		Event:        hookspkg.HookPermissionRequest,
		Source:       hookspkg.HookSourceNative,
		Mode:         hookspkg.HookModeSync,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			AgentName: "codex",
			ToolName:  "Read",
		},
	})
	h.putBinding(t, "perm-resolved", 0, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "perm-resolved",
		Event:        hookspkg.HookPermissionResolved,
		Source:       hookspkg.HookSourceNative,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			AgentName: "codex",
			ToolName:  "Read",
		},
	})
	h.putBinding(t, "perm-denied", 0, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "perm-denied",
		Event:        hookspkg.HookPermissionDenied,
		Source:       hookspkg.HookSourceNative,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			AgentName: "codex",
			ToolName:  "Read",
		},
	})
	if err := h.driver.RunBoot(testutil.Context(t)); err != nil {
		t.Fatalf("driver.RunBoot() error = %v", err)
	}

	sessionValue := integrationSession()
	h.notifier.OnAgentEventForSession(testutil.Context(t), sessionValue, (acp.AgentEvent{
		Type:      acp.EventTypePermission,
		SessionID: "acp-session-1",
		TurnID:    "turn-1",
		Action:    "session/request_permission",
		Resource:  "/tmp/secret.txt",
		Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "", "Read")),
	}).WithRequestID("perm-1"))
	h.notifier.OnAgentEventForSession(testutil.Context(t), sessionValue, (acp.AgentEvent{
		Type:      acp.EventTypePermission,
		SessionID: "acp-session-1",
		TurnID:    "turn-1",
		Action:    "session/request_permission",
		Resource:  "/tmp/secret.txt",
		Decision:  "allow",
		Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "allow", "Read")),
	}).WithRequestID("perm-1"))
	h.notifier.OnAgentEventForSession(testutil.Context(t), sessionValue, (acp.AgentEvent{
		Type:      acp.EventTypePermission,
		SessionID: "acp-session-1",
		TurnID:    "turn-1",
		Action:    "session/request_permission",
		Resource:  "/tmp/secret.txt",
		Decision:  "deny",
		Raw:       mustMarshalJSON(t, permissionEventRaw("perm-1", "deny", "Read")),
	}).WithRequestID("perm-1"))

	select {
	case payload := <-requests:
		if payload.SessionID != "sess-1" || payload.ToolCall.Kind != "Read" {
			t.Fatalf("permission.request payload = %#v, want sess-1 and Read tool", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for permission.request hook")
	}

	select {
	case payload := <-resolved:
		if payload.Decision != "allow" || payload.DecisionClass != "resolved" {
			t.Fatalf("permission.resolved payload = %#v, want allow/resolved", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for permission.resolved hook")
	}

	select {
	case payload := <-denied:
		if payload.Decision != "deny" || payload.DecisionClass != "denied" {
			t.Fatalf("permission.denied payload = %#v, want deny/denied", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for permission.denied hook")
	}
}

func TestHookBindingResourceReconcileFiresLoopExecutionHookThroughDaemonBridge(t *testing.T) {
	executionPayloads := make(chan hookspkg.LoopExecutionEnqueuedPayload, 1)
	h := newHookBindingIntegrationHarness(t, map[string]hookspkg.Executor{
		"loop-exec-hook": hookspkg.NewTypedNativeExecutor(
			func(
				_ context.Context,
				_ hookspkg.RegisteredHook,
				payload hookspkg.LoopExecutionEnqueuedPayload,
			) (hookspkg.LoopObservationPatch, error) {
				select {
				case executionPayloads <- payload:
				default:
				}
				return hookspkg.LoopObservationPatch{}, nil
			},
		),
	})

	h.putBinding(t, "loop-exec-hook", 0, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "loop-exec-hook",
		Event:        hookspkg.HookLoopExecutionEnqueued,
		Source:       hookspkg.HookSourceNative,
		Mode:         hookspkg.HookModeSync,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			WorkspaceID: "ws-1",
			Autonomy: &hookspkg.AutonomyMatcher{
				LoopRunID: "loop-run-1",
			},
		},
	})
	if err := h.driver.RunBoot(testutil.Context(t)); err != nil {
		t.Fatalf("driver.RunBoot() error = %v", err)
	}

	if _, err := h.notifier.DispatchLoopExecutionEnqueued(testutil.Context(t), hookspkg.LoopExecutionEnqueuedPayload{
		Event:       hookspkg.HookLoopExecutionEnqueued,
		Timestamp:   time.Date(2026, 4, 15, 11, 59, 0, 0, time.UTC),
		LoopRunID:   "other-loop-run",
		ExecutionID: "exec-other-loop",
		WorkspaceID: "ws-1",
	}); err != nil {
		t.Fatalf("DispatchLoopExecutionEnqueued(mismatched loop) error = %v", err)
	}
	select {
	case payload := <-executionPayloads:
		t.Fatalf("mismatched loop dispatched payload %#v", payload.LoopExecutionClaimContext)
	default:
	}

	if _, err := h.notifier.DispatchLoopExecutionEnqueued(testutil.Context(t), hookspkg.LoopExecutionEnqueuedPayload{
		Event:       hookspkg.HookLoopExecutionEnqueued,
		Timestamp:   time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC),
		LoopRunID:   "loop-run-1",
		ExecutionID: "exec-1",
		WorkspaceID: "ws-1",
	}); err != nil {
		t.Fatalf("DispatchLoopExecutionEnqueued() error = %v", err)
	}

	select {
	case payload := <-executionPayloads:
		if payload.ExecutionID != "exec-1" || payload.LoopRunID != "loop-run-1" || payload.WorkspaceID != "ws-1" {
			t.Fatalf(
				"loop execution payload = %#v, want execution and workspace metadata",
				payload.LoopExecutionClaimContext,
			)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for resource-backed loop.execution.enqueued hook")
	}
}

func TestHookBindingResourceReconcileFiresLoopTerminalHookThroughDaemonBridge(t *testing.T) {
	t.Parallel()

	t.Run("Should deliver async config Loop terminal payload through daemon bridge", func(t *testing.T) {
		t.Parallel()

		capturePath := filepath.Join(t.TempDir(), "loop-terminal-payload.json")
		h := newHookBindingIntegrationHarness(t, nil)

		h.putBinding(t, "loop-terminal-hook", 0, resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   "ws-1",
		}, hookspkg.HookDecl{
			Name:         "loop-terminal-hook",
			Event:        hookspkg.HookLoopTerminal,
			Source:       hookspkg.HookSourceConfig,
			Mode:         hookspkg.HookModeAsync,
			ExecutorKind: hookspkg.HookExecutorSubprocess,
			Command:      "/bin/sh",
			Args:         []string{"-c", `payload=$(cat); printf '%s' "$payload" > "$HOOK_CAPTURE"; printf '{}'`},
			Env:          map[string]string{"HOOK_CAPTURE": capturePath},
			Matcher: hookspkg.HookMatcher{
				WorkspaceID: "ws-1",
				Autonomy: &hookspkg.AutonomyMatcher{
					LoopRunID: "loop-run-1",
				},
			},
		})
		if err := h.driver.RunBoot(testutil.Context(t)); err != nil {
			t.Fatalf("driver.RunBoot() error = %v", err)
		}

		if _, err := h.notifier.DispatchLoopTerminal(testutil.Context(t), hookspkg.LoopTerminalPayload{
			Event:       hookspkg.HookLoopTerminal,
			Timestamp:   time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC),
			LoopRunID:   "loop-run-1",
			LoopName:    "delivery",
			WorkspaceID: "ws-1",
			Generation:  2,
			Status:      "blocked",
		}); err != nil {
			t.Fatalf("DispatchLoopTerminal() error = %v", err)
		}

		payload := waitForCapturedLoopTerminalPayload(t, capturePath)
		if payload.LoopRunID != "loop-run-1" ||
			payload.LoopName != "delivery" ||
			payload.WorkspaceID != "ws-1" ||
			payload.Generation != 2 ||
			payload.Status != "blocked" {
			t.Fatalf("loop terminal payload = %#v, want Loop terminal correlation fields", payload)
		}
	})
}

func TestHookBindingResourceReconcileFailurePreservesAppliedRuntimeState(t *testing.T) {
	toolPayloads := make(chan hookspkg.ToolPreCallPayload, 2)

	h := newHookBindingIntegrationHarness(t, map[string]hookspkg.Executor{
		"tool-stable": hookspkg.NewTypedNativeExecutor(
			func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.ToolPreCallPayload) (hookspkg.ToolCallPatch, error) {
				toolPayloads <- payload
				return hookspkg.ToolCallPatch{}, nil
			},
		),
	})

	record := h.putBinding(t, "tool-hook", 0, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "tool-stable",
		Event:        hookspkg.HookToolPreCall,
		Source:       hookspkg.HookSourceNative,
		Mode:         hookspkg.HookModeSync,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			AgentName: "codex",
			ToolID:    "Read",
		},
	})
	if record.Version <= 0 {
		t.Fatalf("record.Version = %d, want positive", record.Version)
	}
	if err := h.driver.RunBoot(testutil.Context(t)); err != nil {
		t.Fatalf("initial driver.RunBoot() error = %v", err)
	}
	h.notifier.OnAgentEventForSession(testutil.Context(t), integrationSession(), acp.AgentEvent{
		Type:       acp.EventTypeToolCall,
		SessionID:  "acp-session-1",
		TurnID:     "turn-1",
		ToolCallID: "tool-1",
		Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
	})
	select {
	case payload := <-toolPayloads:
		if payload.SessionID != "sess-1" || payload.WorkspaceID != "ws-1" || payload.ToolID != "Read" {
			t.Fatalf("initial payload = %#v, want session/workspace metadata and Read tool", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial stable hook dispatch")
	}

	updated := h.putBinding(t, "tool-hook", record.Version, resources.ResourceScope{
		Kind: resources.ResourceScopeKindWorkspace,
		ID:   "ws-1",
	}, hookspkg.HookDecl{
		Name:         "tool-missing",
		Event:        hookspkg.HookToolPreCall,
		Source:       hookspkg.HookSourceNative,
		Mode:         hookspkg.HookModeSync,
		ExecutorKind: hookspkg.HookExecutorNative,
		Matcher: hookspkg.HookMatcher{
			AgentName: "codex",
			ToolID:    "Read",
		},
	})
	if updated.Version <= record.Version {
		t.Fatalf("updated.Version = %d, want greater than %d", updated.Version, record.Version)
	}
	if err := h.driver.RunBoot(testutil.Context(t)); err == nil {
		t.Fatal("driver.RunBoot() error = nil, want missing executor failure")
	}

	h.notifier.OnAgentEventForSession(testutil.Context(t), integrationSession(), acp.AgentEvent{
		Type:       acp.EventTypeToolCall,
		SessionID:  "acp-session-1",
		TurnID:     "turn-1",
		ToolCallID: "tool-1",
		Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
	})
	select {
	case payload := <-toolPayloads:
		if payload.ToolID != "Read" || payload.SessionID != "sess-1" {
			t.Fatalf("post-failure payload = %#v, want stable hook payload", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for preserved stable hook after projector failure")
	}
}

// Invariant: a hook that an agent tool event runs writes its record through the open store of the
// session. Only a stopped session uses the sink that opens the stored database again.
// Owner: daemon notifier integration with a real session manager and session database.
func TestAgentToolHooksRecordInTheSessionStore(t *testing.T) {
	t.Run("Should use the sink only after the session stops", func(t *testing.T) {
		home := integrationHomePaths(t)
		workspace := newHarnessIntegrationWorkspace(
			t, home, testConfig(t, home), filepath.Join(home.HomeDir, "workspace"),
		)
		manager := newHarnessIntegrationManager(
			t,
			home,
			SessionManagerDeps{PromptAssembler: NewComposedAssembler()},
			workspace,
			newHarnessIntegrationDriver(),
		)
		sess, err := manager.Create(t.Context(), &session.CreateOpts{
			AgentName: workspace.Agents[0].Name, Workspace: workspace.ID,
		})
		if err != nil {
			t.Fatal(err)
		}

		sink := &recordingHookTelemetrySink{}
		hooks := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithTelemetrySink(sink),
			hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{{
				Name:         "tool-audit",
				Event:        hookspkg.HookToolPreCall,
				Mode:         hookspkg.HookModeSync,
				ExecutorKind: hookspkg.HookExecutorNative,
			}}),
			hookspkg.WithExecutorResolver(func(hookspkg.HookDecl) (hookspkg.Executor, error) {
				return hookspkg.NewTypedNativeExecutor(
					func(
						context.Context,
						hookspkg.RegisteredHook,
						hookspkg.ToolPreCallPayload,
					) (hookspkg.ToolCallPatch, error) {
						return hookspkg.ToolCallPatch{}, nil
					},
				), nil
			}),
		)
		t.Cleanup(hooks.Close)
		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatal(err)
		}
		notifier := newHooksNotifier(discardLogger(), nil)
		notifier.setRuntime(hooks, nil)
		toolCall := acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			TurnID:     "turn-1",
			ToolCallID: "tool-1",
			Raw:        mustMarshalJSON(t, toolEventRaw("tool_call", "", nil)),
		}

		notifier.OnAgentEventForSession(t.Context(), sess, toolCall)
		if got := sink.count(); got != 0 {
			t.Fatalf("sink writes for a live session = %d, want 0", got)
		}
		if err := manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		notifier.OnAgentEventForSession(t.Context(), sess, toolCall)
		if got := sink.count(); got != 1 {
			t.Fatalf("sink writes after the stop = %d, want 1", got)
		}

		db, err := sessiondb.OpenSessionDB(
			t.Context(),
			storepkg.SessionDBOwner{SessionID: sess.ID, WorkspaceID: sess.WorkspaceID},
			sess.DBPath(),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		runs, err := db.QueryHookRuns(t.Context(), storepkg.HookRunQuery{SessionID: sess.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) != 1 || runs[0].HookName != "tool-audit" {
			t.Fatalf("stored hook runs = %#v, want the run of the live session", runs)
		}
	})
}

func waitForCapturedLoopTerminalPayload(t *testing.T, capturePath string) hookspkg.LoopTerminalPayload {
	t.Helper()

	deadline := time.After(time.Second)
	for {
		data, err := os.ReadFile(capturePath)
		switch {
		case err == nil && len(data) > 0:
			var payload hookspkg.LoopTerminalPayload
			if err := json.Unmarshal(data, &payload); err != nil {
				t.Fatalf("json.Unmarshal(captured loop terminal payload) error = %v", err)
			}
			return payload
		case err != nil && !os.IsNotExist(err):
			t.Fatalf("os.ReadFile(%q) error = %v", capturePath, err)
		}

		select {
		case <-deadline:
			t.Fatal("timed out waiting for resource-backed loop.terminal hook")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func newHookBindingIntegrationHarness(
	t *testing.T,
	nativeExecutors map[string]hookspkg.Executor,
	existing ...*globaldb.GlobalDB,
) *hookBindingIntegrationHarness {
	t.Helper()

	var db *globaldb.GlobalDB
	if len(existing) > 0 {
		db = existing[0]
	} else {
		db = openDaemonTestGlobalDB(t)
	}
	kernel, err := resources.NewKernel(db.DB())
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}
	codec, err := newHookBindingCodec()
	if err != nil {
		t.Fatalf("newHookBindingCodec() error = %v", err)
	}
	store, err := newHookBindingStore(kernel, codec)
	if err != nil {
		t.Fatalf("newHookBindingStore() error = %v", err)
	}
	hooks := hookspkg.NewHooks(
		hookspkg.WithLogger(discardLogger()),
		hookspkg.WithExecutorResolver(daemonExecutorResolver(nativeExecutors)),
	)
	t.Cleanup(hooks.Close)

	registration, err := resources.NewTypedProjectorRegistration(codec, newHookBindingProjector(hooks))
	if err != nil {
		t.Fatalf("NewTypedProjectorRegistration() error = %v", err)
	}
	driver, err := resources.NewReconcileDriver(
		kernel,
		resources.MutationActor{
			Kind:     resources.MutationActorKindDaemon,
			ID:       "integration-control",
			Source:   resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "integration"},
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		},
		[]resources.ProjectorRegistration{registration},
		resources.WithReconcileLogger(discardLogger()),
	)
	if err != nil {
		t.Fatalf("resources.NewReconcileDriver() error = %v", err)
	}
	t.Cleanup(func() {
		if err := driver.Close(testutil.Context(t)); err != nil {
			t.Fatalf("driver.Close() error = %v", err)
		}
	})

	notifier := newHooksNotifier(discardLogger(), func() time.Time {
		return time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	})
	notifier.setRuntime(hooks, nil)

	return &hookBindingIntegrationHarness{
		db:       db,
		store:    store,
		driver:   driver,
		hooks:    hooks,
		notifier: notifier,
		actor: resources.MutationActor{
			Kind:     resources.MutationActorKindDaemon,
			ID:       "integration-writer",
			Source:   resources.ResourceSource{Kind: resources.ResourceSourceKind("daemon"), ID: "integration"},
			MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		},
	}
}

func (h *hookBindingIntegrationHarness) putBinding(
	t *testing.T,
	id string,
	expectedVersion int64,
	scope resources.ResourceScope,
	decl hookspkg.HookDecl,
) resources.Record[hookspkg.HookDecl] {
	t.Helper()

	spec, err := validateHookBindingSpec(testutil.Context(t), scope, decl)
	if err != nil {
		t.Fatalf("validateHookBindingSpec() error = %v", err)
	}
	record, err := h.store.Put(testutil.Context(t), h.actor, resources.Draft[hookspkg.HookDecl]{
		ID:              id,
		Scope:           scope,
		ExpectedVersion: expectedVersion,
		Spec:            spec,
	})
	if err != nil {
		t.Fatalf("store.Put(%q) error = %v", id, err)
	}
	return record
}

func integrationSession() *session.Session {
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	return &session.Session{
		ID:          "sess-1",
		Name:        "demo",
		AgentName:   "codex",
		WorkspaceID: "ws-1",
		Workspace:   "/tmp/ws-1",
		Type:        session.SessionTypeUser,
		State:       session.StateActive,
		CreatedAt:   now.Add(-time.Minute),
		UpdatedAt:   now,
	}
}

func TestProjectConsentUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should retry a failed revocation and remove only the revoked binding of a held project", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHookBindingIntegrationHarness(t, nil)
		ws := workspacepkg.Workspace{ID: "ws_0000000000000001", RootDir: t.TempDir(), Name: "held"}
		if err := h.db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(h.db, workspacepkg.WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{registry: h.db, workspaceResolver: resolver}
		view := workspacepkg.ResolvedWorkspace{Workspace: ws}
		path := filepath.Join(ws.RootDir, ".compozy", "config.toml")
		for _, name := range []string{"first", "second"} {
			view.Config.AddProjectHook(path, hookspkg.HookDecl{
				Name: name, Event: hookspkg.HookToolPreCall, Source: hookspkg.HookSourceConfig,
				Mode: hookspkg.HookModeSync, Command: "/bin/true",
			})
		}
		items := view.Config.ProjectDeclarations(ws.RootDir)
		if len(items) != 2 {
			t.Fatalf("declarations = %v", items)
		}
		view.Config.ApplyProjectApprovals(ws.RootDir, nil, items)
		decls, err := workspaceHookDeclarations(&view)
		if err != nil {
			t.Fatal(err)
		}
		lenses := hookProfileLenses{profiles: []extensionpkg.ProfileLens{{ID: storepkg.DefaultProfileID}, {ID: "team"}}}
		merged, err := lenses.merge([]profileHookDeclarations{
			{profileID: storepkg.DefaultProfileID, hooks: projectHookDeclarations{configured: decls}},
			{profileID: "team", hooks: projectHookDeclarations{configured: decls}},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		current := hookBindingDeclarations{decls: merged.configured}
		codec, err := newHookBindingCodec()
		if err != nil {
			t.Fatal(err)
		}
		state.hookBindings = newHookBindingSourceSyncer(h.store, codec, h.actor, discardLogger(),
			state.triggerHookReconcile, func(context.Context) (hookBindingDeclarations, error) { return current, nil })
		applyErr := errors.New("hook projection failed")
		state.resourceReconcile = &fakeResourceReconcileDriver{waitErr: applyErr}
		approve := func() error {
			return state.ChangeProjectConsent(ctx, storepkg.DefaultProfileID, ws.ID, items[0], false)
		}
		if err := approve(); !errors.Is(err, settingspkg.ErrProjectHookPublication) || !errors.Is(err, applyErr) {
			t.Fatalf("approve error = %v, want the publication warning and cause", err)
		}
		state.resourceReconcile = h.driver
		if err := approve(); err != nil {
			t.Fatal(err)
		}
		filter := hookspkg.CatalogFilter{
			ProfileID:   storepkg.DefaultProfileID,
			WorkspaceID: ws.ID,
			Event:       hookspkg.HookToolPreCall,
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("published hooks = %v, %v", entries, err)
		}
		current = hookBindingDeclarations{held: heldSources{heldProject(&ws, errors.New("invalid hook"))}}
		failure := errors.New("queue unavailable")
		state.resourceReconcile = &fakeResourceReconcileDriver{triggerErr: failure}
		revoke := func() error {
			return state.ChangeProjectConsent(ctx, storepkg.DefaultProfileID, ws.ID, items[0], true)
		}
		if err := revoke(); !errors.Is(err, failure) || !strings.Contains(err.Error(), "can still run") {
			t.Fatalf("revoke error = %v, want the projection warning and cause", err)
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("hooks before retry = %v, %v", entries, err)
		}
		state.resourceReconcile = h.driver
		if err := revoke(); err != nil {
			t.Fatal(err)
		}
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 1 || entries[0].Name != "second" {
			t.Fatalf("hooks immediately after retry = %v, %v", entries, err)
		}
		filter.ProfileID = "team"
		if entries, err := h.hooks.Catalog(filter); err != nil || len(entries) != 2 {
			t.Fatalf("revoke affected another profile: %v, %v", entries, err)
		}
	})
	t.Run("Should retain an offline upgrade and approve each profile only once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(db), profilepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		team, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "team"})
		if err != nil {
			t.Fatal(err)
		}
		ws := workspacepkg.Workspace{
			ID:      "ws_0000000000000001",
			Name:    "existing",
			RootDir: filepath.Join(t.TempDir(), "offline"),
		}
		if err := db.InsertWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "INSERT INTO project_declaration_backfills SELECT id, ? FROM profiles", ws.ID); err != nil {
			t.Fatal(err)
		}
		start := func() *bootState {
			t.Helper()
			state := &bootState{registry: db}
			r, err := workspacepkg.NewResolver(
				db,
				workspacepkg.WithHomePaths(home),
				workspacepkg.WithOperatorHomeDir(t.TempDir()),
				workspacepkg.WithProfileAvailabilityChecker(
					profiles,
				),
				workspacepkg.WithProjectConsent(state.resolveProjectConsent),
			)
			if err != nil {
				t.Fatal(err)
			}
			state.workspaceResolver = r
			return state
		}
		if _, err := start().workspaceResolver.Resolve(
			ctx,
			ws.ID,
		); !errors.Is(
			err,
			workspacepkg.ErrWorkspaceRootMissing,
		) {
			t.Fatalf("offline resolution = %v, want ErrWorkspaceRootMissing", err)
		}
		for _, profile := range []string{storepkg.DefaultProfileID, team.ID} {
			if pending, err := db.PendingProjectBackfill(ctx, profile, ws.ID); err != nil || !pending {
				t.Fatalf("offline marker for %s = %v, %v", profile, pending, err)
			}
		}
		const hook = "[[hooks.declarations]]\nname = %q\nevent = 'session.post_create'\ncommand = %q\n"
		path := filepath.Join(ws.RootDir, ".compozy", "config.toml")
		writeAgentSkillIntegrationFile(t, path, fmt.Sprintf(hook, "shared", "first"))
		writeAgentSkillIntegrationFile(
			t,
			filepath.Join(ws.RootDir, ".compozy", "profiles", "team", "config.toml"),
			fmt.Sprintf(hook, "team-hook", "second"),
		)
		state := start()
		if resolved, err := state.workspaceResolver.Resolve(
			ctx,
			ws.ID,
		); err != nil ||
			len(resolved.Config.Hooks.Declarations) != 1 {
			t.Fatalf("default resolution = %v, %v", resolved.Config.Hooks.Declarations, err)
		}
		defaultView, err := state.workspaceResolver.Resolve(ctx, ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		fallback := defaultView.Config.WithoutProjectConsent(defaultView.Agents)
		if len(fallback.Hooks.Declarations) != 0 || len(defaultView.Config.Hooks.Declarations) != 1 {
			t.Fatal("fallback reused a different profile grant or changed its snapshot")
		}
		if pending, err := db.PendingProjectBackfill(ctx, team.ID, ws.ID); err != nil || !pending {
			t.Fatalf("default consumed team marker = %v, %v", pending, err)
		}
		teamView, err := state.workspaceResolver.ResolveForProfile(ctx, ws.ID, team.Name)
		if err != nil || len(teamView.Config.Hooks.Declarations) != 2 {
			t.Fatalf("team resolution = %v, %v", teamView.Config.Hooks.Declarations, err)
		}
		if pending, err := db.PendingProjectBackfill(ctx, team.ID, ws.ID); err != nil || pending {
			t.Fatalf("remaining team marker = %v, %v", pending, err)
		}
		if err := db.DeleteProjectApproval(
			ctx,
			team.ID,
			ws.ID,
			storepkg.ProjectApproval{Kind: "hook", Source: ".compozy/config.toml", Name: "shared"},
		); err != nil {
			t.Fatal(err)
		}
		state = start()
		teamView, err = state.workspaceResolver.ResolveForProfile(ctx, ws.ID, team.Name)
		if err != nil || len(teamView.Config.Hooks.Declarations) != 1 ||
			teamView.Config.Hooks.Declarations[0].Name != "team-hook" {
			t.Fatalf("team revoke = %v, %v", teamView.Config.Hooks.Declarations, err)
		}
		if resolved, err := state.workspaceResolver.Resolve(
			ctx,
			ws.ID,
		); err != nil ||
			len(resolved.Config.Hooks.Declarations) != 1 {
			t.Fatalf("team revoke affected default: %v, %v", resolved.Config.Hooks.Declarations, err)
		}
		writeAgentSkillIntegrationFile(t, path, fmt.Sprintf(hook, "shared", "changed"))
		state = start()
		resolved, err := state.workspaceResolver.Resolve(ctx, ws.ID)
		if err != nil || len(resolved.Config.Hooks.Declarations) != 0 ||
			len(resolved.Config.WaitingProjectHooks()) != 1 {
			t.Fatalf("edited hook after restart = %v, %v", resolved.Config.Hooks.Declarations, err)
		}
		catalog := projectHookCatalog{state: state}
		filter := hookspkg.CatalogFilter{WorkspaceID: ws.ID, Event: hookspkg.HookSessionPostCreate}
		entries, err := catalog.CatalogForWorkspace(ctx, filter)
		if err != nil || len(entries) != 1 || entries[0].ApprovalState != "waiting" || entries[0].Name != "shared" {
			t.Fatalf("waiting catalog = %v, %v", entries, err)
		}
		filter.Event = hookspkg.HookToolPreCall
		if filtered, err := catalog.CatalogForWorkspace(ctx, filter); err != nil || len(filtered) != 0 {
			t.Fatalf("filtered catalog = %v, %v", filtered, err)
		}
	})
}
