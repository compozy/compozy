package changes

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/projectfiles"
)

// gitFatalExitCode is the exit code of Git for a fatal error.
const gitFatalExitCode = 128

// headCommit returns the commit of HEAD. The commit is empty when the repository has no commit yet.
func (e *GitEngine) headCommit(ctx context.Context, root projectfiles.Root) (string, error) {
	head, err := e.git(ctx, root, 256, "rev-parse", "--verify", "HEAD")
	if err == nil {
		return strings.TrimSpace(string(head)), nil
	}
	if stateErr := e.workTreeError(ctx, root, err); stateErr != nil {
		return "", stateErr
	}
	// HEAD names a branch that has no commit. Without a branch, HEAD itself is not readable.
	if _, refErr := e.git(ctx, root, 4096, "symbolic-ref", "--quiet", "HEAD"); refErr != nil {
		return "", gitUnavailable(err)
	}
	return "", nil
}

// workTreeError separates a folder without a repository from a repository that Git cannot read now. It returns nil
// when Git can read the working tree, so the cause has another reason.
func (e *GitEngine) workTreeError(ctx context.Context, root projectfiles.Root, cause error) error {
	if exit, ok := errors.AsType[*exec.ExitError](cause); !ok || exit.ExitCode() != gitFatalExitCode {
		return gitUnavailable(cause)
	}
	inside, err := e.git(ctx, root, 64, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		if outsideRepository(root.AbsPath, err) {
			return ErrNotARepository
		}
		return gitUnavailable(err)
	}
	// A bare repository has no files to compare.
	if strings.TrimSpace(string(inside)) != "true" {
		return ErrNotARepository
	}
	return nil
}

// outsideRepository reports whether Git found no repository. Git translates its messages, so the search for a .git
// entry gives the answer when the text is not in English.
func outsideRepository(root string, cause error) bool {
	if strings.Contains(cause.Error(), "not a git repository") {
		return true
	}
	if exit, ok := errors.AsType[*exec.ExitError](cause); !ok || exit.ExitCode() != gitFatalExitCode {
		return false
	}
	for dir := filepath.Clean(root); ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if dir == filepath.Dir(dir) {
			return true
		}
	}
}

// resolveUnborn compares a repository without a commit with the empty tree. Every file is then a new file.
func (e *GitEngine) resolveUnborn(
	ctx context.Context,
	root projectfiles.Root,
	req Request,
	s Summary,
) (Summary, error) {
	if s.Scope == Branch {
		return s, ErrBaseNotFound
	}
	s.Scope = Uncommitted
	// The Git process has an empty input, and the tree of an empty input is the empty tree.
	tree, err := e.git(ctx, root, 256, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return s, gitUnavailable(err)
	}
	s.MergeBaseSHA = strings.TrimSpace(string(tree))
	return pinned(s, req)
}

// gitUnavailable marks a failed Git read that can succeed later.
func gitUnavailable(cause error) error { return fmt.Errorf("%w: %w", ErrUnavailable, cause) }
