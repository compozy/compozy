package changes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	// changeTimeMargin covers the clock tick of a local file system. A second write in the same tick
	// gives the same change time. A network file system takes the change time from the clock of its
	// server. The margin does not cover a server clock that is behind the local clock by more than
	// the margin, so a rewrite of the same size during a snapshot can then stay undetected.
	changeTimeMargin = 100 * time.Millisecond
	// coarseChangeTimeMargin covers file systems that store whole or even seconds only.
	coarseChangeTimeMargin = 2 * time.Second
)

// treeStatus is one `git status` read. Its paths are relative to the project root.
type treeStatus struct {
	raw        []byte
	head       string
	changed    []string
	conflicted []string
	untracked  []string
}

// treeMark identifies the state of a tree at one moment. When two equal marks enclose a snapshot,
// every read of the snapshot saw the same tree.
type treeMark struct {
	status []byte
	// taken is a time between the status and the diff. Every covered file must be older than taken.
	taken time.Time
	// paths are the covered paths, and files are their states. Only the first FileLimit files count.
	paths []string
	files []string
	rows  int
	// settled is false when a later write could leave the same mark, so the mark proves nothing.
	settled bool
}

func (e *GitEngine) showPrefix(ctx context.Context, root projectfiles.Root) (string, error) {
	prefix, err := e.git(ctx, root, 4096, "rev-parse", "--show-prefix")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return strings.TrimSuffix(string(prefix), "\n"), nil
}

func (e *GitEngine) status(ctx context.Context, root projectfiles.Root, prefix string) (treeStatus, error) {
	raw, err := e.git(
		ctx, root, metadataLimit,
		"status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z", "--", ".",
	)
	if err != nil {
		return treeStatus{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	facts, err := worktree.ParseStatusV2(raw)
	if err != nil {
		return treeStatus{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	result := parseTreeStatus(raw, prefix)
	result.head = facts.HeadSHA
	return result, nil
}

func parseTreeStatus(raw []byte, prefix string) treeStatus {
	result := treeStatus{raw: raw}
	add := func(path string, lists ...*[]string) {
		name, ok := strings.CutPrefix(path, prefix)
		if !ok || name == "" {
			return
		}
		result.changed = append(result.changed, name)
		for _, list := range lists {
			*list = append(*list, name)
		}
	}
	records := strings.Split(string(raw), "\x00")
	for i := 0; i < len(records); i++ {
		record := records[i]
		if record == "" {
			continue
		}
		switch record[0] {
		case '1':
			if parts := strings.SplitN(record, " ", 9); len(parts) == 9 {
				add(parts[8])
			}
		case '2':
			if parts := strings.SplitN(record, " ", 10); len(parts) == 10 {
				add(parts[9])
			}
			// The old path of a rename is a record of its own and can look like any other record.
			if i++; i < len(records) {
				add(records[i])
			}
		case 'u':
			if parts := strings.SplitN(record, " ", 11); len(parts) == 11 {
				add(parts[10], &result.conflicted)
			}
		case '?':
			add(strings.TrimPrefix(record, "? "), &result.untracked)
		}
	}
	slices.Sort(result.changed)
	result.changed = slices.Compact(result.changed)
	return result
}

// mark adds the state of each changed file to status.
func (e *GitEngine) mark(ctx context.Context, root projectfiles.Root, status *treeStatus) (treeMark, error) {
	mark := treeMark{status: status.raw, taken: e.now(), settled: true}
	err := e.cover(ctx, root, &mark, status.changed)
	return mark, err
}

// coverUnlisted adds the paths of files that status does not list. A summary reads the content on
// disk, and status is silent when the target of a committed link is ignored or when the index tells
// Git to skip a file. The diff also lists a clean file that changed only while the diff ran. Call it
// after the diff and before the first read of these files.
func (e *GitEngine) coverUnlisted(
	ctx context.Context, root projectfiles.Root, mark *treeMark, status *treeStatus, files map[string]FileChange,
) error {
	if !mark.settled {
		return nil
	}
	var paths []string
	for _, file := range files {
		for _, path := range []string{file.Path, file.OldPath} {
			if _, listed := slices.BinarySearch(status.changed, path); path != "" && !listed {
				paths = append(paths, path)
			}
		}
	}
	slices.Sort(paths)
	return e.cover(ctx, root, mark, slices.Compact(paths))
}

// cover adds the state of each path to mark. A mark with more files than the limit is not settled,
// because it is not complete.
func (e *GitEngine) cover(
	ctx context.Context, root projectfiles.Root, mark *treeMark, paths []string,
) (err error) {
	confined, err := os.OpenRoot(root.AbsPath)
	if err != nil {
		return projectfiles.ErrRootUnavailable
	}
	defer func() { err = errors.Join(err, confined.Close()) }()
	mark.paths = append(mark.paths, paths...)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if projectfiles.ValidatePath(path) != nil {
			continue
		}
		if mark.rows == FileLimit {
			mark.settled = false
			break
		}
		state, changed, err := markFile(confined, path)
		if err != nil {
			return err
		}
		mark.files = append(mark.files, state)
		if state == notFileMark {
			continue
		}
		mark.rows++
		if state != missingMark {
			mark.settled = mark.settled && settledBefore(changed, mark.taken)
		}
	}
	return nil
}

const (
	missingMark = "missing"
	// notFileMark is a directory or a special file, which has no content in a summary.
	notFileMark = "not a file"
	// unreadableMark has no change time, so it never settles. Two different read errors look equal.
	unreadableMark = "unreadable"
)

func markFile(confined *os.Root, path string) (state string, changed time.Time, err error) {
	file, err := projectfiles.OpenRegularFile(confined, path)
	if errors.Is(err, fs.ErrNotExist) {
		return missingMark, time.Time{}, nil
	}
	if errors.Is(err, projectfiles.ErrNotAFile) {
		return notFileMark, time.Time{}, nil
	}
	if err != nil {
		return unreadableMark, time.Time{}, nil
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	state, changed, err = fileFacts(file, info)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return state, changed, nil
}

// settledBefore reports whether every write after taken gives the file a new change time. A platform
// without a change time gives the zero time, which never settles.
func settledBefore(changed, taken time.Time) bool {
	margin := changeTimeMargin
	if changed.Nanosecond() == 0 {
		margin = coarseChangeTimeMargin
	}
	return !changed.IsZero() && changed.Add(margin).Before(taken)
}

// unchanged reports whether the tree still has the state of before.
func (e *GitEngine) unchanged(
	ctx context.Context, root projectfiles.Root, prefix string, before *treeMark,
) (bool, error) {
	if !before.settled {
		return false, nil
	}
	status, err := e.status(ctx, root, prefix)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(before.status, status.raw) {
		return false, nil
	}
	var after treeMark
	if err := e.cover(ctx, root, &after, before.paths); err != nil {
		return false, err
	}
	return slices.Equal(before.files, after.files), nil
}
