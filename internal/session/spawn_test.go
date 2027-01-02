package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	testToolEdit  = "compozy__edit"
	testToolRead  = "compozy__read"
	testToolShell = "compozy__shell"
)

func TestValidatePermissionSubset(t *testing.T) {
	t.Parallel()

	parent := store.SessionPermissionPolicy{
		Tools:          []string{testToolEdit, testToolRead},
		Skills:         []string{"go", "tests"},
		MCPServers:     []string{"filesystem"},
		WorkspacePaths: []string{"/repo"},
	}

	tests := []struct {
		name    string
		child   store.SessionPermissionPolicy
		wantErr bool
	}{
		{
			name:  "Should accept exact permissions",
			child: parent,
		},
		{
			name: "Should accept subset permissions",
			child: store.SessionPermissionPolicy{
				Tools:          []string{testToolRead},
				Skills:         []string{"go"},
				MCPServers:     []string{"filesystem"},
				WorkspacePaths: []string{"/repo"},
			},
		},
		{
			name: "Should reject superset permissions",
			child: store.SessionPermissionPolicy{
				Tools: []string{testToolEdit, testToolShell},
			},
			wantErr: true,
		},
		{
			name: "Should reject unknown atoms",
			child: store.SessionPermissionPolicy{
				MCPServers: []string{"unknown-server"},
			},
			wantErr: true,
		},
		{
			name: "Should reject blank atoms",
			child: store.SessionPermissionPolicy{
				Tools: []string{" "},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidatePermissionSubset(parent, tt.child)
			if tt.wantErr {
				if !errors.Is(err, ErrSpawnPermissionDenied) {
					t.Fatalf("ValidatePermissionSubset() error = %v, want %v", err, ErrSpawnPermissionDenied)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidatePermissionSubset() error = %v", err)
			}
		})
	}
}

func TestSpawnWorkspaceAccess(t *testing.T) {
	t.Parallel()

	t.Run("Should bind an authorized child to the foreign workspace after both validations", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		foreign, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(home) error = %v", err)
		}
		foreign.ID = "ws-other"
		foreign.Name = "other"
		h.resolver.upsert(&foreign)
		policy := &recordingSpawnWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		h.manager.SetWorkspaceAccessPolicy(policy)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren:           2,
			MaxDepth:              1,
			MaxActivePerWorkspace: 1,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Workspace:       foreign.ID,
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(foreign) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if child.Info().WorkspaceID != foreign.ID {
			t.Fatalf("child workspace = %q, want %q", child.Info().WorkspaceID, foreign.ID)
		}
		if policy.calls == 0 {
			t.Fatal("workspace policy was not called")
		}
		wantRequest := workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   parent.ID,
				WorkspaceID: h.workspaceID,
				AgentName:   "coder",
			},
			Target: workspaceaccess.ScopeTarget(foreign.ID, parent.ProfileID),
			Seam:   workspaceaccess.SeamSpawn,
		}
		for index, req := range policy.requests {
			if req != wantRequest {
				t.Fatalf("policy request[%d] = %#v, want %#v", index, req, wantRequest)
			}
		}

		_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Workspace:       foreign.ID,
			TTL:             time.Minute,
		})
		if !errors.Is(err, ErrSpawnLimitExceeded) || !strings.Contains(err.Error(), foreign.ID) {
			t.Fatalf("Spawn(second foreign child) error = %v, want target workspace cap", err)
		}
	})

	t.Run("Should authorize a spawn target workspace before transport side effects", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		foreign, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(home) error = %v", err)
		}
		foreign.ID, foreign.Name = "ws-other", "other"
		h.resolver.upsert(&foreign)
		policy := &recordingSpawnWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: false}}
		h.manager.SetWorkspaceAccessPolicy(policy)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 2,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)

		home, err := h.manager.ResolveSpawnWorkspace(testutil.Context(t), parent.ID, "")
		if err != nil || home != h.workspaceID {
			t.Fatalf("ResolveSpawnWorkspace(empty) = %q, %v; want parent workspace %q", home, err, h.workspaceID)
		}
		if _, err := h.manager.ResolveSpawnWorkspace(testutil.Context(t), parent.ID, "other"); !errors.Is(
			err, ErrSpawnPermissionDenied,
		) {
			t.Fatalf("ResolveSpawnWorkspace(denied) error = %v, want %v", err, ErrSpawnPermissionDenied)
		}
		policy.decision = workspaceaccess.Decision{Allowed: true}
		target, err := h.manager.ResolveSpawnWorkspace(testutil.Context(t), parent.ID, "other")
		if err != nil || target != foreign.ID {
			t.Fatalf("ResolveSpawnWorkspace(allowed) = %q, %v; want %q", target, err, foreign.ID)
		}
		if last := policy.requests[len(policy.requests)-1]; last.Seam != workspaceaccess.SeamSpawn ||
			last.Target.WorkspaceID != foreign.ID {
			t.Fatalf("policy request = %#v, want spawn seam for %q", last, foreign.ID)
		}
	})

	t.Run("Should preserve child workspace resolution failures", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)
		resolveErr := errors.New("workspace registry unavailable")
		h.resolver.resolveErr = resolveErr

		_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Workspace:       "ws-other",
			TTL:             time.Minute,
		})
		if !errors.Is(err, ErrSpawnValidation) || !errors.Is(err, resolveErr) {
			t.Fatalf("Spawn(resolve failure) error = %v, want validation joined with resolver cause", err)
		}
	})

	t.Run("Should preserve workspace policy failures", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		foreign, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(home) error = %v", err)
		}
		foreign.ID = "ws-other"
		h.resolver.upsert(&foreign)
		policyErr := errors.New("workspace policy unavailable")
		h.manager.SetWorkspaceAccessPolicy(&recordingSpawnWorkspaceAccessPolicy{err: policyErr})
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)

		_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Workspace:       foreign.ID,
			TTL:             time.Minute,
		})
		if !errors.Is(err, ErrSpawnValidation) || !errors.Is(err, policyErr) {
			t.Fatalf("Spawn(policy failure) error = %v, want validation joined with policy cause", err)
		}
	})
}

