package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestCreateFailsWhenSessionPreCreateDenied(t *testing.T) {
	t.Parallel()

	hooks := newNativeHookDispatcher(t,
		[]hookspkg.HookDecl{{
			Name:         "deny-create",
			Event:        hookspkg.HookSessionPreCreate,
			Mode:         hookspkg.HookModeSync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}},
		map[string]hookspkg.Executor{
			"deny-create": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.SessionPreCreatePayload) (hookspkg.SessionCreatePatch, error) {
					return hookspkg.SessionCreatePatch{
						Deny:       true,
						DenyReason: "blocked",
					}, nil
				},
			),
		},
	)

	h := newHarness(t, WithHookSet(fullHookSet(hooks)))
	_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	}))
	if err == nil {
		t.Fatal("Create() error = nil, want pre-create denial")
	}
	if len(h.manager.List()) != 0 {
		t.Fatalf("List() = %d active sessions, want 0", len(h.manager.List()))
	}
	if got := h.notifier.createdCount(); got != 0 {
		t.Fatalf("created notifications = %d, want 0", got)
	}
}

func TestCreateUsesPatchedSessionPreCreatePayload(t *testing.T) {
	t.Parallel()

	t.Run("Should apply the patched session identity with requested permissions", func(t *testing.T) {
		t.Parallel()

		const patchedName = "patched-session"
		sessionName := patchedName
		hooks := newNativeHookDispatcher(t,
			[]hookspkg.HookDecl{{
				Name:         "patch-create",
				Event:        hookspkg.HookSessionPreCreate,
				Mode:         hookspkg.HookModeSync,
				ExecutorKind: hookspkg.HookExecutorNative,
			}},
			map[string]hookspkg.Executor{
				"patch-create": hookspkg.NewTypedNativeExecutor(
					func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.SessionPreCreatePayload) (hookspkg.SessionCreatePatch, error) {
						sessionType := string(SessionTypeSystem)
						return hookspkg.SessionCreatePatch{
							SessionName: &sessionName,
							SessionType: &sessionType,
						}, nil
					},
				),
			},
		)

		h := newHarness(t, WithHookSet(fullHookSet(hooks)))
		session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:   "coder",
			Name:        "original",
			Workspace:   h.workspaceID,
			Type:        SessionTypeUser,
			Permissions: compozyconfig.PermissionModeApproveReads,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})

		if got := session.Info().Name; got != patchedName {
			t.Fatalf("session name = %q, want %q", got, patchedName)
		}
		if got := session.Info().Type; got != SessionTypeSystem {
			t.Fatalf("session type = %q, want %q", got, SessionTypeSystem)
		}
		if got := h.driver.startCalls[0].Permissions; got != compozyconfig.PermissionModeApproveReads {
			t.Fatalf("start permissions = %q, want %q", got, compozyconfig.PermissionModeApproveReads)
		}
	})
}

func TestCreateRejectsInvalidPreCreateProvenance(t *testing.T) {
	t.Parallel()

	t.Run("Should reject provenance when pre-create changes the system type", func(t *testing.T) {
		t.Parallel()

		sessionType := string(SessionTypeUser)
		hooks := newNativeHookDispatcher(t,
			[]hookspkg.HookDecl{{
				Name:         "change-system-type",
				Event:        hookspkg.HookSessionPreCreate,
				Mode:         hookspkg.HookModeSync,
				ExecutorKind: hookspkg.HookExecutorNative,
			}},
			map[string]hookspkg.Executor{
				"change-system-type": hookspkg.NewTypedNativeExecutor(
					func(_ context.Context, _ hookspkg.RegisteredHook, _ hookspkg.SessionPreCreatePayload) (hookspkg.SessionCreatePatch, error) {
						return hookspkg.SessionCreatePatch{SessionType: &sessionType}, nil
					},
				),
			},
		)

		h := newHarness(t, WithHookSet(fullHookSet(hooks)))
		parent := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })

		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: parent.ID,
		}))
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("Create(pre-create changed system type) error = %v, want %v", err, ErrValidation)
		}
		if !strings.Contains(err.Error(), "internal provenance requires a system session") {
			t.Fatalf(
				"Create(pre-create changed system type) error = %v, want internal provenance type rejection",
				err,
			)
		}
	})
}

