package worktree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
)

type moveFixture struct {
	t                    *testing.T
	runner               *RealGitRunner
	root, source, target string
	ws                   Workspace
}

func newMoveFixture(t *testing.T) moveFixture {
	t.Helper()
	runner, err := NewRealGitRunner(10 * time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	root := t.TempDir()
	runner.environ = func() []string {
		return append(os.Environ(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(root, "gitconfig"))
	}
	f := moveFixture{
		t:      t,
		runner: runner,
		root:   root,
		source: filepath.Join(root, "source"),
		target: filepath.Join(root, "target"),
	}
	f.ws = Workspace{ID: "ws-move", Name: "Project", Root: f.target, WorktreesRoot: filepath.Join(root, "managed")}
	f.git(root, "init", "-b", "main", f.source)
	f.git(f.source, "config", "user.name", "Move Tests")
	f.git(f.source, "config", "user.email", "move@example.test")
	f.write(f.source, "a.txt", "before\n")
	f.write(f.source, "b.txt", "before\n")
	f.write(f.source, "c.txt", "before\n")
	f.write(f.source, ".gitignore", ".env*\nnode_modules/\nlogs/\n")
	f.git(f.source, "add", ".")
	f.git(f.source, "commit", "-m", "base")
	f.git(root, "clone", "--no-local", f.source, f.target)
	f.git(f.source, "remote", "add", "origin", "https://example.invalid/project.git")
	f.git(f.source, "update-ref", "refs/remotes/origin/main", f.git(f.source, "rev-parse", "HEAD"))
	f.git(f.source, "branch", "-m", "topic")
	return f
}

func (f moveFixture) git(dir string, args ...string) string {
	f.t.Helper()
	out, _, err := f.runner.Run(f.t.Context(), dir, args...)
	if err != nil {
		f.t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func (f moveFixture) write(dir, path, content string) {
	f.t.Helper()
	dest := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		f.t.Fatalf("unexpected error: %v", err)
	}
	if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
		f.t.Fatalf("unexpected error: %v", err)
	}
}

func (f moveFixture) service(runner GitRunner, settings config.WorktreesConfig, extra ...Option) *Service {
	f.t.Helper()
	opts := []Option{WithWorkspaceResolver(staticWorkspaceResolver{workspaces: map[string]Workspace{f.ws.ID: f.ws}}),
		WithConfig(settings, f.ws.WorktreesRoot), WithCapabilityGate(readyCapabilityGate())}
	return NewService(newMemoryWorktreeStore(), runner, append(opts, extra...)...)
}

func (f moveFixture) capture(s *Service, source string, known ...string) MoveCapture {
	f.t.Helper()
	c, err := s.CaptureForMove(f.t.Context(), Worktree{Path: source}, CaptureOptions{
		MoveID: "move-abc", BundlePath: filepath.Join(f.t.TempDir(), "move-abc.1.bundle"), KnownCommits: known,
	})
	if err != nil {
		f.t.Fatalf("unexpected error: %v", err)
	}
	return c
}

func (f moveFixture) importInput(c MoveCapture) ImportInput {
	f.t.Helper()
	return ImportInput{Capture: c, Create: CreateOptions{ProfileID: testWorktreeProfileID, Name: "arrived"}}
}

func (f moveFixture) expectFile(dir, path, content string) {
	f.t.Helper()
	actual, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		f.t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal([]byte(content), actual) {
		f.t.Fatalf("%s: got %d bytes, want %d", path, len(actual), len(content))
	}
}

type moveInterceptRunner struct {
	*RealGitRunner
	after    func(string, []string)
	fail     func([]string) error
	commands [][]string
	limits   []time.Duration
}

func (r *moveInterceptRunner) runMoveGit(ctx context.Context, dir string, opts moveGitOptions, args ...string) error {
	r.commands, r.limits = append(r.commands, slices.Clone(args)), append(r.limits, opts.timeout)
	if r.fail != nil {
		if err := r.fail(args); err != nil {
			return err
		}
	}
	err := r.RealGitRunner.runMoveGit(ctx, dir, opts, args...)
	if err == nil && r.after != nil {
		r.after(dir, args)
	}
	return err
}

func TestMoveCapture(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the real index and capture staged unstaged and untracked state", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.git(f.source, "commit", "--allow-empty", "-m", "unpushed one")
		f.git(f.source, "commit", "--allow-empty", "-m", "unpushed two")
		f.write(f.source, "a.txt", "staged\n")
		f.git(f.source, "add", "a.txt")
		f.write(f.source, "b.txt", "unstaged B\n")
		f.write(f.source, "c.txt", "unstaged C\n")
		f.write(f.source, "new.txt", "untracked\n")
		f.write(f.source, ".env", "ignored\n")
		index := filepath.Join(f.source, ".git", "index")
		before, err := os.ReadFile(index)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		stat, err := os.Stat(index)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		c := f.capture(s, f.source)
		checkMoveEqual(t, c.UnpushedCommits, 2)
		checkMoveEqual(t, c.Staged, 1)
		checkMoveEqual(t, c.Unstaged, 3)
		checkMoveEqual(t, f.git(f.source, "show", c.WorktreeCommit+":new.txt"), "untracked")
		if strings.Contains(f.git(f.source, "ls-tree", "-r", "--name-only", c.WorktreeCommit), ".env") {
			t.Fatalf(
				"unexpected containment of %q in %v",
				".env",
				f.git(f.source, "ls-tree", "-r", "--name-only", c.WorktreeCommit),
			)
		}
		after, err := os.ReadFile(index)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, after, before)
		current, err := os.Stat(index)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, current.ModTime(), stat.ModTime())
	})
}