func TestManagerSpawnCreatesChildWithDurableLineageAndNarrowPermissions(t *testing.T) {
	// Invariant (UT-083): a first child prompt inherits the active turn's dispatch origin,
	// preserves agent attribution, and never inherits human permission authority.
	// Owning layer/canonical suite: session spawn admission.
	for _, human := range []bool{true, false} {
		name := "Should hold a child spawned by an autonomous turn"
		if human {
			name = "Should run a child spawned by a human turn while paused"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSessionMessageFixture(t)
			instance, err := f.db.Instances().Adopt(t.Context(), agentinstance.Instance{
				ProfileID: store.DefaultProfileID, WorkspaceID: f.h.workspaceID, AgentName: f.sender.AgentName,
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, f.sender.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Instances().Pause(t.Context(), instance.ID, "manual"); err != nil {
				t.Fatal(err)
			}
			meta := acp.PromptMeta{}
			if !human {
				meta.Origin = f.origin(f.peer, 1)
			}
			f.driveTurn(t, meta)
			child, err := f.h.manager.Spawn(t.Context(), &SpawnOpts{
				ParentSessionID: f.sender.ID, AgentName: "coder", TTL: time.Minute,
			})
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, f.h, child.ID)
			result, err := f.h.manager.SendSpawnPrompt(t.Context(), SpawnPromptRequest{
				ParentSessionID: f.sender.ID,
				ParentAgentName: f.sender.AgentName,
				ChildSessionID:  child.ID,
				Message:         "Work",
				Source:          "compozy__session_spawn",
			})
			if err != nil {
				t.Fatal(err)
			}
			entry, err := f.db.GetSessionInputQueueEntry(t.Context(), child.ID, result.QueueEntryID)
			if err != nil || store.IsHumanSessionInputOriginClass(entry.OriginClass) != human || entry.HumanIngress ||
				len(entry.Origin) == 0 {
				t.Fatalf("child origin=%+v %v", entry, err)
			}
			if human {
				waitForCondition(t, "human child dispatch", func() bool {
					f.h.driver.mu.Lock()
					defer f.h.driver.mu.Unlock()
					return len(f.h.driver.promptCalls) == 1
				})
			} else if _, found, err := f.db.ClaimNextSessionInput(t.Context(), child.ID, time.Now()); err != nil || found {
				t.Fatalf("autonomous child escaped pause: %v %v", found, err)
			}
		})
	}
	t.Parallel()

	t.Run("Should inherit the parent profile ownership", func(t *testing.T) {
		t.Parallel()

		const profileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		h := newHarness(t, WithProfileNameResolver(profileNameResolverMap{profileID: "marketing"}))
		parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			ProfileID: profileID,
			AgentName: "coder",
			Workspace: h.workspaceID,
			Type:      SessionTypeUser,
			Lineage: &store.SessionLineage{
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 1, MaxDepth: 1},
			},
		}))
		if err != nil {
			t.Fatalf("Create(profile parent) error = %v", err)
		}
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(profile child) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if got := child.Info().ProfileID; got != profileID {
			t.Fatalf("child profile = %q, want inherited %q", got, profileID)
		}
		if got := readMeta(t, child.MetaPath()).ProfileID; got != profileID {
			t.Fatalf("persisted child profile = %q, want inherited %q", got, profileID)
		}
	})

	t.Run("Should create child with durable lineage and narrowed permissions", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		h := newHostedMCPHarness(t, WithNow(func() time.Time { return now }))
		parentPolicy := store.SessionPermissionPolicy{
			Tools:          []string{testToolEdit, testToolRead},
			Skills:         []string{"go", "tests"},
			MCPServers:     []string{"filesystem"},
			WorkspacePaths: []string{h.workspace},
		}
		parent := createSpawnParent(t, h, parentPolicy, store.SessionSpawnBudget{
			MaxChildren:           2,
			MaxDepth:              1,
			MaxActivePerWorkspace: 2,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "coder",
			Name:             "child worker",
			PromptOverlay:    "Focus only on tests.",
			TTL:              30 * time.Minute,
			AutoStopOnParent: true,
			PermissionPolicy: store.SessionPermissionPolicy{
				Tools:          []string{testToolRead},
				Skills:         []string{"go"},
				MCPServers:     []string{"filesystem"},
				WorkspacePaths: []string{h.workspace},
			},
		})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)

		info := child.Info()
		if info.Type != SessionTypeSpawned {
			t.Fatalf("child type = %q, want %q", info.Type, SessionTypeSpawned)
		}
		if info.Lineage == nil {
			t.Fatal("child lineage = nil, want durable lineage")
		}
		if info.Lineage.ParentSessionID != parent.ID ||
			info.Lineage.RootSessionID != parent.ID ||
			info.Lineage.SpawnDepth != 1 ||
			info.Lineage.SpawnRole != DefaultSpawnRole ||
			!info.Lineage.AutoStopOnParent ||
			!info.Lineage.NotifyCreator {
			t.Fatalf("child lineage = %#v", info.Lineage)
		}
		wantTTL := now.Add(30 * time.Minute)
		if info.Lineage.TTLExpiresAt == nil || !info.Lineage.TTLExpiresAt.Equal(wantTTL) {
			t.Fatalf("child TTL = %#v, want %s", info.Lineage.TTLExpiresAt, wantTTL)
		}
		if got := info.Lineage.PermissionPolicy.Thaw().Tools; len(got) != 1 || got[0] != testToolRead {
			t.Fatalf("child permission tools = %#v, want narrowed read", got)
		}
		meta := readMeta(t, child.MetaPath())
		if meta.Lineage == nil || meta.Lineage.ParentSessionID != parent.ID || !meta.Lineage.NotifyCreator {
			t.Fatalf("persisted lineage = %#v, want parent %q", meta.Lineage, parent.ID)
		}
		if len(h.driver.startCalls) < 2 ||
			!strings.Contains(h.driver.startCalls[len(h.driver.startCalls)-1].SystemPrompt, "Focus only on tests.") {
			t.Fatalf("child prompt overlay was not appended to start prompt: %#v", h.driver.startCalls)
		}
	})

	t.Run("Should preserve an explicit creator notification opt out", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "coder",
			TTL:              time.Minute,
			NotifyCreator:    false,
			NotifyCreatorSet: true,
		})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if child.Info().Lineage == nil || child.Info().Lineage.NotifyCreator {
			t.Fatalf("child lineage = %#v, want notify_creator=false", child.Info().Lineage)
		}
		meta := readMeta(t, child.MetaPath())
		if meta.Lineage == nil || meta.Lineage.NotifyCreator {
			t.Fatalf("persisted lineage = %#v, want notify_creator=false", meta.Lineage)
		}
	})

	t.Run("Should create distinct children for duplicate spawn requests", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 2,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)
		opts := SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
			IdempotencyKey:  "duplicate-spawn",
		}

		first, err := h.manager.Spawn(testutil.Context(t), &opts)
		if err != nil {
			t.Fatalf("Spawn(first) error = %v", err)
		}
		cleanupSessionStop(t, h, first.ID)
		second, err := h.manager.Spawn(testutil.Context(t), &opts)
		if err != nil {
			t.Fatalf("Spawn(second) error = %v", err)
		}
		cleanupSessionStop(t, h, second.ID)
		if first.ID == second.ID {
			t.Fatalf("duplicate spawn ids = %q, want distinct children", first.ID)
		}
	})

	t.Run("Should inherit the parent worktree and refuse a missing binding", func(t *testing.T) {
		t.Parallel()

		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		worktreeResolver := &fakeSessionWorktreeResolver{id: "wt-spawn", root: worktreeRoot}
		h := newHostedMCPHarness(t, WithWorktreeResolver(worktreeResolver))
		parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "bound parent",
			Workspace: h.workspaceID,
			Worktree:  "wt-spawn",
			Lineage: &store.SessionLineage{
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1},
			},
		}))
		if err != nil {
			t.Fatalf("Create(bound parent) error = %v", err)
		}
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(bound child) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if got := child.Info().WorktreeID; got != "wt-spawn" {
			t.Fatalf("child worktree = %q, want %q", got, "wt-spawn")
		}
		canonicalRoot, err := canonicalDirectory(worktreeRoot)
		if err != nil {
			t.Fatalf("canonicalDirectory(worktree root) error = %v", err)
		}
		if got := h.driver.startCalls[len(h.driver.startCalls)-1].Cwd; got != canonicalRoot {
			t.Fatalf("child cwd = %q, want %q", got, canonicalRoot)
		}

		missingErr := errors.New("worktree: missing")
		worktreeResolver.setError(missingErr)
		startsBefore := len(h.driver.startCalls)
		_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if !errors.Is(err, missingErr) {
			t.Fatalf("Spawn(missing binding) error = %v, want %v", err, missingErr)
		}
		if got := len(h.driver.startCalls); got != startsBefore {
			t.Fatalf("driver starts after missing binding = %d, want %d", got, startsBefore)
		}
	})

	t.Run("Should bind a selected worktree as the child checkout of an unbound parent", func(t *testing.T) {
		t.Parallel()

		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		worktreeResolver := &fakeSessionWorktreeResolver{id: "wt-child", root: worktreeRoot}
		h := newHostedMCPHarness(t, WithWorktreeResolver(worktreeResolver))
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 2,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:    parent.ID,
			AgentName:          "coder",
			TTL:                time.Minute,
			IsolatedWorktreeID: "wt-child",
		})
		if err != nil {
			t.Fatalf("Spawn(selected worktree) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if got := child.Info().WorktreeID; got != "wt-child" {
			t.Fatalf("child worktree = %q, want %q", got, "wt-child")
		}
		canonicalRoot, err := canonicalDirectory(worktreeRoot)
		if err != nil {
			t.Fatalf("canonicalDirectory(worktree root) error = %v", err)
		}
		if got := h.driver.startCalls[len(h.driver.startCalls)-1].Cwd; got != canonicalRoot {
			t.Fatalf("child cwd = %q, want worktree checkout %q", got, canonicalRoot)
		}
		if len(worktreeResolver.calls) == 0 || worktreeResolver.calls[len(worktreeResolver.calls)-1].ref != "wt-child" {
			t.Fatalf("worktree resolve calls = %#v, want selected worktree", worktreeResolver.calls)
		}
	})

	t.Run("Should inherit parent speed unless the child explicitly overrides it", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Speed:     speedpkg.SpeedFast,
			Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1},
			},
		}))
		if err != nil {
			t.Fatalf("Create(parent) error = %v", err)
		}
		cleanupSessionStop(t, h, parent.ID)

		inherited, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(inherited) error = %v", err)
		}
		cleanupSessionStop(t, h, inherited.ID)
		if got, want := inherited.Info().Speed, speedpkg.SpeedFast; got != want {
			t.Fatalf("inherited child speed = %q, want %q", got, want)
		}

		overridden, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Speed:           speedpkg.SpeedNormal,
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(overridden) error = %v", err)
		}
		cleanupSessionStop(t, h, overridden.ID)
		if got, want := overridden.Info().Speed, speedpkg.SpeedNormal; got != want {
			t.Fatalf("overridden child speed = %q, want %q", got, want)
		}
	})
}

func TestManagerSpawnStartsInternalRolesInputOnly(t *testing.T) {
	t.Parallel()

	t.Run("Should start a tool-declaring auto-title child input-only without hosted MCP", func(t *testing.T) {
		t.Parallel()

		h := newHostedMCPHarness(t)
		addHarnessAgent(t, h, compozyconfig.AgentDef{
			Name:     "tool-coder",
			Provider: "claude",
			Prompt:   "Use the available tools.",
			Tools:    []string{toolspkg.ToolIDLoopStatus.String()},
			Toolsets: []string{toolspkg.ToolsetIDLoops.String()},
		})
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1, MaxDepth: 1, MaxActivePerWorkspace: 2,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "tool-coder",
			Name:             "Session title",
			SpawnRole:        SpawnRoleAutoTitle,
			TTL:              time.Minute,
			AutoStopOnParent: true,
		})
		if err != nil {
			t.Fatalf("Spawn(auto-title) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)

		start := spawnStartCall(t, h, child.ID)
		if !start.InputOnly {
			t.Fatal("auto-title start InputOnly = false, want true")
		}
		if len(start.MCPServers) != 0 {
			t.Fatalf("auto-title start MCPServers = %#v, want none", start.MCPServers)
		}
		if !child.Info().VerdictOnly {
			t.Fatal("auto-title child VerdictOnly = false, want provider-native tools disabled")
		}
	})

	t.Run("Should keep ordinary spawns on the full provider runtime", func(t *testing.T) {
		t.Parallel()

		h := newHostedMCPHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1, MaxDepth: 1, MaxActivePerWorkspace: 2,
		})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(worker) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)

		start := spawnStartCall(t, h, child.ID)
		if start.InputOnly || child.Info().VerdictOnly {
			t.Fatalf("worker start InputOnly = %v VerdictOnly = %v, want full runtime",
				start.InputOnly, child.Info().VerdictOnly)
		}
		if len(start.MCPServers) == 0 {
			t.Fatal("worker start MCPServers = none, want hosted MCP")
		}
	})
}

func spawnStartCall(t *testing.T, h *harness, sessionID string) acp.StartOpts {
	t.Helper()

	h.driver.mu.Lock()
	calls := slices.Clone(h.driver.startCalls)
	h.driver.mu.Unlock()
	for _, call := range calls {
		if call.CompozySessionID == sessionID {
			return call
		}
	}
	t.Fatalf("no provider start recorded for %q", sessionID)
	return acp.StartOpts{}
}

