package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/api/core"

	"github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

// Canonical suite: daemon translation from resolved workspaces into the worktree domain.
func TestDaemonWorktreeWorkspaceResolver(t *testing.T) {
	t.Parallel()

	homePaths, err := config.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	workspaceRoot := t.TempDir()
	worktreesRoot := filepath.Join(t.TempDir(), "workspace-worktrees")
	resolvedConfig := config.DefaultWithHome(homePaths)
	resolvedConfig.Worktrees.Root = worktreesRoot
	resolvedConfig.Worktrees.SetupCommand = "bun install"
	resolvedConfig.Worktrees.TeardownCommand = "global-cleanup"
	resolved := workspacepkg.ResolvedWorkspace{
		ID: "ws-resolved", Name: "Resolved", RootDir: workspaceRoot,
		Config: resolvedConfig,
	}
	archivedAt := time.Unix(1_700_000_000, 0).UTC()
	stub := &daemonWorktreeResolverStub{
		resolved: resolved,
		listed: []workspacepkg.Workspace{
			resolved.Workspace,
			{ID: "ws-other", Name: "Other", RootDir: t.TempDir()},
			{ID: "ws-archived", Name: "Archived", RootDir: t.TempDir(), ArchivedAt: &archivedAt},
		},
	}
	resolver := &daemonWorktreeWorkspaceResolver{resolver: stub, homePaths: homePaths}

	got, err := resolver.ResolveWorktreeWorkspace(t.Context(), resolved.ID, "")
	if err != nil {
		t.Fatalf("ResolveWorktreeWorkspace() error = %v", err)
	}
	if got.ID != resolved.ID || got.Root != workspaceRoot || got.WorktreesRoot != worktreesRoot ||
		got.Worktrees.SetupCommand != "bun install" {
		t.Fatalf("ResolveWorktreeWorkspace() = %#v, want resolved workspace overlay", got)
	}
	listed, err := resolver.ListWorktreeWorkspaces(t.Context())
	if err != nil {
		t.Fatalf("ListWorktreeWorkspaces() error = %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "ws-resolved" || listed[1].ID != "ws-other" {
		t.Fatalf("ListWorktreeWorkspaces() = %#v, want both registered roots", listed)
	}

	for _, command := range []string{"profile-cleanup", ""} {
		t.Run("Should resolve owner profile teardown including explicit empty command "+command, func(t *testing.T) {
			profileConfig := config.DefaultWithHome(homePaths)
			profileConfig.Worktrees.TeardownCommand = command
			profileConfig.Worktrees.TeardownTimeout = 3 * time.Second
			profileStub := &daemonWorktreeResolverStub{resolved: resolved, profiled: workspacepkg.ResolvedWorkspace{
				ID: resolved.ID, Name: resolved.Name, RootDir: workspaceRoot, Config: profileConfig,
			}}
			profileResolver := &daemonWorktreeWorkspaceResolver{resolver: profileStub, homePaths: homePaths,
				profileNames: loopProfileNameResolverStub{"profile-owner": "owner"}}
			got, err := profileResolver.ResolveWorktreeWorkspace(t.Context(), resolved.ID, "profile-owner")
			if err != nil || profileStub.profileName != "owner" || got.Root != workspaceRoot ||
				got.Worktrees.TeardownCommand != command || got.Worktrees.TeardownTimeout != 3*time.Second {
				t.Fatalf("owner profile workspace = %#v, profile = %q, error = %v", got, profileStub.profileName, err)
			}
		})
	}

	t.Run(
		"Should discover profile trash roots including archived owners without resolving mutation authority",
		func(t *testing.T) {
			t.Parallel()
			paths, err := config.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			profileRoot := filepath.Join(t.TempDir(), "profile-worktrees")
			for _, layer := range []struct {
				scope              config.WriteScope
				profile, worktrees string
			}{
				{scope: config.WriteScopeUser, worktrees: worktreesRoot},
				{scope: config.WriteScopeProfile, profile: "archived-owner", worktrees: profileRoot},
			} {
				target, err := config.ResolveConfigWriteTarget(paths, root, layer.scope, layer.profile)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := config.EditConfigOverlay(paths, root, target, func(editor *config.OverlayEditor) error {
					return editor.SetValue([]string{"worktrees", "root"}, layer.worktrees)
				}); err != nil {
					t.Fatal(err)
				}
			}
			profileStub := &daemonWorktreeResolverStub{
				listed: []workspacepkg.Workspace{{ID: resolved.ID, Name: resolved.Name, RootDir: root}},
			}
			profileResolver := &daemonWorktreeWorkspaceResolver{
				resolver: profileStub, homePaths: paths,
				trashProfiles: func(context.Context) ([]profilepkg.Profile, error) {
					return []profilepkg.Profile{
						{ID: "profile-old", Name: "archived-owner", State: profilepkg.StateArchived},
					}, nil
				},
			}
			roots, err := profileResolver.ListWorktreeTrashRoots(t.Context())
			if err != nil || len(roots) != 2 || profileStub.profileName != "" {
				t.Fatalf("trash roots = %#v, profile = %q, error = %v", roots, profileStub.profileName, err)
			}
			found := map[string]bool{}
			for _, root := range roots {
				found[root] = true
			}
			if !found[worktreesRoot] || !found[profileRoot] {
				t.Fatalf("trash roots = %#v, want default and archived-profile roots", roots)
			}
			profileStub.profileName = ""
			listed, err := profileResolver.ListWorktreeWorkspaces(t.Context())
			if err != nil || len(listed) != 1 || profileStub.profileName != "" || listed[0].WorktreesRoot != "" {
				t.Fatalf("metadata listing unexpectedly resolved configuration: %#v, %v", listed, err)
			}
		},
	)

	empty := &daemonWorktreeWorkspaceResolver{homePaths: homePaths}
	if _, err := empty.ResolveWorktreeWorkspace(t.Context(), "missing", ""); !errors.Is(
		err, worktree.ErrNotFound,
	) {
		t.Fatalf("ResolveWorktreeWorkspace(nil) error = %v, want ErrNotFound", err)
	}
}

func TestDaemonWorktreeHookDispatcher(t *testing.T) {
	t.Parallel()

	t.Run("Should let the profile of a discovered checkout refuse its removal", func(t *testing.T) {
		t.Parallel()
		var seen []hookspkg.WorktreePreRemovePayload
		hooks := hookspkg.NewHooks(
			hookspkg.WithLogger(discardLogger()),
			hookspkg.WithNativeDeclarations([]hookspkg.HookDecl{{
				Name: "keep-checkouts", Event: hookspkg.HookWorktreePreRemove, Mode: hookspkg.HookModeSync,
				HookPlacement: &hookspkg.HookPlacement{ProfileID: "profile-marketing"},
				ExecutorKind:  hookspkg.HookExecutorNative,
			}}),
			hookspkg.WithExecutorResolver(func(hookspkg.HookDecl) (hookspkg.Executor, error) {
				return hookspkg.NewTypedNativeExecutor(func(
					_ context.Context, _ hookspkg.RegisteredHook, payload hookspkg.WorktreePreRemovePayload,
				) (hookspkg.WorktreeControlPatch, error) {
					seen = append(seen, payload)
					return hookspkg.WorktreeControlPatch{Deny: true, DenyReason: "kept for review"}, nil
				}), nil
			}),
		)
		t.Cleanup(hooks.Close)
		if err := hooks.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		dispatcher := daemonWorktreeHookDispatcher{hooks: hooks}
		for _, tc := range []struct {
			profileID string
			denied    bool
		}{
			{profileID: "profile-marketing", denied: true},
			{profileID: store.DefaultProfileID},
		} {
			verdict, err := dispatcher.DispatchWorktreeHook(t.Context(), worktree.HookRequest{
				Event: worktree.EventPreRemove,
				Payload: worktree.HookPreRemovePayload{
					Worktree:   worktree.HookWorktree{ProfileID: tc.profileID, WorkspaceID: "ws-1", Name: "stray"},
					Discovered: true,
				},
			})
			if err != nil || verdict.Denied != tc.denied {
				t.Fatalf("DispatchWorktreeHook(%s) = %#v, %v, want denied %t", tc.profileID, verdict, err, tc.denied)
			}
		}
		if len(seen) != 1 || !seen[0].Discovered || seen[0].Worktree.Name != "stray" {
			t.Fatalf("pre-remove payloads = %#v, want one discovered checkout", seen)
		}
	})
}

func TestDaemonExecutionWorktreesResolveServiceAfterConsumerBoot(t *testing.T) {
	t.Parallel()

	var current executionWorktreeService
	resolver := daemonExecutionWorktrees{lookup: func() executionWorktreeService { return current }}
	if _, err := resolver.MaterializeForRun(
		t.Context(),
		"ws-late",
		worktree.RunWorktreeRequest{TaskSlug: "late", RunID: "run-late"},
	); !errors.Is(err, worktree.ErrPerRunMaterialization) {
		t.Fatalf("MaterializeForRun(before boot) error = %v, want %v", err, worktree.ErrPerRunMaterialization)
	}

	backing := &recordingTaskBridgeWorktrees{materialized: &worktree.Worktree{
		ID: "wt-late", WorkspaceID: "ws-late", RunID: "run-late",
	}}
	current = backing
	item, err := resolver.MaterializeForRun(
		t.Context(),
		"ws-late",
		worktree.RunWorktreeRequest{TaskSlug: "late", RunID: "run-late"},
	)
	if err != nil {
		t.Fatalf("MaterializeForRun(after boot) error = %v", err)
	}
	if item == nil || item.ID != "wt-late" || len(backing.materializeCalls) != 1 {
		t.Fatalf(
			"MaterializeForRun(after boot) = %#v calls=%#v, want late-bound service",
			item,
			backing.materializeCalls,
		)
	}
}

func TestDaemonForgeRuntimeErrorTranslation(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the disabled provider cause from runtime selection", func(t *testing.T) {
		t.Parallel()
		manager := extensionpkg.NewManager(nil)
		_, err := manager.ForgeStatus(
			t.Context(),
			extensioncontract.ForgeStatusRequest{RemoteURLs: []string{"https://github.com/acme/repo"}, Branch: "topic"},
		)
		mapped := mapForgeRuntimeError(err)
		if !errors.Is(mapped, worktree.ErrForgeUnavailable) ||
			worktree.ForgeFailureCause(mapped) != "provider_disabled" {
			t.Fatalf("disabled provider=%v", mapped)
		}
	})

	t.Run("Should preserve unavailable extension errors as forge unavailable", func(t *testing.T) {
		t.Parallel()

		err := mapForgeRuntimeError(fmt.Errorf("provider absent: %w", toolspkg.ErrToolUnavailable))
		if !errors.Is(err, worktree.ErrForgeUnavailable) || errors.Is(err, worktree.ErrForge) {
			t.Fatalf("mapForgeRuntimeError(unavailable) = %v, want only ErrForgeUnavailable", err)
		}
	})

	t.Run("Should classify other extension failures as forge errors", func(t *testing.T) {
		t.Parallel()

		err := mapForgeRuntimeError(errors.New("provider protocol failed"))
		if !errors.Is(err, worktree.ErrForge) || errors.Is(err, worktree.ErrForgeUnavailable) {
			t.Fatalf("mapForgeRuntimeError(protocol) = %v, want only ErrForge", err)
		}
	})

	t.Run("Should classify transient provider causes as forge errors", func(t *testing.T) {
		t.Parallel()
		for _, cause := range []string{"rate_limited", "credential_expired"} {
			t.Run("Should classify "+cause, func(t *testing.T) {
				t.Parallel()
				if got := forgeFailureKind(cause); !errors.Is(got, worktree.ErrForge) {
					t.Fatalf("forgeFailureKind(%q) = %v, want ErrForge", cause, got)
				}
			})
		}
	})
}