func TestMoveImport(t *testing.T) {
	t.Parallel()
	t.Run("Should transfer staged-only changes raw files modes and the index without pushing", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		runner := &moveInterceptRunner{RealGitRunner: f.runner}
		s := f.service(runner, config.DefaultWorktreesConfig())
		base := f.git(f.source, "rev-parse", "HEAD")
		f.write(f.source, "a.txt", "stage only\n")
		f.write(f.source, "added.txt", "new stage only\n")
		if err := os.Remove(filepath.Join(f.source, "b.txt")); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		f.git(f.source, "add", "-u", "b.txt")
		f.git(f.source, "add", "a.txt", "added.txt")
		f.write(f.source, "c.txt", "#!/bin/sh\n")
		if runtime.GOOS != "windows" {
			if err := os.Chmod(filepath.Join(f.source, "c.txt"), 0o755); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		}
		binary := strings.Repeat("\x00\xff\x81Z", (1<<18)+10)
		f.write(f.source, "binary", binary)
		f.write(f.source, ".env", "source-only\n")
		c := f.capture(s, f.source, base)
		before := f.git(f.target, "for-each-ref", "refs/remotes/origin")
		item, err := s.ImportMove(t.Context(), f.ws, f.importInput(c))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, f.git(item.Path, "rev-parse", "HEAD"), c.Head)
		checkMoveEqual(t, f.git(item.Path, "diff", "--cached", "--name-only"), "a.txt\nadded.txt\nb.txt")
		checkMoveEqual(t, f.git(item.Path, "status", "--porcelain"), f.git(f.source, "status", "--porcelain"))
		f.expectFile(item.Path, "a.txt", "stage only\n")
		f.expectFile(item.Path, "added.txt", "new stage only\n")
		f.expectFile(item.Path, "c.txt", "#!/bin/sh\n")
		f.expectFile(item.Path, "binary", binary)
		_, err = os.Stat(filepath.Join(item.Path, "b.txt"))
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("got error %v, want %v", err, os.ErrNotExist)
		}
		_, err = os.Stat(filepath.Join(item.Path, ".env"))
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("got error %v, want %v", err, os.ErrNotExist)
		}
		info, err := os.Stat(c.BundlePath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if runtime.GOOS != "windows" {
			checkMoveEqual(t, info.Mode().Perm(), os.FileMode(0o600))
			executable, err := os.Stat(filepath.Join(item.Path, "c.txt"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if executable.Mode()&0o100 == 0 {
				t.Fatalf("unexpected value %v", executable.Mode()&0o100)
			}
		}
		checkMoveEqual(t, f.git(f.target, "for-each-ref", "refs/remotes/origin"), before)
		checkMoveEqual(t, f.git(f.target, "for-each-ref", "refs/compozy/move"), "")
		for i, args := range runner.commands {
			if slices.Contains(args, "push") {
				t.Fatalf("unexpected containment of %q in %v", "push", args)
			}
			// A large bundle needs more than the default limit of the runner. The phase of the move is shorter.
			if limit := runner.limits[i]; limit < config.DefaultSessionMoveConfig().PhaseTimeout {
				t.Fatalf("limit of %v = %v, want at least the phase of a move", args, limit)
			}
		}
	})
	t.Run("Should name the Git command that reached its time limit", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		runner := &moveInterceptRunner{RealGitRunner: f.runner, fail: func(args []string) error {
			if slices.Contains(args, "bundle") {
				return context.DeadlineExceeded
			}
			return nil
		}}
		_, err := f.service(runner, config.DefaultWorktreesConfig()).CaptureForMove(
			t.Context(), Worktree{Path: f.source},
			CaptureOptions{MoveID: "slow", BundlePath: filepath.Join(f.root, "slow.bundle")},
		)
		slow, ok := errors.AsType[*ErrMoveGitTimeout](err)
		if !ok || slow.Command != "bundle" || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("CaptureForMove() error = %v, want the time limit of git bundle", err)
		}
	})
}

