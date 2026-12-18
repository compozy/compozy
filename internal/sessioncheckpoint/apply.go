package sessioncheckpoint

import (
	"context"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- Git uses SHA-1 IDs in repositories with the original object format.
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

var ErrPreimageChanged = errors.New("the file changed after the restore plan")

type ApplyHooks struct {
	Intent           func() error
	CreatedDirectory func(path string)
	Complete         func() error
}

type publicationState uint8

const (
	notPublished publicationState = iota
	publicationUncertain
	published
)

type ApplyError struct {
	// NotPublished is true only when the failing transition provably did not publish.
	NotPublished       bool
	AppliedPaths       []string
	CreatedDirectories []string
	Err                error
}

var _ error = (*ApplyError)(nil)

func (e *ApplyError) Error() string { return fmt.Sprintf("checkpoint restore failed: %v", e.Err) }
func (e *ApplyError) Unwrap() error { return e.Err }

func (s *Store) RestoreToBaseline(
	ctx context.Context,
	checkoutRoot, baselineTreeOID string,
	changes []FileChange,
) error {
	var failure ApplyError
	hooks := ApplyHooks{CreatedDirectory: func(dir string) {
		failure.CreatedDirectories = append(failure.CreatedDirectories, dir)
	}}
	for _, change := range changes {
		state, err := s.apply(ctx, checkoutRoot, change.currentTree, baselineTreeOID, change.Path, hooks)
		if state == published {
			failure.AppliedPaths = append(failure.AppliedPaths, change.Path)
		}
		if err != nil {
			failure.Err = err
			failure.NotPublished = state == notPublished
			return &failure
		}
	}
	return nil
}

// ApplyChange verifies one transition. The caller holds the checkout lock and owns recovery.
func (s *Store) ApplyChange(
	ctx context.Context,
	checkoutRoot, fromTreeOID, toTreeOID, path string,
	hooks ApplyHooks,
) error {
	var created []string
	record := hooks.CreatedDirectory
	hooks.CreatedDirectory = func(dir string) {
		created = append(created, dir)
		if record != nil {
			record(dir)
		}
	}
	state, err := s.apply(ctx, checkoutRoot, fromTreeOID, toTreeOID, path, hooks)
	if err == nil {
		return nil
	}
	failure := &ApplyError{Err: err, CreatedDirectories: created, NotPublished: state == notPublished}
	if state == published {
		failure.AppliedPaths = []string{path}
	}
	return failure
}

type transition struct {
	name, local   string
	before, after treeEntry
	data          []byte
	root          *os.Root
}

func (s *Store) apply(
	ctx context.Context,
	checkoutRoot, from, to, name string,
	hooks ApplyHooks,
) (state publicationState, err error) {
	local, err := localPath(name)
	if err != nil {
		return notPublished, err
	}
	if !validOID(from) || !validOID(to) || len(from) != len(to) {
		return notPublished, errors.New("invalid checkpoint tree ID")
	}
	root, err := openCheckoutRoot(checkoutRoot)
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	t := transition{name: name, local: local, root: root}
	if err := t.load(ctx, s.shadow(checkoutRoot), from, to); err != nil {
		return notPublished, err
	}
	if err := t.guard(ctx); err != nil {
		return notPublished, err
	}
	live, err := t.current(ctx)
	if err != nil {
		return notPublished, err
	}
	if live == t.after {
		return notPublished, nil
	}
	if live != t.before {
		return notPublished, ErrPreimageChanged
	}
	if hooks.Intent != nil {
		if err := hooks.Intent(); err != nil {
			return notPublished, err
		}
		if err := t.guard(ctx); err != nil {
			return notPublished, err
		}
	}
	if err := t.verify(ctx); err != nil {
		return notPublished, err
	}
	if t.before.mode == "" {
		if err := t.createParents(ctx, hooks.CreatedDirectory); err != nil {
			return notPublished, err
		}
	}
	state, err = t.publish(ctx)
	if state == published && hooks.Complete != nil {
		err = errors.Join(err, hooks.Complete())
	}
	return state, err
}

func (t *transition) load(ctx context.Context, g gitRepo, from, to string) error {
	data, err := g.run(
		ctx,
		"diff-tree",
		"--no-commit-id",
		"--no-renames",
		"--no-abbrev",
		"--raw",
		"-r",
		"-z",
		from,
		to,
		"--",
		t.name,
	)
	if err != nil {
		return err
	}
	metadata, tail, ok := strings.Cut(string(data), "\x00")
	fields := strings.Fields(metadata)
	if !ok || tail != t.name+"\x00" || len(fields) != 5 {
		return ErrSkippedPathConflict
	}
	if fields[0] != ":000000" {
		t.before = treeEntry{strings.TrimPrefix(fields[0], ":"), fields[2]}
	}
	if fields[1] != "000000" {
		t.after = treeEntry{fields[1], fields[3]}
	}
	for _, entry := range []treeEntry{t.before, t.after} {
		switch entry.mode {
		case "", regular, executable, symlink:
		default:
			return ErrSkippedPathConflict
		}
	}
	if t.after.mode != "" {
		t.data, err = g.run(ctx, "cat-file", "blob", t.after.oid)
	}
	return err
}

func (t transition) guard(ctx context.Context) error {
	if err := t.parents(); err != nil {
		return err
	}
	ignored, err := (gitRepo{dir: t.root.Name()}).ignored(ctx, []string{t.name})
	if err != nil {
		return err
	}
	if ignored[t.name] {
		return ErrSkippedPathConflict
	}
	return nil
}

func (t transition) parents() error {
	info, err := t.root.Stat(".")
	if err != nil {
		return err
	}
	live, err := os.Lstat(t.root.Name())
	if err != nil || !os.SameFile(info, live) {
		return errors.Join(ErrSkippedPathConflict, err)
	}
	blocked, err := checkAncestors(t.root, t.name, nil)
	if err != nil || blocked != "" {
		return errors.Join(ErrSkippedPathConflict, err)
	}
	return nil
}

func (t transition) current(ctx context.Context) (treeEntry, error) {
	return workingEntry(ctx, t.root, t.local, max(len(t.before.oid), len(t.after.oid)))
}

func workingEntry(ctx context.Context, root *os.Root, local string, width int) (treeEntry, error) {
	info, err := root.Lstat(local)
	if errors.Is(err, os.ErrNotExist) {
		return treeEntry{}, nil
	}
	if err != nil {
		return treeEntry{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		link, err := root.Readlink(local)
		if err != nil {
			return treeEntry{}, err
		}
		return blobIdentity(ctx, strings.NewReader(link), int64(len(link)), width, symlink)
	}
	if !info.Mode().IsRegular() {
		return treeEntry{}, ErrSkippedPathConflict
	}
	file, err := fileutil.OpenRegularFile(filepath.Join(root.Name(), local))
	if err != nil {
		return treeEntry{}, err
	}
	entry, err := blobIdentity(ctx, file, info.Size(), width, gitMode(info))
	return entry, errors.Join(err, file.Close())
}

func blobIdentity(ctx context.Context, reader io.Reader, size int64, width int, mode string) (treeEntry, error) {
	digest := sha256.New()
	if width == 40 {
		digest = sha1.New() // #nosec G401 -- Compare the Git object ID in the source repository format.
	}
	fmt.Fprintf(digest, "blob %d\x00", size)
	count, err := copyContext(ctx, digest, reader)
	if err != nil {
		return treeEntry{}, err
	}
	if count != size {
		return treeEntry{}, ErrPreimageChanged
	}
	return treeEntry{mode, hex.EncodeToString(digest.Sum(nil))}, nil
}

func (t transition) verify(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.parents(); err != nil {
		return err
	}
	live, err := t.current(ctx)
	if err != nil {
		return err
	}
	if live != t.before {
		return ErrPreimageChanged
	}
	return ctx.Err()
}

func (t transition) createParents(ctx context.Context, record func(string)) error {
	var missing []string
	for dir := path.Dir(t.name); dir != "."; dir = path.Dir(dir) {
		info, err := t.root.Lstat(filepath.FromSlash(dir))
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, dir)
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return ErrSkippedPathConflict
		}
		break
	}
	for _, dir := range slices.Backward(missing) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := t.root.Mkdir(filepath.FromSlash(dir), 0o755); err != nil {
			return err
		}
		record(dir)
	}
	if len(missing) != 0 {
		return t.verify(ctx)
	}
	return nil
}

