//go:build integration

package worktree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
)

// Canonical integration suite: the domain lifecycle against a real Git repository.
func TestWorktreeLifecycleIntegration(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		retry     bool
		extra     string
		edit      bool
		noPointer bool
		relative  bool
		pathName  string
		lateWrite bool
	}{
		{name: "Should clear an unregistered partial checkout after a timeout", lateWrite: true},
		{name: "Should accept a relative Git pointer", relative: true},
		{name: "Should accept a Git admin name for an explicit path", pathName: ".spaced name"},
		{name: "Should clear a partial checkout from a failed row on retry", retry: true},
		{name: "Should preserve ignored files during rollback", extra: ".env"},
		{name: "Should preserve an edited tracked file on retry", retry: true, edit: true},
		{name: "Should preserve an identical tree with no Git pointer", noPointer: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			f.settings.CloneCheckouts = false
			f.service.Reconfigure(f.settings, f.worktreesRoot)
			const branch = "partial"
			want := "initial\n"
			if tc.edit {
				want = "user edit\n"
			}
			var writer *os.File
			leavePartial := func(path string) {
				t.Helper()
				root := f.workspace.Root
				// Reproduce the state after Git stops between removing its admin entry and clearing the files.
				f.git(root, "worktree", "add", "--no-checkout", path, branch)
				admin := f.git(path, "rev-parse", "--absolute-git-dir")
				writeCloneFixture(t, path, "README.md", want, 0o644)
				if tc.extra != "" {
					writeCloneFixture(t, path, tc.extra, "private\n", 0o600)
				}
				if err := os.RemoveAll(admin); err != nil {
					t.Fatal(err)
				}
				if tc.noPointer {
					if err := os.Remove(filepath.Join(path, ".git")); err != nil {
						t.Fatal(err)
					}
				}
				if tc.relative {
					rel, err := filepath.Rel(path, admin)
					if err != nil {
						t.Fatal(err)
					}
					writeCloneFixture(t, path, ".git", "gitdir: "+filepath.ToSlash(rel)+"\n", 0o644)
				}
				if tc.lateWrite {
					file, err := os.OpenFile(filepath.Join(path, "README.md"), os.O_WRONLY, 0)
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						if err := file.Close(); err != nil {
							t.Error(err)
						}
					})
					writer = file
				}
				_, stderr, err := f.runner.Run(t.Context(), root, "worktree", "remove", "--force", "--force", path)
				if err == nil || !strings.Contains(string(stderr), "is not a working tree") {
					t.Fatalf("Git removal stderr = %q, error = %v", stderr, err)
				}
			}

			pathName := tc.pathName
			if pathName == "" {
				pathName = branch
			}
			path, err := canonicalFuturePath(filepath.Join(f.worktreesRoot, pathName))
			if err != nil {
				t.Fatal(err)
			}
			var rollbackErr error
			if tc.retry {
				root := f.workspace.Root
				f.git(root, "branch", branch, "HEAD")
				leavePartial(path)
				commonDir, err := f.service.commonDir(t.Context(), root)
				if err != nil {
					t.Fatal(err)
				}
				row := Worktree{
					ID: "wt-old-partial", WorkspaceID: f.workspace.ID, Name: branch, Path: path, Branch: branch,
					State: StateFailed, PendingPhase: PhaseCheckout, GitDir: commonDir,
					CreatedBranch: true, CreatedHead: f.git(root, "rev-parse", "HEAD"),
					CreateError: "checkout phase failed", CreateRollbackError: "not a working tree",
				}
				if err := f.store.Insert(t.Context(), row); err != nil {
					t.Fatal(err)
				}
				rollbackErr = f.service.retryFailedCreateRollback(t.Context(), f.workspace, row)
				recovered := f.item(row.ID)
				if (recovered.CreateRollbackError == "") != (rollbackErr == nil) {
					t.Fatalf("rollback error = %v, recorded error = %q", rollbackErr, recovered.CreateRollbackError)
				}
			} else {
				f.service.runner = &cloneCommandRunner{
					RealGitRunner: f.runner,
					before: func(_ context.Context, _ string, args []string) error {
						if slices.Equal(args, []string{"worktree", "add", path, branch}) {
							leavePartial(path)
							return context.DeadlineExceeded
						}
						return nil
					},
				}
				_, rollbackErr = f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
					ProfileID: testWorktreeProfileID, Name: branch, Path: path,
				})
				if !errors.Is(rollbackErr, context.DeadlineExceeded) {
					t.Fatalf("Create() error = %v, want checkout timeout", rollbackErr)
				}
			}
			branches := f.git(f.workspace.Root, "branch", "--list", branch)
			if tc.extra != "" || tc.edit || tc.noPointer {
				if rollbackErr == nil || !strings.Contains(rollbackErr.Error(), path) ||
					!strings.Contains(rollbackErr.Error(), "move it aside before retrying cleanup") {
					t.Fatalf("rollback error = %v, want the path and a recovery step", rollbackErr)
				}
				assertFileContent(t, filepath.Join(path, "README.md"), want)
				if tc.extra != "" {
					assertFileContent(t, filepath.Join(path, tc.extra), "private\n")
				}
				if branches == "" {
					t.Fatal("rollback deleted the branch of the retained checkout")
				}
				return
			}
			if tc.retry && rollbackErr != nil {
				t.Fatal(rollbackErr)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) || branches != "" {
				t.Fatalf("partial checkout stat = %v, remaining branches = %q", err, branches)
			}
			preserved, err := filepath.Glob(filepath.Join(filepath.Dir(path), partialCheckoutQuarantinePrefix+"*"))
			if err != nil || len(preserved) != 1 {
				t.Fatalf("quarantine = %v, error = %v", preserved, err)
			}
			if tc.lateWrite {
				want = "changed\n"
				if _, err := writer.WriteString(want); err != nil {
					t.Fatal(err)
				}
			}
			assertFileContent(t, filepath.Join(preserved[0], "README.md"), want)
		})
	}

	t.Run("Should exclude unregistered local branches only when deriving a branch", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		root := f.workspace.Root
		head := f.git(root, "rev-parse", "HEAD")
		var input strings.Builder
		for i := range len(nameAdjectives) * len(nameNouns) {
			fmt.Fprintf(&input, "create refs/heads/%s %s\n", availableName(i, nil), head)
		}
		if _, stderr, err := f.runner.RunWithInput(
			t.Context(),
			root,
			input.String(),
			"update-ref",
			"--stdin",
		); err != nil {
			t.Fatalf("prepare local branches: %v, %s", err, stderr)
		}
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID})
		if err != nil || item.Branch != item.Name || !strings.HasSuffix(item.Branch, "-2") {
			t.Fatalf("unnamed creation = %#v, %v", item, err)
		}
		existing := availableName(0, nil)
		item, err = f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, ExistingBranch: existing,
		})
		if err != nil || item.Branch != existing {
			t.Fatalf("existing branch creation = %#v, %v", item, err)
		}
	})

	t.Run("Should count individual untracked files across status and exit plan refreshes", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Untracked files",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(item.Path, "newdir"), 0o700); err != nil {
			t.Fatal(err)
		}
		files := []string{"newdir/a.txt", "newdir/b.txt"}
		for _, file := range files {
			if err := os.WriteFile(filepath.Join(item.Path, file), []byte("draft"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		plan, err := f.service.ExitPlan(t.Context(), f.workspace.ID, item.ID)
		if err != nil || plan.CommitScope.ChangedFiles != 2 || !slices.Equal(plan.CommitScope.UntrackedFiles, files) {
			t.Fatalf("exit plan = %#v, %v", plan, err)
		}
		for _, refresh := range []bool{false, true, false} {
			status, err := f.service.Status(t.Context(), f.workspace.ID, item.ID, refresh)
			if err != nil || status.DirtyFiles == nil || *status.DirtyFiles != 2 {
				t.Fatalf("status with refresh %t = %#v, %v", refresh, status, err)
			}
		}
	})

	t.Run(
		"Should find a fallback template below intermediate folders and reject ambiguous choices",
		func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			root := f.workspace.Root
			first := ".github/team/PULL_REQUEST_TEMPLATE/review.md"
			second := "teams/design/Pull_Request_Template/nested/review.txt"
			writeCloneFixture(t, root, first, "Review the change.\n", 0o644)
			f.git(root, "add", first)
			f.git(root, "commit", "-m", "add the team template")
			if got := f.service.detectPRTemplate(t.Context(), root, "HEAD", nil); got != "Review the change." {
				t.Fatalf("team template = %q", got)
			}
			writeCloneFixture(t, root, second, "Design review.\n", 0o644)
			f.git(root, "add", second)
			f.git(root, "commit", "-m", "add another template")
			if got := f.service.detectPRTemplate(t.Context(), root, "HEAD", nil); got != "" {
				t.Fatalf("ambiguous template = %q, want abstention", got)
			}
			if got := f.service.detectPRTemplate(t.Context(), root, "HEAD", []string{second}); got != "Design review." {
				t.Fatalf("explicit template = %q", got)
			}
		},
	)

	t.Run("Should read a template beyond the Git output buffer", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		root := f.workspace.Root
		blob := f.git(root, "rev-parse", "HEAD:README.md")
		var input strings.Builder
		for index := 0; input.Len() < maxGitOutputBytes; index++ {
			fmt.Fprintf(&input, "100644 blob %s\ta%06d-%s\x00", blob, index, strings.Repeat("a", 140))
		}
		fmt.Fprintf(&input, "100644 blob %s\tpull_request_template.md\x00", blob)
		tree, stderr, err := f.runner.RunWithInput(t.Context(), root, input.String(), "mktree", "-z")
		if err != nil {
			t.Fatalf("make large tree: %v, %s", err, stderr)
		}
		if body := f.service.detectPRTemplate(
			t.Context(),
			root,
			strings.TrimSpace(string(tree)),
			nil,
		); body != "initial" {
			t.Fatalf("large tree template = %q", body)
		}
	})

	failedChild := func(t *testing.T, f *realGitFixture) Worktree {
		t.Helper()
		root, ctx := f.workspace.Root, t.Context()
		path := filepath.Join(f.worktreesRoot, "child")
		f.git(root, "worktree", "add", "--lock", "--reason", gitAddLockReason, "-b", "child", path, "HEAD")
		f.git(path, "config", "status.showUntrackedFiles", "no")
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		head := f.git(path, "rev-parse", "HEAD")
		item := Worktree{
			ID: "wt-child", WorkspaceID: f.workspace.ID, ProfileID: testWorktreeProfileID,
			Name: "child", Branch: "child", Path: canonical, GitDir: f.git(path, "rev-parse", "--absolute-git-dir"),
			State: StateFailed, Origin: OriginManual, ExtensionOwner: "swarm", SetupState: SetupNone,
			CreateError: "interrupted", CreateRollbackError: "incomplete", CreatedAt: time.Now().UTC(),
			CreatedHead: head, CreatedBranch: true, BaseRef: head, ChildBaseMode: ChildBaseCallerHead,
		}
		if err := f.store.Insert(ctx, item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	requireChildRollbackRefusal := func(t *testing.T, f *realGitFixture, item Worktree, want error) {
		t.Helper()
		ctx := t.Context()
		opts := CreateOptions{
			ProfileID: item.ProfileID, ID: item.ID, Name: item.Name, Branch: item.Branch,
			ExtensionOwner: item.ExtensionOwner, BaseRef: "later", BaseFromCallerHead: true,
		}
		_, _, retryErr := f.service.CreateOrAdoptChild(ctx, item.WorkspaceID, opts)
		discardErr := f.service.RemoveForExtension(ctx, &item, "")
		for _, refusal := range []error{retryErr, discardErr} {
			if !errors.Is(refusal, ErrNotReady) || !errors.Is(refusal, want) {
				t.Fatalf("rollback error = %v, want not ready and %v", refusal, want)
			}
		}
		if got, err := f.store.Get(ctx, item.WorkspaceID, item.ID); err != nil || got.CreateRollbackError == "" {
			t.Fatalf("failed attempt = %#v, %v", got, err)
		}
		if got := f.git(f.workspace.Root, "rev-parse", "refs/heads/child"); got != item.CreatedHead {
			t.Fatalf("branch moved to %s", got)
		}
	}
	for _, filename := range []string{"README.md", "notes.txt", ".env"} {
		t.Run("Should preserve "+filename+" during failed child retry and discard", func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			item := failedChild(t, f)
			file := filepath.Join(item.Path, filename)
			if err := os.WriteFile(file, []byte("saved locally"), 0o600); err != nil {
				t.Fatal(err)
			}
			requireChildRollbackRefusal(t, f, item, ErrDirtyRequiresForce)
			if content, err := os.ReadFile(file); err != nil || string(content) != "saved locally" {
				t.Fatalf("local file = %q, %v", content, err)
			}
		})
	}

	t.Run("Should preserve submodules during failed child retry and discard", func(t *testing.T) {
		t.Parallel()
		f, module := newRealGitFixture(t), newRealGitFixture(t)
		const allowLocal = "protocol.file.allow=always"
		root := f.workspace.Root
		f.git(root, "-c", allowLocal, "submodule", "add", module.workspace.Root, "module")
		f.git(root, "commit", "-am", "add submodule")
		item := failedChild(t, f)
		f.git(item.Path, "-c", allowLocal, "submodule", "update", "--init")
		requireChildRollbackRefusal(t, f, item, ErrSubmodulesRequireConfirmation)
		checkout := filepath.Join(item.Path, "module")
		assertFileContent(t, filepath.Join(checkout, "README.md"), "initial\n")
		moduleDir := f.git(checkout, "rev-parse", "--absolute-git-dir")
		private := f.git(checkout, "-c", "user.name=Compozy Integration",
			"-c", "user.email=integration@compozy.test", "commit-tree", "HEAD^{tree}",
			"-p", "HEAD", "-m", "private work")
		f.git(checkout, "branch", "private", private)
		f.git(item.Path, "submodule", "deinit", "--", "module")
		requireChildRollbackRefusal(t, f, item, ErrSafetyCheckFailed)
		if got := f.git(
			root,
			"--git-dir",
			moduleDir,
			"--work-tree",
			root,
			"rev-parse",
			"refs/heads/private",
		); got != private {
			t.Fatalf("private submodule commit = %q, want %q", got, private)
		}
	})

	t.Run("Should remove a large real checkout before deleting dependency files", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Large removal"},
		)
		if err != nil {
			t.Fatal(err)
		}
		dependencies := filepath.Join(item.Path, "node_modules")
		if err := os.Mkdir(dependencies, 0o700); err != nil {
			t.Fatal(err)
		}
		content := []byte(strings.Repeat("dependency bytes", 512))
		// The untracked status exceeds the command's buffered output limit.
		f.git(item.Path, "config", "core.excludesFile", filepath.Join(item.Path, ".gitignore"))
		f.git(item.Path, "config", "status.showUntrackedFiles", "no")
		const files = 8192
		name := func(index int) string { return fmt.Sprintf("file-%05d-%s", index, strings.Repeat("z", 128)) }
		for index := range files {
			if err := os.WriteFile(
				filepath.Join(dependencies, name(index)),
				content,
				0o600,
			); err != nil {
				t.Fatal(err)
			}
		}
		ctx := t.Context()
		base, dirty, err := f.service.ChildCheckoutBase(ctx, item.Path, CallerHeadBase)
		if err != nil || base != f.git(item.Path, "rev-parse", "HEAD") || dirty != files {
			t.Fatalf("child base = %q, dirty = %d, error = %v", base, dirty, err)
		}
		for _, refresh := range []bool{true, false} {
			status, err := f.service.Status(ctx, f.workspace.ID, item.ID, refresh)
			if err != nil || status.ReadError != "" || valueOrZero(status.DirtyFiles) != files ||
				status.Branch == nil || *status.Branch != item.Branch || status.HeadSHA == nil || *status.HeadSHA == "" {
				t.Fatalf("large status (refresh %t) = %#v, %v", refresh, status, err)
			}
		}
		plan, err := f.service.ExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || plan.GlobalPauseCause != "" {
			t.Fatalf("large plan = %#v, %v", plan, err)
		}
		scope := plan.CommitScope
		if scope.ChangedFiles != files || scope.UntrackedTotal != files || !scope.UntrackedTruncated ||
			scope.Complete || len(scope.UntrackedFiles) != exitUntrackedFileLimit ||
			scope.UntrackedFiles[0] != "node_modules/"+name(0) {
			t.Fatalf("large scope = %#v", scope)
		}
		risk, refusal, err := f.service.PreviewRemoval(ctx, f.workspace.ID, RemovalTarget{Ref: item.ID}, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusal == nil || risk.ChangedFiles != files {
			t.Fatalf("large removal preview = %#v, %#v, %v", risk, refusal, err)
		}
		started := time.Now()
		if refusal, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, true); err != nil || refusal != nil {
			t.Fatalf("Remove() = %#v, %v", refusal, err)
		}
		t.Logf(
			"real Git removal request: %s; dependency files: %d; bytes staged: %d (single CI sample, no latency threshold)",
			time.Since(started),
			files,
			files*len(content),
		)
		staged := filepath.Join(f.worktreesRoot, trashDirectory, item.ID, "node_modules", name(0))
		assertFileContent(t, staged, string(content))
		if listing := f.git(f.workspace.Root, "worktree", "list", "--porcelain"); strings.Contains(listing, item.Path) {
			t.Fatalf("registration remains: %s", listing)
		}
		recovered := f.newService(f.runner)
		if err := recovered.collectTrash(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Dir(staged)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dependency bytes remain after collection: %v", err)
		}
	})

	for _, rootName := range []string{"linked-worktrees", "100%", "my%20dir", "cafe\u0301"} {
		for _, restart := range []bool{false, true} {
			name := fmt.Sprintf("Should recover staged Git cleanup through %q restart=%t", rootName, restart)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newRealGitFixture(t)
				f.useSymlinkedWorktreesRoot(rootName)
				item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
					ProfileID: testWorktreeProfileID, Name: "Staged state recovery",
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := f.store.SetState(
					t.Context(), f.workspace.ID, item.ID, StateRemoving, item.UpdatedAt,
				); err != nil {
					t.Fatal(err)
				}
				sessionErr := errors.New("session inventory unavailable before staging")
				f.service.sessions = fixedSessionGuard{err: sessionErr}
				if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); !errors.Is(
					err,
					sessionErr,
				) || f.item(item.ID).State != StateReady {
					t.Fatalf("intact checkout recovery = %v, state=%s", err, f.item(item.ID).State)
				}
				assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
				f.service.sessions = nil
				writeErr := errors.New("removal state write failed")
				f.service.store = &removalStateErrorStore{Store: f.store, err: writeErr}
				if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); !errors.Is(err, writeErr) {
					t.Fatalf("Remove() = %v, want state write failure", err)
				}
				if f.item(item.ID).State != StateRemoving || f.events.count(EventRemoved) != 0 {
					t.Fatal("failed state write completed removal")
				}
				for _, absent := range []string{item.Path, item.GitDir} {
					if _, err := os.Lstat(absent); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("Git cleanup retained %s: %v", absent, err)
					}
				}
				staged := filepath.Join(f.worktreesRoot, trashDirectory, item.ID, "README.md")
				assertFileContent(t, staged, "initial\n")
				f.service = f.newService(f.runner)
				f.service.sessions = fixedSessionGuard{err: errors.New("session inventory unavailable")}
				if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); !errors.Is(
					err,
					ErrNotReady,
				) {
					t.Fatalf("recovery with unavailable sessions = %v", err)
				}
				if f.item(item.ID).State != StateRemoving {
					t.Fatal("session inspection failure cleared the removing fence")
				}
				if err := f.service.collectTrash(t.Context(), nil); err != nil {
					t.Fatal(err)
				}
				assertFileContent(t, staged, "initial\n")
				f.service.sessions = nil
				if restart {
					err = f.service.RecoverCreations(t.Context())
				} else {
					_, err = f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
				}
				if err != nil || f.item(item.ID).State != StateRemoved || f.events.count(EventRemoved) != 1 {
					t.Fatalf("recovery = %v, state=%s, events=%d",
						err, f.item(item.ID).State, f.events.count(EventRemoved))
				}
				if _, err := os.Lstat(item.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("recovery restored an unregistered checkout: %v", err)
				}
				assertFileContent(t, staged, "initial\n")
				if err := f.service.collectTrash(t.Context(), nil); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Dir(staged)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("completed recovery retained staged bytes: %v", err)
				}
			})
		}
	}

	t.Run("Should retain refused staged changes after external Git pruning", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Pruned refused removal",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.service.renameCheckout = func(from, to string) error {
			if from != item.Path {
				return errors.New("restore busy")
			}
			if err := os.WriteFile(
				filepath.Join(from, "README.md"), []byte("refused change\n"), 0o600,
			); err != nil {
				return err
			}
			return os.Rename(from, to)
		}
		refusal, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusal == nil || f.item(item.ID).State != StateRemoving {
			t.Fatalf("failed refusal restore = %#v, %v, state=%s", refusal, err, f.item(item.ID).State)
		}
		f.git(f.workspace.Root, "worktree", "prune", "--expire=now")
		if _, err := os.Lstat(item.GitDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("prune retained Git registration: %v", err)
		}
		f.service = f.newService(f.runner)
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); !errors.Is(err, ErrNotReady) {
			t.Fatalf("recovery after external prune = %v", err)
		}
		if err := f.service.RecoverCreations(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := f.service.collectTrash(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		assertFileContent(t,
			filepath.Join(f.worktreesRoot, trashDirectory, item.ID, "README.md"),
			"refused change\n",
		)
		if f.item(item.ID).State != StateRemoving || f.events.count(EventRemoved) != 0 {
			t.Fatal("external pruning authorized disposal of refused work")
		}
		if got := f.git(f.workspace.Root, "rev-parse", "refs/heads/"+item.Branch); got != item.CreatedHead {
			t.Fatalf("refused work branch = %s, want %s", got, item.CreatedHead)
		}
	})

	t.Run("Should restore a clean checkout through a linked root after Git cleanup fails", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.useSymlinkedWorktreesRoot("rollback%20-root")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Approved cleanup rollback",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.service.runner = &interceptingGitRunner{
			inner: f.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if len(args) >= 5 && args[2] == "worktree" && args[3] == "remove" {
					return nil, []byte("cleanup busy"), errors.New("exit 1"), true
				}
				return nil, nil, nil, false
			},
		}
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); !errors.Is(
			err,
			ErrRemovalFailed,
		) {
			t.Fatalf("Git cleanup failure = %v", err)
		}
		assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
		if f.item(item.ID).State != StateReady || f.git(item.Path, "status", "--porcelain") != "" {
			t.Fatal("cleanup rollback left an unusable or dirty checkout")
		}
	})

	t.Run("Should restore a real tracked write made immediately before staging", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Late write removal",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.service.renameCheckout = func(from, to string) error {
			if from == item.Path {
				if err := os.WriteFile(
					filepath.Join(from, "README.md"),
					[]byte("late tracked change\n"),
					0o600,
				); err != nil {
					return err
				}
			}
			return os.Rename(from, to)
		}
		refusal, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusal == nil || refusal.Risk.ChangedFiles != 1 {
			t.Fatalf("late tracked write = %#v, %v", refusal, err)
		}
		assertFileContent(t, filepath.Join(item.Path, "README.md"), "late tracked change\n")
		if f.item(item.ID).State != StateReady ||
			!strings.Contains(f.git(f.workspace.Root, "worktree", "list", "--porcelain"), item.Path) {
			t.Fatal("late tracked work lost its ready registration")
		}
	})

	for _, tc := range []struct {
		name       string
		detach     bool
		keepBranch bool
	}{
		{name: "Should preserve detached private commits after an interrupted submodule confirmation", detach: true},
		{name: "Should require new consent for a branch with private commits after restart"},
		{name: "Should refuse detached private commits during interrupted keep-branch removal", detach: true, keepBranch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "Interrupted removal",
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.detach {
				f.git(item.Path, "switch", "--detach", "HEAD")
			}
			writeCloneFixture(t, item.Path, "private.txt", "private work\n", 0o644)
			f.git(item.Path, "add", "private.txt")
			f.git(item.Path, "commit", "-m", "local work")
			head := f.git(item.Path, "rev-parse", "HEAD")
			mode := removalMode{forceSubmodules: !tc.keepBranch, keepBranch: tc.keepBranch}
			fenced, err := f.service.fenceRemoval(t.Context(), *item, mode)
			if err != nil || !fenced || f.item(item.ID).State != StateRemoving {
				t.Fatalf("removal fence = %t, %v", fenced, err)
			}
			restarted := f.newService(f.runner)
			if err := restarted.RecoverCreations(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := f.item(item.ID); got.State != StateReady || got.RemovalNeedsConfirmation {
				t.Fatalf("interrupted removal = %#v, want a ready checkout with the fence cleared", got)
			}
			refused, err := restarted.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID)
			if !errors.Is(err, ErrUnpushedRequiresForce) || refused == nil || refused.Risk.UnpushedCommits != 1 {
				t.Fatalf("fresh submodule confirmation = %#v, %v, want private commit refusal", refused, err)
			}
			if got := f.git(item.Path, "rev-parse", "HEAD"); got != head || f.item(item.ID).State != StateReady {
				t.Fatalf("recovered HEAD = %q, want %q in a ready checkout", got, head)
			}
			assertFileContent(t, filepath.Join(item.Path, "private.txt"), "private work\n")
		})
	}

	t.Run(
		"Should expire submodule consent even when no private commits or populated submodules remain",
		func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "Expired confirmation",
			})
			if err != nil {
				t.Fatal(err)
			}
			fenced, err := f.service.fenceRemoval(t.Context(), *item, removalMode{forceSubmodules: true})
			if err != nil || !fenced {
				t.Fatalf("submodule fence = %t, %v", fenced, err)
			}
			if err := f.newService(f.runner).RecoverCreations(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := f.item(item.ID); got.State != StateReady || got.RemovalNeedsConfirmation {
				t.Fatalf("expired confirmation = %#v, want a ready checkout with the fence cleared", got)
			}
			assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
		},
	)

	t.Run(
		"Should restore a private detached commit created immediately before keep-branch staging",
		func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "Late detached commit",
			})
			if err != nil {
				t.Fatal(err)
			}
			var head string
			f.service.renameCheckout = func(from, to string) error {
				if from == item.Path {
					f.git(from, "switch", "--detach", "HEAD")
					f.git(from, "commit", "--allow-empty", "-m", "private detached commit")
					head = f.git(from, "rev-parse", "HEAD")
				}
				return os.Rename(from, to)
			}
			refused, err := f.service.RemoveKeepingBranch(t.Context(), f.workspace.ID, item.ID)
			if !errors.Is(err, ErrUnpushedRequiresForce) || refused == nil || refused.Risk.UnpushedCommits != 1 {
				t.Fatalf("late detached commit = %#v, %v, want private commit refusal", refused, err)
			}
			if got := f.git(item.Path, "rev-parse", "HEAD"); got != head || f.item(item.ID).State != StateReady {
				t.Fatalf("restored HEAD = %q, want %q in a ready checkout", got, head)
			}
		},
	)

	t.Run("Should synchronously remove a real checkout with a relative Git pointer", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Relative pointer removal",
		})
		if err != nil {
			t.Fatal(err)
		}
		pointer, err := filepath.Rel(item.Path, item.GitDir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(item.Path, ".git"), []byte("gitdir: "+pointer+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); err != nil {
			t.Fatal(err)
		}
		if f.item(item.ID).State != StateRemoved {
			t.Fatal("relative-pointer checkout was not removed")
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("checkout remains: %v", err)
		}
		if _, err := os.Stat(filepath.Join(f.worktreesRoot, trashDirectory, item.ID)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("relative-pointer checkout was staged: %v", err)
		}
	})

	t.Run("Should name the submodules in use that a new worktree leaves empty", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		module := newRealGitFixture(t)
		root := f.workspace.Root
		for _, folder := range []string{"libs/shared", "libs/unused"} {
			f.git(root, "-c", "protocol.file.allow=always", "submodule", "add", module.workspace.Root, folder)
		}
		f.git(root, "commit", "-am", "add submodules")
		f.git(root, "submodule", "deinit", "--force", "libs/unused")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Submodule notice",
		})
		if err != nil {
			t.Fatal(err)
		}
		assertEmptySubmodules := func(want ...string) {
			t.Helper()
			inspection, err := f.service.Inspect(t.Context(), f.workspace.ID, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			listing, err := f.service.ListDetails(t.Context(), f.workspace.ID, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(listing.Worktrees) != 1 {
				t.Fatalf("listed worktrees = %d, want 1", len(listing.Worktrees))
			}
			if listed := listing.Worktrees[0].EmptySubmodules; !slices.Equal(inspection.EmptySubmodules, want) ||
				!slices.Equal(listed, want) {
				t.Fatalf("empty submodules = %q, listed %q, want %q", inspection.EmptySubmodules, listed, want)
			}
		}
		assertEmptySubmodules("libs/shared")
		f.git(item.Path, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
		assertEmptySubmodules()
	})

	t.Run("Should preserve Git refusal for populated submodules before forced synchronous removal", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		module := newRealGitFixture(t)
		f.git(f.workspace.Root, "-c", "protocol.file.allow=always", "submodule", "add", module.workspace.Root, "module")
		f.git(f.workspace.Root, "commit", "-am", "add submodule")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Submodule removal",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
		refused, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrRemovalFailed) || !errors.Is(err, ErrSubmodulesRequireConfirmation) ||
			refused == nil || refused.Code != ErrSubmodulesRequireConfirmation.Error() {
			t.Fatalf("Remove(submodule) = %#v, %v, want confirmation", refused, err)
		}
		assertFileContent(t, filepath.Join(item.Path, "module", "README.md"), "initial\n")
		if f.item(item.ID).State != StateReady {
			t.Fatal("refused submodule removal did not restore ready state")
		}
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("forced synchronous removal left checkout: %v", err)
		}
		assertFileContent(t, filepath.Join(module.workspace.Root, "README.md"), "initial\n")
	})

	t.Run("Should require consent for a populated Git link without a declaration", func(t *testing.T) {
		t.Parallel()
		f := newCleanWorktreeFixture(t)
		module := newRealGitFixture(t)
		head := module.git(module.workspace.Root, "rev-parse", "HEAD")
		root := f.workspace.Root
		f.git(root, "update-index", "--add", "--cacheinfo", "160000,"+head+",module")
		f.git(root, "commit", "-m", "add a Git link without a declaration")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Unlisted module",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "-c", "protocol.file.allow=always", "clone", module.workspace.Root, "module")
		refused, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrSubmodulesRequireConfirmation) ||
			refused == nil || refused.Code != ErrSubmodulesRequireConfirmation.Error() {
			t.Fatalf("unlisted module removal = %#v, %v, want confirmation", refused, err)
		}
		assertFileContent(t, filepath.Join(item.Path, "module", "README.md"), "initial\n")
		WithSessionGuard(fixedSessionGuard{bound: true})(f.service)
		refused, err = f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID)
		if !errors.Is(err, ErrSessionBound) || refused != nil || f.item(item.ID).State != StateReady {
			t.Fatalf("confirmed removal with a stopped session = %#v, %v, want a bound checkout", refused, err)
		}
		assertFileContent(t, filepath.Join(item.Path, "module", "README.md"), "initial\n")
		WithSessionGuard(fixedSessionGuard{})(f.service)
		if refused, err = f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID); err != nil ||
			refused != nil || f.item(item.ID).State != StateRemoved {
			t.Fatalf("confirmed unlisted module removal = %#v, %v", refused, err)
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("confirmed removal left checkout: %v", err)
		}
		assertFileContent(t, filepath.Join(module.workspace.Root, "README.md"), "initial\n")
	})

	t.Run("Should remove an ordinary folder despite a stale submodule declaration", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		root := f.workspace.Root
		writeCloneFixture(t, root, ".gitmodules", "[submodule \"module\"]\npath = module\nurl = ./old\n", 0o644)
		writeCloneFixture(t, root, "module/README.md", "ordinary\n", 0o644)
		f.git(root, "add", ".gitmodules", "module/README.md")
		f.git(root, "commit", "-m", "keep a stale declaration")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Stale declaration",
		})
		if err != nil {
			t.Fatal(err)
		}
		assertFileContent(t, filepath.Join(item.Path, "module", "README.md"), "ordinary\n")
		if refused, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); err != nil ||
			refused != nil || f.item(item.ID).State != StateRemoved {
			t.Fatalf("ordinary folder removal = %#v, %v", refused, err)
		}
		assertFileContent(t, filepath.Join(root, "module", "README.md"), "ordinary\n")
	})

	t.Run("Should limit submodule confirmation to a clean checkout even if Git hides module edits", func(t *testing.T) {
		t.Parallel()
		f := newCleanWorktreeFixture(t)
		module := newRealGitFixture(t)
		f.git(f.workspace.Root, "-c", "protocol.file.allow=always", "submodule", "add", module.workspace.Root, "module")
		f.git(f.workspace.Root, "commit", "-am", "add submodule")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Confirm clean submodules",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
		f.git(item.Path, "config", "submodule.module.ignore", "all")
		var forced []bool
		f.service.hooks = removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
			if payload, ok := request.Payload.(HookPreRemovePayload); ok {
				forced = append(forced, payload.Force)
			}
			return HookVerdict{}, nil
		}}
		draft := filepath.Join(item.Path, "module", "draft.txt")
		if err := os.WriteFile(draft, []byte("draft"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID)
		if !errors.Is(err, ErrSafetyCheckFailed) {
			t.Fatalf("dirty submodule removal = %v, want ErrSafetyCheckFailed", err)
		}
		assertFileContent(t, draft, "draft")
		if err := os.Remove(draft); err != nil {
			t.Fatal(err)
		}
		if refused, err := f.service.RemoveWithSubmodules(
			t.Context(),
			f.workspace.ID,
			item.ID,
		); err != nil ||
			refused != nil {
			t.Fatalf("RemoveWithSubmodules(clean) = %#v, %v", refused, err)
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("confirmed removal left the checkout: %v", err)
		}
		if !slices.Equal(forced, []bool{true, true}) {
			t.Fatalf("pre-remove hook force = %v, want both scoped force requests", forced)
		}
		f.git(f.workspace.Root, "rev-parse", "--verify", "refs/heads/"+item.Branch)
		assertFileContent(t, filepath.Join(module.workspace.Root, "README.md"), "initial\n")
	})

	for _, privateInLink := range []bool{true, false} {
		location := "project"
		if privateInLink {
			location = "linked worktree"
		}
		t.Run("Should scope deinitialized submodule history to the "+location, func(t *testing.T) {
			t.Parallel()
			f := newCleanWorktreeFixture(t)
			module := newRealGitFixture(t)
			const allowLocal = "protocol.file.allow=always"
			root := f.workspace.Root
			f.git(root, "-c", allowLocal, "submodule", "add", "--name", "libs/retained",
				module.workspace.Root, "inactive")
			f.git(root, "-c", allowLocal, "submodule", "add", module.workspace.Root, "active")
			f.git(root, "commit", "-am", "add both modules")
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "Retained modules",
			})
			if err != nil {
				t.Fatal(err)
			}
			f.git(item.Path, "-c", allowLocal, "submodule", "update", "--init")
			if got := f.git(item.Path, "rev-parse", "--absolute-git-dir"); got != item.GitDir {
				t.Fatalf("linked Git directory = %q, recorded %q", got, item.GitDir)
			}
			privateRoot := root
			if privateInLink {
				privateRoot = item.Path
			}
			privateCheckout := filepath.Join(privateRoot, "inactive")
			privateRepo := f.git(privateCheckout, "rev-parse", "--absolute-git-dir")
			private := f.git(privateCheckout, "-c", "user.name=Compozy Integration",
				"-c", "user.email=integration@compozy.test", "commit-tree", "HEAD^{tree}",
				"-p", "HEAD", "-m", "private work")
			f.git(privateCheckout, "branch", "private", private)
			f.git(item.Path, "submodule", "deinit", "--", "inactive")
			if _, err := os.Lstat(filepath.Join(item.Path, "inactive", ".git")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("inactive checkout still has Git metadata: %v", err)
			}
			assertFileContent(t, filepath.Join(item.Path, "active", "README.md"), "initial\n")
			refused, err := f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID)
			if privateInLink {
				if !errors.Is(err, ErrSafetyCheckFailed) || f.item(item.ID).State != StateReady {
					t.Fatalf("retained private branch removal = %#v, %v", refused, err)
				}
				assertFileContent(t, filepath.Join(item.Path, "active", "README.md"), "initial\n")
			} else if err != nil || refused != nil || f.item(item.ID).State != StateRemoved {
				t.Fatalf("unrelated project branch blocked clean checkout removal = %#v, %v", refused, err)
			}
			if got := f.git(
				root,
				"--git-dir",
				privateRepo,
				"--work-tree",
				root,
				"rev-parse",
				"refs/heads/private",
			); got != private {
				t.Fatalf("private branch = %s, want %s", got, private)
			}
		})
	}

	t.Run("Should protect hidden changes and private history in nested submodules", func(t *testing.T) {
		t.Parallel()
		f := newCleanWorktreeFixture(t)
		module := newRealGitFixture(t)
		nested := newRealGitFixture(t)
		const allowLocal = "protocol.file.allow=always"
		module.git(module.workspace.Root, "-c", allowLocal, "submodule", "add", nested.workspace.Root, "nested")
		module.git(module.workspace.Root, "commit", "-am", "add child")
		f.git(f.workspace.Root, "-c", allowLocal, "submodule", "add", module.workspace.Root, "module")
		f.git(f.workspace.Root, "commit", "-am", "add parent")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Nested submodules",
		})
		if err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "-c", allowLocal, "submodule", "update", "--init", "--recursive")
		parent := filepath.Join(item.Path, "module")
		child := filepath.Join(parent, "nested")
		f.git(item.Path, "config", "submodule.module.ignore", "all")
		f.git(parent, "config", "submodule.nested.ignore", "all")
		f.git(child, "config", "status.showUntrackedFiles", "no")
		draft := filepath.Join(child, "draft.txt")
		if err := os.WriteFile(draft, []byte("nested draft"), 0o600); err != nil {
			t.Fatal(err)
		}
		refuse := func() {
			t.Helper()
			_, err := f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, item.ID)
			if !errors.Is(err, ErrSafetyCheckFailed) || f.item(item.ID).State != StateReady {
				t.Fatalf("protected submodule removal = %v, want a safety refusal and a ready worktree", err)
			}
		}
		refuse()
		assertFileContent(t, draft, "nested draft")
		if err := os.Remove(draft); err != nil {
			t.Fatal(err)
		}
		for _, checkout := range []string{item.Path, parent, child} {
			ignored := filepath.Join(checkout, ".env")
			if err := os.WriteFile(ignored, []byte("keep local settings"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := f.git(checkout, "check-ignore", "--", ".env"); got != ".env" {
				t.Fatalf("check-ignore in %q = %q, want .env", checkout, got)
			}
			refuse()
			assertFileContent(t, ignored, "keep local settings")
			if err := os.Remove(ignored); err != nil {
				t.Fatal(err)
			}
		}
		clean, err := f.service.confirmCleanSubmodules(t.Context(), *item, removalMode{forceSubmodules: true})
		if err != nil || !clean {
			t.Fatalf("nested checkout after saving ignored files = %t, %v, want clean", clean, err)
		}
		// Leave the gitlink checkout unchanged. Only a private branch reaches this commit.
		private := f.git(child, "-c", "user.name=Compozy Integration", "-c", "user.email=integration@compozy.test",
			"commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "private child work")
		f.git(child, "branch", "private", private)
		if status := f.git(child, "status", "--porcelain=v2", "--untracked-files=all"); status != "" {
			t.Fatalf("private branch changed the checked-out files: %s", status)
		}
		refuse()
		if got := f.git(child, "rev-parse", "refs/heads/private"); got != private {
			t.Fatalf("private commit = %s, want %s", got, private)
		}
		privateRepo := f.git(child, "rev-parse", "--absolute-git-dir")
		f.git(parent, "submodule", "deinit", "--", "nested")
		refuse()
		if got := f.git(
			parent,
			"--git-dir",
			privateRepo,
			"--work-tree",
			parent,
			"rev-parse",
			"refs/heads/private",
		); got != private {
			t.Fatalf("retained nested commit = %s, want %s", got, private)
		}
	})

	t.Run("Should tear down external resources before removing the real checkout", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.settings.TeardownCommand = `test -f .setup-marker && printf '%s' "$COMPOZY_WORKTREE_ID" > "$COMPOZY_WORKSPACE_ROOT/teardown-marker"`
		f.service = f.newService(f.runner)
		f.service.getenv = func(string) string { return "/bin/sh" }
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Teardown"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false); err != nil {
			t.Fatal(err)
		}
		assertFileContent(t, filepath.Join(f.workspace.Root, "teardown-marker"), item.ID)
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("checkout remains: %v", err)
		}
		if f.item(item.ID).State != StateRemoved || f.events.count(EventTeardownFailed) != 0 {
			t.Fatal("teardown or removal failed")
		}
	})

	t.Run("Should block only publication when Git resolves a different fork push URL", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		root, ctx := f.workspace.Root, t.Context()
		f.git(root, "remote", "add", "origin", "https://github.com/alice/renamed.git")
		f.git(root, "remote", "add", "source", "https://github.com/acme/repo.git")
		f.git(root, "update-ref", "refs/remotes/source/main", "HEAD")
		f.git(root, "config", "url.https://github.com/other/.pushInsteadOf", "https://github.com/alice/")
		item, err := f.service.Create(ctx, f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Feature", Branch: "feature", BaseRef: "HEAD",
		})
		if err != nil {
			t.Fatal(err)
		}
		WithForge(&recordingExitForge{capabilities: &ForgeCapabilities{
			Provider: "github", DefaultBranch: "main", HeadOwner: "alice", BaseRepository: "acme/repo",
		}})(f.service)
		readPlan := func() *ExitPlan {
			t.Helper()
			plan, err := f.service.PrepareExitPlan(ctx, f.workspace.ID, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			return plan
		}
		if row := exitActionRow(
			t,
			readPlan().Actions,
			ExitActionPush,
		); row.Enabled ||
			row.BlockedReason != reasonForkDestination {
			t.Fatalf("pushInsteadOf destination = %#v", row)
		}
		if err := os.WriteFile(filepath.Join(item.Path, "work.txt"), []byte("work\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		dirty := readPlan()
		if row := exitActionRow(
			t,
			dirty.Actions,
			ExitActionCommitPush,
		); row.Enabled ||
			row.BlockedReason != reasonForkDestination ||
			!exitActionRow(t, dirty.Actions, ExitActionCommit).Enabled {
			t.Fatalf("commit choices = %#v", dirty.Actions)
		}
		f.git(root, "config", "remote.origin.pushurl", "git@github.com:alice/renamed.git")
		if row := exitActionRow(t, readPlan().Actions, ExitActionCommitPush); !row.Enabled {
			t.Fatalf("matching SSH destination = %#v", row)
		}
		f.git(root, "config", "--add", "remote.origin.pushurl", "https://github.com/acme/repo.git")
		if row := exitActionRow(
			t,
			readPlan().Actions,
			ExitActionCommitPush,
		); row.Enabled ||
			row.BlockedReason != reasonForkDestination {
			t.Fatalf("multiple push URLs = %#v", row)
		}
	})

	t.Run("Should compare the fork against the selected Git parent and read its PR templates", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		root, ctx := f.workspace.Root, t.Context()
		f.git(root, "remote", "add", "origin", "https://github.com/alice/repo.git")
		f.git(root, "remote", "add", "source", "gh:acme/repo.git")
		f.git(root, "config", "url.https://github.com/.insteadOf", "gh:")
		f.git(root, "config", "remote.source.gh-resolved", "base")
		writeTemplate := func(dir, body string) {
			t.Helper()
			const name = "pull_request_template.md"
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			f.git(dir, "add", name)
			f.git(dir, "commit", "-m", body)
		}
		writeTemplate(root, "Parent main")
		parentMain := f.git(root, "rev-parse", "HEAD")
		writeTemplate(root, "Parent release")
		f.git(root, "update-ref", "refs/remotes/source/release", "HEAD")
		item, err := f.service.Create(ctx, f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Feature", Branch: "feature", BaseRef: "HEAD",
		})
		if err != nil {
			t.Fatal(err)
		}
		writeTemplate(item.Path, "Fork template")
		for _, branch := range []string{"feature", "main", "release"} {
			f.git(item.Path, "update-ref", "refs/remotes/origin/"+branch, "HEAD")
		}
		f.git(item.Path, "branch", "--set-upstream-to=origin/feature")
		provider := &recordingExitForge{
			capabilities: &ForgeCapabilities{
				Provider: "github", DefaultBranch: "main", HeadOwner: "alice", BaseRepository: "acme/repo",
			},
			create: &ForgePRResult{URL: "https://github.com/acme/repo/pull/1", Number: 1},
		}
		WithForge(provider)(f.service)
		missing, err := f.service.PrepareExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || missing.Base != "main" || missing.PRPrefill == nil || missing.PRPrefill.Body != "" ||
			missing.GlobalPauseCause != "" {
			t.Fatalf("missing parent = %#v, %v", missing, err)
		}
		if action := exitActionRow(t, missing.Actions, ExitActionOpenPR); action.Enabled ||
			action.BlockedReason != reasonBaseUnavailable {
			t.Fatalf("comparison without source/main = %#v", action)
		}
		f.git(item.Path, "update-ref", "refs/remotes/source/main", parentMain)
		if got := f.service.baseRevision(ctx, *item, "main", "source"); got != parentMain {
			t.Fatalf("parent revision = %q, want %q", got, parentMain)
		}
		plan, err := f.service.PrepareExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || plan.Base != "main" || plan.PRPrefill == nil || plan.PRPrefill.Body != "Parent main" {
			t.Fatalf("parent plan = %#v, %v", plan, err)
		}
		if action := exitActionRow(t, plan.Actions, ExitActionOpenPR); !action.Enabled {
			t.Fatalf("origin/main matches HEAD but source/main does not: %#v", action)
		}
		f.git(item.Path, "update-ref", "refs/remotes/source/main", "refs/remotes/source/release")
		moved, err := f.service.ExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || moved.PRPrefill == nil || moved.PRPrefill.Body != "Parent release" {
			t.Fatalf("moved parent plan = %#v, %v", moved, err)
		}
		f.git(item.Path, "update-ref", "refs/remotes/source/main", parentMain)
		if _, err := f.service.runExitPR(ctx, *item, plan, ExitActionRequest{Base: "release"}); err != nil {
			t.Fatal(err)
		}
		wantURLs := []string{"https://github.com/alice/repo.git", "https://github.com/acme/repo.git"}
		if got := provider.lastCreate; got.Base != "release" || got.Body != "Parent release" ||
			!slices.Equal(got.RemoteURLs, wantURLs) {
			t.Fatalf("explicit PR target = %#v", got)
		}
		f.git(item.Path, "branch", "--set-upstream-to=source/release")
		tracked, err := f.service.ExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || tracked.Base != "release" || tracked.PRPrefill == nil ||
			tracked.PRPrefill.Body != "Parent release" {
			t.Fatalf("tracked parent = %#v, %v", tracked, err)
		}
		if action := exitActionRow(t, tracked.Actions, ExitActionOpenPR); !action.Enabled {
			t.Fatalf("origin already has the feature branch: %#v", action)
		}
		f.git(item.Path, "branch", "--set-upstream-to=origin/feature")
		provider.capabilities = &ForgeCapabilities{Provider: "github", DefaultBranch: "main"}
		origin, err := f.service.PrepareExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || origin.PRPrefill == nil || origin.PRPrefill.Body != "Fork template" {
			t.Fatalf("origin plan = %#v, %v", origin, err)
		}
		if action := exitActionRow(t, origin.Actions, ExitActionOpenPR); action.BlockedReason != reasonNoPRChanges {
			t.Fatalf("origin plan should have no changes: %#v", action)
		}
		f.git(item.Path, "switch", "-c", "different")
		switched, err := f.service.ExitPlan(ctx, f.workspace.ID, item.ID)
		if err != nil || switched.GlobalPauseCause != reasonBranchMismatch {
			t.Fatalf("switched plan = %#v, %v", switched, err)
		}
		if action := exitActionRow(t, switched.Actions, ExitActionPush); action.Enabled {
			t.Fatalf("push on another branch = %#v", action)
		}
		opID, err := f.service.RunExitAction(ctx, f.workspace.ID, item.ID, ExitActionRequest{Action: ExitActionPush})
		if !errors.Is(err, ErrExitActionInvalid) || opID != "" {
			t.Fatalf("push operation on another branch = %q, %v", opID, err)
		}
	})

	t.Run("Should read exit plans locally while display refresh is in backoff", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.git(f.workspace.Root, "remote", "add", "origin", "https://github.com/acme/repo.git")
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Local Plan"},
		)
		if err != nil {
			t.Fatal(err)
		}
		provider := &recordingExitForge{capabilities: &ForgeCapabilities{Provider: "github"}}
		WithForge(provider)(f.service)
		cache := newPullRequestMemoryStore()
		now := statusTestClock()
		key := PullRequestKey{WorkspaceID: f.workspace.ID, RepoKey: "github.com/acme/repo", Branch: item.Branch}
		if err := cache.SavePullRequest(
			t.Context(),
			PullRequestEntry{
				Key:         key,
				LookupState: "error",
				LookupCause: "rate_limited",
				RetryAfter:  new(now.Add(time.Hour)),
				Facts:       &ForgeStatus{FetchedAt: new(now.Add(-time.Hour))},
			},
		); err != nil {
			t.Fatal(err)
		}
		pulls := NewPullRequestService(t.Context(), cache, provider, f.service.runner, nil)
		pulls.now = func() time.Time { return now }
		t.Cleanup(pulls.Close)
		f.service.pullRequests = pulls
		plan, err := f.service.ExitPlan(t.Context(), f.workspace.ID, item.ID)
		if err != nil || plan.Forge != nil {
			t.Fatalf("plan=%#v, %v", plan, err)
		}
		pulls.Close()
		if provider.capabilityCalls != 0 || provider.statusCalls != 0 {
			t.Fatalf("provider invoked: %#v", provider)
		}
	})

	// Invariant: replay recognizes only the authorized selected tree and parent,
	// preserving outsiders and blocking hook-expanded commits before publication.
	// Owner: worktree delivery; canonical real Git lifecycle integration suite.
	t.Run("Should reconcile an interrupted selective managed commit without replaying it", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Managed Journal"},
		)
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{"selected.txt": "reviewed\n", "outside.txt": "private staged\n"} {
			if err := os.WriteFile(filepath.Join(item.Path, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f.git(item.Path, "add", "outside.txt")
		outside := f.git(item.Path, "show", ":outside.txt")
		head := f.git(item.Path, "rev-parse", "HEAD")
		tree, err := f.service.deliveryExpectedTree(t.Context(), *item, []string{"selected.txt"})
		if err != nil {
			t.Fatal(err)
		}
		journal := &managedDeliveryJournal{
			Version:      1,
			OperationID:  "managed-op",
			SessionID:    "managed-caller",
			Item:         *item,
			OriginalHead: head,
			Snapshot:     tree,
			Tree:         tree,
			Phase:        "committing",
			Request: ExitActionRequest{
				Action:       ExitActionDeliver,
				DeliveryID:   "managed-intent",
				Message:      "Reviewed delivery",
				IncludePaths: []string{"selected.txt"},
			},
		}
		path := filepath.Join(f.worktreesRoot, ".delivery", "test.json")
		if err := saveDeliveryJournal(path, journal); err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "add", "selected.txt")
		f.git(
			item.Path,
			"commit",
			"--only",
			"-m",
			"Reviewed delivery\n\nCompozy-Delivery: managed-intent",
			"--",
			"selected.txt",
		)
		committed := f.git(item.Path, "rev-parse", "HEAD")
		if err := f.service.commitManagedDelivery(
			t.Context(),
			path,
			journal,
			ExitOperation{ID: "managed-op"},
		); err != nil {
			t.Fatal(err)
		}
		if journal.Head != committed || journal.Phase != "committed" {
			t.Fatalf("journal=%#v", journal)
		}
		if err := f.service.commitManagedDelivery(
			t.Context(),
			path,
			journal,
			ExitOperation{ID: "managed-op"},
		); err != nil {
			t.Fatal(err)
		}
		if got := f.git(item.Path, "rev-parse", "HEAD"); got != committed {
			t.Fatal("recovery duplicated commit")
		}
		if got := f.git(item.Path, "show", ":outside.txt"); got != outside {
			t.Fatal("recovery changed unrelated staged content")
		}
		if got := f.git(item.Path, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"); got != "selected.txt" {
			t.Fatalf("committed paths=%q", got)
		}
	})
	t.Run("Should refuse managed publication when a commit hook expands selected content", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Managed Hook"},
		)
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{"selected.txt": "reviewed\n", "private.txt": "private\n"} {
			if err := os.WriteFile(filepath.Join(item.Path, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		hook := filepath.Join(f.workspace.Root, ".git", "hooks", "pre-commit")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\ngit add private.txt\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		head := f.git(item.Path, "rev-parse", "HEAD")
		tree, err := f.service.deliveryExpectedTree(t.Context(), *item, []string{"selected.txt"})
		if err != nil {
			t.Fatal(err)
		}
		scope, err := f.service.selectedCommitScope(t.Context(), item.Path, []string{"selected.txt"})
		if err != nil {
			t.Fatal(err)
		}
		journal := &managedDeliveryJournal{
			Version:      1,
			Item:         *item,
			OriginalHead: head,
			Snapshot:     tree,
			Phase:        "prepared",
			Request: ExitActionRequest{
				DeliveryID:    "hook-intent",
				ExpectedScope: scope.Fingerprint,
				Message:       "Reviewed delivery",
				IncludePaths:  []string{"selected.txt"},
			},
		}
		err = f.service.commitManagedDelivery(
			t.Context(),
			filepath.Join(f.worktreesRoot, ".delivery", "hook.json"),
			journal,
			ExitOperation{ID: "hook-op"},
		)
		if !errors.Is(err, ErrSafetyCheckFailed) {
			t.Fatalf("hook-expanded commit error=%v", err)
		}
		if journal.Phase == "committed" {
			t.Fatal("hook-expanded commit was admitted for push")
		}
	})

	fixture := newRealGitFixture(t)

	t.Run("Should refuse selective commit when identical-tree HEAD advances before commit", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Selective Parent Race"})
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string]string{"selected.txt": "reviewed", "outside.txt": "private staged"} {
			if err := os.WriteFile(filepath.Join(item.Path, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f.git(item.Path, "add", "outside.txt")
		indexBefore := f.git(item.Path, "show", ":outside.txt")
		original := f.git(item.Path, "rev-parse", "HEAD")
		tree := f.git(item.Path, "rev-parse", "HEAD^{tree}")
		reviewed, err := f.service.selectedCommitScope(t.Context(), item.Path, []string{"selected.txt"})
		if err != nil {
			t.Fatal(err)
		}
		intercepted := false
		f.service.runner = &interceptingGitRunner{inner: f.runner,
			intercept: func(dir string, args []string) ([]byte, []byte, error, bool) {
				if len(args) > 1 && args[0] == gitLiteralPathspecs && args[1] == "commit" {
					intercepted = true
					replacement := f.git(dir, "commit-tree", tree, "-p", original, "-m", "External same-tree advance")
					f.git(dir, "update-ref", "HEAD", replacement, original)
				}
				return nil, nil, nil, false
			}}
		step, err := f.service.runExitCommit(t.Context(), ExitOperation{}, ExitActionCommit,
			*item, reviewed, "Reviewed selective commit")
		if !intercepted || !errors.Is(err, ErrSafetyCheckFailed) || step.State == exitStepCompleted {
			t.Fatalf("same-tree parent race admitted: intercepted=%v step=%#v err=%v", intercepted, step, err)
		}
		if got := f.git(item.Path, "show", ":outside.txt"); got != indexBefore {
			t.Fatalf("outside staged bytes changed=%q want=%q", got, indexBefore)
		}
	})

	t.Run("Should commit an already staged tracked deletion within the reviewed scope", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Staged Deletion Proof"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(item.Path, "README.md")); err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "add", "-A", "--", "README.md")
		reviewed, err := f.service.selectedCommitScope(t.Context(), item.Path, []string{"README.md"})
		if err != nil {
			t.Fatal(err)
		}
		step, err := f.service.runExitCommit(
			t.Context(),
			ExitOperation{},
			ExitActionCommit,
			*item,
			reviewed,
			"Reviewed deletion",
		)
		if err != nil || step.State != exitStepCompleted {
			t.Fatalf("tracked deletion step=%#v error=%v", step, err)
		}
		if files := f.git(item.Path, "ls-tree", "--name-only", "HEAD"); strings.Contains(files, "README.md") {
			t.Fatalf("deleted path remained in commit=%q", files)
		}
	})

	t.Run("Should copy each file of a copy list that is larger than the Git output cap", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		folder := filepath.Join("vendor", strings.Repeat("a", 240), strings.Repeat("b", 240))
		files := maxGitOutputBytes/len(folder) + 1
		if err := os.WriteFile(
			filepath.Join(f.workspace.Root, ".git", "info", "exclude"), []byte("vendor/\n"), 0o600,
		); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(f.workspace.Root, folder), 0o700); err != nil {
			t.Fatal(err)
		}
		for index := range files {
			path := filepath.Join(f.workspace.Root, folder, fmt.Sprintf("%06d", index))
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f.settings.CopyList = []string{"vendor"}
		f.service.Reconfigure(f.settings, f.worktreesRoot)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Large Copy List"},
		)
		if err != nil {
			t.Fatal(err)
		}
		copied, err := os.ReadDir(filepath.Join(item.Path, folder))
		if err != nil || len(copied) != files {
			t.Fatalf("copied files = %d, %v, want %d", len(copied), err, files)
		}
	})

	t.Run("Should bind complete selected index identities beyond the Git output cap", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Large Index Proof"},
		)
		if err != nil {
			t.Fatal(err)
		}
		large := make([]byte, 2*maxGitOutputBytes)
		for offset := 0; offset < len(large); offset += sha256.Size {
			digest := sha256.Sum256([]byte(fmt.Sprintf("index-proof-%d", offset)))
			copy(large[offset:], digest[:])
		}
		if err := os.WriteFile(filepath.Join(item.Path, "a-large.bin"), large, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(item.Path, "z-index-tail.txt"),
			[]byte("staged original"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "add", "a-large.bin", "z-index-tail.txt")
		if err := os.WriteFile(
			filepath.Join(item.Path, "z-index-tail.txt"),
			[]byte("unchanged working bytes"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		paths := []string{"a-large.bin", "z-index-tail.txt"}
		reviewed, err := f.service.selectedCommitScope(t.Context(), item.Path, paths)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(item.Path, "z-index-tail.txt"),
			[]byte("different staged bytes"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "add", "z-index-tail.txt")
		if err := os.WriteFile(
			filepath.Join(item.Path, "z-index-tail.txt"),
			[]byte("unchanged working bytes"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		matches, err := f.service.VerifyReviewCandidate(
			t.Context(),
			f.workspace.ID,
			item.ID,
			paths,
			reviewed.Fingerprint,
		)
		if err != nil {
			t.Fatal(err)
		}
		if matches {
			t.Fatal("changed selected index identity beyond the capped binary patch was accepted")
		}
		_, err = f.service.runExitCommit(
			t.Context(),
			ExitOperation{},
			ExitActionCommit,
			*item,
			reviewed,
			"Stale selected index",
		)
		if !errors.Is(err, ErrExitActionInvalid) {
			t.Fatalf("stale index commit error=%v", err)
		}
	})

	t.Run("Should commit only reviewed files while preserving private and pre-staged work", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(),
			f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Scoped Delivery"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(item.Path, ".compozy/tasks"), 0o700); err != nil {
			t.Fatal(err)
		}
		for path, content := range map[string]string{"reviewed.txt": "reviewed\n", ".compozy/tasks/private.md": "private\n", "outside.txt": "staged outside\n"} {
			if err := os.WriteFile(filepath.Join(item.Path, path), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for i := range exitUntrackedFileLimit + 5 {
			if err := os.WriteFile(
				filepath.Join(item.Path, fmt.Sprintf("extra-%03d.txt", i)),
				[]byte("extra"),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
		}
		f.git(item.Path, "add", "outside.txt")
		if err := os.WriteFile(
			filepath.Join(item.Path, "outside.txt"),
			[]byte("unstaged outside\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		indexBefore := f.git(item.Path, "show", ":outside.txt")
		tree, err := f.service.deliveryExpectedTree(
			t.Context(),
			*item,
			[]string{"reviewed.txt", "extra-204.txt"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.git(item.Path, "show", tree+":reviewed.txt"); got != "reviewed" {
			t.Fatalf("isolated reviewed content=%q", got)
		}
		if got := f.git(
			item.Path,
			"ls-tree",
			"--name-only",
			tree,
		); strings.Contains(got, "outside.txt") ||
			strings.Contains(got, ".compozy") {
			t.Fatalf("isolated tree leaked outside paths=%q", got)
		}
		if got := f.git(item.Path, "show", ":outside.txt"); got != indexBefore {
			t.Fatalf("isolated tree mutated real index=%q", got)
		}

		full, err := f.service.ExitPlan(t.Context(), f.workspace.ID, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !full.CommitScope.UntrackedTruncated {
			t.Fatal("expected truncated whole-worktree display")
		}
		plan, err := f.service.ExitPlanForPaths(
			t.Context(),
			f.workspace.ID,
			item.ID,
			[]string{"reviewed.txt", "extra-204.txt"},
		)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.CommitScope.Complete || len(plan.CommitScope.IncludePaths) != 2 {
			t.Fatalf("scope=%#v", plan.CommitScope)
		}
		matches, err := f.service.VerifyReviewCandidate(
			t.Context(),
			f.workspace.ID,
			item.ID,
			plan.CommitScope.IncludePaths,
			plan.CommitScope.Fingerprint,
		)
		if err != nil || !matches {
			t.Fatalf("unchanged candidate=%t/%v", matches, err)
		}
		if err := os.WriteFile(
			filepath.Join(item.Path, "reviewed.txt"),
			[]byte("changed candidate"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		matches, err = f.service.VerifyReviewCandidate(
			t.Context(),
			f.workspace.ID,
			item.ID,
			plan.CommitScope.IncludePaths,
			plan.CommitScope.Fingerprint,
		)
		if err != nil || matches {
			t.Fatalf("changed content candidate=%t/%v", matches, err)
		}
		if err := os.WriteFile(filepath.Join(item.Path, "reviewed.txt"), []byte("reviewed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.git(item.Path, "add", "reviewed.txt")
		matches, err = f.service.VerifyReviewCandidate(
			t.Context(),
			f.workspace.ID,
			item.ID,
			plan.CommitScope.IncludePaths,
			plan.CommitScope.Fingerprint,
		)
		if err != nil || matches {
			t.Fatalf("changed index candidate=%t/%v", matches, err)
		}
		plan, err = f.service.ExitPlanForPaths(
			t.Context(),
			f.workspace.ID,
			item.ID,
			plan.CommitScope.IncludePaths,
		)
		if err != nil {
			t.Fatal(err)
		}
		opID, err := f.service.RunExitAction(
			t.Context(),
			f.workspace.ID,
			item.ID,
			ExitActionRequest{
				Action:        ExitActionCommit,
				Message:       "Reviewed delivery",
				IncludePaths:  plan.CommitScope.IncludePaths,
				ExpectedScope: plan.CommitScope.Fingerprint,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		waitForExitOperation(t, f.store, opID, "completed", 30*time.Second)
		matches, err = f.service.VerifyReviewCandidate(
			t.Context(),
			f.workspace.ID,
			item.ID,
			plan.CommitScope.IncludePaths,
			plan.CommitScope.Fingerprint,
		)
		if err != nil || matches {
			t.Fatalf("changed HEAD candidate=%t/%v", matches, err)
		}

		committed := f.git(item.Path, "show", "--format=", "--name-only", "HEAD")
		if committed != "extra-204.txt\nreviewed.txt" {
			t.Fatalf("committed=%q", committed)
		}
		if got := f.git(item.Path, "show", ":outside.txt"); got != indexBefore {
			t.Fatalf("outside staged content=%q want=%q", got, indexBefore)
		}
		assertFileContent(t, filepath.Join(item.Path, "outside.txt"), "unstaged outside\n")
		assertFileContent(t, filepath.Join(item.Path, ".compozy/tasks/private.md"), "private\n")
		plan, err = f.service.ExitPlanForPaths(t.Context(), f.workspace.ID, item.ID, []string{"extra-203.txt"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(item.Path, "extra-203.txt"),
			[]byte("changed after review"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		_, err = f.service.RunExitAction(
			t.Context(),
			f.workspace.ID,
			item.ID,
			ExitActionRequest{
				Action:        ExitActionCommit,
				IncludePaths:  plan.CommitScope.IncludePaths,
				ExpectedScope: plan.CommitScope.Fingerprint,
			},
		)
		if !errors.Is(err, ErrExitActionInvalid) {
			t.Fatalf("stale scope error=%v", err)
		}
		stagedBefore := f.git(item.Path, "diff", "--cached", "--name-only")
		_, err = f.service.runExitCommit(
			t.Context(),
			ExitOperation{},
			ExitActionCommit,
			*item,
			plan.CommitScope,
			"Stale queued delivery",
		)
		if !errors.Is(err, ErrExitActionInvalid) {
			t.Fatalf("pre-staging scope error=%v", err)
		}
		if got := f.git(item.Path, "diff", "--cached", "--name-only"); got != stagedBefore {
			t.Fatalf("stale queued delivery changed index=%q", got)
		}

		for _, path := range []string{"../outside", ".git/config", "reviewed.txt/../outside.txt"} {
			if _, err := f.service.ExitPlanForPaths(
				t.Context(),
				f.workspace.ID,
				item.ID,
				[]string{path},
			); !errors.Is(
				err,
				ErrExitActionInvalid,
			) {
				t.Fatalf("path %q error=%v", path, err)
			}
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(item.Path, "escape")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.ExitPlanForPaths(
			t.Context(),
			f.workspace.ID,
			item.ID,
			[]string{"escape/file"},
		); !errors.Is(
			err,
			ErrExitActionInvalid,
		) {
			t.Fatalf("symlink error=%v", err)
		}
	})

	t.Run("Should materialize bootstrap inspect and safely remove a real linked worktree", func(t *testing.T) {
		item, err := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Feature A"},
		)
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if item.State != StateReady || item.CreatedHead == "" || item.BaseRef != "main" {
			t.Fatalf("created item = %#v, want ready item with recorded main head", item)
		}
		wantPath, err := canonicalFuturePath(filepath.Join(fixture.worktreesRoot, "real-workspace", "feature-a"))
		if err != nil {
			t.Fatalf("canonicalFuturePath() error = %v", err)
		}
		if got, want := item.Path, wantPath; got != want {
			t.Fatalf("item.Path = %q, want %q", got, want)
		}
		assertFileContent(t, filepath.Join(item.Path, ".env"), "local=true\n")
		assertFileContent(t, filepath.Join(item.Path, ".setup-marker"), item.ID+"\n")
		if output := fixture.git(
			item.Path,
			"status",
			"--porcelain",
			"--ignored",
		); !strings.Contains(
			output,
			"!! .env",
		) {
			t.Fatalf("ignored status = %q, want copied .env", output)
		}
		if got := fixture.git(
			fixture.workspace.Root,
			"config",
			"--get",
			"branch.feature-a.gh-merge-base",
		); got != "main" {
			t.Fatalf("gh-merge-base = %q, want main", got)
		}
		if got := fixture.git(fixture.workspace.Root, "rev-parse", "feature-a"); got != item.CreatedHead {
			t.Fatalf("branch head = %q, want recorded %q", got, item.CreatedHead)
		}

		if err := os.WriteFile(filepath.Join(item.Path, "README.md"), []byte("changed\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(README.md) error = %v", err)
		}
		status, err := fixture.service.Status(t.Context(), fixture.workspace.ID, item.ID, true)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.DirtyFiles == nil || *status.DirtyFiles != 1 || status.Insertions == nil || *status.Insertions != 1 {
			t.Fatalf("dirty status = %#v, want one changed file and one insertion", status)
		}
		refusalResult, err := fixture.service.Remove(t.Context(), fixture.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusalResult == nil || refusalResult.Risk.ChangedFiles != 1 {
			t.Fatalf("Remove(dirty) = (%#v, %v), want dirty refusal", refusalResult, err)
		}
		persisted := fixture.item(item.ID)
		if persisted.State != StateReady {
			t.Fatalf("state after refusal = %q, want ready", persisted.State)
		}

		if err := os.WriteFile(filepath.Join(item.Path, "README.md"), []byte("initial\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(README.md restore) error = %v", err)
		}
		refusalResult, err = fixture.service.Remove(t.Context(), fixture.workspace.ID, item.ID, false)
		if err != nil || refusalResult != nil {
			t.Fatalf("Remove(clean) = (%#v, %v), want success", refusalResult, err)
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(removed path) error = %v, want not-exist", err)
		}
		if got := fixture.git(fixture.workspace.Root, "rev-parse", "--verify", "refs/heads/feature-a"); got == "" {
			t.Fatal("manual branch was removed, want it preserved")
		}
		if got := fixture.item(item.ID).State; got != StateRemoved {
			t.Fatalf("registry state = %q, want removed", got)
		}
	})

	t.Run("Should preserve an edit when Git reads a clean directory named with one space", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		ctx, root := t.Context(), f.workspace.Root
		path := filepath.Join(t.TempDir(), "redirected")
		f.git(root, "worktree", "add", "-b", "redirected", path, "HEAD")
		path = canonicalComparablePath(path)
		gitDir := f.git(path, "rev-parse", "--absolute-git-dir")
		for _, file := range []string{".gitignore", "README.md"} {
			original, err := os.ReadFile(filepath.Join(path, file))
			if err != nil {
				t.Fatal(err)
			}
			writeCloneFixture(t, filepath.Join(gitDir, " "), file, string(original), 0o600)
		}
		writeCloneFixture(t, path, "README.md", "saved locally", 0o600)
		if got := f.git(path, "status", "--porcelain"); !strings.Contains(got, "README.md") {
			t.Fatalf("missing local edit before redirect: %q", got)
		}
		f.git(root, "config", "extensions.worktreeConfig", "true")
		f.git(path, "config", "--worktree", "core.worktree", " ")
		raw, _, err := f.runner.Run(ctx, path, "config", "--get", "core.worktree")
		if err != nil || string(raw) != " \n" {
			t.Fatalf("core.worktree = %q, %v", raw, err)
		}
		if got := f.git(path, "status", "--porcelain"); got != "" {
			t.Fatalf("redirected status = %q, want a clean copy", got)
		}
		item := Worktree{
			Path:        path,
			GitDir:      gitDir,
			Branch:      "redirected",
			CreatedHead: f.git(root, "rev-parse", "HEAD"),
		}
		commonDir := f.git(root, "rev-parse", "--absolute-git-dir")
		_, err = f.service.cleanCreationGitDir(ctx, commonDir, item)
		if !errors.Is(err, ErrSafetyCheckFailed) || !errors.Is(err, ErrAdoptionUnreadable) {
			t.Fatalf("rollback = %v, want a redirect refusal", err)
		}
		_, err = f.service.inspectInterruptedCheckout(ctx, f.workspace, item)
		if !errors.Is(err, ErrSafetyCheckFailed) || !errors.Is(err, ErrAdoptionUnreadable) {
			t.Fatalf("interrupted checkout = %v, want a redirect refusal", err)
		}
		_, err = f.service.Adopt(ctx, testWorktreeProfileID, f.workspace.ID, path)
		if !errors.Is(err, ErrAdoptionUnreadable) {
			t.Fatalf("adoption = %v, want an unreadable checkout", err)
		}
		_, err = f.service.RemoveDiscovered(ctx, f.workspace.ID, path, RemoveDiscoveredOptions{Force: true})
		if !errors.Is(err, ErrAdoptionUnreadable) {
			t.Fatalf("removal = %v, want an unreadable checkout", err)
		}
		if body, err := os.ReadFile(filepath.Join(path, "README.md")); err != nil || string(body) != "saved locally" {
			t.Fatalf("local edit = %q, %v", body, err)
		}
	})

	t.Run("Should discover and strictly adopt a real external linked worktree", func(t *testing.T) {
		fixture.git(fixture.workspace.Root, "branch", "external", "main")
		externalPath := filepath.Join(t.TempDir(), "external")
		fixture.git(fixture.workspace.Root, "worktree", "add", externalPath, "external")

		listing, err := fixture.service.List(t.Context(), fixture.workspace.ID, true)
		if err != nil {
			t.Fatalf("List(refresh) error = %v", err)
		}
		if len(listing.Discovered) != 1 ||
			canonicalComparablePath(listing.Discovered[0].Path) != canonicalComparablePath(externalPath) ||
			!listing.Discovered[0].Selectable {
			t.Fatalf("discovered = %#v, want selectable external worktree", listing.Discovered)
		}
		item, err := fixture.service.Adopt(
			t.Context(),
			testWorktreeProfileID,
			fixture.workspace.ID,
			externalPath,
		)
		if err != nil {
			t.Fatalf("Adopt() error = %v", err)
		}
		if item.Origin != OriginAdopted || item.GitDir == "" || item.State != StateReady {
			t.Fatalf("adopted item = %#v, want ready identity", item)
		}
		again, err := fixture.service.Adopt(
			t.Context(),
			testWorktreeProfileID,
			fixture.workspace.ID,
			externalPath,
		)
		if err != nil || again.ID != item.ID {
			t.Fatalf("Adopt(retry) = (%#v, %v), want idempotent %q", again, err, item.ID)
		}
		fixture.git(fixture.workspace.Root, "branch", "discovered-alongside-adopted", "main")
		discoveredPath := filepath.Join(t.TempDir(), "discovered-alongside-adopted")
		fixture.git(
			fixture.workspace.Root,
			"worktree",
			"add",
			discoveredPath,
			"discovered-alongside-adopted",
		)
		merged, err := fixture.service.List(t.Context(), fixture.workspace.ID, true)
		adoptedFound := false
		if err == nil {
			for _, registered := range merged.Worktrees {
				if registered.ID == item.ID && registered.State == StateReady {
					adoptedFound = true
					break
				}
			}
		}
		if err != nil || !adoptedFound || len(merged.Discovered) != 1 ||
			canonicalComparablePath(merged.Discovered[0].Path) != canonicalComparablePath(discoveredPath) {
			t.Fatalf("List(adopted plus discovered) = %#v, %v, want one registry row and one Git-only row", merged, err)
		}
		if _, err := fixture.service.Adopt(
			t.Context(),
			testWorktreeProfileID,
			fixture.workspace.ID,
			fixture.workspace.Root,
		); !errors.Is(
			err,
			ErrAdoptionMainCheckout,
		) {
			t.Fatalf("Adopt(main) error = %v, want ErrAdoptionMainCheckout", err)
		}
		if refusalResult, err := fixture.service.Remove(
			t.Context(), fixture.workspace.ID, item.ID, false,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(adopted) = (%#v, %v), want success", refusalResult, err)
		}
	})

	t.Run("Should recover a checkout-phase crash from persisted ownership", func(t *testing.T) {
		branch := "recovery"
		path := filepath.Join(fixture.worktreesRoot, "real-workspace", branch)
		fixture.git(fixture.workspace.Root, "branch", branch, "main")
		fixture.git(fixture.workspace.Root, "worktree", "add", path, branch)
		gitDir := fixture.git(path, "rev-parse", "--path-format=absolute", "--git-dir")
		head := fixture.git(fixture.workspace.Root, "rev-parse", branch)
		now := time.Date(2026, 8, 12, 20, 0, 0, 0, time.UTC)
		item := Worktree{
			ID: "wt-recovery", WorkspaceID: fixture.workspace.ID, Name: branch, Branch: branch,
			Path: path, GitDir: gitDir, State: StatePending, PendingPhase: PhaseCheckout,
			Origin: OriginManual, SetupState: SetupNone, BaseRef: "main", CreatedBranch: true,
			CreatedHead: head, CreatedAt: now, UpdatedAt: now,
		}
		if err := fixture.store.Insert(t.Context(), item); err != nil {
			t.Fatalf("Insert(recovery row) error = %v", err)
		}
		if err := fixture.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations() error = %v", err)
		}
		if got := fixture.item(item.ID).State; got != StateFailed {
			t.Fatalf("recovered state = %q, want failed", got)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(recovered checkout) error = %v, want not-exist", err)
		}
		if _, stderr, err := fixture.runner.Run(
			t.Context(), fixture.workspace.Root, "rev-parse", "--verify", "refs/heads/"+branch,
		); err == nil {
			t.Fatalf("recovery branch still exists; stderr=%q", strings.TrimSpace(string(stderr)))
		}

		usableBranch := "recovery-usable"
		usablePath := filepath.Join(fixture.worktreesRoot, "real-workspace", usableBranch)
		fixture.git(fixture.workspace.Root, "branch", usableBranch, "main")
		fixture.git(fixture.workspace.Root, "worktree", "add", usablePath, usableBranch)
		usableGitDir := fixture.git(usablePath, "rev-parse", "--path-format=absolute", "--git-dir")
		usable := Worktree{
			ID: "wt-recovery-usable", WorkspaceID: fixture.workspace.ID, Name: usableBranch, Branch: usableBranch,
			Path: usablePath, GitDir: usableGitDir, State: StatePending, PendingPhase: PhaseCopy,
			Origin: OriginManual, SetupState: SetupNone, BaseRef: "main", CreatedBranch: true,
			CreatedHead: head, CreatedAt: now, UpdatedAt: now,
		}
		if err := fixture.store.Insert(t.Context(), usable); err != nil {
			t.Fatalf("Insert(usable recovery row) error = %v", err)
		}
		if err := fixture.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(usable) error = %v", err)
		}
		usable = fixture.item(usable.ID)
		if usable.State != StateReady || usable.SetupState != SetupFailed ||
			!strings.Contains(usable.SetupError, "daemon restart") {
			t.Fatalf("usable recovery = %#v, want ready checkout with interrupted setup", usable)
		}
		if _, err := os.Stat(usablePath); err != nil {
			t.Fatalf("Stat(usable recovery path) error = %v", err)
		}

		absentBranch := "recovery-absent"
		absentPath := filepath.Join(fixture.worktreesRoot, "real-workspace", absentBranch)
		fixture.git(fixture.workspace.Root, "branch", absentBranch, "main")
		absent := Worktree{
			ID: "wt-recovery-absent", WorkspaceID: fixture.workspace.ID, Name: absentBranch, Branch: absentBranch,
			Path: absentPath, State: StatePending, PendingPhase: PhaseCheckout,
			Origin: OriginManual, SetupState: SetupNone, BaseRef: "main", CreatedBranch: true,
			CreatedHead: head, CreatedAt: now, UpdatedAt: now,
		}
		if err := fixture.store.Insert(t.Context(), absent); err != nil {
			t.Fatalf("Insert(absent recovery row) error = %v", err)
		}
		if err := fixture.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(absent) error = %v", err)
		}
		if got := fixture.item(absent.ID).State; got != StateFailed {
			t.Fatalf("absent recovery state = %q, want failed", got)
		}
		if _, err := os.Stat(absentPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(absent recovery path) error = %v, want not-exist", err)
		}
	})

	t.Run("Should classify existing held root and unborn branch cases with real Git", func(t *testing.T) {
		branchFixture := newRealGitFixture(t)
		branchFixture.git(branchFixture.workspace.Root, "branch", "feature/existing", "main")
		existing, err := branchFixture.service.Create(
			t.Context(),
			branchFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Existing Real", ExistingBranch: "feature/existing"},
		)
		if err != nil || existing.CreatedBranch {
			t.Fatalf("Create(existing) = (%#v, %v), want non-created branch", existing, err)
		}
		if _, err := branchFixture.service.Create(
			t.Context(),
			branchFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Root Held", Branch: "main"},
		); !errors.Is(err, ErrBranchCheckedOutAtRoot) {
			t.Fatalf("Create(root-held) error = %v, want ErrBranchCheckedOutAtRoot", err)
		}
		if _, err := branchFixture.service.Create(
			t.Context(),
			branchFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Linked Held", Branch: "feature/existing"},
		); !errors.Is(err, ErrBranchHeld) || !strings.Contains(err.Error(), existing.Path) {
			t.Fatalf("Create(linked-held) error = %v, want holder path", err)
		}

		unborn := newRealGitFixtureWithCommit(t, false)
		if _, err := unborn.service.Create(
			t.Context(), unborn.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Unborn"},
		); !errors.Is(err, ErrRepoHasNoCommits) {
			t.Fatalf("Create(unborn) error = %v, want ErrRepoHasNoCommits", err)
		}
	})

	t.Run("Should fully unwind a real checkout failure and allow retry", func(t *testing.T) {
		rollback := newRealGitFixture(t)
		injected := &interceptingGitRunner{
			inner: rollback.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if len(args) >= 2 && args[0] == "worktree" && args[1] == "add" {
					return nil, []byte("injected add failure"), errors.New("injected add failure"), true
				}
				return nil, nil, nil, false
			},
		}
		service := rollback.newService(injected)
		_, err := service.Create(
			t.Context(),
			rollback.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Retry Real"},
		)
		if err == nil || !strings.Contains(err.Error(), "injected add failure") {
			t.Fatalf("Create(injected failure) error = %v", err)
		}
		if item, getErr := rollback.store.Get(
			t.Context(), rollback.workspace.ID, "retry-real",
		); !errors.Is(getErr, ErrNotFound) || item != nil {
			t.Fatalf("failed registry row = (%#v, %v), want absent", item, getErr)
		}
		if _, stderr, refErr := rollback.runner.Run(
			t.Context(), rollback.workspace.Root, "show-ref", "--verify", "refs/heads/retry-real",
		); refErr == nil {
			t.Fatalf("failed branch still exists; stderr=%q", strings.TrimSpace(string(stderr)))
		}
		item, err := rollback.service.Create(
			t.Context(),
			rollback.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Retry Real"},
		)
		if err != nil || item.State != StateReady {
			t.Fatalf("Create(retry) = (%#v, %v), want ready", item, err)
		}
	})

	t.Run("Should let one real concurrent creation and adoption own each intent", func(t *testing.T) {
		concurrent := newRealGitFixture(t)
		createResults := make(chan createIntegrationResult, 2)
		start := make(chan struct{})
		for range 2 {
			go func() {
				<-start
				item, err := concurrent.service.Create(
					t.Context(),
					concurrent.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Concurrent Real"},
				)
				createResults <- createIntegrationResult{item: item, err: err}
			}()
		}
		close(start)
		created, conflicts := 0, 0
		for range 2 {
			result := <-createResults
			switch {
			case result.err == nil && result.item != nil && result.item.State == StateReady:
				created++
			case errors.Is(result.err, ErrNameTaken):
				conflicts++
			default:
				t.Fatalf("concurrent Create() = (%#v, %v)", result.item, result.err)
			}
		}
		if created != 1 || conflicts != 1 {
			t.Fatalf("concurrent create = %d ready, %d conflict, want one each", created, conflicts)
		}

		concurrent.git(concurrent.workspace.Root, "branch", "adopt-race", "main")
		adoptPath := filepath.Join(t.TempDir(), "adopt-race")
		concurrent.git(concurrent.workspace.Root, "worktree", "add", adoptPath, "adopt-race")
		adoptResults := make(chan createIntegrationResult, 2)
		start = make(chan struct{})
		for range 2 {
			go func() {
				<-start
				item, err := concurrent.service.Adopt(
					t.Context(), testWorktreeProfileID, concurrent.workspace.ID, adoptPath,
				)
				adoptResults <- createIntegrationResult{item: item, err: err}
			}()
		}
		close(start)
		first := <-adoptResults
		second := <-adoptResults
		if first.err != nil || second.err != nil || first.item == nil || second.item == nil ||
			first.item.ID != second.item.ID {
			t.Fatalf(
				"concurrent Adopt() = (%#v, %v) / (%#v, %v), want one identity",
				first.item,
				first.err,
				second.item,
				second.err,
			)
		}
	})

	t.Run("Should preserve foreign adoption targets byte for byte", func(t *testing.T) {
		owner := newRealGitFixture(t)
		foreign := newRealGitFixture(t)
		foreign.git(foreign.workspace.Root, "branch", "foreign", "main")
		foreignPath := filepath.Join(t.TempDir(), "foreign")
		foreign.git(foreign.workspace.Root, "worktree", "add", foreignPath, "foreign")
		sentinel := filepath.Join(foreignPath, "sentinel.txt")
		if err := os.WriteFile(sentinel, []byte("untouched\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(sentinel) error = %v", err)
		}
		before, err := os.Stat(sentinel)
		if err != nil {
			t.Fatalf("Stat(sentinel before) error = %v", err)
		}
		if _, err := owner.service.Adopt(
			t.Context(), testWorktreeProfileID, owner.workspace.ID, foreignPath,
		); !errors.Is(err, ErrAdoptionForeignRepo) {
			t.Fatalf("Adopt(foreign) error = %v, want ErrAdoptionForeignRepo", err)
		}
		after, err := os.Stat(sentinel)
		if err != nil {
			t.Fatalf("Stat(sentinel after) error = %v", err)
		}
		assertFileContent(t, sentinel, "untouched\n")
		if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
			t.Fatalf("foreign sentinel changed: before=%#v after=%#v", before, after)
		}
	})

	t.Run("Should refuse dirty and unpushed real loss then honor explicit evidence", func(t *testing.T) {
		risk := newRealGitFixture(t)
		dirty, err := risk.service.Create(
			t.Context(),
			risk.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Dirty Force"},
		)
		if err != nil {
			t.Fatalf("Create(dirty force) error = %v", err)
		}
		lostPath := filepath.Join(dirty.Path, "lost.txt")
		if err := os.WriteFile(lostPath, []byte("lost\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(lost) error = %v", err)
		}
		refusalResult, err := risk.service.Remove(t.Context(), risk.workspace.ID, dirty.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusalResult == nil || refusalResult.Risk.ChangedFiles != 1 {
			t.Fatalf("Remove(dirty real) = (%#v, %v), want one-file refusal", refusalResult, err)
		}
		if refusalResult, err = risk.service.Remove(
			t.Context(), risk.workspace.ID, dirty.ID, true,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(force real) = (%#v, %v), want success", refusalResult, err)
		}
		if _, err := os.Stat(lostPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(lost after force) error = %v, want not-exist", err)
		}

		bare := filepath.Join(t.TempDir(), "origin.git")
		if err := os.MkdirAll(bare, 0o700); err != nil {
			t.Fatalf("MkdirAll(bare) error = %v", err)
		}
		risk.git(bare, "init", "--bare")
		risk.git(risk.workspace.Root, "remote", "add", "origin", bare)
		risk.git(risk.workspace.Root, "push", "-u", "origin", "main")
		unpushed, err := risk.service.Create(
			t.Context(),
			risk.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Unpushed Real"},
		)
		if err != nil {
			t.Fatalf("Create(unpushed) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(unpushed.Path, "commit.txt"), []byte("commit\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(commit) error = %v", err)
		}
		risk.git(unpushed.Path, "add", "commit.txt")
		risk.git(unpushed.Path, "commit", "-m", "unique")
		refusalResult, err = risk.service.Remove(t.Context(), risk.workspace.ID, unpushed.ID, false)
		if !errors.Is(err, ErrUnpushedRequiresForce) || refusalResult == nil ||
			refusalResult.Risk.UnpushedCommits != 1 {
			t.Fatalf("Remove(unpushed real) = (%#v, %v), want one-commit refusal", refusalResult, err)
		}
		risk.git(unpushed.Path, "push", "-u", "origin", unpushed.Branch)
		refusalResult, err = risk.service.Remove(t.Context(), risk.workspace.ID, unpushed.ID, false)
		if err != nil || refusalResult != nil {
			t.Fatalf("Remove(pushed real) = (%#v, %v), want informational success", refusalResult, err)
		}
	})

	t.Run("Should keep new files when the Git configuration hides them", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.git(f.workspace.Root, "config", "status.showUntrackedFiles", "no")
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Hidden Work",
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		work := filepath.Join(item.Path, "new.txt")
		if err := os.WriteFile(work, []byte("only copy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		refusalResult, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusalResult == nil || refusalResult.Risk.ChangedFiles != 1 {
			t.Fatalf("Remove(hidden file) = (%#v, %v), want a dirty refusal", refusalResult, err)
		}
		// A file can appear after the last check of the service, so the check of Git must see it too.
		commonDir, err := f.service.commonDir(t.Context(), f.workspace.Root)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.service.runFencedRemoval(
			t.Context(), f.workspace.Root, *item, commonDir, removalMode{},
		); !errors.Is(err, ErrRemovalFailed) {
			t.Fatalf("runFencedRemoval(hidden file) error = %v, want the refusal of Git", err)
		}
		if _, err := os.Stat(work); err != nil {
			t.Fatalf("Stat(new file) error = %v, want it kept", err)
		}
	})

	for _, tc := range []struct{ branch, upstream string }{
		{branch: "topic", upstream: "origin/topic"},
		{branch: "different"},
	} {
		t.Run("Should pin the original commit and select the upstream for "+tc.branch, func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			root, ctx := f.workspace.Root, t.Context()
			f.git(root, "remote", "add", "origin", filepath.Join(t.TempDir(), "origin.git"))
			initial := f.git(root, "rev-parse", "HEAD")
			f.git(root, "update-ref", "refs/remotes/origin/topic", initial)
			opts := CreateOptions{
				ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "Child", Branch: tc.branch,
				ExtensionOwner: "swarm", BaseRef: "origin/topic",
			}
			item, err := f.service.prepareCreate(ctx, f.workspace, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.service.resolvePendingBranch(ctx, root, &item, opts); err != nil {
				t.Fatal(err)
			}
			item.State, item.ChildBaseMode = StateFailed, ChildBaseExplicit
			if err := f.store.Insert(ctx, item); err != nil {
				t.Fatal(err)
			}
			f.git(root, "update-ref", "refs/remotes/origin/topic", f.emptyCommit(initial, "new remote tip"))
			child, created, err := f.service.CreateOrAdoptChild(ctx, f.workspace.ID, opts)
			if err != nil || !created || child.CreatedHead != initial ||
				f.git(child.Path, "rev-parse", "HEAD") != initial {
				t.Fatalf("pinned child = %#v, created = %t, error = %v", child, created, err)
			}
			got := f.git(root, "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+tc.branch)
			if got != tc.upstream {
				t.Fatalf("upstream = %q, want %q", got, tc.upstream)
			}
		})
	}

	t.Run("Should publish a worktree and target a branch whatever the start point is", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		bare := filepath.Join(t.TempDir(), "base-origin.git")
		if err := os.MkdirAll(bare, 0o700); err != nil {
			t.Fatal(err)
		}
		f.git(bare, "init", "--bare")
		f.git(f.workspace.Root, "remote", "add", "origin", bare)
		f.git(f.workspace.Root, "push", "-u", "origin", "main")
		head := f.git(f.workspace.Root, "rev-parse", "HEAD")
		for _, testCase := range []struct{ name, baseRef, recorded string }{
			{name: "From Branch", baseRef: "main", recorded: "main"},
			{name: "From Remote", baseRef: "origin/main", recorded: "main"},
			{name: "From Commit", baseRef: head},
		} {
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: testCase.name, BaseRef: testCase.baseRef,
			})
			if err != nil {
				t.Fatalf("Create(%s) error = %v", testCase.name, err)
			}
			if item.BaseRef != testCase.baseRef {
				t.Fatalf("%s BaseRef = %q, want the requested start point", testCase.name, item.BaseRef)
			}
			recorded := f.git(item.Path, "config", "--default", "", "--get", "branch."+item.Branch+".gh-merge-base")
			if recorded != testCase.recorded {
				t.Fatalf("%s gh-merge-base = %q, want %q", testCase.name, recorded, testCase.recorded)
			}
			if err := os.WriteFile(filepath.Join(item.Path, "work.txt"), []byte("work\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.git(item.Path, "add", "work.txt")
			f.git(item.Path, "commit", "-m", testCase.name)
			step, err := f.service.runExitPush(t.Context(), ExitOperation{}, ExitActionPush, *item, &ExitPlan{})
			if err != nil || step.Upstream != "origin/"+item.Branch {
				t.Fatalf("%s push = %#v, %v, want the published branch", testCase.name, step, err)
			}
			plan, err := f.service.ExitPlan(t.Context(), f.workspace.ID, item.ID)
			if err != nil || plan.Base != "main" {
				t.Fatalf("%s exit plan = %#v, %v, want base main", testCase.name, plan, err)
			}
		}
	})

	t.Run("Should start from the newest default branch and never move the local one", func(t *testing.T) {
		t.Parallel()
		for _, testCase := range []struct {
			name, remote string
			prepare      func(f *realGitFixture, root string)
			wantBase     string
		}{
			{
				name: "Behind", remote: "origin", wantBase: "origin/trunk",
				prepare: func(f *realGitFixture, root string) { f.git(root, "branch", "trunk") },
			},
			{
				name: "Missing", remote: "upstream", wantBase: "upstream/trunk",
				prepare: func(*realGitFixture, string) {},
			},
			{
				name: "Own Commits", remote: "origin", wantBase: "trunk",
				prepare: func(f *realGitFixture, root string) {
					f.git(root, "branch", "trunk", f.emptyCommit("HEAD", "local work"))
				},
			},
		} {
			f := newRealGitFixture(t)
			root := f.workspace.Root
			testCase.prepare(f, root)
			f.trackDefaultBranch(testCase.remote, "trunk", f.emptyCommit("HEAD", "remote work"))
			before := f.git(root, "for-each-ref", "refs/heads")
			item, err := f.service.Create(
				t.Context(), f.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: testCase.name},
			)
			if err != nil {
				t.Fatalf("Create(%s) error = %v", testCase.name, err)
			}
			want := f.git(root, "rev-parse", testCase.wantBase)
			if item.BaseRef != testCase.wantBase || item.CreatedHead != want ||
				f.git(item.Path, "rev-parse", "HEAD") != want {
				t.Fatalf("Create(%s) = %#v, want base %s at %s", testCase.name, item, testCase.wantBase, want)
			}
			if target := f.git(root, "config", "branch."+item.Branch+".gh-merge-base"); target != "trunk" {
				t.Fatalf("Create(%s) gh-merge-base = %q, want trunk", testCase.name, target)
			}
			f.git(root, "update-ref", "-d", "refs/heads/"+item.Branch)
			if after := f.git(root, "for-each-ref", "refs/heads"); after != before {
				t.Fatalf("Create(%s) moved a local branch: before=%s after=%s", testCase.name, before, after)
			}
		}
	})

	t.Run("Should not count commits of the default branch as commits of the worktree", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(
			t.Context(), f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Merged Default", BaseRef: "main"},
		)
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		f.trackDefaultBranch("origin", "main", f.emptyCommit(f.emptyCommit("HEAD", "first"), "second"))
		f.git(item.Path, "commit", "--allow-empty", "-m", "own work")
		f.git(item.Path, "merge", "--no-edit", "origin/main")
		status, err := f.service.Status(t.Context(), f.workspace.ID, item.ID, true)
		if err != nil || status.AheadOfBase == nil || *status.AheadOfBase != 2 {
			t.Fatalf("Status() = (%#v, %v), want the own commit and the merge ahead of base", status, err)
		}
	})

	t.Run("Should apply the normal removal policy after the base branch is deleted", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.git(f.workspace.Root, "branch", "integration")
		commitOn := func(item *Worktree, file string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(item.Path, file), []byte(file+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.git(item.Path, "add", file)
			f.git(item.Path, "commit", "-m", file)
		}
		create := func(name string) *Worktree {
			t.Helper()
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: name, BaseRef: "integration",
			})
			if err != nil {
				t.Fatalf("Create(%s) error = %v", name, err)
			}
			return item
		}
		merged := create("Merged Slice")
		commitOn(merged, "merged.txt")
		orphaned := create("Orphaned Slice")
		commitOn(orphaned, "orphaned.txt")
		renamed := create("Renamed Slice")
		commitOn(renamed, "renamed.txt")
		f.git(renamed.Path, "branch", "-m", "slice-after-rename")
		tagged := create("Tagged Slice")
		commitOn(tagged, "tagged.txt")
		f.git(tagged.Path, "tag", "keep-tagged")
		f.git(f.workspace.Root, "merge", "--no-ff", "-m", "land slice", merged.Branch)
		f.git(f.workspace.Root, "branch", "-D", "integration")

		for _, item := range []*Worktree{orphaned, renamed} {
			refusalResult, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
			if !errors.Is(err, ErrUnpushedRequiresForce) || refusalResult == nil ||
				refusalResult.Risk.UnpushedCommits != 1 {
				t.Fatalf("Remove(%s) = (%#v, %v), want one-commit unpushed refusal", item.Name, refusalResult, err)
			}
		}
		renamedHead := f.git(renamed.Path, "rev-parse", "HEAD")
		refused, err := f.service.RemoveWithSubmodules(t.Context(), f.workspace.ID, renamed.ID)
		if !errors.Is(err, ErrUnpushedRequiresForce) || refused == nil || refused.Risk.UnpushedCommits != 1 {
			t.Fatalf(
				"submodule confirmation on renamed branch = %#v, %v, want unpublished commit refusal",
				refused,
				err,
			)
		}
		if refused, err = f.service.RemoveKeepingBranch(
			t.Context(),
			f.workspace.ID,
			renamed.ID,
		); err != nil ||
			refused != nil {
			t.Fatalf("profile move on renamed branch = %#v, %v", refused, err)
		}
		if got := f.git(f.workspace.Root, "rev-parse", "refs/heads/slice-after-rename"); got != renamedHead {
			t.Fatalf("renamed branch = %q, want unpublished commit %q", got, renamedHead)
		}
		assertFileContent(t, filepath.Join(orphaned.Path, "orphaned.txt"), "orphaned.txt\n")
		refusalResult, err := f.service.Remove(t.Context(), f.workspace.ID, orphaned.ID, true)
		if err != nil || refusalResult != nil {
			t.Fatalf("Remove(orphaned forced) = (%#v, %v), want success", refusalResult, err)
		}
		for _, item := range []*Worktree{merged, tagged} {
			if refusalResult, err = f.service.Remove(
				t.Context(), f.workspace.ID, item.ID, false,
			); err != nil || refusalResult != nil {
				t.Fatalf("Remove(%s) = (%#v, %v), want success", item.Name, refusalResult, err)
			}
		}
		for _, item := range []*Worktree{merged, orphaned, renamed, tagged} {
			if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Stat(%s) error = %v, want not-exist", item.Name, err)
			}
		}
	})

	t.Run("Should recognize patch-equivalent landings without losing unique commits", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{"base", "pinned base", "custom default", "remote", "split refs", "split mixed", "mixed", "hook"} {
			t.Run("Should preserve work landed on "+target, func(t *testing.T) {
				t.Parallel()
				f := newRealGitFixture(t)
				base := "main"
				if target == "custom default" {
					f.git(f.workspace.Root, "branch", "-m", "trunk")
					f.git(f.workspace.Root, "update-ref", "refs/remotes/origin/trunk", "HEAD")
					f.git(f.workspace.Root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
				}
				if target == "pinned base" || target == "custom default" {
					base = strings.TrimSpace(f.git(f.workspace.Root, "rev-parse", "HEAD"))
				}
				item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
					ProfileID: testWorktreeProfileID, Name: "Patch landing", BaseRef: base,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(item.Path, "patch.txt"), []byte("landed\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				f.git(item.Path, "add", "patch.txt")
				f.git(item.Path, "commit", "-m", "feature")
				head := strings.TrimSpace(f.git(item.Path, "rev-parse", "HEAD"))
				landing := f.workspace.Root
				if target != "base" && target != "pinned base" && target != "custom default" {
					landing = filepath.Join(t.TempDir(), "landing")
					f.git(f.workspace.Root, "worktree", "add", "-b", "landing", landing, "main")
				}
				f.git(landing, "commit", "--allow-empty", "-m", "diverge")
				f.git(landing, "cherry-pick", head)
				if target != "base" && target != "pinned base" && target != "custom default" {
					landed := strings.TrimSpace(f.git(landing, "rev-parse", "HEAD"))
					f.git(f.workspace.Root, "update-ref", "refs/remotes/origin/landed", landed)
				}
				if target == "split refs" || target == "split mixed" {
					if err := os.WriteFile(
						filepath.Join(item.Path, "second.txt"),
						[]byte("second patch\n"),
						0o600,
					); err != nil {
						t.Fatal(err)
					}
					f.git(item.Path, "add", "second.txt")
					f.git(item.Path, "commit", "-m", "second feature")
					second := f.git(item.Path, "rev-parse", "HEAD")
					other := filepath.Join(t.TempDir(), "other-landing")
					f.git(f.workspace.Root, "worktree", "add", "-b", "other-landing", other, "main")
					f.git(other, "commit", "--allow-empty", "-m", "other divergence")
					f.git(other, "cherry-pick", second)
					tip := f.git(other, "rev-parse", "HEAD")
					for n := range 20 {
						f.git(f.workspace.Root, "update-ref", fmt.Sprintf("refs/remotes/other/landed-%d", n), tip)
					}
				}
				addUnique := func() {
					t.Helper()
					if err := os.WriteFile(
						filepath.Join(item.Path, "unique.txt"),
						[]byte("unique\n"),
						0o600,
					); err != nil {
						t.Fatal(err)
					}
					f.git(item.Path, "add", "unique.txt")
					f.git(item.Path, "commit", "-m", "unique")
				}
				if target == "mixed" || target == "split mixed" {
					addUnique()
				}
				if target == "hook" {
					f.service.hooks = removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
						if request.Event == EventPreRemove {
							addUnique()
						}
						return HookVerdict{}, nil
					}}
				}
				refusal, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
				if target == "mixed" || target == "split mixed" || target == "hook" {
					if !errors.Is(err, ErrUnpushedRequiresForce) || refusal == nil ||
						refusal.Risk.UnpushedCommits != 1 {
						t.Fatalf("Remove(mixed) = (%#v, %v), want one unique commit", refusal, err)
					}
					assertFileContent(t, filepath.Join(item.Path, "unique.txt"), "unique\n")
				} else if err != nil || refusal != nil {
					t.Fatalf("Remove(landed) = (%#v, %v)", refusal, err)
				}
			})
		}
	})

	t.Run("Should clean up a gone upstream only with current merged HEAD evidence", func(t *testing.T) {
		t.Parallel()
		for _, scenario := range []string{"merged", "later commit", "dirty", "stale", "no forge", "wrong head", "no base", "persisted merge", "provider unavailable"} {
			t.Run("Should handle "+scenario, func(t *testing.T) {
				t.Parallel()
				f := newRealGitFixture(t)
				bare := t.TempDir()
				f.git(bare, "init", "--bare")
				f.git(f.workspace.Root, "remote", "add", "origin", bare)
				f.git(f.workspace.Root, "push", "-u", "origin", "main")
				item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
					ProfileID: testWorktreeProfileID, Name: "Gone Upstream",
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(item.Path, "feature.txt"),
					[]byte("feature\n"),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
				f.git(item.Path, "add", "feature.txt")
				f.git(item.Path, "commit", "-m", "feature")
				f.git(item.Path, "commit", "--allow-empty", "-m", "second feature commit")
				head := f.git(item.Path, "rev-parse", "HEAD")
				f.git(item.Path, "push", "-u", "origin", item.Branch)
				f.git(f.workspace.Root, "merge", "--squash", item.Branch)
				f.git(f.workspace.Root, "commit", "-m", "squash feature")
				f.git(f.workspace.Root, "push", "origin", "main")
				f.git(f.workspace.Root, "push", "origin", "--delete", item.Branch)
				f.git(item.Path, "fetch", "--prune")
				if scenario == "later commit" {
					f.git(item.Path, "commit", "--allow-empty", "-m", "unpublished followup")
				}
				if scenario == "dirty" {
					if err := os.WriteFile(filepath.Join(item.Path, "dirty.txt"), []byte("keep\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				now := time.Date(2026, time.October, 19, 12, 0, 0, 0, time.UTC)
				f.service.now = func() time.Time { return now }
				forge := ForgeStatus{Provider: "github", PRState: new("merged"), HeadSHA: head, FetchedAt: &now}
				if scenario == "stale" {
					forge.FetchedAt = new(now.Add(-exitForgeFreshness))
				}
				if scenario == "wrong head" {
					forge.HeadSHA = f.git(f.workspace.Root, "rev-parse", "HEAD")
				}
				if scenario != "no forge" {
					live := forge
					provider := &recordingExitForge{status: &live}
					if scenario == "provider unavailable" {
						provider.statusErr = ErrForgeUnavailable
					}
					WithForge(provider)(f.service)
				}
				if scenario == "no base" {
					item.BaseRef = ""
					f.store.mu.Lock()
					f.store.items[worktreeStoreKey(item.WorkspaceID, item.ID)] = *item
					f.store.mu.Unlock()
				}
				status, err := f.service.Status(t.Context(), f.workspace.ID, item.ID, true)
				if err != nil || status.ReadError != "" || status.HasUpstream == nil || !*status.HasUpstream ||
					status.Ahead != nil || status.Behind != nil {
					t.Fatalf("gone status = (%#v, %v)", status, err)
				}
				plan, err := f.service.ExitPlan(t.Context(), f.workspace.ID, item.ID)
				if err != nil || plan.Cleanup.Safe || plan.Cleanup.Source != cleanupLocalSource {
					t.Fatalf("exit plan = (%#v, %v), want conservative local evidence", plan, err)
				}
				if forge, ok := f.service.forge.(aliasForge); ok {
					provider, ok := forge.ForgeProvider.(*recordingExitForge)
					if !ok || provider.capabilityCalls != 0 || provider.statusCalls != 0 {
						t.Fatalf("plan invoked forge: %#v", forge.ForgeProvider)
					}
				}
				for _, action := range plan.Actions {
					if scenario == "dirty" && action.Action == ExitActionCommit && !action.Enabled {
						t.Fatalf("local commit must remain available: %#v", action)
					}
					if (action.Action == ExitActionPush || action.Action == ExitActionCommitPush) &&
						(action.Enabled || action.BlockedReason != reasonUpstreamGone) {
						t.Fatalf("gone upstream action = %#v", action)
					}
				}
				refusal, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, false)
				switch scenario {
				case "merged", "no base", "persisted merge":
					if err != nil || refusal != nil || f.item(item.ID).State != StateRemoved {
						t.Fatalf("Remove(merged) = (%#v, %v)", refusal, err)
					}
				case "dirty":
					if !errors.Is(err, ErrDirtyRequiresForce) {
						t.Fatalf("Remove(dirty) = %v", err)
					}
				default:
					if !errors.Is(err, ErrUnpushedRequiresForce) || refusal == nil ||
						refusal.Risk.UnpushedCommits == 0 {
						t.Fatalf("Remove(unproven) = (%#v, %v)", refusal, err)
					}
					if refusal, err := f.service.Remove(
						t.Context(),
						f.workspace.ID,
						item.ID,
						true,
					); err != nil ||
						refusal != nil {
						t.Fatalf("Remove(force) = (%#v, %v)", refusal, err)
					}
				}
			})
		}
	})

	t.Run("Should reclaim only unchanged real runtime branches", func(t *testing.T) {
		reclaim := newRealGitFixture(t)
		unchanged, err := reclaim.service.Create(t.Context(), reclaim.workspace.ID, CreateOptions{
			ProfileID:    testWorktreeProfileID,
			Name:         "Run Clean",
			Branch:       "run/clean",
			Origin:       OriginPerRun,
			RunNamespace: "run/",
		})
		if err != nil {
			t.Fatalf("Create(run clean) error = %v", err)
		}
		if refusalResult, err := reclaim.service.Remove(
			t.Context(), reclaim.workspace.ID, unchanged.ID, false,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(run clean) = (%#v, %v), want success", refusalResult, err)
		}
		if _, stderr, err := reclaim.runner.Run(
			t.Context(), reclaim.workspace.Root, "show-ref", "--verify", "refs/heads/run/clean",
		); err == nil {
			t.Fatalf("unchanged runtime branch survived; stderr=%q", strings.TrimSpace(string(stderr)))
		}

		changed, err := reclaim.service.Create(t.Context(), reclaim.workspace.ID, CreateOptions{
			ProfileID:    testWorktreeProfileID,
			Name:         "Run Changed",
			Branch:       "run/changed",
			Origin:       OriginPerRun,
			RunNamespace: "run/",
		})
		if err != nil {
			t.Fatalf("Create(run changed) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(changed.Path, "changed.txt"), []byte("changed\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(changed) error = %v", err)
		}
		reclaim.git(changed.Path, "add", "changed.txt")
		reclaim.git(changed.Path, "commit", "-m", "advance branch")
		if refusalResult, err := reclaim.service.Remove(
			t.Context(), reclaim.workspace.ID, changed.ID, true,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(run changed force) = (%#v, %v), want success", refusalResult, err)
		}
		if got := reclaim.git(reclaim.workspace.Root, "show-ref", "--verify", "refs/heads/run/changed"); got == "" {
			t.Fatal("advanced runtime branch was deleted")
		}
	})

	t.Run("Should record real status corruption and recover truthful reads", func(t *testing.T) {
		statusFixture := newRealGitFixture(t)
		item, err := statusFixture.service.Create(
			t.Context(),
			statusFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Status Corrupt"},
		)
		if err != nil {
			t.Fatalf("Create(status corrupt) error = %v", err)
		}
		headPath := filepath.Join(item.GitDir, "HEAD")
		head, err := os.ReadFile(headPath)
		if err != nil {
			t.Fatalf("ReadFile(HEAD) error = %v", err)
		}
		if err := os.WriteFile(headPath, []byte("invalid head\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(corrupt HEAD) error = %v", err)
		}
		status, err := statusFixture.service.Status(t.Context(), statusFixture.workspace.ID, item.ID, true)
		if err != nil || status.ReadError == "" {
			t.Fatalf("Status(corrupt) = (%#v, %v), want persisted read_error", status, err)
		}
		if err := os.WriteFile(headPath, head, 0o600); err != nil {
			t.Fatalf("WriteFile(repair HEAD) error = %v", err)
		}
		status, err = statusFixture.service.Status(t.Context(), statusFixture.workspace.ID, item.ID, true)
		if err != nil || status.ReadError != "" || status.HeadSHA == nil {
			t.Fatalf("Status(repaired) = (%#v, %v), want truthful status", status, err)
		}
		statusFixture.git(item.Path, "checkout", "--detach")
		status, err = statusFixture.service.Status(t.Context(), statusFixture.workspace.ID, item.ID, true)
		if err != nil || status.Detached == nil || !*status.Detached || status.Branch == nil || *status.Branch != "" {
			t.Fatalf("Status(detached) = (%#v, %v), want detached truth", status, err)
		}
	})

	t.Run("Should report real upstream divergence exactly", func(t *testing.T) {
		statusFixture := newRealGitFixture(t)
		bare := filepath.Join(t.TempDir(), "status-origin.git")
		if err := os.MkdirAll(bare, 0o700); err != nil {
			t.Fatalf("MkdirAll(status bare) error = %v", err)
		}
		statusFixture.git(bare, "init", "--bare")
		statusFixture.git(statusFixture.workspace.Root, "remote", "add", "origin", bare)
		statusFixture.git(statusFixture.workspace.Root, "push", "-u", "origin", "main")
		item, err := statusFixture.service.Create(
			t.Context(),
			statusFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Status Matrix"},
		)
		if err != nil {
			t.Fatalf("Create(status matrix) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(item.Path, "base.txt"), []byte("base\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(status base) error = %v", err)
		}
		statusFixture.git(item.Path, "add", "base.txt")
		statusFixture.git(item.Path, "commit", "-m", "status base")
		status, err := statusFixture.service.Status(
			t.Context(), statusFixture.workspace.ID, item.ID, true,
		)
		if err != nil || status.HasUpstream == nil || *status.HasUpstream || status.Ahead != nil ||
			status.Behind != nil || status.AheadOfBase == nil || *status.AheadOfBase != 1 {
			t.Fatalf("Status(no upstream) = (%#v, %v), want ahead-of-base 1 with unknown remote counts", status, err)
		}
		statusFixture.git(item.Path, "push", "-u", "origin", item.Branch)

		cloneParent := t.TempDir()
		clonePath := filepath.Join(cloneParent, "clone")
		statusFixture.git(cloneParent, "clone", bare, clonePath)
		statusFixture.git(clonePath, "config", "user.name", "Remote Integration")
		statusFixture.git(clonePath, "config", "user.email", "remote@compozy.test")
		statusFixture.git(clonePath, "checkout", "-b", item.Branch, "origin/"+item.Branch)
		if err := os.WriteFile(filepath.Join(clonePath, "remote.txt"), []byte("remote\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(remote advance) error = %v", err)
		}
		statusFixture.git(clonePath, "add", "remote.txt")
		statusFixture.git(clonePath, "commit", "-m", "remote advance")
		statusFixture.git(clonePath, "push", "origin", item.Branch)

		if err := os.WriteFile(filepath.Join(item.Path, "local.txt"), []byte("local\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(local advance) error = %v", err)
		}
		statusFixture.git(item.Path, "add", "local.txt")
		statusFixture.git(item.Path, "commit", "-m", "local advance")
		statusFixture.git(item.Path, "fetch", "origin")
		status, err = statusFixture.service.Status(
			t.Context(), statusFixture.workspace.ID, item.ID, true,
		)
		if err != nil || status.Ahead == nil || *status.Ahead != 1 || status.Behind == nil || *status.Behind != 1 ||
			status.HasUpstream == nil || !*status.HasUpstream {
			t.Fatalf("Status(diverged) = (%#v, %v), want upstream +1 -1", status, err)
		}
	})

	t.Run("Should discover stale worktrees without mutating Git and honor the cache", func(t *testing.T) {
		discovery := newRealGitFixture(t)
		discovery.git(discovery.workspace.Root, "branch", "stale-external", "main")
		stalePath := filepath.Join(t.TempDir(), "stale-external")
		discovery.git(discovery.workspace.Root, "worktree", "add", stalePath, "stale-external")
		if err := os.RemoveAll(stalePath); err != nil {
			t.Fatalf("RemoveAll(stale worktree) error = %v", err)
		}
		before, stderr, err := discovery.runner.Run(
			t.Context(), discovery.workspace.Root, "worktree", "list", "--porcelain", "-z",
		)
		if err != nil {
			t.Fatalf("git worktree list before error = %v; stderr=%q", err, strings.TrimSpace(string(stderr)))
		}
		listing, err := discovery.service.List(t.Context(), discovery.workspace.ID, true)
		if err != nil {
			t.Fatalf("List(stale) error = %v", err)
		}
		if len(listing.Discovered) != 1 || !listing.Discovered[0].Stale || listing.Discovered[0].Selectable {
			t.Fatalf("List(stale) discovered = %#v, want stale non-selectable", listing.Discovered)
		}
		after, stderr, err := discovery.runner.Run(
			t.Context(), discovery.workspace.Root, "worktree", "list", "--porcelain", "-z",
		)
		if err != nil {
			t.Fatalf("git worktree list after error = %v; stderr=%q", err, strings.TrimSpace(string(stderr)))
		}
		if string(after) != string(before) {
			t.Fatalf("discovery mutated worktree metadata:\nbefore=%q\nafter=%q", before, after)
		}
		if _, err := os.Stat(filepath.Join(discovery.workspace.Root, ".git", "FETCH_HEAD")); !errors.Is(
			err, os.ErrNotExist,
		) {
			t.Fatalf("FETCH_HEAD stat error = %v, want discovery to avoid fetch", err)
		}

		cached := discovery
		var listCalls atomic.Int64
		counting := &interceptingGitRunner{
			inner: cached.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if strings.Contains(strings.Join(args, " "), "worktree list --porcelain -z") {
					listCalls.Add(1)
				}
				return nil, nil, nil, false
			},
		}
		service := cached.newService(counting)
		if _, err := service.List(t.Context(), cached.workspace.ID, false); err != nil {
			t.Fatalf("List(cache first) error = %v", err)
		}

		if _, err := service.Create(
			t.Context(),
			cached.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Cache Invalidate"},
		); err != nil {
			t.Fatalf("Create(cache invalidate) error = %v", err)
		}
		beforePostCreate := listCalls.Load()
		if _, err := service.List(t.Context(), cached.workspace.ID, false); err != nil {
			t.Fatalf("List(after create) error = %v", err)
		}
		if got := listCalls.Load(); got != beforePostCreate+1 {
			t.Fatalf("post-create worktree list calls = %d, want invalidated cache after %d", got, beforePostCreate)
		}
	})

	// Invariant: Git-only checkouts are removable by their listed path without
	// adoption; live loss still needs force, branches stay, registry rows refuse.
	// Owner: worktree domain removal; canonical real Git lifecycle integration suite.
	t.Run("Should remove discovered worktrees by listed path with the same loss refusals", func(t *testing.T) {
		f := newRealGitFixture(t)
		discoveredPaths := func() []string {
			t.Helper()
			listing, err := f.service.List(t.Context(), f.workspace.ID, true)
			if err != nil {
				t.Fatalf("List(refresh) error = %v", err)
			}
			paths := make([]string, 0, len(listing.Discovered))
			for _, entry := range listing.Discovered {
				paths = append(paths, entry.Path)
			}
			return paths
		}
		listedPath := func(target string) string {
			t.Helper()
			for _, path := range discoveredPaths() {
				if canonicalComparablePath(path) == canonicalComparablePath(target) || path == target {
					return path
				}
			}
			t.Fatalf("discovered paths %v do not include %q", discoveredPaths(), target)
			return ""
		}

		f.git(f.workspace.Root, "branch", "stale-discovered", "main")
		stalePath := filepath.Join(t.TempDir(), "stale-discovered")
		f.git(f.workspace.Root, "worktree", "add", stalePath, "stale-discovered")
		staleListed := listedPath(stalePath)
		if err := os.RemoveAll(stalePath); err != nil {
			t.Fatalf("RemoveAll(stale) error = %v", err)
		}
		if refusalResult, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, staleListed, RemoveDiscoveredOptions{},
		); err != nil || refusalResult != nil {
			t.Fatalf("RemoveDiscovered(stale) = (%#v, %v), want success", refusalResult, err)
		}
		if strings.Contains(f.git(f.workspace.Root, "worktree", "list", "--porcelain"), "stale-discovered") {
			t.Fatal("stale admin entry survived removal")
		}

		f.git(f.workspace.Root, "branch", "foreign-owned", "main")
		foreignPath := filepath.Join(t.TempDir(), "foreign-owned")
		f.git(f.workspace.Root, "worktree", "add", foreignPath, "foreign-owned")
		foreignListed := listedPath(foreignPath)
		if err := f.store.Insert(t.Context(), Worktree{
			ID: "wt_foreign_owner", ProfileID: testWorktreeProfileID, WorkspaceID: "ws-other-same-repo",
			Name: "foreign-owned", Branch: "foreign-owned", Path: canonicalComparablePath(foreignPath),
			State: StateReady, Origin: OriginAdopted, SetupState: SetupNone,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("Insert(foreign owner) error = %v", err)
		}
		if _, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, foreignListed, RemoveDiscoveredOptions{Force: true},
		); !errors.Is(err, ErrDiscoveredRegistered) {
			t.Fatalf("RemoveDiscovered(other workspace owner) error = %v, want ErrDiscoveredRegistered", err)
		}
		if _, err := os.Stat(foreignPath); err != nil {
			t.Fatalf("foreign-owned checkout changed: %v", err)
		}

		// A removed tombstone no longer claims its path: Git's later checkout
		// there is discovered and removable by path.
		f.git(f.workspace.Root, "branch", "after-tombstone", "main")
		tombstonePath := filepath.Join(t.TempDir(), "after-tombstone")
		f.git(f.workspace.Root, "worktree", "add", tombstonePath, "after-tombstone")
		if err := f.store.Insert(t.Context(), Worktree{
			ID: "wt_removed_tombstone", ProfileID: testWorktreeProfileID, WorkspaceID: f.workspace.ID,
			Name: "after-tombstone", Branch: "after-tombstone", Path: canonicalComparablePath(tombstonePath),
			State: StateRemoved, Origin: OriginAdopted, SetupState: SetupNone,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("Insert(removed tombstone) error = %v", err)
		}
		if refusalResult, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, listedPath(tombstonePath), RemoveDiscoveredOptions{},
		); err != nil || refusalResult != nil {
			t.Fatalf("RemoveDiscovered(after tombstone) = (%#v, %v), want success", refusalResult, err)
		}

		f.git(f.workspace.Root, "branch", "live-discovered", "main")
		livePath := filepath.Join(t.TempDir(), "live-discovered")
		f.git(f.workspace.Root, "worktree", "add", livePath, "live-discovered")
		liveListed := listedPath(livePath)
		// A confirmation that only clears a stale entry never removes a present
		// checkout, even with force.
		if _, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, liveListed, RemoveDiscoveredOptions{Force: true, ExpectStale: true},
		); !errors.Is(err, ErrDiscoveredChanged) {
			t.Fatalf("RemoveDiscovered(expect stale, live) error = %v, want ErrDiscoveredChanged", err)
		}
		if _, err := os.Stat(livePath); err != nil {
			t.Fatalf("expect-stale refusal touched the checkout: %v", err)
		}
		lostPath := filepath.Join(livePath, "lost.txt")
		if err := os.WriteFile(lostPath, []byte("lost\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(lost) error = %v", err)
		}
		refusalResult, err := f.service.RemoveDiscovered(
			t.Context(),
			f.workspace.ID,
			liveListed,
			RemoveDiscoveredOptions{},
		)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusalResult == nil || refusalResult.Risk.ChangedFiles != 1 {
			t.Fatalf("RemoveDiscovered(dirty) = (%#v, %v), want one-file refusal", refusalResult, err)
		}
		if _, err := os.Stat(lostPath); err != nil {
			t.Fatalf("refused removal touched the checkout: %v", err)
		}
		var gated []HookPreRemovePayload
		previousHooks := f.service.hooks
		f.service.hooks = removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
			if payload, ok := request.Payload.(HookPreRemovePayload); ok {
				gated = append(gated, payload)
			}
			return HookVerdict{}, nil
		}}
		if refusalResult, err = f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, liveListed,
			RemoveDiscoveredOptions{ProfileID: testWorktreeProfileID, Force: true},
		); err != nil || refusalResult != nil {
			t.Fatalf("RemoveDiscovered(force) = (%#v, %v), want success", refusalResult, err)
		}
		f.service.hooks = previousHooks
		if len(gated) != 1 || !gated[0].Discovered || gated[0].Worktree.ProfileID != testWorktreeProfileID {
			t.Fatalf("pre-remove payloads = %#v, want one discovered checkout of the requesting profile", gated)
		}
		if _, err := os.Stat(livePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(live after force) error = %v, want not-exist", err)
		}
		f.git(f.workspace.Root, "rev-parse", "--verify", "refs/heads/live-discovered")

		detachedPath := filepath.Join(t.TempDir(), "detached-discovered")
		f.git(f.workspace.Root, "worktree", "add", "--detach", detachedPath, "main")
		if err := os.WriteFile(filepath.Join(detachedPath, "unique.txt"), []byte("unique\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(unique) error = %v", err)
		}
		f.git(detachedPath, "add", "unique.txt")
		f.git(detachedPath, "commit", "-m", "unique detached")
		refusalResult, err = f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, listedPath(detachedPath), RemoveDiscoveredOptions{},
		)
		if !errors.Is(err, ErrUnpushedRequiresForce) || refusalResult == nil ||
			refusalResult.Risk.UnpushedCommits != 1 {
			t.Fatalf("RemoveDiscovered(detached unique) = (%#v, %v), want one-commit refusal", refusalResult, err)
		}

		// Twins differing by a trailing space are distinct checkouts: the safety
		// checks must inspect the one Git would remove, not its trimmed sibling.
		twinRoot := t.TempDir()
		cleanTwin := filepath.Join(twinRoot, "twin")
		spacedTwin := cleanTwin + " "
		f.git(f.workspace.Root, "worktree", "add", "--detach", cleanTwin, "main")
		f.git(f.workspace.Root, "worktree", "add", "--detach", spacedTwin, "main")
		if err := os.WriteFile(filepath.Join(spacedTwin, "unique.txt"), []byte("unique\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(spaced twin) error = %v", err)
		}
		f.git(spacedTwin, "add", "unique.txt")
		f.git(spacedTwin, "commit", "-m", "unique spaced twin")
		refusalResult, err = f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, spacedTwin, RemoveDiscoveredOptions{},
		)
		if !errors.Is(err, ErrUnpushedRequiresForce) || refusalResult == nil ||
			refusalResult.Risk.UnpushedCommits != 1 {
			t.Fatalf("RemoveDiscovered(spaced twin) = (%#v, %v), want one-commit refusal", refusalResult, err)
		}
		if _, err := os.Stat(spacedTwin); err != nil {
			t.Fatalf("refused removal touched the spaced twin: %v", err)
		}

		registered, err := f.service.Create(
			t.Context(), f.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Registered"},
		)
		if err != nil {
			t.Fatalf("Create(registered) error = %v", err)
		}
		if _, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, registered.Path, RemoveDiscoveredOptions{Force: true},
		); !errors.Is(err, ErrDiscoveredRegistered) {
			t.Fatalf("RemoveDiscovered(registered) error = %v, want ErrDiscoveredRegistered", err)
		}
		if _, err := os.Stat(registered.Path); err != nil {
			t.Fatalf("registered checkout changed: %v", err)
		}
		if _, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, f.workspace.Root, RemoveDiscoveredOptions{Force: true},
		); !errors.Is(err, ErrAdoptionMainCheckout) {
			t.Fatalf("RemoveDiscovered(main) error = %v, want ErrAdoptionMainCheckout", err)
		}
		if _, err := f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, filepath.Join(t.TempDir(), "unlisted"), RemoveDiscoveredOptions{Force: true},
		); !errors.Is(err, ErrNotFound) {
			t.Fatalf("RemoveDiscovered(unlisted) error = %v, want ErrNotFound", err)
		}
	})

	// Invariant: a checkout whose .git link is gone while Git still registers it
	// (an interrupted removal) is refused with an inventory instead of failing,
	// and force deletes the leftover directory and clears only its Git entry.
	t.Run("Should refuse orphaned checkouts with an inventory and force-remove them", func(t *testing.T) {
		f := newRealGitFixture(t)
		orphan := func(path string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(path, "leftover.txt"), []byte("left\n"), 0o600); err != nil {
				t.Fatalf("WriteFile(leftover) error = %v", err)
			}
			if err := os.Remove(filepath.Join(path, ".git")); err != nil {
				t.Fatalf("Remove(.git) error = %v", err)
			}
		}
		listed := func(path string) bool {
			t.Helper()
			for entry := range strings.SplitSeq(f.git(f.workspace.Root, "worktree", "list", "--porcelain"), "\n") {
				if listedPath, ok := strings.CutPrefix(entry, "worktree "); ok &&
					canonicalComparablePath(listedPath) == canonicalComparablePath(path) {
					return true
				}
			}
			return false
		}

		registered, err := f.service.Create(
			t.Context(), f.workspace.ID, CreateOptions{ProfileID: testWorktreeProfileID, Name: "Orphaned"},
		)
		if err != nil {
			t.Fatalf("Create(orphaned) error = %v", err)
		}
		orphan(registered.Path)
		refusalResult, err := f.service.Remove(t.Context(), f.workspace.ID, registered.ID, false)
		if !errors.Is(err, ErrCheckoutOrphaned) || refusalResult == nil ||
			refusalResult.Code != ErrCheckoutOrphaned.Error() || refusalResult.Risk.LeftoverFiles == 0 {
			t.Fatalf("Remove(orphaned) = (%#v, %v), want orphaned refusal with leftover files", refusalResult, err)
		}
		if got := f.item(registered.ID).State; got != StateReady {
			t.Fatalf("refused orphan state = %q, want ready", got)
		}
		if err := f.store.SetState(
			t.Context(), f.workspace.ID, registered.ID, StateRemoving, registered.UpdatedAt,
		); err != nil {
			t.Fatalf("seed interrupted removal: %v", err)
		}
		if err := f.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(orphaned removal) error = %v, want startup to continue", err)
		}
		if got := f.item(registered.ID).State; got != StateReady {
			t.Fatalf("recovered orphan state = %q, want ready for confirmation", got)
		}
		// An unreadable leftover cannot be inventoried; startup still continues.
		locked := filepath.Join(registered.Path, "locked")
		if err := os.Mkdir(locked, 0o700); err != nil {
			t.Fatalf("Mkdir(locked) error = %v", err)
		}
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatalf("Chmod(locked) error = %v", err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(locked, 0o700); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("restore leftover permissions: %v", err)
			}
		})
		if err := f.store.SetState(
			t.Context(), f.workspace.ID, registered.ID, StateRemoving, registered.UpdatedAt,
		); err != nil {
			t.Fatalf("seed unreadable interrupted removal: %v", err)
		}
		if err := f.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(unreadable orphan) error = %v, want startup to continue", err)
		}
		if got := f.item(registered.ID).State; got != StateReady {
			t.Fatalf("unreadable orphan state = %q, want ready", got)
		}
		if err := os.Chmod(locked, 0o700); err != nil {
			t.Fatalf("Chmod(unlock) error = %v", err)
		}
		if refusalResult, err = f.service.Remove(
			t.Context(), f.workspace.ID, registered.ID, true,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(force orphaned) = (%#v, %v), want success", refusalResult, err)
		}
		if _, err := os.Lstat(registered.Path); !errors.Is(err, os.ErrNotExist) || listed(registered.Path) {
			t.Fatalf("orphaned checkout after force: stat=%v listed=%t, want both gone", err, listed(registered.Path))
		}
		if got := f.item(registered.ID).State; got != StateRemoved {
			t.Fatalf("force-removed orphan state = %q, want removed", got)
		}

		detachedPath := filepath.Join(t.TempDir(), "orphaned-detached")
		f.git(f.workspace.Root, "worktree", "add", "--detach", detachedPath, "main")
		if err := os.WriteFile(filepath.Join(detachedPath, "unique.txt"), []byte("unique\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(unique) error = %v", err)
		}
		f.git(detachedPath, "add", "unique.txt")
		f.git(detachedPath, "commit", "-m", "detached unique")
		orphan(detachedPath)
		var detachedListed string
		listing, err := f.service.List(t.Context(), f.workspace.ID, true)
		if err != nil {
			t.Fatalf("List(refresh) error = %v", err)
		}
		for _, entry := range listing.Discovered {
			if canonicalComparablePath(entry.Path) == canonicalComparablePath(detachedPath) {
				detachedListed = entry.Path
			}
		}
		if detachedListed == "" {
			t.Fatalf("discovered = %#v, want the orphaned detached checkout", listing.Discovered)
		}
		refusalResult, err = f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, detachedListed, RemoveDiscoveredOptions{ExpectStale: true},
		)
		if !errors.Is(err, ErrCheckoutOrphaned) || refusalResult == nil ||
			refusalResult.Risk.UnpushedCommits != 1 || refusalResult.Risk.LeftoverFiles == 0 {
			t.Fatalf(
				"RemoveDiscovered(orphaned) = (%#v, %v), want detached commit and files at risk",
				refusalResult,
				err,
			)
		}
		if _, err := os.Lstat(filepath.Join(detachedPath, "unique.txt")); err != nil {
			t.Fatalf("refused orphan lost files: %v", err)
		}
		if refusalResult, err = f.service.RemoveDiscovered(
			t.Context(), f.workspace.ID, detachedListed, RemoveDiscoveredOptions{Force: true, ExpectStale: true},
		); err != nil || refusalResult != nil {
			t.Fatalf("RemoveDiscovered(force orphaned) = (%#v, %v), want success", refusalResult, err)
		}
		if _, err := os.Lstat(detachedPath); !errors.Is(err, os.ErrNotExist) || listed(detachedPath) {
			t.Fatalf("discovered orphan after force: stat=%v listed=%t, want both gone", err, listed(detachedPath))
		}
	})

	for _, registered := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should require force for a locked empty orphan registered=%t", registered),
			func(t *testing.T) {
				t.Parallel()
				f := newRealGitFixture(t)
				path := filepath.Join(t.TempDir(), "locked-orphan")
				f.git(f.workspace.Root, "worktree", "add", "-b", "locked-orphan", path, "main")
				var id string
				if registered {
					item, err := f.service.Adopt(t.Context(), testWorktreeProfileID, f.workspace.ID, path)
					if err != nil {
						t.Fatal(err)
					}
					id = item.ID
				}
				admin := f.git(path, "rev-parse", "--absolute-git-dir")
				f.git(f.workspace.Root, "worktree", "lock", path)
				entries, err := os.ReadDir(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
						t.Fatal(err)
					}
				}
				remove := func(force bool) error {
					t.Helper()
					if registered {
						_, err := f.service.Remove(t.Context(), f.workspace.ID, id, force)
						return err
					}
					_, err := f.service.RemoveDiscovered(
						t.Context(),
						f.workspace.ID,
						path,
						RemoveDiscoveredOptions{Force: force},
					)
					return err
				}
				if err := remove(false); !errors.Is(err, ErrRemovalFailed) {
					t.Fatalf("unforced locked removal = %v, want refusal", err)
				}
				for _, preserved := range []string{path, filepath.Join(admin, "locked")} {
					if _, err := os.Stat(preserved); err != nil {
						t.Fatalf("unforced removal changed %s: %v", preserved, err)
					}
				}
				if err := remove(true); err != nil {
					t.Fatalf("forced locked removal = %v", err)
				}
				for _, removed := range []string{path, admin} {
					if _, err := os.Lstat(removed); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("forced removal retained %s: %v", removed, err)
					}
				}
			},
		)
	}

	for _, recovery := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should finish orphan admin cleanup before tombstoning recovery=%t", recovery),
			func(t *testing.T) {
				t.Parallel()
				f := newRealGitFixture(t)
				item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
					ProfileID: testWorktreeProfileID, Name: "Interrupted Orphan",
				})
				if err != nil {
					t.Fatal(err)
				}
				bystander := filepath.Join(t.TempDir(), "stale-bystander")
				f.git(f.workspace.Root, "worktree", "add", "--detach", bystander, "main")
				bystanderAdmin := f.git(bystander, "rev-parse", "--absolute-git-dir")
				if err := os.RemoveAll(bystander); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(item.Path, ".git")); err != nil {
					t.Fatal(err)
				}
				f.service.runner = &interceptingGitRunner{inner: f.runner,
					intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
						if len(args) >= 5 && args[2] == "worktree" && args[3] == "remove" {
							return nil, []byte("injected admin cleanup failure"), errors.New("exit 1"), true
						}
						return nil, nil, nil, false
					},
				}
				if _, err := f.service.Remove(
					t.Context(),
					f.workspace.ID,
					item.ID,
					true,
				); !errors.Is(
					err,
					ErrRemovalFailed,
				) {
					t.Fatalf("interrupted removal = %v, want cleanup failure", err)
				}
				if _, err := os.Lstat(item.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("interruption did not reach admin cleanup: %v", err)
				}
				if f.item(item.ID).State != StateReady || f.events.count(EventRemoved) != 0 {
					t.Fatal("failed cleanup completed the removal record")
				}
				if _, err := f.service.Remove(
					t.Context(),
					f.workspace.ID,
					item.ID,
					true,
				); !errors.Is(
					err,
					ErrRemovalFailed,
				) {
					t.Fatalf("retry during cleanup failure = %v, want failure", err)
				}
				if f.item(item.ID).State != StateReady || f.events.count(EventRemoved) != 0 {
					t.Fatal("failed retry completed the removal record")
				}
				f.service = f.newService(f.runner)
				if recovery {
					if err := f.store.SetState(
						t.Context(),
						f.workspace.ID,
						item.ID,
						StateRemoving,
						item.UpdatedAt,
					); err != nil {
						t.Fatal(err)
					}
					err = f.service.RecoverCreations(t.Context())
				} else {
					_, err = f.service.Remove(t.Context(), f.workspace.ID, item.ID, true)
				}
				if err != nil || f.item(item.ID).State != StateRemoved || f.events.count(EventRemoved) != 1 {
					t.Fatalf(
						"retry = %v, state=%s, events=%d",
						err,
						f.item(item.ID).State,
						f.events.count(EventRemoved),
					)
				}
				if _, err := os.Lstat(item.GitDir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("completed removal retained Git registration: %v", err)
				}
				if _, err := os.Stat(bystanderAdmin); err != nil {
					t.Fatalf("cleanup touched unrelated stale registration: %v", err)
				}
			},
		)
	}

	t.Run("Should preserve an absent checkout registration whose backlink changed", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Changed Backlink",
		})
		if err != nil {
			t.Fatal(err)
		}
		bystander := filepath.Join(t.TempDir(), "live-bystander")
		f.git(f.workspace.Root, "worktree", "add", "--detach", bystander, "main")
		backlink := filepath.Join(item.GitDir, "gitdir")
		changed := filepath.Join(bystander, ".git") + "\n"
		if err := os.WriteFile(backlink, []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(item.Path); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, true); !errors.Is(err, ErrRemovalFailed) {
			t.Fatalf("changed identity removal = %v, want refusal", err)
		}
		if f.item(item.ID).State != StateReady || f.events.count(EventRemoved) != 0 {
			t.Fatal("changed identity was tombstoned")
		}
		assertFileContent(t, backlink, changed)
		assertFileContent(t, filepath.Join(bystander, "README.md"), "initial\n")
	})

	// Invariant: opt-in branch deletion runs only after cleanup, keeps protected
	// and unmerged branches, and releases only the cleaned record's stale entry.
	t.Run("Should delete local branches after cleanup only when Git safety allows it", func(t *testing.T) {
		fixture := newRealGitFixture(t)
		root := fixture.workspace.Root
		create := func(name, existingBranch string) Worktree {
			t.Helper()
			item, err := fixture.service.Create(t.Context(), fixture.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: name, ExistingBranch: existingBranch,
			})
			if err != nil {
				t.Fatalf("Create(%s) error = %v", name, err)
			}
			return *item
		}
		remove := func(item Worktree, force bool) {
			t.Helper()
			if refusalResult, err := fixture.service.Remove(
				t.Context(), fixture.workspace.ID, item.ID, force,
			); err != nil || refusalResult != nil {
				t.Fatalf("Remove(%s) = (%#v, %v), want success", item.Name, refusalResult, err)
			}
		}
		deleteBranch := func(item Worktree, force bool) BranchOutcome {
			t.Helper()
			outcome, err := fixture.service.DeleteLocalBranch(t.Context(), fixture.workspace.ID, item.ID, force)
			if err != nil {
				t.Fatalf("DeleteLocalBranch(%s) error = %v", item.Name, err)
			}
			if outcome.Name != item.Branch {
				t.Fatalf("DeleteLocalBranch(%s) branch = %q, want %q", item.Name, outcome.Name, item.Branch)
			}
			return outcome
		}
		branchExists := func(branch string) bool {
			_, _, err := fixture.runner.Run(t.Context(), root, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
			return err == nil
		}

		merged := create("Branch Merged", "")
		if _, err := fixture.service.DeleteLocalBranch(
			t.Context(), fixture.workspace.ID, merged.ID, false,
		); !errors.Is(err, ErrNotReady) {
			t.Fatalf("DeleteLocalBranch(ready) error = %v, want ErrNotReady", err)
		}
		remove(merged, false)
		if outcome := deleteBranch(merged, false); !outcome.Deleted || branchExists(merged.Branch) {
			t.Fatalf("merged outcome = %#v, want deleted branch", outcome)
		}
		if outcome := deleteBranch(merged, false); outcome.Deleted || outcome.Reason != BranchKeptAbsent {
			t.Fatalf("repeated outcome = %#v, want branch_absent", outcome)
		}

		unmerged := create("Branch Unmerged", "")
		if err := os.WriteFile(filepath.Join(unmerged.Path, "work.txt"), []byte("work\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(unmerged) error = %v", err)
		}
		fixture.git(unmerged.Path, "add", "work.txt")
		fixture.git(unmerged.Path, "commit", "-m", "unmerged work")
		remove(unmerged, true)
		if outcome := deleteBranch(unmerged, false); outcome.Deleted || outcome.Reason != BranchKeptNotFullyMerged ||
			!branchExists(unmerged.Branch) {
			t.Fatalf("unmerged outcome = %#v, want kept not_fully_merged", outcome)
		}
		if outcome := deleteBranch(unmerged, true); !outcome.Deleted || branchExists(unmerged.Branch) {
			t.Fatalf("forced outcome = %#v, want deleted branch", outcome)
		}

		missing := create("Branch Missing", "")
		bystander := create("Branch Bystander", "")
		for _, item := range []Worktree{missing, bystander} {
			if err := os.RemoveAll(item.Path); err != nil {
				t.Fatalf("RemoveAll(%s) error = %v", item.Name, err)
			}
		}
		if _, err := fixture.service.List(t.Context(), fixture.workspace.ID, true); err != nil {
			t.Fatalf("List(missing) error = %v", err)
		}
		if err := fixture.service.Dismiss(t.Context(), fixture.workspace.ID, missing.ID); err != nil {
			t.Fatalf("Dismiss(missing) error = %v", err)
		}
		if outcome := deleteBranch(missing, false); !outcome.Deleted || branchExists(missing.Branch) {
			t.Fatalf("missing outcome = %#v, want deleted after releasing the stale registration", outcome)
		}
		registrations := fixture.git(root, "worktree", "list", "--porcelain")
		if strings.Contains(registrations, filepath.Base(missing.Path)+"\n") ||
			!strings.Contains(registrations, filepath.Base(bystander.Path)) {
			t.Fatalf("registrations = %s, want only the dismissed record released", registrations)
		}

		if err := os.MkdirAll(bystander.Path, 0o700); err != nil {
			t.Fatalf("MkdirAll(reappeared) error = %v", err)
		}
		if err := fixture.service.Dismiss(t.Context(), fixture.workspace.ID, bystander.ID); err != nil {
			t.Fatalf("Dismiss(reappeared) error = %v", err)
		}
		if outcome := deleteBranch(bystander, true); outcome.Deleted || outcome.Reason != BranchKeptCheckoutPresent ||
			!branchExists(bystander.Branch) {
			t.Fatalf("reappeared outcome = %#v, want kept checkout_present", outcome)
		}

		replaced := create("Branch Replaced", "")
		if err := os.RemoveAll(replaced.Path); err != nil {
			t.Fatalf("RemoveAll(replaced) error = %v", err)
		}
		if _, err := fixture.service.List(t.Context(), fixture.workspace.ID, true); err != nil {
			t.Fatalf("List(replaced) error = %v", err)
		}
		if err := fixture.service.Dismiss(t.Context(), fixture.workspace.ID, replaced.ID); err != nil {
			t.Fatalf("Dismiss(replaced) error = %v", err)
		}
		fixture.git(root, "worktree", "remove", replaced.Path)
		fixture.git(root, "worktree", "add", "-b", "replacement-branch", replaced.Path, "main")
		if err := os.RemoveAll(replaced.Path); err != nil {
			t.Fatalf("RemoveAll(replacement) error = %v", err)
		}
		beforeReplacement := fixture.git(root, "worktree", "list", "--porcelain")
		if outcome := deleteBranch(
			replaced,
			true,
		); outcome.Deleted ||
			outcome.Reason != BranchKeptRegistrationPresent ||
			!branchExists(replaced.Branch) {
			t.Fatalf("replacement outcome = %#v, want preserved branch and registration", outcome)
		}
		if after := fixture.git(root, "worktree", "list", "--porcelain"); after != beforeReplacement {
			t.Fatalf("replacement registration changed: before=%s after=%s", beforeReplacement, after)
		}

		readFailure := create("Branch Read Failure", "")
		remove(readFailure, false)
		for _, failure := range []error{context.Canceled, context.DeadlineExceeded, errors.New("Git read failed")} {
			fixture.service.runner = &interceptingGitRunner{inner: fixture.runner,
				intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
					if len(args) > 0 && args[0] == "show-ref" {
						return nil, nil, failure, true
					}
					return nil, nil, nil, false
				},
			}
			outcome, err := fixture.service.DeleteLocalBranch(t.Context(), fixture.workspace.ID, readFailure.ID, true)
			if !errors.Is(err, failure) || outcome.Reason == BranchKeptAbsent || !branchExists(readFailure.Branch) {
				t.Fatalf("failed branch read = %#v, %v; want the original failure and preserved branch", outcome, err)
			}
		}
		fixture.service.runner = fixture.runner
		if outcome := deleteBranch(readFailure, false); !outcome.Deleted {
			t.Fatalf("retry after read failure = %#v, want deletion with released locks", outcome)
		}

		rooted := create("Branch Rooted", "")
		remove(rooted, false)
		fixture.git(root, "checkout", "--quiet", rooted.Branch)
		if outcome := deleteBranch(rooted, true); outcome.Deleted || outcome.Reason != BranchKeptRootCheckout {
			t.Fatalf("root HEAD outcome = %#v, want kept root_checkout_branch", outcome)
		}
		fixture.git(root, "checkout", "--quiet", "main")

		fixture.git(root, "branch", "trunk")
		trunk := create("Branch Trunk", "trunk")
		remove(trunk, false)
		fixture.git(root, "remote", "add", "origin", "https://example.invalid/repo.git")
		unknown, err := fixture.service.DeleteLocalBranch(t.Context(), fixture.workspace.ID, trunk.ID, true)
		if err == nil || !strings.Contains(err.Error(), "remote default branch is unknown") || unknown.Deleted ||
			!branchExists("trunk") {
			t.Fatalf("unknown remote default = %#v, %v; want preserved trunk", unknown, err)
		}
		fixture.git(root, "update-ref", "refs/remotes/origin/trunk", "HEAD")
		fixture.git(root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		if outcome := deleteBranch(trunk, true); outcome.Deleted || outcome.Reason != BranchKeptDefaultBranch ||
			!branchExists("trunk") {
			t.Fatalf("default branch outcome = %#v, want kept default_branch", outcome)
		}

		fixture.git(root, "remote", "remove", "origin")
		fixture.trackDefaultBranch("upstream", "trunk", "HEAD")
		if outcome := deleteBranch(trunk, true); outcome.Deleted || outcome.Reason != BranchKeptDefaultBranch ||
			!branchExists("trunk") {
			t.Fatalf("default branch of another remote = %#v, want kept default_branch", outcome)
		}
	})

	t.Run("Should delete a branch that its remote base contains when the root checkout is older", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		f.trackDefaultBranch("origin", "main", f.emptyCommit("HEAD", "remote work"))
		for _, testCase := range []struct {
			name    string
			commit  bool
			deleted bool
			reason  string
		}{
			{name: "Unused", deleted: true},
			{name: "Own Work", commit: true, reason: BranchKeptNotFullyMerged},
		} {
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: testCase.name, BaseRef: "origin/main",
			})
			if err != nil {
				t.Fatalf("Create(%s) error = %v", testCase.name, err)
			}
			if testCase.commit {
				f.git(item.Path, "commit", "--allow-empty", "-m", "own work")
			}
			if _, err := f.service.Remove(t.Context(), f.workspace.ID, item.ID, testCase.commit); err != nil {
				t.Fatalf("Remove(%s) error = %v", testCase.name, err)
			}
			outcome, err := f.service.DeleteLocalBranch(t.Context(), f.workspace.ID, item.ID, false)
			if err != nil || outcome.Deleted != testCase.deleted || outcome.Reason != testCase.reason {
				t.Fatalf("DeleteLocalBranch(%s) = %#v, %v, want deleted %t and reason %q",
					testCase.name, outcome, err, testCase.deleted, testCase.reason)
			}
		}
	})

	t.Run("Should restore dismiss and preserve unrelated replacements for missing rows", func(t *testing.T) {
		reconcile := newRealGitFixture(t)
		item, err := reconcile.service.Create(
			t.Context(),
			reconcile.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Missing Restore"},
		)
		if err != nil {
			t.Fatalf("Create(missing restore) error = %v", err)
		}
		if err := os.RemoveAll(item.Path); err != nil {
			t.Fatalf("RemoveAll(missing checkout) error = %v", err)
		}
		listing, err := reconcile.service.List(t.Context(), reconcile.workspace.ID, true)
		if err != nil || len(listing.Worktrees) != 1 || listing.Worktrees[0].State != StateMissing {
			t.Fatalf("List(out-of-band removal) = (%#v, %v), want missing", listing, err)
		}
		reconcile.git(reconcile.workspace.Root, "worktree", "prune")
		reconcile.git(reconcile.workspace.Root, "worktree", "add", item.Path, item.Branch)
		if err := reconcile.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(restored) error = %v", err)
		}
		if got := reconcile.item(item.ID).State; got != StateReady {
			t.Fatalf("restored state = %q, want ready", got)
		}
		reconcile.git(reconcile.workspace.Root, "worktree", "remove", "--force", item.Path)
		if _, err := reconcile.service.List(t.Context(), reconcile.workspace.ID, true); err != nil {
			t.Fatalf("List(second missing) error = %v", err)
		}
		if err := reconcile.service.Dismiss(t.Context(), reconcile.workspace.ID, item.ID); err != nil {
			t.Fatalf("Dismiss(missing) error = %v", err)
		}
		if got := reconcile.item(item.ID).State; got != StateDismissed {
			t.Fatalf("dismissed state = %q, want dismissed", got)
		}

		unrelated, err := reconcile.service.Create(
			t.Context(),
			reconcile.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Unrelated Replacement"},
		)
		if err != nil {
			t.Fatalf("Create(unrelated replacement) error = %v", err)
		}
		reconcile.git(reconcile.workspace.Root, "worktree", "remove", "--force", unrelated.Path)
		if _, err := reconcile.service.List(t.Context(), reconcile.workspace.ID, true); err != nil {
			t.Fatalf("List(unrelated missing) error = %v", err)
		}
		if err := os.MkdirAll(unrelated.Path, 0o700); err != nil {
			t.Fatalf("MkdirAll(unrelated path) error = %v", err)
		}
		reconcile.git(unrelated.Path, "init", "-b", "main")
		if err := reconcile.service.RecoverCreations(t.Context()); err != nil {
			t.Fatalf("RecoverCreations(unrelated) error = %v", err)
		}
		if got := reconcile.item(unrelated.ID).State; got != StateMissing {
			t.Fatalf("unrelated replacement state = %q, want missing", got)
		}
		before := reconcile.git(unrelated.Path, "rev-parse", "--git-dir")
		for range 2 {
			if err := reconcile.service.Dismiss(t.Context(), reconcile.workspace.ID, unrelated.ID); err != nil {
				t.Fatal(err)
			}
		}
		if after := reconcile.git(unrelated.Path, "rev-parse", "--git-dir"); after != before {
			t.Fatal("replacement repository changed")
		}
		if err := reconcile.service.RecoverCreations(t.Context()); err != nil {
			t.Fatal(err)
		}
		listing, err = reconcile.service.List(t.Context(), reconcile.workspace.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range listing.Worktrees {
			if row.ID == unrelated.ID || row.ID == item.ID {
				t.Fatal("dismissed record returned to catalog")
			}
		}

	})

	t.Run("Should clean only a Git-identity-matching forced leftover", func(t *testing.T) {
		leftover := newRealGitFixture(t)
		item, err := leftover.service.Create(
			t.Context(),
			leftover.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Matching Leftover"},
		)
		if err != nil {
			t.Fatalf("Create(matching leftover) error = %v", err)
		}
		failingRunner := &interceptingGitRunner{
			inner: leftover.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if strings.Contains(strings.Join(args, " "), "worktree remove --force") {
					return nil, []byte("resource busy"), errors.New("resource busy"), true
				}
				return nil, nil, nil, false
			},
		}
		service := leftover.newService(failingRunner)
		if refusalResult, err := service.Remove(
			t.Context(), leftover.workspace.ID, item.ID, true,
		); !errors.Is(err, ErrRemovalFailed) || refusalResult != nil {
			t.Fatalf("Remove(matching leftover) = (%#v, %v), want ErrRemovalFailed", refusalResult, err)
		}
		if _, err := os.Stat(item.Path); err != nil {
			t.Fatalf("Stat(matching leftover) error = %v, want preserved", err)
		}

		foreign := newRealGitFixture(t)
		foreignItem, err := foreign.service.Create(
			t.Context(),
			foreign.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Foreign Leftover"},
		)
		if err != nil {
			t.Fatalf("Create(foreign leftover) error = %v", err)
		}
		foreignAdmin := t.TempDir()
		if err := os.WriteFile(
			filepath.Join(foreignItem.Path, ".git"), []byte("gitdir: "+foreignAdmin+"\n"), 0o600,
		); err != nil {
			t.Fatalf("WriteFile(foreign pointer) error = %v", err)
		}
		if _, err := foreign.service.Remove(
			t.Context(), foreign.workspace.ID, foreignItem.ID, true,
		); !errors.Is(err, ErrRemovalFailed) {
			t.Fatalf("Remove(foreign leftover) error = %v, want ErrRemovalFailed", err)
		}
		if _, err := os.Stat(foreignItem.Path); err != nil {
			t.Fatalf("Stat(foreign leftover) error = %v, want preserved", err)
		}
	})

	t.Run("Should keep a timed-out setup visible as a usable failed setup", func(t *testing.T) {
		settings := config.DefaultWorktreesConfig()
		settings.SetupCommand = "sleep 5"
		settings.SetupTimeout = 50 * time.Millisecond
		fixture.service.Reconfigure(settings, fixture.worktreesRoot)
		item, err := fixture.service.Create(
			t.Context(),
			fixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Timeout Setup"},
		)
		if err != nil {
			t.Fatalf("Create(timeout setup) error = %v", err)
		}
		if item.State != StateReady || item.SetupState != SetupFailed ||
			!strings.Contains(item.SetupError, "deadline") {
			t.Fatalf("timeout item = %#v, want ready with readable setup failure", item)
		}
		if refusalResult, err := fixture.service.Remove(
			t.Context(), fixture.workspace.ID, item.ID, false,
		); err != nil || refusalResult != nil {
			t.Fatalf("Remove(timeout setup) = (%#v, %v), want success", refusalResult, err)
		}
	})

	t.Run("Should serialize eight mixed operations and isolate repository contention", func(t *testing.T) {
		concurrent := newRealGitFixture(t)
		first, err := concurrent.service.Create(
			t.Context(),
			concurrent.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Mixed Remove One"},
		)
		if err != nil {
			t.Fatalf("Create(first removal target) error = %v", err)
		}
		second, err := concurrent.service.Create(
			t.Context(),
			concurrent.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Mixed Remove Two"},
		)
		if err != nil {
			t.Fatalf("Create(second removal target) error = %v", err)
		}
		start := make(chan struct{})
		results := make(chan error, 8)
		var group sync.WaitGroup
		operations := []func() error{
			func() error {
				_, createErr := concurrent.service.Create(
					t.Context(),
					concurrent.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Mixed Create A"},
				)
				return createErr
			},
			func() error {
				_, createErr := concurrent.service.Create(
					t.Context(),
					concurrent.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Mixed Create B"},
				)
				return createErr
			},
			func() error {
				_, createErr := concurrent.service.Create(
					t.Context(),
					concurrent.workspace.ID,
					CreateOptions{ProfileID: testWorktreeProfileID, Name: "Mixed Create C"},
				)
				return createErr
			},
			func() error {
				_, removeErr := concurrent.service.Remove(
					t.Context(),
					concurrent.workspace.ID,
					first.ID,
					false,
				)
				return removeErr
			},
			func() error {
				_, removeErr := concurrent.service.Remove(
					t.Context(),
					concurrent.workspace.ID,
					second.ID,
					false,
				)
				return removeErr
			},
			func() error {
				_, statusErr := concurrent.service.Status(t.Context(), concurrent.workspace.ID, first.ID, true)
				return statusErr
			},
			func() error {
				_, statusErr := concurrent.service.Status(
					t.Context(),
					concurrent.workspace.ID,
					second.ID,
					true,
				)
				return statusErr
			},
			func() error {
				_, statusErr := concurrent.service.Status(t.Context(), concurrent.workspace.ID, first.ID, true)
				return statusErr
			},
		}
		for _, operation := range operations {
			group.Go(func() {
				<-start
				results <- operation()
			})
		}
		close(start)
		group.Wait()
		close(results)
		for operationErr := range results {
			if operationErr != nil {
				if strings.Contains(strings.ToLower(operationErr.Error()), "index.lock") {
					t.Fatalf("mixed operation leaked Git lock failure: %v", operationErr)
				}
				t.Fatalf("mixed operation error = %v", operationErr)
			}
		}

		holder := newRealGitFixture(t)
		entered, release := make(chan struct{}), make(chan struct{})
		signalEntered := sync.OnceFunc(func() { close(entered) })
		blockingRunner := &interceptingGitRunner{
			inner: holder.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if strings.HasPrefix(strings.Join(args, " "), "branch lock-holder ") {
					signalEntered()
					<-release
				}
				return nil, nil, nil, false
			},
		}
		holderService := holder.newService(blockingRunner)
		holderService.locks = NewRepositoryLocks(0)
		holderDone := make(chan error, 1)
		go func() {
			_, createErr := holderService.Create(
				t.Context(),
				holder.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Lock Holder"},
			)
			holderDone <- createErr
		}()
		<-entered
		if _, err := holderService.Create(
			t.Context(),
			holder.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Overflow"},
		); !errors.Is(err, ErrOperationInProgress) {
			t.Fatalf("Create(queue overflow) error = %v, want ErrOperationInProgress", err)
		}
		otherRepo := newRealGitFixture(t)
		otherDone := make(chan error, 1)
		go func() {
			_, createErr := otherRepo.service.Create(
				t.Context(),
				otherRepo.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Independent Repo"},
			)
			otherDone <- createErr
		}()
		select {
		case otherErr := <-otherDone:
			if otherErr != nil {
				t.Fatalf("Create(second repository) error = %v", otherErr)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("second repository was blocked by unrelated repository contention")
		}
		close(release)
		if err := <-holderDone; err != nil {
			t.Fatalf("Create(lock holder) error = %v", err)
		}
	})

	t.Run("Should make racing removal and same-branch creation deterministic", func(t *testing.T) {
		racing := newRealGitFixture(t)
		item, err := racing.service.Create(
			t.Context(),
			racing.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Racing Removal"},
		)
		if err != nil {
			t.Fatalf("Create(racing removal) error = %v", err)
		}
		entered, release := make(chan struct{}), make(chan struct{})
		signalEntered := sync.OnceFunc(func() { close(entered) })
		blockingRunner := &interceptingGitRunner{
			inner: racing.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if strings.Contains(strings.Join(args, " "), "worktree remove ") {
					signalEntered()
					<-release
				}
				return nil, nil, nil, false
			},
		}
		service := racing.newService(blockingRunner)
		winner := make(chan error, 1)
		go func() {
			_, removeErr := service.Remove(t.Context(), racing.workspace.ID, item.ID, false)
			winner <- removeErr
		}()
		<-entered
		if _, err := service.Remove(
			t.Context(), racing.workspace.ID, item.ID, false,
		); !errors.Is(err, ErrNotReady) {
			t.Fatalf("Remove(racing loser) error = %v, want ErrNotReady", err)
		}
		if _, err := service.Create(t.Context(), racing.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "Same Branch Race", ExistingBranch: item.Branch,
		}); !errors.Is(err, ErrBranchHeld) {
			t.Fatalf("Create(same branch while removing) error = %v, want ErrBranchHeld", err)
		}
		close(release)
		if err := <-winner; err != nil {
			t.Fatalf("Remove(racing winner) error = %v", err)
		}
		if result, err := service.Remove(
			t.Context(), racing.workspace.ID, item.ID, false,
		); err != nil || result != nil {
			t.Fatalf("Remove(after racing winner) = (%#v, %v), want deterministic removed tombstone", result, err)
		}
		if got := racing.item(item.ID).State; got != StateRemoved {
			t.Fatalf("racing removal state = %q, want removed", got)
		}
	})

	t.Run("Should re-read real Git evidence after an external commit during removal", func(t *testing.T) {
		racing := newRealGitFixture(t)
		item, err := racing.service.Create(
			t.Context(),
			racing.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "External Commit Race"},
		)
		if err != nil {
			t.Fatalf("Create(external commit race) error = %v", err)
		}
		service := racing.newService(racing.runner)
		service.hooks = removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
			if request.Event != EventPreRemove {
				return HookVerdict{}, nil
			}
			path := filepath.Join(item.Path, "race.txt")
			if err := os.WriteFile(path, []byte("committed\n"), 0o600); err != nil {
				t.Fatalf("WriteFile(commit race) error = %v", err)
			}
			racing.git(item.Path, "add", "race.txt")
			racing.git(item.Path, "commit", "-m", "external racing commit")
			if err := os.WriteFile(path, []byte("dirty after commit\n"), 0o600); err != nil {
				t.Fatalf("WriteFile(post-commit dirty) error = %v", err)
			}
			return HookVerdict{}, nil
		}}
		refusalResult, err := service.Remove(t.Context(), racing.workspace.ID, item.ID, false)
		if !errors.Is(err, ErrDirtyRequiresForce) || refusalResult == nil || refusalResult.Risk.ChangedFiles == 0 {
			t.Fatalf("Remove(external commit race) = (%#v, %v), want fresh dirty refusal", refusalResult, err)
		}
		if got := racing.item(item.ID).State; got != StateReady {
			t.Fatalf("external commit refusal state = %q, want ready", got)
		}
	})

	t.Run("Should deny manual and per-run creation before any real Git mutation", func(t *testing.T) {
		denied := newRealGitFixture(t)
		var calls atomic.Int64
		denied.service.hooks = removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
			if request.Event != EventPreCreate {
				return HookVerdict{}, nil
			}
			payload, ok := request.Payload.(HookWorktree)
			if !ok {
				t.Fatalf("pre-create payload = %#v, want HookWorktree", request.Payload)
			}
			call := calls.Add(1)
			switch call {
			case 1:
				if payload.Origin != OriginManual || payload.RunID != "" {
					t.Fatalf("manual pre-create payload = %#v, want manual origin without run", payload)
				}
			case 2:
				if payload.Origin != OriginPerRun || payload.RunID != "run-denied" {
					t.Fatalf("per-run pre-create payload = %#v, want run attribution", payload)
				}
			default:
				t.Fatalf("unexpected pre-create call %d", call)
			}
			return HookVerdict{Denied: true, HookName: "deny-worktrees", Reason: "maintenance window"}, nil
		}}

		if _, err := denied.service.Create(
			t.Context(),
			denied.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Denied Manual"},
		); !errors.Is(err, ErrDeniedByHook) {
			t.Fatalf("Create(denied) error = %v, want ErrDeniedByHook", err)
		}
		if _, err := denied.service.MaterializeForRun(
			t.Context(), denied.workspace.ID,
			RunWorktreeRequest{
				ProfileID: testWorktreeProfileID, TaskSlug: "Denied Task", RunID: "run-denied",
			},
		); !errors.Is(err, ErrDeniedByHook) || errors.Is(err, ErrPerRunMaterialization) {
			t.Fatalf("MaterializeForRun(denied) error = %v, want only ErrDeniedByHook", err)
		}

		rows, err := denied.store.List(t.Context(), denied.workspace.ID)
		if err != nil || len(rows) != 0 {
			t.Fatalf("registry after denials = %#v, %v, want empty", rows, err)
		}
		if branches := denied.git(denied.workspace.Root, "branch", "--format=%(refname:short)"); branches != "main" {
			t.Fatalf("branches after denials = %q, want only main", branches)
		}
		worktreeList := denied.git(denied.workspace.Root, "worktree", "list", "--porcelain")
		if strings.Contains(worktreeList, denied.worktreesRoot) {
			t.Fatalf("worktree list after denials = %q, want no linked checkout", worktreeList)
		}
		if got := denied.events.count(EventCreated); got != 0 {
			t.Fatalf("created events after denials = %d, want zero", got)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("pre-create calls = %d, want two", got)
		}
	})

	t.Run("Should emit every core lifecycle event with canonical correlation", func(t *testing.T) {
		eventFixture := newRealGitFixture(t)
		created, err := eventFixture.service.Create(
			t.Context(),
			eventFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Event Created"},
		)
		if err != nil {
			t.Fatalf("Create(event matrix) error = %v", err)
		}
		if _, err := eventFixture.service.Status(
			t.Context(), eventFixture.workspace.ID, created.ID, true,
		); err != nil {
			t.Fatalf("Status(event matrix) error = %v", err)
		}

		eventFixture.git(eventFixture.workspace.Root, "branch", "event-adopted", "main")
		adoptPath := filepath.Join(t.TempDir(), "event-adopted")
		eventFixture.git(eventFixture.workspace.Root, "worktree", "add", adoptPath, "event-adopted")
		if _, err := eventFixture.service.Adopt(
			t.Context(), testWorktreeProfileID, eventFixture.workspace.ID, adoptPath,
		); err != nil {
			t.Fatalf("Adopt(event matrix) error = %v", err)
		}

		missing, err := eventFixture.service.Create(
			t.Context(),
			eventFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Event Missing"},
		)
		if err != nil {
			t.Fatalf("Create(missing event) error = %v", err)
		}
		eventFixture.git(eventFixture.workspace.Root, "worktree", "remove", "--force", missing.Path)
		if _, err := eventFixture.service.List(t.Context(), eventFixture.workspace.ID, true); err != nil {
			t.Fatalf("List(missing event) error = %v", err)
		}
		if err := eventFixture.service.Dismiss(
			t.Context(), eventFixture.workspace.ID, missing.ID,
		); err != nil {
			t.Fatalf("Dismiss(event matrix) error = %v", err)
		}

		now := time.Date(2026, 8, 12, 23, 0, 0, 0, time.UTC)
		pending := Worktree{
			ID: "wt-event-cancel", WorkspaceID: eventFixture.workspace.ID, Name: "event-cancel",
			Branch: "event-cancel", Path: filepath.Join(eventFixture.worktreesRoot, "event-cancel"),
			State: StatePending, Origin: OriginManual, SetupState: SetupNone, CreatedAt: now, UpdatedAt: now,
		}
		if err := eventFixture.store.Insert(t.Context(), pending); err != nil {
			t.Fatalf("seed cancel event: %v", err)
		}
		if err := eventFixture.service.CancelCreate(
			t.Context(), eventFixture.workspace.ID, pending.ID,
		); err != nil {
			t.Fatalf("CancelCreate(event matrix) error = %v", err)
		}

		failedSettings := eventFixture.settings
		failedSettings.SetupCommand = "exit 9"
		eventFixture.service.Reconfigure(failedSettings, eventFixture.worktreesRoot)
		if _, err := eventFixture.service.Create(
			t.Context(),
			eventFixture.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "Event Setup Failed"},
		); err != nil {
			t.Fatalf("Create(setup-failed event) error = %v", err)
		}
		eventFixture.service.Reconfigure(eventFixture.settings, eventFixture.worktreesRoot)

		runItem, err := eventFixture.service.MaterializeForRun(
			t.Context(), eventFixture.workspace.ID,
			RunWorktreeRequest{
				ProfileID: testWorktreeProfileID, TaskSlug: "Event Reclaim", RunID: "run-event-reclaim",
			},
		)
		if err != nil {
			t.Fatalf("MaterializeForRun(event matrix) error = %v", err)
		}
		if _, err := eventFixture.service.Remove(
			t.Context(), eventFixture.workspace.ID, runItem.ID, false,
		); err != nil {
			t.Fatalf("Remove(event matrix) error = %v", err)
		}

		required := map[string]bool{
			EventCreated: false, EventAdopted: false, EventRemoved: false,
			EventMissing: false, EventDismissed: false, EventCreationCanceled: false,
			EventSetupFailed: false, EventStatusRefreshed: false, EventBranchReclaimed: false,
		}
		eventFixture.events.mu.Lock()
		captured := append([]LifecycleEvent(nil), eventFixture.events.events...)
		eventFixture.events.mu.Unlock()
		for _, event := range captured {
			if _, tracked := required[event.Name]; !tracked {
				continue
			}
			required[event.Name] = true
			if event.WorkspaceID != eventFixture.workspace.ID || event.WorktreeID == "" {
				t.Fatalf("event correlation = %#v, want owning workspace/worktree", event)
			}
			var payload HookWorktree
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				t.Fatalf("decode %s payload: %v", event.Name, err)
			}
			if payload.WorkspaceID != event.WorkspaceID || payload.WorktreeID != event.WorktreeID {
				t.Fatalf("event %s payload correlation = %#v, envelope=%#v", event.Name, payload, event)
			}
			if event.WorktreeID == runItem.ID && (event.RunID != runItem.RunID || payload.RunID != runItem.RunID) {
				t.Fatalf(
					"event %s run correlation = payload:%#v envelope:%#v, want %q",
					event.Name,
					payload,
					event,
					runItem.RunID,
				)
			}
		}
		for name, observed := range required {
			if !observed {
				t.Fatalf("core lifecycle event %q was not emitted; captured=%#v", name, captured)
			}
		}
	})
}

