package worktree

import (
	"bytes"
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

// An ignore setting inside a submodule can hide its children from the parent.
func (s *Service) confirmCleanSubmodules(ctx context.Context, root string, mode removalMode) (bool, error) {
	if !mode.confirmSubmodules || mode.force || len(s.projectSubmodules(ctx, root)) == 0 {
		return false, nil
	}
	checkouts := []string{root}
	for i := 0; i < len(checkouts); i++ {
		if err := s.checkSubmoduleRemoval(ctx, checkouts[i], i != 0); err != nil {
			return false, err
		}
		children, err := s.populatedGitlinks(ctx, checkouts[i])
		if err != nil {
			return false, errors.Join(ErrSafetyCheckFailed, err)
		}
		checkouts = append(checkouts, children...)
	}
	return len(checkouts) > 1, nil
}

func (s *Service) checkSubmoduleRemoval(ctx context.Context, root string, submodule bool) error {
	stdout, _, err := s.runner.Run(
		ctx, root, "-c", "status.showUntrackedFiles=all", "status",
		"--porcelain=v2", "--untracked-files=all", "--ignore-submodules=none", "-z",
	)
	if err != nil {
		return errors.Join(ErrSafetyCheckFailed, err)
	}
	if len(stdout) != 0 {
		return refusal(ErrSafetyCheckFailed, "the checkout or a submodule has changes")
	}
	if !submodule {
		return nil
	}
	// Git can delete a linked checkout's private module repository. Check all
	// refs and reflogs, including local branches other than the current HEAD.
	unpublished, _, err := s.runner.Run(
		ctx, root, "rev-list", "--max-count=1", "--all", "--reflog", "--not", "--remotes",
	)
	if err != nil {
		return errors.Join(ErrSafetyCheckFailed, err)
	}
	if len(unpublished) != 0 {
		return refusal(ErrSafetyCheckFailed, "a submodule has commits outside its remote-tracking branches")
	}
	return nil
}

// The index identifies Git links independently of submodule names, ignore
// rules and activation settings. Missing and empty folders have no checkout.
func (s *Service) populatedGitlinks(ctx context.Context, checkout string) ([]string, error) {
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var children []string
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
		if err != nil || !filled {
			return err
		}
		// Without its own Git directory, status could silently inspect the parent.
		info, err := root.Lstat(filepath.Join(folder, ".git"))
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return errors.New("worktree: invalid submodule Git directory")
		}
		children = append(children, filepath.Join(checkout, folder))
		return nil
	}
	if err := s.readGitRecords(ctx, checkout, visit, "ls-files", "--stage", "-z"); err != nil {
		return nil, err
	}
	return children, nil
}