func TestDaemonSessionWorktreeResolver(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve only ready attached worktrees", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		var gotWorkspace, gotRef string
		resolver := daemonSessionWorktreeResolver{lookup: func() sessionWorktreeLookup {
			return sessionWorktreeLookupFunc(
				func(_ context.Context, workspaceID, ref string) (*worktree.Worktree, error) {
					gotWorkspace, gotRef = workspaceID, ref
					return &worktree.Worktree{
						ID:          "wt-ready",
						WorkspaceID: workspaceID,
						Path:        root,
						State:       worktree.StateReady,
					}, nil
				},
			)
		}}

		id, gotRoot, err := resolver.ResolveSessionWorktree(t.Context(), " ws-1 ", " wt-ref ")
		if err != nil {
			t.Fatalf("ResolveSessionWorktree(ready) error = %v", err)
		}
		if id != "wt-ready" || gotRoot != root || gotWorkspace != "ws-1" || gotRef != "wt-ref" {
			t.Fatalf(
				"ResolveSessionWorktree(ready) = (%q, %q), lookup (%q, %q)",
				id,
				gotRoot,
				gotWorkspace,
				gotRef,
			)
		}
	})

	for _, test := range []struct {
		name        string
		state       worktree.State
		getErr      error
		path        string
		createError string
		wantErr     error
		wantDetail  string
	}{
		{name: "unknown", getErr: worktree.ErrNotFound, wantErr: worktree.ErrNotFound},
		{name: "pending", state: worktree.StatePending, wantErr: worktree.ErrNotReady},
		{
			name: "failed", state: worktree.StateFailed, createError: "checkout phase failed: timed out",
			wantErr: worktree.ErrNotReady, wantDetail: "creation failed (checkout phase failed: timed out)",
		},
		{name: "removing", state: worktree.StateRemoving, wantErr: worktree.ErrNotReady},
		{name: "missing", state: worktree.StateMissing, wantErr: worktree.ErrMissing},
		{name: "removed", state: worktree.StateRemoved, wantErr: worktree.ErrMissing},
		{name: "ready with vanished path", state: worktree.StateReady, path: filepath.Join(t.TempDir(), "gone"), wantErr: worktree.ErrMissing},
	} {
		t.Run("Should classify "+test.name+" deterministically", func(t *testing.T) {
			t.Parallel()

			resolver := daemonSessionWorktreeResolver{lookup: func() sessionWorktreeLookup {
				return sessionWorktreeLookupFunc(func(context.Context, string, string) (*worktree.Worktree, error) {
					if test.getErr != nil {
						return nil, test.getErr
					}
					return &worktree.Worktree{
						ID: "wt-target", Path: test.path, State: test.state, CreateError: test.createError,
					}, nil
				})
			}}
			_, _, err := resolver.ResolveSessionWorktree(t.Context(), "ws-1", "target")
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("ResolveSessionWorktree(%s) error = %v, want %v", test.name, err, test.wantErr)
			}
			if test.wantDetail != "" && !strings.Contains(err.Error(), test.wantDetail) {
				t.Fatalf("ResolveSessionWorktree(%s) error = %v, want detail %q", test.name, err, test.wantDetail)
			}
		})
	}
}

func TestDaemonWorktreeAdaptersGuardTypedNilService(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	state := &bootState{}

	resolver := daemonSessionWorktreeResolver{state: state}
	if _, _, err := resolver.ResolveSessionWorktree(ctx, "ws-1", "target"); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("ResolveSessionWorktree(nil state.worktrees) error = %v, want unavailable error", err)
	}
	if _, _, err := resolver.ResolveSessionWorktreeForProfile(ctx, "profile-1", "ws-1", "target"); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("ResolveSessionWorktreeForProfile(nil state.worktrees) error = %v, want unavailable error", err)
	}
	if _, _, _, err := resolver.AcquireSessionWorktreeBinding(ctx, "ws-1", "target", "sess-1"); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("AcquireSessionWorktreeBinding(nil state.worktrees) error = %v, want unavailable error", err)
	}
	if _, err := resolver.AcquireSessionWorktreeUnbinding(ctx, "ws-1", "target", "sess-1"); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("AcquireSessionWorktreeUnbinding(nil state.worktrees) error = %v, want unavailable error", err)
	}
	if _, err := resolver.InspectProfileMoveWorktree(ctx, "ws-1", "wt-1"); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("InspectProfileMoveWorktree(nil state.worktrees) error = %v, want unavailable error", err)
	}

	execWorktrees := executionWorktreesForState(state)
	if _, err := execWorktrees.Get(ctx, "ws-1", "wt-1"); !errors.Is(err, worktree.ErrNotFound) {
		t.Fatalf("executionWorktreesForState.Get(nil state.worktrees) error = %v, want %v", err, worktree.ErrNotFound)
	}
	if _, _, err := execWorktrees.AcquireUsage(ctx, "ws-1", "wt-1"); !errors.Is(err, worktree.ErrNotFound) {
		t.Fatalf(
			"executionWorktreesForState.AcquireUsage(nil state.worktrees) error = %v, want %v",
			err,
			worktree.ErrNotFound,
		)
	}
	if _, err := execWorktrees.MaterializeForRun(
		ctx,
		"ws-1",
		worktree.RunWorktreeRequest{TaskSlug: "task", RunID: "run-1"},
	); !errors.Is(err, worktree.ErrPerRunMaterialization) {
		t.Fatalf(
			"executionWorktreesForState.MaterializeForRun(nil state.worktrees) error = %v, want %v",
			err,
			worktree.ErrPerRunMaterialization,
		)
	}
	if err := execWorktrees.RollbackRunMaterialization(ctx, "ws-1", "wt-1", "run-1"); !errors.Is(
		err,
		worktree.ErrPerRunMaterialization,
	) {
		t.Fatalf(
			"executionWorktreesForState.RollbackRunMaterialization(nil state.worktrees) error = %v, want %v",
			err,
			worktree.ErrPerRunMaterialization,
		)
	}
}

func TestWorktreeTurnRefreshNotifier(t *testing.T) {
	t.Parallel()

	refresher := &recordingTurnWorktreeRefresher{}
	notify := worktreeTurnRefreshNotifier(
		turnWorktreeSessionReader{info: &session.Info{
			ID: "sess-bound", WorkspaceID: "ws-bound", WorktreeID: "wt-bound",
		}},
		refresher,
		nil,
	)
	notify(t.Context(), session.PromptRunIdentity{SessionID: "sess-bound"})
	if refresher.workspaceID != "ws-bound" || refresher.worktreeID != "wt-bound" || !refresher.refresh {
		t.Fatalf(
			"Status() = workspace %q worktree %q refresh %v, want exact bound worktree refresh",
			refresher.workspaceID,
			refresher.worktreeID,
			refresher.refresh,
		)
	}
}

type turnWorktreeSessionReader struct {
	info *session.Info
}

func (r turnWorktreeSessionReader) Status(context.Context, string) (*session.Info, error) {
	return r.info, nil
}

type recordingTurnWorktreeRefresher struct {
	workspaceID string
	worktreeID  string
	refresh     bool
}

func (r *recordingTurnWorktreeRefresher) Status(
	_ context.Context,
	workspaceID string,
	worktreeID string,
	refresh bool,
) (*worktree.Status, error) {
	r.workspaceID = workspaceID
	r.worktreeID = worktreeID
	r.refresh = refresh
	return &worktree.Status{WorktreeID: worktreeID}, nil
}

// profileMoveWorktreeStub records the worktree calls a session move makes and fails
// the ones a case scripts.
type profileMoveWorktreeStub struct {
	item       worktree.Worktree
	getErr     error
	status     worktree.Status
	refreshes  []bool
	removeErrs []error
	removes    int
	createErrs []error
	creates    []worktree.CreateOptions
	ignored    worktree.IgnoredMoveInventory
	filesErr   error
	fileCalls  []string
	// regenerable is the folder list that the last count or copy received.
	regenerable []string
}

func (s *profileMoveWorktreeStub) MeasureKeptFiles(
	_ context.Context, _, worktreeID string, regenerable []string,
) (worktree.IgnoredMoveInventory, error) {
	s.fileCalls, s.regenerable = append(s.fileCalls, "measure "+worktreeID), regenerable
	return s.ignored, s.filesErr
}

func (s *profileMoveWorktreeStub) KeepFiles(
	_ context.Context, _, worktreeID, key string, regenerable []string,
) error {
	s.fileCalls, s.regenerable = append(s.fileCalls, "keep "+worktreeID+" "+key), regenerable
	return s.filesErr
}

func (s *profileMoveWorktreeStub) PlaceKeptFiles(_ context.Context, _, worktreeID, key string) error {
	s.fileCalls = append(s.fileCalls, "place "+worktreeID+" "+key)
	return s.filesErr
}

func (s *profileMoveWorktreeStub) ListKeptFiles() ([]string, error) {
	return []string{"wt-kept"}, s.filesErr
}

func (s *profileMoveWorktreeStub) DropKeptFiles(key string) error {
	s.fileCalls = append(s.fileCalls, "drop "+key)
	return s.filesErr
}

func (s *profileMoveWorktreeStub) Get(context.Context, string, string) (*worktree.Worktree, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	item := s.item
	return &item, nil
}

func (s *profileMoveWorktreeStub) Status(_ context.Context, _, _ string, refresh bool) (*worktree.Status, error) {
	s.refreshes = append(s.refreshes, refresh)
	status := s.status
	return &status, nil
}

func (s *profileMoveWorktreeStub) RemoveKeepingBranch(
	context.Context, string, string,
) (*worktree.RemovalRefusal, error) {
	s.removes++
	if len(s.removeErrs) == 0 {
		return nil, nil
	}
	err := s.removeErrs[0]
	s.removeErrs = s.removeErrs[1:]
	return nil, err
}