type realGitFixture struct {
	t              *testing.T
	runner         *RealGitRunner
	store          *memoryWorktreeStore
	service        *Service
	events         *recordingEventSink
	workspace      Workspace
	worktreesRoot  string
	settings       config.WorktreesConfig
	identifierSeed atomic.Int64
}

type createIntegrationResult struct {
	item *Worktree
	err  error
}

type removalStateErrorStore struct {
	Store
	err error
}

func (s *removalStateErrorStore) SetState(
	ctx context.Context, workspaceID, id string, state State, updatedAt time.Time,
) error {
	if state == StateRemoved {
		return s.err
	}
	return s.Store.SetState(ctx, workspaceID, id, state, updatedAt)
}

type interceptingGitRunner struct {
	inner     GitRunner
	intercept func(string, []string) ([]byte, []byte, error, bool)
}

func (r *interceptingGitRunner) Run(
	ctx context.Context,
	dir string,
	args ...string,
) ([]byte, []byte, error) {
	if r.intercept != nil {
		stdout, stderr, err, handled := r.intercept(dir, append([]string(nil), args...))
		if handled {
			return stdout, stderr, err
		}
	}
	return r.inner.Run(ctx, dir, args...)
}

func (r *interceptingGitRunner) RunWithInput(
	ctx context.Context,
	dir, input string,
	args ...string,
) ([]byte, []byte, error) {
	return r.inner.(GitInputRunner).RunWithInput(ctx, dir, input, args...)
}

