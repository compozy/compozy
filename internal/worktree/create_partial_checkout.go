package worktree

import (
	"context"
	"crypto/sha1" // #nosec G505 -- Git object identity.
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

func (s *Service) removePartialCheckout(ctx context.Context, root, commonDir string, item Worktree) error {
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = s.removeVerifiedPartialCheckout(ctx, root, commonDir, item, info)
	}
	if err != nil {
		return fmt.Errorf(
			"worktree: cannot clear partial checkout at %q. "+
				"Inspect the directory and move it aside before retrying cleanup: %w",
			item.Path,
			err,
		)
	}
	return nil
}

func (s *Service) removeVerifiedPartialCheckout(
	ctx context.Context, root, commonDir string, item Worktree, info os.FileInfo,
) (err error) {
	if item.PendingPhase != PhaseCheckout || !moveOID(item.CreatedHead) || !info.IsDir() ||
		canonicalComparablePath(item.Path) != item.Path {
		return errCheckoutReplaced
	}
	parent, err := os.OpenRoot(filepath.Dir(item.Path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	name := filepath.Base(item.Path)
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if err := verifyPartialEntry(dir, ".", info); err != nil {
		return err
	}
	pointer, err := partialCheckoutPointer(ctx, dir, commonDir, item)
	if err != nil {
		return err
	}
	tree, err := s.readPartialCheckoutTree(ctx, root, commonDir, item.CreatedHead)
	if err != nil {
		return err
	}

	verified, err := verifyPartialFiles(ctx, dir, tree)
	if err != nil {
		return err
	}
	if err := verifyPartialEntry(parent, name, info); err != nil {
		return err
	}
	if err := clearVerifiedPartialFiles(ctx, dir, verified, pointer); err != nil {
		return err
	}
	if err := verifyPartialEntry(parent, name, info); err != nil {
		return err
	}
	return parent.Remove(name)
}

type partialFile struct {
	name string
	info os.FileInfo
}

func verifyPartialFiles(ctx context.Context, dir *os.Root, tree map[string]moveTreeEntry) ([]partialFile, error) {
	// Verify the whole tree before deleting anything. Record only names that passed verification.
	var verified []partialFile
	buffer := make([]byte, 64<<10)
	err := fs.WalkDir(dir.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." || name == gitMetadataDir {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		local := filepath.FromSlash(name)
		if err := verifyPartialContent(ctx, dir, local, info, tree[name], buffer); err != nil {
			return fmt.Errorf("check %q: %w", name, err)
		}
		verified = append(verified, partialFile{local, info})
		return nil
	})
	return verified, err
}

func clearVerifiedPartialFiles(ctx context.Context, dir *os.Root, verified []partialFile, pointer os.FileInfo) error {
	// Remove children first. A late file that was not verified prevents directory removal.
	for _, entry := range slices.Backward(verified) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := verifyPartialEntry(dir, entry.name, entry.info); err != nil {
			return err
		}
		if err := dir.Remove(entry.name); err != nil {
			return err
		}
	}
	names, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	if len(names) != 1 || names[0].Name() != gitMetadataDir {
		return errCheckoutReplaced
	}
	if err := verifyPartialEntry(dir, gitMetadataDir, pointer); err != nil {
		return err
	}
	return dir.Remove(gitMetadataDir)
}

func partialCheckoutPointer(
	ctx context.Context, dir *os.Root, commonDir string, item Worktree,
) (_ os.FileInfo, err error) {
	file, err := fileutil.OpenRegularFileAt(ctx, dir, gitMetadataDir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return nil, err
	}
	adminRoot, err := worktreeAdminRoot(commonDir)
	if err != nil {
		return nil, err
	}
	target, ok := strings.CutPrefix(string(raw), "gitdir: ")
	target = strings.TrimSuffix(target, "\n")
	if !ok || int64(len(raw)) != info.Size() || filepath.Clean(target) != target ||
		filepath.Dir(target) != adminRoot || !adminEntryNamedFor(filepath.Base(target), filepath.Base(item.Path)) ||
		(item.GitDir != "" && item.GitDir != commonDir && target != item.GitDir) {
		return nil, errCheckoutReplaced
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return nil, errCheckoutReplaced
	}
	return info, nil
}

func (s *Service) readPartialCheckoutTree(
	ctx context.Context, root, commonDir, head string,
) (map[string]moveTreeEntry, error) {
	tree := make(map[string]moveTreeEntry)
	err := s.readGitRecords(ctx, root, func(raw []byte) error {
		header, name, ok := strings.Cut(string(raw), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !moveOID(fields[2]) {
			return ErrStatusUnreadable
		}
		tree[name] = moveTreeEntry{mode: fields[0], oid: fields[2]}
		return nil
	}, gitDirFlag, commonDir, "--no-replace-objects", "ls-tree", "-rtz", "--full-tree", head)
	return tree, err
}

func verifyPartialContent(
	ctx context.Context, dir *os.Root, name string, info os.FileInfo, entry moveTreeEntry, buffer []byte,
) error {
	switch {
	case info.IsDir() && entry.mode == "040000":
		return nil
	case info.Mode().IsRegular() && entry.mode == gitModeRegular && info.Mode()&0o111 == 0,
		info.Mode().IsRegular() && entry.mode == gitModeExecutable && info.Mode()&0o100 != 0:
		file, err := fileutil.OpenRegularFileAt(ctx, dir, name)
		if err != nil {
			return err
		}
		digest, hashErr := partialBlobDigest(ctx, file, info.Size(), len(entry.oid), buffer)
		if err := errors.Join(hashErr, file.Close()); err != nil {
			return err
		}
		if digest == entry.oid {
			return verifyPartialEntry(dir, name, info)
		}
	case info.Mode()&os.ModeSymlink != 0 && entry.mode == gitModeSymlink:
		target, err := dir.Readlink(name)
		if err != nil {
			return err
		}
		digest, err := partialBlobDigest(ctx, strings.NewReader(target), int64(len(target)), len(entry.oid), buffer)
		if err != nil {
			return err
		}
		if digest == entry.oid {
			return verifyPartialEntry(dir, name, info)
		}
	}
	return errCheckoutReplaced
}

func partialBlobDigest(ctx context.Context, src io.Reader, size int64, oidLength int, buffer []byte) (string, error) {
	var digest hash.Hash = sha256.New()
	if oidLength == 40 {
		digest = sha1.New() // #nosec G401 -- Git blob identity.
	}
	if _, err := fmt.Fprintf(digest, "blob %d\x00", size); err != nil {
		return "", err
	}
	var read int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := src.Read(buffer)
		read += int64(n)
		if read > size {
			return "", errCheckoutReplaced
		}
		if _, writeErr := digest.Write(buffer[:n]); writeErr != nil {
			return "", writeErr
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if read != size {
		return "", errCheckoutReplaced
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func verifyPartialEntry(dir *os.Root, name string, before os.FileInfo) error {
	current, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(before, current) || before.Mode() != current.Mode() ||
		(!current.IsDir() && (!before.ModTime().Equal(current.ModTime()) || before.Size() != current.Size())) {
		return fmt.Errorf("check %q: %w", name, errCheckoutReplaced)
	}
	return nil
}
