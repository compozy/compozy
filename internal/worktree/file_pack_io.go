package worktree

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

type packParentMode uint8

const (
	packRead packParentMode = iota
	packCreate
	packRollback
)

// Descend from a held root. Never resolve a relative path through a link.
func packParent(root *fileutil.Directory, name string, mode packParentMode) (*fileutil.Directory, func() error, error) {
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
		if mode != packRead {
			next, err = parent.OpenDirectoryForMutation(part)
			if mode == packCreate && errors.Is(err, os.ErrNotExist) {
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
	d, closeDir, err := packParent(root, name, packRead)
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

func (sel *selection) save(
	ctx context.Context,
	pack *FilePack,
	unchanged map[string]string,
	marker string,
) (err error) {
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
		if err := ctx.Err(); err != nil {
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
	return writeFilePack(ctx, pack, contents, sel.returning && marker == "", marker)
}

func writeFilePack(
	ctx context.Context,
	pack *FilePack,
	contents [][]byte,
	allowExisting bool,
	marker string,
) (err error) {
	parent, base, err := fileutil.OpenOrCreateParentDirectory(pack.Path, 0700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	name, stage, err := parent.CreateTemporaryDirectory(packStagePrefix(base), 0700)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stage.Close(), parent.RemoveAll(name)) }()
	// Keep MoveTo's private transaction inside the stage, even after a crash.
	out, err := stage.CreateDirectory("data", 0700)
	if err != nil {
		return err
	}
	if marker != "" {
		if err := out.AtomicWriteFile(marker, []byte(marker), 0600, false); err != nil {
			return errors.Join(err, out.Close())
		}
	}
	if err := errors.Join(writePackContents(ctx, out, pack, contents), out.Close()); err != nil {
		return err
	}
	candidate, err := stage.OpenDirectoryForMove("data")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, candidate.Close()) }()
	result, err := candidate.MoveTo(parent, base, false)
	if !result.Collision() {
		return errors.Join(err, result.PostCommitErr)
	}
	if !allowExisting {
		return errors.Join(os.ErrExist, err)
	}
	if err != nil && !errors.Is(err, fileutil.ErrTargetExists) {
		return err
	}
	existing, err := parent.OpenDirectory(base)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, existing.Close()) }()
	for _, entry := range pack.Files {
		if err := verifyInstalledFile(existing, entry, nil); err != nil {
			return err
		}
	}
	return nil
}

func packStagePrefix(base string) string { return ".compozy-pack-" + base + "-" }

// DiscardPackStages runs under the owner's lock before transfers resume.
func DiscardPackStages(dir, base string) (err error) {
	parent, err := fileutil.OpenDirectoryForMutation(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	names, err := parent.ReadDir()
	if err != nil {
		return err
	}
	for _, name := range names {
		suffix, ok := strings.CutPrefix(name, packStagePrefix(base))
		if !ok || len(suffix) != 32 || strings.Trim(suffix, "0123456789abcdef") != "" {
			continue
		}
		stage, err := parent.OpenDirectoryForMove(name)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, fileutil.ErrNotDirectory) ||
			errors.Is(err, fileutil.ErrSymlink) {
			continue
		}
		if err != nil {
			return err
		}
		if err := errors.Join(stage.RemoveBoundTree(), stage.Close()); err != nil {
			return err
		}
	}
	return nil
}

func writePackContents(ctx context.Context, out *fileutil.Directory, pack *FilePack, contents [][]byte) error {
	for i, entry := range pack.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		d, closeDir, err := packParent(out, entry.Path, packCreate)
		if err != nil {
			return err
		}
		if err := errors.Join(
			d.AtomicWriteFile(path.Base(entry.Path), contents[i], 0600, false),
			closeDir(),
		); err != nil {
			return err
		}
	}
	return out.Sync()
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
		if err := verifyPackEntry(pack.Files[i], data); err != nil {
			return nil, err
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
	// Keep file identities for the final check and rollback, without retaining open handles.
	created := make([]os.FileInfo, len(names))
	defer func() {
		if err == nil {
			return
		}
		for i, info := range slices.Backward(created) {
			if info != nil {
				err = errors.Join(err, removeInstalledFile(target, names[i], info))
			}
		}
	}()
	for i := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		created[i], err = installPackFile(target, pack.Files[i], contents[i])
		if err != nil {
			return err
		}
	}
	// A setup process can still rename a parent while we write through its held handle.
	reopened, err := target.ReopenForMutation(worktreePath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reopened.Close()) }()
	for i := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := verifyInstalledFile(reopened, pack.Files[i], created[i]); err != nil {
			return err
		}
	}
	return nil
}

func installPackFile(target *fileutil.Directory, entry PackedFile, data []byte) (created os.FileInfo, err error) {
	dir, closeDir, err := packParent(target, entry.Path, packCreate)
	if err != nil {
		return nil, installPathError(entry.Path, err)
	}
	defer func() { err = errors.Join(err, closeDir()) }()
	base := path.Base(entry.Path)
	f, err := dir.CreateRegularFile(base, 0600)
	if errors.Is(err, os.ErrExist) {
		// The final pass checks setup files without adding them to the rollback list.
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("worktree: install %s: %w", entry.Path, err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, dir.RemoveBoundRegularFile(f, base))
			created = nil
		}
		err = errors.Join(err, f.Close())
	}()
	if _, err := f.Write(data); err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err := verifyInstalledFile(target, entry, info); err != nil {
		return nil, err
	}
	return info, f.Sync()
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

func verifyInstalledFile(root *fileutil.Directory, entry PackedFile, created os.FileInfo) (err error) {
	dir, closeDir, err := packParent(root, entry.Path, packRead)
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
	if created != nil && !os.SameFile(created, info) {
		return fileConflict(entry.Path, "a replacement file")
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

func removeInstalledFile(target *fileutil.Directory, name string, created os.FileInfo) (err error) {
	dir, closeDir, err := packParent(target, name, packRollback)
	if err != nil {
		return installPathError(name, err)
	}
	defer func() { err = errors.Join(err, closeDir()) }()
	base := path.Base(name)
	f, err := dir.OpenRegularFile(base)
	if err != nil {
		return installPathError(name, err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(created, info) {
		return fileutil.ErrMoveSourceIdentityChanged
	}
	return dir.RemoveBoundRegularFile(f, base)
}
