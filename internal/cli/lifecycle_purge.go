package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/worktree"
)

func checkPurgeWorktrees(ctx context.Context, runtime *runtimeContext) error {
	paths := runtime.HomePaths
	// A change of placement root does not move earlier worktrees.
	original := compozyconfig.DefaultWorktreesConfig().ResolveRoot(paths)
	roots := []string{original}
	if current := runtime.Config.Worktrees.ResolveRoot(paths); current != original {
		roots = append(roots, current)
	}
	git := worktree.NewDeferredGitRunner(0)
	var unsafe []string
	for _, root := range roots {
		inside, err := fileutil.PathWithinRoot(paths.HomeDir, root)
		if err != nil {
			return err
		}
		if !inside {
			continue
		}
		info, err := os.Lstat(root)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return wrapCLIError("cli: inspect worktree folder %q", err, root)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_, resolved, err := fileutil.ResolveExistingPathWithinRoot(paths.HomeDir, root)
		if err != nil {
			return wrapCLIError("cli: inspect worktree folder %q", err, root)
		}
		atRisk, err := uncommittedWorktrees(ctx, git, resolved)
		if err != nil {
			return wrapCLIError("cli: inspect worktree folder %q", err, root)
		}
		unsafe = append(unsafe, atRisk...)
	}
	if len(unsafe) > 0 {
		return cliErrorf(
			"cli: purge refused. Save or move the worktrees with changed, untracked, ignored or unreadable files first: %s",
			strings.Join(unsafe, ", "),
		)
	}
	return ctx.Err()
}

func uncommittedWorktrees(ctx context.Context, git worktree.GitRunner, root string) ([]string, error) {
	projects, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var unsafe []string
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, project.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			path := filepath.Join(dir, entry.Name())
			marker, err := os.Lstat(filepath.Join(path, ".git"))
			if err != nil || !marker.Mode().IsRegular() {
				// An incomplete checkout or a standalone clone can contain the only copy.
				unsafe = append(unsafe, fmt.Sprintf("%q", path))
				continue
			}
			status, _, err := git.Run(ctx, path, "--no-optional-locks", "-c", "core.fsmonitor=false",
				"status", "--porcelain", "--untracked-files=all", "--ignored=matching", "--ignore-submodules=none")
			if err != nil || len(status) > 0 {
				unsafe = append(unsafe, fmt.Sprintf("%q", path))
			}
		}
	}
	return unsafe, nil
}