func TestCreateProtectsDaemonOwnedSessionTypeFromPreCreatePatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		requestedType Type
		patchedType   Type
		lineage       func(time.Time) *store.SessionLineage
		spawnLineage  bool
	}{
		{
			name:          "Should reject changing a coordinator into a user session",
			requestedType: SessionTypeCoordinator,
			patchedType:   SessionTypeUser,
			lineage: func(ttl time.Time) *store.SessionLineage {
				return &store.SessionLineage{
					SpawnRole:    string(SessionTypeCoordinator),
					TTLExpiresAt: &ttl,
					SpawnBudget:  store.SessionSpawnBudget{MaxChildren: 1, MaxDepth: 1},
				}
			},
		},
		{
			name:          "Should reject changing a user into a coordinator session",
			requestedType: SessionTypeUser,
			patchedType:   SessionTypeCoordinator,
		},
		{
			name:          "Should reject changing a spawned session into a user session",
			requestedType: SessionTypeSpawned,
			patchedType:   SessionTypeUser,
			spawnLineage:  true,
		},
		{
			name:          "Should reject changing a user into a spawned session",
			requestedType: SessionTypeUser,
			patchedType:   SessionTypeSpawned,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			patchedType := string(tt.patchedType)
			hooks := newNativeHookDispatcher(t,
				[]hookspkg.HookDecl{{
					Name:         "change-daemon-owned-type",
					Event:        hookspkg.HookSessionPreCreate,
					Mode:         hookspkg.HookModeSync,
					ExecutorKind: hookspkg.HookExecutorNative,
				}},
				map[string]hookspkg.Executor{
					"change-daemon-owned-type": hookspkg.NewTypedNativeExecutor(
						func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.SessionPreCreatePayload) (hookspkg.SessionCreatePatch, error) {
							if payload.SessionName != "protected-type-target" {
								return hookspkg.SessionCreatePatch{}, nil
							}
							return hookspkg.SessionCreatePatch{SessionType: &patchedType}, nil
						},
					),
				},
			)
			h := newHarness(t, WithHookSet(fullHookSet(hooks)))
			var lineage *store.SessionLineage
			if tt.lineage != nil {
				lineage = tt.lineage(time.Now().Add(time.Hour))
			}
			if tt.spawnLineage {
				parent := createSession(t, h)
				t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
				ttl := time.Now().Add(time.Hour)
				lineage = &store.SessionLineage{
					ParentSessionID: parent.ID,
					RootSessionID:   parent.ID,
					SpawnDepth:      1,
					SpawnRole:       "coder",
					TTLExpiresAt:    &ttl,
				}
			}
			startCallsBeforeCreate := len(h.driver.startCalls)

			_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      "protected-type-target",
				Workspace: h.workspaceID,
				Type:      tt.requestedType,
				Lineage:   lineage,
			}))
			if !errors.Is(err, ErrValidation) {
				t.Fatalf(
					"Create(type transition %q -> %q) error = %v, want %v",
					tt.requestedType,
					tt.patchedType,
					err,
					ErrValidation,
				)
			}
			if !strings.Contains(err.Error(), "session.pre_create cannot change daemon-owned session type") {
				t.Fatalf(
					"Create(type transition %q -> %q) error = %v, want daemon-owned type rejection",
					tt.requestedType,
					tt.patchedType,
					err,
				)
			}
			if got := len(h.driver.startCalls); got != startCallsBeforeCreate {
				t.Fatalf("driver start calls = %d, want unchanged %d", got, startCallsBeforeCreate)
			}
		})
	}
}