func (s *profileMoveWorktreeStub) Create(
	_ context.Context, workspaceID string, options worktree.CreateOptions,
) (*worktree.Worktree, error) {
	s.creates = append(s.creates, options)
	if len(s.createErrs) > 0 {
		err := s.createErrs[0]
		s.createErrs = s.createErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	return &worktree.Worktree{
		ID: "wt-new", WorkspaceID: workspaceID, ProfileID: options.ProfileID, Path: "/worktrees/new",
		State: worktree.StateReady,
	}, nil
}

func TestDaemonProfileMoveWorktrees(t *testing.T) {
	t.Parallel()

	resolverFor := func(stub *profileMoveWorktreeStub) daemonSessionWorktreeResolver {
		return daemonSessionWorktreeResolver{lookup: func() sessionWorktreeLookup { return stub }}
	}

	t.Run("Should read the branch, head, and uncommitted files from a fresh status", func(t *testing.T) {
		t.Parallel()
		stub := &profileMoveWorktreeStub{
			item: worktree.Worktree{ID: "wt-src", Branch: "feat/old", State: worktree.StateReady},
			status: worktree.Status{
				Branch: new("feat/move"), HeadSHA: new("abc123"), Detached: new(false), DirtyFiles: new(3),
			},
		}
		checkout, err := resolverFor(stub).InspectProfileMoveWorktree(t.Context(), "ws", "wt-src")
		if err != nil {
			t.Fatalf("InspectProfileMoveWorktree() error = %v", err)
		}
		if checkout.Branch != "feat/move" || checkout.HeadSHA != "abc123" || checkout.DirtyFiles != 3 ||
			!checkout.Ready || len(stub.refreshes) != 1 || !stub.refreshes[0] {
			t.Fatalf("checkout = %#v refreshes = %v, want a refreshed status", checkout, stub.refreshes)
		}
	})

	t.Run("Should refuse to remove a checkout with uncommitted changes", func(t *testing.T) {
		t.Parallel()
		stub := &profileMoveWorktreeStub{removeErrs: []error{worktree.ErrDirtyRequiresForce}}
		err := resolverFor(stub).ReleaseProfileMoveWorktree(t.Context(), "ws", "wt-src")
		refusal, ok := errors.AsType[*session.ProfileMoveError](err)
		if !ok || refusal.Reason != session.ProfileMoveRefusalWorktreeDirty || stub.removes != 1 {
			t.Fatalf("release error = %v removals = %d, want one worktree_dirty refusal", err, stub.removes)
		}
	})

	t.Run("Should refuse ignored files that a move cannot copy", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name    string
			ignored worktree.IgnoredMoveInventory
			err     error
			want    []string
		}{
			{name: "within the limits", ignored: worktree.IgnoredMoveInventory{Count: 2, Bytes: worktree.KeptFilesMaxBytes}},
			{
				name:    "above the size limit",
				ignored: worktree.IgnoredMoveInventory{Count: 3, Bytes: worktree.KeptFilesMaxBytes + 1},
				want:    []string{"3 ignored paths", "10240 MiB", "session.move.ignored_regenerable"},
			},
			{
				name:    "counted in part",
				ignored: worktree.IgnoredMoveInventory{Count: 4, Bytes: 5 << 20, BytesPartial: true},
				want:    []string{"4 ignored paths", "at least 5 MiB"},
			},
			{name: "unreadable", err: errors.New("permission denied"), want: []string{"permission denied"}},
		} {
			stub := &profileMoveWorktreeStub{ignored: tt.ignored, filesErr: tt.err}
			err := resolverFor(stub).CheckProfileMoveFiles(t.Context(), "ws", "wt-src")
			if !slices.Contains(stub.regenerable, "node_modules") {
				t.Fatalf("%s: regenerable folders = %v, want the defaults", tt.name, stub.regenerable)
			}
			if len(tt.want) == 0 {
				if err != nil {
					t.Fatalf("%s: CheckProfileMoveFiles() error = %v", tt.name, err)
				}
				continue
			}
			refusal, ok := errors.AsType[*session.ProfileMoveError](err)
			if !ok || refusal.Reason != session.ProfileMoveRefusalWorktreeIgnoredFiles {
				t.Fatalf("%s: CheckProfileMoveFiles() error = %v, want worktree_ignored_files", tt.name, err)
			}
			for _, text := range tt.want {
				if !strings.Contains(refusal.Message, text) {
					t.Fatalf("%s: message = %q, want %q", tt.name, refusal.Message, text)
				}
			}
		}
	})

	t.Run("Should keep, return and delete the ignored files under the key of the move", func(t *testing.T) {
		t.Parallel()
		state := &bootState{}
		state.cfg.Session.Move.IgnoredRegenerable = []string{"cache"}
		stub := &profileMoveWorktreeStub{}
		resolver := daemonSessionWorktreeResolver{state: state, lookup: func() sessionWorktreeLookup { return stub }}
		keys, listErr := resolver.ListProfileMoveFiles(t.Context())
		if err := errors.Join(
			listErr,
			resolver.KeepProfileMoveFiles(t.Context(), "ws", "wt-src", "wt-target"),
			resolver.PlaceProfileMoveFiles(t.Context(), "ws", "wt-target", "wt-target"),
			resolver.DropProfileMoveFiles(t.Context(), "wt-target"),
		); err != nil {
			t.Fatalf("move files error = %v", err)
		}
		if want := []string{"keep wt-src wt-target", "place wt-target wt-target", "drop wt-target"}; !slices.Equal(
			stub.fileCalls, want,
		) || !slices.Equal(stub.regenerable, []string{"cache"}) || !slices.Equal(keys, []string{"wt-kept"}) {
			t.Fatalf("calls = %v, regenerable %v, keys %v", stub.fileCalls, stub.regenerable, keys)
		}
		stub.filesErr = errors.New("no space left on device")
		err := resolver.KeepProfileMoveFiles(t.Context(), "ws", "wt-src", "wt-target")
		refusal, ok := errors.AsType[*session.ProfileMoveError](err)
		if !ok || refusal.Reason != session.ProfileMoveRefusalWorktreeIgnoredFiles ||
			!strings.Contains(refusal.Message, "no space left on device") {
			t.Fatalf("KeepProfileMoveFiles() error = %v, want worktree_ignored_files with the cause", err)
		}
	})

	t.Run("Should check the branch out again and recreate it at the head when it is gone", func(t *testing.T) {
		t.Parallel()
		stub := &profileMoveWorktreeStub{createErrs: []error{worktree.ErrBaseRefNotFound}}
		checkout := session.ProfileMoveCheckout{Branch: "feat/move", HeadSHA: "abc123"}
		id, root, err := resolverFor(stub).CreateProfileMoveWorktree(
			t.Context(), "ws", "profile-work", "wt_chosen", checkout,
		)
		if err != nil || id != "wt-new" || root != "/worktrees/new" {
			t.Fatalf("CreateProfileMoveWorktree() = %q %q %v", id, root, err)
		}
		if len(stub.creates) != 2 || stub.creates[0].ExistingBranch != "feat/move" ||
			stub.creates[1].Branch != "feat/move" || stub.creates[1].BaseRef != "abc123" ||
			stub.creates[1].ProfileID != "profile-work" ||
			stub.creates[0].ID != "wt_chosen" || stub.creates[1].ID != "wt_chosen" {
			t.Fatalf("creates = %#v, want the existing branch, then the branch recreated at abc123, both "+
				"under the move's chosen id", stub.creates)
		}
	})

	t.Run("Should tell a never-created worktree from one whose checkout is gone", func(t *testing.T) {
		t.Parallel()
		_, err := resolverFor(&profileMoveWorktreeStub{getErr: worktree.ErrNotFound}).
			InspectProfileMoveWorktree(t.Context(), "ws", "wt_never")
		if !errors.Is(err, session.ErrProfileMoveWorktreeNotFound) {
			t.Fatalf("InspectProfileMoveWorktree(never created) error = %v, want ErrProfileMoveWorktreeNotFound", err)
		}
		tests := []struct {
			name string
			item worktree.Worktree
			gone bool
		}{
			{name: "removed", item: worktree.Worktree{State: worktree.StateRemoved}, gone: true},
			{name: "missing its path", item: worktree.Worktree{State: worktree.StateMissing}, gone: true},
			{name: "failed and rolled back", item: worktree.Worktree{State: worktree.StateFailed}, gone: true},
			{
				name: "failed with its rollback incomplete",
				item: worktree.Worktree{State: worktree.StateFailed, CreateRollbackError: "checkout left in place"},
			},
			{name: "dismissed after a removal", item: worktree.Worktree{State: worktree.StateDismissed}, gone: true},
			{
				name: "dismissed with its creation rollback incomplete",
				item: worktree.Worktree{State: worktree.StateDismissed, CreateRollbackError: "checkout left in place"},
			},
			{name: "pending", item: worktree.Worktree{State: worktree.StatePending}},
		}
		for _, tt := range tests {
			checkout, err := resolverFor(&profileMoveWorktreeStub{item: tt.item}).
				InspectProfileMoveWorktree(t.Context(), "ws", "wt_move")
			if err != nil || checkout.Gone != tt.gone || checkout.Ready {
				t.Fatalf("InspectProfileMoveWorktree(%s) = %#v, %v; want gone=%t", tt.name, checkout, err, tt.gone)
			}
		}
	})
}

type sessionWorktreeLookupFunc func(context.Context, string, string) (*worktree.Worktree, error)

func (f sessionWorktreeLookupFunc) Get(
	ctx context.Context,
	workspaceID string,
	ref string,
) (*worktree.Worktree, error) {
	return f(ctx, workspaceID, ref)
}

type daemonWorktreeResolverStub struct {
	resolveCalls, listCalls int
	resolveErr              error
	resolved                workspacepkg.ResolvedWorkspace
	profiled                workspacepkg.ResolvedWorkspace
	profileName             string
	listed                  []workspacepkg.Workspace
}

func (r *daemonWorktreeResolverStub) Resolve(
	context.Context,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	r.resolveCalls++
	if r.resolveErr != nil {
		err := r.resolveErr
		r.resolveErr = nil
		return workspacepkg.ResolvedWorkspace{}, err
	}
	return r.resolved, nil
}

func (r *daemonWorktreeResolverStub) ResolveForProfile(
	_ context.Context, _ string, profileName string,
) (workspacepkg.ResolvedWorkspace, error) {
	r.profileName = profileName
	return r.profiled, nil
}

func (r *daemonWorktreeResolverStub) ResolveOrRegister(
	context.Context,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	return r.resolved, nil
}

func (r *daemonWorktreeResolverStub) List(context.Context) ([]workspacepkg.Workspace, error) {
	r.listCalls++
	return append([]workspacepkg.Workspace(nil), r.listed...), nil
}

type daemonWorktreeRegistrationStub struct {
	daemonWorktreeResolverStub
	registrationCalls int
	registrationErr   error
	registered        workspacepkg.Workspace
}

func (r *daemonWorktreeRegistrationStub) ResolveRegistration(
	context.Context, string,
) (workspacepkg.Workspace, error) {
	r.registrationCalls++
	return r.registered, r.registrationErr
}

// Terminal root authority belongs to the daemon's active session/worktree binding.
func TestDaemonTerminalExecutionRoot(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"bound", "unbound", "another workspace", "foreign workspace", "foreign profile", "foreign run", "stale generation", "missing worktree", "mismatched worktree", "foreign worktree profile", "inactive run", "missing session", "pending worktree", "backend unavailable"} {
		t.Run("Should resolve or reject "+name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			info := &session.Info{
				ID:                "sess-a",
				WorkspaceID:       "ws-a",
				ProfileID:         "profile-a",
				WorktreeID:        "wt-a",
				RuntimeGeneration: 2,
			}
			active := session.PromptRunIdentity{
				SessionID:   info.ID,
				WorkspaceID: info.WorkspaceID,
				ProfileID:   info.ProfileID,
				RunID:       "run-a",
				Generation:  2,
			}
			actor := terminalpkg.Actor{
				Kind:       terminalpkg.ActorKindAgent,
				ID:         "agent-a",
				SessionID:  info.ID,
				ProfileID:  info.ProfileID,
				RunID:      active.RunID,
				Generation: 2,
			}
			switch name {
			case "unbound":
				info.WorktreeID = ""
			case "foreign workspace":
				active.WorkspaceID = "ws-b"
			case "foreign profile":
				actor.ProfileID = "profile-b"
			case "foreign run":
				actor.RunID = "run-b"
			case "stale generation":
				actor.Generation = 1
			}
			sessions := &fakeSessionManager{
				infos: []*session.Info{info},
				activePromptRunHook: func(context.Context, string) (session.PromptRunIdentity, error) {
					if name == "inactive run" {
						return session.PromptRunIdentity{}, session.ErrPromptNotActive
					}
					return active, nil
				},
			}
			if name == "missing session" {
				sessions.infos = nil
			}
			resolver := daemonSessionWorktreeResolver{lookup: func() sessionWorktreeLookup {
				return sessionWorktreeLookupFunc(func(_ context.Context, ws, ref string) (*worktree.Worktree, error) {
					if ws != "ws-a" || ref != "wt-a" {
						t.Fatalf("lookup = %q, %q", ws, ref)
					}
					if name == "missing worktree" {
						return nil, worktree.ErrMissing
					}
					id := ref
					if name == "mismatched worktree" {
						id = "wt-b"
					}
					profileID, state := "profile-a", worktree.StateReady
					if name == "foreign worktree profile" {
						profileID = "profile-b"
					}
					if name == "pending worktree" {
						state = worktree.StatePending
					}
					if name == "backend unavailable" {
						return nil, errors.New("private backend detail")
					}
					return &worktree.Worktree{
						ID:          id,
						WorkspaceID: ws,
						ProfileID:   profileID,
						Path:        root,
						State:       state,
					}, nil
				})
			}}
			destination := "ws-a"
			if name == "another workspace" {
				actor.Source = &terminalpkg.ActorSource{WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID}
				destination = "ws-b"
			}
			got, err := resolveTerminalExecutionRoot(t.Context(), sessions, resolver, destination, actor)
			switch name {
			case "bound":
				if err != nil || got != root {
					t.Fatalf("bound root = %q, %v", got, err)
				}
			case "unbound", "another workspace":
				if err != nil || got != "" {
					t.Fatalf("unbound root = %q, %v", got, err)
				}
			default:
				wantErr, wantCode := terminalpkg.ErrNotFound, terminalpkg.ErrorCodeNotFound
				switch name {
				case "stale generation", "inactive run":
					wantErr, wantCode = terminalpkg.ErrGenerationFenced, terminalpkg.ErrorCodeGenerationFenced
				case "missing worktree":
					wantErr, wantCode = worktree.ErrMissing, terminalpkg.ErrorCodeInvalidCwd
				case "pending worktree":
					wantErr, wantCode = worktree.ErrNotReady, terminalpkg.ErrorCodeInvalidCwd
				case "backend unavailable":
					wantErr, wantCode = terminalpkg.ErrServiceUnavailable, ""
				}
				if !errors.Is(err, wantErr) || got != "" {
					t.Fatalf("invalid binding root=%q error=%v, want %v", got, err, wantErr)
				}
				wantStatus := http.StatusNotFound
				switch wantCode {
				case terminalpkg.ErrorCodeGenerationFenced:
					wantStatus = http.StatusConflict
				case terminalpkg.ErrorCodeInvalidCwd:
					wantStatus = http.StatusUnprocessableEntity
				case "":
					wantStatus = http.StatusServiceUnavailable
				}
				status, _, _ := core.TerminalErrorStatus(err)
				if status != wantStatus {
					t.Fatalf("HTTP status = %d, want %d", status, wantStatus)
				}
				nativeErr := terminalToolError(toolspkg.ToolIDTerminalExec, err)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](nativeErr)
				wantNativeCode := toolspkg.ErrorCode(wantCode)
				if wantCode == "" {
					wantNativeCode = toolspkg.ErrorCodeUnavailable
				}
				if !ok || toolErr.Code != wantNativeCode {
					t.Fatalf("native error = %v, want %s", nativeErr, wantNativeCode)
				}
				if wantCode != "" {
					typed, ok := errors.AsType[*terminalpkg.Error](err)
					if !ok || typed.Code != wantCode {
						t.Fatalf("error=%v, want code %s", err, wantCode)
					}
				}
			}
		})
	}
}