func TestMoveCaptureStability(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		repeat, untracked bool
	}{
		{name: "Should retry one rewrite after building the working tree"},
		{name: "Should detect repeated same-size tracked rewrites", repeat: true},
		{name: "Should detect repeated same-size untracked rewrites", repeat: true, untracked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			path := "a.txt"
			if tc.untracked {
				path = "untracked"
			}
			f.write(f.source, path, "edited A\n")
			status := f.git(f.source, "status", "--porcelain")
			writes := 0
			runner := &moveInterceptRunner{RealGitRunner: f.runner, after: func(dir string, args []string) {
				if dir != f.source || !slices.Equal(args, []string{"write-tree"}) {
					return
				}
				writes++
				if writes == 2 || (tc.repeat && writes == 6) {
					f.write(dir, path, fmt.Sprintf("edited %d\n", writes))
					checkMoveEqual(t, f.git(dir, "status", "--porcelain"), status)
				}
			}}
			s := f.service(runner, config.DefaultWorktreesConfig())
			capture, err := s.CaptureForMove(t.Context(), Worktree{Path: f.source}, CaptureOptions{
				MoveID: "unstable", BundlePath: filepath.Join(f.root, "snapshot.bundle"),
			})
			if tc.repeat {
				if !errors.Is(err, ErrMoveCaptureUnstable) {
					t.Fatalf("got error %v, want %v", err, ErrMoveCaptureUnstable)
				}
				checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/compozy/move"), "")
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				checkMoveEqual(t, f.git(f.source, "show", capture.WorktreeCommit+":"+path), "edited 2")
			}
			checkMoveEqual(t, writes, 8)
		})
	}
}

func TestMoveSizeLimit(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an over-limit estimate and accept an exact bundle limit", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.write(f.source, "large", strings.Repeat("x", (1<<20)+1))
		est, err := s.EstimateMove(t.Context(), Worktree{Path: f.source}, 1<<20, nil)
		tooLarge, ok := errors.AsType[*ErrMoveBundleTooLarge](err)
		if !ok {
			t.Fatalf("estimate error: %v", err)
		}
		checkMoveEqual(t, tooLarge.Size, est.Bytes)
		if est.Bytes <= int64(1<<20) {
			t.Fatalf("got %v, want greater than %v", est.Bytes, int64(1<<20))
		}
		if !tooLarge.Estimated {
			t.Fatal("expected tooLarge.Estimated")
		}
		path := filepath.Join(f.root, "exact.bundle")
		if err := os.WriteFile(path, make([]byte, 1<<20), 0o600); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		size, _, err := moveBundleDigest(path, 1<<20)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, size, int64(1<<20))
	})
}

func TestMoveRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		setup    func(moveFixture)
		expected error
	}{
		{"Should refuse a detached checkout", func(f moveFixture) { f.git(f.source, "switch", "--detach") }, ErrMoveDetachedHead},
		{"Should refuse an open merge", func(f moveFixture) {
			f.git(f.source, "commit", "--allow-empty", "-m", "ours")
			theirs := f.git(f.source, "commit-tree", "HEAD^{tree}", "-p", "HEAD~1", "-m", "theirs")
			f.git(f.source, "merge", "--no-commit", theirs)
		}, ErrMoveOperationInProgress},
		{"Should refuse an open cherry-pick", func(f moveFixture) {
			f.git(f.source, "update-ref", "CHERRY_PICK_HEAD", "HEAD")
		}, ErrMoveOperationInProgress},
		{"Should refuse an open revert", func(f moveFixture) {
			f.git(f.source, "update-ref", "REVERT_HEAD", "HEAD")
		}, ErrMoveOperationInProgress},
		{"Should refuse an open rebase", func(f moveFixture) {
			f.git(f.source, "commit", "--allow-empty", "-m", "stop here")
			f.git(f.source, "-c", "sequence.editor=sed -i.bak s/^pick/edit/", "rebase", "-i", "--keep-empty", "HEAD~1")
		}, ErrMoveOperationInProgress},
		{"Should refuse an open patch series", func(f moveFixture) {
			f.write(f.source, ".git/rebase-apply/applying", "")
		}, ErrMoveOperationInProgress},
		{"Should refuse a repository without origin", func(f moveFixture) { f.git(f.source, "remote", "remove", "origin") }, ErrMoveNoOrigin},
		{"Should refuse an unpushed LFS pointer", func(f moveFixture) {
			f.write(f.source, "asset", "version https://git-lfs.github.com/spec/v1\noid sha256:"+strings.Repeat("a", 64)+"\nsize 919\n")
			f.git(f.source, "add", "asset")
			f.git(f.source, "commit", "-m", "local LFS pointer")
		}, ErrMoveLFSUnpushed},
		{"Should refuse a dirty nested repository", func(f moveFixture) {
			nested := filepath.Join(f.source, "vendor", "x")
			f.git(f.source, "init", nested)
			f.write(nested, "dirty", "new")
		}, &ErrMoveNestedRepoDirty{Path: "vendor/x"}},
		{"Should refuse a filesystem origin rewritten from HTTPS", func(f moveFixture) {
			f.git(f.source, "config", "url.file:///tmp/.insteadOf", "https://example.invalid/")
		}, &ErrMoveOriginTransportUnsupported{Scheme: "file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			tc.setup(f)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			_, err := s.EstimateMove(t.Context(), Worktree{Path: f.source}, 0, nil)
			switch want := tc.expected.(type) {
			case *ErrMoveNestedRepoDirty:
				got, ok := errors.AsType[*ErrMoveNestedRepoDirty](err)
				if !ok {
					t.Fatalf("error: %v", err)
				}
				checkMoveEqual(t, got.Path, want.Path)
			case *ErrMoveOriginTransportUnsupported:
				got, ok := errors.AsType[*ErrMoveOriginTransportUnsupported](err)
				if !ok {
					t.Fatalf("error: %v", err)
				}
				checkMoveEqual(t, got.Scheme, want.Scheme)
			default:
				if !errors.Is(err, want) {
					t.Fatalf("got error %v, want %v", err, want)
				}
			}
		})
	}
}

