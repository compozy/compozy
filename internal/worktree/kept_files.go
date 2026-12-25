package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	keptFilesDirectory = ".compozy-moved-files"
	keptFilesTree      = "files"
	keptFilesList      = "entries"
	keptFilesTimeout   = 30 * time.Second
	keptFilesChunk     = 64 << 20

	// KeptFilesMaxEntries and KeptFilesMaxBytes limit the ignored files that one move copies.
	KeptFilesMaxEntries       = moveInventoryEntries
	KeptFilesMaxBytes   int64 = 10 << 30
)

// MeasureKeptFiles counts the ignored files that KeepFiles would copy. BytesPartial reports that
// the checkout holds more files than KeptFilesMaxEntries, or that the count took too long.
func (s *Service) MeasureKeptFiles(
	ctx context.Context, workspaceID, worktreeID string, regenerable []string,
) (IgnoredMoveInventory, error) {
	item, release, err := s.AcquireUsage(ctx, workspaceID, worktreeID)
	if err != nil {
		return IgnoredMoveInventory{}, err
	}
	defer release()
	paths, err := s.keptPaths(ctx, item.Path, regenerable)
	if err != nil {
		return IgnoredMoveInventory{}, err
	}
	budget := moveInventoryBudget{expires: time.Now().Add(keptFilesTimeout), remaining: KeptFilesMaxEntries}
	return measureIgnored(ctx, item.Path, paths, budget, nil)
}

// KeepFiles copies the ignored files of a worktree to a folder that key names. Git does not keep
// these files, so a move copies them before it removes the checkout. The list of the entries is
// written last: a folder without it is an incomplete copy of a checkout that still exists.
func (s *Service) KeepFiles(
	ctx context.Context, workspaceID, worktreeID, key string, regenerable []string,
) error {
	item, release, err := s.AcquireUsage(ctx, workspaceID, worktreeID)
	if err != nil {
		return err
	}
	defer release()
	paths, err := s.keptPaths(ctx, item.Path, regenerable)
	if err != nil || len(paths) == 0 {
		return err
	}
	folder, err := s.keptFilesFolder(key)
	if err != nil {
		return err
	}
	tree := filepath.Join(folder, keptFilesTree)
	if err := errors.Join(os.RemoveAll(folder), os.MkdirAll(tree, 0o700)); err != nil {
		return err
	}
	copied, err := s.copyKeptPaths(ctx, item.Path, tree, paths, true)
	if err == nil {
		err = writeKeptList(folder, copied)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("worktree: copy the ignored files: %w", err), os.RemoveAll(folder))
	}
	return nil
}

// PlaceKeptFiles puts the files that key names into a worktree. Each kept entry replaces the entry
// that copy_list or the setup script made there. A second call for the same worktree changes
// nothing, so a repeated recovery cannot replace a file that was edited after the first call.
func (s *Service) PlaceKeptFiles(ctx context.Context, workspaceID, worktreeID, key string) error {
	folder, err := s.keptFilesFolder(key)
	if err != nil {
		return err
	}
	paths, err := readKeptList(folder)
	if err != nil || len(paths) == 0 {
		return err
	}
	item, release, err := s.AcquireUsage(ctx, workspaceID, worktreeID)
	if err != nil {
		return err
	}
	defer release()
	placed := filepath.Join(folder, "placed-"+item.ID)
	if _, err := os.Lstat(placed); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	releaseCheckout, err := s.enterCheckout(ctx, item.Path)
	if err != nil {
		return err
	}
	defer releaseCheckout()
	if _, err := s.copyKeptPaths(ctx, filepath.Join(folder, keptFilesTree), item.Path, paths, false); err != nil {
		return fmt.Errorf("worktree: put the ignored files into %s (a copy stays in %s): %w", item.Path, folder, err)
	}
	return os.WriteFile(placed, nil, 0o600)
}

// ListKeptFiles returns the key of each folder that KeepFiles made and DropKeptFiles did not delete.
func (s *Service) ListKeptFiles() ([]string, error) {
	directory, err := s.keptFilesRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			keys = append(keys, entry.Name())
		}
	}
	return keys, nil
}

// DropKeptFiles deletes the folder that key names. A folder that does not exist is not an error.
func (s *Service) DropKeptFiles(key string) error {
	folder, err := s.keptFilesFolder(key)
	if err != nil {
		return err
	}
	return os.RemoveAll(folder)
}

// keptPaths lists the ignored entries that a move must copy. It leaves out only complete folders
// with a regenerable name, so an ignored file inside a tracked folder of that name is copied.
func (s *Service) keptPaths(ctx context.Context, checkout string, regenerable []string) ([]string, error) {
	git, err := s.moveGit(checkout)
	if err != nil {
		return nil, err
	}
	ignored, err := git.ignoredPaths(ctx)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(ignored))
	for _, raw := range ignored {
		entry, folder := strings.CutSuffix(raw, "/")
		if folder && slices.Contains(regenerable, path.Base(entry)) {
			continue
		}
		paths = append(paths, entry)
	}
	return paths, nil
}

