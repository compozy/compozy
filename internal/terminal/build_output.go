package terminal

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"golang.org/x/sys/execabs"
)

// GeneratedRemoval verifies each output directory against the worktree and its index.
func GeneratedRemoval(argv []string, cwd string, roots []string, owned bool) bool {
	if len(argv) < 2 || normalizedExecutable(argv[0]) != "rm" || !filepath.IsAbs(cwd) {
		return false
	}
	_, _, targets := destructiveRemoveShape(argv[1:])
	if len(targets) == 0 || destructiveRemoveTargetsRoot(argv[1:]) {
		return false
	}
	if !validRemovalArguments(argv[1:]) {
		return false
	}
	cwd, err := fileutil.CanonicalExistingDirectoryExact(cwd)
	if err != nil || !inspectionPath(cwd, cwd, roots) {
		return false
	}
	git, ok := inspectionExecutable(gitExecutable, cwd, roots)
	if !ok || !inspectionGitConfig(git, cwd) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, target := range targets {
		if !owned &&
			!slices.Contains(
				[]string{"dist", "build", "target", "node_modules", "coverage", ".next"},
				filepath.Base(target),
			) {
			return false
		}
		if !inspectionPath(target, cwd, roots) {
			return false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(cwd, target)
		}
		if !generatedOutput(ctx, target, roots, git, cwd) {
			return false
		}
	}
	return true
}

func validRemovalArguments(args []string) bool {
	for _, arg := range args {
		if strings.TrimSpace(arg) != arg || strings.ContainsAny(arg, "*?[]{}$\\") ||
			slices.Contains(strings.Split(filepath.ToSlash(arg), "/"), "..") {
			return false
		}
		if strings.HasPrefix(arg, "-") && arg != "--" && arg != "--recursive" && arg != "--force" &&
			strings.Trim(arg[1:], "rRf") != "" {
			return false
		}
	}
	return true
}

// inspectionPath already checked the resolved prefix against the workspace roots.
func generatedOutput(ctx context.Context, target string, roots []string, git, cwd string) bool {
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		resolved, err := fileutil.CanonicalPathWithExistingPrefix(target)
		return err == nil && resolved == target && !fileutil.Sensitive(resolved)
	}
	return generatedDirectory(ctx, target, roots) && ignoredAndUntracked(ctx, git, cwd, target)
}

func generatedDirectory(ctx context.Context, path string, roots []string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path || fileutil.Sensitive(resolved) {
		return false
	}
	for _, root := range roots {
		base, err := fileutil.CanonicalExistingDirectoryExact(root)
		if err != nil || base == resolved {
			return false
		}
	}
	err = filepath.WalkDir(resolved, func(name string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == resolved && !item.IsDir() || strings.EqualFold(item.Name(), ".git") || fileutil.Sensitive(name) {
			return fs.ErrPermission
		}
		return ctx.Err()
	})
	return err == nil
}

func ignoredAndUntracked(ctx context.Context, git, cwd, target string) bool {
	check := func(args ...string) bool {
		// #nosec G204 -- The caller validates Git and supplies a literal path after the option terminator.
		cmd := execabs.CommandContext(
			ctx,
			git,
			append([]string{"--no-pager", "-c", "core.fsmonitor=false"}, args...)...)
		cmd.Dir = cwd
		cmd.Env = []string{
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_OPTIONAL_LOCKS=0",
			"GIT_NO_LAZY_FETCH=1",
		}
		cmd.WaitDelay = time.Second
		cmd.Stdout = noTrackedFiles{}
		return cmd.Run() == nil
	}
	return check("check-ignore", "--quiet", "--", target) &&
		check("--literal-pathspecs", "ls-files", "--cached", "--", target)
}

type noTrackedFiles struct{}

func (noTrackedFiles) Write([]byte) (int, error) { return 0, errors.New("tracked build output") }