type moveVerificationRunner struct {
	*RealGitRunner
}

func (r moveVerificationRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	if slices.Equal(args, []string{"rev-parse", "--verify", "refs/heads/topic^{commit}"}) {
		return nil, []byte("temporary verification failure"), errors.New("verification unavailable")
	}
	return r.RealGitRunner.Run(ctx, dir, args...)
}

func TestMoveBranchUpdate(t *testing.T) {
	t.Parallel()
	t.Run("Should undo the branch and release the name after queued verification fails", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(moveVerificationRunner{f.runner}, config.DefaultWorktreesConfig())
		in := f.importInput(f.capture(s, f.source))
		planned := make(chan MoveBranchUpdate, 1)
		in.BeforeBranchUpdate = func(_ context.Context, update MoveBranchUpdate) error {
			planned <- update
			return nil
		}
		if !s.checkoutSlots.TryAcquire(defaultCheckoutConcurrency) {
			t.Fatal("checkout slots are busy")
		}
		done := make(chan error, 1)
		go func() {
			_, err := s.ImportMove(t.Context(), f.ws, in)
			done <- err
		}()
		var update MoveBranchUpdate
		select {
		case update = <-planned:
		case err := <-done:
			t.Fatalf("move ended before branch update: %v", err)
		}
		// The import must release the repository lock before checkout admission.
		unlock, err := s.locks.Acquire(t.Context(), update.CommonDir)
		s.checkoutSlots.Release(defaultCheckoutConcurrency)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
		if err := <-done; !errors.Is(err, ErrBaseRefNotFound) ||
			!strings.Contains(err.Error(), "temporary verification failure") {
			t.Fatalf("expected a queued verification error, got %v", err)
		}
		if _, err := s.store.Get(t.Context(), f.ws.ID, update.WorktreeID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("the failed move kept a reservation: %v", err)
		}
		checkMoveEqual(t, f.git(f.target, "for-each-ref", "refs/heads/topic"), "")
		if err := s.RollbackMoveImport(t.Context(), f.ws, update); err != nil {
			t.Fatalf("repeat rollback: %v", err)
		}
		in.BeforeBranchUpdate = nil
		item, err := s.ImportMove(t.Context(), f.ws, in)
		if err != nil || item.Name != in.Create.Name || item.State != StateReady {
			t.Fatalf("retry returned %+v, %v", item, err)
		}
	})
	t.Run("Should release only the failed move reservation that owns the branch update", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		head := f.git(f.target, "rev-parse", "HEAD")
		f.git(f.target, "branch", "topic", head)
		row := Worktree{
			WorkspaceID: f.ws.ID, ID: "wt_move", Name: "arrived", State: StateFailed,
			Branch: "topic", CreatedHead: head, PendingPhase: PhaseBranch, CreatedAt: time.Now().UTC(),
		}
		if err := s.store.Insert(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		update := MoveBranchUpdate{WorktreeID: row.ID, Branch: row.Branch, Old: head, New: head,
			CreatedAt: row.CreatedAt.Add(-time.Second)}
		if err := s.RollbackMoveImport(t.Context(), f.ws, update); !errors.Is(err, errCheckoutReplaced) {
			t.Fatalf("stale move rollback error = %v", err)
		}
		current, err := s.store.Get(t.Context(), f.ws.ID, row.ID)
		if err != nil || current == nil || *current != row {
			t.Fatalf("stale rollback changed the reservation: %+v, %v", current, err)
		}
		update.CreatedAt = row.CreatedAt
		if err := s.RollbackMoveImport(t.Context(), f.ws, update); err != nil {
			t.Fatal(err)
		}
		current, err = s.store.Get(t.Context(), f.ws.ID, row.ID)
		if err != nil || current == nil || current.State != StateDismissed {
			t.Fatalf("failed reservation still holds the name: %+v, %v", current, err)
		}
		checkMoveEqual(t, f.git(f.target, "rev-parse", "refs/heads/topic"), head)
	})
	for _, tc := range []struct {
		name, kind string
	}{
		{"Should create an absent branch", "absent"},
		{"Should accept a branch at the incoming commit", "equal"},
		{"Should fast-forward an ancestor", "ancestor"},
		{"Should report both diverged tips", "diverged"},
		{"Should refuse a branch held by another worktree", "held"},
		{"Should reject an unexpected ref update", "race"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			base := f.git(f.source, "rev-parse", "HEAD")
			if tc.kind != "equal" {
				f.git(f.source, "commit", "--allow-empty", "-m", "arriving tip")
			}
			c := f.capture(s, f.source, base)
			switch tc.kind {
			case "equal", "ancestor", "race":
				f.git(f.target, "branch", "topic", base)
			case "diverged":
				f.git(f.target, "-c", "user.name=Test", "-c", "user.email=test@example.test",
					"commit", "--allow-empty", "-m", "target change")
				f.git(f.target, "branch", "topic")
			case "held":
				f.git(f.target, "worktree", "add", "-b", "topic", filepath.Join(f.root, "held"), base)
			}
			in := f.importInput(c)
			if tc.kind == "race" {
				in.BeforeBranchUpdate = func(_ context.Context, update MoveBranchUpdate) error {
					f.git(f.target, "update-ref", "refs/heads/"+update.Branch, update.New, update.Old)
					return nil
				}
			}
			item, err := s.ImportMove(t.Context(), f.ws, in)
			switch tc.kind {
			case "diverged":
				diverged, ok := errors.AsType[*ErrMoveBranchDiverged](err)
				if !ok {
					t.Fatalf("error: %v", err)
				}
				checkMoveEqual(t, diverged.Incoming, c.Head)
				checkMoveEqual(t, diverged.Local, f.git(f.target, "rev-parse", "refs/heads/topic"))
			case "held":
				if !errors.Is(err, ErrBranchHeld) {
					t.Fatalf("got error %v, want %v", err, ErrBranchHeld)
				}
				if !strings.Contains(err.Error(), "held") {
					t.Fatalf("unexpected containment of %q in %v", "held", err.Error())
				}
			case "race":
				if !errors.Is(err, ErrMoveBranchRace) {
					t.Fatalf("got error %v, want %v", err, ErrMoveBranchRace)
				}
				checkMoveEqual(t, f.git(f.target, "rev-parse", "refs/heads/topic"), c.Head)
			default:
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				checkMoveEqual(t, item.State, StateReady)
				checkMoveEqual(t, f.git(f.target, "rev-parse", "refs/heads/topic"), c.Head)
			}
		})
	}
}