func TestManagerSpawnRejectsPolicyViolations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		run     func(t *testing.T, h *harness, parent *Session) error
		wantErr error
	}{
		{
			name: "missing TTL",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
				})
				return err
			},
			wantErr: ErrSpawnValidation,
		},
		{
			name: "coordinator role",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					SpawnRole:       "coordinator",
					TTL:             time.Minute,
				})
				return err
			},
			wantErr: ErrSpawnValidation,
		},
		{
			name: "permission widening",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					TTL:             time.Minute,
					PermissionPolicy: store.SessionPermissionPolicy{
						Tools: []string{testToolShell},
					},
				})
				return err
			},
			wantErr: ErrSpawnPermissionDenied,
		},
		{
			name: "cross workspace",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				foreign, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
				if err != nil {
					t.Fatalf("Resolve(home) error = %v", err)
				}
				foreign.ID = "ws-other"
				foreign.Name = "other"
				h.resolver.upsert(&foreign)
				_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					Workspace:       "ws-other",
					TTL:             time.Minute,
				})
				return err
			},
			wantErr: ErrSpawnPermissionDenied,
		},
		{
			name: "child cap",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					TTL:             time.Minute,
				})
				if err != nil {
					return err
				}
				cleanupSessionStop(t, h, child.ID)
				_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					TTL:             time.Minute,
				})
				return err
			},
			wantErr: ErrSpawnLimitExceeded,
		},
		{
			name: "max depth",
			run: func(t *testing.T, h *harness, parent *Session) error {
				t.Helper()
				child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "coder",
					TTL:             time.Minute,
				})
				if err != nil {
					return err
				}
				cleanupSessionStop(t, h, child.ID)
				_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
					ParentSessionID: child.ID,
					AgentName:       "coder",
					TTL:             time.Minute,
				})
				return err
			},
			wantErr: ErrSpawnLimitExceeded,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newHostedMCPHarness(t)
			parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
				Tools: []string{testToolRead},
			}, store.SessionSpawnBudget{MaxChildren: 1, MaxDepth: 1})
			cleanupSessionStop(t, h, parent.ID)

			err := tt.run(t, h, parent)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Spawn() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestManagerSpawnStoppedParentRules(t *testing.T) {
	t.Parallel()

	t.Run("Should reject stopped parents for regular spawned sessions", func(t *testing.T) {
		t.Parallel()

		h := newHostedMCPHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
			Tools: []string{testToolRead},
		}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
		if err := h.manager.Stop(testutil.Context(t), parent.ID); err != nil {
			t.Fatalf("Stop(parent) error = %v", err)
		}

		_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if !errors.Is(err, ErrSpawnValidation) {
			t.Fatalf("Spawn() error = %v, want %v", err, ErrSpawnValidation)
		}
	})

	for _, tc := range []struct {
		name         string
		stopParent   bool
		wantAutoStop bool
	}{
		{name: "Should release the parent stop binding when a child resumes after its parent stopped",
			stopParent: true, wantAutoStop: false},
		{name: "Should keep the parent stop binding when a child resumes under a live parent",
			stopParent: false, wantAutoStop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newHostedMCPHarness(t)
			ctx := testutil.Context(t)
			parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
				Tools: []string{testToolRead},
			}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
			cleanupSessionStop(t, h, parent.ID)
			child, err := h.manager.Spawn(ctx, &SpawnOpts{
				ParentSessionID:  parent.ID,
				AgentName:        "coder",
				TTL:              time.Hour,
				AutoStopOnParent: true,
				PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
			})
			if err != nil {
				t.Fatalf("Spawn() error = %v", err)
			}
			if err := h.manager.Stop(ctx, child.ID); err != nil {
				t.Fatalf("Stop(child) error = %v", err)
			}
			if tc.stopParent {
				if err := h.manager.Stop(ctx, parent.ID); err != nil {
					t.Fatalf("Stop(parent) error = %v", err)
				}
			}

			resumed, err := h.manager.Resume(ctx, child.ID)
			if err != nil {
				t.Fatalf("Resume(child) error = %v", err)
			}
			cleanupSessionStop(t, h, resumed.ID)
			for source, lineage := range map[string]*store.SessionLineage{
				"runtime": resumed.Info().Lineage,
				"meta":    readMeta(t, resumed.MetaPath()).Lineage,
			} {
				if lineage == nil || lineage.AutoStopOnParent != tc.wantAutoStop {
					t.Fatalf("%s lineage = %#v, want auto_stop_on_parent=%t", source, lineage, tc.wantAutoStop)
				}
				if lineage.ParentSessionID != parent.ID || lineage.TTLExpiresAt == nil ||
					!slices.Equal(lineage.PermissionPolicy.Thaw().Tools, []string{testToolRead}) {
					t.Fatalf("%s lineage lost parent, ttl, or narrowing: %#v", source, lineage)
				}
			}
			if got := resumed.Info().Type; got != SessionTypeSpawned {
				t.Fatalf("resumed child type = %q, want spawned", got)
			}
		})
	}
}

func TestManagerSpawnHooksCarryLineageAndCannotWidenPermissions(t *testing.T) {
	t.Parallel()

	t.Run("Should carry lineage through hook payloads", func(t *testing.T) {
		t.Parallel()

		hooks := &recordingSessionSpawnHooks{}
		h := newHostedMCPHarness(t, WithHookSet(HookSet{Spawn: hooks}))
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
			Tools: []string{testToolRead},
		}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
		cleanupSessionStop(t, h, parent.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "coder",
			TTL:              time.Minute,
			AutoStopOnParent: true,
			PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
		})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)

		if len(hooks.preCreate) != 1 || len(hooks.created) != 1 {
			t.Fatalf("hook counts pre=%d created=%d, want 1 each", len(hooks.preCreate), len(hooks.created))
		}
		pre := hooks.preCreate[0]
		if pre.ParentSessionID != parent.ID ||
			pre.RootSessionID != parent.ID ||
			pre.SpawnDepth != 1 ||
			pre.ChildSessionID != "" ||
			len(pre.ChildPermissions.Tools) != 1 ||
			pre.ChildPermissions.Tools[0] != testToolRead {
			t.Fatalf("pre-create payload = %#v, want parent/root/depth and narrowed permissions", pre)
		}
		created := hooks.created[0]
		if created.ParentSessionID != parent.ID ||
			created.RootSessionID != parent.ID ||
			created.ChildSessionID != child.ID ||
			created.SpawnDepth != 1 ||
			created.AgentName != "coder" {
			t.Fatalf("created payload = %#v, want durable child lineage", created)
		}
	})

	t.Run("Should reject hook permission widening", func(t *testing.T) {
		t.Parallel()

		hooks := &recordingSessionSpawnHooks{
			preCreatePatch: func(payload hookspkg.SpawnPreCreatePayload) hookspkg.SpawnPreCreatePayload {
				payload.ChildPermissions.Tools = []string{testToolShell}
				return payload
			},
		}
		h := newHostedMCPHarness(t, WithHookSet(HookSet{Spawn: hooks}))
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
			Tools: []string{testToolRead},
		}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
		cleanupSessionStop(t, h, parent.ID)

		_, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "coder",
			TTL:              time.Minute,
			AutoStopOnParent: true,
			PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
		})
		if !errors.Is(err, ErrSpawnPermissionDenied) {
			t.Fatalf("Spawn() error = %v, want %v", err, ErrSpawnPermissionDenied)
		}
	})
}

func TestSpawnGovernanceUsesOnlyContiguousSpawnedLineage(t *testing.T) {
	t.Parallel()

	t.Run("Should count remote ancestors against the spawn limit", func(t *testing.T) {
		t.Parallel()
		parent := &Info{ID: "child", Type: SessionTypeSpawned, Lineage: &store.SessionLineage{
			RootSessionID: "child", SpawnDepth: 3, SpawnRole: store.SubagentSpawnRole, Kind: store.LineageKindSpawn}}
		depth, err := resolveSpawnGovernance(parent, nil)
		if err != nil || depth.depth != 3 || depth.rootID != parent.ID {
			t.Fatalf("remote depth: %+v %v", depth, err)
		}
		if restartResumeOwns(parent.Type, parent.Lineage) {
			t.Fatal("generic restart adopted the remote child")
		}
	})
	t.Run("Should start governed depth at one below a system provenance parent", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		root := createSession(t, h)
		cleanupSessionStop(t, h, root.ID)
		goal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: root.ID,
		}))
		if err != nil {
			t.Fatalf("Create(system provenance parent) error = %v", err)
		}
		cleanupSessionStop(t, h, goal.ID)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: goal.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(system provenance parent) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		info := child.Info()
		if info.Type != SessionTypeSpawned || info.Lineage == nil ||
			info.Lineage.ParentSessionID != goal.ID || info.Lineage.RootSessionID != root.ID ||
			info.Lineage.SpawnDepth != 2 {
			t.Fatalf("spawned child = %#v, want display depth 2 under system Goal", info)
		}
	})

	t.Run("Should rebase a child below a live system parent when its provenance root was deleted", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		root := createSession(t, h)
		goal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: root.ID,
		}))
		if err != nil {
			t.Fatalf("Create(system provenance parent) error = %v", err)
		}
		cleanupSessionStop(t, h, goal.ID)
		if err := h.manager.Delete(testutil.Context(t), root.ID); err != nil {
			t.Fatalf("Delete(provenance root) error = %v", err)
		}

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: goal.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(system parent with deleted provenance root) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		info := child.Info()
		if info.Type != SessionTypeSpawned || info.Lineage == nil ||
			info.Lineage.ParentSessionID != goal.ID || info.Lineage.RootSessionID != goal.ID ||
			info.Lineage.SpawnDepth != 2 {
			t.Fatalf("spawned child = %#v, want display depth 2 rebased below live system parent", info)
		}
	})

	t.Run("Should rebase when the provenance root is deleted after early create validation", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		root := createSession(t, h)
		goal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: root.ID,
		}))
		if err != nil {
			t.Fatalf("Create(system provenance parent) error = %v", err)
		}
		cleanupSessionStop(t, h, goal.ID)

		ttl := time.Now().Add(time.Minute)
		spec, err := h.manager.prepareCreateStart(
			testutil.Context(t),
			new(spawnedCreateOpts(goal.ID, &store.SessionLineage{
				ParentSessionID: goal.ID,
				RootSessionID:   root.ID,
				SpawnDepth:      2,
				SpawnRole:       "coder",
				TTLExpiresAt:    &ttl,
			})),
		)
		if err != nil {
			t.Fatalf("prepareCreateStart() error = %v", err)
		}
		if err := h.manager.Delete(testutil.Context(t), root.ID); err != nil {
			t.Fatalf("Delete(provenance root after early validation) error = %v", err)
		}

		child, err := h.manager.startSession(testutil.Context(t), &spec)
		if err != nil {
			t.Fatalf("startSession(after provenance deletion) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		info := child.Info()
		if info.Lineage == nil || info.Lineage.ParentSessionID != goal.ID ||
			info.Lineage.RootSessionID != goal.ID {
			t.Fatalf("spawned child lineage = %#v, want rebased below live system parent", info.Lineage)
		}
	})

	t.Run("Should exclude provenance-only children from max children", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		root := createSession(t, h)
		cleanupSessionStop(t, h, root.ID)
		for range store.DefaultSpawnMaxChildren {
			goal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
				ProvenanceParentSessionID: root.ID,
			}))
			if err != nil {
				t.Fatalf("Create(system provenance child) error = %v", err)
			}
			cleanupSessionStop(t, h, goal.ID)
		}

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: root.ID,
			AgentName:       "coder",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(with provenance siblings) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
	})

	t.Run("Should isolate max active counts by the nearest non-spawned parent", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		root := createSession(t, h)
		cleanupSessionStop(t, h, root.ID)
		firstGoal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: root.ID,
		}))
		if err != nil {
			t.Fatalf("Create(first Goal) error = %v", err)
		}
		cleanupSessionStop(t, h, firstGoal.ID)
		secondGoal, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
			ProvenanceParentSessionID: root.ID,
		}))
		if err != nil {
			t.Fatalf("Create(second Goal) error = %v", err)
		}
		cleanupSessionStop(t, h, secondGoal.ID)
		spawned, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: firstGoal.ID, AgentName: "coder", TTL: time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(first Goal) error = %v", err)
		}
		cleanupSessionStop(t, h, spawned.ID)

		governance, err := h.manager.spawnGovernanceForParent(testutil.Context(t), secondGoal.Info())
		if err != nil {
			t.Fatalf("spawnGovernanceForParent(second Goal) error = %v", err)
		}
		err = h.manager.validateSpawnCaps(
			testutil.Context(t), secondGoal.Info(), governance,
			store.SessionSpawnBudget{
				MaxChildren: store.DefaultSpawnMaxChildren, MaxDepth: store.DefaultSpawnMaxDepth,
				MaxActivePerWorkspace: 1,
			},
			h.workspaceID,
		)
		if err != nil {
			t.Fatalf("validateSpawnCaps(second Goal) error = %v, want independent governed root", err)
		}
	})
}

