//go:build integration

package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func TestHostAPIIntegrationChildWorktreeProvisioning(t *testing.T) {
	t.Parallel()

	t.Run("Should pin caller HEAD and adopt the same checkout on retry", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostWorktreeParams(t, env, parent)

		base := trees.git(t, "rev-parse", "HEAD")
		adopted, _, err := trees.service.CreateOrAdoptChild(t.Context(), env.workspaceID, worktree.CreateOptions{
			ID:                 params.Worktree.ID,
			Name:               params.Worktree.Name,
			Branch:             params.Worktree.Branch,
			BaseRef:            base,
			BaseFromCallerHead: true,
			ProfileID:          store.DefaultProfileID,
			ExtensionOwner:     childTestExtension,
		})
		if err != nil {
			t.Fatal(err)
		}
		params.Worktree.Base = base
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "worktree_name_taken")
		params.Worktree.Base = worktree.CallerHeadBase
		trees.git(
			t,
			"-c",
			"user.name=Host API Test",
			"-c",
			"user.email=fixture@example.com",
			"-c",
			"commit.gpgsign=false",
			"commit",
			"--allow-empty",
			"-m",
			"advance the lead during retry",
		)
		for _, name := range []string{"tracked.txt", "untracked.txt"} {
			if err := os.WriteFile(filepath.Join(trees.workspace.Root, name), []byte("dirty"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		created := mustCreateHostTestChild(t, env, t.Context(), params)
		if created.Worktree == nil || created.Worktree.Path != adopted.Path || created.Worktree.BaseCommit != base ||
			created.Worktree.Branch != params.Worktree.Branch || created.UncommittedInCaller != 2 {
			t.Fatalf("worktree receipt = %#v, worktree = %#v", created, created.Worktree)
		}
		if sha := trees.git(t, "rev-parse", params.Worktree.Branch); sha != base {
			t.Fatalf("member branch = %q, want %q", sha, base)
		}
		replay := mustCreateHostTestChild(t, env, t.Context(), params)
		if replay.Created || replay.SessionID != created.SessionID || replay.Worktree == nil ||
			*replay.Worktree != *created.Worktree || replay.UncommittedInCaller != created.UncommittedInCaller {
			t.Fatalf("worktree replay = %#v, worktree = %#v", replay, replay.Worktree)
		}
		if rows := childHostTestRows(t, env); len(rows) != 1 || rows[0].WorktreeID != adopted.ID {
			t.Fatalf("adopted checkout binding = %#v", rows)
		}
	})

	t.Run("Should refuse caller HEAD after an explicit commit reservation", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		ctx := t.Context()
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		base := trees.git(t, "rev-parse", "HEAD")
		params.Worktree.Base = base
		reserved, _, _, err := env.handler.provisionChildCheckout(
			withHostAPIExtensionName(ctx, childTestExtension), env.workspaceID, trees.workspace.Root, params.Worktree,
		)
		if err != nil {
			t.Fatal(err)
		}
		params.Worktree.Base = worktree.CallerHeadBase
		for _, branch := range []string{"feature-x", "main"} {
			trees.git(t, "switch", branch)
			_, err := callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
			assertChildHostCode(t, err, "worktree_name_taken")
			if rows := childHostTestRows(t, env); len(rows) != 0 {
				t.Fatalf("accepted a different base mode on %q: %+v", branch, rows)
			}
		}
		params.Worktree.Base = base
		assertRecoveredChildSession(t, env, params, *reserved)
	})

	t.Run("Should refuse a changed explicit base before accepting a child", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		ctx := t.Context()
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		params.Worktree.Base = "main"
		first, _, err := trees.service.CreateOrAdoptChild(ctx, env.workspaceID, worktree.CreateOptions{
			ID: params.Worktree.ID, Name: params.Worktree.Name, Branch: params.Worktree.Branch,
			BaseRef: params.Worktree.Base, ProfileID: store.DefaultProfileID, ExtensionOwner: childTestExtension,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, base := range []string{"feature-x", trees.git(t, "rev-parse", "feature-x"), "caller_head"} {
			params.Worktree.Base = base
			_, err := callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
			assertChildHostCode(t, err, "worktree_name_taken")
			if rows := childHostTestRows(t, env); len(rows) != 0 {
				t.Fatalf("accepted a child with a different base %q: %+v", base, rows)
			}
		}
		params.Worktree.Base = "main"
		child := mustCreateHostTestChild(t, env, ctx, params)
		if child.Worktree == nil || child.Worktree.Path != first.Path ||
			child.Worktree.BaseCommit != trees.git(t, "rev-parse", "main") {
			t.Fatalf("same explicit base = %+v, want original checkout", child.Worktree)
		}
	})

	for _, action := range []string{"retry", "recover", "discard"} {
		t.Run("Should "+action+" a completed child checkout before the phase update", func(t *testing.T) {
			t.Parallel()
			trees := &childHostTestTrees{}
			env := newChildHostAPITestEnv(t, trees)
			ctx := t.Context()
			params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
			if action == "recover" {
				params.Worktree.Base = "main"
			}
			item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseCheckout)
			before, err := os.Stat(item.Path)
			if err != nil {
				t.Fatal(err)
			}
			if action == "retry" {
				assertRecoveredChildSession(t, env, params, item)
			} else if err := trees.service.RecoverCreations(ctx); err != nil {
				t.Fatal(err)
			}
			stored, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
			gitDir := trees.git(t, "-C", item.Path, "rev-parse", "--absolute-git-dir")
			if err != nil || stored == nil || stored.State != worktree.StateReady ||
				stored.SetupState != worktree.SetupFailed ||
				stored.GitDir != gitDir ||
				stored.CreateRollbackError != "" {
				t.Fatalf("completed checkout = %+v, %v", stored, err)
			}
			if after, err := os.Stat(item.Path); err != nil || !os.SameFile(before, after) {
				t.Fatalf("checkout was replaced during recovery: %v", err)
			}
			switch action {
			case "recover":
				if base := trees.git(
					t,
					"config",
					"--get",
					"branch."+item.Branch+".gh-merge-base",
				); base != item.BaseRef {
					t.Fatalf("recorded branch base = %q, want %q", base, item.BaseRef)
				}
				assertRecoveredChildSession(t, env, params, item)
			case "discard":
				result, err := trees.discardChild(t, env, item)
				if err != nil || result != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
					t.Fatalf("discard recovered checkout = %#v, %v", result, err)
				}
				if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("discard left a checkout: %v", err)
				}
			}
		})
	}

	for _, tc := range []struct {
		file string
		want error
	}{
		{"index", worktree.ErrStatusUnreadable},
		{".git", worktree.ErrSafetyCheckFailed},
	} {
		t.Run("Should recover the original child checkout after repair of "+tc.file, func(t *testing.T) {
			t.Parallel()
			trees := &childHostTestTrees{}
			env := newChildHostAPITestEnv(t, trees)
			ctx := t.Context()
			params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
			item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseCheckout)
			trees.git(t, "worktree", "lock", "--reason", "initializing", item.Path)
			before, err := os.Stat(item.Path)
			if err != nil {
				t.Fatal(err)
			}
			gitDir := trees.git(t, "-C", item.Path, "rev-parse", "--absolute-git-dir")
			path := filepath.Join(item.Path, tc.file)
			if tc.file == "index" {
				path = filepath.Join(gitDir, tc.file)
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("incomplete"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := trees.service.RecoverCreations(ctx); err != nil {
				t.Fatal(err)
			}
			stored, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
			if err != nil || stored == nil || stored.State != worktree.StatePending ||
				stored.PendingPhase != worktree.PhaseCheckout || stored.CreateRollbackError != "" {
				t.Fatalf("unverified checkout after restart = %+v, %v", stored, err)
			}
			err = trees.service.CancelCreate(ctx, item.WorkspaceID, item.ID)
			if !errors.Is(err, tc.want) || !errors.Is(err, worktree.ErrNotReady) {
				t.Fatalf("cancellation = %v, want %v and not ready", err, tc.want)
			}
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			trees.git(t, "worktree", "unlock", item.Path)
			assertRecoveredChildSession(t, env, params, item)
			if after, err := os.Stat(item.Path); err != nil || !os.SameFile(before, after) {
				t.Fatalf("retry replaced the repaired checkout: %v", err)
			}
			ready, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
			if err != nil || ready == nil || ready.State != worktree.StateReady || ready.GitDir != gitDir ||
				ready.SetupState != worktree.SetupFailed {
				t.Fatalf("repaired checkout = %+v, %v", ready, err)
			}
		})
	}

	t.Run("Should keep a populated partial checkout pending through restart and retry", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		ctx := t.Context()
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseCheckout)

		// Git wrote the files before it published the index. The lock cannot identify later user edits.
		trees.git(t, "worktree", "lock", "--reason", "initializing", item.Path)
		trees.git(t, "-C", item.Path, "read-tree", "--empty")
		status := trees.git(t, "-C", item.Path, "status", "--porcelain", "--untracked-files=all")
		if !strings.Contains(status, "D  tracked.txt") || !strings.Contains(status, "?? tracked.txt") {
			t.Fatalf("partial checkout status = %q", status)
		}
		notes := filepath.Join(item.Path, "notes.txt")
		if err := os.WriteFile(notes, []byte("local work"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := trees.service.RecoverCreations(ctx); err != nil {
			t.Fatal(err)
		}
		err := trees.service.CancelCreate(ctx, item.WorkspaceID, item.ID)
		if !errors.Is(err, worktree.ErrNotReady) || !errors.Is(err, worktree.ErrDirtyRequiresForce) {
			t.Fatalf("dirty checkout cancellation after restart = %v", err)
		}
		_, err = callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
		if !errors.Is(err, worktree.ErrNotReady) || !errors.Is(err, worktree.ErrDirtyRequiresForce) {
			t.Fatalf("dirty checkout retry = %v", err)
		}
		if err := trees.service.RemoveForExtension(ctx, &item, ""); !errors.Is(err, worktree.ErrNotReady) {
			t.Fatalf("guarded discard = %v", err)
		}
		stored, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
		if err != nil || stored == nil || stored.ID != item.ID || stored.Path != item.Path ||
			stored.State != worktree.StatePending || stored.PendingPhase != worktree.PhaseCheckout ||
			stored.CreatedHead != item.CreatedHead || stored.Branch != item.Branch || stored.CreateRollbackError != "" {
			t.Fatalf("pending reservation = %+v, %v", stored, err)
		}
		if rows := childHostTestRows(t, env); len(rows) != 0 {
			t.Fatalf("accepted a child before recovery: %+v", rows)
		}
		listing := trees.git(t, "worktree", "list", "--porcelain")
		if !strings.Contains(listing, "locked initializing") {
			t.Fatalf("lost the initialization lock: %s", listing)
		}
		if data, err := os.ReadFile(filepath.Join(item.Path, "tracked.txt")); err != nil || string(data) != "initial" {
			t.Fatalf("partial file = %q, %v", data, err)
		}

		// Preserve the local file outside the checkout. Only this fixture's index was empty.
		saved := filepath.Join(t.TempDir(), "notes.txt")
		if err := os.Rename(notes, saved); err != nil {
			t.Fatal(err)
		}
		trees.git(t, "-C", item.Path, "read-tree", item.CreatedHead)
		assertRecoveredChildSession(t, env, params, item)
		if data, err := os.ReadFile(saved); err != nil || string(data) != "local work" {
			t.Fatalf("saved local file = %q, %v", data, err)
		}
	})

	t.Run("Should cancel a locked child only after the owner preserves ignored files", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		ctx := t.Context()
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseCheckout)
		trees.git(t, "worktree", "lock", "--reason", "initializing", item.Path)
		backup := t.TempDir()
		excludes := filepath.Join(backup, "excludes")
		if err := os.WriteFile(excludes, []byte("local.note\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		trees.git(t, "config", "core.excludesFile", excludes)
		note := filepath.Join(item.Path, "local.note")
		if err := os.WriteFile(note, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		trees.git(t, "-C", item.Path, "check-ignore", "local.note")
		if err := trees.service.RecoverCreations(ctx); err != nil {
			t.Fatal(err)
		}
		err := trees.service.CancelCreate(ctx, item.WorkspaceID, item.Name)
		if !errors.Is(err, worktree.ErrDirtyRequiresForce) {
			t.Fatalf("ignored file cancellation = %v", err)
		}
		stored, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
		if err != nil || stored == nil || stored.State != worktree.StatePending || stored.Path != item.Path {
			t.Fatalf("child after refused cancellation = %+v, %v", stored, err)
		}
		saved := filepath.Join(backup, "local.note")
		if err := os.Rename(note, saved); err != nil {
			t.Fatal(err)
		}
		if err := trees.service.CancelCreate(ctx, item.WorkspaceID, item.ID); err != nil {
			t.Fatal(err)
		}
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("clean canceled checkout still exists: %v", err)
		}
		if data, err := os.ReadFile(saved); err != nil || string(data) != "keep" {
			t.Fatalf("preserved file = %q, %v", data, err)
		}
	})

	for _, change := range []string{"untracked files", "detached HEAD"} {
		t.Run("Should preserve "+change+" in an unlocked checkout during recovery and retry", func(t *testing.T) {
			t.Parallel()
			trees := &childHostTestTrees{}
			env := newChildHostAPITestEnv(t, trees)
			ctx := t.Context()
			params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
			item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseCheckout)
			path := filepath.Join(item.Path, "notes.txt")
			if change == "detached HEAD" {
				trees.git(t, "-C", item.Path, "switch", "--detach")
			} else if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := trees.service.RecoverCreations(ctx); err != nil {
				t.Fatal(err)
			}
			err := trees.service.CancelCreate(ctx, item.WorkspaceID, item.ID)
			if !errors.Is(err, worktree.ErrNotReady) {
				t.Fatalf("unlocked checkout cancellation = %v", err)
			}
			_, err = callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
			if !errors.Is(err, worktree.ErrNotReady) || len(childHostTestRows(t, env)) != 0 {
				t.Fatalf("unexpected adoption of unsafe checkout: %v", err)
			}
			stored, err := env.registry.Worktrees.Get(ctx, item.WorkspaceID, item.ID)
			if err != nil || stored == nil || stored.State != worktree.StatePending ||
				stored.PendingPhase != worktree.PhaseCheckout {
				t.Fatalf("retained checkout = %+v, %v", stored, err)
			}
			if change == "detached HEAD" {
				if branch := trees.git(t, "-C", item.Path, "branch", "--show-current"); branch != "" {
					t.Fatalf("detached checkout now on %q", branch)
				}
			} else if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
				t.Fatalf("local file = %q, %v", data, err)
			}
		})
	}

	for _, action := range []string{"retry", "discard", "preserve"} {
		t.Run("Should "+action+" an interrupted extension checkout after recovery", func(t *testing.T) {
			t.Parallel()
			trees := &childHostTestTrees{}
			env := newChildHostAPITestEnv(t, trees)
			params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
			ctx := t.Context()
			item := trees.interruptedChild(t, env, params.Worktree, worktree.PhaseBranch)
			trees.git(
				t,
				"-c",
				"user.name=Host API Test",
				"-c",
				"user.email=fixture@example.com",
				"-c",
				"commit.gpgsign=false",
				"commit",
				"--allow-empty",
				"-m",
				"advance the lead",
			)
			if action == "preserve" {
				trees.git(t, "branch", "-f", item.Branch, "HEAD")
			}
			if err := trees.service.RecoverCreations(ctx); err != nil {
				t.Fatal(err)
			}
			if recovered, err := env.registry.Worktrees.Get(
				ctx,
				item.WorkspaceID,
				item.ID,
			); err != nil ||
				recovered.State != worktree.StateFailed {
				t.Fatalf("interrupted checkout = %#v, %v", recovered, err)
			}
			if action == "retry" {
				assertRecoveredChildSession(t, env, params, item)
				return
			}
			result, err := trees.discardChild(t, env, item)
			if action == "preserve" {
				assertChildHostCode(t, err, "worktree_not_ready")
				if trees.git(t, "rev-parse", item.Branch) != trees.git(t, "rev-parse", "HEAD") {
					t.Fatal("recovery discarded a new commit")
				}
				return
			}
			if err != nil || result != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
				t.Fatalf("abandoned checkout removal = %#v, %v", result, err)
			}
			if stored, err := env.registry.Worktrees.Get(
				ctx,
				item.WorkspaceID,
				item.ID,
			); err != nil ||
				stored.State != worktree.StateDismissed {
				t.Fatalf("discarded checkout = %#v, %v", stored, err)
			}
		})
	}

	t.Run("Should create a new checkout from detached caller HEAD without copying changes", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostWorktreeParams(t, env, parent)
		trees.git(t, "switch", "--detach", "feature-x")
		base := trees.git(t, "rev-parse", "HEAD")
		for name, content := range map[string]string{"tracked.txt": "modified", "untracked.txt": "untracked"} {
			if err := os.WriteFile(filepath.Join(trees.workspace.Root, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		result := mustCreateHostTestChild(t, env, t.Context(), params)
		if result.Worktree == nil || result.Worktree.BaseCommit != base || result.UncommittedInCaller != 2 {
			t.Fatalf("new checkout = %#v, receipt = %#v", result.Worktree, result)
		}
		info, err := env.sessions.Status(t.Context(), result.SessionID)
		if err != nil || info.WorktreeID != result.Worktree.ID {
			t.Fatalf("new child binding = %#v, %v", info, err)
		}
		tracked, err := os.ReadFile(filepath.Join(result.Worktree.Path, "tracked.txt"))
		if err != nil || string(tracked) != "initial" {
			t.Fatalf("new checkout tracked file = %q, %v", tracked, err)
		}
		if _, err := os.Stat(filepath.Join(result.Worktree.Path, "untracked.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("untracked file copied to child checkout: %v", err)
		}
	})

	t.Run("Should refuse unavailable runtime before creating any artifacts", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		params.Runtime = &apicontract.PromptRuntimeSelectionPayload{Provider: "fake", Model: "unavailable-model"}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "runtime_unavailable")
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
	})

	t.Run("Should undo a new checkout and branch when logical acceptance fails", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		failure := errors.New("injected child accept failure")
		env.handler.sessions = childTestFailingAccept{Manager: env.sessions, err: failure}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		if !errors.Is(err, failure) {
			t.Fatalf("create error = %v, want %v", err, failure)
		}
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
		env.handler.sessions = env.sessions
		created := mustCreateHostTestChild(t, env, t.Context(), params)
		if !created.Created || created.Worktree == nil || created.Worktree.ID != params.Worktree.ID {
			t.Fatalf("same ID could not retry after rollback: %#v", created)
		}
	})

	t.Run("Should preserve checkout changes and allow only the owner to clean up [IT-024]", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		failure := errors.New("injected child accept failure")
		env.handler.sessions = childTestFailingAccept{
			Manager: env.sessions, err: failure,
			beforeFailure: func(ctx context.Context, opts *session.CreateAcceptedOpts) error {
				item, err := trees.service.Resolve(ctx, env.workspaceID, opts.Session.Worktree)
				if err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(item.Path, "tracked.txt"), []byte("keep me"), 0o600); err != nil {
					return err
				}
				_, _, err = trees.runner.Run(ctx, item.Path, "add", "tracked.txt")
				return err
			},
		}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		if !errors.Is(err, failure) || !errors.Is(err, worktree.ErrDirtyRequiresForce) {
			t.Fatalf("create error = %v, want acceptance failure and dirty checkout", err)
		}
		item, err := trees.service.Resolve(t.Context(), env.workspaceID, params.Worktree.ID)
		if err != nil || item.State != worktree.StateReady || item.ExtensionOwner != childTestExtension {
			t.Fatalf("retained checkout = %#v, %v", item, err)
		}
		if got, err := os.ReadFile(filepath.Join(item.Path, "tracked.txt")); err != nil || string(got) != "keep me" {
			t.Fatalf("retained work = %q, %v", got, err)
		}
		assertAbandonedChildCleanup(t, env, trees, item)
	})

	t.Run("Should preserve the checkout when Git cannot read its index [IT-024]", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		const invalidIndex = "corrupt index"
		env.handler.sessions = childTestFailingAccept{
			Manager: env.sessions, err: errors.New("injected child accept failure"),
			beforeFailure: func(ctx context.Context, opts *session.CreateAcceptedOpts) error {
				item, err := trees.service.Resolve(ctx, env.workspaceID, opts.Session.Worktree)
				if err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(item.GitDir, "index"), []byte(invalidIndex), 0o600)
			},
		}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		if !errors.Is(err, worktree.ErrStatusUnreadable) {
			t.Fatalf("create error = %v, want unreadable checkout status", err)
		}
		item, err := trees.service.Resolve(t.Context(), env.workspaceID, params.Worktree.ID)
		if err != nil || item.State != worktree.StateReady {
			t.Fatalf("retained checkout = %#v, %v", item, err)
		}
		raw, err := os.ReadFile(filepath.Join(item.GitDir, "index"))
		if err != nil || string(raw) != invalidIndex {
			t.Fatalf("retained index = %q, %v", raw, err)
		}
	})
}

