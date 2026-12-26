package changes

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/worktree"
)

func repo(t *testing.T) (projectfiles.Root, *GitEngine) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := projectfiles.Root{AbsPath: dir}
	git(t, root, "init", "-b", "main")
	write(t, root, "a.go", strings.Repeat("package hello\n", 20))
	write(t, root, "c.go", "old\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "initial")
	return root, NewEngine()
}
func git(t *testing.T, root projectfiles.Root, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(
		t.Context(),
		"git",
		append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	cmd.Dir = root.AbsPath
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
func write(t *testing.T, root projectfiles.Root, path, text string) {
	t.Helper()
	full := filepath.Join(root.AbsPath, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

// commitFile adds one commit with path on top of base and leaves HEAD detached there.
func commitFile(t *testing.T, root projectfiles.Root, base, path string) {
	t.Helper()
	git(t, root, "switch", "--detach", base)
	write(t, root, path, path+"\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", path)
}

// trackDefaultBranch records HEAD as the default branch that a fetch of remote read.
func trackDefaultBranch(t *testing.T, root projectfiles.Root, remote string) {
	t.Helper()
	tracking := "refs/remotes/" + remote + "/"
	git(t, root, "remote", "add", remote, "https://example.invalid/repo.git")
	git(t, root, "update-ref", tracking+"trunk", "HEAD")
	git(t, root, "symbolic-ref", tracking+"HEAD", tracking+"trunk")
}

func changedPaths(s Summary) []string {
	paths := make([]string, 0, len(s.Files))
	for _, file := range s.Files {
		paths = append(paths, file.Path)
	}
	return paths
}

func summary(t *testing.T, e Engine, root projectfiles.Root, req Request) Summary {
	t.Helper()
	s, err := e.Summary(t.Context(), root, req)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEngine(t *testing.T) {
	t.Run("Should include literal percent names and count refused names as partial", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "100%.txt", "sale")
		write(t, root, "new%20file", "literal")
		write(t, root, "%2egit", "denied")
		got := summary(t, e, root, Request{Scope: Uncommitted})
		if !slices.Equal(changedPaths(got), []string{"100%.txt", "new%20file"}) || got.Totals.Files != 3 ||
			!got.Totals.Partial {
			t.Fatalf("changes = %v, totals = %+v", changedPaths(got), got.Totals)
		}
	})
	for _, denied := range []error{projectfiles.ErrPathDenied, projectfiles.ErrPathOutsideRoot, projectfiles.ErrInvalidPath} {
		for _, read := range []int{1, 2, 3} {
			t.Run(fmt.Sprintf("Should preserve patch safety errors %s read=%d", denied, read), func(t *testing.T) {
				t.Parallel()
				root, e := repo(t)
				write(t, root, "allowed.go", "new\n")
				e.reader = &patchSafetyReader{Reader: e.reader, failAt: read, cause: fmt.Errorf("guard: %w", denied)}
				patches, err := e.Patches(
					t.Context(),
					root,
					Request{Scope: Uncommitted},
					[]PatchTarget{{Path: "allowed.go"}, {Path: "c.go"}},
				)
				if !errors.Is(err, denied) || len(patches) != 0 {
					t.Fatalf("patches=%+v err=%v", patches, err)
				}
			})
		}
	}

	for _, kind := range []string{"tree", "directory", "gitlink", "gitlink-directory"} {
		t.Run("Should isolate patch targets across type changes "+kind, func(t *testing.T) {
			t.Parallel()
			root, e := repo(t)
			if kind == "tree" {
				write(t, root, "foo/child", "old\n")
			} else {
				write(t, root, "foo", "old\n")
			}
			git(t, root, "add", ".")
			if strings.HasPrefix(kind, "gitlink") {
				git(t, root, "update-index", "--cacheinfo", "160000,1111111111111111111111111111111111111111,foo")
			}
			git(t, root, "commit", "-m", "type base")
			if err := os.RemoveAll(filepath.Join(root.AbsPath, "foo")); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(kind, "directory") {
				write(t, root, "foo/child", "new\n")
			} else {
				write(t, root, "foo", "new\n")
			}
			write(t, root, "c.go", "other\n")
			patches, err := e.Patches(
				t.Context(),
				root,
				Request{Scope: Uncommitted},
				[]PatchTarget{{Path: "foo"}, {Path: "c.go"}},
			)
			if err != nil || len(patches) != 2 {
				t.Fatalf("patches=%+v error=%v", patches, err)
			}
			if !strings.Contains(patches[1].Patch, "+other") {
				t.Fatalf("unrelated patch lost: %+v", patches)
			}
			if !strings.Contains(kind, "directory") && !strings.Contains(patches[0].Patch, "+new") {
				t.Fatalf("type change patch lost: %+v", patches[0])
			}
		})
	}
	for _, everyone := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should survive leader cancellation everyone=%v", everyone), func(t *testing.T) {
			t.Parallel()
			root, e := repo(t)
			runner := &summaryBlockingRunner{
				StreamingGitRunner: e.runner,
				started:            make(chan struct{}),
				release:            make(chan struct{}),
				canceled:           make(chan struct{}),
			}
			e.runner = runner
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			first := make(chan error, 1)
			go func() { _, err := e.Summary(ctx, root, Request{Scope: Uncommitted}); first <- err }()
			select {
			case <-runner.started:
			case <-time.After(5 * time.Second):
				t.Fatal("not started")
			}
			secondCtx, secondCancel := context.WithCancel(t.Context())
			defer secondCancel()
			observed := &summaryWaitContext{Context: secondCtx, observed: make(chan struct{})}
			second := make(chan error, 1)
			go func() { _, err := e.Summary(observed, root, Request{Scope: Uncommitted}); second <- err }()
			select {
			case <-observed.observed:
			case <-time.After(5 * time.Second):
				t.Fatal("waiter not joined")
			}
			if everyone {
				secondCancel()
			}
			cancel()
			select {
			case <-runner.canceled:
			case <-time.After(5 * time.Second):
				t.Fatal("abandoned work did not stop")
			}
			if err := <-first; !errors.Is(err, context.Canceled) {
				t.Fatalf("first=%v", err)
			}
			close(runner.release)
			select {
			case err := <-second:
				if everyone {
					if !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("waiter stuck")
			}
		})
	}

	t.Run("Should use a bounded number of Git calls for twenty patches", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		targets := []PatchTarget{}
		for i := range 20 {
			name := fmt.Sprintf("batch%02d.go", i)
			write(t, root, name, "old\n")
			targets = append(targets, PatchTarget{Path: name})
		}
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "batch")
		for _, target := range targets {
			write(t, root, target.Path, "new\n")
		}
		runner := &batchCountingRunner{StreamingGitRunner: e.runner}
		if input, ok := e.runner.(worktree.GitInputRunner); ok {
			runner.GitInputRunner = input
		}
		e.runner = runner
		patches, err := e.Patches(t.Context(), root, Request{Scope: Uncommitted}, targets)
		if err != nil || len(patches) != 20 {
			t.Fatalf("patches=%+v err=%v", patches, err)
		}
		if runner.calls.Load() > 20 || runner.diffs.Load() != 1 {
			t.Fatalf("calls=%d rendered diffs=%d", runner.calls.Load(), runner.diffs.Load())
		}
		for _, patch := range patches {
			if !strings.Contains(patch.Patch, "+new") {
				t.Fatalf("missing patch %+v", patch)
			}
		}
	})
	t.Run("Should coalesce overlapping summaries without caching later requests", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		runner := &summaryBlockingRunner{
			StreamingGitRunner: e.runner,
			started:            make(chan struct{}),
			release:            make(chan struct{}),
		}
		e.runner = runner
		done := make(chan error, 1)
		go func() { _, err := e.Summary(t.Context(), root, Request{Scope: Uncommitted}); done <- err }()
		select {
		case <-runner.started:
		case <-time.After(5 * time.Second):
			t.Fatal("summary did not start")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		_, err := e.Summary(ctx, root, Request{Scope: Uncommitted})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiter error=%v", err)
		}
		calls := runner.calls.Load()
		close(runner.release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		// A clean tree needs one snapshot, because the marks before and after it are equal.
		if calls != 1 || runner.calls.Load() != 1 {
			t.Fatalf("snapshots before release=%d total=%d", calls, runner.calls.Load())
		}
		if _, err := e.Summary(t.Context(), root, Request{Scope: Uncommitted}); err != nil {
			t.Fatal(err)
		}
		if runner.calls.Load() != 2 {
			t.Fatal("later summary was cached")
		}
	})

	t.Run("Should redact external orderfile failures and classify Git exits", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		outside := filepath.Join(t.TempDir(), "private-host-orderfile")
		git(t, root, "config", "diff.orderFile", outside)
		write(t, root, "a.go", "changed\n")
		_, err := e.Summary(t.Context(), root, Request{Scope: Uncommitted})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("error=%v", err)
		}
		var logs bytes.Buffer
		LogFailure(t.Context(), slog.New(slog.NewJSONHandler(&logs, nil)), root.AbsPath, err)
		var entry map[string]any
		if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(logs.String(), "private-host-orderfile") || entry["subcommand"] != "status" ||
			entry["exit_status"] != float64(128) ||
			entry["timeout"] != false {
			t.Fatalf("logs=%s", &logs)
		}
	})
	for _, path := range []string{"/outside/private-host/file", "'/outside/private-host/a file'", `"C:\private-host\a file"`, `\\private-host\share\file`, "~/private-host/file", "'~user/private-host/a file'"} {
		t.Run("Should omit path-bearing diagnostics "+path, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			cause := fmt.Errorf("failed to read %s: %w", path, context.DeadlineExceeded)
			LogFailure(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), "/project", cause)
			if strings.Contains(logs.String(), "private-host") || !strings.Contains(logs.String(), "timeout=true") {
				t.Fatalf("logs=%s", &logs)
			}
		})
	}

	t.Run("Should preserve Git failure causes and redact request diagnostics", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		cause := fmt.Errorf("git at %s: %w", root.AbsPath, context.DeadlineExceeded)
		e.runner = failingChangesRunner{StreamingGitRunner: e.runner, cause: cause}
		_, err := e.Summary(t.Context(), root, Request{Scope: Uncommitted})
		if !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("cause lost: %v", err)
		}
		var logs bytes.Buffer
		LogFailure(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), root.AbsPath, err)
		if strings.Contains(logs.String(), root.AbsPath) || !strings.Contains(logs.String(), "deadline exceeded") ||
			!strings.Contains(logs.String(), "diff") {
			t.Fatalf("logs: %s", &logs)
		}
	})

	t.Parallel()
	t.Run("Should describe branch renames working edits and untracked files", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		clean := summary(t, e, root, Request{Scope: Branch, BaseRef: "main"})
		if len(clean.Files) != 0 || clean.Totals.Files != 0 {
			t.Fatalf("clean: %+v", clean)
		}
		git(t, root, "switch", "-c", "feature")
		git(t, root, "mv", "a.go", "b.go")
		write(t, root, "b.go", strings.Repeat("package hello\n", 20)+"// changed\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "rename")
		write(t, root, "c.go", "new\n")
		write(t, root, "d.go", "new file\n")
		s := summary(t, e, root, Request{Scope: Branch, BaseRef: "main"})
		if len(s.Files) != 3 || s.Files[0].Path != "b.go" || s.Files[0].OldPath != "a.go" ||
			s.Files[0].Status != "renamed" ||
			s.Totals.Additions != 3 ||
			s.Totals.Deletions != 1 {
			t.Fatalf("summary: %+v", s)
		}
		for _, f := range s.Files {
			target := PatchTarget{f.Path, f.OldPath}
			req := Request{Scope: Branch, BaseRef: "main", Revision: s.Revision}
			patches, err := e.Patches(t.Context(), root, req, []PatchTarget{target})
			if err != nil {
				t.Fatal(err)
			}
			if len(patches) != 1 || !strings.Contains(patches[0].Patch, "diff --git") ||
				patches[0].Fingerprint != f.Fingerprint {
				t.Fatalf("patch: %+v", patches)
			}
			if f.Status == "renamed" && !strings.Contains(patches[0].Patch, "rename from a.go") {
				t.Fatal(patches[0].Patch)
			}
			contents, err := e.Contents(t.Context(), root, req, target)
			if err != nil {
				t.Fatal(err)
			}
			if contents.New == nil || contents.New.Text == "" || (f.Status == "untracked" && contents.Old != nil) {
				t.Fatalf("contents: %+v", contents)
			}
		}
		u := summary(t, e, root, Request{Scope: Uncommitted})
		if len(u.Files) != 2 {
			t.Fatalf("uncommitted: %+v", u)
		}
		git(t, root, "config", "diff.mnemonicPrefix", "true")
		git(t, root, "config", "diff.noprefix", "true")
		git(t, root, "config", "diff.external", "false-tool")
		patches, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: u.Revision},
			[]PatchTarget{{Path: "c.go"}},
		)
		if err != nil || !strings.HasPrefix(patches[0].Patch, "diff --git a/c.go b/c.go") {
			t.Fatalf("patches %v: %+v", err, patches)
		}
	})
	t.Run("Should fence individual edits and moved HEAD revisions", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "c.go", "one\n")
		s := summary(t, e, root, Request{Scope: Uncommitted})
		again := summary(t, e, root, Request{Scope: Uncommitted})
		if fmt.Sprint(s) != fmt.Sprint(again) {
			t.Fatal("unstable summary")
		}
		info, err := os.Stat(filepath.Join(root.AbsPath, "c.go"))
		if err != nil {
			t.Fatal(err)
		}
		write(t, root, "c.go", "two\n")
		if err := os.Chtimes(filepath.Join(root.AbsPath, "c.go"), info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		patches, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: s.Revision},
			[]PatchTarget{{Path: "c.go"}},
		)
		if err != nil {
			t.Fatal(err)
		}
		if patches[0].Fingerprint == s.Files[0].Fingerprint {
			t.Fatal("edit missed")
		}
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "move head")
		if _, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: s.Revision},
			[]PatchTarget{{Path: "c.go"}},
		); !errors.Is(
			err,
			ErrStale,
		) {
			t.Fatalf("stale: %v", err)
		}
	})
	t.Run("Should cap each patch independently without the runner buffer limit", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		targets := []PatchTarget{{Path: "one"}, {Path: "two"}, {Path: "three"}}
		for _, target := range targets {
			write(t, root, target.Path, "before\n")
		}
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "large fixture")
		for _, target := range targets {
			write(t, root, target.Path, strings.Repeat("line\n", 110000))
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		patches, err := e.Patches(t.Context(), root, req, targets)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range patches {
			if p.TooLarge || len(p.Patch) < 600000 {
				t.Fatalf("truncated: %+v", p)
			}
		}
		write(t, root, "two", strings.Repeat("line\n", 300000))
		patches, err = e.Patches(t.Context(), root, req, targets)
		if err != nil {
			t.Fatal(err)
		}
		if patches[0].TooLarge || !patches[1].TooLarge || patches[1].Patch != "" || patches[2].TooLarge {
			t.Fatal("per-file cap failed")
		}
		if _, err := e.Contents(t.Context(), root, req, targets[1]); !errors.Is(err, ErrTooLargeToExpand) {
			t.Fatalf("contents cap: %v", err)
		}
	})
	t.Run("Should gate sensitive sides and classify binary generated and deleted files", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, ".env", "old secret")
		write(t, root, "binary", "a\x00b")
		write(t, root, "custom", "old")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "sensitive fixture")
		write(t, root, ".env", "new secret")
		write(t, root, "binary", "c\x00d")
		write(t, root, "custom", "new")
		write(t, root, ".gitattributes", "custom linguist-generated\n")
		write(t, root, "bun.lock", "lock")
		write(t, root, "web/src/routeTree.gen.ts", "generated")
		if err := os.Remove(filepath.Join(root.AbsPath, "c.go")); err != nil {
			t.Fatal(err)
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		for _, f := range s.Files {
			switch f.Path {
			case "binary":
				if !f.Binary {
					t.Fatal("binary missed")
				}
			case "custom", "bun.lock", "web/src/routeTree.gen.ts":
				if !f.Generated {
					t.Fatalf("generated missed: %s", f.Path)
				}
			case "c.go":
				if f.Status != "deleted" {
					t.Fatal("delete missed")
				}
			}
		}
		patches, err := e.Patches(t.Context(), root, req, []PatchTarget{{Path: ".env"}})
		if err != nil || !patches[0].Sensitive || patches[0].Patch != "" {
			t.Fatalf("sensitive: %v %+v", err, patches)
		}
		contents, err := e.Contents(t.Context(), root, req, PatchTarget{Path: ".env"})
		if err != nil || !contents.Old.Sensitive || !contents.New.Sensitive {
			t.Fatalf("gate: %v %+v", err, contents)
		}
		req.Reveal = true
		contents, err = e.Contents(t.Context(), root, req, PatchTarget{Path: ".env"})
		if err != nil || contents.Old.Text != "old secret" || contents.New.Text != "new secret" {
			t.Fatalf("reveal: %v %+v", err, contents)
		}
		contents, err = e.Contents(t.Context(), root, req, PatchTarget{Path: "c.go"})
		if err != nil || contents.New != nil || contents.Old.Text != "old\n" {
			t.Fatalf("delete: %v %+v", err, contents)
		}
	})
	t.Run("Should gate a renamed file by both paths of the summary", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, ".env", "first secret\nsecond secret\nthird secret\nfourth secret\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "sensitive fixture")
		git(t, root, "mv", ".env", "notes.txt")
		write(t, root, "notes.txt", "first secret\nsecond secret\nthird secret\nnew secret\n")
		s := summary(t, e, root, Request{Scope: Uncommitted})
		if len(s.Files) != 1 || s.Files[0].Path != "notes.txt" || s.Files[0].OldPath != ".env" {
			t.Fatalf("summary = %+v, want one rename of .env", s.Files)
		}
		target := PatchTarget{Path: s.Files[0].Path, OldPath: s.Files[0].OldPath}
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		patches, err := e.Patches(t.Context(), root, req, []PatchTarget{target})
		if err != nil || !patches[0].Sensitive || patches[0].Patch != "" {
			t.Fatalf("renamed sensitive file: %v %+v", err, patches)
		}
	})
	t.Run("Should reject unsafe inputs and enumerate bases", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		for _, ref := range []string{"--output=/tmp/x", "a..b", "HEAD@{1}", "origin/nope"} {
			if _, err := e.Summary(
				t.Context(),
				root,
				Request{Scope: Branch, BaseRef: ref},
			); !errors.Is(
				err,
				ErrBaseNotFound,
			) {
				t.Fatalf("base %s: %v", ref, err)
			}
		}
		for _, path := range []string{"../x", "/etc/passwd", ".git/config"} {
			if _, err := e.Patches(
				t.Context(),
				root,
				Request{},
				[]PatchTarget{{Path: path}},
			); !errors.Is(
				err,
				projectfiles.ErrInvalidPath,
			) {
				t.Fatalf("path %s: %v", path, err)
			}
		}
		if _, err := e.Patches(
			t.Context(),
			root,
			Request{},
			make([]PatchTarget, 21),
		); !errors.Is(
			err,
			ErrTooManyPaths,
		) {
			t.Fatal(err)
		}
		git(t, root, "branch", "release-1")
		git(t, root, "update-ref", "refs/remotes/origin/release-1", "HEAD")
		bases, err := e.Bases(t.Context(), root, "rel", 200)
		if err != nil || len(bases.Refs) != 3 || !bases.Resolvable {
			t.Fatalf("bases: %v %+v", err, bases)
		}
		git(t, root, "switch", "--detach")
		s := summary(t, e, root, Request{})
		if s.HeadBranch != "" || s.HeadSHA == "" {
			t.Fatal("detached head")
		}
		root.AbsPath = t.TempDir()
		if _, err := e.Summary(t.Context(), root, Request{}); !errors.Is(err, ErrNotARepository) {
			t.Fatal(err)
		}
	})
	t.Run("Should confine changes to a subdirectory root", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "sub/x.go", "old\n")
		write(t, root, "other/y.go", "moved\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "subtree fixture")
		git(t, root, "branch", "base")
		git(t, root, "mv", "other/y.go", "sub/y.go")
		git(t, root, "commit", "-m", "move into subtree")
		write(t, root, "sub/x.go", "new\n")
		write(t, root, "top.txt", "outside\n")
		root.AbsPath = filepath.Join(root.AbsPath, "sub")
		s := summary(t, e, root, Request{Scope: Branch, BaseRef: "base"})
		if len(s.Files) != 2 || s.Files[0].Path != "x.go" || s.Files[1].Path != "y.go" || s.Files[1].Status != "added" {
			t.Fatalf("subtree: %+v", s)
		}
		c, err := e.Contents(
			t.Context(),
			root,
			Request{Scope: Branch, BaseRef: "base", Revision: s.Revision},
			PatchTarget{Path: "y.go"},
		)
		if err != nil || c.Old != nil || c.New.Text != "moved\n" {
			t.Fatalf("subtree contents: %v %+v", err, c)
		}
	})
	t.Run("Should never execute configured git programs or mutate repository state", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		markers := testutil.ConfigureGitReadMarkers(t, root.AbsPath)
		write(t, root, "c.go", "new\n")
		s := summary(t, e, root, Request{Scope: Uncommitted})
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		if _, err := e.Patches(t.Context(), root, req, []PatchTarget{{Path: "c.go"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Contents(t.Context(), root, req, PatchTarget{Path: "c.go"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Bases(t.Context(), root, "", 200); err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{markers} {
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("marker executed: %s %v", marker, err)
			}
		}
	})
}

func TestEngineLimitsAndRaces(t *testing.T) {
	t.Parallel()
	t.Run("Should cap summary rows while preserving totals", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		for i := range 3001 {
			write(t, root, fmt.Sprintf("file-%04d", i), "line\n")
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		if len(s.Files) != 3000 || !s.Truncated || s.Totals.Files != 3001 || s.Totals.Additions != 3001 {
			t.Fatalf("rows=%d totals=%+v truncated=%v", len(s.Files), s.Totals, s.Truncated)
		}
	})
	t.Run("Should prove a quiet tree with one snapshot and one read of each file", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		git(t, root, "switch", "-c", "feature")
		git(t, root, "mv", "a.go", "b.go")
		git(t, root, "commit", "-m", "rename")
		write(t, root, "c.go", "new\n")
		write(t, root, "dir/binary", "a\x00b")
		write(t, root, "dir/text", "one\ntwo\n")
		req := Request{Scope: Branch, BaseRef: "main"}
		inner := e.runner
		measure := func(clock time.Duration) (Summary, *snapshotRunner, []string) {
			runner := &snapshotRunner{StreamingGitRunner: inner}
			reader := &recordingReader{Reader: projectfiles.NewReader()}
			e.runner, e.reader = runner, reader
			e.now = func() time.Time { return time.Now().Add(clock) }
			s := summary(t, e, root, req)
			slices.Sort(reader.paths)
			return s, runner, reader.paths
		}

		settled, runner, paths := measure(time.Hour)
		if want := []string{"a.go", "b.go", "c.go", "dir/binary", "dir/text"}; !slices.Equal(paths, want) {
			t.Fatalf("file reads = %v, want %v", paths, want)
		}
		if runner.snapshots.Load() != 1 || runner.calls.Load() > 13 {
			t.Fatalf("snapshots=%d git processes=%d, want 1 and at most 13",
				runner.snapshots.Load(), runner.calls.Load())
		}

		// A change time that is too close to the read proves nothing, so the content is read again.
		recent, runner, _ := measure(-time.Hour)
		if runner.snapshots.Load() != 2 {
			t.Fatalf("snapshots of a recent change = %d, want 2", runner.snapshots.Load())
		}
		if fmt.Sprint(settled) != fmt.Sprint(recent) {
			t.Fatalf("summaries differ:\n%+v\n%+v", settled, recent)
		}
	})
	// The last cases edit a file that git status does not list. They run after the mark of these files,
	// immediately before the file reads.
	for _, tt := range []struct {
		name     string
		change   func(*testing.T, projectfiles.Root)
		unlisted bool
	}{
		{name: "edit of a changed file", change: func(t *testing.T, root projectfiles.Root) {
			write(t, root, "c.go", "two\nthree\n")
		}},
		{name: "edit with the same size and modification time", change: func(t *testing.T, root projectfiles.Root) {
			path := filepath.Join(root.AbsPath, "c.go")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			write(t, root, "c.go", "two\n")
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "edit of a clean file", change: func(t *testing.T, root projectfiles.Root) {
			write(t, root, "a.go", "changed\n")
		}},
		{name: "new file in an untracked directory", change: func(t *testing.T, root projectfiles.Root) {
			write(t, root, "dir/second", "second\n")
		}},
		{name: "delete of a changed file", change: func(t *testing.T, root projectfiles.Root) {
			if err := os.Remove(filepath.Join(root.AbsPath, "c.go")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "commit", change: func(t *testing.T, root projectfiles.Root) {
			git(t, root, "commit", "-am", "move head")
		}},
		{name: "edit of the ignored target of committed links", unlisted: true,
			change: func(t *testing.T, root projectfiles.Root) {
				write(t, root, "ignored", "second\n")
			}},
		{name: "edit of a file that the index skips", unlisted: true,
			change: func(t *testing.T, root projectfiles.Root) {
				write(t, root, "skipped", "second\n")
			}},
	} {
		t.Run("Should return one tree state after a change during the snapshot "+tt.name, func(t *testing.T) {
			t.Parallel()
			root, e := repo(t)
			req := Request{Scope: Uncommitted}
			runner := &snapshotRunner{StreamingGitRunner: e.runner}
			change := func(snapshot int64) {
				if snapshot == 1 {
					tt.change(t, root)
				}
			}
			if tt.unlisted {
				req = Request{Scope: Branch, BaseRef: "main"}
				runner.beforeReads = change
				git(t, root, "switch", "-c", "feature")
				write(t, root, ".gitignore", "ignored\n")
				write(t, root, "ignored", "first\n")
				write(t, root, "skipped", "first\n")
				for _, link := range []string{"link-a", "link-b"} {
					if err := os.Symlink("ignored", filepath.Join(root.AbsPath, link)); err != nil {
						t.Fatal(err)
					}
				}
				git(t, root, "add", ".")
				git(t, root, "commit", "-m", "links")
				git(t, root, "update-index", "--skip-worktree", "skipped")
			} else {
				runner.afterDiff = change
				write(t, root, "c.go", "one\n")
				write(t, root, "dir/first", "first\n")
			}
			e.runner = runner
			e.now = func() time.Time { return time.Now().Add(time.Hour) }
			got := summary(t, e, root, req)
			if runner.snapshots.Load() != 2 {
				t.Fatalf("snapshots = %d, want 2", runner.snapshots.Load())
			}
			want := summary(t, NewEngine(), root, req)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("mixed tree states:\n%+v\nwant\n%+v", got, want)
			}
		})
	}
	t.Run("Should drop an edit that exists only while the diff runs", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		original, err := os.ReadFile(filepath.Join(root.AbsPath, "a.go"))
		if err != nil {
			t.Fatal(err)
		}
		runner := &snapshotRunner{StreamingGitRunner: e.runner}
		runner.beforeDiff = func(snapshot int64) {
			if snapshot == 1 {
				write(t, root, "a.go", "changed\n")
			}
		}
		runner.afterDiff = func(snapshot int64) {
			if snapshot == 1 {
				write(t, root, "a.go", string(original))
			}
		}
		e.runner = runner
		// Only the first mark has the real time. A later clock must not settle a file that the diff lists.
		var elapsed time.Duration
		e.now = func() time.Time {
			now := time.Now().Add(elapsed)
			elapsed = time.Hour
			return now
		}
		got := summary(t, e, root, Request{Scope: Uncommitted})
		if len(got.Files) != 0 || runner.snapshots.Load() != 2 {
			t.Fatalf("files = %+v, snapshots = %d, want no file and 2 snapshots", got.Files, runner.snapshots.Load())
		}
	})
	t.Run("Should report a tree that changes during every snapshot as stale", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "c.go", "one\n")
		runner := &snapshotRunner{StreamingGitRunner: e.runner}
		runner.afterDiff = func(snapshot int64) {
			write(t, root, "c.go", strings.Repeat("next\n", int(snapshot)))
		}
		e.runner = runner
		if _, err := e.Summary(t.Context(), root, Request{Scope: Uncommitted}); !errors.Is(err, ErrStale) {
			t.Fatalf("summary error = %v, want ErrStale", err)
		}
		if runner.snapshots.Load() != summaryAttempts {
			t.Fatalf("snapshots = %d, want %d", runner.snapshots.Load(), summaryAttempts)
		}
	})
	// Invariant: a mark that leaves out a state of a changed path proves nothing. Owner: changes engine.
	t.Run("Should settle only a mark that covers every changed path", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		if err := os.Mkdir(filepath.Join(root.AbsPath, "nested"), 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.WriteFile(outside, []byte("outside\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root.AbsPath, "link")); err != nil {
			t.Fatal(err)
		}
		// Each staged rename adds its old path, which does not exist, and its new path.
		renames := func(count int) treeStatus {
			var raw strings.Builder
			for i := range count {
				fmt.Fprintf(&raw, "2 R. N... 100644 100644 100644 aaaa aaaa R100 src/%d\x00lib/%d\x00", i, i)
			}
			return parseTreeStatus([]byte(raw.String()), "")
		}
		for _, tt := range []struct {
			name    string
			status  treeStatus
			settled bool
		}{
			{name: "renames at the limit", status: renames(FileLimit / 2), settled: true},
			{name: "renames above the limit", status: renames(FileLimit/2 + 1)},
			{name: "directory", status: treeStatus{changed: []string{"nested"}}, settled: true},
			{name: "file that cannot be read", status: treeStatus{changed: []string{"link"}}},
		} {
			mark, err := e.mark(t.Context(), root, &tt.status)
			if err != nil || mark.settled != tt.settled {
				t.Errorf("%s: settled = %t, error = %v, want %t", tt.name, mark.settled, err, tt.settled)
			}
		}
	})
	t.Run("Should settle a change time only after the margin of its file system", func(t *testing.T) {
		t.Parallel()
		whole := time.Unix(1_700_000_000, 0)
		fine := whole.Add(time.Millisecond)
		for _, tt := range []struct {
			name    string
			changed time.Time
			age     time.Duration
			settled bool
		}{
			{name: "fine time at the margin", changed: fine, age: 100 * time.Millisecond},
			{name: "fine time after the margin", changed: fine, age: 101 * time.Millisecond, settled: true},
			{name: "whole second after the fine margin", changed: whole, age: time.Second},
			{name: "whole second at the margin", changed: whole, age: 2 * time.Second},
			{name: "whole second after the margin", changed: whole, age: 2001 * time.Millisecond, settled: true},
			{name: "time from the future", changed: fine, age: -time.Hour},
			{name: "no change time", age: time.Hour},
		} {
			if got := fileutil.SettledBefore(tt.changed, tt.changed.Add(tt.age)); got != tt.settled {
				t.Errorf("%s: settled = %t, want %t", tt.name, got, tt.settled)
			}
		}
	})
	t.Run("Should read the old path of a rename as a path and not as a record", func(t *testing.T) {
		t.Parallel()
		status := parseTreeStatus([]byte(strings.Join([]string{
			"# branch.head main",
			"2 R. N... 100644 100644 100644 aaaa aaaa R100 sub/moved file",
			"? sub/old",
			"1 .M N... 100644 100644 100644 aaaa aaaa other/outside",
			"? sub/new",
			"",
		}, "\x00")), "sub/")
		if !slices.Equal(status.untracked, []string{"new"}) ||
			!slices.Equal(status.changed, []string{"moved file", "new"}) || len(status.conflicted) != 0 {
			t.Fatalf("status = %+v", status)
		}
	})
	t.Run("Should detect edits during patch generation", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "c.go", "one\n")
		s := summary(t, e, root, Request{Scope: Uncommitted})
		originalRunner := e.runner
		e.runner = &mutatingRunner{
			StreamingGitRunner: originalRunner,
			mutate:             func() { write(t, root, "c.go", "two\n") },
		}
		if _, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: s.Revision},
			[]PatchTarget{{Path: "c.go"}},
		); !errors.Is(
			err,
			ErrStale,
		) {
			t.Fatalf("race: %v", err)
		}
	})
	t.Run("Should follow target identity and sensitivity for symlinks", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "target", "one\n")
		write(t, root, ".env", "secret")
		if err := os.Symlink("target", filepath.Join(root.AbsPath, "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(".env", filepath.Join(root.AbsPath, "alias")); err != nil {
			t.Fatal(err)
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		before, err := e.fingerprint(t.Context(), root, s.MergeBaseSHA, PatchTarget{Path: "link"})
		if err != nil {
			t.Fatal(err)
		}
		write(t, root, "target", "two\n")
		after, err := e.fingerprint(t.Context(), root, s.MergeBaseSHA, PatchTarget{Path: "link"})
		if err != nil || before == after {
			t.Fatalf("symlink fingerprint %v", err)
		}
		patches, err := e.Patches(t.Context(), root, req, []PatchTarget{{Path: "alias"}})
		if err != nil || !patches[0].Sensitive {
			t.Fatalf("resolved sensitivity: %v %+v", err, patches)
		}
	})
	t.Run("Should classify conflicts within a subtree", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		write(t, root, "sub/c.go", "base\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "conflict base")
		git(t, root, "switch", "-c", "other")
		write(t, root, "sub/c.go", "other\n")
		git(t, root, "commit", "-am", "other")
		git(t, root, "switch", "main")
		write(t, root, "sub/c.go", "main\n")
		git(t, root, "commit", "-am", "main")
		cmd := exec.CommandContext(
			t.Context(),
			"git",
			"-c",
			"user.name=Test",
			"-c",
			"user.email=test@example.com",
			"merge",
			"other",
		)
		cmd.Dir = root.AbsPath
		output, err := cmd.CombinedOutput()
		exit, ok := errors.AsType[*exec.ExitError](err)
		if !ok || exit.ExitCode() != 1 {
			t.Fatalf("merge did not reach a conflict: %s: %v", output, err)
		}
		root.AbsPath = filepath.Join(root.AbsPath, "sub")
		s := summary(t, e, root, Request{Scope: Uncommitted})
		if len(s.Files) != 1 || s.Files[0].Path != "c.go" || s.Files[0].Status != "conflicted" {
			t.Fatalf("conflict: %+v", s)
		}
		p, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: s.Revision},
			[]PatchTarget{{Path: "c.go"}},
		)
		if err != nil || len(p) != 1 || p[0].Fingerprint != s.Files[0].Fingerprint {
			t.Fatalf("conflicted patch: %v %+v", err, p)
		}
	})

	t.Run("Should compute fingerprints only for requested targets", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		for _, path := range []string{"c.go", "one", "two"} {
			write(t, root, path, "changed\n")
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		reader := &recordingReader{Reader: e.reader}
		e.reader = reader
		if _, err := e.Patches(
			t.Context(),
			root,
			Request{Scope: Uncommitted, Revision: s.Revision},
			[]PatchTarget{{Path: "c.go"}},
		); err != nil {
			t.Fatal(err)
		}
		if len(reader.paths) == 0 {
			t.Fatal("no file identity reads")
		}
		for _, path := range reader.paths {
			if path != "c.go" {
				t.Fatalf("unrequested identity read: %s", path)
			}
		}
	})

	t.Run("Should retain branch changes when the recorded worktree branch disappears", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		root.BaseRef = "deleted-integration"
		root.CreatedHead = summary(t, e, root, Request{Scope: Uncommitted}).HeadSHA
		write(t, root, "own.go", "own\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "own")
		s := summary(t, e, root, Request{})
		if s.Scope != Branch || s.BaseRef != root.CreatedHead || s.BaseSource != baseSourceWorktree ||
			!slices.Equal(changedPaths(s), []string{"own.go"}) {
			t.Fatalf("fallback review = %+v", s)
		}
		bases, err := e.Bases(t.Context(), root, "", 200)
		if err != nil || !bases.Resolvable {
			t.Fatalf("recorded start point = %+v, %v", bases, err)
		}
		req := Request{Scope: Branch, BaseRef: root.BaseRef}
		if _, err := e.Summary(t.Context(), root, req); !errors.Is(err, ErrBaseNotFound) {
			t.Fatalf("explicit missing branch error = %v", err)
		}
		root.CreatedHead = ""
		if got := summary(t, e, root, Request{Scope: Branch}); got.BaseRef != "main" ||
			got.BaseSource != baseSourceDefaultBranch {
			t.Fatalf("historical worktree without a recorded start = %+v", got)
		}
	})

	t.Run("Should resolve worktree remote and fallback bases", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		git(t, root, "update-ref", "refs/remotes/origin/develop", "HEAD")
		git(t, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
		s := summary(t, e, root, Request{Scope: Branch})
		if s.BaseRef != "origin/develop" || s.BaseSource != "default_branch" {
			t.Fatalf("default: %+v", s)
		}
		root.BaseRef = "main"
		s = summary(t, e, root, Request{Scope: Branch})
		if s.BaseSource != "worktree" || s.BaseRef != "main" {
			t.Fatalf("worktree: %+v", s)
		}
		root.BaseRef = s.HeadSHA
		bases, err := e.Bases(t.Context(), root, "", 200)
		if err != nil || !bases.Resolvable || bases.Default != nil {
			t.Fatalf("recorded commit: %v %+v, want a usable base without a name", err, bases)
		}
	})
	for _, remote := range []string{"origin", "upstream"} {
		t.Run("Should keep commits of the default branch out of a worktree review "+remote, func(t *testing.T) {
			t.Parallel()
			root, e := repo(t)
			root.BaseRef = "main"
			commitFile(t, root, "main", "foreign.go")
			trackDefaultBranch(t, root, remote)
			git(t, root, "switch", "-c", "feature", "main")
			write(t, root, "own.go", "own\n")
			git(t, root, "add", ".")
			git(t, root, "commit", "-m", "own")
			s := summary(t, e, root, Request{Scope: Branch})
			if s.BaseRef != "main" || s.BaseSource != "worktree" || !slices.Equal(changedPaths(s), []string{"own.go"}) {
				t.Fatalf("before the merge: %+v", s)
			}

			git(t, root, "merge", "--no-edit", remote+"/trunk")
			s = summary(t, e, root, Request{Scope: Branch})
			if s.BaseRef != remote+"/trunk" || s.BaseSource != "default_branch" ||
				!slices.Equal(changedPaths(s), []string{"own.go"}) {
				t.Fatalf("after the merge: %+v, want only own.go", s)
			}
			// The client sends the base of the summary with each detail request.
			summary(t, e, root, Request{Scope: Branch, BaseRef: s.BaseRef, Revision: s.Revision})
			bases, err := e.Bases(t.Context(), root, "", 200)
			if err != nil || !bases.Resolvable || bases.Default == nil || bases.Default.Ref != s.BaseRef {
				t.Fatalf("bases: %v %+v, want the base of the summary", err, bases)
			}
		})
	}
	t.Run("Should keep the parent of a stacked branch as base until the parent lands", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		root.BaseRef = "parent"
		commitFile(t, root, "main", "foreign.go")
		trackDefaultBranch(t, root, "origin")
		git(t, root, "switch", "-c", "parent", "main")
		write(t, root, "parent.go", "parent\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "parent")
		git(t, root, "switch", "-c", "child")
		write(t, root, "child.go", "child\n")
		git(t, root, "add", ".")
		git(t, root, "commit", "-m", "child")
		git(t, root, "merge", "--no-edit", "origin/trunk")
		s := summary(t, e, root, Request{Scope: Branch})
		if s.BaseRef != "parent" || s.BaseSource != "worktree" || slices.Contains(changedPaths(s), "parent.go") {
			t.Fatalf("stacked: %+v, want the parent as base", s)
		}

		git(t, root, "switch", "--detach", "origin/trunk")
		git(t, root, "merge", "--no-ff", "--no-edit", "parent")
		git(t, root, "update-ref", "refs/remotes/origin/trunk", "HEAD")
		git(t, root, "switch", "child")
		git(t, root, "merge", "--no-edit", "origin/trunk")
		s = summary(t, e, root, Request{Scope: Branch})
		if s.BaseRef != "origin/trunk" || !slices.Equal(changedPaths(s), []string{"child.go"}) {
			t.Fatalf("landed parent: %+v, want only child.go", s)
		}
	})
	t.Run("Should show every file of a repository without a commit as new", func(t *testing.T) {
		t.Parallel()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root, e := projectfiles.Root{AbsPath: dir}, NewEngine()
		git(t, root, "init", "-b", "main")
		write(t, root, "staged.go", "staged\n")
		git(t, root, "add", ".")
		write(t, root, "untracked.go", "one\ntwo\n")
		s := summary(t, e, root, Request{})
		if s.Scope != Uncommitted || s.HeadBranch != "main" || s.HeadSHA != "" || s.BaseRef != "" ||
			s.Totals.Additions != 3 || !slices.Equal(changedPaths(s), []string{"staged.go", "untracked.go"}) {
			t.Fatalf("summary: %+v", s)
		}
		req := Request{Scope: s.Scope, Revision: s.Revision}
		patches, err := e.Patches(t.Context(), root, req, []PatchTarget{{Path: "staged.go"}, {Path: "untracked.go"}})
		if err != nil || len(patches) != 2 || !strings.Contains(patches[0].Patch, "+staged") ||
			!strings.Contains(patches[1].Patch, "+two") {
			t.Fatalf("patches: %v %+v", err, patches)
		}
		contents, err := e.Contents(t.Context(), root, req, PatchTarget{Path: "staged.go"})
		if err != nil || contents.Old != nil || contents.New == nil || contents.New.Text != "staged\n" {
			t.Fatalf("contents: %v %+v", err, contents)
		}
		if _, err := e.Summary(t.Context(), root, Request{Scope: Branch}); !errors.Is(err, ErrBaseNotFound) {
			t.Fatalf("branch scope error = %v, want ErrBaseNotFound", err)
		}
		if bases, err := e.Bases(t.Context(), root, "", 200); err != nil || bases.Resolvable {
			t.Fatalf("bases: %v %+v, want no usable base", err, bases)
		}
		git(t, root, "commit", "-m", "first")
		if _, err := e.Summary(t.Context(), root, req); !errors.Is(err, ErrStale) {
			t.Fatalf("error after the first commit = %v, want ErrStale", err)
		}
	})
	t.Run("Should tell a folder without a repository from a failed Git read", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		inner := e.runner
		for command, read := range map[string]func() error{
			"rev-parse":    func() error { _, err := e.Summary(t.Context(), root, Request{}); return err },
			"for-each-ref": func() error { _, err := e.Bases(t.Context(), root, "", 200); return err },
		} {
			e.runner = failingChangesRunner{
				StreamingGitRunner: inner,
				cause:              context.DeadlineExceeded,
				command:            command,
			}
			if err := read(); !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) ||
				errors.Is(err, ErrNotARepository) {
				t.Fatalf("%s error = %v, want ErrUnavailable with the cause", command, err)
			}
		}

		e.runner = translatedGitRunner{inner}
		root.AbsPath = t.TempDir()
		if _, err := e.Summary(t.Context(), root, Request{}); !errors.Is(err, ErrNotARepository) {
			t.Fatalf("Summary(no repository) error = %v, want ErrNotARepository", err)
		}
		if _, err := e.Bases(t.Context(), root, "", 200); !errors.Is(err, ErrNotARepository) {
			t.Fatalf("Bases(no repository) error = %v, want ErrNotARepository", err)
		}
	})
	t.Run("Should discover drivers added between reads and preserve git state", func(t *testing.T) {
		t.Parallel()
		root, e := repo(t)
		marker := testutil.ConfigureGitReadMarkers(t, root.AbsPath)
		indexPath := filepath.Join(root.AbsPath, ".git", "index")
		configPath := filepath.Join(root.AbsPath, ".git", "config")
		beforeIndex, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		indexInfo, err := os.Stat(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		summary(t, e, root, Request{Scope: Uncommitted})
		git(t, root, "config", "filter.late.clean", "touch "+marker)
		write(t, root, ".gitattributes", "c.go filter=late\n")
		write(t, root, "c.go", "changed\n")
		beforeConfig, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		s := summary(t, e, root, Request{Scope: Uncommitted})
		req := Request{Scope: Uncommitted, Revision: s.Revision}
		if _, err := e.Patches(t.Context(), root, req, []PatchTarget{{Path: "c.go"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Contents(t.Context(), root, req, PatchTarget{Path: "c.go"}); err != nil {
			t.Fatal(err)
		}
		afterIndex, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		afterInfo, err := os.Stat(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		afterConfig, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(beforeIndex, afterIndex) || !indexInfo.ModTime().Equal(afterInfo.ModTime()) ||
			!bytes.Equal(beforeConfig, afterConfig) {
			t.Fatal("git state mutated")
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("late filter ran")
		}
	})
}

// snapshotRunner counts the Git processes. It calls beforeDiff and afterDiff around the diff of each
// snapshot, and beforeReads after the attribute lookup, which is the last command before the file reads.
type snapshotRunner struct {
	worktree.StreamingGitRunner
	calls, snapshots atomic.Int64
	beforeDiff       func(snapshot int64)
	afterDiff        func(snapshot int64)
	beforeReads      func(snapshot int64)
}

func (r *snapshotRunner) RunStreaming(
	ctx context.Context,
	dir string,
	fn worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	r.calls.Add(1)
	diff := slices.Contains(args, "--numstat")
	if diff && r.beforeDiff != nil {
		r.beforeDiff(r.snapshots.Load() + 1)
	}
	out, stderr, err := r.StreamingGitRunner.RunStreaming(ctx, dir, fn, args...)
	if diff {
		snapshot := r.snapshots.Add(1)
		if r.afterDiff != nil {
			r.afterDiff(snapshot)
		}
	}
	if r.beforeReads != nil && slices.Contains(args, "check-attr") {
		r.beforeReads(r.snapshots.Load())
	}
	return out, stderr, err
}

type mutatingRunner struct {
	worktree.StreamingGitRunner
	mutate func()
}

var _ worktree.StreamingGitRunner = (*mutatingRunner)(nil)

func (r *mutatingRunner) RunStreaming(
	ctx context.Context,
	dir string,
	fn worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	out, stderr, err := r.StreamingGitRunner.RunStreaming(ctx, dir, fn, args...)
	for _, arg := range args {
		if arg == "-U3" && r.mutate != nil {
			r.mutate()
			r.mutate = nil
			break
		}
	}
	return out, stderr, err
}

type recordingReader struct {
	mu sync.Mutex
	projectfiles.Reader
	paths []string
}

var _ projectfiles.Reader = (*recordingReader)(nil)

func (r *recordingReader) Read(
	ctx context.Context,
	root projectfiles.Root,
	path string,
	opts projectfiles.ReadOptions,
) (projectfiles.Content, error) {
	r.mu.Lock()
	r.paths = append(r.paths, path)
	r.mu.Unlock()
	return r.Reader.Read(ctx, root, path, opts)
}

// failingChangesRunner fails one Git command, which is diff by default.
type failingChangesRunner struct {
	worktree.StreamingGitRunner
	cause   error
	command string
}

func (r failingChangesRunner) RunStreaming(
	ctx context.Context,
	root string,
	visit worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	if slices.Contains(args, cmp.Or(r.command, "diff")) {
		return nil, nil, r.cause
	}
	return r.StreamingGitRunner.RunStreaming(ctx, root, visit, args...)
}

// translatedGitRunner replaces the English text of each Git error, as a translated Git does.
type translatedGitRunner struct{ worktree.StreamingGitRunner }

func (r translatedGitRunner) RunStreaming(
	ctx context.Context,
	root string,
	visit worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	out, stderr, err := r.StreamingGitRunner.RunStreaming(ctx, root, visit, args...)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("fatal: não é um repositório git: %w", exit)
	}
	return out, stderr, err
}

type batchCountingRunner struct {
	worktree.StreamingGitRunner
	worktree.GitInputRunner
	calls, diffs atomic.Int64
}

func (r *batchCountingRunner) RunStreaming(
	ctx context.Context,
	root string,
	visit worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	r.calls.Add(1)
	if slices.Contains(args, "-U3") {
		r.diffs.Add(1)
	}
	return r.StreamingGitRunner.RunStreaming(ctx, root, visit, args...)
}

func (r *batchCountingRunner) RunWithInput(
	ctx context.Context,
	root, input string,
	args ...string,
) ([]byte, []byte, error) {
	r.calls.Add(1)
	return r.GitInputRunner.RunWithInput(ctx, root, input, args...)
}

type summaryBlockingRunner struct {
	worktree.StreamingGitRunner
	started, release chan struct{}
	canceled         chan struct{}
	canceledOnce     sync.Once
	calls            atomic.Int64
}

func (r *summaryBlockingRunner) RunStreaming(
	ctx context.Context,
	root string,
	visit worktree.GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	if slices.Contains(args, "rev-parse") && slices.Contains(args, "HEAD") {
		if r.calls.Add(1) == 1 {
			close(r.started)
		}
		select {
		case <-r.release:
		case <-ctx.Done():
			if r.canceled != nil {
				r.canceledOnce.Do(func() { close(r.canceled) })
			}
			return nil, nil, ctx.Err()
		}
	}
	return r.StreamingGitRunner.RunStreaming(ctx, root, visit, args...)
}

type summaryWaitContext struct {
	context.Context
	observed chan struct{}
	once     sync.Once
}

func (c *summaryWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.observed) })
	return c.Context.Done()
}

type patchSafetyReader struct {
	projectfiles.Reader
	calls, failAt int
	cause         error
}

func (r *patchSafetyReader) Read(
	ctx context.Context,
	root projectfiles.Root,
	path string,
	opts projectfiles.ReadOptions,
) (projectfiles.Content, error) {
	if path == "allowed.go" {
		r.calls++
		if r.calls == r.failAt {
			return projectfiles.Content{}, r.cause
		}
	}
	return r.Reader.Read(ctx, root, path, opts)
}
