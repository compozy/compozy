package session

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func TestSessionMovePrepareRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, step string
		partial    bool
	}{
		{"the first raw file write", "restoring", true},
		{"the restored milestone", "restored", false},
		{"the setup running milestone", "setup_running", false},
	} {
		t.Run("Should roll back and retry after "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveTargetFixture(t)
			ws, runner, newWorktrees := moveRecoveryWorktrees(t, &f)
			git := newWorktrees()
			original := captureMoveRecoveryFixture(t, &f, git, runner)
			f.s.worktrees = crashMoveImport{MoveWorktrees: git, step: tc.step, partial: tc.partial}
			interruptMovePrepare(t, &f)

			ctx := t.Context()
			row, err := f.s.Journal(ctx, f.manifest.MoveID)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MovePreparing, row.Phase)
			requireMoveEqual(t, tc.step, row.PrepareStep)
			requireMoveEqual(t, "", row.PreparedReceiptJSON)
			resources, err := readMoveTargetResources(&row)
			requireMoveOK(t, err)
			checkout, err := f.db.Worktrees.Get(ctx, ws.ID, resources.WorktreeID)
			requireMoveOK(t, err)
			requireMoveEqual(t, f.manifest.Git.Head, runMoveRecoveryGit(t, runner, ws.Root, "rev-parse", "topic"))
			assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "a.txt"), "dirty a.txt\n")
			if tc.partial {
				_, err = os.Stat(filepath.Join(checkout.Path, "b.txt"))
				requireMoveError(t, err, os.ErrNotExist)
			}

			f.restart(t)
			git = newWorktrees()
			f.s.worktrees = git
			requireMoveOK(t, git.RecoverCreations(ctx))
			reconciled, err := f.db.Worktrees.Get(ctx, ws.ID, checkout.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, worktree.StateReady, reconciled.State)
			requireMoveEqual(t, worktree.SetupFailed, reconciled.SetupState)
			requireMoveOK(t, f.s.Recover(ctx))
			row, err = f.s.Journal(ctx, f.manifest.MoveID)
			requireMoveOK(t, err)
			requireMoveEqual(t, "move_prepare_interrupted", row.ErrorCode)
			requireMoveEqual(t, "", row.PreparedReceiptJSON)
			retired, err := f.db.Worktrees.Get(ctx, ws.ID, checkout.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, worktree.StateDismissed, retired.State)
			_, err = os.Stat(checkout.Path)
			requireMoveError(t, err, os.ErrNotExist)
			requireMoveEqual(t, original, runMoveRecoveryGit(t, runner, ws.Root, "rev-parse", "topic"))
			_, err = f.s.Prepare(ctx, &f.manifest, "controller", f.open)
			requireMoveEqual(t, "move_prepare_interrupted", MoveErrorCode(err))

			f.manifest.Attempt++
			receipt, err := f.s.Prepare(ctx, &f.manifest, "controller", f.open)
			requireMoveOK(t, err)
			requireMoveEqual(t, int64(2), receipt.Attempt)
			prepared, err := f.h.manager.Status(ctx, receipt.SessionID)
			requireMoveOK(t, err)
			imported, err := f.db.Worktrees.Get(ctx, ws.ID, prepared.WorktreeID)
			requireMoveOK(t, err)
			requireMoveEqual(t, worktree.StateReady, imported.State)
			requireMoveEqual(t, f.manifest.Git.Head, runMoveRecoveryGit(t, runner, imported.Path, "rev-parse", "HEAD"))
			for _, name := range []string{"a.txt", "b.txt"} {
				assertMoveRecoveryFile(t, filepath.Join(imported.Path, name), "dirty "+name+"\n")
			}
		})
	}
	t.Run("Should refuse a fourth prepare after three interrupted attempts", func(t *testing.T) {
		t.Parallel()
		f := newMoveTargetFixture(t)
		ws, runner, newWorktrees := moveRecoveryWorktrees(t, &f)
		git := newWorktrees()
		original := captureMoveRecoveryFixture(t, &f, git, runner)
		for _, step := range []string{"restoring", "restored", "setup_running"} {
			f.s.worktrees = crashMoveImport{MoveWorktrees: git, step: step, partial: step == "restoring"}
			interruptMovePrepare(t, &f)
			f.restart(t)
			git = newWorktrees()
			f.s.worktrees = git
			requireMoveOK(t, git.RecoverCreations(t.Context()))
			requireMoveOK(t, f.s.Recover(t.Context()))
			f.manifest.Attempt++
		}
		requireMoveEqual(t, int64(4), f.manifest.Attempt)
		_, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
		requireMoveError(t, err, ErrMoveConflict)
		row, err := f.s.Journal(t.Context(), f.manifest.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, int64(3), row.Attempt)
		requireMoveEqual(t, "move_prepare_interrupted", row.ErrorCode)
		requireMoveEqual(t, "", row.PreparedReceiptJSON)
		requireMoveEqual(t, original, runMoveRecoveryGit(t, runner, ws.Root, "rev-parse", "topic"))
	})
}

