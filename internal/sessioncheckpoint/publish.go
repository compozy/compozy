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
	dir, leaf, err := fileutil.OpenParentDirectoryAt(t.root, t.local)
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if t.after.mode == "" {
		if t.before.mode == symlink {
			if err := t.verifyPublication(ctx, dir); err != nil {
				return notPublished, err
			}
			if err := t.root.Remove(t.local); err != nil {
				return publicationUncertain, err
			}
			return published, dir.Sync()
		}
		return t.remove(ctx, dir, leaf)
	}
	if t.after.mode == symlink {
		return t.publishLink(ctx, dir)
	}
	return t.publishFile(ctx, dir, leaf)
}

func (t transition) publishFile(ctx context.Context, dir *fileutil.Directory, leaf string) (publicationState, error) {
	mode := os.FileMode(0o600)
	if t.before.mode == regular || t.before.mode == executable {
		info, err := t.root.Lstat(t.local)
		if err != nil {
			return notPublished, err
		}
		mode = info.Mode().Perm() &^ 0o111
	}
	if t.after.mode == executable {
		mode |= (mode&0o444)>>2 | 0o100
	}
	var err error
	if t.before.mode == "" {
		// No replacement: Unix links the temporary file only if the leaf is absent.
		err = dir.AtomicWriteFile(leaf, t.data, mode, false)
		if errors.Is(err, os.ErrExist) && !errors.Is(err, fileutil.ErrPublishedNotDurable) {
			return notPublished, errors.Join(ErrPreimageChanged, err)
		}
	} else {
		// The precondition is the last operation before the atomic replacement.
		verified := false
		err = dir.AtomicWriteFileIf(leaf, t.data, mode, func() error {
			if err := t.verifyPublication(ctx, dir); err != nil {
				return err
			}
			verified = true
			return nil
		})
		if !verified {
			return notPublished, err
		}
	}
	if err == nil || errors.Is(err, fileutil.ErrPublishedNotDurable) {
		return published, err
	}
	return publicationUncertain, err
}

// Verify the content and both identities before mutation. POSIX cannot make
// a rename or unlink conditional on the contents of an existing file.
func (t transition) verifyPublication(ctx context.Context, dir *fileutil.Directory) error {
	before, err := t.root.Lstat(t.local)
	if err != nil {
		return errors.Join(ErrPreimageChanged, err)
	}
	if err := t.verify(ctx); err != nil {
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
	if err := t.verifyPublication(ctx, dir); err != nil {
		return notPublished, err
	}
	if err := dir.RemoveBoundRegularFile(file, leaf); err != nil {
		// Absence alone cannot identify which writer removed the file.
		return publicationUncertain, err
	}
	return published, nil
}

func (t transition) publishLink(ctx context.Context, dir *fileutil.Directory) (publicationState, error) {
	if t.before.mode == "" {
		if err := t.root.Symlink(string(t.data), t.local); err != nil {
			if errors.Is(err, os.ErrExist) {
				return notPublished, errors.Join(ErrPreimageChanged, err)
			}
			return publicationUncertain, err
		}
	} else {
		temp := filepath.Join(filepath.Dir(t.local), ".checkpoint-"+rand.Text())
		if err := t.root.Symlink(string(t.data), temp); err != nil {
			return notPublished, err
		}
		if err := t.verifyPublication(ctx, dir); err != nil {
			return notPublished, errors.Join(err, t.root.Remove(temp))
		}
		if err := t.root.Rename(temp, t.local); err != nil {
			return publicationUncertain, errors.Join(err, t.root.Remove(temp))
		}
	}
	return published, dir.Sync()
}