func openCheckoutRoot(checkoutRoot string) (*os.Root, error) {
	canonical, err := fileutil.CanonicalExistingDirectoryExact(checkoutRoot)
	if err != nil || canonical != checkoutRoot {
		return nil, errors.Join(ErrSkippedPathConflict, err)
	}
	return os.OpenRoot(canonical)
}

// RemoveCreatedDirectories reverses directory creation after the caller restores the files.
func RemoveCreatedDirectories(ctx context.Context, checkoutRoot string, dirs []string) (err error) {
	if len(dirs) == 0 {
		return nil
	}
	root, err := openCheckoutRoot(checkoutRoot)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for _, name := range slices.Backward(dirs) {
		if err := ctx.Err(); err != nil {
			return err
		}
		local, err := localPath(name)
		if err != nil {
			return err
		}
		if err := (transition{root: root, name: name}).parents(); err != nil {
			return err
		}
		info, err := root.Lstat(local)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return ErrSkippedPathConflict
		}
		if err := root.Remove(local); err != nil {
			return err
		}
	}
	return nil
}

func (t transition) publish(ctx context.Context) (state publicationState, err error) {
	dir, leaf, err := fileutil.OpenParentDirectory(filepath.Join(t.root.Name(), t.local))
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if t.after.mode == "" {
		if t.before.mode == symlink {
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
	if t.before.mode == "" {
		err = dir.AtomicWriteFile(leaf, t.data, mode, false)
	} else {
		// The precondition is the last operation before the atomic replacement.
		verified := false
		err = dir.AtomicWriteFileIf(leaf, t.data, mode, func() error {
			if err := t.verify(ctx); err != nil {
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

func (t transition) remove(
	ctx context.Context, dir *fileutil.Directory, leaf string,
) (state publicationState, err error) {
	file, err := dir.OpenRegularFile(leaf)
	if err != nil {
		return notPublished, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := t.verify(ctx); err != nil {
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
			return publicationUncertain, err
		}
	} else {
		temp := filepath.Join(filepath.Dir(t.local), ".checkpoint-"+rand.Text())
		if err := t.root.Symlink(string(t.data), temp); err != nil {
			return notPublished, err
		}
		if err := t.verify(ctx); err != nil {
			return notPublished, errors.Join(err, t.root.Remove(temp))
		}
		if err := t.root.Rename(temp, t.local); err != nil {
			return publicationUncertain, errors.Join(err, t.root.Remove(temp))
		}
	}
	return published, dir.Sync()
}
