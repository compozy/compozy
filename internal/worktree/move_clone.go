package worktree

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

type ErrMoveCloneFailed struct{ Diagnostic string }

func (e *ErrMoveCloneFailed) Error() string { return "move_clone_failed: " + e.Diagnostic }

func moveCloneFailure(err error) error {
	return &ErrMoveCloneFailed{Diagnostic: diagnostics.RedactAndBound(err.Error(), setupDiagnosticLimit)}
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

// CloneOrigin creates a normal project checkout with no branch held at its root.
func (s *Service) CloneOrigin(ctx context.Context, root, origin string) (_ string, err error) {
	protocols, err := moveOriginProtocols(origin, s.allowMoveLoopbackHTTP)
	if err != nil {
		return "", err
	}
	key, err := s.OriginKey(ctx, origin)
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
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", moveCloneFailure(err)
	}
	effective, err := s.resolveMoveCloneURL(ctx, &git, origin, key, protocols)
	if err != nil {
		return "", err
	}
	path, err := reserveMoveClonePath(ctx, root, name)
	if err != nil {
		return "", moveCloneFailure(err)
	}
	defer func() {
		if err != nil {
			err = moveCloneFailure(errors.Join(err, os.RemoveAll(path)))
		}
	}()

	git.options.timeout = moveOriginTimeout
	args := []string{"clone", "--no-checkout", "--no-recurse-submodules", "--", origin, path}
	if strings.HasPrefix(effective, "http://") {
		args = append([]string{"-c", "http.followRedirects=false"}, args...)
	}
	if err := git.command(ctx, args...); err != nil {
		return "", err
	}
	git.path, git.options.timeout = path, moveCommandTimeout
	if err := git.command(ctx, "switch", "--detach", "refs/remotes/origin/HEAD"); err != nil {
		return "", err
	}
	return path, nil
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
	if effectiveKey, err := s.OriginKey(ctx, effective); err != nil || effectiveKey != key {
		return "", moveCloneFailure(errors.New("the target Git URL rewrite changes the project identity"))
	}
	return effective, nil
}

func (s *Service) ValidateMoveOrigin(origin string) error {
	_, err := moveOriginProtocols(origin, s.allowMoveLoopbackHTTP)
	return err
}

func reserveMoveClonePath(ctx context.Context, root, name string) (string, error) {
	candidate := name
	for suffix := 2; ; suffix++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		path := filepath.Join(root, candidate)
		err := os.Mkdir(path, 0o700)
		if !errors.Is(err, os.ErrExist) {
			return path, err
		}
		candidate = fmt.Sprintf("%s-%d", name, suffix)
	}
}