func TestMoveShallowHistory(t *testing.T) {
	t.Parallel()
	t.Run("Should move through a shared intermediate commit without the shallow root", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.git(f.source, "commit", "--allow-empty", "-m", "boundary")
		f.git(f.source, "commit", "--allow-empty", "-m", "shared")
		shared := f.git(f.source, "rev-parse", "HEAD")
		source := filepath.Join(f.root, "shallow-source")
		target := filepath.Join(f.root, "shallow-target")
		f.git(f.root, "clone", "--no-local", "--depth=2", f.source, source)
		f.git(f.root, "clone", "--no-local", "--depth=1", f.source, target)
		f.git(source, "remote", "set-url", "origin", "https://example.invalid/project.git")
		f.git(
			source,
			"-c",
			"user.name=Move",
			"-c",
			"user.email=move@example.test",
			"commit",
			"--allow-empty",
			"-m",
			"private",
		)
		estimate, err := s.EstimateMove(t.Context(), Worktree{Path: source}, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(estimate.ShallowRoots) != 1 || !slices.Contains(estimate.Candidates, shared) {
			t.Fatalf("missing intermediate candidate or boundary: %+v", estimate)
		}
		if err := estimate.CheckHistory([]string{shared}); err != nil {
			t.Fatal(err)
		}
		// Simulate a background fetch advancing origin/topic after negotiation.
		f.git(source, "update-ref", "refs/remotes/origin/topic", estimate.Head)
		admission, err := s.EstimateMove(t.Context(), Worktree{Path: source}, 0, []string{shared})
		if err != nil {
			t.Fatal(err)
		}
		if err := admission.CheckHistory([]string{shared}); err != nil {
			t.Fatalf("negotiated intermediate commit lost after ref update: %v", err)
		}
		if err := admission.CheckHistory(nil); !errors.Is(err, ErrMoveShallowRepository) {
			t.Fatalf("uncovered shallow history accepted after ref update: %v", err)
		}
		capture := f.capture(s, source, shared)
		checkMoveEqual(t, capture.Prerequisites, []string{shared})
		f.git(target, "bundle", "verify", capture.BundlePath)
		f.git(target, "bundle", "unbundle", capture.BundlePath)
		checkMoveEqual(t, f.git(target, "cat-file", "-t", estimate.Head), "commit")
	})
	t.Run("Should require coverage on both paths of a shallow merge", func(t *testing.T) {
		t.Parallel()
		roots := []string{"base"}
		candidates := []string{"left", "right", "head", "base"}
		edges := shallowCandidateParents(
			"base\nleft base\nother left\nright base\nhead other right\n",
			roots,
			candidates,
		)
		estimate := MoveEstimate{Head: "head", ShallowRoots: roots, ShallowParents: edges}
		if err := estimate.CheckHistory([]string{"left"}); !errors.Is(err, ErrMoveShallowRepository) {
			t.Fatalf("uncovered second parent: %v", err)
		}
		if err := estimate.CheckHistory([]string{"left", "right"}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should move a shallow branch only with a shared history boundary", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.git(f.source, "commit", "--allow-empty", "-m", "shared boundary")
		base := f.git(f.source, "rev-parse", "HEAD")
		shallow := filepath.Join(f.root, "shallow")
		f.git(f.root, "clone", "--no-local", "--depth=1", f.source, shallow)
		f.git(shallow, "remote", "set-url", "origin", "https://example.invalid/project.git")
		f.git(
			shallow,
			"-c",
			"user.name=Move",
			"-c",
			"user.email=move@example.test",
			"commit",
			"--allow-empty",
			"-m",
			"local",
		)
		f.write(shallow, "a.txt", "staged\n")
		f.git(shallow, "add", "a.txt")
		f.write(shallow, "a.txt", "unstaged\n")
		f.write(shallow, "new", "untracked\n")
		f.write(shallow, ".env", "ignored\n")
		wt := Worktree{Path: shallow}
		estimate, err := s.EstimateMove(t.Context(), wt, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, estimate.ShallowRoots, []string{base})
		checkMoveEqual(t, estimate.UnpushedCommits, 1)
		if !slices.Contains(estimate.Candidates, base) || !slices.Contains(estimate.Candidates, estimate.Head) {
			t.Fatalf("missing history candidates: %v", estimate.Candidates)
		}
		_, err = s.CaptureForMove(t.Context(), wt, CaptureOptions{
			MoveID: "missing", BundlePath: filepath.Join(f.root, "missing.bundle"),
		})
		if !errors.Is(err, ErrMoveShallowRepository) {
			t.Fatalf("capture without a shared boundary: %v", err)
		}
		checkMoveEqual(t, f.git(shallow, "for-each-ref", "refs/compozy/move"), "")
		f.git(f.target, "fetch", "origin", "topic")
		c := f.capture(s, shallow, base)
		checkMoveEqual(t, c.Prerequisites, []string{base})
		item, err := s.ImportMove(t.Context(), f.ws, f.importInput(c))
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(item.Path, "rev-parse", "HEAD"), estimate.Head)
		checkMoveEqual(t, f.git(item.Path, "show", ":a.txt"), "staged")
		f.expectFile(item.Path, "a.txt", "unstaged\n")
		f.expectFile(item.Path, "new", "untracked\n")
		if _, err := os.Stat(filepath.Join(item.Path, ".env")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ignored file on target: %v", err)
		}
		checkMoveEqual(t, f.git(shallow, "rev-parse", "--is-shallow-repository"), "true")
		c.BundlePath = filepath.Join(f.root, "retry.bundle")
		if _, err := s.RebundleForMove(t.Context(), wt, c, nil); !errors.Is(err, ErrMoveShallowRepository) {
			t.Fatalf("self-contained retry from truncated history: %v", err)
		}
	})
}