func createSpawnParent(
	t *testing.T,
	h *harness,
	policy store.SessionPermissionPolicy,
	budget store.SessionSpawnBudget,
) *Session {
	t.Helper()

	parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder",
		Name:      "parent",
		Workspace: h.workspaceID,
		Type:      SessionTypeUser,
		Lineage: &store.SessionLineage{
			SpawnBudget:      budget,
			PermissionPolicy: store.FreezePermissionPolicy(policy),
		},
	}))
	if err != nil {
		t.Fatalf("Create(parent) error = %v", err)
	}
	return parent
}

func cleanupSessionStop(t *testing.T, h *harness, sessionID string) {
	t.Helper()

	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), sessionID); err != nil {
			t.Fatalf("Stop(%s) error = %v", sessionID, err)
		}
	})
}

type recordingSessionSpawnHooks struct {
	preCreate      []hookspkg.SpawnPreCreatePayload
	created        []hookspkg.SpawnCreatedPayload
	preCreatePatch func(hookspkg.SpawnPreCreatePayload) hookspkg.SpawnPreCreatePayload
}

type recordingSpawnWorkspaceAccessPolicy struct {
	decision workspaceaccess.Decision
	err      error
	calls    int
	requests []workspaceaccess.Request
}

func (p *recordingSpawnWorkspaceAccessPolicy) Authorize(
	_ context.Context,
	req workspaceaccess.Request,
) (workspaceaccess.Decision, error) {
	p.calls++
	p.requests = append(p.requests, req)
	return p.decision, p.err
}

func (h *recordingSessionSpawnHooks) DispatchSpawnPreCreate(
	_ context.Context,
	payload hookspkg.SpawnPreCreatePayload,
) (hookspkg.SpawnPreCreatePayload, error) {
	h.preCreate = append(h.preCreate, payload)
	if h.preCreatePatch != nil {
		return h.preCreatePatch(payload), nil
	}
	return payload, nil
}

func (h *recordingSessionSpawnHooks) DispatchSpawnCreated(
	_ context.Context,
	payload hookspkg.SpawnCreatedPayload,
) (hookspkg.SpawnCreatedPayload, error) {
	h.created = append(h.created, payload)
	return payload, nil
}

func (h *recordingSessionSpawnHooks) DispatchSpawnParentStopped(
	_ context.Context,
	payload hookspkg.SpawnParentStoppedPayload,
) (hookspkg.SpawnParentStoppedPayload, error) {
	return payload, nil
}

func (h *recordingSessionSpawnHooks) DispatchSpawnTTLExpired(
	_ context.Context,
	payload hookspkg.SpawnTTLExpiredPayload,
) (hookspkg.SpawnTTLExpiredPayload, error) {
	return payload, nil
}

func (h *recordingSessionSpawnHooks) DispatchSpawnReaped(
	_ context.Context,
	payload hookspkg.SpawnReapedPayload,
) (hookspkg.SpawnReapedPayload, error) {
	return payload, nil
}

func TestSpawnProviderCommandPrecedence(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name             string
		childCommand     string
		childProvider    string
		override         string
		attemptCommand   string
		want             string
		isolatedHome     bool
		isolatedEnv      bool
		foreignWorkspace bool
		parentEnv        compozyconfig.SessionEnv
		childEnv         compozyconfig.SessionEnv
		wantToken        string
	}{
		{name: "Should inherit the resolved creator command for the same provider", childProvider: "claude", want: "account-b"},
		{
			name:          "Should inherit the creator environment together with its account command",
			childProvider: "claude", want: "account-b", wantToken: "parent-account-token",
			parentEnv: compozyconfig.SessionEnv{"GH_TOKEN": {Ref: "env:PARENT_TOKEN", Required: true}},
		},
		{
			name:          "Should preserve an explicitly declared child environment instead of inheriting the creator account",
			childProvider: "claude", want: "account-a", wantToken: "child-account-token",
			parentEnv: compozyconfig.SessionEnv{"GH_TOKEN": {Ref: "env:PARENT_TOKEN", Required: true}},
			childEnv:  compozyconfig.SessionEnv{"GH_TOKEN": {Ref: "env:CHILD_TOKEN", Required: true}},
		},
		{name: "Should preserve an explicit child command", childProvider: "claude", childCommand: "account-c", want: "account-c"},
		{name: "Should preserve inheritance with an explicit same provider selection", childProvider: "claude", override: "claude", want: "account-b"},
		{name: "Should use the selected different provider command", childProvider: "claude", override: "codex", want: "test-acp-driver"},
		{name: "Should preserve a named child with a different provider", childProvider: "codex", want: "test-acp-driver"},
		{name: "Should keep isolated child home routing", childProvider: "claude", isolatedHome: true, want: "account-a"},
		{name: "Should keep changed child environment routing", childProvider: "claude", isolatedEnv: true, want: "account-a"},
		{name: "Should keep an authorized foreign workspace routing", childProvider: "claude", foreignWorkspace: true, want: "account-a"},
		// UT-034: an attempt command wins over inheritance and over the agent command.
		{name: "Should launch an attempt command instead of inheriting", childProvider: "claude", attemptCommand: "SEAT=2 claude --acp", want: "SEAT=2 claude --acp"},
		{name: "Should launch an attempt command over the child agent command", childProvider: "claude", childCommand: "account-c", attemptCommand: "SEAT=2 claude --acp", want: "SEAT=2 claude --acp"},
		{name: "Should launch an attempt command on a different provider", childProvider: "claude", override: "codex", attemptCommand: "CODEX_HOME=/x codex acp", want: "CODEX_HOME=/x codex acp"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, WithProviderSecretResolver(fakeProviderSecretResolver{values: map[string]string{
				"env:PARENT_TOKEN": "parent-account-token", "env:CHILD_TOKEN": "child-account-token",
			}}))
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			provider := workspace.Config.Providers["claude"]
			provider.Command = "account-a"
			workspace.Config.Providers["claude"] = provider
			workspace.Agents = append(
				workspace.Agents,
				compozyconfig.AgentDef{
					Name:       "parent",
					SessionEnv: tt.parentEnv,
					Provider:   "claude",
					Command:    "account-b",
					Prompt:     "Delegate work.",
				},
				compozyconfig.AgentDef{
					Name:       "child",
					SessionEnv: tt.childEnv,
					Provider:   tt.childProvider,
					Command:    tt.childCommand,
					Prompt:     "Review work.",
				},
			)
			h.resolver.upsert(&workspace)
			parent, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "parent", Workspace: h.workspaceID}))
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, parent.ID)
			if tt.isolatedHome {
				provider.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
			}
			if tt.isolatedEnv {
				provider.EnvPolicy = compozyconfig.ProviderEnvPolicyIsolated
			}
			workspace.Config.Providers["claude"] = provider
			if tt.foreignWorkspace {
				workspace.ID = "ws-foreign"
				h.manager.SetWorkspaceAccessPolicy(
					&recordingSpawnWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}},
				)
			}
			h.resolver.upsert(&workspace)
			child, err := h.manager.Spawn(
				t.Context(),
				&SpawnOpts{
					ParentSessionID: parent.ID,
					AgentName:       "child",
					Provider:        tt.override,
					Workspace:       workspace.ID,
					TTL:             time.Minute,
					Command:         tt.attemptCommand,
					ChainOwner:      ChainOwnerCaller,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, child.ID)
			if got := h.driver.startCalls[1].Command; got != tt.want {
				t.Fatalf("spawn command = %q, want %q", got, tt.want)
			}
			if got := envValue(h.driver.startCalls[1].Env, "GH_TOKEN"); got != tt.wantToken {
				t.Fatalf("spawn token = %q, want declared account token", got)
			}
		})
	}
}

func TestSpawnProviderRouteOriginInheritance(t *testing.T) {
	t.Parallel()

	t.Run("Should inherit the creator route command and origin", func(t *testing.T) {
		t.Parallel()

		binDir := t.TempDir()
		npxPath := filepath.Join(binDir, "npx")
		if err := os.WriteFile(npxPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("WriteFile(npx) error = %v", err)
		}

		h := newHarness(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		provider := workspace.Config.Providers["opencode"]
		provider.Command = npxPath + " acp"
		provider.CommandIsBuiltin = false
		workspace.Config.Providers["opencode"] = provider
		workspace.Agents = []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: "opencode",
			Prompt:   "You are a coding assistant.",
		}}
		h.resolver.upsert(&workspace)

		parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		parentRouting := parent.providerRoutingSnapshot()
		if parentRouting.CommandIsBuiltin {
			t.Fatalf("parent routing = %#v, want the authored installation", parentRouting)
		}
		if got, want := parentRouting.Command, npxPath+" acp"; got != want {
			t.Fatalf("parent command = %q, want %q", got, want)
		}

		// A configuration edit must not redirect the running creator: the child inherits its route.
		delete(workspace.Config.Providers, "opencode")
		h.resolver.upsert(&workspace)

		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Workspace:       h.workspaceID,
			TTL:             time.Minute,
			ChainOwner:      ChainOwnerCaller,
		})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })

		childRouting := child.providerRoutingSnapshot()
		if got := childRouting.Command; got != parentRouting.Command {
			t.Fatalf("child command = %q, want the inherited creator command %q", got, parentRouting.Command)
		}
		if childRouting.CommandIsBuiltin {
			t.Fatalf("child routing = %#v, want the creator route origin inherited", childRouting)
		}
	})
}