// Canonical boot-worktree suite owns deferred journal recovery and cancellation with real SQLite/filesystem.
func TestDaemonManagedDeliveryRecovery(t *testing.T) {
	t.Parallel()
	// Invariant: restored inventory survives SQLite contention without duplicate receipts; shutdown joins retry.
	// Owner: daemon managed-delivery boot lifecycle; existing boot-worktree suite.
	for _, mode := range []string{"restore", "sqlite-busy", "initial-sqlite-busy", "shutdown", "boot-failure"} {
		t.Run("Should own deferred inventory recovery through "+mode, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), "compozy.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(testutil.Context(t)); err != nil {
					t.Errorf("close recovery fixture: %v", err)
				}
			})
			now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
			const workspaceID = "ws-inventory-retry"
			if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
				ID: workspaceID, Name: "Inventory retry", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
			item := worktree.Worktree{ID: "wt-inventory-retry", ProfileID: store.DefaultProfileID,
				WorkspaceID: workspaceID, Name: "inventory-retry", Path: t.TempDir(), State: worktree.StateReady,
				Origin: worktree.OriginManual, SetupState: worktree.SetupNone, CreatedAt: now, UpdatedAt: now}
			if err := db.Worktrees.Insert(ctx, item); err != nil {
				t.Fatal(err)
			}
			operation := worktree.ExitOperation{ID: "op-inventory-retry", ProfileID: item.ProfileID,
				WorkspaceID: workspaceID, WorktreeID: item.ID, Action: string(worktree.ExitActionDeliver),
				State: "running", StartedAt: now}
			if err := db.Worktrees.InsertExitOperation(ctx, operation); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			directory := filepath.Join(root, ".delivery")
			if err := os.WriteFile(directory, []byte("not a directory"), 0o600); err != nil {
				t.Fatal(err)
			}
			restoreInventory := func() {
				if err := os.Remove(directory); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(directory, 0o700); err != nil {
					t.Fatal(err)
				}
				data, err := json.Marshal(struct {
					Version     int               `json:"version"`
					OperationID string            `json:"operation_id"`
					Item        worktree.Worktree `json:"worktree"`
					Phase       string            `json:"phase"`
				}{Version: 1, OperationID: operation.ID, Item: item, Phase: "completed"})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(directory, "restored.json"), data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "initial-sqlite-busy" {
				restoreInventory()
			}
			var events worktree.EventSink = db
			var busy *managedDeliveryBusyEvents
			var unlock func()
			if mode == "sqlite-busy" || mode == "initial-sqlite-busy" {
				busy, unlock = newManagedDeliveryBusyEvents(t, db)
				events = busy
			}
			service := worktree.NewService(db.Worktrees, nil,
				worktree.WithConfig(config.WorktreesConfig{}, root), worktree.WithEvents(events))
			state := &bootState{worktrees: service, logger: slog.Default()}
			cleanup := &bootCleanup{}
			if err := new(Daemon).bootManagedDeliveries(ctx, state, cleanup); err != nil {
				t.Fatalf("transient recovery failure must not abort boot: %v", err)
			}
			worker := state.runtimeWorkers.managedDeliveries
			if worker == nil {
				t.Fatal("deferred recovery lacks boot/shutdown ownership")
			}
			t.Cleanup(func() {
				stopCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
				defer cancel()
				if err := stopOwnedWorker(stopCtx, managedDeliveryRecoveryLabel, worker); err != nil {
					t.Errorf("stop recovery fixture: %v", err)
				}
			})
			if running, err := db.Worktrees.ListRunningExitOperations(ctx); err != nil || len(running) != 1 ||
				running[0].ID != operation.ID {
				t.Fatalf("transient recovery altered original receipt: %#v error=%v", running, err)
			}
			switch mode {
			case "shutdown":
				stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				workers := workerShutdown{ctx: stopCtx}
				state.runtimeWorkers.stop(&workers)
				var errs []error
				workers.wait(&errs)
				if err := errors.Join(errs...); err != nil {
					t.Fatal(err)
				}
			case "boot-failure":
				bootErr := errors.New("later boot step failed")
				cleanup.run(ctx, &bootErr)
			}
			if mode != "initial-sqlite-busy" {
				restoreInventory()
			}
			if busy != nil {
				select {
				case err := <-busy.contended:
					if contention, ok := errors.AsType[*store.WriteContentionError](
						err,
					); !ok || !store.IsSQLiteBusy(err) ||
						contention.Attempts < 1 {
						t.Fatalf("expected bounded real receipt SQLite contention: %v", err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("recovery never attempted the contended receipt")
				}
				if running, err := db.Worktrees.ListRunningExitOperations(
					ctx,
				); err != nil || len(running) != 1 ||
					running[0].ID != operation.ID {
					t.Fatalf("contention changed receipt: %#v error=%v", running, err)
				}
				unlock()
			}
			if mode != "restore" && mode != "sqlite-busy" && mode != "initial-sqlite-busy" {
				select {
				case <-worker.Stop():
				default:
					t.Fatal("shutdown returned before retry worker joined")
				}
				if running, err := db.Worktrees.ListRunningExitOperations(ctx); err != nil || len(running) != 1 {
					t.Fatalf("stopped worker recovered after cancellation: %#v error=%v", running, err)
				}
				return
			}
			waitForConditionWithin(t, "same receipt recovery after restored inventory", 5*time.Second, func() bool {
				running, err := db.Worktrees.ListRunningExitOperations(ctx)
				if err != nil {
					t.Error(err)
					return false
				}
				return len(running) == 0
			})
			summaries, err := db.ListEventSummaries(ctx, store.EventSummaryQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceID,
				WorktreeID: item.ID, Type: worktree.EventExitActionCompleted,
			})
			if err != nil || len(summaries) != 1 {
				t.Fatalf("restored receipt terminal event=%#v error=%v", summaries, err)
			}
			var payload worktree.ExitEventPayload
			if err := json.Unmarshal(summaries[0].Content, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.OperationID != operation.ID || payload.State != "completed" {
				t.Fatalf("recovery changed receipt identity: %#v", payload)
			}
		})
	}
}

// The real SQLite lock supplies the persistence-boundary failure without replacing recovery.
type managedDeliveryBusyEvents struct {
	*globaldb.GlobalDB
	contended chan error
	attempted bool
}

func (s *managedDeliveryBusyEvents) FinishExitOperationWithEvent(
	ctx context.Context, workspaceID, worktreeID, operationID, state string,
	finishedAt time.Time, event worktree.LifecycleEvent,
) (bool, error) {
	finished, err := s.GlobalDB.FinishExitOperationWithEvent(
		ctx, workspaceID, worktreeID, operationID, state, finishedAt, event,
	)
	if !s.attempted {
		s.attempted = true
		s.contended <- err
	}
	return finished, err
}

func newManagedDeliveryBusyEvents(t *testing.T, db *globaldb.GlobalDB) (*managedDeliveryBusyEvents, func()) {
	t.Helper()
	// Keep the real receipt connection deterministic while bounding only SQLite's per-attempt wait.
	db.DB().SetMaxOpenConns(1)
	db.DB().SetMaxIdleConns(1)
	if _, err := db.DB().ExecContext(t.Context(), "PRAGMA busy_timeout = 1"); err != nil {
		t.Fatal(err)
	}
	locker, err := sql.Open("sqlite", db.Path()+"?_pragma=busy_timeout(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := locker.Close(); err != nil {
			t.Error(err)
		}
	})
	conn, err := locker.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	unlock := sync.OnceFunc(func() {
		if _, err := conn.ExecContext(context.WithoutCancel(t.Context()), "ROLLBACK"); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(unlock)
	return &managedDeliveryBusyEvents{GlobalDB: db, contended: make(chan error, 1)}, unlock
}

// Invariant: the daemon adapter translates provisioning failures and only removes safe, unadmitted work.
// Owner: daemon worktree adapter; canonical worktree wiring suite (UT-038, UT-039).
func TestSubagentWorktreeAdapter(t *testing.T) {
	t.Parallel()
	for _, nested := range []bool{false, true} {
		name := "Should resolve omitted base from caller HEAD UT-020"
		if nested {
			name = "Should resolve nested caller HEAD UT-026"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc := &subagentWorktreeServiceStub{item: worktree.Worktree{Path: "/nested"}}
			req := session.SubagentWorktreeRequest{CallerPath: "/caller"}
			want := "/caller"
			if nested {
				req.CallerWorktreeID = "parent-wt"
				want = "/nested"
			}
			base, err := subagentWorktreeBase(t.Context(), svc, req)
			if err != nil || base != "caller-head" || svc.resolvedPath != want || svc.resolvedRef != "HEAD" {
				t.Fatal(base, err, svc.resolvedPath, svc.resolvedRef)
			}
		})
	}
	for _, state := range []worktree.State{worktree.StatePending, worktree.StateReady, worktree.StateRemoved, worktree.StateMissing, worktree.StateDismissed} {
		t.Run("Should find only live run materializations "+string(state), func(t *testing.T) {
			t.Parallel()
			svc := &subagentWorktreeServiceStub{
				items: []worktree.Worktree{{ID: "wt", RunID: "sub", Origin: worktree.OriginPerRun, State: state}},
			}
			adapter := daemonSubagentWorktrees{lookup: func() subagentWorktreeService { return svc }}
			got, err := adapter.FindByRun(t.Context(), "ws", "sub")
			want := state == worktree.StatePending || state == worktree.StateReady
			if err != nil || (got != nil) != want {
				t.Fatal(got, err)
			}
		})
	}
	t.Run("Should rollback failed setup and preserve hook denial identity", func(t *testing.T) {
		t.Parallel()
		service := &subagentWorktreeServiceStub{
			item:   worktree.Worktree{ID: "wt", SetupState: worktree.SetupFailed},
			status: worktree.Status{DirtyFiles: new(1)},
		}
		adapter := daemonSubagentWorktrees{lookup: func() subagentWorktreeService { return service }}
		req := session.SubagentWorktreeRequest{WorkspaceID: "ws", SubagentID: "sub", BaseRef: "main"}
		_, err := adapter.Provision(t.Context(), req)
		failure, ok := errors.AsType[*session.ErrSubagentIsolationFailed](err)
		if !ok || failure.Cause != "setup_failed" || service.rollbacks != 1 {
			t.Fatal(err, service.rollbacks)
		}
		service.provisionErr = worktree.ErrDeniedByHook
		_, err = adapter.Provision(t.Context(), req)
		if !errors.Is(err, worktree.ErrDeniedByHook) || !errors.Is(err, session.ErrSubagentCapabilityDenied) {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name                string
		dirty, ahead        int
		readError           string
		retained, wantError bool
	}{
		{name: "Should remove a clean checkout with zero commits"},
		{name: "Should retain dirty work", dirty: 1, retained: true},
		{name: "Should retain committed work", ahead: 1, retained: true},
		{name: "Should fail closed when Git cannot be read", readError: "unreadable", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc := &subagentWorktreeServiceStub{
				status: worktree.Status{DirtyFiles: new(tc.dirty), ReadError: tc.readError},
				ahead:  tc.ahead,
			}
			adapter := daemonSubagentWorktrees{lookup: func() subagentWorktreeService { return svc }}
			retained, err := adapter.SafeRollback(t.Context(), "ws", "wt", "sub", "creation-sha")
			if retained != tc.retained || (err != nil) != tc.wantError {
				t.Fatal(retained, err)
			}
			if (retained || err != nil) && svc.rollbacks != 0 {
				t.Fatal("unsafe rollback", svc.rollbacks)
			}
			if !retained && err == nil && svc.rollbacks != 1 {
				t.Fatal("missing rollback")
			}
		})
	}
	t.Run("Should observe against creation SHA and distinguish unknown from no PR", func(t *testing.T) {
		t.Parallel()
		svc := &subagentWorktreeServiceStub{
			status: worktree.Status{
				HeadSHA:     new("head"),
				DirtyFiles:  new(0),
				RefreshedAt: new(time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)),
			},
			ahead:    2,
			forgeErr: worktree.ErrForgeUnavailable,
		}
		adapter := daemonSubagentWorktrees{lookup: func() subagentWorktreeService { return svc }}
		facts := adapter.Observe(t.Context(), "ws", "wt", "creation-sha")
		if svc.base != "creation-sha" || facts.PRStatus != "unknown" || facts.CommitsAhead == nil ||
			*facts.CommitsAhead != 2 {
			t.Fatal(facts, svc.base)
		}
		svc.forgeErr = nil
		svc.forge = &worktree.ForgeStatus{}
		if facts := adapter.Observe(
			t.Context(),
			"ws",
			"wt",
			"creation-sha",
		); facts.PRStatus != "none" ||
			facts.PRNumber != nil {
			t.Fatal(facts)
		}
		svc.forge = &worktree.ForgeStatus{
			PRNumber: new(7),
			PRState:  new(" OPEN "),
			PRURL:    "https://example.test/pull/7",
			Draft:    new(true),
		}
		if facts := adapter.Observe(
			t.Context(),
			"ws",
			"wt",
			"creation-sha",
		); facts.PRStatus != "draft" || facts.PRNumber == nil ||
			*facts.PRNumber != 7 {
			t.Fatal(facts)
		}
		svc.status.ReadError = "failed"
		if facts := adapter.Observe(
			t.Context(),
			"ws",
			"wt",
			"creation-sha",
		); facts.HeadSHA != "" || facts.CommitsAhead != nil ||
			!facts.ObservedAt.IsZero() {
			t.Fatal(facts)
		}
	})
}