func (r *interceptingGitRunner) RunWithIndex(
	ctx context.Context, dir, index string, args ...string,
) ([]byte, []byte, error) {
	return r.inner.(GitIndexRunner).RunWithIndex(ctx, dir, index, args...)
}

func newRealGitFixture(t *testing.T) *realGitFixture {
	return newRealGitFixtureWithCommit(t, true)
}

// Keep the ignored .env and setup marker out of tests that need a clean linked checkout.
func newCleanWorktreeFixture(t *testing.T) *realGitFixture {
	t.Helper()
	f := newRealGitFixture(t)
	f.settings.CopyList = nil
	f.settings.SetupCommand = ""
	f.service.Reconfigure(f.settings, f.worktreesRoot)
	return f
}

func newRealGitFixtureWithCommit(t *testing.T, withCommit bool) *realGitFixture {
	t.Helper()
	runner, err := NewRealGitRunner(10 * time.Second)
	if err != nil {
		t.Fatalf("NewRealGitRunner() error = %v", err)
	}
	repo := filepath.Join(t.TempDir(), "repository")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatalf("MkdirAll(repository) error = %v", err)
	}
	fixture := &realGitFixture{
		t: t, runner: runner, store: newMemoryWorktreeStore(), events: &recordingEventSink{},
		workspace:     Workspace{ID: "ws-real", Name: "Real Workspace", Root: repo},
		worktreesRoot: filepath.Join(t.TempDir(), "worktrees"),
	}
	fixture.git(repo, "init", "-b", "main")
	fixture.git(repo, "config", "user.name", "Compozy Integration")
	fixture.git(repo, "config", "user.email", "integration@compozy.test")
	if withCommit {
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("initial\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(README.md) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n.setup-marker\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(.gitignore) error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".env"), []byte("local=true\n"), 0o600); err != nil {
			t.Fatalf("WriteFile(.env) error = %v", err)
		}
		fixture.git(repo, "add", "README.md", ".gitignore")
		fixture.git(repo, "commit", "-m", "initial")
	}
	settings := config.DefaultWorktreesConfig()
	settings.CopyList = []string{".env"}
	settings.SetupCommand = `printf '%s\n' "$COMPOZY_WORKTREE_ID" > .setup-marker`
	settings.SetupTimeout = 2 * time.Second
	fixture.settings = settings
	fixture.service = fixture.newService(runner)
	return fixture
}