func TestSpawnProviderRouteDiagnostics(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should correlate startup failure and selected route without duplicate keys or raw commands",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "routing.jsonl")
			logFile, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := logFile.Close(); err != nil {
					t.Error(err)
				}
			})
			h := newHarness(t, WithLogger(slog.New(slog.NewJSONHandler(logFile, nil))))
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			command := "env ROUTING_TEST_SECRET=private-routing-value account-b"
			workspace.Agents = append(workspace.Agents,
				compozyconfig.AgentDef{Name: "parent", Provider: "claude", Command: command, Prompt: "Delegate."},
				compozyconfig.AgentDef{Name: "child", Provider: "claude", Prompt: "Review."})
			h.resolver.upsert(&workspace)
			parent, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "parent", Workspace: h.workspaceID}))
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, parent.ID)
			denied := errors.New("authentication required")
			h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
				return nil, acp.WrapFailure(store.FailureProviderAuth, "native authentication failed", denied)
			}
			if _, err := h.manager.Spawn(
				t.Context(),
				&SpawnOpts{ParentSessionID: parent.ID, AgentName: "child", TTL: time.Minute},
			); !errors.Is(
				err,
				denied,
			) {
				t.Fatalf("spawn error = %v, want authentication failure", err)
			}
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			childID := ""
			for _, info := range infos {
				if info.AgentName == "child" {
					childID = info.ID
					if info.State != StateStopped || info.Failure == nil {
						t.Fatalf("failed child = %#v", info)
					}
				}
			}
			if childID == "" {
				t.Fatal("failed child was not retained for inspection")
			}
			fingerprint := providerCommandFingerprint(command)
			marker := requireTranscriptMarker(t, h.manager, childID, transcript.MarkerProviderFailure)
			if marker.Evidence["provider_command_fingerprint"] != fingerprint {
				t.Fatalf("failure marker = %#v", marker)
			}
			contents, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(contents), "private-routing-value") {
				t.Fatal("raw routing command leaked to logs")
			}
			selected, failed := false, false
			for line := range strings.SplitSeq(strings.TrimSpace(string(contents)), "\n") {
				var record map[string]any
				if err := json.Unmarshal([]byte(line), &record); err != nil {
					t.Fatal(err)
				}
				if record["session_id"] != childID {
					continue
				}
				message := record["msg"]
				if message != "session.provider_route.selected" && message != "session.start.driver_start_failed" {
					continue
				}
				if strings.Count(line, "\"provider_command_fingerprint\":") != 1 ||
					record["provider_command_fingerprint"] != fingerprint {
					t.Fatalf("ambiguous or incorrect route fingerprint: %s", line)
				}
				selected = selected || message == "session.provider_route.selected"
				failed = failed || message == "session.start.driver_start_failed"
			}
			if !selected || !failed {
				t.Fatalf("route logs selected=%t failed=%t", selected, failed)
			}
		},
	)
}

// Invariant: an agent-requested spawn (session-owned) runs the child's agent chain inside
// one acceptance lifetime; exhaustion persists exactly one failed child start (IT-004).
func TestManagerSpawnRunsAgentFallbackChain(t *testing.T) {
	t.Parallel()

	spawnReviewer := func(t *testing.T, h *harness) (*Session, error) {
		t.Helper()
		parent, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatalf("Create(parent) error = %v", err)
		}
		cleanupSessionStop(t, h, parent.ID)
		return h.manager.Spawn(t.Context(), &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "reviewer", Workspace: h.workspaceID, TTL: time.Minute,
		})
	}

	t.Run("Should bind the child on the next route without a failed start", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ledger := installFallbackAgent(t, h, claudeSeatOneRoute(h))
		refuseStartCommands(h, map[string]error{fallbackSeatZero: rateLimitRefusal()})
		child, err := spawnReviewer(t, h)
		if err != nil {
			t.Fatalf("Spawn(reviewer) error = %v", err)
		}
		cleanupSessionStop(t, h, child.ID)
		if got := startCommands(h); len(got) != 3 || got[1] != fallbackSeatZero || got[2] != fallbackSeatOne {
			t.Fatalf("start commands = %v, want parent, refused seat zero, accepted seat one", got)
		}
		meta := readMeta(t, child.MetaPath())
		if meta.Failure != nil || meta.AcceptedRoute == nil || meta.AcceptedRoute.Attempt != 1 ||
			meta.AcceptedRoute.CommandFingerprint != providerCommandFingerprint(fallbackSeatOne) {
			t.Fatalf(
				"child meta failure=%#v accepted_route=%#v, want seat one accepted",
				meta.Failure,
				meta.AcceptedRoute,
			)
		}
		rows := ledger.fallbackRows()
		if len(rows) != 1 || rows[0].SessionID != child.ID ||
			decodeFallbackPayload(t, rows[0]).Phase != fallbackPhaseCreate {
			t.Fatalf("session.fallback.used rows = %#v, want one create row for the child", rows)
		}
	})

	t.Run("Should persist one failed child start when the chain is exhausted", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ledger := installFallbackAgent(t, h, claudeSeatOneRoute(h))
		refuseStartCommands(h, map[string]error{
			fallbackSeatZero: rateLimitRefusal(),
			fallbackSeatOne:  rateLimitRefusal(),
		})
		_, err := spawnReviewer(t, h)
		if err == nil || !strings.Contains(err.Error(), "fallback chain exhausted after 2 attempt(s)") {
			t.Fatalf("Spawn(reviewer) error = %v, want exhaustion", err)
		}
		failed := 0
		for _, meta := range persistedSessionMetas(t, h) {
			if meta.AgentName == "reviewer" {
				if meta.Failure == nil {
					t.Fatalf("reviewer meta = %#v, want a failed start", meta)
				}
				failed++
			}
		}
		if failed != 1 || len(ledger.fallbackRows()) != 1 {
			t.Fatalf("failed child starts = %d rows = %d, want 1 and 1", failed, len(ledger.fallbackRows()))
		}
	})
}

// Invariant: only subagent spawns bypass numeric governance, retain narrowing, and reject TTL rewrites.
// Owner: Safe Spawn; canonical suite: spawn_test.go (UT-013, UT-014, UT-042).
func TestSubagentSpawn(t *testing.T) {
	t.Parallel()
	// Invariant: isolated bindings override inheritance and hooks cannot rebind them (UT-026, UT-032).
	for _, mode := range []string{"shared", "worktree", "rebind"} {
		t.Run("Should preserve structural worktree binding "+mode, func(t *testing.T) {
			t.Parallel()
			hooks := &recordingSessionSpawnHooks{}
			if mode == "rebind" {
				hooks.preCreatePatch = func(p hookspkg.SpawnPreCreatePayload) hookspkg.SpawnPreCreatePayload {
					p.Subagent.WorktreeID = "forbidden"
					return p
				}
			}
			resolver := &fakeSessionWorktreeResolver{id: "wt-parent", root: t.TempDir()}
			h := newHostedMCPHarness(t, WithWorktreeResolver(resolver), WithHookSet(HookSet{Spawn: hooks}))
			parent, err := h.manager.Create(
				t.Context(),
				new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-parent"}),
			)
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, parent.ID)
			source := make(chan acp.AgentEvent)
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
			output, err := h.manager.Prompt(t.Context(), parent.ID, "delegate")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { close(source); collectEvents(t, output) }()
			opts := SpawnOpts{ParentSessionID: parent.ID, AgentName: "coder", SpawnRole: store.SubagentSpawnRole,
				Subagent: &hookspkg.SubagentSpawnPayload{Isolation: "shared"}}
			expected := "wt-parent"
			if mode != "shared" {
				expected = "wt-b"
				opts.IsolatedWorktreeID = expected
				opts.Subagent.Isolation, opts.Subagent.WorktreeID = "worktree", expected
			}
			prepared, _, _, err := h.manager.prepareSpawn(t.Context(), &opts)
			if mode == "rebind" {
				if !errors.Is(err, ErrSubagentCapabilityDenied) ||
					!strings.Contains(err.Error(), "inherited worktree binding is immutable") {
					t.Fatal(err)
				}
				return
			}
			if err != nil || prepared.InheritedWorktreeID != expected {
				t.Fatal(prepared, err)
			}
			if mode == "worktree" &&
				(len(hooks.preCreate) != 1 || hooks.preCreate[0].Subagent.Isolation != "worktree" || hooks.preCreate[0].Subagent.WorktreeID != expected) {
				t.Fatal(hooks.preCreate)
			}
		})
	}

	for _, denyTTL := range []bool{false, true} {
		name := "Should spawn without TTL or caps UT-013 UT-014 UT-042"
		if denyTTL {
			name = "Should reject hook TTL rewrite UT-042"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hooks := &recordingSessionSpawnHooks{}
			if denyTTL {
				hooks.preCreatePatch = func(p hookspkg.SpawnPreCreatePayload) hookspkg.SpawnPreCreatePayload { p.TTLSeconds = 1; return p }
			}
			h := newHarness(t, WithHookSet(HookSet{Spawn: hooks}))
			parent := createSpawnParent(
				t,
				h,
				store.SessionPermissionPolicy{},
				store.SessionSpawnBudget{MaxDepth: 1, MaxChildren: 1},
			)
			cleanupSessionStop(t, h, parent.ID)
			source := make(chan acp.AgentEvent)
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
			output, err := h.manager.Prompt(t.Context(), parent.ID, "delegate while active")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { close(source); collectEvents(t, output) }()
			opts := SpawnOpts{
				ParentSessionID: parent.ID,
				AgentName:       "coder",
				SpawnRole:       store.SubagentSpawnRole,
				IdempotencyKey:  "sub-test",
				Subagent:        &hookspkg.SubagentSpawnPayload{Title: "Review", Role: "review", TaskChars: 7},
			}
			child, err := h.manager.Spawn(t.Context(), &opts)
			if denyTTL {
				if !errors.Is(err, ErrSubagentCapabilityDenied) {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, child.ID)
			if child.ID != subagentChildSessionID(parent.ID, opts.IdempotencyKey) {
				t.Fatalf(
					"spawn ID %s differs from recovery ID %s",
					child.ID,
					subagentChildSessionID(parent.ID, opts.IdempotencyKey),
				)
			}
			if child.Info().Lineage.TTLExpiresAt != nil || child.Info().Lineage.NotifyCreator ||
				!child.Info().Lineage.AutoStopOnParent {
				t.Fatal(child.Info().Lineage)
			}
			if len(hooks.preCreate) != 1 || hooks.preCreate[0].Subagent == nil ||
				hooks.preCreate[0].Subagent.TaskChars != 7 {
				t.Fatal(hooks.preCreate)
			}
			replay, err := h.manager.Spawn(t.Context(), &opts)
			if err != nil || replay.ID != child.ID {
				t.Fatal(replay, err)
			}
			opts.IdempotencyKey = "sub-test-2"
			second, err := h.manager.Spawn(t.Context(), &opts)
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, second.ID)
			opts.SpawnRole = DefaultSpawnRole
			if _, err := h.manager.Spawn(t.Context(), &opts); !errors.Is(err, ErrSpawnValidation) {
				t.Fatal(err)
			}
		})
	}
}

