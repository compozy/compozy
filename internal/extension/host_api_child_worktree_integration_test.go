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
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

func TestHostAPIIntegrationChildWorktreeProvisioning(t *testing.T) {
	t.Parallel()

	for _, scenario := range []string{"manual checkout", "another workspace", "another profile", "another extension"} {
		t.Run("Should scope the integration checkout for "+scenario, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			trees := &childHostTestTrees{}
			env := newChildHostAPITestEnv(t, trees)
			parent := childHostTestParent(t, env, store.DefaultProfileID)
			lead, err := env.sessions.CreateAccepted(ctx, &session.CreateAcceptedOpts{Session: session.CreateOpts{
				ProfileID: store.DefaultProfileID,
				Workspace: env.workspaceID,
				AgentName: "coder",
				Type:      session.SessionTypeUser,
				Lineage:   &store.SessionLineage{ParentSessionID: parent, Kind: store.LineageKindProvenance},
			}})
			if err != nil {
				t.Fatal(err)
			}
			env.grant(
				"swarm",
				[]string{"sessions/children/create", "worktrees/get"},
				[]string{"session.read", "session.write"},
			)
			invocation, finish, err := env.handler.BeginExtensionToolCall(
				ctx,
				GlobalInstanceKey("swarm"),
				toolspkg.ExtensionToolCallRequest{SessionID: lead.ID},
			)
			if err != nil {
				t.Fatal(err)
			}
			defer finish()
			landing := trees.bindingCandidate(t, env, "landing "+scenario)
			get := extensioncontract.WorktreesGetParams{
				WorkspaceID:         env.workspaceID,
				WorktreeID:          landing.ID,
				LandingInvocationID: invocation,
			}
			_, err = callChildHost(t, env, ctx, "swarm", "worktrees/get", get)
			if scenario != "manual checkout" {
				assertChildHostCode(t, err, "worktree_not_found")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			trees.git(
				t,
				"-C",
				landing.Path,
				"-c",
				"user.name=Test",
				"-c",
				"user.email=test@example.com",
				"-c",
				"commit.gpgsign=false",
				"commit",
				"--allow-empty",
				"-m",
				"merge first slice",
			)
			head := trees.git(t, "-C", landing.Path, "rev-parse", "HEAD")
			params := childHostWorktreeParams(t, env, lead.ID)
			params.InvocationID, params.Annotation.Namespace, params.LandingWorktreeID = invocation, "swarm", landing.ID
			create := func() extensioncontract.SessionsChildCreateResult {
				t.Helper()
				result, err := callChildHost(t, env, ctx, "swarm", "sessions/children/create", params)
				if err != nil {
					t.Fatal(err)
				}
				var receipt extensioncontract.SessionsChildCreateResult
				decodeResult(t, result, &receipt)
				return receipt
			}
			own := create()
			if own.Worktree == nil || own.Worktree.BaseCommit != head ||
				trees.git(t, "rev-parse", own.Worktree.Branch) != head ||
				head == trees.git(t, "rev-parse", "HEAD") {
				t.Fatalf("own checkout = %+v, want %s", own.Worktree, head)
			}
			params.Annotation.Name, params.Worktree = "review", nil
			shared := create()
			if shared.Worktree == nil || shared.Worktree.ID != landing.ID || shared.Worktree.Path != landing.Path {
				t.Fatalf("shared checkout = %+v", shared.Worktree)
			}
			for sessionID, checkoutID := range map[string]string{own.SessionID: own.Worktree.ID, shared.SessionID: landing.ID} {
				info, err := env.sessions.Status(ctx, sessionID)
				if err != nil || info.WorktreeID != checkoutID {
					t.Fatalf("session %s = %+v, %v, want worktree %s", sessionID, info, err, checkoutID)
				}
			}
		})
	}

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

	t.Run("Should bind the current branch and replay without a checkout [IT-001]", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		WithHostAPIWorktrees(trees.service, env.registry)(env.handler)
		ctx := t.Context()
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		first := mustCreateHostTestChild(t, env, ctx, params)
		if first.Worktree == nil {
			t.Fatal("missing first checkout")
		}
		path := first.Worktree.Path
		trees.git(t, "-C", path, "switch", "-c", "topic")
		note := filepath.Join(path, "note.txt")
		if err := os.WriteFile(note, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		params.WorktreeID, params.Worktree = first.Worktree.ID, nil
		_, err := callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "annotation_conflict")
		params.Annotation.Name = "member#1"
		second := mustCreateHostTestChild(t, env, ctx, params)
		want := *first.Worktree
		want.Branch = "topic"
		if !second.Created || second.SessionID == first.SessionID || second.Worktree == nil ||
			*second.Worktree != want {
			t.Fatalf("bound child = %+v, checkout = %+v", second, second.Worktree)
		}
		info, err := env.sessions.Status(ctx, second.SessionID)
		if err != nil || info.WorktreeID != want.ID {
			t.Fatalf("child binding = %+v, %v", info, err)
		}
		record, err := trees.service.Get(ctx, env.workspaceID, want.ID)
		if err != nil || record.Branch != first.Worktree.Branch {
			t.Fatalf("original branch record = %+v, %v", record, err)
		}
		trees.git(t, "-C", path, "switch", "--detach")
		detached := params
		detached.Annotation.Name = "member#2"
		third := mustCreateHostTestChild(t, env, ctx, detached)
		if third.Worktree == nil || third.Worktree.Path != path || third.Worktree.Branch != "" {
			t.Fatalf("detached checkout = %+v", third.Worktree)
		}
		if data, err := os.ReadFile(note); err != nil || string(data) != "keep" {
			t.Fatalf("local note = %q, %v", data, err)
		}
		if err := os.Rename(path, path+"-away"); err != nil {
			t.Fatal(err)
		}
		replay := mustCreateHostTestChild(t, env, ctx, params)
		if replay.Created || replay.SessionID != second.SessionID || replay.Worktree == nil ||
			*replay.Worktree != want {
			t.Fatalf("replayed child = %+v, checkout = %+v", replay, replay.Worktree)
		}
		params.WorktreeID = "wt-other"
		_, err = callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "annotation_conflict")
	})

	for _, tc := range []struct {
		name   string
		reason error
	}{
		{name: "another extension"},
		{name: "another profile"},
		{name: "another workspace"},
		{name: "manual checkout"},
		{name: "unknown ID"},
		{name: "name instead of ID"},
		{name: "own legacy receipt"},
		{name: "foreign legacy receipt"},
		{name: "missing directory", reason: worktree.ErrMissing},
		{name: "removing checkout", reason: worktree.ErrOperationInProgress},
		{name: "busy repository", reason: worktree.ErrOperationInProgress},
		{name: "foreign repository", reason: worktree.ErrAdoptionForeignRepo},
		{name: "different Git directory", reason: worktree.ErrAdoptionForeignRepo},
		{name: "redirected checkout", reason: worktree.ErrSafetyCheckFailed},
		{name: "both checkout fields"},
	} {
		t.Run("Should enforce checkout access for "+tc.name+" [IT-002]", func(t *testing.T) {
			t.Parallel()
			trees := &childHostTestTrees{locks: worktree.NewRepositoryLocks(0)}
			env := newChildHostAPITestEnv(t, trees)
			WithHostAPIWorktrees(trees.service, env.registry)(env.handler)
			ctx := t.Context()
			params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
			item := trees.bindingCandidate(t, env, tc.name)
			params.WorktreeID = item.ID
			if tc.name != "both checkout fields" {
				params.Worktree = nil
			}
			switch tc.name {
			case "unknown ID":
				params.WorktreeID = "wt-unknown"
			case "name instead of ID":
				params.WorktreeID = item.Name
			case "own legacy receipt":
				result := mustCreateHostTestChild(t, env, ctx, params)
				if !result.Created || result.Worktree == nil || result.Worktree.ID != item.ID {
					t.Fatalf("legacy checkout = %+v", result.Worktree)
				}
				return
			}
			result, err := callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
			if result != nil || len(childHostTestRows(t, env)) != 0 {
				t.Fatalf("refused binding returned data or created a child: %+v", result)
			}
			switch {
			case tc.name == "both checkout fields":
				assertRPCErrorCode(t, err, HostAPIInvalidParamsCode)
			case tc.reason != nil:
				assertPromptHostError(t, err, HostAPIUnavailableCode, "checkout_unavailable")
				if got := decodeRPCData(t, err)["reason"]; got != tc.reason.Error() {
					t.Fatalf("checkout reason = %v, want %v", got, tc.reason)
				}
			default:
				assertPromptHostError(t, err, HostAPINotFoundCode, "worktree_not_found")
				for key, value := range decodeRPCData(t, err) {
					if value != "worktree_not_found" {
						t.Fatalf("unexpected refusal field %s = %v", key, value)
					}
				}
			}
		})
	}

	t.Run("Should preserve a bound checkout after failed acceptance [IT-003]", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		WithHostAPIWorktrees(trees.service, env.registry)(env.handler)
		params := childHostTestParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		item := trees.bindingCandidate(t, env, "ready")
		params.WorktreeID = item.ID
		note := filepath.Join(item.Path, "note.txt")
		if err := os.WriteFile(note, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("injected child accept failure")
		var removal error
		env.handler.sessions = childTestFailingAccept{
			Manager: env.sessions, err: failure,
			beforeFailure: func(ctx context.Context, _ *session.CreateAcceptedOpts) error {
				removal = trees.service.RemoveForExtension(ctx, item, "")
				return nil
			},
		}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		if !errors.Is(removal, worktree.ErrOperationInProgress) {
			t.Fatalf("removal during acceptance = %v, want %v", removal, worktree.ErrOperationInProgress)
		}
		if !errors.Is(err, failure) || errors.Is(err, worktree.ErrDirtyRequiresForce) ||
			len(childHostTestRows(t, env)) != 0 {
			t.Fatalf("expected only the acceptance failure, got %v", err)
		}
		stored, err := trees.service.Get(t.Context(), env.workspaceID, item.ID)
		if err != nil || stored.State != worktree.StateReady || stored.Path != item.Path ||
			trees.git(t, "-C", item.Path, "branch", "--show-current") != item.Branch {
			t.Fatalf("retained checkout = %+v, %v", stored, err)
		}
		if data, err := os.ReadFile(note); err != nil || string(data) != "keep" {
			t.Fatalf("retained note = %q, %v", data, err)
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
	locks     *worktree.RepositoryLocks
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
		worktree.WithRepositoryLocks(f.locks), worktree.WithSessionGuard(hostWorktreeGuard{env: env}))
	t.Cleanup(f.service.Close)
}

func (f *childHostTestTrees) bindingCandidate(t *testing.T, env *hostAPITestEnv, scenario string) *worktree.Worktree {
	t.Helper()
	ctx := t.Context()
	opts := worktree.CreateOptions{
		Name: "candidate", BaseRef: "HEAD", ProfileID: store.DefaultProfileID, ExtensionOwner: childTestExtension,
	}
	if strings.HasPrefix(scenario, "landing ") {
		opts.ExtensionOwner = ""
		scenario = strings.TrimPrefix(scenario, "landing ")
	}
	switch scenario {
	case "another extension":
		opts.ExtensionOwner = "other-provider"
	case "another profile":
		opts.ProfileID = env.marketingID
	case "another workspace":
		f.workspace.ID = env.addForeignWorkspace(t).ID
	case "manual checkout", "own legacy receipt", "foreign legacy receipt":
		opts.ExtensionOwner = ""
	}
	item, err := f.service.Create(ctx, f.workspace.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	switch scenario {
	case "own legacy receipt", "foreign legacy receipt":
		owner := childTestExtension
		if scenario == "foreign legacy receipt" {
			owner = "other-provider"
		}
		if err := env.registry.RegisterSession(ctx, &store.SessionInfo{
			ID: "legacy-child", ProfileID: item.ProfileID, WorkspaceID: item.WorkspaceID, WorktreeID: item.ID,
			State: string(session.StateStopped), SessionType: string(session.SessionTypeUser), AgentName: "coder",
			RuntimeStatus: store.SessionRuntimeUnbound, InitiatorKind: "extension", InitiatorID: owner,
			Annotation:       &store.SessionAnnotation{Namespace: owner, Key: "old", Kind: "member", Name: "previous"},
			AnnotationIntent: fmt.Sprintf(`{"intent":{"worktree_id":%q,"worktree_name":%q}}`, item.ID, item.Name),
		}); err != nil {
			t.Fatal(err)
		}
	case "busy repository":
		release, err := f.locks.Acquire(ctx, filepath.Join(f.workspace.Root, ".git"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	case "removing checkout":
		changed, err := env.registry.Worktrees.CompareAndSwapState(
			ctx, item.WorkspaceID, item.ID, worktree.StateReady, worktree.StateRemoving, time.Now().UTC(),
		)
		if err != nil || !changed {
			t.Fatalf("mark checkout as removing = %t, %v", changed, err)
		}
	case "missing directory", "foreign repository", "different Git directory":
		f.git(t, "worktree", "move", item.Path, item.Path+"-away")
		if scenario == "foreign repository" {
			f.git(t, "init", "-b", "main", item.Path)
		}
		if scenario == "different Git directory" {
			f.git(t, "worktree", "add", "--detach", item.Path, "HEAD")
		}
	case "redirected checkout":
		f.git(t, "config", "extensions.worktreeConfig", "true")
		f.git(t, "-C", item.Path, "config", "--worktree", "core.worktree", f.workspace.Root)
	}
	return item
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
