package worktree

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	submoduleFile = ".gitmodules"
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

// RemoveWithSubmodules authorizes Git to remove populated submodules on a clean checkout.
// It keeps the normal session, branch, hook and uncommitted file checks.
func (s *Service) RemoveWithSubmodules(ctx context.Context, workspaceID, id string) (*RemovalRefusal, error) {
	return s.remove(ctx, workspaceID, id, removalMode{confirmSubmodules: true})
}

// Git needs --force for populated submodules. Before using it, override any
// settings that hide untracked files or submodule changes from Git status.
func (s *Service) confirmCleanSubmodules(ctx context.Context, root string, mode removalMode) (bool, error) {
	if !mode.confirmSubmodules || mode.force || len(s.projectSubmodules(ctx, root)) == 0 {
		return false, nil
	}
	stdout, _, err := s.runner.Run(
		ctx, root, "-c", "status.showUntrackedFiles=all", "status",
		"--porcelain=v2", "--untracked-files=all", "--ignore-submodules=none", "-z",
	)
	if err != nil {
		return false, errors.Join(ErrSafetyCheckFailed, err)
	}
	if len(stdout) != 0 {
		return false, refusal(ErrSafetyCheckFailed, "the checkout or a submodule has changes")
	}
	return true, nil
}
