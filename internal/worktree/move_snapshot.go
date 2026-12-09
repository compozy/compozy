package worktree

import (
	"cmp"
	"context"
	"crypto/sha1" // #nosec G505 -- Git object identity, not an authentication primitive.
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	gitModeMissing    = "000000"
	gitModeRegular    = "100644"
	gitModeExecutable = "100755"
	gitModeSymlink    = "120000"
	gitModeLink       = "160000"
)

type SnapshotExpectation struct {
	Head, IndexTree, WorktreeTree string
	IgnoredRegenerable            []string
	// OtherSessionsBound excludes the moved session while the usage lock fences binding changes.
	OtherSessionsBound func(context.Context, Worktree) (bool, error)
}

type moveSnapshot struct {
	head, branch, indexTree, worktreeTree string
	indexHash                             [sha256.Size]byte
}

type moveTreeEntry struct {
	mode, oid string
}

func (g moveGit) snapshotBasis(ctx context.Context) (moveSnapshot, []byte, error) {
	head, err := g.resolveMoveRef(ctx, "HEAD")
	if err != nil {
		return moveSnapshot{}, nil, err
	}
	branch, err := g.moveHeadBranch(ctx)
	if err != nil && !gitExitedWithCode(err, 1) {
		return moveSnapshot{}, nil, err
	}
	indexPath, err := g.moveGitPath(ctx, "index")
	if err != nil {
		return moveSnapshot{}, nil, err
	}
	dir, err := fileutil.CanonicalExistingDirectory(filepath.Dir(indexPath))
	if err != nil {
		return moveSnapshot{}, nil, err
	}
	index, _, err := fileutil.ReadRegularFile(filepath.Join(dir, filepath.Base(indexPath)))
	if err != nil {
		return moveSnapshot{}, nil, err
	}
	return moveSnapshot{
		head: head, branch: strings.TrimPrefix(branch, moveHeadsPrefix), indexHash: sha256.Sum256(index),
	}, index, nil
}

func (g moveGit) snapshot(ctx context.Context, temporary string) (moveSnapshot, error) {
	snapshot, index, err := g.snapshotBasis(ctx)
	if err != nil {
		return moveSnapshot{}, err
	}
	g.options.index = filepath.Join(temporary, "index")
	if err := os.WriteFile(g.options.index, index, 0o600); err != nil {
		return moveSnapshot{}, err
	}
	snapshot.indexTree, err = g.value(ctx, "write-tree")
	if err != nil {
		return moveSnapshot{}, err
	}
	snapshot.worktreeTree, err = g.rawWorktreeTree(ctx, snapshot.indexTree)
	return snapshot, err
}

func (s moveSnapshot) sameBasis(other moveSnapshot) bool {
	return s.head == other.head && s.branch == other.branch && s.indexHash == other.indexHash
}

