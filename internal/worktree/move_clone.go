package worktree

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
)

type ErrMoveCloneFailed struct{ Diagnostic string }

func (e *ErrMoveCloneFailed) Error() string { return "move_clone_failed: " + e.Diagnostic }

// Git can print a token as the only user information in a rewritten URL.
var cloneURLLogin = regexp.MustCompile(`(://)[^/@\s]+@`)

// CloneDiagnostic removes URL credentials before the diagnostic crosses a computer boundary.
func CloneDiagnostic(message string) string {
	return diagnostics.RedactAndBound(cloneURLLogin.ReplaceAllString(message, "$1"), setupDiagnosticLimit)
}

func moveCloneFailure(err error) error {
	return &ErrMoveCloneFailed{Diagnostic: CloneDiagnostic(err.Error())}
}

// PublicMoveOrigin strips credentials while retaining the SSH login name.
func PublicMoveOrigin(origin string) (string, error) {
	if !strings.Contains(origin, "://") {
		return origin, nil
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return "", err
	}
	if parsed.User != nil && parsed.Scheme == sshTransport {
		parsed.User = url.User(parsed.User.Username())
	} else {
		parsed.User = nil
	}
	return parsed.String(), nil
}

// ProjectOrigin requires a repository at the registered root. Git would otherwise use a parent repository.
func (s *Service) ProjectOrigin(ctx context.Context, root string) (string, error) {
	if _, err := s.commonDir(ctx, root); err != nil {
		if errors.Is(err, ErrWorkspaceNotGitBacked) {
			return "", ErrMoveNotGit
		}
		return "", err
	}
	return s.MoveOrigin(ctx, root)
}

// CloneOrigin creates a normal project checkout with no branch held at its root.
func (s *Service) CloneOrigin(
	ctx context.Context, stage *fileutil.Directory, root, origin string,
) (_ string, err error) {
	protocols, err := moveOriginProtocols(origin, s.allowMoveLoopbackHTTP)
	if err != nil {
		return "", err
	}
	key, err := NormalizeRepoKey(origin)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	origin, err = PublicMoveOrigin(origin)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	// Preserve the repository's case even though its identity key is case-insensitive.
	_, name, _ := strings.CutLast(strings.TrimRight(origin, "/"), "/")
	name = strings.TrimSuffix(name, ".git")
	if !filepath.IsAbs(root) || !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." ||
		strings.EqualFold(name, ".git") {
		return "", moveCloneFailure(errors.New("invalid clone directory"))
	}
	git, err := s.moveGit(root)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	parent, err := stage.ReopenForMutation(root)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	defer parent.Close()
	effective, err := s.resolveMoveCloneURL(ctx, &git, origin, key, protocols)
	if err != nil {
		return "", err
	}
	base, checkout, err := reserveMoveClonePath(ctx, parent, name)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	defer checkout.Close()
	path := filepath.Join(root, base)
	defer func() {
		if err != nil {
			err = moveCloneFailure(errors.Join(err, checkout.RemoveBoundTree()))
		}
	}()

	if err := checkClonePath(checkout, path); err != nil {
		return "", err
	}
	git.options.timeout = moveOriginTimeout
	args := []string{"clone", "--no-checkout", "--no-recurse-submodules", "--", origin, path}
	if strings.HasPrefix(effective, "http://") {
		args = append([]string{"-c", "http.followRedirects=false"}, args...)
	}
	if err := git.command(ctx, args...); err != nil {
		return "", err
	}
	if err := checkClonePath(checkout, path); err != nil {
		return "", err
	}
	git.path, git.options.timeout = path, moveCommandTimeout
	if err := git.command(ctx, "switch", "--detach", "refs/remotes/origin/HEAD"); err != nil {
		return "", err
	}
	return path, checkClonePath(checkout, path)
}

func (s *Service) resolveMoveCloneURL(
	ctx context.Context, git *moveGit, origin, key, protocols string,
) (string, error) {
	// Resolve insteadOf before Git opens a connection, including in loopback fixtures.
	effective, err := git.value(ctx, "ls-remote", "--get-url", "--", origin)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	git.options.protocols, err = moveOriginProtocols(
		effective,
		s.allowMoveLoopbackHTTP && protocols == "https:ssh:http",
	)
	if err != nil {
		return "", err
	}
	if effectiveKey, err := NormalizeRepoKey(effective); err != nil || effectiveKey != key {
		return "", moveCloneFailure(errors.New("the target Git URL rewrite changes the project identity"))
	}
	return effective, nil
}

func (s *Service) ValidateMoveOrigin(origin string) error {
	_, err := moveOriginProtocols(origin, s.allowMoveLoopbackHTTP)
	return err
}

func checkClonePath(held *fileutil.Directory, path string) error {
	current, err := held.ReopenForMutation(path)
	if err != nil {
		return err
	}
	return current.Close()
}

func reserveMoveClonePath(
	ctx context.Context, parent *fileutil.Directory, name string,
) (string, *fileutil.Directory, error) {
	candidate := name
	for suffix := 2; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		created, err := parent.CreateDirectory(candidate, 0o700)
		if errors.Is(err, os.ErrExist) {
			candidate = fmt.Sprintf("%s-%d", name, suffix)
			continue
		}
		if err != nil {
			return "", nil, err
		}
		return bindCloneDirectory(parent, created, candidate)
	}
}

func bindCloneDirectory(parent, created *fileutil.Directory, candidate string) (string, *fileutil.Directory, error) {
	defer created.Close()
	held, err := parent.OpenDirectoryForMove(candidate)
	if err != nil {
		return "", nil, err
	}
	before, beforeErr := created.Stat()
	after, afterErr := held.Stat()
	if beforeErr != nil || afterErr != nil || !os.SameFile(before, after) {
		return "", nil, errors.Join(fileutil.ErrInvalidPath, beforeErr, afterErr, held.Close())
	}
	return candidate, held, nil
}