func moveRecoveryWorktrees(
	t *testing.T, f *moveTargetFixture,
) (worktree.Workspace, *worktree.RealGitRunner, func() *worktree.Service) {
	t.Helper()
	ws := worktree.Workspace{ID: f.h.workspaceID, Name: f.h.workspaceName, Root: f.h.workspace}
	runner, err := worktree.NewRealGitRunner(10 * time.Second)
	requireMoveOK(t, err)
	root := t.TempDir()
	return ws, runner, func() *worktree.Service {
		service := worktree.NewService(f.db.Worktrees, runner,
			worktree.WithConfig(config.DefaultWorktreesConfig(), root),
			worktree.WithWorkspaceResolver(moveRecoveryResolver{ws}))
		t.Cleanup(service.Close)
		return service
	}
}

type moveRecoveryResolver struct{ workspace worktree.Workspace }

func (r moveRecoveryResolver) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	return r.workspace, nil
}

func (r moveRecoveryResolver) ListWorktreeWorkspaces(context.Context) ([]worktree.Workspace, error) {
	return []worktree.Workspace{r.workspace}, nil
}

func runMoveRecoveryGit(t *testing.T, runner *worktree.RealGitRunner, dir string, args ...string) string {
	t.Helper()
	stdout, stderr, err := runner.Run(t.Context(), dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, stderr)
	}
	return strings.TrimSpace(string(stdout))
}

func assertMoveRecoveryFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	requireMoveOK(t, err)
	requireMoveEqual(t, want, string(data))
}

func captureMoveRecoveryFixture(
	t *testing.T, f *moveTargetFixture, git *worktree.Service, runner *worktree.RealGitRunner,
) string {
	t.Helper()
	source := t.TempDir()
	runMoveRecoveryGit(t, runner, source, "init", "-b", "main")
	runMoveRecoveryGit(t, runner, source, "config", "user.name", "Move Tests")
	runMoveRecoveryGit(t, runner, source, "config", "user.email", "move@example.test")
	runMoveRecoveryGit(t, runner, source, "config", "commit.gpgsign", "false")
	write := func(name, data string) {
		t.Helper()
		requireMoveOK(t, os.WriteFile(filepath.Join(source, name), []byte(data+"\n"), 0o600))
	}
	write("a.txt", "base")
	write("b.txt", "base")
	runMoveRecoveryGit(t, runner, source, "add", "a.txt", "b.txt")
	runMoveRecoveryGit(t, runner, source, "commit", "-m", "base")
	runMoveRecoveryGit(t, runner, f.h.workspace, "clone", "--no-local", source, ".")
	runMoveRecoveryGit(t, runner, f.h.workspace, "branch", "topic", "HEAD")
	base := runMoveRecoveryGit(t, runner, f.h.workspace, "rev-parse", "topic")
	runMoveRecoveryGit(t, runner, source, "remote", "add", "origin", "https://example.invalid/acme/project.git")
	runMoveRecoveryGit(t, runner, source, "switch", "-c", "topic")
	write("committed.txt", "topic")
	runMoveRecoveryGit(t, runner, source, "add", "committed.txt")
	runMoveRecoveryGit(t, runner, source, "commit", "-m", "topic")
	write("a.txt", "dirty a.txt")
	write("b.txt", "dirty b.txt")
	capture, err := git.CaptureForMove(t.Context(), worktree.Worktree{Path: source}, worktree.CaptureOptions{
		MoveID: f.manifest.MoveID, BundlePath: filepath.Join(t.TempDir(), "payload.bundle"),
	})
	requireMoveOK(t, err)
	data, err := os.ReadFile(capture.BundlePath)
	requireMoveOK(t, err)
	f.manifest.Git = MoveGit{
		Branch: capture.Branch, TargetBranch: capture.Branch, Head: capture.Head,
		Index: capture.IndexCommit, Worktree: capture.WorktreeCommit, SelfContained: capture.SelfContained,
	}
	f.manifest.Parts[0] = moveBundlePart(capture)
	open := f.open
	f.open = func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
		if part.Name == "bundle" {
			return io.NopCloser(bytes.NewReader(data)), nil
		}
		return open(ctx, part)
	}
	return base
}