func TestMoveBundlePrerequisites(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reject missing prerequisites and import a self-contained retry from the frozen snapshot",
		func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			f.git(f.source, "commit", "--allow-empty", "-m", "missing on target")
			known := f.git(f.source, "rev-parse", "HEAD")
			f.write(f.source, "untracked", "frozen\n")
			c := f.capture(s, f.source, known)
			if len(c.Prerequisites) == 0 {
				t.Fatalf("unexpected value %v", c.Prerequisites)
			}
			_, err := s.ImportMove(t.Context(), f.ws, f.importInput(c))
			if !errors.Is(err, ErrMoveBundlePrerequisiteMissing) {
				t.Fatalf("got error %v, want %v", err, ErrMoveBundlePrerequisiteMissing)
			}
			f.write(f.source, "untracked", "later edit\n")
			c.BundlePath = filepath.Join(f.root, "move-abc.2.bundle")
			retry, err := s.RebundleForMove(t.Context(), Worktree{Path: f.source}, c, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !retry.SelfContained {
				t.Fatal("expected retry.SelfContained")
			}
			if c.BundleSHA256 == retry.BundleSHA256 {
				t.Fatalf("values unexpectedly match: %v", c.BundleSHA256)
			}
			item, err := s.ImportMove(t.Context(), f.ws, f.importInput(retry))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			f.expectFile(item.Path, "untracked", "frozen\n")
			if err := s.DropMoveSnapshot(t.Context(), Worktree{Path: f.source}, c); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/compozy/move"), "")
		},
	)
	t.Run(
		"Should negotiate exactly the commits available after fetch or already present on fetch failure",
		func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			base := f.git(f.source, "rev-parse", "HEAD")
			f.git(f.source, "commit", "--allow-empty", "-m", "on origin")
			known := f.git(f.source, "rev-parse", "HEAD")
			remote := filepath.Join(f.root, "remote.git")
			f.git(f.root, "clone", "--bare", "--no-local", f.source, remote)
			f.git(remote, "update-server-info")
			server := httptest.NewServer(http.FileServer(http.Dir(remote)))
			t.Cleanup(server.Close)
			f.git(f.target, "remote", "set-url", "origin", server.URL)
			s := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
			result, err := s.CheckMovePrerequisites(t.Context(), f.ws, []string{known, strings.Repeat("f", len(known))})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, result.Fetch, "ok")
			checkMoveEqual(t, result.KnownCommits, []string{known})
			server.Close()
			result, err = s.CheckMovePrerequisites(
				t.Context(),
				f.ws,
				[]string{known, base, strings.Repeat("f", len(known))},
			)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, result.Fetch, "failed")
			if result.FetchError == "" {
				t.Fatalf("unexpected value %v", result.FetchError)
			}
			checkMoveEqual(t, result.KnownCommits, []string{known, base})
			capture := f.capture(s, f.source, result.KnownCommits...)
			checkMoveEqual(t, capture.Prerequisites, []string{known})
		},
	)
}