func (g moveGit) rawWorktreeTree(ctx context.Context, indexTree string) (tree string, err error) {
	files, err := g.run(ctx, "ls-files", "--stage", "-v", "-z")
	if err != nil {
		return "", err
	}
	untracked, err := g.run(ctx, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	fileMode, err := g.value(ctx, "config", "--get", "--type=bool", "--default=true", "core.filemode")
	if err != nil {
		return "", err
	}
	canonical, err := fileutil.CanonicalExistingDirectory(g.path)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	var changes strings.Builder
	projection := moveProjector{
		git: g, root: root, changes: &changes, oidLength: len(indexTree), executable: fileMode == "true",
	}
	seen := make(map[string]bool)
	for record := range strings.SplitSeq(files, "\x00") {
		if record == "" {
			continue
		}
		metadata, path, found := strings.Cut(record, "\t")
		fields := strings.Fields(metadata)
		if !found || len(fields) != 4 || fields[3] != "0" || !moveOID(fields[2]) {
			return "", errors.New("worktree: invalid or unmerged move index entry")
		}
		seen[path] = true
		entry := moveTreeEntry{mode: fields[1], oid: fields[2]}
		if err := projection.path(ctx, path, entry, strings.EqualFold(fields[0], "S")); err != nil {
			return "", err
		}
	}
	for path := range strings.SplitSeq(untracked, "\x00") {
		if path == "" || seen[path] {
			continue
		}
		if err := projection.path(ctx, path, moveTreeEntry{}, false); err != nil {
			return "", err
		}
	}
	if changes.Len() != 0 {
		if err := g.withInput(changes.String()).command(ctx, "update-index", "-z", "--index-info"); err != nil {
			return "", err
		}
	}
	return g.value(ctx, "write-tree")
}

type moveProjector struct {
	git        moveGit
	root       *os.Root
	changes    *strings.Builder
	oidLength  int
	executable bool
}

func (p moveProjector) path(ctx context.Context, path string, old moveTreeEntry, skipWorktree bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := movePath(strings.TrimSuffix(path, "/"))
	if err != nil {
		return err
	}
	info, err := lstatMovePath(p.root, name)
	if movePathAbsent(err) {
		if old.oid != "" && !skipWorktree {
			fmt.Fprintf(p.changes, "0 %s\t%s\x00", strings.Repeat("0", p.oidLength), path)
		}
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return p.directory(ctx, path, name, old)
	}
	entry, err := p.rawBlob(ctx, name, info, old)
	if err != nil {
		return err
	}
	if entry != old || info.Size() == 0 {
		fmt.Fprintf(p.changes, "%s %s\t%s\x00", entry.mode, entry.oid, path)
	}
	return nil
}

func lstatMovePath(root *os.Root, name string) (os.FileInfo, error) {
	parent := "."
	for part := range strings.SplitSeq(filepath.Dir(name), string(filepath.Separator)) {
		if part == "." {
			continue
		}
		parent = filepath.Join(parent, part)
		info, err := root.Lstat(parent)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, os.ErrNotExist
		}
	}
	return root.Lstat(name)
}