// The lifecycle suite owns removal, recovery and clean rollback through configured root aliases.
func (f *realGitFixture) useSymlinkedWorktreesRoot(rootName string) {
	f.t.Helper()
	if err := os.MkdirAll(f.worktreesRoot, 0o700); err != nil {
		f.t.Fatal(err)
	}
	alias := filepath.Join(f.t.TempDir(), rootName)
	if err := os.Symlink(f.worktreesRoot, alias); err != nil {
		f.t.Skipf("worktrees root symlink unavailable: %v", err)
	}
	f.worktreesRoot = alias
	f.service = f.newService(f.runner)
}

func (f *realGitFixture) newService(runner GitRunner) *Service {
	return NewService(
		f.store,
		runner,
		WithWorkspaceResolver(staticWorkspaceResolver{workspaces: map[string]Workspace{
			f.workspace.ID: f.workspace,
		}}),
		WithConfig(f.settings, f.worktreesRoot),
		WithEvents(f.events),
		WithIDGenerator(func(string) (string, error) {
			return "wt-real-" + time.Unix(f.identifierSeed.Add(1), 0).UTC().Format("150405"), nil
		}),
	)
}

func (f *realGitFixture) git(dir string, args ...string) string {
	f.t.Helper()
	stdout, stderr, err := f.runner.Run(f.t.Context(), dir, args...)
	if err != nil {
		f.t.Fatalf("git %s error = %v; stderr=%q", strings.Join(args, " "), err, strings.TrimSpace(string(stderr)))
	}
	return strings.TrimSpace(string(stdout))
}