func (s *Service) keptFilesRoot() (string, error) {
	s.configMu.RLock()
	root := s.root
	s.configMu.RUnlock()
	if root == "" {
		return "", refusal(ErrConfigInvalid, "The worktree root is unavailable.")
	}
	return filepath.Join(root, keptFilesDirectory), nil
}

func (s *Service) keptFilesFolder(key string) (string, error) {
	if key == "." || !filepath.IsLocal(key) || filepath.Base(key) != key {
		return "", errors.New("worktree: invalid name for the kept files")
	}
	directory, err := s.keptFilesRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, key), nil
}

func writeKeptList(folder string, paths []string) error {
	partial := filepath.Join(folder, keptFilesList+".partial")
	if err := os.WriteFile(partial, []byte(strings.Join(paths, "\x00")), 0o600); err != nil {
		return err
	}
	return os.Rename(partial, filepath.Join(folder, keptFilesList))
}

func readKeptList(folder string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(folder, keptFilesList))
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(data) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(string(data), "\x00"), nil
}

// copyKeptPaths copies each entry from one folder to the other and returns the entries that exist
// in the copy. With changing set, a program can still write to the source, so an entry that
// disappears during the copy is left out.
func (s *Service) copyKeptPaths(
	ctx context.Context, from, to string, paths []string, changing bool,
) (copied []string, err error) {
	source, err := os.OpenRoot(from)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	target, err := os.OpenRoot(to)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, target.Close()) }()

	copier := keptFileCopier{from: source, to: target, clone: s.cloneFile, changing: changing}
	for _, entry := range paths {
		name, err := movePath(entry)
		if err != nil {
			return nil, err
		}
		if err := copier.replace(ctx, name); err != nil {
			return nil, err
		}
		if _, err := target.Lstat(name); err == nil {
			copied = append(copied, entry)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return copied, nil
}

type keptFileCopier struct {
	from, to *os.Root
	// clone is nil after the volume refused a clone.
	clone    fileCloner
	changing bool
}

func (c *keptFileCopier) replace(ctx context.Context, name string) error {
	if err := c.to.RemoveAll(name); err != nil {
		return err
	}
	if parent := filepath.Dir(name); parent != "." {
		if err := c.to.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	return c.copy(ctx, name)
}

func (c *keptFileCopier) copy(ctx context.Context, name string) error {
	err := c.copyEntry(ctx, name)
	if err == nil || !c.changing || !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, statErr := c.from.Lstat(name); errors.Is(statErr, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (c *keptFileCopier) copyEntry(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := c.from.Lstat(name)
	if err != nil {
		return err
	}
	switch mode := info.Mode(); {
	case mode.IsDir():
		return c.copyFolder(ctx, name, info)
	case mode&fs.ModeSymlink != 0:
		link, err := c.from.Readlink(name)
		if err != nil {
			return err
		}
		return c.to.Symlink(link, name)
	case mode.IsRegular():
		return c.copyFile(ctx, name, info)
	default:
		return nil // A socket, a pipe or a device holds no data.
	}
}

func (c *keptFileCopier) copyFolder(ctx context.Context, name string, info fs.FileInfo) error {
	if err := c.to.Mkdir(name, 0o700); err != nil {
		return err
	}
	folder, err := c.from.Open(name)
	if err != nil {
		return err
	}
	children, err := folder.Readdirnames(-1)
	if err := errors.Join(err, folder.Close()); err != nil {
		return err
	}
	for _, child := range children {
		if err := c.copy(ctx, filepath.Join(name, child)); err != nil {
			return err
		}
	}
	// The owner keeps write access, so the copy of a read-only folder can be deleted.
	if err := c.to.Chmod(name, info.Mode().Perm()|0o700); err != nil {
		return err
	}
	return c.to.Chtimes(name, info.ModTime(), info.ModTime())
}

func (c *keptFileCopier) copyFile(ctx context.Context, name string, info fs.FileInfo) error {
	if !c.cloneFile(name) {
		if err := c.copyBytes(ctx, name); err != nil {
			return err
		}
	}
	if err := c.to.Chmod(name, info.Mode().Perm()); err != nil {
		return err
	}
	return c.to.Chtimes(name, info.ModTime(), info.ModTime())
}

// cloneFile shares the blocks of a file when the volume supports it. The byte copy that follows a
// refused clone reports the cause.
func (c *keptFileCopier) cloneFile(name string) bool {
	source := filepath.Join(c.from.Name(), name)
	if c.clone == nil || cloneBlocksChanges(source) {
		return false
	}
	err := c.clone(source, filepath.Join(c.to.Name(), name))
	if err != nil && cloneUnavailable(err) {
		c.clone = nil
	}
	return err == nil
}

func (c *keptFileCopier) copyBytes(ctx context.Context, name string) (err error) {
	source, err := c.from.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	target, err := c.to.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, err = io.CopyN(target, source, keptFilesChunk)
		}
	}
	if err = errors.Join(nonEOFError(err), target.Close()); err != nil {
		err = errors.Join(err, c.to.Remove(name))
	}
	return err
}