func (f moveFixture) placementOrigin(name string) *httptest.Server {
	f.t.Helper()
	remote := filepath.Join(f.root, name+".git")
	f.git(f.root, "clone", "--bare", "--no-local", f.source, remote)
	f.git(remote, "update-server-info")
	path := "/fixtures/" + name + ".git"
	server := httptest.NewServer(http.StripPrefix(path, http.FileServer(http.Dir(remote))))
	f.t.Cleanup(server.Close)
	f.git(f.target, "remote", "set-url", "origin", server.URL+path)
	return server
}

func TestPlacementBase(t *testing.T) {
	t.Parallel()
	const original = "original"
	t.Run("Should ignore the previous origin when the new origin is offline [IT-003]", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.git(f.source, "branch", "-m", "main")
		first := f.placementOrigin(original)
		service := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		old, warning, err := service.PlacementBase(t.Context(), f.ws.ID, testWorktreeProfileID)
		if err != nil || warning || old != f.git(f.source, "rev-parse", "HEAD") {
			t.Fatalf("first origin: commit %s, warning %t, error %v", old, warning, err)
		}
		first.Close()
		f.git(f.source, "commit", "--allow-empty", "-m", "second origin")
		want := f.git(f.source, "rev-parse", "HEAD")
		second := f.placementOrigin("replacement")
		f.git(f.target, "fetch", "origin")
		f.git(f.target, "remote", "set-head", "origin", "main")
		second.Close()
		got, warning, err := service.PlacementBase(t.Context(), f.ws.ID, testWorktreeProfileID)
		if err != nil || !warning || got != want || got == old {
			t.Fatalf("second origin: commit %s, want %s, warning %t, error %v", got, want, warning, err)
		}
	})
	t.Run("Should fetch the advertised HEAD without changing the old default ref [IT-003]", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.git(f.source, "branch", "main")
		f.git(f.source, "branch", "-m", "develop")
		f.git(f.source, "commit", "--allow-empty", "-m", "new default")
		want := f.git(f.source, "rev-parse", "HEAD")
		server := f.placementOrigin(original)
		f.git(f.target, "config", "remote.origin.followRemoteHEAD", "never")
		service := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		for _, offline := range []bool{false, true} {
			if offline {
				server.Close()
			}
			sha, warning, err := service.PlacementBase(t.Context(), f.ws.ID, testWorktreeProfileID)
			if err != nil || sha != want || warning != offline {
				t.Fatalf("offline %t: commit %s, warning %t, error %v", offline, sha, warning, err)
			}
			checkMoveEqual(t, f.git(f.target, "symbolic-ref", "refs/remotes/origin/HEAD"), "refs/remotes/origin/main")
		}
	})
	t.Run("Should pin the latest default branch and retain it after a failed fetch [IT-003]", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.git(f.source, "branch", "-m", "main")
		f.git(f.source, "commit", "--allow-empty", "-m", "new default branch commit")
		want := f.git(f.source, "rev-parse", "HEAD")
		server := f.placementOrigin(original)
		service := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		for _, offline := range []bool{false, true} {
			if offline {
				server.Close()
				f.git(f.target, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
			}
			sha, warning, err := service.PlacementBase(t.Context(), f.ws.ID, testWorktreeProfileID)
			if err != nil || warning != offline || sha != want {
				t.Fatalf("offline %t: commit %s, warning %t, error %v", offline, sha, warning, err)
			}
		}
	})
}

func TestMoveRawBytes(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve CRLF and staged and unstaged filter bytes across Git settings", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.git(f.source, "remote", "set-url", "origin", "https://example.invalid/project.git")
		f.git(f.target, "config", "core.autocrlf", "false")
		f.git(f.target, "config", "filter.raw.smudge", "sed 's/^/TARGET:/'")
		f.git(f.target, "config", "filter.raw.clean", "sed 's/^TARGET://;s/^SOURCE://'")
		f.git(f.source, "config", "core.autocrlf", "true")
		f.git(f.source, "config", "filter.raw.smudge", "sed 's/^/SOURCE:/'")
		f.git(f.source, "config", "filter.raw.clean", "sed 's/^SOURCE://'")
		f.write(f.source, ".gitattributes", "*.raw filter=raw\n")
		f.write(f.source, "stage.raw", "original\n")
		f.write(f.source, "work.raw", "original\n")
		f.git(f.source, "add", ".gitattributes", "stage.raw", "work.raw")
		f.git(f.source, "commit", "-m", "filter settings")
		f.write(f.source, "stage.raw", "SOURCE:staged\r\n")
		f.git(f.source, "add", "stage.raw")
		f.write(f.source, "work.raw", "SOURCE:unstaged\r\n")
		f.write(f.source, "a.txt", "raw edit\r\n")
		c := f.capture(s, f.source)
		item, err := s.ImportMove(t.Context(), f.ws, f.importInput(c))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		f.expectFile(item.Path, "a.txt", "raw edit\r\n")
		f.expectFile(item.Path, "stage.raw", "SOURCE:staged\r\n")
		f.expectFile(item.Path, "work.raw", "SOURCE:unstaged\r\n")
		checkMoveEqual(t, f.git(item.Path, "show", ":stage.raw"), "staged")

		local := f.newManaged(s)
		f.write(local.Path, "a.txt", "one line\r\n")
		localCapture, err := s.CaptureForMove(t.Context(), local, CaptureOptions{
			MoveID: "crlf-removal", BundlePath: filepath.Join(f.root, "local.bundle"),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		f.write(local.Path, "a.txt", "one line\n")
		outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), local, localCapture.SnapshotExpectation(nil))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !outcome.Retained {
			t.Fatal("expected outcome.Retained")
		}
		checkMoveEqual(t, outcome.Reason, "changed_after_move")
	})
}

