package worktree

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// Descend from a held root. Never resolve a relative path through a link.
func packParent(root *fileutil.Directory, name string, create bool) (*fileutil.Directory, func() error, error) {
	parent := root
	closeParent := func() error {
		if parent == root {
			return nil
		}
		return parent.Close()
	}
	for part := range strings.SplitSeq(path.Dir(name), "/") {
		if part == "." {
			break
		}
		var next *fileutil.Directory
		var err error
		if create {
			next, err = parent.OpenDirectoryForMutation(part)
			if errors.Is(err, os.ErrNotExist) {
				next, err = parent.CreateDirectory(part, 0700)
			}
		} else {
			next, err = parent.OpenDirectory(part)
		}
		if err = errors.Join(err, closeParent()); err != nil {
			return nil, nil, errors.Join(err, next.Close())
		}
		parent = next
	}
	return parent, closeParent, nil
}

func readPackFile(root *fileutil.Directory, name string, used int64) (data []byte, err error) {
	d, closeDir, err := packParent(root, name, false)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, closeDir()) }()
	f, err := d.OpenRegularFile(path.Base(name))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	linked, err := packLinked(f)
	if err != nil {
		return nil, err
	}
	if linked {
		return nil, fileDenied(name, packLink)
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxPackBytes-used {
		return nil, fileLimit(used+info.Size(), MaxPackBytes, packByteUnit)
	}
	data, err = io.ReadAll(io.LimitReader(f, MaxPackBytes-used+1))
	if used+int64(len(data)) > MaxPackBytes {
		return nil, fileLimit(used+int64(len(data)), MaxPackBytes, packByteUnit)
	}
	return data, err
}

func (sel *selection) save(ctx context.Context, pack *FilePack, unchanged map[string]string) (err error) {
	if len(sel.names) == 0 {
		return nil
	}
	roots := make(map[string]*fileutil.Directory)
	defer func() {
		for _, root := range roots {
			err = errors.Join(err, root.Close())
		}
	}()
	var total int64
	var contents [][]byte
	for _, name := range sel.names {
		if err = ctx.Err(); err != nil {
			return err
		}
		src := sel.seen[strings.ToLower(name)]
		if roots[src.root] == nil {
			roots[src.root], err = fileutil.OpenDirectory(src.root)
			if err != nil {
				return err
			}
		}
		used := total
		if unchanged[name] != "" {
			used = 0
		}
		data, err := readPackFile(roots[src.root], name, used)
		if err != nil {
			return fmt.Errorf("worktree: read %s: %w", name, err)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		if digest == unchanged[name] {
			continue
		}
		total += int64(len(data))
		if total > MaxPackBytes {
			return fileLimit(total, MaxPackBytes, packByteUnit)
		}
		if len(contents) >= MaxPackFiles {
			return fileLimit(int64(len(contents)+1), MaxPackFiles, packFileUnit)
		}
		contents = append(contents, data)
		pack.Files = append(pack.Files, PackedFile{name, int64(len(data)), digest})
	}
	if len(contents) == 0 {
		return nil
	}
	return writeFilePack(ctx, pack, contents, sel.returning)
}

func writeFilePack(ctx context.Context, pack *FilePack, contents [][]byte, returning bool) (err error) {
	parent, base, err := fileutil.OpenOrCreateParentDirectory(pack.Path, 0700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	out, err := parent.CreateDirectory(base, 0700)
	if errors.Is(err, os.ErrExist) && returning {
		// A crash can leave the output before the terminal database write.
		// Reuse only identical files, without replacing a previous result.
		existing, openErr := parent.OpenDirectory(base)
		if openErr != nil {
			return openErr
		}
		defer func() { err = errors.Join(err, existing.Close()) }()
		for _, entry := range pack.Files {
			if err := verifyInstalledFile(existing, entry, nil); err != nil {
				return err
			}
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, out.Close())
		if err != nil {
			err = errors.Join(err, parent.RemoveAll(base))
		}
	}()
	for i, entry := range pack.Files {
		if err = ctx.Err(); err != nil {
			return err
		}
		d, closeDir, err := packParent(out, entry.Path, true)
		if err != nil {
			return err
		}
		if err = errors.Join(
			d.AtomicWriteFile(path.Base(entry.Path), contents[i], 0600, false),
			closeDir(),
		); err != nil {
			return err
		}
	}
	return errors.Join(out.Sync(), parent.Sync())
}

// InstallFiles validates all bytes before publishing any file. On failure,
// remove only the files created by this attempt, never a replacement.
func (s *Service) InstallFiles(ctx context.Context, worktreePath string, pack FilePack) (err error) {
	if len(pack.Files) == 0 {
		return nil
	}
	if err := validateFilePack(&pack); err != nil {
		return err
	}
	names := make([]string, len(pack.Files))
	for i, file := range pack.Files {
		names[i] = file.Path
	}
	contents, err := s.loadPack(ctx, worktreePath, &pack, names)
	if err != nil {
		return err
	}
	return installPack(ctx, worktreePath, &pack, names, contents)
}

func validateFilePack(pack *FilePack) error {
	if len(pack.Listed) > MaxPackPaths {
		return fileLimit(int64(len(pack.Listed)), MaxPackPaths, packPathUnit)
	}
	for _, name := range pack.Listed {
		if !safePackName(name) {
			return fileDenied(name, packOutside)
		}
	}
	if len(pack.Files) > MaxPackFiles {
		return fileLimit(int64(len(pack.Files)), MaxPackFiles, packFileUnit)
	}
	seen := make(map[string]string)
	for _, entry := range pack.Files {
		if reason := packExclusion(entry.Path); reason != "" {
			return fileDenied(entry.Path, reason)
		}
		if !pack.includes(entry.Path) {
			return fileDenied(entry.Path, packOutside)
		}
		key := strings.ToLower(entry.Path)
		if first, ok := seen[key]; ok {
			return fileConflict(first, entry.Path)
		}
		seen[key] = entry.Path
	}
	return nil
}

func (s *Service) loadPack(
	ctx context.Context,
	worktreePath string,
	pack *FilePack,
	names []string,
) (contents [][]byte, err error) {
	ignored, err := s.ignoredAt(ctx, worktreePath, pack.Commit, names)
	if err != nil {
		return nil, err
	}
	root, err := fileutil.OpenDirectory(pack.Path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	contents = make([][]byte, len(names))
	var total int64
	for i, name := range names {
		if !ignored[name] {
			return nil, fileDenied(name, packNotIgnored)
		}
		data, err := readPackFile(root, name, total)
		if err != nil {
			return nil, installPathError(name, err)
		}
		if int64(len(data)) != pack.Files[i].Size || fmt.Sprintf("%x", sha256.Sum256(data)) != pack.Files[i].Digest {
			return nil, fmt.Errorf("worktree: packed file %s changed", name)
		}
		contents[i] = data
		total += int64(len(data))
	}
	return contents, nil
}

func installPack(
	ctx context.Context,
	worktreePath string,
	pack *FilePack,
	names []string,
	contents [][]byte,
) (err error) {
	target, err := fileutil.OpenDirectoryForMutation(worktreePath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, target.Close()) }()
	result := &err
	created := make(map[string]*os.File)
	for i, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		dir, closeDir, err := packParent(target, name, true)
		if err != nil {
			return installPathError(name, err)
		}
		f, err := dir.CreateRegularFile(path.Base(name), 0600)
		if errors.Is(err, os.ErrExist) {
			if err = closeDir(); err != nil {
				return err
			}
			// Check existing files with the newly written ones before committing the install.
			continue
		}
		if err != nil {
			return errors.Join(fmt.Errorf("worktree: install %s: %w", name, err), closeDir())
		}
		created[name] = f
		defer finishInstalledFile(dir, f, path.Base(name), closeDir, result)
		if _, err = f.Write(contents[i]); err != nil {
			return err
		}
		if err = f.Sync(); err != nil {
			return err
		}
	}
	// A setup process can still rename a parent while we write through its held handle.
	reopened, err := target.ReopenForMutation(worktreePath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reopened.Close()) }()
	for i, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = verifyInstalledFile(reopened, pack.Files[i], created[name]); err != nil {
			return err
		}
	}
	return nil
}