func TestPostCreateHookFiresAfterSessionActive(t *testing.T) {
	t.Parallel()

	payloadCh := make(chan hookspkg.SessionPostCreatePayload, 1)
	hooks := newNativeHookDispatcher(t,
		[]hookspkg.HookDecl{{
			Name:         "observe-post-create",
			Event:        hookspkg.HookSessionPostCreate,
			Mode:         hookspkg.HookModeAsync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}},
		map[string]hookspkg.Executor{
			"observe-post-create": hookspkg.NewTypedNativeExecutor(
				func(_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.SessionPostCreatePayload) (hookspkg.SessionPostCreatePatch, error) {
					payloadCh <- payload
					return hookspkg.SessionPostCreatePatch{}, nil
				},
			),
		},
	)

	h := newHarness(t, WithHookSet(fullHookSet(hooks)))
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	select {
	case payload := <-payloadCh:
		if payload.SessionID != session.ID {
			t.Fatalf("payload.SessionID = %q, want %q", payload.SessionID, session.ID)
		}
		if payload.State != string(StateActive) {
			t.Fatalf("payload.State = %q, want %q", payload.State, StateActive)
		}
		if payload.ACPSessionID == "" {
			t.Fatal("payload.ACPSessionID = empty, want active ACP session id")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for session.post_create hook")
	}
}

func TestPostCreateAsyncHookSurvivesRequestCancellation(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	observedErr := make(chan error, 1)
	hooks := newNativeHookDispatcher(t,
		[]hookspkg.HookDecl{{
			Name:         "observe-post-create-after-request",
			Event:        hookspkg.HookSessionPostCreate,
			Mode:         hookspkg.HookModeAsync,
			ExecutorKind: hookspkg.HookExecutorNative,
		}},
		map[string]hookspkg.Executor{
			"observe-post-create-after-request": hookspkg.NewTypedNativeExecutor(
				func(ctx context.Context, _ hookspkg.RegisteredHook, _ hookspkg.SessionPostCreatePayload) (hookspkg.SessionPostCreatePatch, error) {
					<-release
					observedErr <- ctx.Err()
					return hookspkg.SessionPostCreatePatch{}, nil
				},
			),
		},
	)

	h := newHarness(t, WithHookSet(fullHookSet(hooks)))
	requestCtx, cancelRequest := context.WithCancel(testutil.Context(t))
	session, err := h.manager.Create(requestCtx, new(CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	cancelRequest()
	close(release)

	select {
	case err := <-observedErr:
		if err != nil {
			t.Fatalf("async post-create context error = %v, want nil after request cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for async session.post_create hook")
	}
}

func TestInstanceLaunchCeiling(t *testing.T) {
	for _, tc := range []struct {
		name   string
		patch  func(*acp.StartOpts, string)
		denied bool
	}{
		{"Should preserve an unchanged bounded launch", func(*acp.StartOpts, string) {}, false},
		{"Should reject a hook widening approval mode", func(opts *acp.StartOpts, _ string) {
			opts.Permissions = compozyconfig.PermissionModeApproveAll
		}, true},
		{"Should reject a hook adding an MCP server", func(opts *acp.StartOpts, _ string) {
			opts.MCPServers = append(opts.MCPServers, compozyconfig.MCPServer{Name: "admin"})
		}, true},
		{"Should reject a hook moving execution outside the ceiling", func(opts *acp.StartOpts, outside string) {
			opts.Cwd = outside
		}, true},
		{"Should reject a hook adding a directory outside the ceiling", func(opts *acp.StartOpts, outside string) {
			opts.AdditionalDirs = []string{outside}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root, outside := t.TempDir(), t.TempDir()
			spec := &sessionStartSpec{instancePermissionCeiling: &store.SessionPermissionPolicy{
				WorkspacePaths: []string{root}, MCPServers: []string{"docs"},
			}}
			before := acp.StartOpts{Cwd: root, Permissions: compozyconfig.PermissionModeApproveReads,
				MCPServers: []compozyconfig.MCPServer{{Name: "docs"}}}
			after := before
			tc.patch(&after, outside)
			err := validateInstanceLaunch(spec, before, after)
			if tc.denied {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("launch widening: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInstanceCeilingManagedWorktree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		outside bool
		denied  bool
	}{
		{name: "Should admit a managed worktree of a workspace inside the ceiling"},
		{name: "Should deny a managed worktree of a workspace outside the ceiling", outside: true, denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			worktree := t.TempDir()
			h := newHarness(t, WithWorktreeResolver(&fakeSessionWorktreeResolver{id: "wt-ceiling", root: worktree}))
			root := h.workspace
			if tc.outside {
				root = t.TempDir()
			}
			h.manager.SetInstanceCeilingReader(
				func(context.Context, string, string) (*InstanceCeiling, error) {
					return &InstanceCeiling{
						Policy: store.SessionPermissionPolicy{WorkspacePaths: []string{root}},
					}, nil
				},
			)
			created, err := h.manager.Create(
				t.Context(),
				new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-ceiling"}),
			)
			if tc.denied {
				if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), root) {
					t.Fatalf("outside ceiling: %v, want the allowed folder %s", err, root)
				}
				// The refusal comes before the session exists, so nothing stays behind.
				sessions, listErr := h.manager.ListAll(t.Context())
				if listErr != nil || len(sessions) != 0 || len(h.driver.startCalls) != 0 {
					t.Fatalf("refused create left %d sessions and %d starts: %v",
						len(sessions), len(h.driver.startCalls), listErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
			canonicalRoot, err := canonicalDirectory(worktree)
			if err != nil {
				t.Fatal(err)
			}
			if h.driver.startCalls[0].Cwd != canonicalRoot {
				t.Fatal(h.driver.startCalls[0].Cwd)
			}
		})
	}
}

func TestVertexPreStartHookADC(t *testing.T) {
	for _, absolute := range []bool{false, true} {
		name := "Should resolve relative ADC from the final hook directory"
		if absolute {
			name = "Should preserve an absolute ADC path after the hook changes directory"
		}
		t.Run(name, func(t *testing.T) {
			var finalDir string
			dispatcher := &spyHookDispatcher{
				dispatchAgentPreStartFn: func(_ context.Context, payload hookspkg.AgentPreStartPayload) (hookspkg.AgentPreStartPayload, error) {
					payload.Cwd = finalDir
					return payload, nil
				},
			}
			h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
			finalDir = filepath.Join(h.workspace, "team")
			if err := os.MkdirAll(finalDir, 0o700); err != nil {
				t.Fatal(err)
			}
			physicalDir, err := filepath.EvalSymlinks(finalDir)
			if err != nil {
				t.Fatal(err)
			}
			requested := "team.json"
			expected := filepath.Join(physicalDir, requested)
			if absolute {
				expected = filepath.Join(h.workspace, requested)
				requested = expected
			}
			if err := os.WriteFile(expected, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", requested)
			w, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			w.Config.Providers["gemini"] = compozyconfig.ProviderConfig{
				Command: "test-acp-driver",
				Vertex:  &compozyconfig.ProviderVertexConfig{Project: "team", Location: "global"},
			}
			w.Agents = []compozyconfig.AgentDef{{Name: "coder", Provider: "gemini", Prompt: "Review work."}}
			h.resolver.upsert(&w)
			active := createSession(t, h)
			cleanupSessionStop(t, h, active.ID)
			start := lastStartCall(h)
			if start.Cwd != physicalDir || envValue(start.Env, "GOOGLE_APPLICATION_CREDENTIALS") != expected ||
				start.ProviderAuthEnv == nil || envValue(start.ProviderAuthEnv.CommandEnv, "GOOGLE_APPLICATION_CREDENTIALS") != expected {
				t.Fatal("probe and launch must use the credential selected for the final directory")
			}
		})
	}
}