type subagentWorktreeServiceStub struct {
	subagentWorktreeService
	item                      worktree.Worktree
	status                    worktree.Status
	forge                     *worktree.ForgeStatus
	provisionErr, forgeErr    error
	ahead, rollbacks          int
	base                      string
	items                     []worktree.Worktree
	resolvedPath, resolvedRef string
}

var _ subagentWorktreeService = (*subagentWorktreeServiceStub)(nil)

func (s *subagentWorktreeServiceStub) ResolveCommit(_ context.Context, path, ref string) (string, error) {
	s.resolvedPath, s.resolvedRef = path, ref
	return "caller-head", nil
}

func (s *subagentWorktreeServiceStub) Get(context.Context, string, string) (*worktree.Worktree, error) {
	return &s.item, nil
}

func (s *subagentWorktreeServiceStub) List(context.Context, string, bool) (*worktree.Listing, error) {
	return &worktree.Listing{Worktrees: s.items}, nil
}

func (s *subagentWorktreeServiceStub) MaterializeForRun(
	context.Context,
	string,
	worktree.RunWorktreeRequest,
) (*worktree.Worktree, error) {
	return &s.item, s.provisionErr
}
func (s *subagentWorktreeServiceStub) RollbackRunMaterialization(context.Context, string, string, string) error {
	s.rollbacks++
	return nil
}
func (s *subagentWorktreeServiceStub) Status(context.Context, string, string, bool) (*worktree.Status, error) {
	return &s.status, nil
}
func (s *subagentWorktreeServiceStub) CommitsAheadOf(_ context.Context, _, _, base string) (int, error) {
	s.base = base
	return s.ahead, nil
}

func (s *subagentWorktreeServiceStub) ObserveForgeStatus(
	context.Context, string, string,
) (*worktree.ForgeStatus, error) {
	return s.forge, s.forgeErr
}

// heldGitRunner answers every origin read only after the channel closes.
type heldGitRunner chan struct{}

func (r heldGitRunner) Run(context.Context, string, ...string) ([]byte, []byte, error) {
	<-r
	return []byte("https://forge.test/acme/project.git"), nil, nil
}

