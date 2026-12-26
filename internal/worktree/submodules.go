package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	submoduleFile     = ".gitmodules"
	submoduleStoreDir = "modules"
	// submodulePathKeys matches the folder key of each submodule in .gitmodules.
	submodulePathKeys = `^submodule\..*\.path$`
)

// projectSubmodules returns the submodule folders that have files in the project folder. A submodule that is empty
// there too stays out of the result, because the project works without it. A failed read gives no folders: they feed
// a notice, and a notice must not stop the read of a worktree.
func (s *Service) projectSubmodules(ctx context.Context, root string) []string {
	info, err := os.Lstat(filepath.Join(root, submoduleFile))
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	stdout, _, err := s.runner.Run(
		ctx, root, "config", "--null", "--file", submoduleFile, "--get-regexp", submodulePathKeys,
	)
	if err != nil {
		if !gitExitedWithCode(err, 1) {
			s.logger.DebugContext(ctx, "worktree submodule folders are unknown", "error", err)
		}
		return nil
	}
	var folders []string
	for entry := range strings.SplitSeq(string(stdout), "\x00") {
		if _, folder, found := strings.Cut(entry, "\n"); found {
			folders = append(folders, folder)
		}
	}
	return submoduleFolders(root, folders, true)
}

// submoduleFolders returns the folders of the checkout that have files, or the folders that have none. A folder that
// is absent, is outside the checkout or cannot be read is in neither result.
func submoduleFolders(checkout string, folders []string, filled bool) []string {
	if len(folders) == 0 {
		return nil
	}
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return nil
	}
	defer root.Close()
	var selected []string
	for _, folder := range folders {
		if hasFiles, folderErr := folderHasFiles(root, folder); folderErr == nil && hasFiles == filled {
			selected = append(selected, folder)
		}
	}
	return selected
}

func folderHasFiles(root *os.Root, folder string) (hasFiles bool, err error) {
	info, err := root.Lstat(folder)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("worktree: submodule path is not a folder")
	}
	directory, err := root.Open(folder)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	_, err = directory.Readdirnames(1)
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	return err == nil, err
}

// RemoveWithSubmodules requests forced Git removal only for populated submodules.
// The caller accepts loss of writes between inspection and deletion. This does
// not override the session, hook, file or history checks or a Git lock.
func (s *Service) RemoveWithSubmodules(ctx context.Context, workspaceID, id string) (*RemovalRefusal, error) {
	return s.remove(ctx, workspaceID, id, removalMode{forceSubmodules: true})
}

// A declaration can survive the removal of a Git link, or be absent while
// the index still holds one. Only the index identifies a populated checkout.
func (s *Service) checkSubmoduleConsent(
	ctx context.Context, item Worktree, risk RemovalRisk,
) (*RemovalRefusal, error) {
	children, err := s.populatedGitlinks(ctx, item.Path)
	if err != nil {
		return nil, errors.Join(ErrSafetyCheckFailed, err)
	}
	if len(children) != 0 {
		return &RemovalRefusal{Code: ErrSubmodulesRequireConfirmation.Error(), Risk: risk},
			errors.Join(ErrSubmodulesRequireConfirmation, ErrRemovalFailed)
	}
	return nil, nil
}

// An ignore setting inside a submodule can hide its children from the parent.
func (s *Service) confirmCleanSubmodules(ctx context.Context, item Worktree, mode removalMode) (bool, error) {
	if !mode.forceSubmodules || mode.force {
		return false, nil
	}
	// validateRemovalIdentity has just matched this linked checkout's absolute
	// Git directory to its backlink. The shared common directory is unrelated.
	repositories, err := retainedModuleRepositories(ctx, item.GitDir)
	if err != nil {
		return false, errors.Join(ErrSafetyCheckFailed, err)
	}
	checkouts := []string{item.Path}
	for i := 0; i < len(checkouts); i++ {
		if err := s.checkSubmoduleFiles(ctx, checkouts[i]); err != nil {
			return false, err
		}
		if i != 0 {
			gitDir, err := s.resolveGitDir(ctx, checkouts[i])
			if err != nil {
				return false, fmt.Errorf(
					"%w: resolve submodule Git directory for %q: %w", ErrSafetyCheckFailed, checkouts[i], err,
				)
			}
			repositories[gitDir] = struct{}{}
		}
		children, err := s.populatedGitlinks(ctx, checkouts[i])
		if err != nil {
			return false, errors.Join(ErrSafetyCheckFailed, err)
		}
		checkouts = append(checkouts, children...)
	}
	for gitDir := range repositories {
		if err := s.checkSubmoduleHistory(ctx, item.Path, gitDir); err != nil {
			return false, err
		}
	}
	return len(checkouts) > 1, nil
}