type interruptedMoveImport struct{}

type crashMoveImport struct {
	MoveWorktrees
	step    string
	partial bool
}

func (c crashMoveImport) ImportMove(
	ctx context.Context, ws worktree.Workspace, input worktree.ImportInput,
) (worktree.Worktree, error) {
	if c.partial {
		input.AfterRestoreFile = func(context.Context, string) error { panic(interruptedMoveImport{}) }
	} else {
		step := input.OnStep
		input.OnStep = func(ctx context.Context, current string) error {
			if err := step(ctx, current); err != nil {
				return err
			}
			if current == c.step {
				panic(interruptedMoveImport{})
			}
			return nil
		}
	}
	return c.MoveWorktrees.ImportMove(ctx, ws, input)
}

func interruptMovePrepare(t *testing.T, f *moveTargetFixture) {
	t.Helper()
	defer func() {
		// The simulated crash skips error-driven rollback and leaves the same journal and Git state for boot recovery.
		value := recover()
		if _, ok := value.(interruptedMoveImport); !ok {
			t.Fatalf("prepare did not reach the crash point: %v", value)
		}
	}()
	_, err := f.s.Prepare(t.Context(), &f.manifest, "controller", f.open)
	if err != nil {
		t.Errorf("prepare returned before the crash point: %v", err)
	}
}

func TestRecoverLeavesUnsupportedPreparingMoveUntouched(t *testing.T) {
	t.Parallel()
	f := newMoveTargetFixture(t)
	ws, runner, newWorktrees := moveRecoveryWorktrees(t, &f)
	git := newWorktrees()
	captureMoveRecoveryFixture(t, &f, git, runner)
	f.s.worktrees = crashMoveImport{MoveWorktrees: git, step: "restored"}
	interruptMovePrepare(t, &f)

	ctx := t.Context()
	interrupted, err := f.s.Journal(ctx, f.manifest.MoveID)
	requireMoveOK(t, err)
	resources, err := readMoveTargetResources(&interrupted)
	requireMoveOK(t, err)
	checkout, err := f.db.Worktrees.Get(ctx, ws.ID, resources.WorktreeID)
	requireMoveOK(t, err)

	unsupported := interrupted
	unsupported.MoveID = "mv_00000000000000000000000002"
	unsupported.Protocol = "session_move/999"
	unsupported.SessionID = "sess_future_move"
	unsupported.TargetSessionID = unsupported.SessionID
	// Transfer the interrupted checkout's recovery record to the unsupported row.
	// The supported row still owns its target session directory.
	interrupted.OwnedResourcesJSON = "{}"
	requireMoveOK(t, f.s.update(ctx, &interrupted, false))
	requireMoveOK(t, f.db.InsertSessionMove(ctx, &unsupported))
	dir := filepath.Join(f.h.manager.homePaths.SessionsDir, unsupported.SessionID)
	requireMoveOK(t, os.Mkdir(dir, 0o700))
	before, found, err := f.db.SessionMove(ctx, unsupported.MoveID)
	requireMoveOK(t, err)
	requireMoveEqual(t, true, found)

	futureActive := unsupported
	futureActive.MoveID = "mv_00000000000000000000000003"
	futureActive.Phase = store.MoveActive
	futureActive.OwnedResourcesJSON = "unknown future encoding"
	requireMoveOK(t, f.db.InsertSessionMove(ctx, &futureActive))

	f.restart(t)
	git = newWorktrees()
	f.s.worktrees = git
	requireMoveOK(t, git.RecoverCreations(ctx))
	err = f.s.Recover(ctx)
	requireMoveError(t, err, remoteproto.ErrMoveProtocolUnsupported)
	requireMoveContains(t, err.Error(), unsupported.MoveID)
	requireMoveContains(t, err.Error(), futureActive.MoveID)
	for _, verifyKeys := range []bool{false, true} {
		requireMoveOK(t, f.s.reconcile(ctx, false, verifyKeys))
	}
	after, found, err := f.db.SessionMove(ctx, unsupported.MoveID)
	requireMoveOK(t, err)
	requireMoveEqual(t, true, found)
	requireMoveEqual(t, before, after)
	_, err = os.Stat(dir)
	requireMoveOK(t, err)
	assertMoveRecoveryFile(t, filepath.Join(checkout.Path, "a.txt"), "dirty a.txt\n")
	recovered, err := f.s.Journal(ctx, interrupted.MoveID)
	requireMoveOK(t, err)
	requireMoveEqual(t, "move_prepare_interrupted", recovered.ErrorCode)
}