type childTestFailingAccept struct {
	*session.Manager
	err           error
	beforeFailure func(context.Context, *session.CreateAcceptedOpts) error
}

func (m childTestFailingAccept) CreateAccepted(
	ctx context.Context, opts *session.CreateAcceptedOpts,
) (*session.Info, error) {
	if m.beforeFailure != nil {
		return nil, errors.Join(m.err, m.beforeFailure(ctx, opts))
	}
	return nil, m.err
}

func assertAbandonedChildCleanup(
	t *testing.T, env *hostAPITestEnv, trees *childHostTestTrees, item *worktree.Worktree,
) {
	t.Helper()
	WithHostAPIWorktrees(trees.service, env.registry)(env.handler)
	const remove = "worktrees/remove"
	const foreign = "other-provider"
	for _, name := range []string{childTestExtension, foreign} {
		env.grant(name, []string{remove}, nil)
	}
	params := extensioncontract.WorktreesRemoveParams{WorkspaceID: env.workspaceID, WorktreeID: item.ID}
	_, err := callChildHost(t, env, t.Context(), foreign, remove, params)
	assertChildHostCode(t, err, "worktree_not_found")
	_, err = callChildHost(t, env, t.Context(), childTestExtension, remove, params)
	assertChildHostCode(t, err, "worktree_dirty_requires_force")

	if err := os.WriteFile(filepath.Join(item.Path, "tracked.txt"), []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := trees.runner.Run(t.Context(), item.Path, "add", "tracked.txt"); err != nil {
		t.Fatalf("prepare clean checkout: %v: %s", err, stderr)
	}
	result, err := callChildHost(t, env, t.Context(), childTestExtension, remove, params)
	if err != nil || result != (extensioncontract.WorktreesRemoveResult{Removed: true}) {
		t.Fatalf("remove abandoned checkout = %#v, %v", result, err)
	}
	if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("abandoned checkout remains: %v", err)
	}
}