// Invariant: only a named non-default branch is snapshotted, and readiness fails closed.
// Owner: daemon Git and forge adapters; canonical worktree composition suite.
func TestSessionPullRequestAdapters(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve missing roots once per scoped catalog operation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		registry, manager, query := runtimeCatalogFixture(ctx, t)
		if _, err := manager.CatalogFacets(ctx, query); err != nil {
			t.Fatal(err)
		}
		if registry.reads != len(query.WorkspaceIDs) {
			t.Fatalf("facet workspace reads = %d, want %d", registry.reads, len(query.WorkspaceIDs))
		}
		registry.reads = 0
		query.WorkspaceIDs = query.WorkspaceIDs[:2]
		if _, err := manager.ListPage(ctx, query); err != nil {
			t.Fatal(err)
		}
		if registry.reads != 0 {
			t.Fatalf("page workspace reads for cached missing roots = %d, want 0", registry.reads)
		}
		registry.reads = 0
		info := &session.Info{ID: "detail", WorkspaceID: query.WorkspaceIDs[0], ProfileID: store.DefaultProfileID}
		if err := manager.PopulateSessionRelations(ctx, info); err != nil {
			t.Fatal(err)
		}
		if registry.reads != 0 {
			t.Fatalf("detail workspace reads for cached missing root = %d, want 0", registry.reads)
		}
		// Restoring the directory on disk must clear the negative cache and resolve immediately.
		ws, err := registry.GlobalDB.GetWorkspace(ctx, query.WorkspaceIDs[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(ws.RootDir, 0o700); err != nil {
			t.Fatal(err)
		}
		registry.reads = 0
		if err := manager.PopulateSessionRelations(ctx, info); err != nil {
			t.Fatal(err)
		}
		if registry.reads != 1 {
			t.Fatalf("detail workspace reads after root restoration = %d, want 1", registry.reads)
		}
	})

	// Invariant: a catalog read needs only the validated root, so it never loads config, agents, or skills.
	t.Run("Should resolve catalog roots without loading workspace resources", func(t *testing.T) {
		t.Parallel()
		stub := &daemonWorktreeRegistrationStub{registered: workspacepkg.Workspace{ID: "ws", RootDir: t.TempDir()}}
		git, err := worktree.NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		prs := worktree.NewPullRequestService(t.Context(), nil, nil, git, nil)
		t.Cleanup(prs.Close)
		adapter := sessionPullRequestAdapter{service: prs, resolver: &daemonWorktreeWorkspaceResolver{
			resolver: stub, homePaths: testHomePaths(t),
		}}
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		keys, defaults := adapter.CatalogRepositories(t.Context(), scope, []string{"ws"})
		if keys["ws"] != "local:ws" || len(defaults["ws"]) == 0 {
			t.Fatalf("keys = %v, defaults = %v, want the registered root", keys, defaults)
		}
		if stub.registrationCalls != 1 || stub.resolveCalls != 0 {
			t.Fatalf("registration reads = %d, resource resolutions = %d, want 1 and 0",
				stub.registrationCalls, stub.resolveCalls)
		}
		stub.registrationErr = workspacepkg.ErrWorkspaceRootMissing
		if keys, _ = adapter.CatalogRepositories(t.Context(), scope, []string{"ws"}); len(keys) != 0 {
			t.Fatalf("missing root keys = %v, want none", keys)
		}
		if stub.registrationCalls != 2 || stub.resolveCalls != 0 {
			t.Fatalf("missing root read %d registrations and %d resources, want 2 and 0",
				stub.registrationCalls, stub.resolveCalls)
		}
	})

	t.Run("Should scope catalog roots and retry transient resolution without mixing repositories", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		root := t.TempDir()
		git, err := worktree.NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{
			{"init", "--initial-branch=main"},
			{"remote", "add", "origin", "https://forge.test/acme/project.git"},
			{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"},
		} {
			if _, _, err := git.Run(ctx, root, args...); err != nil {
				t.Fatal(err)
			}
		}
		stub := &daemonWorktreeResolverStub{
			resolved: workspacepkg.ResolvedWorkspace{ID: "ws", RootDir: root},
			listed:   []workspacepkg.Workspace{{ID: "ws", RootDir: root}, {ID: "@user"}, {}},
		}
		prs := worktree.NewPullRequestService(ctx, nil, nil, git, nil)
		t.Cleanup(prs.Close)
		adapter := sessionPullRequestAdapter{service: prs, resolver: &daemonWorktreeWorkspaceResolver{
			resolver: stub, homePaths: testHomePaths(t),
		}}
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		ids := []string{"ws", "", "@user", "ws"}
		adapter.CatalogRepositories(ctx, store.ReadScope{}, ids)
		adapter.CatalogRepositories(ctx, store.ReadScope{AllProfiles: true, ProfileID: store.DefaultProfileID}, nil)
		adapter.CatalogRepositories(ctx, scope, []string{})
		if stub.resolveCalls != 0 || stub.listCalls != 0 {
			t.Fatalf("invalid or empty scope resolved %d and listed %d", stub.resolveCalls, stub.listCalls)
		}
		keys, defaults := adapter.CatalogRepositories(ctx, scope, ids)
		if stub.resolveCalls != 1 || stub.listCalls != 0 || len(keys) != 1 || len(defaults) != 1 ||
			keys["ws"] != "forge.test/acme/project" || !slices.Equal(defaults["ws"], []string{"trunk"}) {
			t.Fatalf("scoped roots = %+v, keys = %v, defaults = %v", stub, keys, defaults)
		}
		keys, defaults = adapter.CatalogRepositories(ctx, store.ReadScope{AllProfiles: true}, nil)
		if stub.listCalls != 1 || len(keys) != 1 || len(defaults) != 1 ||
			keys["ws"] != "forge.test/acme/project" || !slices.Equal(defaults["ws"], []string{"trunk"}) {
			t.Fatalf("listed roots = %+v, keys = %v, defaults = %v", stub, keys, defaults)
		}
		stub.resolved.RootDir = t.TempDir()
		stub.resolveErr = errors.New("temporary registry failure")
		keys, defaults = adapter.CatalogRepositories(ctx, scope, []string{"ws"})
		if stub.resolveCalls != 3 || keys["ws"] != "local:ws" ||
			!slices.Equal(defaults["ws"], []string{"main", "master"}) {
			t.Fatalf("retried roots = %+v, keys = %v, defaults = %v", stub, keys, defaults)
		}
		stub.resolved.RootDir = filepath.Join(root, "unavailable")
		keys, defaults = adapter.CatalogRepositories(ctx, scope, []string{"ws"})
		if len(keys) != 0 || !slices.Equal(defaults["ws"], []string{"main", "master"}) {
			t.Fatalf("failed Git lookup keys = %v, defaults = %v", keys, defaults)
		}
	})

	// Invariant: Git that does not answer delays a session list once for all its workspaces, and each
	// workspace wakes its readers when the answer arrives.
	t.Run("Should list sessions while Git still reads the origins of many workspaces", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			git := make(heldGitRunner)
			var mu sync.Mutex
			changed := make(map[string]bool)
			prs := worktree.NewPullRequestService(t.Context(), nil, nil, git, func(workspaceID string) {
				mu.Lock()
				defer mu.Unlock()
				changed[workspaceID] = true
			}, worktree.WithDisplayWait(time.Second))
			t.Cleanup(prs.Close)
			stub := &daemonWorktreeRegistrationStub{registered: workspacepkg.Workspace{ID: "ws-a", RootDir: "/ws-a"}}
			for _, id := range []string{"ws-a", "ws-b", "ws-c"} {
				stub.listed = append(stub.listed, workspacepkg.Workspace{ID: id, RootDir: "/" + id})
			}
			adapter := sessionPullRequestAdapter{
				service: prs, resolver: &daemonWorktreeWorkspaceResolver{resolver: stub},
			}
			started := time.Now()
			keys, defaults := adapter.CatalogRepositories(t.Context(), store.ReadScope{AllProfiles: true}, nil)
			if waited := time.Since(started); waited != time.Second || len(keys) != 0 ||
				!slices.Equal(defaults["ws-c"], []string{"main", "master"}) {
				t.Errorf("waited %s, keys = %v, defaults = %v", waited, keys, defaults)
			}
			topic := session.BranchKey{WorkspaceID: "ws-a", Branch: "topic"}
			for _, views := range []map[session.BranchKey]session.PullRequestView{
				adapter.PullRequests(t.Context(), []session.BranchKey{topic}),
				adapter.PullRequestsWithRefresh(t.Context(), []session.BranchKey{topic}, nil),
			} {
				if lookup := views[topic].Lookup; lookup.State != session.LookupPending || lookup.Cause != "" {
					t.Errorf("lookup before the origin is known = %#v, want pending", lookup)
				}
			}
			close(git)
			synctest.Wait()
			mu.Lock()
			woken := len(changed)
			mu.Unlock()
			keys, _ = adapter.CatalogRepositories(t.Context(), store.ReadScope{AllProfiles: true}, nil)
			if woken != 3 || len(keys) != 3 || keys["ws-c"] != "forge.test/acme/project" {
				t.Errorf("woken workspaces = %d, keys = %v", woken, keys)
			}
		})
	})

	// Invariant: local repository identity and substring paging cross branch slashes without forge access.
	t.Run("Should search local branches across path separators", func(t *testing.T) {
		t.Parallel()
		runner, err := worktree.NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		for _, args := range [][]string{{"init", "--initial-branch=main"}, {"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "init"}, {"branch", "feat/find-one"}, {"branch", "fix/find-two"}} {
			if _, _, err := runner.Run(t.Context(), root, args...); err != nil {
				t.Fatal(err)
			}
		}
		paths := testHomePaths(t)
		resolver := &daemonWorktreeWorkspaceResolver{
			homePaths: paths,
			resolver: &daemonWorktreeResolverStub{
				resolved: workspacepkg.ResolvedWorkspace{
					ID:      "ws",
					RootDir: root,
					Config:  config.DefaultWithHome(paths),
				},
			},
		}
		service := worktree.NewPullRequestService(t.Context(), nil, nil, runner, nil)
		t.Cleanup(service.Close)
		adapter := sessionPullRequestAdapter{service: service, resolver: resolver, runner: runner}
		for page := 1; page <= 2; page++ {
			got, err := adapter.WorkCandidates(t.Context(), "ws", "find", "branches", page, 1)
			if err != nil || len(got.Items) != 1 || got.Items[0].Repository != "local:ws" ||
				got.HasMore != (page == 1) {
				t.Fatalf("page=%d got=%+v err=%v", page, got, err)
			}
		}
		beyond, err := adapter.WorkCandidates(t.Context(), "ws", "find", "branches", math.MaxInt, 100)
		if err != nil || len(beyond.Items) != 0 || beyond.HasMore {
			t.Fatalf("page past the end got=%+v err=%v", beyond, err)
		}
	})

	t.Run("Should bind session discovery and numbered reads to the fork origin", func(t *testing.T) {
		t.Parallel()
		const (
			origin   = "https://github.com/alice/project"
			upstream = "https://github.com/acme/project"
			pull     = "/pull/42"
		)
		runner, err := worktree.NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		for _, args := range [][]string{
			{"init", "--initial-branch=main"},
			{"remote", "add", "origin", origin + ".git"},
			{"remote", "add", "upstream", upstream + ".git"},
		} {
			if _, _, err := runner.Run(t.Context(), root, args...); err != nil {
				t.Fatal(err)
			}
		}
		paths := testHomePaths(t)
		resolver := &daemonWorktreeWorkspaceResolver{homePaths: paths, resolver: &daemonWorktreeResolverStub{
			resolved: workspacepkg.ResolvedWorkspace{ID: "ws", RootDir: root, Config: config.DefaultWithHome(paths)},
		}}
		service := worktree.NewPullRequestService(t.Context(), nil, nil, runner, nil)
		t.Cleanup(service.Close)
		runtime := &candidateDiscoveryStub{readURL: origin + pull}
		adapter := sessionPullRequestAdapter{
			service: service, resolver: resolver, runner: runner, runtime: func() extensionRuntime { return runtime },
		}
		ctx := t.Context()
		got, err := adapter.WorkCandidates(ctx, "ws", origin+pull, "pull_requests", 1, 20)
		if err != nil || len(got.Items) != 1 || got.Items[0].URL != origin+pull ||
			got.Items[0].Repository != "github.com/alice/project" {
			t.Fatalf("fork result = %+v, error = %v", got, err)
		}
		saved, err := adapter.WorkPR(ctx, "ws", 42)
		if err != nil || saved.URL != origin+pull || len(runtime.remotes) != 5 {
			t.Fatalf("save lookup = %+v, error = %v, requests = %v", saved, err, runtime.remotes)
		}
		for _, remotes := range runtime.remotes {
			if !slices.Equal(remotes, []string{origin + ".git"}) {
				t.Fatalf("session request selected a different base: %v", remotes)
			}
		}
		if _, err := adapter.WorkCandidates(ctx, "ws", upstream+pull, "", 1, 20); !errors.Is(
			err, session.ErrLinkedWorkRepository,
		) || len(runtime.remotes) != 6 || runtime.reads != 2 || runtime.searches != 1 ||
			!slices.Equal(runtime.remotes[5], []string{origin + ".git"}) {
			t.Fatalf("upstream URL error = %v, requests = %v", err, runtime.remotes)
		}
		runtime.readURL = upstream + pull
		if _, err := adapter.WorkPR(ctx, "ws", 42); !errors.Is(err, session.ErrLinkedWorkRepository) {
			t.Fatalf("save accepted provider result from another base: %v", err)
		}
		runtime.items = []extensioncontract.ForgePRCandidate{{Number: 42, URL: upstream + pull, Branch: "topic"}}
		runtime.readErr = errors.New("read unavailable")
		if _, err := adapter.WorkCandidates(
			ctx,
			"ws",
			"#42",
			"",
			1,
			20,
		); !errors.Is(
			err,
			session.ErrLinkedWorkRepository,
		) {
			t.Fatalf("fallback accepted another base: %v", err)
		}

		t.Run("Should accept an origin rename only after the provider confirms it", func(t *testing.T) {
			const canonical = "github.com/alice/renamed"
			runtime.items, runtime.readErr = nil, nil
			runtime.readURL = "https://" + canonical + pull
			runtime.caps = extensioncontract.ForgeCapabilitiesResponse{
				Provider: "github", Served: true, Available: true, SupportsPRDiscovery: true,
				ServedRemote: "https://" + canonical, BaseRepository: "alice/renamed",
			}
			for _, q := range []string{origin + pull, runtime.readURL, "#42"} {
				page, err := adapter.WorkCandidates(ctx, "ws", q, "", 1, 20)
				if err != nil || len(page.Items) != 1 || page.Items[0].URL != runtime.readURL ||
					page.Items[0].Repository != "github.com/alice/project" || page.Items[0].CanonicalOrigin != canonical {
					t.Fatalf("discovery for %q = %+v, error = %v", q, page, err)
				}
			}
			candidate, err := adapter.WorkPR(ctx, "ws", 42)
			if err != nil || candidate.CanonicalOrigin != canonical ||
				candidate.Repository != "github.com/alice/project" {
				t.Fatalf("rename at save = %+v, error = %v", candidate, err)
			}
			request := worktree.ForgeStatusRequest{RemoteURLs: []string{origin + ".git"}, OriginOnly: true}
			response := extensionpkg.ForgeStatusResult{
				Provider: "github", PRNumber: new(42), PRState: new("open"), PRURL: runtime.readURL,
				OriginCapabilities: runtime.caps,
			}
			calls := len(runtime.remotes)
			runtime.caps.HeadOwner = "alice"
			if got, err := observedSessionOrigin(request, response); err != nil ||
				got != canonical || len(runtime.remotes) != calls {
				t.Fatalf("observed rename = %q, %v, provider requests = %d", got, err, len(runtime.remotes)-calls)
			}
			response.OriginCapabilities = runtime.caps
			if got, err := observedSessionOrigin(request, response); got != "" ||
				!errors.Is(err, session.ErrLinkedWorkRepository) {
				t.Fatalf("a parent became a rename = %q, %v", got, err)
			}
			response.OriginCapabilities = extensioncontract.ForgeCapabilitiesResponse{}
			if got, err := observedSessionOrigin(request, response); got != "" ||
				!errors.Is(err, session.ErrLinkedWorkRepository) {
				t.Fatalf("rename without evidence = %q, %v", got, err)
			}
			if _, err := adapter.WorkPR(ctx, "ws", 42); !errors.Is(err, session.ErrLinkedWorkRepository) {
				t.Fatalf("saved a PR from a parent: %v", err)
			}
			runtime.caps.HeadOwner = ""
			runtime.caps.BaseRepository = "unrelated/repo"
			if _, err := adapter.WorkPR(ctx, "ws", 42); !errors.Is(err, session.ErrLinkedWorkRepository) {
				t.Fatalf("accepted inconsistent rename evidence: %v", err)
			}
		})

		t.Run("Should retain origin facts across expiry and restart when refresh fails", func(t *testing.T) {
			ctx := t.Context()
			db := openDaemonTestGlobalDB(t)
			now := time.Now().UTC()
			if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
				ID: "ws", Name: "Fork", RootDir: root, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
			const canonical = "github.com/alice/renamed"
			const renamedURL = "https://" + canonical + pull
			source := &candidateDiscoveryStub{status: extensionpkg.ForgeStatusResult{
				OriginCapabilities: extensioncontract.ForgeCapabilitiesResponse{
					Provider: "github", Served: true, Available: true,
					ServedRemote: "https://" + canonical, BaseRepository: "alice/renamed",
				},
				Provider: "github", PRNumber: new(42), PRState: new("open"), PRURL: renamedURL,
				Checks: &extensioncontract.ForgeChecks{State: "passing", Passed: 3},
			}}
			create := func() sessionPullRequestAdapter {
				provider := daemonExtensionForgeProvider{runtime: func() extensionRuntime { return source }}
				service := worktree.NewPullRequestService(ctx, db.Worktrees, provider, runner, nil)
				t.Cleanup(service.Close)
				return sessionPullRequestAdapter{service: service, resolver: resolver}
			}
			reader := create()
			key := session.BranchKey{WorkspaceID: "ws", Branch: "topic", OriginOnly: true}
			first, err := reader.RefreshBranch(ctx, key)
			if err != nil || first.CanonicalOrigin != canonical || first.PullRequest == nil ||
				first.PullRequest.URL != renamedURL || len(source.remotes) != 1 ||
				!slices.Equal(source.remotes[0], []string{origin + ".git"}) {
				t.Fatalf("numbered lookup = %+v, %v, remotes = %v", first, err, source.remotes)
			}
			branch := key
			branch.OriginOnly = false
			source.status.PRURL = upstream + pull
			parent, err := reader.RefreshBranch(ctx, branch)
			if err != nil || parent.PullRequest == nil || parent.PullRequest.URL != upstream+pull {
				t.Fatalf("parent lookup = %+v, %v", parent, err)
			}
			wantRemotes := []string{origin + ".git", upstream + ".git"}
			if len(source.remotes) != 2 || !slices.Equal(source.remotes[1], wantRemotes) {
				t.Fatalf("parent remotes = %v, want %v on the second call", source.remotes, wantRemotes)
			}
			t.Run("Should include the fork parent on the first restored monitor read", func(t *testing.T) {
				cold := &sessionMonitorPullRequests{reader: create()}
				monitor := lateMonitorPullRequests{source: func() *sessionMonitorPullRequests { return cold }}
				observed, err := monitor.ReadPullRequest(t.Context(), monitorpkg.PullRequestTarget{
					WorkspaceID: "ws", RepoKey: "github.com/alice/project", Branch: "topic",
				})
				if err != nil || observed.Lookup != monitorpkg.PullRequestFound || observed.URL != upstream+pull ||
					observed.Number != 42 || len(source.remotes) != 3 || !slices.Equal(source.remotes[2], wantRemotes) {
					t.Fatalf("restored observation = %+v, error = %v, requests = %v", observed, err, source.remotes)
				}
			})
			// The status response carries its own evidence. No separate capability lookup is available.
			const updatedTitle = "Renamed project update"
			source.status.PRURL = renamedURL
			source.status.Title = updatedTitle
			refreshed, err := reader.RefreshBranch(ctx, key)
			if err != nil || refreshed.CanonicalOrigin != canonical || refreshed.PullRequest == nil ||
				refreshed.PullRequest.Title != updatedTitle || len(source.remotes) != 4 {
				t.Fatalf(
					"refresh with request evidence = %+v, error = %v, requests = %v",
					refreshed,
					err,
					source.remotes,
				)
			}
			assertRetained := func(label string) {
				t.Helper()
				view, err := reader.RefreshBranch(ctx, key)
				if err == nil || view.CanonicalOrigin != canonical || view.Lookup.State != session.LookupError ||
					!view.Lookup.Stale || view.PullRequest == nil || view.PullRequest.URL != renamedURL ||
					view.PullRequest.ReadyToMerge || view.PullRequest.Checks.Passed != 3 {
					t.Fatalf("%s: failed refresh = %+v, %v", label, view, err)
				}
				calls := len(source.remotes)
				keys := []session.BranchKey{key, branch}
				for _, views := range []map[session.BranchKey]session.PullRequestView{
					reader.PullRequests(ctx, keys), reader.PullRequestsWithRefresh(ctx, keys, nil),
				} {
					saved, other := views[key], views[branch]
					if saved.CanonicalOrigin != canonical || saved.PullRequest == nil || !saved.Lookup.Stale {
						t.Fatalf("%s: cached origin = %+v", label, saved)
					}
					if saved.PullRequest.URL != renamedURL || saved.PullRequest.Title != updatedTitle ||
						saved.PullRequest.Checks.Passed != 3 {
						t.Fatalf("%s: cached origin PR = %+v", label, saved.PullRequest)
					}
					if other.PullRequest == nil || other.PullRequest.URL != upstream+pull {
						t.Fatalf("%s: cached parent = %+v", label, other)
					}
					if len(source.remotes) != calls {
						t.Fatalf("%s: cached reads triggered a lookup, requests = %v", label, source.remotes)
					}
				}
			}
			source.status.OriginCapabilities = extensioncontract.ForgeCapabilitiesResponse{}
			source.statusErr = errors.New("offline")
			assertRetained("expired capabilities")
			source = &candidateDiscoveryStub{statusErr: errors.New("provider restarted")}
			reader = create()
			assertRetained("new provider and cache service")
			source.statusErr = nil
			source.status.ForgeStatusResponse = extensioncontract.ForgeStatusResponse{
				Provider: "github", PRNumber: new(42), PRState: new("open"), PRURL: upstream + pull,
			}
			assertRetained("wrong parent response")
			source.status.PRURL = renamedURL
			assertRetained("rename without request evidence")
			source.status.PRURL = origin + pull
			current, err := reader.RefreshBranch(ctx, key)
			if err != nil || current.CanonicalOrigin != "" || current.PullRequest == nil ||
				current.PullRequest.URL != origin+pull || current.Lookup.Stale {
				t.Fatalf("later origin observation = %+v, %v", current, err)
			}
		})
	})

	t.Run("Should share one deadline across capabilities and the numbered pull request read", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			git := make(heldGitRunner)
			close(git)
			service := worktree.NewPullRequestService(t.Context(), nil, nil, git, nil)
			t.Cleanup(service.Close)
			stub := &daemonWorktreeRegistrationStub{registered: workspacepkg.Workspace{ID: "ws", RootDir: "/ws"}}
			for _, tc := range []struct {
				delay time.Duration
				reads int
			}{{time.Minute, 0}, {10 * time.Second, 1}} {
				runtime := &candidateDiscoveryStub{wait: func(ctx context.Context) error {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(tc.delay):
						return nil
					}
				}}
				adapter := sessionPullRequestAdapter{
					service: service, resolver: &daemonWorktreeWorkspaceResolver{resolver: stub},
					runtime: func() extensionRuntime { return runtime },
				}
				start := time.Now()
				_, err := adapter.WorkPR(t.Context(), "ws", 42)
				if elapsed := time.Since(start); !errors.Is(err, context.DeadlineExceeded) ||
					elapsed != 15*time.Second || runtime.reads != tc.reads {
					t.Fatalf("provider delay %s, elapsed %s, reads %d, error %v", tc.delay, elapsed, runtime.reads, err)
				}
			}
		})
	})

	// Invariant: exact PR identities resolve independently of text search in this repository.
	for _, tc := range []struct {
		name, query string
		search      []extensioncontract.ForgePRCandidate
		readErr     error
		want        []int
		foreign     bool
		page        int
		searchErr   error
	}{
		{name: "Should resolve a bare number missed by search", query: "42", want: []int{42}},
		{name: "Should resolve a hash number missed by search", query: "#42", want: []int{42}},
		{name: "Should resolve a pull link", query: "https://forge.test/acme/repo/pull/42", want: []int{42}},
		{name: "Should resolve a merge request link", query: "https://forge.test/acme/repo/-/merge_requests/42?view=diff#note", want: []int{42}},
		{name: "Should resolve a pull request link", query: "https://forge.test/acme/repo/pull-requests/42/title", want: []int{42}},
		{name: "Should prepend and deduplicate the resolved PR", query: "42", search: []extensioncontract.ForgePRCandidate{{Number: 7}, {Number: 42}}, want: []int{42, 7}},
		{name: "Should retain normal text search", query: "review", search: []extensioncontract.ForgePRCandidate{{Number: 7}}, want: []int{7}},
		{name: "Should keep a missing number absent", query: "404", readErr: errors.New("not found")},
		{name: "Should retain search matches after a failed read", query: "42", readErr: errors.New("read unavailable"), search: []extensioncontract.ForgePRCandidate{{Number: 7}, {Number: 42}}, want: []int{7, 42}},
		{name: "Should preserve direct resolution when search fails", query: "42", searchErr: errors.New("search unavailable"), want: []int{42}},
		{name: "Should remove the resolved number from later pages", query: "42", page: 2, search: []extensioncontract.ForgePRCandidate{{Number: 42}, {Number: 7}}, want: []int{7}},
		{name: "Should preserve later search pages", query: "42", page: 2, search: []extensioncontract.ForgePRCandidate{{Number: 7}}, want: []int{7}},
		{name: "Should refuse another repository before discovery", query: "https://forge.test/acme/other/pull/42", foreign: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runner, err := worktree.NewRealGitRunner(0)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			if _, _, err := runner.Run(t.Context(), root, "init", "--initial-branch=main"); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runner.Run(
				t.Context(),
				root,
				"remote",
				"add",
				"origin",
				"https://forge.test/acme/repo.git",
			); err != nil {
				t.Fatal(err)
			}
			paths := testHomePaths(t)
			resolver := &daemonWorktreeWorkspaceResolver{homePaths: paths, resolver: &daemonWorktreeResolverStub{
				resolved: workspacepkg.ResolvedWorkspace{
					ID:      "ws",
					RootDir: root,
					Config:  config.DefaultWithHome(paths),
				},
			}}
			service := worktree.NewPullRequestService(t.Context(), nil, nil, runner, nil)
			t.Cleanup(service.Close)
			runtime := &candidateDiscoveryStub{items: tc.search, readErr: tc.readErr, searchErr: tc.searchErr}
			adapter := sessionPullRequestAdapter{
				service:  service,
				resolver: resolver,
				runner:   runner,
				runtime:  func() extensionRuntime { return runtime },
			}
			got, err := adapter.WorkCandidates(t.Context(), "ws", tc.query, "pull_requests", max(1, tc.page), 2)
			if tc.foreign {
				if !errors.Is(err, session.ErrLinkedWorkRepository) || runtime.reads != 0 || runtime.searches != 0 {
					t.Fatalf("foreign=%#v err=%v runtime=%#v", got, err, runtime)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Items) != len(tc.want) {
				t.Fatalf("candidates=%#v want numbers=%v", got, tc.want)
			}
			for i, number := range tc.want {
				if got.Items[i].PRNumber != number || got.Items[i].Repository != "forge.test/acme/repo" {
					t.Fatalf("candidate=%#v want number=%d", got.Items[i], number)
				}
			}
			if tc.page > 1 && runtime.reads != 0 {
				t.Fatalf("later page direct reads=%d", runtime.reads)
			}
			if runtime.searches != 1 {
				t.Fatalf("search calls=%d", runtime.searches)
			}
			if len(tc.want) > 0 && tc.want[0] == 42 &&
				(runtime.reads != 1 || got.Items[0].Branch != "topic" || got.Items[0].Title != "Resolved PR") {
				t.Fatalf("direct candidate=%#v reads=%d", got, runtime.reads)
			}
		})
	}
	t.Run("Should deliver a workspace wake from an actual PR cache change", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		now := time.Unix(1800000000, 0).UTC()
		const workspaceID = "ws-pr-cache"
		if err := db.InsertWorkspace(
			t.Context(),
			workspacepkg.Workspace{
				ID:        workspaceID,
				Name:      "PR cache",
				RootDir:   t.TempDir(),
				CreatedAt: now,
				UpdatedAt: now,
			},
		); err != nil {
			t.Fatal(err)
		}
		manager, err := session.NewManager(session.WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		events, cancel, err := manager.SubscribeSessionCatalogEvents(
			t.Context(),
			session.CatalogScope{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		pulls := worktree.NewPullRequestService(t.Context(), db.Worktrees, nil, nil, func(workspace string) {
			manager.PublishWorkspaceCatalogChanged(workspace, []string{store.DefaultProfileID})
		})
		t.Cleanup(pulls.Close)
		entry, err := pulls.Refresh(
			t.Context(),
			worktree.PullRequestKey{WorkspaceID: workspaceID, RepoKey: "github.com/acme/repo", Branch: "topic"},
		)
		if err == nil || entry.LookupCause != "provider_disabled" {
			t.Fatalf("refresh=%#v %v", entry, err)
		}
		select {
		case event := <-events:
			if event.Name != session.CatalogEventNameChanged || event.Kind != session.CatalogEventLayout ||
				event.WorkspaceID != workspaceID ||
				event.ProfileID != store.DefaultProfileID ||
				event.SessionID != "" {
				t.Fatalf("cache event=%#v", event)
			}
		default:
			t.Fatal("PR cache change did not emit its workspace wake")
		}
	})

	t.Run("Should resolve branches using real Git without reading the forge", func(t *testing.T) {
		t.Parallel()
		runner, err := worktree.NewRealGitRunner(0)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		if _, _, err = runner.Run(t.Context(), root, "init", "--initial-branch=main"); err != nil {
			t.Fatal(err)
		}
		reader := sessionBranchAdapter{runner: runner}
		if branch, err := reader.CurrentBranch(t.Context(), root); err != nil || branch != "" {
			t.Fatalf("default=%q %v", branch, err)
		}
		if _, _, err = runner.Run(t.Context(), root, "symbolic-ref", "HEAD", "refs/heads/topic"); err != nil {
			t.Fatal(err)
		}
		if branch, err := reader.CurrentBranch(t.Context(), root); err != nil || branch != "topic" {
			t.Fatalf("topic=%q %v", branch, err)
		}
		if _, _, err = runner.Run(
			t.Context(),
			root,
			"symbolic-ref",
			"refs/remotes/origin/HEAD",
			"refs/remotes/origin/topic",
		); err != nil {
			t.Fatal(err)
		}
		if branch, err := reader.CurrentBranch(t.Context(), root); err != nil || branch != "" {
			t.Fatalf("origin default=%q %v", branch, err)
		}
		for _, args := range [][]string{
			{"symbolic-ref", "--delete", "refs/remotes/origin/HEAD"},
			{"remote", "add", "upstream", "https://forge.test/acme/project.git"},
			{"symbolic-ref", "refs/remotes/upstream/HEAD", "refs/remotes/upstream/topic"},
		} {
			if _, _, err := runner.Run(t.Context(), root, args...); err != nil {
				t.Fatal(err)
			}
		}
		if branch, err := reader.CurrentBranch(t.Context(), root); err != nil || branch != "" {
			t.Fatalf("default of another remote=%q %v", branch, err)
		}
		if branch, err := reader.CurrentBranch(t.Context(), t.TempDir()); err != nil || branch != "" {
			t.Fatalf("nonrepo=%q %v", branch, err)
		}
	})
	t.Run("Should require every known fact before declaring a PR ready", func(t *testing.T) {
		t.Parallel()
		entry := worktree.PullRequestEntry{
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				PRNumber:       new(1),
				PRState:        new("open"),
				Draft:          new(false),
				Checks:         &worktree.ForgeChecks{State: "passing"},
				ReviewDecision: "approved",
				Mergeable:      "mergeable",
			},
		}
		if !sessionPullRequestView(entry).PullRequest.ReadyToMerge {
			t.Fatal("complete facts not ready")
		}
		entry.Stale = true
		if sessionPullRequestView(entry).PullRequest.ReadyToMerge {
			t.Fatal("stale facts ready")
		}
		entry.Stale = false
		entry.LookupState = "error"
		if sessionPullRequestView(entry).PullRequest.ReadyToMerge {
			t.Fatal("failed lookup ready")
		}
		reset := time.Date(2026, 11, 4, 16, 5, 0, 0, time.UTC)
		entry.RetryAfter = &reset
		if view := sessionPullRequestView(entry); view.Lookup.RetryAfter != nil {
			t.Fatalf("non-rate-limit failure exposed retry time %v", view.Lookup.RetryAfter)
		}
		entry.LookupCause = "rate_limited"
		if view := sessionPullRequestView(entry); view.Lookup.RetryAfter == nil ||
			!view.Lookup.RetryAfter.Equal(reset) || view.PullRequest == nil {
			t.Fatalf("rate-limited lookup = %+v, want cached PR and retry %s", view, reset)
		}
		entry.LookupCause, entry.RetryAfter = "", nil
		entry.LookupState = "ok"
		entry.Facts.Draft = nil
		if sessionPullRequestView(entry).PullRequest.ReadyToMerge {
			t.Fatal("unknown draft ready")
		}
	})
}

func TestDaemonTerminalWorktreeRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cases := []struct {
		name       string
		workspace  string
		profile    string
		state      worktree.State
		path       string
		usageErr   error
		wantCode   terminalpkg.ErrorCode
		wantErr    error
		wantStatus int
	}{
		{name: "ready", workspace: "ws-a", profile: "profile-a", state: worktree.StateReady, path: root},
		{
			name:       "foreign workspace",
			workspace:  "ws-b",
			profile:    "profile-a",
			state:      worktree.StateReady,
			path:       root,
			wantCode:   terminalpkg.ErrorCodeWorktreeNotFound,
			wantErr:    terminalpkg.ErrWorktreeNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "foreign profile",
			workspace:  "ws-a",
			profile:    "profile-b",
			state:      worktree.StateReady,
			path:       root,
			wantCode:   terminalpkg.ErrorCodeWorktreeNotFound,
			wantErr:    terminalpkg.ErrWorktreeNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "pending",
			workspace:  "ws-a",
			profile:    "profile-a",
			state:      worktree.StatePending,
			path:       root,
			wantCode:   terminalpkg.ErrorCodeWorktreeNotReady,
			wantErr:    terminalpkg.ErrWorktreeNotReady,
			wantStatus: http.StatusConflict,
		},
		{
			name:       "removed",
			workspace:  "ws-a",
			profile:    "profile-a",
			state:      worktree.StateRemoved,
			path:       root,
			wantCode:   terminalpkg.ErrorCodeWorktreeMissing,
			wantErr:    terminalpkg.ErrWorktreeMissing,
			wantStatus: http.StatusConflict,
		},
		{name: "vanished folder", workspace: "ws-a", profile: "profile-a", state: worktree.StateReady,
			path: filepath.Join(root, "gone"), wantCode: terminalpkg.ErrorCodeWorktreeMissing,
			wantErr: terminalpkg.ErrWorktreeMissing, wantStatus: http.StatusConflict},
		{name: "concurrently removed", workspace: "ws-a", profile: "profile-a", state: worktree.StateReady,
			path: root, usageErr: worktree.ErrNotReady, wantCode: terminalpkg.ErrorCodeWorktreeNotReady,
			wantErr: terminalpkg.ErrWorktreeNotReady, wantStatus: http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run("Should resolve or reject a "+tc.name+" worktree", func(t *testing.T) {
			t.Parallel()
			resolver := daemonSessionWorktreeResolver{lookup: func() sessionWorktreeLookup {
				return sessionWorktreeLookupFunc(func(_ context.Context, ws, ref string) (*worktree.Worktree, error) {
					if ws != "ws-a" || ref != "wt-a" {
						return nil, worktree.ErrNotFound
					}
					return &worktree.Worktree{
						ID: ref, WorkspaceID: ws, ProfileID: "profile-a", Path: tc.path, State: tc.state,
					}, nil
				})
			}}
			usage := &fakeTerminalWorktreeUsage{err: tc.usageErr, item: &worktree.Worktree{
				ID: "wt-a", WorkspaceID: "ws-a", ProfileID: "profile-a", Path: tc.path, State: tc.state,
			}}
			got, release, err := resolveTerminalWorktreeRoot(
				t.Context(), resolver, usage, tc.workspace, tc.profile, "wt-a",
			)
			if tc.wantCode == "" {
				if err != nil || got != root || release == nil {
					t.Fatalf("ready root = %q, %v", got, err)
				}
				if usage.held != 1 {
					t.Fatalf("usage leases held = %d, want 1 while the terminal runs", usage.held)
				}
				release()
				if usage.held != 0 {
					t.Fatalf("usage leases held after release = %d, want 0", usage.held)
				}
				return
			}
			if release != nil || usage.held != 0 {
				t.Fatalf("refused worktree kept a usage lease (held=%d)", usage.held)
			}
			typed, ok := errors.AsType[*terminalpkg.Error](err)
			if got != "" || !ok || typed.Code != tc.wantCode || !errors.Is(err, tc.wantErr) {
				t.Fatalf("root=%q error=%#v, want %s", got, err, tc.wantCode)
			}
			if status, _, _ := core.TerminalErrorStatus(err); status != tc.wantStatus {
				t.Fatalf("HTTP status = %d, want %d", status, tc.wantStatus)
			}
			nativeErr := terminalToolError(toolspkg.ToolIDTerminalOpen, err)
			if toolErr, ok := errors.AsType[*toolspkg.ToolError](nativeErr); !ok ||
				toolErr.Code != toolspkg.ErrorCode(tc.wantCode) {
				t.Fatalf("native error = %v, want %s", nativeErr, tc.wantCode)
			}
		})
	}
}

