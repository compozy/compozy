package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type moveProjectionEntry struct {
	path, oldMode, newMode, oid string
}

func (g moveGit) restoreMoveProjection(
	ctx context.Context, capture MoveCapture, afterWrite func(context.Context, string) error,
) (err error) {
	entries, err := g.moveProjection(ctx, capture.Head, capture.WorktreeCommit)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(g.path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for _, entry := range entries {
		if err := removeMoveProjectionEntry(root, entry); err != nil {
			return err
		}
	}
	for _, entry := range entries {
		if entry.newMode != gitModeMissing {
			if err := g.writeMoveProjectionEntry(ctx, root, entry); err != nil {
				return err
			}
			if afterWrite != nil {
				if err := afterWrite(ctx, entry.path); err != nil {
					return err
				}
			}
		}
	}
	if err := g.command(ctx, "-c", "core.protectHFS=true", "-c", "core.protectNTFS=true",
		"read-tree", capture.IndexCommit); err != nil {
		return err
	}
	if err := g.command(ctx, "update-index", "--refresh"); err != nil && !gitExitedWithCode(err, 1) {
		return err
	}
	return nil
}

func (g moveGit) moveProjection(ctx context.Context, head, worktree string) ([]moveProjectionEntry, error) {
	output, err := g.run(ctx, "diff-tree", "-r", "--no-renames", "--no-commit-id", "--no-abbrev",
		"--raw", "-z", head, worktree, "--")
	if err != nil {
		return nil, err
	}
	if output == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(output, "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return nil, errors.New("worktree: incomplete move projection")
	}
	entries := make([]moveProjectionEntry, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		metadata := strings.Fields(fields[i])
		if len(metadata) != 5 || !strings.HasPrefix(metadata[0], ":") || !moveOID(metadata[3]) {
			return nil, errors.New("worktree: invalid move projection")
		}
		path, err := movePath(fields[i+1])
		if err != nil {
			return nil, err
		}
		entries = append(entries, moveProjectionEntry{
			path: path, oldMode: strings.TrimPrefix(metadata[0], ":"), newMode: metadata[1], oid: metadata[3],
		})
	}
	return entries, nil
}

func removeMoveProjectionEntry(root *os.Root, entry moveProjectionEntry) error {
	if entry.oldMode == gitModeMissing {
		return nil
	}
	info, err := lstatMovePath(root, entry.path)
	if movePathAbsent(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() && entry.oldMode != gitModeLink {
		return errors.New("worktree: checkout changed before move restoration")
	}
	if err := root.Remove(entry.path); err != nil {
		return err
	}
	for parent := filepath.Dir(entry.path); parent != "."; parent = filepath.Dir(parent) {
		if err := root.Remove(parent); err != nil {
			// Ancestors still containing unchanged files are part of the projection.
			break
		}
	}
	return nil
}

func (g moveGit) writeMoveProjectionEntry(ctx context.Context, root *os.Root, entry moveProjectionEntry) (err error) {
	if err := root.MkdirAll(filepath.Dir(entry.path), 0o755); err != nil {
		return err
	}
	info, err := lstatMovePath(root, entry.path)
	if err == nil {
		// A directory replaced by a file is now empty after the deletions pass.
		if !info.IsDir() {
			return errors.New("worktree: checkout path unexpectedly exists")
		}
		if err := root.Remove(entry.path); err != nil {
			return err
		}
	} else if !movePathAbsent(err) {
		return err
	}
	var mode os.FileMode
	switch entry.newMode {
	case gitModeLink:
		return root.Mkdir(entry.path, 0o755)
	case gitModeSymlink:
		target, err := g.run(ctx, "cat-file", gitBlob, entry.oid)
		if err != nil {
			return err
		}
		return root.Symlink(target, entry.path)
	case gitModeExecutable:
		mode = 0o755
	case gitModeRegular:
		mode = 0o644
	default:
		return errors.New("worktree: unsupported move file mode")
	}
	file, err := root.OpenFile(entry.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := file.Chmod(mode); err != nil {
		return err
	}
	g.options.output = file
	return g.command(ctx, "cat-file", gitBlob, entry.oid)
}