// emptyCommit adds a commit on top of parent that no branch has.
func (f *realGitFixture) emptyCommit(parent, message string) string {
	f.t.Helper()
	return f.git(f.workspace.Root, "commit-tree", parent+"^{tree}", "-p", parent, "-m", message)
}

// trackDefaultBranch records commit as the default branch that a fetch of remote read.
func (f *realGitFixture) trackDefaultBranch(remote, branch, commit string) {
	f.t.Helper()
	root, tracking := f.workspace.Root, "refs/remotes/"+remote+"/"
	f.git(root, "remote", "add", remote, "https://example.invalid/repo.git")
	f.git(root, "update-ref", tracking+branch, commit)
	f.git(root, "symbolic-ref", tracking+"HEAD", tracking+branch)
}

func (f *realGitFixture) item(ref string) Worktree {
	f.t.Helper()
	item, err := f.store.Get(f.t.Context(), f.workspace.ID, ref)
	if err != nil || item == nil {
		f.t.Fatalf("store.Get(%q) = (%#v, %v)", ref, item, err)
	}
	return *item
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	if got := string(contents); got != want {
		t.Fatalf("ReadFile(%q) = %q, want %q", path, got, want)
	}
}

// Canonical service integration: asynchronous admission, local Git publication,
// and forge HTTP I/O. Session identity/fencing is owned by the manager suite.
func TestWorktreeManagedDeliveryIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should reject identical-tree HEAD replacement during no-op delivery", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		item, err := f.service.Create(t.Context(), f.workspace.ID,
			CreateOptions{ProfileID: testWorktreeProfileID, Name: "No-op Head Race"})
		if err != nil {
			t.Fatal(err)
		}
		original := f.git(item.Path, "rev-parse", "HEAD")
		tree := f.git(item.Path, "rev-parse", "HEAD^{tree}")
		reads := 0
		f.service.runner = &interceptingGitRunner{inner: f.runner,
			intercept: func(dir string, args []string) ([]byte, []byte, error, bool) {
				if len(args) == 2 && args[0] == "rev-parse" && args[1] == "HEAD" {
					reads++
					if reads == 2 {
						replacement := f.git(dir, "commit-tree", tree, "-p", original, "-m", "External no-op history")
						f.git(dir, "update-ref", "HEAD", replacement, original)
					}
				}
				return nil, nil, nil, false
			}}
		journal := &managedDeliveryJournal{Version: 1, Item: *item, OriginalHead: original,
			Snapshot: tree, Phase: "prepared", Request: ExitActionRequest{DeliveryID: "noop-head-race"}}
		err = f.service.commitManagedDelivery(t.Context(),
			filepath.Join(f.worktreesRoot, ".delivery", "noop-race.json"), journal, ExitOperation{ID: "noop-race"})
		if !errors.Is(err, ErrSafetyCheckFailed) || journal.Phase == "committed" {
			t.Fatalf("no-op changed HEAD admitted: err=%v journal=%#v", err, journal)
		}
	})
	for _, phase := range []string{
		"submit", "active-recovery", "head-race", "restaged", "restaged-recovery", "staged-recovery", "staged-restaged", "legacy-staged",
		"ambiguous", "unreachable", "lost-push", "declined-by-remote", "declined-by-hook",
		"prepared", "committing", "pushing", "pr", "completed", "canceled"} {
		t.Run("Should reconcile managed delivery phase "+phase, func(t *testing.T) {
			t.Parallel()
			f := newRealGitFixture(t)
			remote := filepath.Join(t.TempDir(), "remote.git")
			f.git(f.workspace.Root, "init", "--bare", remote)
			f.git(f.workspace.Root, "remote", "add", "origin", remote)
			f.git(f.workspace.Root, "push", "origin", "main")
			item, err := f.service.Create(
				t.Context(),
				f.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: "Managed " + phase},
			)
			if err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{"selected.txt": "reviewed\n", "private.txt": "private\n"} {
				if err := os.WriteFile(filepath.Join(item.Path, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			f.git(item.Path, "add", "private.txt")
			privateIndex := f.git(item.Path, "show", ":private.txt")
			caller := &integrationDeliveryCaller{
				active:      true,
				sessionID:   "managed-caller",
				workspaceID: f.workspace.ID,
				worktreeID:  item.ID,
			}
			// Invariant: selected index changes cannot overwrite the reviewed staged version.
			// Owner: worktree delivery; canonical real Git managed delivery suite.
			if phase == "restaged" {
				caller.beforeStop = func() {
					if err := os.WriteFile(
						filepath.Join(item.Path, "selected.txt"), []byte("new staged version\n"), 0o600,
					); err != nil {
						t.Error(err)
						return
					}
					f.git(item.Path, "add", "selected.txt")
					if err := os.WriteFile(
						filepath.Join(item.Path, "selected.txt"),
						[]byte("reviewed\n"),
						0o600,
					); err != nil {
						t.Error(err)
					}
				}
			}
			// Invariant: deferred recovery cannot terminalize a live delivery's receipt.
			// Owner: worktree admission/recovery; canonical real Git managed delivery suite.
			var stopEntered <-chan struct{}
			var resumeStop func()
			if phase == "active-recovery" {
				entered, resume := make(chan struct{}), make(chan struct{})
				stopEntered = entered
				resumeStop = sync.OnceFunc(func() { close(resume) })
				t.Cleanup(resumeStop)
				caller.beforeStop = func() { close(entered); <-resume }
			}
			forge := newIntegrationHTTPForge(t)
			WithSessionGuard(caller)(f.service)
			WithManagedDeliverySessions(caller)(f.service)
			WithForge(forge)(f.service)
			plan, err := f.service.ExitPlanForPaths(
				t.Context(),
				f.workspace.ID,
				item.ID,
				[]string{"selected.txt"},
			)
			if err != nil {
				t.Fatal(err)
			}
			original := f.git(item.Path, "rev-parse", "HEAD")
			request := ExitActionRequest{
				Action:        ExitActionDeliver,
				DeliveryID:    "stable-intent",
				ExpectedHead:  original,
				Base:          " main ",
				Message:       "Reviewed managed delivery",
				Title:         "Managed delivery",
				Body:          "Reviewed",
				Draft:         true,
				IncludePaths:  []string{"selected.txt"},
				ExpectedScope: plan.CommitScope.Fingerprint,
			}
			// Invariant: fresh delivery rejects identical-tree HEAD replacement before publication.
			// Owner: worktree delivery; canonical real Git managed Submit/Recover suite.
			if phase == "head-race" {
				f.service.runner = &interceptingGitRunner{
					inner: f.runner,
					intercept: func(dir string, args []string) ([]byte, []byte, error, bool) {
						if len(args) > 1 && args[0] == gitLiteralPathspecs && args[1] == "commit" {
							tree := f.git(dir, "rev-parse", "HEAD^{tree}")
							replacement := f.git(dir, "commit-tree", tree, "-p", original, "-m", "External history")
							f.git(dir, "update-ref", "HEAD", replacement, original)
						}
						return nil, nil, nil, false
					},
				}
			}
			// Invariant: a lost connection keeps the reviewed intent, and a refused push ends it.
			// Owner: worktree delivery; canonical real Git managed Submit/replay suite.
			networkFailure, declined := phase == "unreachable" || phase == "lost-push", false
			switch phase {
			case "unreachable", "lost-push":
				var failed atomic.Bool
				f.service.runner = &interceptingGitRunner{
					inner: f.runner,
					intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
						command, stdout, status := "ls-remote", "", gitExitCodeError(128)
						if phase == "lost-push" {
							// Git writes this result when an HTTPS connection ends during the push.
							command, stdout, status = "push", "Done\n", gitExitCodeError(1)
						}
						if args[0] != command || failed.Swap(true) {
							return nil, nil, nil, false
						}
						return []byte(stdout), []byte("fatal: the remote end hung up unexpectedly\n"), status, true
					},
				}
			case "declined-by-remote", "declined-by-hook":
				declined = true
				hook := filepath.Join(remote, "hooks", "pre-receive")
				if phase == "declined-by-hook" {
					hook = filepath.Join(f.workspace.Root, ".git", "hooks", "pre-push")
				}
				if err := os.MkdirAll(filepath.Dir(hook), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			var opID string
			if phase == "submit" || phase == "active-recovery" || phase == "head-race" ||
				phase == "restaged" || phase == "ambiguous" || networkFailure || declined {
				if phase == "ambiguous" {
					forge.failNext.Store(true)
				}
				opID, err = f.service.SubmitManagedDelivery(
					t.Context(),
					f.workspace.ID,
					item.ID,
					caller.sessionID,
					request,
				)
				if err != nil {
					t.Fatal(err)
				}
				if phase == "active-recovery" {
					select {
					case <-stopEntered:
					case <-time.After(30 * time.Second):
						t.Fatal("live delivery did not reach its runtime boundary")
					}
					recoveryDone := make(chan error, 1)
					go func() { recoveryDone <- f.service.RecoverManagedDeliveries(t.Context()) }()
					select {
					case err := <-recoveryDone:
						if err != nil {
							t.Fatal(err)
						}
					case <-time.After(5 * time.Second):
						resumeStop()
						t.Fatal("recovery blocked on a live delivery's session fence")
					}
					running, err := f.store.ListRunningExitOperations(t.Context())
					if err != nil || len(running) != 1 || running[0].ID != opID {
						t.Fatalf("recovery changed live receipt: %#v error=%v", running, err)
					}
					resumeStop()
				}
			} else {
				tree, err := f.service.deliveryExpectedTree(t.Context(), *item, request.IncludePaths)
				if err != nil {
					t.Fatal(err)
				}
				storedRequest := request
				storedRequest.Base = "main"
				journal := &managedDeliveryJournal{
					Version:       1,
					OperationID:   "interrupted-op",
					SessionID:     caller.sessionID,
					Item:          *item,
					Request:       storedRequest,
					OriginalHead:  original,
					BaseHead:      original,
					Snapshot:      tree,
					ReviewedScope: plan.CommitScope,
					RemoteURLs:    []string{remote},
					Phase:         "prepared",
					Result:        ExitActionResult{OperationID: "interrupted-op", Action: ExitActionDeliver},
				}
				path, err := f.service.deliveryJournalPath(f.workspace.ID, item.ID, request.DeliveryID)
				if err != nil {
					t.Fatal(err)
				}
				operation := ExitOperation{
					ID:          "interrupted-op",
					ProfileID:   item.ProfileID,
					WorkspaceID: f.workspace.ID,
					WorktreeID:  item.ID,
					Action:      string(ExitActionDeliver),
					State:       "running",
					StartedAt:   time.Now(),
				}
				if err := f.store.InsertExitOperation(t.Context(), operation); err != nil {
					t.Fatal(err)
				}
				if phase == "restaged-recovery" || phase == "legacy-staged" ||
					phase == "staged-recovery" || phase == "staged-restaged" {
					f.git(item.Path, "add", "selected.txt")
					if phase != "restaged-recovery" {
						journal.Phase = deliveryPhaseCommitting
						journal.Tree = tree
					}
					if phase == "staged-recovery" || phase == "staged-restaged" {
						scope, err := f.service.selectedCommitScope(t.Context(), item.Path, request.IncludePaths)
						if err != nil {
							t.Fatal(err)
						}
						journal.StagedScope = scope.Fingerprint
						if phase == "staged-restaged" {
							if err := os.WriteFile(
								filepath.Join(item.Path, "selected.txt"), []byte("new staged version\n"), 0o600,
							); err != nil {
								t.Fatal(err)
							}
							f.git(item.Path, "add", "selected.txt")
							if err := os.WriteFile(
								filepath.Join(item.Path, "selected.txt"),
								[]byte("reviewed\n"),
								0o600,
							); err != nil {
								t.Fatal(err)
							}
						}
					}
				} else if phase == "committing" {
					journal.Phase = "committing"
					journal.Tree = tree
					f.git(item.Path, "add", "selected.txt")
					f.git(
						item.Path,
						"commit",
						"--only",
						"-m",
						request.Message+"\n\nCompozy-Delivery: "+request.DeliveryID,
						"--",
						"selected.txt",
					)
				} else if phase == "pushing" || phase == "pr" || phase == "completed" {
					if err := f.service.commitManagedDelivery(
						t.Context(),
						path,
						journal,
						operation,
					); err != nil {
						t.Fatal(err)
					}
					journal.Phase = phase
					if phase == "pr" || phase == "completed" {
						if _, err := f.service.pushManagedDelivery(t.Context(), journal); err != nil {
							t.Fatal(err)
						}
						if _, err := forge.CreatePR(
							t.Context(),
							ForgePRRequest{Head: item.Branch, Base: "main", HeadSHA: journal.Head, Draft: true},
						); err != nil {
							t.Fatal(err)
						}
					}
				} else if phase == "canceled" {
					journal.Phase = "canceled"
				}
				if err := saveDeliveryJournal(path, journal); err != nil {
					t.Fatal(err)
				}
				recovered := f.newService(f.runner)
				WithSessionGuard(caller)(recovered)
				WithManagedDeliverySessions(caller)(recovered)
				WithForge(forge)(recovered)
				if err := recovered.RecoverManagedDeliveries(t.Context()); err != nil {
					t.Fatal(err)
				}
				f.service = recovered
				current, err := readDeliveryJournal(path)
				if err != nil {
					t.Fatal(err)
				}
				opID = current.OperationID
			}
			if phase == "ambiguous" || networkFailure {
				waitForExitOperation(t, f.store, opID, "failed", 30*time.Second)
				f.service.exitMu.Lock()
				control := f.service.exits[opID]
				f.service.exitMu.Unlock()
				if control != nil {
					select {
					case <-control.done:
					case <-time.After(30 * time.Second):
						t.Fatal("failed delivery did not release its fence")
					}
				}
				path, err := f.service.deliveryJournalPath(f.workspace.ID, item.ID, request.DeliveryID)
				if err != nil {
					t.Fatal(err)
				}
				if networkFailure {
					stopped, err := readDeliveryJournal(path)
					if err != nil || stopped.Phase != deliveryPhasePushing {
						t.Fatalf("network failure journal=%#v error=%v, want a resumable push", stopped, err)
					}
					if _, err := f.service.SubmitManagedDelivery(
						t.Context(), f.workspace.ID, item.ID, caller.sessionID, request,
					); err != nil {
						t.Fatalf("SubmitManagedDelivery(same delivery ID) error = %v", err)
					}
				} else if err := f.service.RecoverManagedDeliveries(t.Context()); err != nil {
					t.Fatal(err)
				}
				current, err := readDeliveryJournal(path)
				if err != nil {
					t.Fatal(err)
				}
				opID = current.OperationID
			}
			terminal := "completed"
			if phase == "head-race" || phase == "restaged" || phase == "restaged-recovery" ||
				phase == "legacy-staged" || phase == "staged-restaged" || declined {
				terminal = "failed"
			}
			if phase == "canceled" {
				terminal = "canceled"
			}
			waitForExitOperation(t, f.store, opID, terminal, 30*time.Second)
			if terminal == "failed" {
				if phase != "head-race" && !declined && f.git(item.Path, "rev-parse", "HEAD") != original {
					t.Fatal("changed selected index was committed")
				}
				if phase == "restaged" || phase == "staged-restaged" {
					if got := f.git(item.Path, "show", ":selected.txt"); got != "new staged version" {
						t.Fatalf("unreviewed selected staged version overwritten: %q", got)
					}
				}
				if got := f.git(item.Path, "ls-remote", "--heads", "origin", "refs/heads/"+item.Branch); got != "" {
					t.Fatalf("unexpected history published: %q", got)
				}
				if forge.creates.Load() != 0 {
					t.Fatal("unexpected history created PR")
				}
				path, err := f.service.deliveryJournalPath(f.workspace.ID, item.ID, request.DeliveryID)
				if err != nil {
					t.Fatal(err)
				}
				journal, err := readDeliveryJournal(path)
				if err != nil || journal.Phase != exitStepFailed {
					t.Fatalf("non-retryable failure journal=%#v error=%v", journal, err)
				}
				f.service.exitMu.Lock()
				control := f.service.exits[opID]
				f.service.exitMu.Unlock()
				if control != nil {
					select {
					case <-control.done:
					case <-time.After(30 * time.Second):
						t.Fatal("delivery cleanup did not complete")
					}
				}
				stops := caller.stops.Load()
				caller.mu.Lock()
				caller.active = true
				caller.mu.Unlock()
				if err := f.service.RecoverManagedDeliveries(t.Context()); err != nil {
					t.Fatal(err)
				}
				if _, err := f.service.SubmitManagedDelivery(t.Context(), f.workspace.ID,
					item.ID, caller.sessionID, request); !errors.Is(err, ErrExitActionInvalid) {
					t.Fatalf("failed intent replay error=%v", err)
				}
				if caller.stops.Load() != stops {
					t.Fatal("terminal failure stopped resumed caller")
				}
				return
			}
			if phase == "canceled" {
				if got := f.git(item.Path, "rev-parse", "HEAD"); got != original {
					t.Fatal("canceled delivery committed")
				}
				if forge.creates.Load() != 0 {
					t.Fatal("canceled delivery created PR")
				}
				return
			}
			head := f.git(item.Path, "rev-parse", "HEAD")
			if got := f.git(item.Path, "rev-list", "--count", original+"..HEAD"); got != "1" {
				t.Fatalf("delivery commits=%q", got)
			}
			if got := f.git(
				item.Path,
				"ls-remote",
				"--heads",
				"origin",
				"refs/heads/"+item.Branch,
			); got != head+"\trefs/heads/"+item.Branch {
				t.Fatalf("published branch=%q", got)
			}
			if got := f.git(
				item.Path,
				"diff-tree",
				"--no-commit-id",
				"--name-only",
				"-r",
				"HEAD",
			); got != "selected.txt" {
				t.Fatalf("published paths=%q", got)
			}
			if got := f.git(item.Path, "show", ":private.txt"); got != privateIndex {
				t.Fatal("outsider staging changed")
			}
			if forge.creates.Load() != 1 {
				t.Fatalf("PR create count=%d", forge.creates.Load())
			}
			if phase == "submit" {
				if caller.stops.Load() != 1 {
					t.Fatalf("caller stops=%d", caller.stops.Load())
				}
				// Normalization and completed receipt retries perform no effects.
				repeated, err := f.service.SubmitManagedDelivery(
					t.Context(),
					f.workspace.ID,
					item.ID,
					caller.sessionID,
					request,
				)
				if err != nil {
					t.Fatal(err)
				}
				if repeated != opID || forge.creates.Load() != 1 || caller.stops.Load() != 1 {
					t.Fatal("completed retry repeated effects")
				}
			}
		})
	}
}

type integrationDeliveryCaller struct {
	mu                                 sync.Mutex
	active, fenced                     bool
	sessionID, workspaceID, worktreeID string
	stops                              atomic.Int64
	beforeStop                         func()
}

func (c *integrationDeliveryCaller) HasActiveSession(context.Context, string, string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active, nil
}

func (c *integrationDeliveryCaller) ActiveSessionWorktrees(context.Context) (map[string]bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return map[string]bool{c.worktreeID: c.active}, nil
}

func (c *integrationDeliveryCaller) AcquireDeliveryFence(
	_ context.Context,
	workspace, worktree, caller string,
) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fenced || caller != c.sessionID || workspace != c.workspaceID || worktree != c.worktreeID {
		return nil, ErrSessionActive
	}
	c.fenced = true
	return sync.OnceFunc(func() { c.mu.Lock(); c.fenced = false; c.mu.Unlock() }), nil
}
func (c *integrationDeliveryCaller) StopDeliverySession(_ context.Context, caller string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if caller != c.sessionID {
		return ErrSessionActive
	}
	if c.active {
		if c.beforeStop != nil {
			c.beforeStop()
		}
		c.stops.Add(1)
	}
	c.active = false
	return nil
}

type integrationHTTPForge struct {
	url      string
	creates  atomic.Int64
	failNext atomic.Bool
}

func newIntegrationHTTPForge(t *testing.T) *integrationHTTPForge {
	t.Helper()
	fixture := &integrationHTTPForge{}
	var mu sync.Mutex
	status := ForgeStatus{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var request ForgePRRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			fixture.creates.Add(1)
			number := 42
			draft := request.Draft
			state := "open"
			status = ForgeStatus{
				Head:     request.Head,
				Base:     request.Base,
				HeadSHA:  request.HeadSHA,
				Draft:    &draft,
				PRNumber: &number,
				PRState:  &state,
				PRURL:    "https://github.com/acme/repo/pull/42",
				Provider: "github",
			}
			if fixture.failNext.Swap(false) {
				http.Error(w, "ambiguous provider response", http.StatusBadGateway)
				return
			}
			if err := json.NewEncoder(w).
				Encode(ForgePRResult{Status: "created", Number: number, URL: status.PRURL}); err != nil {
				t.Error(err)
			}
			return
		}
		if err := json.NewEncoder(w).Encode(status); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	fixture.url = server.URL
	return fixture
}
func (f *integrationHTTPForge) Capabilities(context.Context, []string) (*ForgeCapabilities, error) {
	return &ForgeCapabilities{Provider: "github", SupportsDraft: true, DefaultBranch: "main"}, nil
}
func (f *integrationHTTPForge) Status(ctx context.Context, request ForgeStatusRequest) (*ForgeStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var status ForgeStatus
	err = json.NewDecoder(response.Body).Decode(&status)
	return &status, err
}
func (f *integrationHTTPForge) CreatePR(ctx context.Context, request ForgePRRequest) (*ForgePRResult, error) {
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.url, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("forge HTTP status %d", response.StatusCode)
	}
	var created ForgePRResult
	err = json.NewDecoder(response.Body).Decode(&created)
	return &created, err
}

