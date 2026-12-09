package session

import (
	"errors"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestBundledBuiltinSessionFallback(t *testing.T) {
	t.Run("Should reject a builtin identity for a mismatched session type", func(t *testing.T) {
		t.Parallel()

		if _, ok := builtinSessionAgentDef(compozyconfig.BuiltinCoordinatorAgentName, SessionTypeUser); ok {
			t.Fatal("builtinSessionAgentDef(coordinator, user) ok = true, want false")
		}
	})

	t.Run("Should fall back to general agent for historical coordinator session reads", func(t *testing.T) {
		t.Parallel()

		def, ok := builtinSessionAgentDef("  COORDINATOR  ", SessionTypeCoordinator)
		if !ok {
			t.Fatal("builtinSessionAgentDef(normalized coordinator, coordinator) ok = false, want true")
		}
		if got, want := def.Name, coordinatorReadFallback; got != want {
			t.Fatalf("builtinSessionAgentDef().Name = %q, want %q", got, want)
		}
	})

	t.Run("Should reject explicit coordinator execution targets before launch", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name string
			opts CreateOpts
		}{
			{name: "worktree", opts: CreateOpts{Worktree: "wt-forbidden"}},
			{name: "cwd", opts: CreateOpts{CWD: "/tmp/forbidden"}},
		} {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()

				h := newHarness(t)
				configureBundledBuiltinFallbackWorkspace(t, h)
				ttl := time.Now().UTC().Add(time.Hour)
				tc.opts.AgentName = compozyconfig.BuiltinCoordinatorAgentName
				tc.opts.Provider = "claude"
				tc.opts.Workspace = h.workspaceID
				tc.opts.Type = SessionTypeCoordinator
				tc.opts.Lineage = &store.SessionLineage{
					SpawnRole:    string(SessionTypeCoordinator),
					TTLExpiresAt: &ttl,
				}
				created, err := h.manager.Create(testutil.Context(t), &(tc.opts))
				if created != nil || !errors.Is(err, ErrValidation) {
					t.Fatalf("Create(coordinator %s) = (%#v, %v), want nil and ErrValidation", tc.name, created, err)
				}
				if got := len(h.driver.startCalls); got != 0 {
					t.Fatalf("driver starts after coordinator %s refusal = %d, want 0", tc.name, got)
				}
			})
		}
	})

	t.Run("Should refuse resuming a historical coordinator session", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		configureBundledBuiltinFallbackWorkspace(t, h)

		ctx := testutil.Context(t)
		created := createBundledCoordinatorSession(t, h)
		if err := h.manager.Stop(ctx, created.ID); err != nil {
			t.Fatalf("Stop(%q) error = %v", created.ID, err)
		}

		resumed, err := h.manager.Resume(ctx, created.ID)
		if resumed != nil || !errors.Is(err, ErrCoordinatorSessionRetired) {
			t.Fatalf("Resume(%q) = (%#v, %v), want nil and ErrCoordinatorSessionRetired", created.ID, resumed, err)
		}
		if got, want := len(h.driver.startCalls), 1; got != want {
			t.Fatalf("len(startCalls) after refused resume = %d, want %d", got, want)
		}
	})

	t.Run(
		"Should validate stopped coordinator infrastructure without a materialized agent definition",
		func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			configureBundledBuiltinFallbackWorkspace(t, h)

			meta := validResumeMeta(h, "sess-coordinator-fallback")
			meta.AgentName = compozyconfig.BuiltinCoordinatorAgentName
			meta.Provider = "claude"
			meta.SessionType = string(SessionTypeCoordinator)
			writeResumeEventStore(t, h.homePaths, meta.ID, []byte("not-empty"))

			errs := h.manager.validateInfrastructure(testutil.Context(t), &meta)
			if len(errs) != 0 {
				t.Fatalf("validateInfrastructure() errors = %#v, want none", errs)
			}
		},
	)
}

func createBundledCoordinatorSession(t *testing.T, h *harness) *Session {
	t.Helper()

	created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: compozyconfig.BuiltinCoordinatorAgentName,
		Provider:  "claude",
		Name:      "bundled-coordinator",
		Workspace: h.workspaceID,
		Lineage: &store.SessionLineage{
			SpawnRole: string(SessionTypeCoordinator),
			TTLExpiresAt: func() *time.Time {
				return new(h.manager.now().UTC().Add(time.Hour))
			}(),
		},
		Type: SessionTypeCoordinator,
	}))
	if err != nil {
		t.Fatalf("Create(coordinator) error = %v", err)
	}
	return created
}

func configureBundledBuiltinFallbackWorkspace(t *testing.T, h *harness) {
	t.Helper()

	resolved, err := h.resolver.Resolve(t.Context(), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve(%q) error = %v", h.workspaceID, err)
	}
	resolved.Config.Defaults.Provider = "claude"
	h.cfg.Defaults.Provider = "claude"
	h.resolver.upsert(&resolved)
	if _, err := resolveWorkspaceAgent(
		compozyconfig.BuiltinCoordinatorAgentName,
		&resolved,
	); !errors.Is(
		err,
		workspacepkg.ErrAgentNotAvailable,
	) {
		t.Fatalf("resolveWorkspaceAgent(coordinator) error = %v, want ErrAgentNotAvailable", err)
	}
}
