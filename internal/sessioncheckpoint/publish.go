package sessioncheckpoint

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

func (t transition) publish(ctx context.Context) (state publicationState, err error) {
	if t.after.mode == symlink || (t.after.mode == "" && t.before.mode == symlink) {
		return t.publishLink(ctx)
	}
	dir, leaf, err := fileutil.OpenParentDirectoryAt(ctx, t.root, t.local)
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if t.after.mode == "" {
		return t.remove(ctx, dir, leaf)
	}
	return t.publishFile(ctx, dir, leaf)
}

func (t transition) publishFile(ctx context.Context, dir *fileutil.Directory, leaf string) (publicationState, error) {
	mode := os.FileMode(0o600)
	var original os.FileInfo
	var err error
	if t.before.mode == regular || t.before.mode == executable {
		original, err = t.root.Lstat(t.local)
		if err != nil {
			return notPublished, err
		}
		mode = original.Mode().Perm() &^ 0o111
	}
	if t.after.mode == executable {
		mode |= (mode&0o444)>>2 | 0o100
	}
	if t.before.mode == "" {
		// The check runs after the staging sync, immediately before exclusive publication.
		err = dir.AtomicCreateFileIf(ctx, leaf, t.data, mode, func() error {
			return t.verifyParent(ctx, dir)
		})
		if err == nil || errors.Is(err, fileutil.ErrPublishedNotDurable) {
			return published, err
		}
		if errors.Is(err, os.ErrExist) {
			err = errors.Join(ErrPreimageChanged, err)
		}
		return notPublished, err
	}
	verified := false
	err = dir.AtomicWriteFileIf(leaf, t.data, mode, func() error {
		if err := t.verifyPublication(ctx, dir, original); err != nil {
			return err
		}
		verified = true
		return nil
	})
	if !verified {
		return notPublished, err
	}
	if err == nil || errors.Is(err, fileutil.ErrPublishedNotDurable) {
		return published, err
	}
	return publicationUncertain, err
}

func (t transition) verifyParent(ctx context.Context, dir *fileutil.Directory) error {
	if err := t.parents(); err != nil {
		return err
	}
	held, err := dir.Stat()
	if err != nil {
		return err
	}
	current, err := t.root.Lstat(filepath.Dir(t.local))
	if err != nil || !os.SameFile(held, current) {
		return errors.Join(ErrPreimageChanged, err)
	}
	return ctx.Err()
}

// Verify the content and both identities before mutation. POSIX cannot make
// a rename or unlink conditional on the contents of an existing file.
func (t transition) verifyPublication(ctx context.Context, dir *fileutil.Directory, original os.FileInfo) error {
	before, err := t.root.Lstat(t.local)
	if err != nil {
		return errors.Join(ErrPreimageChanged, err)
	}
	// A chmod during staging must not restore the earlier permissions.
	if original != nil && (!os.SameFile(original, before) || original.Mode() != before.Mode()) {
		return ErrPreimageChanged
	}
	if err := t.verify(ctx); err != nil {
		return err
	}
	if err := t.verifyParent(ctx, dir); err != nil {
		return err
	}
	after, err := t.root.Lstat(t.local)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() ||
		before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
		return errors.Join(ErrPreimageChanged, err)
	}
	return ctx.Err()
}

func (t transition) remove(
	ctx context.Context, dir *fileutil.Directory, leaf string,
) (state publicationState, err error) {
	file, err := dir.OpenRegularFile(leaf)
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := t.verifyPublication(ctx, dir, nil); err != nil {
		return notPublished, err
	}
	if err := dir.RemoveBoundRegularFile(file, leaf); err != nil {
		if errors.Is(err, fileutil.ErrPublishedNotDurable) {
			return published, err
		}
		// Absence alone cannot identify which writer removed the file.
		return publicationUncertain, err
	}
	return published, nil
}

func (t transition) publishLink(ctx context.Context) (state publicationState, err error) {
	// Resolve the parent once. All link operations use leaf names on this root.
	dir, err := t.root.OpenRoot(filepath.Dir(t.local))
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	// os.Root has no Sync method. Acquire the flush handle from the pinned directory itself.
	parent, leaf, err := fileutil.OpenParentDirectoryAt(ctx, dir, filepath.Base(t.local))
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	if err := t.verifyParent(ctx, parent); err != nil {
		return notPublished, err
	}
	switch {
	case t.after.mode == "":
		if err := t.verifyPublication(ctx, parent, nil); err != nil {
			return notPublished, err
		}
		if err := dir.Remove(leaf); err != nil {
			return publicationUncertain, err
		}
	case t.before.mode == "":
		if err := dir.Symlink(string(t.data), leaf); err != nil {
			if errors.Is(err, os.ErrExist) {
				return notPublished, errors.Join(ErrPreimageChanged, err)
			}
			return notPublished, err
		}
	default:
		temp := ".checkpoint-" + rand.Text()
		if err := dir.Symlink(string(t.data), temp); err != nil {
			return notPublished, err
		}
		if err := t.verifyPublication(ctx, parent, nil); err != nil {
			return notPublished, errors.Join(err, dir.Remove(temp))
		}
		if err := dir.Rename(temp, leaf); err != nil {
			return publicationUncertain, errors.Join(err, dir.Remove(temp))
		}
	}
	return published, parent.Sync()
}