// Invariant: isolated runs start from a pinned commit and count work against that commit.
// Owner: worktree service; canonical real Git suite (UT-050, UT-051, UT-039).
func TestIsolatedRunBaseIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should pin the requested base and preserve ahead count when the ref moves", func(t *testing.T) {
		t.Parallel()
		f := newRealGitFixture(t)
		base := f.git(f.workspace.Root, "rev-parse", "HEAD")
		f.git(f.workspace.Root, "commit", "--allow-empty", "-m", "second")
		f.git(f.workspace.Root, "commit", "--allow-empty", "-m", "third")
		wt, err := f.service.MaterializeForRun(
			t.Context(),
			f.workspace.ID,
			RunWorktreeRequest{
				ProfileID: testWorktreeProfileID,
				TaskSlug:  "Isolated",
				RunID:     "sub-isolated",
				BaseRef:   base,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.git(wt.Path, "rev-parse", "HEAD"); got != base || wt.CreatedHead != base {
			t.Fatalf("head=%s created=%s base=%s", got, wt.CreatedHead, base)
		}
		f.git(wt.Path, "commit", "--allow-empty", "-m", "child one")
		f.git(wt.Path, "commit", "--allow-empty", "-m", "child two")
		f.git(f.workspace.Root, "commit", "--allow-empty", "-m", "moving base")
		ahead, err := f.service.CommitsAheadOf(t.Context(), f.workspace.ID, wt.ID, base)
		if err != nil || ahead != 2 {
			t.Fatalf("ahead=%d err=%v", ahead, err)
		}
		if _, err := f.service.CommitsAheadOf(t.Context(), f.workspace.ID, wt.ID, "missing-ref"); err == nil {
			t.Fatal("unreadable base was treated as zero commits")
		}
	})
}