// Invariant: spawn stores Rules 4-5 intent and ceilings while preserving category selection.
// Owner: session spawn admission; canonical suite: TestManagerSpawnResolvesPermissionSelection.
func TestManagerSpawnResolvesPermissionSelection(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		linked bool
		detach bool
	}{
		{name: "Should inherit live native tools from an initially unbound root"},
		{name: "Should inherit live native tools from an initially unbound provenance session", linked: true},
		{name: "Should inherit live native tools after the parent detaches", linked: true, detach: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHostedMCPHarness(t, WithToolUniverse([]toolspkg.ToolID{
				toolspkg.ToolIDSkillView, toolspkg.ToolIDSessionSpawn, toolspkg.ToolIDTerminalExec,
			}))
			if tc.detach {
				h = newReparentHarnessFrom(t, h).harness
			}
			opts := CreateOpts{AgentName: "coder", Workspace: h.workspaceID}
			if tc.linked {
				creator := createSession(t, h)
				cleanupSessionStop(t, h, creator.ID)
				opts.Lineage = &store.SessionLineage{ParentSessionID: creator.ID}
			}
			parent, err := h.manager.CreateAccepted(t.Context(), &CreateAcceptedOpts{Session: opts})
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, parent.ID)
			if parent.RuntimeStatus != RuntimeStatusUnbound {
				t.Fatalf("initial runtime = %s", parent.RuntimeStatus)
			}
			events, err := h.manager.Prompt(t.Context(), parent.ID, "Delegate this task")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, events)
			if tc.detach {
				if _, err := h.manager.DetachSession(t.Context(), h.workspaceID, parent.ID); err != nil {
					t.Fatal(err)
				}
			}
			// The daemon projects the live root policy, including a denial absent from the stored budget.
			want := []string{toolspkg.ToolIDSessionSpawn.String(), toolspkg.ToolIDSkillView.String()}
			authority := h.manager.mcpAuthorityResolver()
			h.manager.SetMCPAuthorityResolver(
				lineageAuthorityFunc(func(ctx context.Context, id string) (store.SessionPermissionPolicy, error) {
					policy, err := authority.EffectiveMCPAuthority(ctx, id)
					if id == parent.ID {
						policy.Tools = slices.Clone(want)
					}
					return policy, err
				}),
			)
			child, err := h.manager.Spawn(t.Context(), &SpawnOpts{
				ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, InheritPermissions: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			cleanupSessionStop(t, h, child.ID)
			got := readMeta(t, child.MetaPath()).Lineage.PermissionPolicy.Thaw()
			if got.ToolsMode != store.PermissionInherit || !slices.Equal(got.Tools, want) {
				t.Fatalf("inherited tools = %v (%s), want %v (inherit)", got.Tools, got.ToolsMode, want)
			}
		})
	}

	t.Run("Should keep an authored empty root list closed at creation and spawn", func(t *testing.T) {
		t.Parallel()
		h := newHostedMCPHarness(t, WithToolUniverse([]toolspkg.ToolID{toolspkg.ToolIDSkillView}))
		parent := createSpawnParent(
			t,
			h,
			store.SessionPermissionPolicy{ToolsMode: store.PermissionList},
			store.SessionSpawnBudget{},
		)
		cleanupSessionStop(t, h, parent.ID)
		child, err := h.manager.Spawn(t.Context(), &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, InheritPermissions: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		cleanupSessionStop(t, h, child.ID)
		for _, session := range []*Session{parent, child} {
			got := session.Info().Lineage.PermissionPolicy.Thaw()
			if got.ToolsMode != store.PermissionList || len(got.Tools) != 0 {
				t.Fatalf("authored empty list changed for %s: %+v", session.ID, got)
			}
		}
	})

	const testToolWrite = "compozy__write"
	parentPolicy := store.SessionPermissionPolicy{
		ToolsMode:      store.PermissionInherit,
		MCPServersMode: store.PermissionList,
		Tools:          []string{testToolEdit, testToolRead, testToolShell},
		Skills:         []string{"go", "tests"},
		MCPServers:     []string{"filesystem"},
	}
	ancestor := []string{"filesystem"}
	inherited := store.SessionPermissionPolicy{
		WorkspacePathsMode: store.PermissionInherit,
		ToolsMode:          store.PermissionInherit,
		MCPServersMode:     store.PermissionInherit,
		AncestorMCPCeiling: &ancestor,
		Tools:              parentPolicy.Tools,
		Skills:             parentPolicy.Skills,
	}
	catalog, err := toolspkg.NewToolsetCatalog(toolspkg.Toolset{
		ID:    "compozy__files",
		Tools: []string{testToolEdit, testToolRead, testToolWrite},
	})
	if err != nil {
		t.Fatalf("NewToolsetCatalog() error = %v", err)
	}
	universe := []toolspkg.ToolID{testToolEdit, testToolRead, testToolShell, testToolWrite}

	tests := []struct {
		name         string
		materialized bool
		opts         SpawnOpts
		want         store.SessionPermissionPolicy
	}{
		{
			name:         "Should preserve generated tool grants through inheritance and hooks",
			materialized: true,
			opts:         SpawnOpts{InheritPermissions: true},
			want: func() store.SessionPermissionPolicy {
				policy := inherited
				policy.MaterializedTools = true
				return policy
			}(),
		},
		{
			name: "Should inherit scope intent but leave omitted skills empty without inheritance",
			opts: SpawnOpts{},
			want: store.SessionPermissionPolicy{
				WorkspacePathsMode: store.PermissionInherit,
				ToolsMode:          store.PermissionInherit,
				MCPServersMode:     store.PermissionInherit,
				AncestorMCPCeiling: &ancestor,
				Tools:              parentPolicy.Tools,
			},
		},
		{
			name: "Should inherit every omitted category from the parent",
			opts: SpawnOpts{InheritPermissions: true},
			want: inherited,
		},
		{
			name: "Should replace only the categories an inheriting request sets",
			opts: SpawnOpts{
				InheritPermissions:  true,
				PermissionNarrowing: &SubagentPermissionNarrowing{Tools: []string{testToolRead}, Skills: []string{}},
			},
			want: store.SessionPermissionPolicy{
				WorkspacePathsMode: store.PermissionInherit,
				ToolsMode:          store.PermissionList,
				MCPServersMode:     store.PermissionInherit,
				AncestorMCPCeiling: &ancestor,
				Tools:              []string{testToolRead},
			},
		},
		{
			name: "Should select only parent-granted toolset members",
			opts: SpawnOpts{Toolsets: []string{"compozy__files"}},
			want: store.SessionPermissionPolicy{
				WorkspacePathsMode: store.PermissionInherit,
				ToolsMode:          store.PermissionList,
				MCPServersMode:     store.PermissionInherit,
				AncestorMCPCeiling: &ancestor,
				Tools:              []string{testToolEdit, testToolRead},
			},
		},
		{
			name: "Should let toolsets replace an inherited tool ceiling",
			opts: SpawnOpts{InheritPermissions: true, Toolsets: []string{"compozy__files"}},
			want: store.SessionPermissionPolicy{
				WorkspacePathsMode: store.PermissionInherit,
				ToolsMode:          store.PermissionList,
				MCPServersMode:     store.PermissionInherit,
				AncestorMCPCeiling: &ancestor,
				Tools:              []string{testToolEdit, testToolRead},
				Skills:             []string{"go", "tests"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newHostedMCPHarness(t, WithToolsetCatalog(catalog), WithToolUniverse(universe))
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			workspace.Config.MCPServers = []compozyconfig.MCPServer{{Name: "filesystem", Command: "test-mcp"}}
			h.resolver.upsert(&workspace)
			ceiling := parentPolicy
			ceiling.MaterializedTools = tt.materialized
			parent := createSpawnParent(t, h, ceiling, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
			cleanupSessionStop(t, h, parent.ID)
			opts := tt.opts
			opts.ParentSessionID, opts.AgentName, opts.TTL = parent.ID, "coder", time.Minute
			child, err := h.manager.Spawn(testutil.Context(t), &opts)
			if err != nil {
				t.Fatalf("Spawn() error = %v", err)
			}
			cleanupSessionStop(t, h, child.ID)
			got := child.Info().Lineage.PermissionPolicy.Thaw()
			if want := store.NormalizeSessionPermissionPolicy(tt.want); !reflect.DeepEqual(got, want) {
				t.Fatalf("child permission policy = %#v, want %#v", got, want)
			}
			effective, err := h.manager.EffectiveMCPAuthority(
				WithMCPAuthoritySession(t.Context(), child.Info()), child.ID,
			)
			if err != nil || !slices.Equal(effective.MCPServers, ancestor) {
				t.Fatalf("effective child MCP servers = %v, error = %v; want %v", effective.MCPServers, err, ancestor)
			}
		})
	}
	// Invariant: default inheritance intersects live child tools with the parent's effective ceiling.
	// Owner: session spawn admission; composition-root authority is the unit-test I/O boundary.
	for _, deniedTool := range []string{"mcp__remote__read", "extension__example__read"} {
		for _, explicit := range []bool{false, true} {
			name := "Should narrow inherited " + deniedTool
			if explicit {
				name = "Should refuse an explicit request for " + deniedTool
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := newHostedMCPHarness(t)
				parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
					ToolsMode: store.PermissionInherit, MCPServersMode: store.PermissionInherit,
					Tools: []string{testToolRead},
				}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
				cleanupSessionStop(t, h, parent.ID)
				authority := h.manager.mcpAuthorityResolver()
				h.manager.SetMCPAuthorityResolver(lineageAuthorityFunc(func(
					ctx context.Context, id string,
				) (store.SessionPermissionPolicy, error) {
					policy, err := authority.EffectiveMCPAuthority(ctx, id)
					if err != nil {
						return policy, err
					}
					if id != parent.ID && policy.ToolsMode == store.PermissionInherit {
						policy.Tools = append(slices.Clone(policy.Tools), deniedTool)
					}
					return store.NormalizeSessionPermissionPolicy(policy), nil
				}))
				opts := SpawnOpts{
					ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Minute, InheritPermissions: true,
				}
				if explicit {
					opts.PermissionNarrowing = &SubagentPermissionNarrowing{Tools: []string{deniedTool}}
				}
				child, err := h.manager.Spawn(t.Context(), &opts)
				if explicit {
					if !errors.Is(err, ErrSpawnPermissionDenied) {
						t.Fatalf("explicit escalation = %v, want refusal", err)
					}
					return
				}
				if err != nil {
					t.Fatalf("default inheritance = %v", err)
				}
				cleanupSessionStop(t, h, child.ID)
				stored := readMeta(t, child.MetaPath()).Lineage.PermissionPolicy.Thaw()
				if stored.ToolsMode != store.PermissionList || !slices.Equal(stored.Tools, []string{testToolRead}) {
					t.Fatalf("persisted child ceiling = %+v", stored)
				}
				effective, err := h.manager.EffectiveMCPAuthority(t.Context(), child.ID)
				if err != nil || !slices.Equal(effective.Tools, []string{testToolRead}) {
					t.Fatalf("effective child tools = %v, %v", effective.Tools, err)
				}
			})
		}
	}
}

