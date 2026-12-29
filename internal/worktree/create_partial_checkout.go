package worktree

import (
	"context"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- Git object identity.
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const partialCheckoutQuarantinePrefix = ".compozy-interrupted-"

func (s *Service) removePartialCheckout(ctx context.Context, root, commonDir string, item Worktree) error {
	info, err := os.Lstat(item.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var quarantinePath string
	if err == nil {
		quarantinePath, err = s.removeVerifiedPartialCheckout(ctx, root, commonDir, item, info)
	}
	if err != nil && quarantinePath != "" {
		return fmt.Errorf(
			"worktree: partial checkout moved to %q. Retry cleanup to finish rollback: %w",
			quarantinePath,
			err,
		)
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
) (_ string, err error) {
	if item.PendingPhase != PhaseCheckout || !moveOID(item.CreatedHead) || !info.IsDir() ||
		canonicalComparablePath(item.Path) != item.Path {
		return "", errCheckoutReplaced
	}
	parentPath := filepath.Dir(item.Path)
	parent, err := fileutil.OpenDirectoryForMutation(parentPath)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	source, err := parent.OpenDirectoryForMove(filepath.Base(item.Path))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	sourceInfo, err := source.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, sourceInfo) {
		return "", errCheckoutReplaced
	}
	if err := s.verifyPartialCheckout(ctx, root, commonDir, item, sourceInfo); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	// An external writer can retain a file handle across the move. Preserve the directory for recovery.
	name := partialCheckoutQuarantinePrefix + strings.ToLower(rand.Text())
	result, moveErr := source.MoveTo(parent, name, false)
	if result.Committed() && moveErr == nil {
		path := filepath.Join(parentPath, name)
		s.logger.InfoContext(ctx, "worktree: partial checkout moved to quarantine",
			logWorktreeIDKey, item.ID, "path", item.Path, "quarantine_path", path)
		return path, result.PostCommitErr
	}
	return "", errors.Join(moveErr, result.PostCommitErr)
}

func (s *Service) verifyPartialCheckout(
	ctx context.Context, root, commonDir string, item Worktree, sourceInfo os.FileInfo,
) (err error) {
	dir, err := os.OpenRoot(item.Path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	dirInfo, err := dir.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(dirInfo, sourceInfo) {
		return errCheckoutReplaced
	}
	if err := verifyPartialCheckoutPointer(ctx, dir, commonDir, item); err != nil {
		return err
	}
	tree, err := s.readPartialCheckoutTree(ctx, root, commonDir, item.CreatedHead)
	if err != nil {
		return err
	}
	buffer := make([]byte, 64<<10)
	return fs.WalkDir(dir.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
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
		if err := verifyPartialContent(ctx, dir, filepath.FromSlash(name), info, tree[name], buffer); err != nil {
			return fmt.Errorf("check %q: %w", name, err)
		}
		return nil
	})
}

func verifyPartialCheckoutPointer(ctx context.Context, dir *os.Root, commonDir string, item Worktree) error {
	pointer, err := fileutil.OpenRegularFileAt(ctx, dir, gitMetadataDir)
	if err != nil {
		return err
	}
	raw, readErr := io.ReadAll(io.LimitReader(pointer, 4097))
	if err := errors.Join(readErr, pointer.Close()); err != nil {
		return err
	}
	target, ok := strings.CutPrefix(string(raw), "gitdir: ")
	if !ok || len(raw) > 4096 {
		return errCheckoutReplaced
	}
	target = filepath.FromSlash(strings.TrimSuffix(strings.TrimSuffix(target, "\n"), "\r"))
	if !filepath.IsAbs(target) {
		target = filepath.Join(item.Path, target)
	}
	target = filepath.Clean(target)
	adminRoot, err := worktreeAdminRoot(commonDir)
	if err != nil {
		return err
	}
	if filepath.Dir(target) != adminRoot {
		return errCheckoutReplaced
	}
	if item.GitDir != "" && item.GitDir != commonDir {
		if target != item.GitDir {
			return errCheckoutReplaced
		}
	} else if !adminEntryNamedFor(filepath.Base(target), filepath.Base(item.Path)) {
		return errCheckoutReplaced
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return errCheckoutReplaced
	}
	return nil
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
	digest := sha256.New()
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