func TestMoveDeferredSetup(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a command added after checkout below full access (UT-022)", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		settings := config.DefaultWorktreesConfig()
		s := f.service(f.runner, settings)
		ctx := t.Context()
		head := f.git(f.target, "rev-parse", "HEAD")
		item, err := s.CreateSubagentWorktree(
			ctx,
			f.ws.ID,
			head,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "limited"},
		)
		if err != nil {
			t.Fatal(err)
		}
		settings.SetupCommand = "echo started > setup.log"
		s.Reconfigure(settings, f.ws.WorktreesRoot)
		if err := s.RunDelegationSetup(ctx, f.ws.ID, item.ID, false, nil); err == nil {
			t.Fatal("setup accepted")
		}
		if _, err := os.Stat(filepath.Join(item.Path, "setup.log")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("setup ran: %v", err)
		}
	})
	for _, tc := range []struct {
		name  string
		fails bool
	}{
		{"Should run bootstrap and setup once after restoring the index and working projection", false},
		{"Should return a ready checkout when setup fails", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" {
				t.Skip("fixture uses a POSIX shell setup command")
			}
			f := newMoveFixture(t)
			settings := config.DefaultWorktreesConfig()
			settings.CopyList = []string{".env"}
			settings.SetupCommand = `if command -v sha256sum >/dev/null; then sha256sum package-lock.json; else shasum -a 256 package-lock.json; fi >> setup.log`
			if tc.fails {
				settings.SetupCommand += "\nexit 7"
			}
			s := f.service(f.runner, settings)
			f.write(f.target, ".env", "from target\n")
			const content = "restored bytes\n"
			f.write(f.source, "package-lock.json", content)
			f.git(f.source, "add", "package-lock.json")
			in := f.importInput(f.capture(s, f.source))
			var steps []string
			in.OnStep = func(ctx context.Context, step string) error {
				steps = append(steps, step)
				if step == "restored" {
					rows, err := s.store.List(ctx, f.ws.ID)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if len(rows) != 1 {
						t.Fatalf("got length %d, want %d", len(rows), 1)
					}
					checkMoveEqual(t, rows[0].State, StatePending)
					checkMoveEqual(t, rows[0].PendingPhase, PhaseCopy)
					if _, err := os.Stat(filepath.Join(rows[0].Path, ".env")); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("expected path to be absent, got %v", err)
					}
					if _, err := os.Stat(filepath.Join(rows[0].Path, "setup.log")); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("expected path to be absent, got %v", err)
					}
				}
				return nil
			}
			item, err := s.ImportMove(t.Context(), f.ws, in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, item.State, StateReady)
			checkMoveEqual(
				t,
				steps,
				[]string{"verifying", "importing", "restoring", "restored", "setup_running", "setup_done"},
			)
			if tc.fails {
				checkMoveEqual(t, item.SetupState, SetupFailed)
				if item.SetupError == "" {
					t.Fatalf("unexpected value %v", item.SetupError)
				}
			} else {
				checkMoveEqual(t, item.SetupState, SetupOK)
			}
			state, _, err := s.RunDeferredSetup(t.Context(), f.ws.ID, item.ID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, state, item.SetupState)
			f.expectFile(item.Path, "setup.log", fmt.Sprintf("%x  package-lock.json\n", sha256.Sum256([]byte(content))))
			f.expectFile(item.Path, ".env", "from target\n")
		})
	}
}

func TestMoveDerivedBranch(t *testing.T) {
	t.Parallel()
	t.Run("Should use the preflight derived branch without changing the target root branch", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		f.git(f.source, "branch", "-m", "main")
		f.git(f.source, "commit", "--allow-empty", "-m", "arrives only on derived branch")
		rootHead := f.git(f.target, "rev-parse", "HEAD")
		c := f.capture(s, f.source)
		in := f.importInput(c)
		branch, err := s.PlanMoveBranch(t.Context(), f.ws, c.Branch, c.MoveID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if found, err := regexp.MatchString("^main-moved-[0-9a-f]{4}$", branch); err != nil || !found {
			t.Fatalf("unexpected branch %q: %v", branch, err)
		}
		in.TargetBranch = branch
		item, err := s.ImportMove(t.Context(), f.ws, in)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, item.Branch, branch)
		checkMoveEqual(t, f.git(item.Path, "rev-parse", "HEAD"), c.Head)
		checkMoveEqual(t, f.git(f.target, "rev-parse", "refs/heads/main"), rootHead)
	})
}

func checkMoveEqual(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