func TestManagerSpawnNamesTheRefusedPermission(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		opts         SpawnOpts
		want         SpawnPermissionError
		wantRecovery string
	}{
		{
			name: "Should name the tool that widens the parent grant",
			opts: SpawnOpts{PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolShell}}},
			want: SpawnPermissionError{
				Field: "tools", Value: testToolShell, Rule: SpawnPermissionRuleSubset, Allowed: []string{testToolRead},
			},
			wantRecovery: "inherit_permissions",
		},
		{
			name: "Should point workspace path requests at the worktree binding",
			opts: SpawnOpts{
				PermissionPolicy: store.SessionPermissionPolicy{WorkspacePaths: []string{"/elsewhere/worktree"}},
			},
			want: SpawnPermissionError{
				Field: "workspace_paths", Value: "/elsewhere/worktree", Rule: SpawnPermissionRuleSubset,
			},
			wantRecovery: "new_worktree",
		},
		{
			name: "Should name an unknown toolset",
			opts: SpawnOpts{Toolsets: []string{"compozy__missing"}},
			want: SpawnPermissionError{
				Field: "toolsets", Value: "compozy__missing", Rule: SpawnPermissionRuleUnknownToolset,
			},
			wantRecovery: "compozy__tool_search",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newHostedMCPHarness(t)
			parent := createSpawnParent(t, h, store.SessionPermissionPolicy{
				Tools: []string{testToolRead}, WorkspacePathsMode: store.PermissionList,
			}, store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1})
			cleanupSessionStop(t, h, parent.ID)
			opts := tt.opts
			opts.ParentSessionID, opts.AgentName, opts.TTL = parent.ID, "coder", time.Minute
			_, err := h.manager.Spawn(testutil.Context(t), &opts)
			if !errors.Is(err, ErrSpawnPermissionDenied) {
				t.Fatalf("Spawn() error = %v, want %v", err, ErrSpawnPermissionDenied)
			}
			refusal, ok := errors.AsType[*SpawnPermissionError](err)
			if !ok {
				t.Fatalf("Spawn() error = %T %v, want *SpawnPermissionError", err, err)
			}
			if refusal.Field != tt.want.Field || refusal.Value != tt.want.Value || refusal.Rule != tt.want.Rule ||
				!reflect.DeepEqual(refusal.Allowed, tt.want.Allowed) {
				t.Fatalf("refusal = %#v, want %#v", *refusal, tt.want)
			}
			if !strings.Contains(err.Error(), tt.want.Field) || !strings.Contains(err.Error(), tt.want.Value) {
				t.Fatalf("Spawn() error text = %q, want field and value", err.Error())
			}
			if !strings.Contains(refusal.Recovery(), tt.wantRecovery) {
				t.Fatalf("Recovery() = %q, want mention of %q", refusal.Recovery(), tt.wantRecovery)
			}
		})
	}
}