func movePathAbsent(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func (p moveProjector) directory(ctx context.Context, path, name string, old moveTreeEntry) error {
	_, err := p.root.Lstat(filepath.Join(name, ".git"))
	if err == nil {
		if old.mode != gitModeLink {
			return &ErrMoveNestedRepoDirty{Path: strings.TrimSuffix(path, "/")}
		}
		submodule := moveGit{runner: p.git.runner, path: filepath.Join(p.git.path, name)}
		head, err := submodule.resolveMoveRef(ctx, "HEAD")
		if err != nil || head != old.oid {
			return &ErrMoveNestedRepoDirty{Path: path}
		}
		status, err := submodule.run(ctx, "status", "--porcelain=v2", "--untracked-files=all", "--ignore-submodules=none")
		if err != nil {
			return err
		}
		if status != "" {
			return &ErrMoveNestedRepoDirty{Path: path}
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if old.oid != "" && old.mode != gitModeLink {
		fmt.Fprintf(p.changes, "0 %s\t%s\x00", strings.Repeat("0", p.oidLength), path)
	}
	return nil
}

func (p moveProjector) rawBlob(
	ctx context.Context, name string, info os.FileInfo, old moveTreeEntry,
) (_ moveTreeEntry, err error) {
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := p.root.Readlink(name)
		if err != nil {
			return moveTreeEntry{}, err
		}
		return p.git.writeMoveBlob(ctx, strings.NewReader(target), int64(len(target)), gitModeSymlink, old, p.oidLength)
	}
	if !info.Mode().IsRegular() {
		return moveTreeEntry{}, errors.New("worktree: move can capture only regular files and symlinks")
	}
	file, err := fileutil.OpenRegularFile(filepath.Join(p.root.Name(), name))
	if err != nil {
		return moveTreeEntry{}, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	mode := gitModeRegular
	if (p.executable && info.Mode()&0o100 != 0) || (!p.executable && old.mode == gitModeExecutable) {
		mode = gitModeExecutable
	}
	return p.git.writeMoveBlob(ctx, file, info.Size(), mode, old, p.oidLength)
}

func (g moveGit) writeMoveBlob(
	ctx context.Context, reader io.ReadSeeker, size int64, mode string, old moveTreeEntry, oidLength int,
) (moveTreeEntry, error) {
	if old.oid != "" {
		var digest hash.Hash = sha256.New()
		if oidLength == 40 {
			digest = sha1.New() // #nosec G401 -- Mirrors the repository's Git object format.
		}
		fmt.Fprintf(digest, "blob %d\x00", size)
		n, err := io.Copy(digest, reader)
		if err != nil {
			return moveTreeEntry{}, err
		}
		if n != size {
			return moveTreeEntry{}, ErrMoveCaptureUnstable
		}
		if hex.EncodeToString(digest.Sum(nil)) == old.oid {
			return moveTreeEntry{mode: mode, oid: old.oid}, nil
		}
		if _, err := reader.Seek(0, io.SeekStart); err != nil {
			return moveTreeEntry{}, err
		}
	}
	g.options.input = reader
	oid, err := g.value(ctx, "hash-object", "--no-filters", "-w", "--stdin")
	return moveTreeEntry{mode: mode, oid: oid}, err
}

func (g moveGit) changedPaths(ctx context.Context, from, to string) ([]string, error) {
	if from == to {
		return nil, nil
	}
	output, err := g.run(ctx, "diff-tree", "-r", "--no-renames", "--no-commit-id", "--name-only", "-z", from, to, "--")
	if err != nil {
		return nil, err
	}
	if output == "" {
		return nil, nil
	}
	return strings.Split(strings.TrimSuffix(output, "\x00"), "\x00"), nil
}

func (g moveGit) snapshotCommit(ctx context.Context, tree, parent, subject string) (string, error) {
	return g.value(ctx, "-c", "user.name=Compozy", "-c", "user.email=move@compozy.local",
		"commit-tree", tree, "-p", parent, "--no-gpg-sign", "-m", subject)
}

func (g moveGit) withTemporarySnapshot(
	ctx context.Context, stable bool, use func(moveGit, moveSnapshot) error,
) (err error) {
	directory, err := os.MkdirTemp("", "compozy-move-snapshot-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	g, err = g.temporaryObjects(ctx, directory)
	if err != nil {
		return err
	}
	read := g.snapshot
	if stable {
		read = g.stableSnapshot
	}
	snapshot, err := read(ctx, directory)
	if err != nil {
		return err
	}
	return use(g, snapshot)
}

func (c MoveCapture) SnapshotExpectation(regenerable []string) SnapshotExpectation {
	return SnapshotExpectation{
		Head: c.Head, IndexTree: c.IndexTree, WorktreeTree: c.WorktreeTree, IgnoredRegenerable: regenerable,
	}
}

func (s moveSnapshot) agreesWith(expect SnapshotExpectation) bool {
	return s.head == expect.Head && s.indexTree == expect.IndexTree && s.worktreeTree == expect.WorktreeTree
}

func (s moveSnapshot) expectationAgainst(expect SnapshotExpectation) SnapshotExpectation {
	return SnapshotExpectation{
		Head: cmp.Or(expect.Head, s.head), IndexTree: cmp.Or(expect.IndexTree, s.indexTree),
		WorktreeTree: cmp.Or(expect.WorktreeTree, s.worktreeTree),
	}
}

func (g moveGit) stableSnapshot(ctx context.Context, directory string) (moveSnapshot, error) {
	for range 2 {
		first, err := g.snapshot(ctx, directory)
		if errors.Is(err, ErrMoveCaptureUnstable) {
			continue
		}
		if err != nil {
			return moveSnapshot{}, err
		}
		second, err := g.snapshot(ctx, directory)
		if errors.Is(err, ErrMoveCaptureUnstable) {
			continue
		}
		if err != nil {
			return moveSnapshot{}, err
		}
		last, _, err := g.snapshotBasis(ctx)
		if err != nil {
			return moveSnapshot{}, err
		}
		if first == second && second.sameBasis(last) {
			return first, nil
		}
	}
	return moveSnapshot{}, ErrMoveCaptureUnstable
}
