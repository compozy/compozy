package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/fileutil"
)

func (s *Service) resolveBaseRef(ctx context.Context, root, requested string) (string, string, error) {
	ref := strings.TrimSpace(requested)
	if ref == "" {
		var err error
		if ref, err = s.defaultBaseRef(ctx, root); err != nil {
			return "", "", err
		}
	}
	stdout, stderr, err := s.runner.Run(ctx, root, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", "", refusal(ErrBaseRefNotFound, diagnostics.RedactAndBound(string(stderr), 2048))
	}
	return ref, strings.TrimSpace(string(stdout)), nil
}

// defaultBaseRef returns the default branch of the remote, or the current branch when the remote has none.
func (s *Service) defaultBaseRef(ctx context.Context, root string) (string, error) {
	remote, known, err := RemoteDefaultBranch(ctx, ReadGitWith(s.runner, root))
	if err != nil {
		s.logger.WarnContext(ctx, "worktree remote default branch is unavailable; the current branch is the base",
			"error", diagnostics.RedactAndBound(err.Error(), 2048))
	}
	if known {
		return s.newestDefaultBranch(ctx, root, remote), nil
	}
	stdout, stderr, err := s.runner.Run(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", refusal(ErrBaseRefNotFound, diagnostics.RedactAndBound(string(stderr), 2048))
	}
	return strings.TrimSpace(string(stdout)), nil
}

// newestDefaultBranch prefers the remote-tracking branch. A person who works only in worktrees does not move the
// local default branch, so it can be old. The local branch wins when it has commits that the remote does not have.
func (s *Service) newestDefaultBranch(ctx context.Context, root string, remote RemoteBranch) string {
	local := "refs/heads/" + remote.Branch
	_, _, err := s.runner.Run(ctx, root, "merge-base", "--is-ancestor", local, remote.Ref())
	if err == nil {
		return remote.Name()
	}
	if gitExitedWithCode(err, 1) {
		return remote.Branch
	}
	// Git cannot compare the branches when this repository has only one of them.
	if _, _, err := s.runner.Run(ctx, root, "show-ref", "--verify", "--quiet", local); err == nil {
		return remote.Branch
	}
	return remote.Name()
}

// ResolveCommit pins a ref using the service's configured Git runner and repository lock.
func (s *Service) ResolveCommit(ctx context.Context, path, ref string) (string, error) {
	commonDir, err := s.commonDir(ctx, path)
	if err != nil {
		return "", err
	}
	release, err := s.locks.Acquire(ctx, commonDir)
	if err != nil {
		return "", err
	}
	defer release()
	_, sha, err := s.resolveBaseRef(ctx, path, ref)
	return sha, err
}

func (s *Service) commonDir(ctx context.Context, root string) (string, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrWorkspaceNotGitBacked
		}
		return "", fmt.Errorf("worktree: inspect workspace Git metadata: %w", err)
	}
	stdout, stderr, err := s.runner.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf(
			"worktree: resolve Git common directory: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048),
			err,
		)
	}
	return fileutil.CanonicalExistingDirectory(strings.TrimSpace(string(stdout)))
}

// worktreeAdminRoot resolves the admin root below the canonical common directory.
// Git can remove the last entry and its parent. A dangling link is not an absent root.
func worktreeAdminRoot(commonDir string) (string, error) {
	path := filepath.Join(commonDir, "worktrees")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("worktree: inspect Git admin root: %w", err)
	}
	if info.IsDir() {
		return path, nil
	}
	root, err := fileutil.CanonicalExistingDirectoryExact(path)
	if err != nil {
		return "", fmt.Errorf("worktree: resolve Git admin root: %w", err)
	}
	contained, err := fileutil.PathWithinRoot(commonDir, root)
	if err != nil || !contained || root == commonDir {
		return "", fmt.Errorf(
			"worktree: Git admin root must stay below the common directory: %w",
			fileutil.ErrPathOutsideRoot,
		)
	}
	return root, nil
}

func (s *Service) resolveGitDir(ctx context.Context, root string) (string, error) {
	stdout, stderr, err := s.runner.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return "", fmt.Errorf(
			"worktree: resolve Git directory: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048),
			err,
		)
	}
	return fileutil.CanonicalExistingDirectory(strings.TrimSpace(string(stdout)))
}

func (s *Service) readWorktreeList(ctx context.Context, root, commonDir string) ([]GitWorktree, error) {
	if _, ok := s.runner.(GitBudgetStreamRunner); ok {
		budget, cancel := context.WithTimeout(ctx, defaultGitTimeout)
		defer cancel()
		return s.streamWorktreeList(budget, root, commonDir)
	}
	stdout, stderr, err := s.runner.Run(ctx, root, "--git-dir", commonDir, "worktree", "list", "--porcelain", "-z")
	if err == nil && len(stdout) >= maxGitOutputBytes {
		return nil, errors.New("worktree: the worktree list reached the Git output limit")
	}
	return parseGitWorktrees(stdout, stderr, err)
}

func (s *Service) streamWorktreeList(ctx context.Context, root, commonDir string) ([]GitWorktree, error) {
	return parseGitWorktrees(s.checkoutCommand(ctx, root, true,
		gitDirFlag, commonDir, worktreeDescriptorName, "list", "--porcelain", "-z"))
}

func parseGitWorktrees(stdout, stderr []byte, err error) ([]GitWorktree, error) {
	if err != nil {
		return nil, fmt.Errorf(
			"worktree: list Git worktrees: %s: %w",
			diagnostics.RedactAndBound(string(stderr), 2048),
			err,
		)
	}
	if len(stdout) != 0 && stdout[len(stdout)-1] != 0 {
		return nil, errors.New("worktree: incomplete Git listing")
	}
	return ParseWorktreeList(stdout)
}