// gatedStartDriver holds provider starts outside the fake driver lock, as separate provider processes do.
type gatedStartDriver struct {
	*fakeDriver
	gated   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (d *gatedStartDriver) Start(ctx context.Context, opts acp.StartOpts) (*AgentProcess, error) {
	if d.gated.Load() {
		d.entered <- struct{}{}
		select {
		case <-d.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return d.fakeDriver.Start(ctx, opts)
}

func (d *gatedStartDriver) waitForStarts(ctx context.Context, t *testing.T, count int) {
	t.Helper()
	for index := range count {
		select {
		case <-d.entered:
		case <-ctx.Done():
			t.Fatalf("provider start %d of %d did not begin while the others were open", index+1, count)
		}
	}
}

// Invariant: spawn admission covers the limits and the registration of a child, and not its provider
// start. Owner: session spawn admission.
func TestManagerSpawnAdmissionReleasesBeforeProviderStart(t *testing.T) {
	t.Parallel()

	type outcome struct {
		child *Session
		err   error
	}
	newGatedHarness := func(t *testing.T) (*harness, *gatedStartDriver, *Session) {
		t.Helper()
		h := newHarness(t)
		driver := &gatedStartDriver{
			fakeDriver: h.driver, entered: make(chan struct{}, 4), release: make(chan struct{}),
		}
		h.manager = newManagerWithHarness(t, h, WithDriver(driver))
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 2,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)
		return h, driver, parent
	}

	t.Run("Should start two children together and still refuse a third over the cap", func(t *testing.T) {
		t.Parallel()

		h, driver, parent := newGatedHarness(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var workers sync.WaitGroup
		defer func() {
			cancel()
			workers.Wait()
		}()
		spawn := func() (*Session, error) {
			return h.manager.Spawn(ctx, &SpawnOpts{ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Minute})
		}
		driver.gated.Store(true)
		results := make(chan outcome, 2)
		for range 2 {
			workers.Go(func() {
				child, err := spawn()
				results <- outcome{child: child, err: err}
			})
		}
		driver.waitForStarts(ctx, t, 2)

		_, err := spawn()
		if limit, ok := errors.AsType[*SpawnLimitError](err); !ok || limit.Live != 2 {
			t.Fatalf("Spawn(third) error = %v, want the cap with two starting children", err)
		}
		close(driver.release)
		for range 2 {
			result := <-results
			if result.err != nil {
				t.Fatalf("Spawn() error = %v", result.err)
			}
			cleanupSessionStop(t, h, result.child.ID)
			if state := result.child.Info().State; state != StateActive {
				t.Fatalf("child state = %q, want active", state)
			}
		}
	})

	t.Run("Should keep a repeated delegation waiting for the child that starts", func(t *testing.T) {
		t.Parallel()

		h, driver, parent := newGatedHarness(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var workers sync.WaitGroup
		defer func() {
			cancel()
			workers.Wait()
		}()
		source := make(chan acp.AgentEvent)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
		output, err := h.manager.Prompt(ctx, parent.ID, "delegate while active")
		if err != nil {
			t.Fatalf("Prompt(parent) error = %v", err)
		}
		defer func() { close(source); collectEvents(t, output) }()
		opts := SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", SpawnRole: store.SubagentSpawnRole,
			IdempotencyKey: "sub-repeat",
			Subagent:       &hookspkg.SubagentSpawnPayload{Title: "Review", Role: "review", TaskChars: 7},
		}
		driver.gated.Store(true)
		first := make(chan outcome, 1)
		workers.Go(func() {
			child, err := h.manager.Spawn(ctx, &opts)
			first <- outcome{child: child, err: err}
		})
		driver.waitForStarts(ctx, t, 1)

		waitCtx, stopWaiting := context.WithTimeout(ctx, 200*time.Millisecond)
		defer stopWaiting()
		if child, err := h.manager.Spawn(waitCtx, &opts); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Spawn(repeat) = %v, %v before the child started, want it to wait", child, err)
		}
		close(driver.release)
		result := <-first
		if result.err != nil {
			t.Fatalf("Spawn() error = %v", result.err)
		}
		cleanupSessionStop(t, h, result.child.ID)
		repeated, err := h.manager.Spawn(ctx, &opts)
		if err != nil || repeated.ID != result.child.ID {
			t.Fatalf("Spawn(repeat) = %v, %v, want child %s", repeated, err, result.child.ID)
		}
	})

	t.Run("Should resume two workers together after a restart", func(t *testing.T) {
		t.Parallel()

		h, driver, parent := newGatedHarness(t)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var workers sync.WaitGroup
		defer func() {
			cancel()
			workers.Wait()
		}()
		bindings := make(map[string]string, 2)
		for range 2 {
			worker, err := h.manager.Spawn(ctx, &SpawnOpts{
				ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
			})
			if err != nil {
				t.Fatalf("Spawn(worker) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, worker.ID) })
			binding, err := h.manager.MonitorOwnerBinding(ctx, worker.ID)
			if err != nil {
				t.Fatalf("MonitorOwnerBinding() error = %v", err)
			}
			bindings[worker.ID] = binding
		}
		for id := range bindings {
			if err := h.manager.StopWithCause(ctx, id, CauseShutdown, "daemon restart"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
		}
		driver.gated.Store(true)
		results := make(chan error, len(bindings))
		for id, binding := range bindings {
			workers.Go(func() { results <- h.manager.ResumeMonitorOwner(ctx, id, binding) })
		}
		driver.waitForStarts(ctx, t, len(bindings))
		close(driver.release)
		for range bindings {
			if err := <-results; err != nil {
				t.Fatalf("ResumeMonitorOwner() error = %v", err)
			}
		}
	})
}

func TestManagerSpawnReportsTheExhaustedBudget(t *testing.T) {
	t.Parallel()

	t.Run("Should name the cap and free the slot when a live child stops", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{
			MaxChildren: 1,
			MaxDepth:    1,
		})
		cleanupSessionStop(t, h, parent.ID)
		spawn := func() (*Session, error) {
			return h.manager.Spawn(testutil.Context(t), &SpawnOpts{
				ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Minute,
			})
		}
		first, err := spawn()
		if err != nil {
			t.Fatalf("Spawn(first) error = %v", err)
		}

		_, err = spawn()
		limit, ok := errors.AsType[*SpawnLimitError](err)
		if !ok || !errors.Is(err, ErrSpawnLimitExceeded) {
			t.Fatalf("Spawn(over budget) error = %T %v, want *SpawnLimitError", err, err)
		}
		if *limit != (SpawnLimitError{Limit: SpawnLimitMaxChildren, Max: 1, Live: 1, Scope: parent.ID}) {
			t.Fatalf("limit = %#v, want max_children 1 with one live child", *limit)
		}

		if err := h.manager.Stop(testutil.Context(t), first.ID); err != nil {
			t.Fatalf("Stop(first) error = %v", err)
		}
		second, err := spawn()
		if err != nil {
			t.Fatalf("Spawn(after stop) error = %v, want the stopped child's slot released", err)
		}
		cleanupSessionStop(t, h, second.ID)
	})

	t.Run("Should name max_depth, not the child cap, when a spawned child spawns", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		parent := createSpawnParent(t, h, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{})
		cleanupSessionStop(t, h, parent.ID)
		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn(child of unset budget) error = %v, want the default budget to admit it", err)
		}
		cleanupSessionStop(t, h, child.ID)

		_, err = h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: child.ID, AgentName: "coder", TTL: time.Minute,
		})
		depth, ok := errors.AsType[*SpawnDepthError](err)
		if !ok || !errors.Is(err, ErrSpawnLimitExceeded) {
			t.Fatalf("Spawn(grandchild) error = %T %v, want *SpawnDepthError", err, err)
		}
		if *depth != (SpawnDepthError{Parent: child.ID, ChildDepth: 2, Max: store.DefaultSpawnMaxDepth}) {
			t.Fatalf("depth = %#v, want child depth 2 over max_depth 1", *depth)
		}
		if !strings.Contains(err.Error(), "max_depth 1") || strings.Contains(err.Error(), SpawnLimitMaxChildren) {
			t.Fatalf("Spawn(grandchild) error text = %q, want max_depth without max_children", err.Error())
		}
		if !strings.Contains(depth.Recovery(), "compozy__subagent_delegate") {
			t.Fatalf("Recovery() = %q, want the subagent path", depth.Recovery())
		}

		childInfo, err := h.manager.Status(testutil.Context(t), child.ID)
		if err != nil {
			t.Fatalf("Status(child) error = %v", err)
		}
		allowance, err := h.manager.ChildSpawnAllowance(testutil.Context(t), childInfo)
		if err != nil || allowance.Allowed || allowance.GovernedDepth != 1 ||
			!strings.Contains(allowance.BlockedReason, "compozy__subagent_delegate") {
			t.Fatalf("ChildSpawnAllowance(child) = %#v, %v; want blocked at governed depth 1", allowance, err)
		}
		parentInfo, err := h.manager.Status(testutil.Context(t), parent.ID)
		if err != nil {
			t.Fatalf("Status(parent) error = %v", err)
		}
		allowance, err = h.manager.ChildSpawnAllowance(testutil.Context(t), parentInfo)
		if err != nil || !allowance.Allowed || allowance.GovernedDepth != 0 ||
			allowance.Budget.MaxChildren != store.DefaultSpawnMaxChildren {
			t.Fatalf("ChildSpawnAllowance(parent) = %#v, %v; want the default budget at depth 0", allowance, err)
		}
	})

	t.Run("Should apply the configured default cap to a session without a stored cap", func(t *testing.T) {
		t.Parallel()

		const configuredMax = 2
		h := newHarness(t, WithSpawnMaxChildren(configuredMax))
		root := createSession(t, h)
		cleanupSessionStop(t, h, root.ID)
		spawn := func() (*Session, error) {
			return h.manager.Spawn(testutil.Context(t), &SpawnOpts{
				ParentSessionID: root.ID, AgentName: "coder", TTL: time.Minute,
			})
		}
		for i := range configuredMax {
			child, err := spawn()
			if err != nil {
				t.Fatalf("Spawn(child %d) error = %v", i, err)
			}
			cleanupSessionStop(t, h, child.ID)
			if got := LineageSpawnBudget(child.Info().Lineage).MaxChildren; got != configuredMax {
				t.Fatalf("child %d stored max_children = %d, want the configured %d", i, got, configuredMax)
			}
		}

		_, err := spawn()
		limit, ok := errors.AsType[*SpawnLimitError](err)
		if !ok || limit.Limit != SpawnLimitMaxChildren || limit.Max != configuredMax || !limit.DefaultCap {
			t.Fatalf("Spawn(over configured cap) error = %T %v, want default max_children %d", err, err, configuredMax)
		}
		rootInfo, err := h.manager.Status(testutil.Context(t), root.ID)
		if err != nil {
			t.Fatalf("Status(root) error = %v", err)
		}
		allowance, err := h.manager.ChildSpawnAllowance(testutil.Context(t), rootInfo)
		if err != nil || allowance.Budget.MaxChildren != configuredMax {
			t.Fatalf("ChildSpawnAllowance(root) = %#v, %v; want max_children %d", allowance, err, configuredMax)
		}
	})

	t.Run("Should name the roles.coordinator key when a coordinator exhausts a cap", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			budget    store.SessionSpawnBudget
			wantLimit string
			wantKey   string
		}{
			{
				name:      "max_children",
				budget:    store.SessionSpawnBudget{MaxChildren: 1},
				wantLimit: SpawnLimitMaxChildren,
				wantKey:   coordinatorMaxChildrenConfigKey,
			},
			{
				name:      "max_active_per_workspace",
				budget:    store.SessionSpawnBudget{MaxChildren: 5, MaxActivePerWorkspace: 1},
				wantLimit: SpawnLimitMaxActivePerWorkspace,
				wantKey:   coordinatorMaxActiveConfigKey,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				h := newHarness(t)
				ttl := time.Now().UTC().Add(time.Hour)
				coordinator, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
					AgentName: "coder", Name: "coordinator", Workspace: h.workspaceID, Type: SessionTypeCoordinator,
					Lineage: &store.SessionLineage{
						SpawnRole: string(SessionTypeCoordinator), TTLExpiresAt: &ttl, SpawnBudget: tt.budget,
					},
				}))
				if err != nil {
					t.Fatalf("Create(coordinator) error = %v", err)
				}
				cleanupSessionStop(t, h, coordinator.ID)
				spawn := func() (*Session, error) {
					return h.manager.Spawn(testutil.Context(t), &SpawnOpts{
						ParentSessionID: coordinator.ID, AgentName: "coder", TTL: time.Minute,
					})
				}
				first, err := spawn()
				if err != nil {
					t.Fatalf("Spawn(first) error = %v", err)
				}
				cleanupSessionStop(t, h, first.ID)

				_, err = spawn()
				limit, ok := errors.AsType[*SpawnLimitError](err)
				if !ok || limit.Limit != tt.wantLimit || limit.ConfigKey != tt.wantKey {
					t.Fatalf("Spawn(over cap) error = %T %v, want %s set by %s", err, err, tt.wantLimit, tt.wantKey)
				}
				if !strings.Contains(limit.Recovery(), tt.wantKey) {
					t.Fatalf("Recovery() = %q, want %s", limit.Recovery(), tt.wantKey)
				}
			})
		}
	})

	t.Run("Should call only an unset cap the default", func(t *testing.T) {
		t.Parallel()

		explicit := &SpawnLimitError{Limit: SpawnLimitMaxChildren, Max: 1}
		unset := &SpawnLimitError{Limit: SpawnLimitMaxChildren, Max: 5, DefaultCap: true}
		if strings.Contains(explicit.Recovery(), "default") || !strings.Contains(unset.Recovery(), "default") {
			t.Fatalf("Recovery() explicit = %q, unset = %q; want default wording only when unset",
				explicit.Recovery(), unset.Recovery())
		}
		if strings.Contains(explicit.Recovery(), sessionSpawnMaxChildrenKey) ||
			!strings.Contains(unset.Recovery(), sessionSpawnMaxChildrenKey) ||
			strings.Contains(unset.Recovery(), coordinatorMaxChildrenConfigKey) {
			t.Fatalf("Recovery() explicit = %q, unset = %q; want only the unset cap to name %s",
				explicit.Recovery(), unset.Recovery(), sessionSpawnMaxChildrenKey)
		}
	})
}

func TestSideSpawnRefusals(t *testing.T) {
	t.Parallel()
	t.Run("Should reject workers and inactive delegation but allow helpers", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "spawn-parent")
		// UT-085
		if _, err := h.manager.Spawn(
			t.Context(),
			&SpawnOpts{ParentSessionID: side.ID, AgentName: "coder", TTL: time.Minute},
		); !errors.Is(
			err,
			ErrSideSpawnUnsupported,
		) {
			t.Fatalf("side spawn=%v", err)
		}
		service := &subagentService{runtime: managerSubagentRuntime{m: h.manager}}
		_, err := service.Delegate(
			t.Context(),
			SubagentRequest{
				Caller: SubagentCaller{
					WorkspaceID: h.workspaceID,
					SessionID:   side.ID,
					TurnID:      "side-turn",
					ToolCallID:  "delegate",
					AgentName:   "coder",
				},
				Task:           "Inspect this code",
				Title:          "Inspect code",
				Role:           "review",
				Target:         SubagentTarget{Agent: "coder"},
				Mode:           SubagentModeAsync,
				IdempotencyKey: "side-delegate",
			},
		)
		if !errors.Is(err, ErrSubagentParentNotActive) {
			t.Fatalf("side delegate=%v", err)
		}
		helperHarness := newHostedMCPHarness(t)
		main := createSpawnParent(t, helperHarness, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{})
		cleanupSessionStop(t, helperHarness, main.ID)
		parent := createSpawnParent(t, helperHarness, store.SessionPermissionPolicy{}, store.SessionSpawnBudget{})
		parent.mu.Lock()
		parent.Type = SessionTypeUser
		parent.Lineage = &store.SessionLineage{
			Kind: store.LineageKindSide, ParentSessionID: main.ID, RootSessionID: main.ID,
			SpawnDepth: 1, OriginAgentName: main.AgentName,
		}
		parent.mu.Unlock()
		helper, err := helperHarness.manager.Spawn(t.Context(), &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", SpawnRole: SpawnRoleAutoTitle, TTL: time.Minute,
		})
		if err != nil {
			t.Fatalf("auto-title from side: %v", err)
		}
		cleanupSessionStop(t, helperHarness, helper.ID)
		cleanupSessionStop(t, helperHarness, parent.ID)
		if !spawnStartCall(t, helperHarness, helper.ID).InputOnly || !helper.Info().VerdictOnly {
			t.Fatal("helper did not use input-only runtime")
		}
	})
}
