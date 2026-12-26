package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/worktree"
)

func checkPurgeWorktrees(ctx context.Context, runtime *runtimeContext) error {
	home, err := filepath.EvalSymlinks(runtime.HomePaths.HomeDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return wrapCLIError("cli: inspect worktree folder %q", err, runtime.HomePaths.HomeDir)
	}
	candidates, err := purgeWorktreePaths(ctx, runtime, home)
	if err != nil {
		return wrapCLIError("cli: inspect worktree folder %q", err, home)
	}
	git := worktree.NewDeferredGitRunner(0)
	var unsafe []string
	for _, path := range slices.Sorted(maps.Keys(candidates)) {
		if err := ctx.Err(); err != nil {
			return err
		}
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
	if len(unsafe) > 0 {
		return cliErrorf(
			"cli: purge refused. Save or move the worktrees with changed, untracked, ignored or unreadable files first: %s",
			strings.Join(unsafe, ", "),
		)
	}
	return ctx.Err()
}

func purgeWorktreePaths(ctx context.Context, runtime *runtimeContext, home string) (map[string]bool, error) {
	paths := runtime.HomePaths
	candidates := make(map[string]bool)
	info, err := os.Stat(paths.DatabaseFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil && info.Size() > 0 {
		registered, err := globaldb.ReadPurgeWorktreePaths(ctx, paths.DatabaseFile)
		if err != nil {
			return nil, err
		}
		for _, path := range registered {
			resolved, err := purgePathInsideHome(home, path)
			if err != nil {
				return nil, err
			}
			if resolved != "" {
				candidates[resolved] = true
			}
		}
	}
	// An interrupted checkout may still lack a registry entry.
	original := compozyconfig.DefaultWorktreesConfig().ResolveRoot(paths)
	for _, root := range slices.Compact([]string{original, runtime.Config.Worktrees.ResolveRoot(paths)}) {
		projects, err := purgeSubdirectories(home, root)
		if err != nil {
			return nil, err
		}
		for _, project := range projects {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entries, err := purgeSubdirectories(home, project)
			if err != nil {
				return nil, err
			}
			for _, path := range entries {
				candidates[path] = true
			}
		}
	}
	return candidates, nil
}

func purgeSubdirectories(home, parent string) ([]string, error) {
	dir, err := purgePathInsideHome(home, parent)
	if err != nil || dir == "" {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		path, err := purgePathInsideHome(home, filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// RemoveAll deletes links but does not follow them. Only physical paths under the home are at risk.
func purgePathInsideHome(home, path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	inside, err := fileutil.PathWithinRoot(home, resolved)
	if err != nil || !inside {
		return "", err
	}
	return resolved, nil
}