type fakeTerminalWorktreeUsage struct {
	item *worktree.Worktree
	err  error
	held int
}

func (f *fakeTerminalWorktreeUsage) AcquireUsage(context.Context, string, string) (*worktree.Worktree, func(), error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	f.held++
	return f.item, func() { f.held-- }, nil
}

type candidateDiscoveryStub struct {
	extensionRuntime
	extensionpkg.ForgeRuntime
	status          extensionpkg.ForgeStatusResult
	statusErr       error
	items           []extensioncontract.ForgePRCandidate
	readErr         error
	searchErr       error
	reads, searches int
	readURL         string
	caps            extensioncontract.ForgeCapabilitiesResponse
	remotes         [][]string
	wait            func(context.Context) error
}

func (s *candidateDiscoveryStub) ForgeCapabilities(
	ctx context.Context,
	remotes []string,
) (extensioncontract.ForgeCapabilitiesResponse, error) {
	s.remotes = append(s.remotes, remotes)
	if s.wait != nil {
		if err := s.wait(ctx); err != nil {
			return extensioncontract.ForgeCapabilitiesResponse{}, err
		}
	}
	if s.caps.Available {
		return s.caps, nil
	}
	return extensioncontract.ForgeCapabilitiesResponse{Available: true, SupportsPRDiscovery: true}, nil
}

func (s *candidateDiscoveryStub) ForgeStatus(
	_ context.Context, request extensioncontract.ForgeStatusRequest,
) (extensionpkg.ForgeStatusResult, error) {
	s.remotes = append(s.remotes, request.RemoteURLs)
	return s.status, s.statusErr
}

func (s *candidateDiscoveryStub) ForgeReadPR(
	ctx context.Context,
	request extensioncontract.ForgePRReadRequest,
) (extensioncontract.ForgePRCandidate, error) {
	s.reads++
	s.remotes = append(s.remotes, request.RemoteURLs)
	if s.wait != nil {
		if err := s.wait(ctx); err != nil {
			return extensioncontract.ForgePRCandidate{}, err
		}
	}
	return extensioncontract.ForgePRCandidate{
		URL:    s.readURL,
		Number: request.Number,
		Branch: "topic",
		Title:  "Resolved PR",
		State:  "open",
	}, s.readErr
}

func (s *candidateDiscoveryStub) ForgeSearchPRs(
	_ context.Context,
	request extensioncontract.ForgePRSearchRequest,
) (extensioncontract.ForgePRSearchResponse, error) {
	s.remotes = append(s.remotes, request.RemoteURLs)
	s.searches++
	return extensioncontract.ForgePRSearchResponse{Items: s.items}, s.searchErr
}

type taskBridgeWorktreeMaterializeCall struct {
	workspaceID string
	request     worktree.RunWorktreeRequest
}

type taskBridgeWorktreeRollbackCall struct {
	workspaceID string
	worktreeID  string
	runID       string
}

type taskBridgeWorktreeGetCall struct {
	workspaceID string
	ref         string
}

type taskBridgeWorktreeUsageCall struct {
	workspaceID string
	ref         string
}

type recordingTaskBridgeWorktrees struct {
	getItem          *worktree.Worktree
	getErr           error
	getCalls         []taskBridgeWorktreeGetCall
	usageCalls       []taskBridgeWorktreeUsageCall
	usageReleases    int
	materialized     *worktree.Worktree
	materializeFn    func(string, worktree.RunWorktreeRequest) (*worktree.Worktree, error)
	materializeErr   error
	materializeCalls []taskBridgeWorktreeMaterializeCall
	rollbackErr      error
	rollbackCalls    []taskBridgeWorktreeRollbackCall
}

func (w *recordingTaskBridgeWorktrees) AcquireUsage(
	_ context.Context,
	workspaceID string,
	ref string,
) (*worktree.Worktree, func(), error) {
	w.usageCalls = append(w.usageCalls, taskBridgeWorktreeUsageCall{workspaceID: workspaceID, ref: ref})
	if w.getErr != nil {
		return nil, nil, w.getErr
	}
	return w.getItem, sync.OnceFunc(func() { w.usageReleases++ }), nil
}

func (w *recordingTaskBridgeWorktrees) Get(
	_ context.Context,
	workspaceID string,
	ref string,
) (*worktree.Worktree, error) {
	w.getCalls = append(w.getCalls, taskBridgeWorktreeGetCall{workspaceID: workspaceID, ref: ref})
	return w.getItem, w.getErr
}

func (w *recordingTaskBridgeWorktrees) MaterializeForRun(
	_ context.Context,
	workspaceID string,
	request worktree.RunWorktreeRequest,
) (*worktree.Worktree, error) {
	w.materializeCalls = append(w.materializeCalls, taskBridgeWorktreeMaterializeCall{
		workspaceID: workspaceID,
		request:     request,
	})
	if w.materializeFn != nil {
		return w.materializeFn(workspaceID, request)
	}
	return w.materialized, w.materializeErr
}

func (w *recordingTaskBridgeWorktrees) RollbackRunMaterialization(
	_ context.Context,
	workspaceID string,
	worktreeID string,
	runID string,
) error {
	w.rollbackCalls = append(w.rollbackCalls, taskBridgeWorktreeRollbackCall{
		workspaceID: workspaceID,
		worktreeID:  worktreeID,
		runID:       runID,
	})
	return w.rollbackErr
}