type childHostTestTrees struct {
	service   *worktree.Service
	runner    *worktree.RealGitRunner
	workspace worktree.Workspace
}

func (f *childHostTestTrees) initialize(t *testing.T, env *hostAPITestEnv) {
	t.Helper()
	var err error
	f.runner, err = worktree.NewRealGitRunner(0)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.workspace = worktree.Workspace{
		ID:            env.workspaceID,
		Name:          "fixture",
		Root:          env.workspace.RootDir,
		WorktreesRoot: root,
	}
	f.git(t, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(f.workspace.Root, "tracked.txt"), []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.git(t, "add", "-A")
	f.git(t, "-c", "user.name=Host API Test", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false",
		"commit", "-m", "initial")
	f.git(t, "switch", "-c", "feature-x")
	f.git(t, "-c", "user.name=Host API Test", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false",
		"commit", "--allow-empty", "-m", "feature")
	f.service = worktree.NewService(env.registry.Worktrees, f.runner, worktree.WithWorkspaceResolver(f),
		worktree.WithConfig(compozyconfig.DefaultWorktreesConfig(), root),
		worktree.WithSessionGuard(hostWorktreeGuard{env: env}))
	t.Cleanup(f.service.Close)
}

func (f *childHostTestTrees) interruptedChild(
	t *testing.T, env *hostAPITestEnv, request *extensioncontract.SessionChildWorktree, phase worktree.PendingPhase,
) worktree.Worktree {
	t.Helper()
	base := request.Base
	mode := worktree.ChildBaseExplicit
	if base == worktree.CallerHeadBase {
		mode = worktree.ChildBaseCallerHead
		base = f.git(t, "rev-parse", "HEAD")
	}
	now := time.Now().UTC()
	item := worktree.Worktree{
		ID: request.ID, ProfileID: store.DefaultProfileID, WorkspaceID: env.workspaceID,
		Name: request.Name, Branch: request.Branch,
		Path:    filepath.Join(f.workspace.WorktreesRoot, f.workspace.Name, request.Name),
		BaseRef: base, CreatedHead: f.git(t, "rev-parse", base), CreatedBranch: true, State: worktree.StatePending,
		PendingPhase: phase, Origin: worktree.OriginManual, SetupState: worktree.SetupNone,
		ExtensionOwner: childTestExtension, ChildBaseMode: mode, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.registry.Worktrees.Insert(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	f.git(t, "branch", item.Branch, item.CreatedHead, "--no-track")
	if phase == worktree.PhaseCheckout {
		f.git(t, "worktree", "add", item.Path, item.Branch)
	}
	return item
}

func (f *childHostTestTrees) discardChild(t *testing.T, env *hostAPITestEnv, item worktree.Worktree) (any, error) {
	t.Helper()
	WithHostAPIWorktrees(f.service, env.registry)(env.handler)
	const remove = "worktrees/remove"
	env.grant(childTestExtension, []string{remove}, nil)
	request := extensioncontract.WorktreesRemoveParams{WorkspaceID: item.WorkspaceID, WorktreeID: item.ID}
	return callChildHost(t, env, t.Context(), childTestExtension, remove, request)
}

func assertRecoveredChildSession(
	t *testing.T, env *hostAPITestEnv, params extensioncontract.SessionsChildCreateParams, item worktree.Worktree,
) {
	t.Helper()
	child := mustCreateHostTestChild(t, env, t.Context(), params)
	if child.Worktree == nil || child.Worktree.ID != item.ID || child.Worktree.Path != item.Path ||
		child.Worktree.BaseCommit != item.CreatedHead {
		t.Fatalf("recovered checkout = %#v, want the original path and base", child.Worktree)
	}
}

func (f *childHostTestTrees) git(t *testing.T, args ...string) string {
	t.Helper()
	out, stderr, err := f.runner.Run(t.Context(), f.workspace.Root, args...)
	if err != nil {
		t.Fatalf("git %v = %v: %s", args, err, stderr)
	}
	return strings.TrimSpace(string(out))
}

func (f *childHostTestTrees) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	return f.workspace, nil
}

func (f *childHostTestTrees) ListWorktreeWorkspaces(context.Context) ([]worktree.Workspace, error) {
	return []worktree.Workspace{f.workspace}, nil
}

func (f *childHostTestTrees) ResolveSessionWorktree(
	ctx context.Context,
	workspaceID, ref string,
) (string, string, error) {
	item, err := f.service.Resolve(ctx, workspaceID, ref)
	if err != nil {
		return "", "", err
	}
	return item.ID, item.Path, nil
}

func childHostWorktreeParams(
	t *testing.T,
	env *hostAPITestEnv,
	parent string,
) extensioncontract.SessionsChildCreateParams {
	t.Helper()
	params := childHostTestParams(t, env, parent)
	params.Worktree = &extensioncontract.SessionChildWorktree{
		ID: "wt-child", Name: "child", Branch: "swarm/group/member", Base: "caller_head",
	}
	return params
}

func assertNoHostTestChildWorktree(
	t *testing.T, env *hostAPITestEnv, trees *childHostTestTrees, request *extensioncontract.SessionChildWorktree,
) {
	t.Helper()
	if rows := childHostTestRows(t, env); len(rows) != 0 {
		t.Fatalf("failed creation left sessions: %#v", rows)
	}
	if item, err := trees.service.Get(t.Context(), env.workspaceID, request.ID); !errors.Is(err, worktree.ErrNotFound) {
		t.Fatalf("failed creation left checkout: %#v, %v", item, err)
	}
	if branch := trees.git(t, "branch", "--list", request.Branch); branch != "" {
		t.Fatalf("failed creation left branch: %q", branch)
	}
	if checkouts := trees.git(t, "worktree", "list", "--porcelain"); strings.Contains(checkouts, request.Branch) {
		t.Fatalf("failed creation left a Git checkout: %q", checkouts)
	}
}

type recordingChildCheckoutService struct {
	hostAPIChildWorktrees
	options worktree.CreateOptions
}

func (r *recordingChildCheckoutService) CreateOrAdoptChild(
	ctx context.Context,
	workspace string,
	options worktree.CreateOptions,
) (*worktree.Worktree, bool, error) {
	r.options = options
	return r.hostAPIChildWorktrees.CreateOrAdoptChild(ctx, workspace, options)
}

func TestHostAPICloneDonorSelection(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"caller_head", "main"} {
		for _, linked := range []bool{false, true} {
			t.Run(fmt.Sprintf("Should select donor for base %s linked %t", base, linked), func(t *testing.T) {
				t.Parallel()
				trees := &childHostTestTrees{}
				env := newChildHostAPITestEnv(t, trees)
				path := trees.workspace.Root
				if linked {
					item, _, err := trees.service.CreateOrAdoptChild(
						t.Context(),
						env.workspaceID,
						worktree.CreateOptions{
							ID:        "wt-donor",
							Name:      "Donor",
							Branch:    "donor",
							BaseRef:   "HEAD",
							ProfileID: store.DefaultProfileID,
						},
					)
					if err != nil {
						t.Fatal(err)
					}
					path = item.Path
				}
				recording := &recordingChildCheckoutService{hostAPIChildWorktrees: trees.service}
				handler := &HostAPIHandler{children: hostAPISessionChildren{worktrees: recording}}
				_, _, _, err := handler.provisionChildCheckout(
					t.Context(),
					env.workspaceID,
					path,
					&extensioncontract.SessionChildWorktree{ID: "wt-clone", Name: "Clone", Branch: "clone", Base: base},
				)
				if err != nil {
					t.Fatal(err)
				}
				expected := ""
				if base == "caller_head" {
					expected = path
				}
				if recording.options.DonorPath != expected {
					t.Fatalf("donor=%q want %q", recording.options.DonorPath, expected)
				}
				if recording.options.BaseFromCallerHead != (base == worktree.CallerHeadBase) {
					t.Fatalf("unexpected base source for %q", base)
				}
			})
		}
	}
}
