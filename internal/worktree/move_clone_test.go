package worktree

import (
	"errors"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

func TestCloneMoveOrigin(t *testing.T) {
	t.Parallel()
	t.Run("Should not use a parent repository as the project origin [UT-038]", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		folder := filepath.Join(f.source, "nested")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		if origin, err := s.ProjectOrigin(t.Context(), folder); !errors.Is(err, ErrMoveNotGit) || origin != "" {
			t.Fatalf("nested origin = %q, %v", origin, err)
		}
	})
	// UT-009: origin validation and noninteractive clone behavior belong to the Git boundary.
	t.Run("Should reject unsupported origins before creating the clone root", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		root := filepath.Join(f.root, "clones")
		for _, tc := range []struct{ origin, scheme string }{
			{"file:///org/mugshot.git", "file"},
			{"git://example.test/org/mugshot.git", "git"},
			{"http://example.test/org/mugshot.git", "http"},
			{"http://127.0.0.1/org/mugshot.git", "http"},
		} {
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			_, err := s.CloneOrigin(t.Context(), nil, root, tc.origin)
			refusal, ok := errors.AsType[*ErrMoveOriginTransportUnsupported](err)
			if !ok || refusal.Scheme != tc.scheme {
				t.Fatalf("clone %s: %v, want unsupported %s", tc.origin, err, tc.scheme)
			}
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("clone root exists after a rejected origin: %v", err)
		}
	})
	t.Run("Should redact Git auth failures and release the failed clone directory", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Git subprocess fixture uses POSIX shell")
		}
		f := newMoveFixture(t)
		root := filepath.Join(f.root, "clones")
		f.write(f.root, "git", `#!/bin/sh
if [ "$1" = ls-remote ]; then
  printf '%s\n' "$4"
  exit 0
fi
printf '%s\n' "$GIT_TERMINAL_PROMPT" "$GIT_ALLOW_PROTOCOL" > git-environment
printf '%s\n' 'fatal: Authentication failed for https://operator:clone-secret@example.test/org/mugshot.git' >&2
exit 1
`)
		f.runner.executable = filepath.Join(f.root, "git")
		if err := os.Chmod(f.runner.executable, 0o700); err != nil {
			t.Fatal(err)
		}
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		_, err := cloneFixtureOrigin(t, s, root, "https://example.test/org/mugshot.git")
		if _, ok := errors.AsType[*ErrMoveCloneFailed](
			err,
		); !ok || !strings.Contains(err.Error(), "Authentication failed") ||
			strings.Contains(err.Error(), "clone-secret") {
			t.Fatalf("expected redacted authentication failure, got %v", err)
		}
		f.expectFile(root, "git-environment", "0\nhttps:ssh\n")
		if _, err := os.Stat(filepath.Join(root, "mugshot")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed clone directory remains: %v", err)
		}
	})
	t.Run("Should clone a loopback origin beside an occupied folder", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		origin := serveMoveCloneFixture(t, f)
		root := filepath.Join(f.root, "clones")
		occupied := filepath.Join(root, "mugshot")
		f.git(f.root, "init", "-b", "main", occupied)
		f.write(occupied, "keep", "existing project")
		s := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		path, err := cloneFixtureOrigin(t, s, root, origin)
		if err != nil || path != occupied+"-2" {
			t.Fatalf("clone = %q, %v; want %q", path, err, occupied+"-2")
		}
		f.expectFile(occupied, "keep", "existing project")
	})
	// UT-104: the cloned root leaves origin's default branch available to ImportMove.
	t.Run("Should leave the default branch available for the incoming worktree", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		origin := serveMoveCloneFixture(t, f)
		s := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		path, err := cloneFixtureOrigin(t, s, filepath.Join(f.root, "clones"), origin)
		if err != nil {
			t.Fatal(err)
		}
		list := f.git(path, "worktree", "list", "--porcelain")
		if !strings.Contains(list, "\ndetached") || strings.Contains(list, "\nbranch ") {
			t.Fatalf("new project root must be detached: %s", list)
		}
		checkMoveEqual(t, f.git(path, "rev-parse", "HEAD"), f.git(path, "rev-parse", "origin/HEAD"))
		f.expectFile(path, "a.txt", "before\n")
		f.git(f.source, "remote", "set-url", "origin", origin)
		f.write(f.source, "a.txt", "incoming\n")
		f.ws.Root = path
		checkout, err := s.ImportMove(t.Context(), f.ws, f.importInput(f.capture(s, f.source)))
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, checkout.Branch, "main")
		f.expectFile(checkout.Path, "a.txt", "incoming\n")
		f.expectFile(path, "a.txt", "before\n")
	})
}

func serveMoveCloneFixture(t *testing.T, f moveFixture) string {
	t.Helper()
	f.git(f.source, "branch", "-m", "main")
	if err := os.Mkdir(filepath.Join(f.root, "fixtures"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.git(f.root, "clone", "--bare", f.source, filepath.Join(f.root, "fixtures", "mugshot.git"))
	server := httptest.NewServer(
		&cgi.Handler{Path: f.runner.executable, Root: "/", Dir: f.root, Args: []string{"http-backend"},
			Env: []string{"GIT_PROJECT_ROOT=" + f.root, "GIT_HTTP_EXPORT_ALL=1"}},
	)
	t.Cleanup(server.Close)
	return server.URL + "/fixtures/mugshot.git"
}

func cloneFixtureOrigin(t *testing.T, service *Service, root, origin string) (string, error) {
	t.Helper()
	canonical, err := fileutil.CanonicalPathWithExistingPrefix(root)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := fileutil.OpenOrCreateDirectory(canonical, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	path, err := service.CloneOrigin(t.Context(), stage, canonical, origin)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.Base(path)), nil
}