func newCloneIntegrationFixture(t *testing.T) (*realGitFixture, *lockedLogBuffer) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("clone path requires macOS or Linux")
	}
	f := newCleanWorktreeFixture(t)
	f.service.cloneFile = copyCloneFixture
	logs := &lockedLogBuffer{}
	f.service.logger = slog.New(slog.NewJSONHandler(logs, nil))
	return f, logs
}

func copyCloneFixture(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		return err
	}
	old := time.Unix(1000000000, 0)
	return os.Chtimes(dst, old, old)
}

func createCloneFixture(t *testing.T, f *realGitFixture, name, donor string) *Worktree {
	t.Helper()
	item, err := f.service.Create(
		t.Context(),
		f.workspace.ID,
		CreateOptions{ProfileID: testWorktreeProfileID, Name: name, DonorPath: donor},
	)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func createPlainReference(t *testing.T, f *realGitFixture, logs *lockedLogBuffer, name, base string) *Worktree {
	t.Helper()
	settings := f.settings
	settings.CloneCheckouts = false
	f.service.Reconfigure(settings, f.worktreesRoot)
	defer f.service.Reconfigure(f.settings, f.worktreesRoot)
	item, err := f.service.Create(
		t.Context(),
		f.workspace.ID,
		CreateOptions{ProfileID: testWorktreeProfileID, Name: name, BaseRef: base},
	)
	if err != nil {
		t.Fatal(err)
	}
	requireCheckoutEvent(t, logs, item.ID, "git", "disabled")
	return item
}

func writeCloneFixture(t *testing.T, root, path, content string, mode os.FileMode) {
	t.Helper()
	target := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, mode); err != nil {
		t.Fatal(err)
	}
}

func assertCloneTrees(t *testing.T, f *realGitFixture, left, right string) {
	t.Helper()
	leftPaths := f.git(left, "ls-files", "-z")
	if rightPaths := f.git(right, "ls-files", "-z"); leftPaths != rightPaths {
		t.Fatalf("checkout paths differ: %q != %q", leftPaths, rightPaths)
	}
	for path := range strings.SplitSeq(leftPaths, "\x00") {
		if path == "" {
			continue
		}
		a, err := os.Lstat(filepath.Join(left, path))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Lstat(filepath.Join(right, path))
		if err != nil {
			t.Fatal(err)
		}
		if a.Mode() != b.Mode() {
			t.Fatalf("mode %s: %v != %v", path, a.Mode(), b.Mode())
		}
		if a.IsDir() {
			continue
		}
		if a.Mode()&os.ModeSymlink != 0 {
			x, err := os.Readlink(filepath.Join(left, path))
			if err != nil {
				t.Fatal(err)
			}
			y, err := os.Readlink(filepath.Join(right, path))
			if err != nil {
				t.Fatal(err)
			}
			if x != y {
				t.Fatalf("symlink %s", path)
			}
		} else {
			x, err := os.ReadFile(filepath.Join(left, path))
			if err != nil {
				t.Fatal(err)
			}
			y, err := os.ReadFile(filepath.Join(right, path))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(x, y) {
				t.Fatalf("bytes %s", path)
			}
		}
	}
	if status := f.git(right, "status", "--porcelain"); status != "" {
		t.Fatalf("status=%s", status)
	}
}

func trackHashedClones(f *realGitFixture) map[string]os.FileInfo {
	var mu sync.Mutex
	files := make(map[string]os.FileInfo)
	f.service.hashClone = func(ctx context.Context, file *os.File, size int64) ([]byte, error) {
		info, err := file.Stat()
		if err != nil {
			return nil, err
		}
		mu.Lock()
		files[file.Name()] = info
		mu.Unlock()
		return hashClone(ctx, file, size)
	}
	return files
}

func assertSharedFiles(t *testing.T, files map[string]os.FileInfo, count int, started time.Time) {
	t.Helper()
	if len(files) != count {
		t.Fatalf("hashed %d files, want %d", len(files), count)
	}
	var modified time.Time
	for path, original := range files {
		info, err := os.Stat(path)
		if err != nil || !os.SameFile(original, info) || !info.ModTime().Equal(original.ModTime()) {
			t.Fatalf("clone replaced: %s %v %v", path, info, err)
		}
		if info.ModTime().Before(started) || (!modified.IsZero() && !info.ModTime().Equal(modified)) {
			t.Fatalf("mtime of %s = %v, start = %v, shared time = %v", path, info.ModTime(), started, modified)
		}
		modified = info.ModTime()
	}
}

func TestCloneCheckoutIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should omit hook overrides for a symlinked workspace root", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		alias := filepath.Join(t.TempDir(), "repository")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		hookLog := filepath.Join(t.TempDir(), "hook-log")
		writeCloneFixture(t, root, ".git/hooks/post-checkout",
			"#!/bin/sh\nprintf '%s\\n' \"$PWD\" >> '"+hookLog+"'\n", 0o755)
		hookCalls := 0
		runner := &cloneCommandRunner{RealGitRunner: f.runner}
		runner.before = func(_ context.Context, _ string, args []string) error {
			if !strings.Contains(strings.Join(args, " "), "hook run --ignore-missing post-checkout") {
				return nil
			}
			hookCalls++
			for _, arg := range args {
				if strings.HasPrefix(arg, "core.hooksPath=") {
					t.Errorf("unexpected hook override: %s", arg)
				}
			}
			return nil
		}
		f.workspace.Root = alias
		f.service = f.newService(runner)
		f.service.cloneFile = copyCloneFixture
		cloned := createCloneFixture(t, f, "AliasHooks", alias)
		if hookCalls != 1 {
			t.Fatalf("hook calls = %d, want 1", hookCalls)
		}
		assertFileContent(t, hookLog, cloned.Path+"\n")
	})

	t.Run("Should use the absolute hook path configured only for the root branch", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		hooks := filepath.Join(t.TempDir(), "hooks ")
		hookLog := filepath.Join(t.TempDir(), "hook-log")
		writeCloneFixture(t, hooks, "post-checkout",
			"#!/bin/sh\nprintf '%s\\n' \"$PWD\" >> '"+hookLog+"'\n", 0o755)
		include := filepath.Join(t.TempDir(), "root-hooks")
		if err := os.WriteFile(include, []byte("[core]\nhooksPath = \""+hooks+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		branch := f.git(root, "symbolic-ref", "--short", "HEAD")
		f.git(root, "config", "includeIf.onbranch:"+branch+".path", include)
		plain := createPlainReference(t, f, logs, "HookPlain", "")
		cloned := createCloneFixture(t, f, "HookCloned", root)
		requireCheckoutEvent(t, logs, cloned.ID, "clone", "")
		raw, err := os.ReadFile(hookLog)
		if err != nil {
			t.Fatal(err)
		}
		expected := plain.Path + "\n" + cloned.Path + "\n"
		if string(raw) != expected {
			t.Fatalf("hook log = %q, want %q", raw, expected)
		}
	})

	t.Run("Should match Git conversions modes submodules and hooks", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		for path, content := range map[string]string{"nested/file": "nested\n", "empty": "", "exec": "#!/bin/sh\n", "filtered": "filter\n", "ident": "$Id$\n", "encoded": "encoded\n", "crlf": "line\n"} {
			writeCloneFixture(t, root, path, content, 0o644)
		}
		if err := os.Chmod(filepath.Join(root, "exec"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("nested/file", filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		writeCloneFixture(
			t,
			root,
			".gitattributes",
			"filtered filter=fixture\nident ident\nencoded working-tree-encoding=UTF-16LE\ncrlf eol=crlf\n",
			0o644,
		)
		writeCloneFixture(t, root, ".gitignore", ".env\n.hooks/\n", 0o644)
		writeCloneFixture(
			t,
			root,
			".gitmodules",
			"[submodule \"module\"]\npath = module\nurl = https://example.invalid/module.git\n",
			0o644,
		)
		// The clean command reverses smudge. Otherwise plain Git also reports the file as modified.
		f.git(root, "config", "filter.fixture.clean", "sed s/smudged/filter/")
		f.git(root, "config", "filter.fixture.smudge", "sed s/filter/smudged/")
		// Add the encoding fixture as UTF-16LE, then restore raw donor bytes.
		writeCloneFixture(t, root, "encoded", "e\x00n\x00c\x00o\x00d\x00e\x00d\x00\n\x00", 0o644)
		f.git(root, "add", ".")
		f.git(root, "commit", "-m", "clone fixture")
		head := f.git(root, "rev-parse", "HEAD")
		f.git(root, "update-index", "--add", "--cacheinfo", "160000,"+head+",module")
		f.git(root, "commit", "-m", "gitlink")
		f.git(root, "config", "submodule.recurse", "true")
		writeCloneFixture(t, root, "encoded", "encoded\n", 0o644)
		hookLog := filepath.Join(t.TempDir(), "hooks")
		writeCloneFixture(
			t,
			root,
			".hooks/post-checkout",
			"#!/bin/sh\nprintf '%s %s %s %s\\n' \"$1\" \"$2\" \"$3\" \"$PWD\" >> '"+hookLog+"'\n",
			0o755,
		)
		f.git(root, "config", "core.hooksPath", ".hooks")
		plain := createPlainReference(t, f, logs, "Plain", "")
		files := trackHashedClones(f)
		started := time.Now()
		cloned := createCloneFixture(t, f, "Cloned", filepath.Join(root, "nested"))
		requireCheckoutEvent(t, logs, cloned.ID, "clone", "")
		assertCloneTrees(t, f, plain.Path, cloned.Path)
		expected := len(strings.Split(f.git(root, "ls-files", "-z"), "\x00")) - 1 - 4 - 2
		if !strings.Contains(logs.String(), fmt.Sprintf(`"cloned_files":%d`, expected)) {
			t.Fatal(logs.String())
		}
		if files[filepath.Join(cloned.Path, "nested/file")] == nil {
			t.Fatal("Git replaced nested/file")
		}
		assertSharedFiles(t, files, expected, started)
		hooks, err := os.ReadFile(hookLog)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(hooks)), "\n")
		if len(lines) != 2 {
			t.Fatalf("hooks=%s", hooks)
		}
		for i, item := range []*Worktree{plain, cloned} {
			if !strings.HasSuffix(lines[i], item.Path) {
				t.Fatalf("hook cwd=%s", lines[i])
			}
		}
		if strings.TrimSuffix(lines[0], plain.Path) != strings.TrimSuffix(lines[1], cloned.Path) {
			t.Fatalf("hook args=%s", hooks)
		}
		writeCloneFixture(t, root, ".hooks/post-checkout", "#!/bin/sh\nexit 3\n", 0o755)
		for i, donor := range []string{"", root} {
			name := fmt.Sprintf("hook-failure-%d", i)
			settings := f.settings
			settings.CloneCheckouts = donor != ""
			f.service.Reconfigure(settings, f.worktreesRoot)
			var adds [][]string
			f.service.runner = &cloneCommandRunner{
				RealGitRunner: f.runner,
				before: func(_ context.Context, _ string, args []string) error {
					if len(args) >= 2 && args[0] == "worktree" && args[1] == "add" {
						adds = append(adds, slices.Clone(args))
					}
					return nil
				},
			}
			before := strings.Count(logs.String(), "worktree checkout ready")
			_, err := f.service.Create(
				t.Context(),
				f.workspace.ID,
				CreateOptions{ProfileID: testWorktreeProfileID, Name: name, DonorPath: donor},
			)
			if len(adds) != 1 || slices.Contains(adds[0], "--no-checkout") != (donor != "") ||
				strings.Count(logs.String(), "worktree checkout ready") != before {
				t.Fatalf("hook failure: adds=%v logs=%s", adds, logs.String())
			}
			exitErr, ok := errors.AsType[*exec.ExitError](err)
			if !ok || exitErr.ExitCode() != 3 {
				t.Fatalf("hook error = %v, want exit code 3", err)
			}
			if listing := f.git(root, "worktree", "list", "--porcelain"); strings.Contains(listing, name) {
				t.Fatal(listing)
			}
			if branches := f.git(root, "branch", "--list", name); branches != "" {
				t.Fatal(branches)
			}
		}
	})
	t.Run("Should reject a symlink when opening a clone", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			t.Skip("no-follow clone open requires macOS or Linux")
		}
		root := t.TempDir()
		source := filepath.Join(root, "source")
		link := filepath.Join(root, "link")
		writeCloneFixture(t, root, "source", "committed\n", 0o600)
		if err := os.Symlink(source, link); err != nil {
			t.Fatal(err)
		}
		file, err := openCloneFile(link)
		if file != nil {
			if closeErr := file.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		}
		if !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("clone open error = %v, want ELOOP", err)
		}
		info, err := os.Stat(source)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("source mode changed: %v", err)
		}
		assertFileContent(t, source, "committed\n")
	})
	t.Run("Should keep donor modes when a clone becomes a symlink", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		for _, path := range []string{"linked", "private"} {
			writeCloneFixture(t, root, path, "committed\n", 0o644)
		}
		f.git(root, "add", ".")
		f.git(root, "commit", "-m", "symlink race fixture")
		plain := createPlainReference(t, f, logs, "Plain", "")
		private := filepath.Join(root, "private")
		if err := os.Chmod(private, 0o600); err != nil {
			t.Fatal(err)
		}
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(src) == "linked" {
				return os.Symlink(private, dst)
			}
			return copyCloneFixture(src, dst)
		}
		cloned := createCloneFixture(t, f, "Symlink", root)
		requireCheckoutEvent(t, logs, cloned.ID, "clone", "")
		assertCloneTrees(t, f, plain.Path, cloned.Path)
		assertFileContent(t, private, "committed\n")
		info, err := os.Lstat(private)
		if err != nil || info.Mode() != 0o600 {
			t.Fatalf("donor file changed: %v %v", info, err)
		}
	})
	t.Run("Should use child branch conversion settings", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		writeCloneFixture(t, root, "line.txt", "line\n", 0o644)
		f.git(root, "add", "line.txt")
		f.git(root, "commit", "-m", "line conversion")
		include := filepath.Join(t.TempDir(), "child-config")
		if err := os.WriteFile(include, []byte("[core]\nautocrlf = true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.git(root, "config", "includeIf.onbranch:child*.path", include)
		plain := createPlainReference(t, f, logs, "child-plain", "")
		cloned := createCloneFixture(t, f, "child-cloned", root)
		requireCheckoutEvent(t, logs, cloned.ID, "git", "line_endings")
		assertCloneTrees(t, f, plain.Path, cloned.Path)
		assertFileContent(t, filepath.Join(cloned.Path, "line.txt"), "line\r\n")
		if !strings.Contains(logs.String(), `"reason":"line_endings"`) {
			t.Fatal(logs.String())
		}
	})

	t.Run("Should reject changed clone bytes and preserve donor state", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		for _, path := range []string{"edited", "deleted", "exec", "private", "readonly", "corrupt"} {
			writeCloneFixture(t, root, path, "committed\n", 0o644)
		}
		writeCloneFixture(t, root, "redirected/nested/file", "committed\n", 0o644)
		f.git(root, "add", ".")
		f.git(root, "commit", "-m", "donor fixture")
		plain := createPlainReference(t, f, logs, "Plain", "")
		writeCloneFixture(t, root, "edited", "changed\n", 0o644)
		if err := os.Remove(filepath.Join(root, "deleted")); err != nil {
			t.Fatal(err)
		}
		for path, mode := range map[string]os.FileMode{"exec": 0o755, "private": 0o600, "readonly": 0o444} {
			if err := os.Chmod(filepath.Join(root, path), mode); err != nil {
				t.Fatal(err)
			}
		}
		writeCloneFixture(t, root, "untracked", "private", 0o600)
		redirected := filepath.Join(root, "redirected")
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.Rename(redirected, outside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, redirected); err != nil {
			t.Fatal(err)
		}
		index := filepath.Join(root, ".git/index")
		before, err := os.ReadFile(index)
		if err != nil {
			t.Fatal(err)
		}
		f.service.cloneFile = func(src, dst string) error {
			if strings.Contains(filepath.ToSlash(src), "/redirected/") {
				t.Errorf("cloned a file behind a symlinked donor directory: %s", src)
			}
			if err := copyCloneFixture(src, dst); err != nil {
				return err
			}
			if filepath.Base(src) == "corrupt" {
				return os.WriteFile(dst, []byte("wrong bytes"), 0o600)
			}
			return nil
		}
		cloned := createCloneFixture(t, f, "Changed", root)
		requireCheckoutEvent(t, logs, cloned.ID, "clone", "")
		assertCloneTrees(t, f, plain.Path, cloned.Path)
		after, err := os.ReadFile(index)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("donor index changed: %v", err)
		}
		assertFileContent(t, filepath.Join(root, "edited"), "changed\n")
		assertFileContent(t, filepath.Join(root, "corrupt"), "committed\n")
		for path, mode := range map[string]os.FileMode{"exec": 0o755, "private": 0o600, "readonly": 0o444} {
			info, err := os.Stat(filepath.Join(root, path))
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("donor mode %s: %v", path, err)
			}
		}
		for _, path := range []string{"untracked", ".env"} {
			if _, err := os.Stat(filepath.Join(cloned.Path, path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("extra path %s", path)
			}
		}
	})
	t.Run("Should retain accepted files after cloning becomes unavailable", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		for i := range 12 {
			writeCloneFixture(t, root, fmt.Sprintf("file%d", i), "content", 0o644)
		}
		f.git(root, "add", ".")
		f.git(root, "commit", "-m", "partial fixture")
		var calls atomic.Int64
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(dst) == "probe" {
				return copyCloneFixture(src, dst)
			}
			if calls.Add(1) > 3 {
				return syscall.EXDEV
			}
			return copyCloneFixture(src, dst)
		}
		files := trackHashedClones(f)
		started := time.Now()
		cloned := createCloneFixture(t, f, "Partial", root)
		if !strings.Contains(logs.String(), `"cloned_files":3`) {
			t.Fatal(logs.String())
		}
		if status := f.git(cloned.Path, "status", "--porcelain"); status != "" {
			t.Fatal(status)
		}
		assertSharedFiles(t, files, 3, started)
	})
	t.Run("Should give shared files one checkout time and detect an immediate edit", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		files := trackHashedClones(f)
		started := time.Now()
		item := createCloneFixture(t, f, "Times", f.workspace.Root)
		assertSharedFiles(t, files, 2, started)
		if diff := f.git(item.Path, "diff-files"); diff != "" {
			t.Fatal(diff)
		}
		if err := os.WriteFile(filepath.Join(item.Path, "README.md"), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if status := f.git(item.Path, "status", "--porcelain"); strings.TrimSpace(status) != "M README.md" {
			t.Fatalf("status after edit = %q", status)
		}
	})
	t.Run("Should reject a same-size edit between stat reads", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		var edited atomic.Bool
		f.service.hashClone = func(ctx context.Context, file *os.File, size int64) ([]byte, error) {
			digest, err := hashClone(ctx, file, size)
			if err == nil && filepath.Base(file.Name()) == "README.md" {
				err = os.WriteFile(file.Name(), []byte("changed\n"), 0o644)
				edited.Store(err == nil)
			}
			return digest, err
		}
		item := createCloneFixture(t, f, "Edit", f.workspace.Root)
		if !edited.Load() || !strings.Contains(logs.String(), `"git_files":1`) {
			t.Fatal(logs.String())
		}
		assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
		if status := f.git(item.Path, "status", "--porcelain"); status != "" {
			t.Fatal(status)
		}
	})
	t.Run("Should remove only an owned index lock and complete with Git", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		f.service.renameIndex = func(from, to string) error {
			if _, err := os.Stat(from); err != nil {
				t.Error(err)
			}
			return os.ErrPermission
		}
		item := createCloneFixture(t, f, "IndexFailure", f.workspace.Root)
		if _, err := os.Stat(filepath.Join(item.GitDir, "index.lock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lock remains: %v", err)
		}
		if status := f.git(item.Path, "status", "--porcelain"); status != "" {
			t.Fatal(status)
		}
		if !strings.Contains(logs.String(), `"reason":"clone_failed"`) {
			t.Fatal(logs.String())
		}
	})
	t.Run("Should keep the initialization lock through reset", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		observed := false
		f.service.runner = &cloneCommandRunner{
			RealGitRunner: f.runner,
			before: func(ctx context.Context, dir string, args []string) error {
				if len(args) > 0 && args[0] == "reset" {
					observed = true
					if listing := f.git(
						f.workspace.Root,
						"worktree",
						"list",
						"--porcelain",
					); !strings.Contains(
						listing,
						"locked initializing",
					) {
						t.Error(listing)
					}
				}
				return nil
			},
		}
		item := createCloneFixture(t, f, "Locked", f.workspace.Root)
		if !observed {
			t.Fatal("reset was not observed")
		}
		if listing := f.git(
			f.workspace.Root,
			"worktree",
			"list",
			"--porcelain",
		); strings.Contains(
			listing,
			"locked initializing",
		) {
			t.Fatal(listing)
		}
		if status := f.git(item.Path, "status", "--porcelain"); status != "" {
			t.Fatal(status)
		}
	})
	t.Run("Should recover a locked partial clone after restart", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		path := filepath.Join(f.worktreesRoot, "crashed-clone")
		f.git(f.workspace.Root, "branch", "crashed-clone", "HEAD")
		f.git(
			f.workspace.Root,
			"worktree",
			"add",
			"--no-checkout",
			"--lock",
			"--reason",
			gitAddLockReason,
			path,
			"crashed-clone",
		)
		f.git(path, "-c", "index.version=2", "read-tree", "HEAD")
		writeCloneFixture(t, path, "README.md", "partial", 0o600)
		gitDir := f.git(path, "rev-parse", "--absolute-git-dir")
		now := time.Unix(1000000000, 0)
		item := Worktree{
			ID:            "wt-crashed-clone",
			WorkspaceID:   f.workspace.ID,
			Name:          "crashed-clone",
			Branch:        "crashed-clone",
			Path:          path,
			GitDir:        gitDir,
			State:         StatePending,
			PendingPhase:  PhaseCheckout,
			Origin:        OriginManual,
			SetupState:    SetupNone,
			BaseRef:       "main",
			CreatedBranch: true,
			CreatedHead:   f.git(path, "rev-parse", "HEAD"),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := f.store.Insert(t.Context(), item); err != nil {
			t.Fatal(err)
		}
		recovered := f.newService(f.runner)
		if err := recovered.RecoverCreations(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{path, gitDir} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("retained %s: %v", path, err)
			}
		}
		if branches := f.git(f.workspace.Root, "branch", "--list", "crashed-clone"); branches != "" {
			t.Fatal(branches)
		}
	})

	t.Run("Should roll back a canceled clone checkout", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		checkoutPath := filepath.Join(f.worktreesRoot, "canceled-clone-checkout")
		var active atomic.Int64
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(dst) == "probe" {
				return copyCloneFixture(src, dst)
			}
			active.Add(1)
			defer active.Add(-1)
			if listing := f.git(
				f.workspace.Root,
				"worktree",
				"list",
				"--porcelain",
			); !strings.Contains(
				listing,
				"locked initializing",
			) {
				t.Error(listing)
			}
			cancel()
			return copyCloneFixture(src, dst)
		}
		rollbacks := 0
		f.service.runner = &cloneCommandRunner{
			RealGitRunner: f.runner,
			before: func(_ context.Context, _ string, args []string) error {
				if slices.Contains(args, "worktree") && slices.Contains(args, "remove") {
					rollbacks++
					if count := active.Load(); count != 0 {
						t.Errorf("active workers at rollback = %d, want 0", count)
					}
				}
				return nil
			},
		}
		_, err := f.service.Create(
			ctx,
			f.workspace.ID,
			CreateOptions{
				ProfileID: testWorktreeProfileID,
				Name:      "CanceledClone",
				Path:      checkoutPath,
				DonorPath: f.workspace.Root,
			},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel error=%v", err)
		}
		if _, statErr := os.Stat(checkoutPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("checkout remains after cancellation: %v", statErr)
		}
		if rollbacks != 1 {
			t.Fatalf("checkout rollbacks = %d, want 1", rollbacks)
		}
		if active.Load() != 0 {
			t.Fatal("workers still active")
		}
		if listing := f.git(
			f.workspace.Root,
			"worktree",
			"list",
			"--porcelain",
		); strings.Contains(
			listing,
			"canceledclone",
		) {
			t.Fatal(listing)
		}
		if branches := f.git(f.workspace.Root, "branch", "--list", "canceledclone"); branches != "" {
			t.Fatal(branches)
		}
	})
}