func (s *Service) checkSubmoduleFiles(ctx context.Context, root string) error {
	stdout, stderr, err := s.runner.Run(
		ctx, root, "-c", "status.showUntrackedFiles=all", "status",
		"--porcelain=v2", "--untracked-files=all", "--ignore-submodules=none", "--ignored=matching", "-z",
	)
	if err != nil {
		return fmt.Errorf("%w: inspect submodule status in %q: %w", ErrSafetyCheckFailed, root, err)
	}
	// Git can skip unreadable directories with a warning and still exit successfully.
	if len(bytes.TrimSpace(stderr)) != 0 {
		return fmt.Errorf("%w: Git reported a warning during submodule status in %q", ErrSafetyCheckFailed, root)
	}
	if len(stdout) != 0 {
		return refusal(ErrSafetyCheckFailed, "the checkout or a submodule has changes or ignored files")
	}
	return nil
}

func (s *Service) checkSubmoduleHistory(ctx context.Context, root, gitDir string) error {
	// A deinitialized module can retain a core.worktree path that no longer
	// exists. Supply an existing directory for this history-only command.
	unpublished, _, err := s.runner.Run(
		ctx, root, gitDirFlag, gitDir, "--work-tree", root,
		removalRevListCommand, "--max-count=1", "--all", "--reflog", "--not", "--remotes",
	)
	if err != nil {
		return fmt.Errorf("%w: inspect submodule history in %q: %w", ErrSafetyCheckFailed, gitDir, err)
	}
	if len(unpublished) != 0 {
		return refusal(ErrSafetyCheckFailed, "a submodule has commits outside its remote-tracking branches")
	}
	return nil
}

// Git retains repositories under modules/<name> after deinitialization.
// Names can contain path separators and need not match the checkout paths.
// Descend into nested module stores, never into object or reference trees.
func retainedModuleRepositories(
	ctx context.Context, gitDir string,
) (repositories map[string]struct{}, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	admin, err := os.OpenRoot(gitDir)
	if err != nil {
		return nil, fmt.Errorf("worktree: open Git directory %q for submodule inspection: %w", gitDir, err)
	}
	defer func() {
		if closeErr := admin.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("worktree: close Git directory %q: %w", gitDir, closeErr))
		}
	}()
	repositories = make(map[string]struct{})
	directories := []string{submoduleStoreDir}
	for index := 0; index < len(directories); index++ {
		dir := directories[index]
		entries, err := moduleStoreEntries(ctx, admin, dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			if !entry.IsDir() {
				return nil, fmt.Errorf("worktree: unexpected submodule store entry %q", filepath.Join(gitDir, path))
			}
			head, err := admin.Lstat(filepath.Join(path, removalHeadRef))
			if errors.Is(err, os.ErrNotExist) {
				directories = append(directories, path)
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("worktree: inspect submodule HEAD in %q: %w", filepath.Join(gitDir, path), err)
			}
			if !head.Mode().IsRegular() {
				return nil, fmt.Errorf("worktree: invalid submodule HEAD in %q", filepath.Join(gitDir, path))
			}
			repositories[filepath.Join(gitDir, path)] = struct{}{}
			directories = append(directories, filepath.Join(path, submoduleStoreDir))
		}
	}
	return repositories, nil
}

func moduleStoreEntries(ctx context.Context, admin *os.Root, dir string) ([]fs.DirEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := admin.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("worktree: inspect submodule store %q: %w", filepath.Join(admin.Name(), dir), err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("worktree: invalid submodule store %q", filepath.Join(admin.Name(), dir))
	}
	entries, err := fs.ReadDir(admin.FS(), filepath.ToSlash(dir))
	if err != nil {
		return nil, fmt.Errorf("worktree: read submodule store %q: %w", filepath.Join(admin.Name(), dir), err)
	}
	return entries, nil
}

// The index identifies Git links independently of submodule names, ignore
// rules and activation settings. Missing and empty folders have no checkout.
func (s *Service) populatedGitlinks(ctx context.Context, checkout string) (children []string, err error) {
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return nil, fmt.Errorf("worktree: open checkout %q for submodule inspection: %w", checkout, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("worktree: close checkout %q: %w", checkout, closeErr))
		}
	}()
	visit := func(record []byte) error {
		if !bytes.HasPrefix(record, []byte(gitModeLink+" ")) {
			return nil
		}
		_, raw, ok := bytes.Cut(record, []byte{'\t'})
		folder := string(raw)
		if !ok || !filepath.IsLocal(folder) || filepath.Clean(folder) == "." {
			return errors.New("worktree: invalid submodule path")
		}
		filled, err := folderHasFiles(root, folder)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect submodule folder %q: %w", folder, err)
		}
		if !filled {
			return nil
		}
		// Without its own Git directory, status could silently inspect the parent.
		info, err := root.Lstat(filepath.Join(folder, ".git"))
		if err != nil {
			return fmt.Errorf("inspect Git directory for submodule %q: %w", folder, err)
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("invalid Git directory for submodule %q", folder)
		}
		children = append(children, filepath.Join(checkout, folder))
		return nil
	}
	if err := s.readGitRecords(ctx, checkout, visit, "ls-files", "--stage", "-z"); err != nil {
		return nil, fmt.Errorf("worktree: inspect Git links in %q: %w", checkout, err)
	}
	return children, nil
}