func installPathError(name string, err error) error {
	if errors.Is(err, fileutil.ErrDirectory) || errors.Is(err, fileutil.ErrNotDirectory) {
		return fileConflict(name, "an existing path")
	}
	if errors.Is(err, fileutil.ErrSymlink) || errors.Is(err, fileutil.ErrNotRegular) {
		return fileDenied(name, packLink)
	}
	return fmt.Errorf("worktree: install %s: %w", name, err)
}

func verifyInstalledFile(root *fileutil.Directory, entry PackedFile, created *os.File) (err error) {
	dir, closeDir, err := packParent(root, entry.Path, false)
	if err != nil {
		return installPathError(entry.Path, err)
	}
	defer func() { err = errors.Join(err, closeDir()) }()
	f, err := dir.OpenRegularFile(path.Base(entry.Path))
	if err != nil {
		return installPathError(entry.Path, err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	linked, err := packLinked(f)
	if err != nil {
		return err
	}
	if linked {
		return fileDenied(entry.Path, packLink)
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if created != nil {
		original, err := created.Stat()
		if err != nil {
			return err
		}
		if !os.SameFile(original, info) {
			return fileConflict(entry.Path, "a replacement file")
		}
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, entry.Size+1))
	if err != nil {
		return err
	}
	if n != entry.Size || fmt.Sprintf("%x", hash.Sum(nil)) != entry.Digest {
		return fileConflict(entry.Path, "an existing file")
	}
	return nil
}

func finishInstalledFile(d *fileutil.Directory, f *os.File, name string, closeDir func() error, result *error) {
	if *result != nil {
		*result = errors.Join(*result, d.RemoveBoundRegularFile(f, name))
	}
	*result = errors.Join(*result, f.Close(), closeDir())
}