func createAtCommit(t *testing.T, f *realGitFixture, name, base string) *Worktree {
	t.Helper()
	item, err := f.service.Create(
		t.Context(),
		f.workspace.ID,
		CreateOptions{ProfileID: testWorktreeProfileID, Name: name, BaseRef: base},
	)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func requireNearest(t *testing.T, logs *lockedLogBuffer, id string, changed, git int) {
	t.Helper()
	event := requireCheckoutEvent(t, logs, id, "clone", "")
	if event.Donor != "nearest" || *event.Changed != changed || *event.Git != git {
		t.Fatalf("want nearest with %d changed and %d Git files: %s", changed, git, logs.String())
	}
}

func TestNearestCheckoutIntegration(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"adopted donor", "failed probe", "missing folder"} {
		t.Run("Should match Git for the "+scenario, func(t *testing.T) {
			t.Parallel()
			f, logs := newCloneIntegrationFixture(t)
			root := f.workspace.Root
			addFiles := func(name, base string, first, last int) string {
				t.Helper()
				path := filepath.Join(t.TempDir(), name)
				f.git(root, "worktree", "add", "-b", name, path, base)
				for i := first; i < last; i++ {
					writeCloneFixture(t, path, fmt.Sprintf("file-%02d", i), fmt.Sprintf("%d\n", i), 0o644)
				}
				f.git(path, "add", ".")
				f.git(path, "commit", "-m", name)
				return path
			}
			addFiles("second", "main", 0, 30)
			nearest := addFiles("first", "second", 30, 37)
			temporary := addFiles("target", "first", 37, 40)
			f.git(root, "worktree", "remove", temporary)
			donor, err := f.service.Adopt(t.Context(), testWorktreeProfileID, f.workspace.ID, nearest)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(donor.GitDir, "index"))
			if err != nil {
				t.Fatal(err)
			}
			changed := 3
			var failed atomic.Bool
			switch scenario {
			case "failed probe":
				changed = 10
				f.service.cloneFile = func(src, dst string) error {
					if filepath.Base(dst) == "probe" && filepath.Dir(src) == donor.Path {
						failed.Store(true)
						return syscall.EIO
					}
					return copyCloneFixture(src, dst)
				}
			case "missing folder":
				changed = 10
				if err := os.RemoveAll(nearest); err != nil {
					t.Fatal(err)
				}
			}
			cloned := createAtCommit(t, f, "subject", "target")
			requireNearest(t, logs, cloned.ID, changed, changed)
			if scenario == "failed probe" && !failed.Load() {
				t.Fatal("did not probe the nearest checkout")
			}
			plain := createPlainReference(t, f, logs, "reference", "target")
			assertCloneTrees(t, f, plain.Path, cloned.Path)
			if scenario != "missing folder" {
				after, err := os.ReadFile(filepath.Join(donor.GitDir, "index"))
				if err != nil || !bytes.Equal(after, before) {
					t.Fatalf("donor index changed: %v", err)
				}
				if status := f.git(nearest, "status", "--porcelain"); status != "" {
					t.Fatal(status)
				}
				for i := range 37 {
					assertFileContent(t, filepath.Join(nearest, fmt.Sprintf("file-%02d", i)), fmt.Sprintf("%d\n", i))
				}
			}
		})
	}
	t.Run("Should use the main checkout for an exact match and honor a supplied donor", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		exact := createCloneFixture(t, f, "exact", "")
		requireNearest(t, logs, exact.ID, 0, 0)
		caller := createCloneFixture(t, f, "caller", exact.Path)
		event := requireCheckoutEvent(t, logs, caller.ID, "clone", "")
		if event.Donor != "caller" || event.Changed != nil || *event.Cloned != 2 || *event.Git != 0 {
			t.Fatal(logs.String())
		}
		plain := createPlainReference(t, f, logs, "reference", "main")
		assertCloneTrees(t, f, plain.Path, exact.Path)
		assertCloneTrees(t, f, plain.Path, caller.Path)
	})
	t.Run("Should share files with the parent of an empty commit", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		target := f.emptyCommit("HEAD", "same tree")
		item := createAtCommit(t, f, "empty", target)
		requireNearest(t, logs, item.ID, 0, 0)
		if got := f.git(item.Path, "rev-parse", "HEAD"); got != target {
			t.Fatalf("HEAD=%s want %s", got, target)
		}
	})
	t.Run("Should let Git write all files if the branch moves during the probe", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		prior := f.git(root, "rev-parse", "HEAD")
		for i := range 5 {
			writeCloneFixture(t, root, fmt.Sprintf("extra-%d", i), "extra", 0o644)
		}
		f.git(root, "add", ".")
		f.git(root, "commit", "-m", "distant tree")
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(dst) != "probe" {
				t.Errorf("attempted to share %s after branch move", src)
				return syscall.EIO
			}
			f.git(root, "update-ref", "refs/heads/moving", prior)
			return copyCloneFixture(src, dst)
		}
		item := createAtCommit(t, f, "moving", "main")
		requireCheckoutEvent(t, logs, item.ID, "git", "branch_moved")
		plain := createPlainReference(t, f, logs, "reference", prior)
		assertCloneTrees(t, f, plain.Path, item.Path)
		if got := f.git(item.Path, "rev-parse", "HEAD"); got != prior {
			t.Fatalf("HEAD=%s want %s", got, prior)
		}
	})
}

func TestCheckoutOriginsIntegration(t *testing.T) {
	t.Parallel()
	for _, origin := range []string{"Create", "CreateAccepted", "MaterializeForRun", "existing branch"} {
		t.Run("Should share a checkout through "+origin, func(t *testing.T) {
			t.Parallel()
			f, logs := newCloneIntegrationFixture(t)
			opts := CreateOptions{ProfileID: testWorktreeProfileID, Name: "origin"}
			var item *Worktree
			var err error
			switch origin {
			case "CreateAccepted":
				item, err = f.service.CreateAccepted(t.Context(), f.workspace.ID, opts)
				if err == nil {
					if item.State != StatePending {
						t.Fatalf("accepted=%+v", item)
					}
					if op := f.service.getCreateOperation(f.workspace.ID, item.ID); op != nil {
						select {
						case <-op.done:
						case <-time.After(defaultGitTimeout):
							t.Fatal("creation did not finish")
						}
					}
				}
			case "MaterializeForRun":
				item, err = f.service.MaterializeForRun(t.Context(), f.workspace.ID, RunWorktreeRequest{
					ProfileID: testWorktreeProfileID, TaskSlug: "compile", RunID: "run-12345678", BaseRef: "main",
				})
			case "existing branch":
				f.git(f.workspace.Root, "branch", "existing", "main")
				opts.ExistingBranch = "existing"
				item, err = f.service.Create(t.Context(), f.workspace.ID, opts)
			default:
				item, err = f.service.Create(t.Context(), f.workspace.ID, opts)
			}
			if err != nil {
				t.Fatal(err)
			}
			row := f.item(item.ID)
			if row.State != StateReady || row.PendingPhase != PhaseNone ||
				row.CreatedBranch != (origin != "existing branch") {
				t.Fatalf("row=%+v", row)
			}
			if origin == "MaterializeForRun" && (row.Origin != OriginPerRun || row.RunID != "run-12345678") {
				t.Fatalf("run=%+v", row)
			}
			requireNearest(t, logs, item.ID, 0, 0)
		})
	}
	t.Run("Should share a move import and restore only the local edit", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
			t.Skip("clone path requires macOS or Linux")
		}
		f := newMoveFixture(t)
		logs := &lockedLogBuffer{}
		s := f.service(f.runner, config.DefaultWorktreesConfig(), WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
		s.cloneFile = copyCloneFixture
		f.write(f.source, "a.txt", "local change\n")
		item, err := s.ImportMove(t.Context(), f.ws, f.importInput(f.capture(s, f.source)))
		if err != nil {
			t.Fatal(err)
		}
		row, err := s.store.Get(t.Context(), f.ws.ID, item.ID)
		if err != nil || row.State != StateReady || row.PendingPhase != PhaseNone {
			t.Fatalf("row=%+v err=%v", row, err)
		}
		requireNearest(t, logs, item.ID, 0, 0)
		f.expectFile(item.Path, "a.txt", "local change\n")
		if status := f.git(item.Path, "status", "--porcelain"); status != " M a.txt" {
			t.Fatalf("status=%q", status)
		}
	})
}

func TestCheckoutBranchInUseIntegration(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"before admission", "during selection", "after validation"} {
		t.Run("Should preserve an external registration that wins the destination "+when, func(t *testing.T) {
			t.Parallel()
			f, _ := newCloneIntegrationFixture(t)
			root := f.workspace.Root
			base := f.git(root, "rev-parse", "main")
			path, err := canonicalFuturePath(filepath.Join(t.TempDir(), "destination"))
			if err != nil {
				t.Fatal(err)
			}
			var admin string
			install := func() {
				t.Helper()
				if when == "after validation" {
					f.git(root, "worktree", "add", "--lock", "--reason", "offline", path, "reserved")
				} else {
					f.git(root, "worktree", "add", "--lock", "--reason", "offline", "-b", "outside", path, "main")
				}
				admin = f.git(path, "rev-parse", "--absolute-git-dir")
				if when == "after validation" {
					writeCloneFixture(t, path, "private", "keep", 0o600)
				} else if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
			}
			switch when {
			case "before admission":
				install()
			case "during selection":
				f.service.cloneFile = func(src, dst string) error {
					if filepath.Base(dst) == "probe" {
						install()
					}
					return copyCloneFixture(src, dst)
				}
			case "after validation":
				f.service.runner = &cloneCommandRunner{
					RealGitRunner: f.runner,
					before: func(_ context.Context, _ string, args []string) error {
						if len(args) >= 2 && args[0] == "worktree" && args[1] == "add" {
							install()
						}
						return nil
					},
				}
			}
			_, err = f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Path: path, Name: "reserved", BaseRef: "main",
			})
			if when == "after validation" {
				if !errors.Is(err, errCheckoutReplaced) {
					t.Fatalf("rollback error=%v", err)
				}
				assertFileContent(t, filepath.Join(path, "private"), "keep")
				if branch := f.git(path, "symbolic-ref", "--short", "HEAD"); branch != "reserved" {
					t.Fatal(branch)
				}
				if got := f.git(root, "rev-parse", "--verify", "refs/heads/reserved"); got != base {
					t.Fatalf("reserved branch=%s want %s", got, base)
				}
			} else if !errors.Is(err, ErrPathExists) {
				t.Fatalf("creation error=%v", err)
			}
			if admin == "" {
				t.Fatal("external checkout was not registered")
			}
			lock, err := os.ReadFile(filepath.Join(admin, "locked"))
			if err != nil || strings.TrimSpace(string(lock)) != "offline" {
				t.Fatalf("external lock=%q error=%v", lock, err)
			}
			if list := f.git(
				root,
				"worktree",
				"list",
				"--porcelain",
				"-z",
			); !strings.Contains(
				list,
				"worktree "+path+"\x00",
			) {
				t.Fatal(list)
			}
		})
	}

	for _, tc := range []struct {
		name      string
		ambiguous bool
		locked    bool
	}{
		{name: "Should create a checkout without an upstream when two remotes claim it", ambiguous: true},
		{name: "Should create a checkout when no fetch refspec matches the base"},
		{name: "Should remove the new branch when Git cannot record the pull request base", locked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newCleanWorktreeFixture(t)
			logs := &lockedLogBuffer{}
			f.service.logger = slog.New(slog.NewJSONHandler(logs, nil))
			root := f.workspace.Root
			f.git(root, "config", "branch.autoSetupMerge", "true")
			f.git(root, "remote", "add", "shared", filepath.Join(t.TempDir(), "shared.git"))
			f.git(root, "update-ref", "refs/remotes/shared/topic", "main")
			switch {
			case tc.locked:
				writeCloneFixture(t, filepath.Join(root, ".git"), "config.lock", "", 0o600)
			case tc.ambiguous:
				f.git(root, "remote", "add", "second", filepath.Join(t.TempDir(), "second.git"))
				f.git(root, "config", "remote.second.fetch", "+refs/heads/*:refs/remotes/shared/*")
			default:
				f.git(root, "config", "remote.shared.fetch", "+refs/heads/main:refs/remotes/shared/main")
			}
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ID: "wt-topic", ProfileID: testWorktreeProfileID, Name: "topic", BaseRef: "shared/topic",
			})
			if log := logs.String(); !strings.Contains(log, `"level":"WARN"`) ||
				!strings.Contains(log, `"worktree_id":"wt-topic"`) || !strings.Contains(log, `"stderr":`) {
				t.Fatalf("missing upstream warning: %s", log)
			}
			if tc.locked {
				if err == nil || !strings.Contains(err.Error(), "worktree: record branch base:") ||
					!strings.Contains(err.Error(), "branch.topic.gh-merge-base") {
					t.Fatalf("base configuration error=%v", err)
				}
				_, _, err = f.runner.Run(t.Context(), root, "show-ref", "--verify", "--quiet", "refs/heads/topic")
				if !gitExitedWithCode(err, 1) {
					t.Fatalf("branch lookup after rollback=%v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := f.git(item.Path, "branch", "--show-current"); got != "topic" {
				t.Fatalf("branch=%q", got)
			}
			if got := f.git(root, "branch", "--list", "--format=%(upstream:short)", "topic"); got != "" {
				t.Fatalf("unexpected upstream=%q", got)
			}
		})
	}

	t.Run("Should remove the new branch when Git is canceled during upstream configuration", func(t *testing.T) {
		t.Parallel()
		f := newCleanWorktreeFixture(t)
		root := f.workspace.Root
		f.git(root, "config", "branch.autoSetupMerge", "true")
		f.trackDefaultBranch("origin", "topic", "main")
		f.service.runner = &interceptingGitRunner{
			inner: f.runner,
			intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
				if slices.Contains(args, "--set-upstream-to=refs/remotes/origin/topic") {
					return nil, nil, context.Canceled, true
				}
				return nil, nil, nil, false
			},
		}
		_, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "topic", BaseRef: "origin/topic",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("upstream cancellation=%v", err)
		}
		_, _, err = f.runner.Run(t.Context(), root, "show-ref", "--verify", "--quiet", "refs/heads/topic")
		if !gitExitedWithCode(err, 1) {
			t.Fatalf("branch lookup after cancellation=%v", err)
		}
	})

	for _, tc := range []struct{ mode, upstream string }{
		{mode: "true", upstream: "origin/topic"},
		{mode: "false"},
		{mode: "bare", upstream: "origin/topic"},
		{mode: "00"},
		{mode: "inherit"},
	} {
		t.Run("Should respect branch.autoSetupMerge="+tc.mode+" for a matching remote branch", func(t *testing.T) {
			t.Parallel()
			f := newCleanWorktreeFixture(t)
			root := f.workspace.Root
			if tc.mode == "bare" {
				// git config writes an empty value instead of a key without a value.
				file, err := os.OpenFile(filepath.Join(root, ".git", "config"), os.O_WRONLY|os.O_APPEND, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := file.WriteString("\n[branch]\n\tautoSetupMerge\n")
				if err := errors.Join(writeErr, file.Close()); err != nil {
					t.Fatal(err)
				}
			} else {
				f.git(root, "config", "branch.autoSetupMerge", tc.mode)
			}
			f.git(root, "remote", "add", "origin", filepath.Join(t.TempDir(), "origin.git"))
			f.git(root, "update-ref", "refs/remotes/origin/topic", "main")
			item, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "topic", BaseRef: "origin/topic",
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := f.git(item.Path, "branch", "--show-current"); got != "topic" {
				t.Fatalf("branch=%q", got)
			}
			got := f.git(root, "branch", "--list", "--format=%(upstream:short)", "topic")
			if got != tc.upstream {
				t.Fatalf("upstream=%q want %q", got, tc.upstream)
			}
		})
	}

	for _, blocked := range []bool{false, true} {
		name := "when Git refuses the duplicate branch"
		if blocked {
			name = "when placement fails before the branch command"
		}
		t.Run("Should preserve a competing branch at the same commit "+name, func(t *testing.T) {
			t.Parallel()
			f := newCleanWorktreeFixture(t)
			root := f.workspace.Root
			base := f.git(root, "rev-parse", "main")
			parent := filepath.Join(t.TempDir(), "parent")
			WithHooks(removalHookDispatcher{dispatch: func(request HookRequest) (HookVerdict, error) {
				if request.Event == EventPreCreate {
					f.git(root, "branch", "winner", base)
					if blocked {
						writeCloneFixture(t, filepath.Dir(parent), "parent", "occupied", 0o600)
					}
				}
				return HookVerdict{}, nil
			}})(f.service)
			_, err := f.service.Create(t.Context(), f.workspace.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "winner", BaseRef: "main", Path: filepath.Join(parent, "child"),
			})
			if blocked {
				failure, ok := errors.AsType[*RefusalError](err)
				if !ok || !errors.Is(failure, ErrConfigInvalid) ||
					failure.Detail != "worktree path cannot be canonicalized" {
					t.Fatalf("placement error=%v", err)
				}
			} else if !errors.Is(err, ErrBaseRefNotFound) {
				t.Fatalf("creation error=%v", err)
			}
			if got := f.git(root, "rev-parse", "--verify", "refs/heads/winner"); got != base {
				t.Fatalf("competing branch=%s want %s", got, base)
			}
		})
	}

	t.Run("Should complete rollback when only a nested branch remains", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		head := f.emptyCommit("main", "nested branch")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(dst) == "probe" {
				f.git(root, "update-ref", "-d", "refs/heads/foo")
				f.git(root, "branch", "foo/bar", head)
				cancel()
			}
			return copyCloneFixture(src, dst)
		}
		_, err := f.service.Create(ctx, f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "foo", BaseRef: "main",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("creation error=%v", err)
		}
		if _, err := f.store.Get(t.Context(), f.workspace.ID, "foo"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("reservation after rollback=%v", err)
		}
		if got := f.git(root, "rev-parse", "--verify", "refs/heads/foo/bar"); got != head {
			t.Fatalf("nested branch=%s want %s", got, head)
		}
	})

	t.Run("Should preserve a symbolic replacement and its target on cancellation and recovery", func(t *testing.T) {
		t.Parallel()
		f, _ := newCloneIntegrationFixture(t)
		root := f.workspace.Root
		const target = "refs/heads/main"
		const ref = "refs/heads/reserved"
		head := f.git(root, "rev-parse", target)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f.service.cloneFile = func(src, dst string) error {
			if filepath.Base(dst) == "probe" {
				f.git(root, "symbolic-ref", ref, target)
				cancel()
			}
			return copyCloneFixture(src, dst)
		}
		_, err := f.service.Create(ctx, f.workspace.ID, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "reserved", BaseRef: "main",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("creation error=%v", err)
		}
		for _, recovery := range []bool{false, true} {
			if recovery {
				if err := f.newService(f.runner).RecoverCreations(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if got := f.git(root, "rev-parse", "--verify", target); got != head {
				t.Fatalf("main=%s want %s", got, head)
			}
			if got := f.git(root, "symbolic-ref", ref); got != target {
				t.Fatalf("symbolic ref=%s want %s", got, target)
			}
			if row := f.item("reserved"); row.State != StateFailed || row.CreateRollbackError == "" {
				t.Fatalf("missing rollback guard: %+v", row)
			}
		}
	})

	for _, origin := range []string{"child", "run"} {
		t.Run("Should retry "+origin+" undo after a failed worktree list", func(t *testing.T) {
			t.Parallel()
			f := newCleanWorktreeFixture(t)
			ctx := t.Context()
			var item *Worktree
			var err error
			var undo func() error
			if origin == "child" {
				item, _, err = f.service.CreateOrAdoptChild(ctx, f.workspace.ID, CreateOptions{
					ID: "wt-child", ProfileID: testWorktreeProfileID, Name: "child", Branch: "child",
					ExtensionOwner: "swarm", BaseRef: "main",
				})
				undo = func() error { return f.service.UndoChildCreation(ctx, item) }
			} else {
				item, err = f.service.MaterializeForRun(ctx, f.workspace.ID, RunWorktreeRequest{
					ProfileID: testWorktreeProfileID, TaskSlug: "build", RunID: "run-12345678", BaseRef: "main",
				})
				undo = func() error { return f.service.RollbackRunMaterialization(ctx, item.WorkspaceID, item.ID, item.RunID) }
			}
			if err != nil {
				t.Fatal(err)
			}
			lists := 0
			f.service.runner = &interceptingGitRunner{
				inner: f.runner,
				intercept: func(_ string, args []string) ([]byte, []byte, error, bool) {
					if slices.Contains(args, "list") {
						lists++
						if lists == 1 {
							return nil, nil, syscall.EIO, true
						}
					}
					return nil, nil, nil, false
				},
			}
			if err := undo(); !errors.Is(err, syscall.EIO) || lists != 1 {
				t.Fatalf("first undo=%v list calls=%d", err, lists)
			}
			if row := f.item(item.ID); row.State != StateReady || row.GitDir != item.GitDir {
				t.Fatalf("row after failed undo=%+v", row)
			}
			assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
			ref := "refs/heads/" + item.Branch
			if got := f.git(item.Path, "symbolic-ref", "HEAD"); got != ref {
				t.Fatalf("checkout branch=%s want %s", got, ref)
			}
			if got := f.git(f.workspace.Root, "rev-parse", "--verify", ref); got != item.CreatedHead {
				t.Fatalf("branch=%s want %s", got, item.CreatedHead)
			}
			if err := undo(); err != nil || lists != 2 {
				t.Fatalf("retry=%v list calls=%d", err, lists)
			}
			if _, err := f.store.Get(ctx, item.WorkspaceID, item.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("row after retry=%v", err)
			}
			if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("folder after retry=%v", err)
			}
			_, _, lookupErr := f.runner.Run(ctx, f.workspace.Root, "show-ref", "--verify", "--quiet", ref)
			if !gitExitedWithCode(lookupErr, 1) {
				t.Fatalf("branch lookup after retry=%v", lookupErr)
			}
		})
	}

	for _, scenario := range []string{"cancellation", "restart"} {
		t.Run("Should preserve another checkout during "+scenario, func(t *testing.T) {
			t.Parallel()
			f, logs := newCloneIntegrationFixture(t)
			root := f.workspace.Root
			other := filepath.Join(t.TempDir(), "other")
			opts := CreateOptions{ProfileID: testWorktreeProfileID, Name: "reserved", BaseRef: "main"}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.service.cloneFile = func(src, dst string) error {
				if filepath.Base(dst) != "probe" {
					return syscall.EIO
				}
				row := f.item("reserved")
				if row.PendingPhase != PhaseBranch {
					t.Fatalf("phase=%s", row.PendingPhase)
				}
				f.git(root, "worktree", "add", other, "reserved")
				cancel()
				return copyCloneFixture(src, dst)
			}
			if scenario == "cancellation" {
				_, err := f.service.Create(ctx, f.workspace.ID, opts)
				if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrBranchHeld) {
					t.Fatalf("Create error=%v", err)
				}
			} else {
				// Stop after materialization returns, before the original service can roll back.
				func() {
					ws, row, common, err := f.service.prepareCreation(ctx, f.workspace.ID, opts)
					if err != nil {
						t.Fatal(err)
					}
					release, err := f.service.locks.Acquire(ctx, common)
					if err != nil {
						t.Fatal(err)
					}
					defer release()
					if err := f.service.insertPendingUnderLock(ctx, ws, common, &row, opts); err != nil {
						t.Fatal(err)
					}
					if err := f.service.materializePending(
						ctx,
						ws,
						common,
						&row,
						opts,
					); !errors.Is(
						err,
						context.Canceled,
					) {
						t.Fatalf("materialize error=%v", err)
					}
				}()
				recovered := f.newService(f.runner)
				if err := recovered.RecoverCreations(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			row := f.item("reserved")
			if row.State != StateFailed || row.PendingPhase != PhaseBranch || row.CreateRollbackError == "" {
				t.Fatalf("incomplete rollback=%+v", row)
			}
			if _, err := os.Stat(row.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("destination=%v", err)
			}
			if strings.Contains(logs.String(), "worktree checkout ready") {
				t.Fatal(logs.String())
			}
			if head := f.git(other, "symbolic-ref", "--short", "HEAD"); head != "reserved" {
				t.Fatal(head)
			}
			if sha := f.git(root, "rev-parse", "--verify", "refs/heads/reserved"); sha != row.CreatedHead {
				t.Fatal(sha)
			}
			assertFileContent(t, filepath.Join(other, "README.md"), "initial\n")
		})
	}
}
