package worktree

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	moveInventoryEntries = 200_000
	moveInventoryTimeout = 5 * time.Second
)

type IgnoredMoveEntry struct {
	Path  string
	Bytes int64
}

type IgnoredMoveInventory struct {
	Entries            []IgnoredMoveEntry
	Count              int
	Bytes              int64
	BytesPartial       bool
	RegenerablePresent []string
}

type MoveDifferingFile struct {
	Path, Change string
}

type ReleasePreview struct {
	WorktreeID, Path string
	Bytes            int64
	BytesPartial     bool
	DifferingFiles   []MoveDifferingFile
	Ignored          IgnoredMoveInventory
	PreviewDigest    string
}

type MoveReleaseStaleError struct{ Preview ReleasePreview }

func (e *MoveReleaseStaleError) Error() string { return ErrMoveReleasePreviewStale.Error() }
func (e *MoveReleaseStaleError) Unwrap() error { return ErrMoveReleasePreviewStale }

type moveInventoryBudget struct {
	expires   time.Time
	remaining int
}

var errMoveInventoryBound = errors.New("worktree: move inventory reached its bound")

// CountMoveIgnored returns nil for a workspace-root checkout, which is never deleted.
func (s *Service) CountMoveIgnored(
	ctx context.Context, wt Worktree, regenerable []string,
) (*IgnoredMoveInventory, error) {
	if wt.ID == "" {
		return nil, nil
	}
	git, err := s.moveGit(wt.Path)
	if err != nil {
		return nil, err
	}
	inventory, _, err := git.ignoredInventory(ctx, regenerable, moveInventoryEntries)
	return &inventory, err
}

func (g moveGit) ignoredInventory(
	ctx context.Context, regenerable []string, limit int,
) (IgnoredMoveInventory, string, error) {
	ignored, err := g.ignoredPaths(ctx)
	if err != nil {
		return IgnoredMoveInventory{}, "", err
	}
	paths := make([]string, 0, len(ignored))
	seenRegenerable := make(map[string]bool)
	for _, raw := range ignored {
		path := strings.TrimSuffix(raw, "/")
		top, _, _ := strings.Cut(path, "/")
		if slices.Contains(regenerable, top) && (top != path || strings.HasSuffix(raw, "/")) {
			seenRegenerable[top] = true
			continue
		}
		paths = append(paths, path)
	}
	contents := sha256.New()
	budget := moveInventoryBudget{expires: time.Now().Add(moveInventoryTimeout), remaining: limit}
	inventory, err := measureIgnored(ctx, g.path, paths, budget, func(name string, info fs.FileInfo) {
		fmt.Fprintf(contents, "%s\x00%d\x00%d\x00", name, info.Size(), info.ModTime().UnixNano())
	})
	if err != nil {
		return IgnoredMoveInventory{}, "", err
	}
	inventory.RegenerablePresent = slices.Sorted(maps.Keys(seenRegenerable))
	return inventory, hex.EncodeToString(contents.Sum(nil)), nil
}

// ignoredPaths lists the ignored entries as Git reports them: a slash ends the name of a folder
// that Git ignores as a whole.
func (g moveGit) ignoredPaths(ctx context.Context) ([]string, error) {
	output, err := g.run(ctx, "status", "--porcelain=v2", "--ignored", "--untracked-files=normal", "-z", "--no-renames",
		"--ignore-submodules=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	for record := range strings.SplitSeq(output, "\x00") {
		if path, ok := strings.CutPrefix(record, "! "); ok {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

func measureIgnored(
	ctx context.Context, checkout string, paths []string, budget moveInventoryBudget, visit func(string, fs.FileInfo),
) (_ IgnoredMoveInventory, err error) {
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return IgnoredMoveInventory{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	inventory := IgnoredMoveInventory{Entries: []IgnoredMoveEntry{}, RegenerablePresent: []string{}}
	for _, path := range paths {
		if _, err := movePath(path); err != nil {
			return IgnoredMoveInventory{}, err
		}
		size, partial, err := inventoryWalk(ctx, root, path, &budget, visit)
		if err != nil {
			return IgnoredMoveInventory{}, err
		}
		inventory.Entries = append(inventory.Entries, IgnoredMoveEntry{Path: path, Bytes: size})
		inventory.Bytes += size
		inventory.BytesPartial = inventory.BytesPartial || partial
	}
	inventory.Count = len(inventory.Entries)
	return inventory, nil
}

func inventoryWalk(
	ctx context.Context, root *os.Root, path string, budget *moveInventoryBudget, visit func(string, fs.FileInfo),
) (int64, bool, error) {
	if budget.remaining <= 0 || time.Now().After(budget.expires) {
		return 0, true, nil
	}
	local, err := filepath.Localize(path)
	if err != nil {
		return 0, false, err
	}
	info, err := root.Lstat(local)
	if err != nil {
		return 0, false, err
	}
	if !info.IsDir() {
		budget.remaining--
		if visit != nil {
			visit(path, info)
		}
		return info.Size(), false, ctx.Err()
	}
	var size int64
	err = fs.WalkDir(root.FS(), path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if budget.remaining <= 0 || time.Now().After(budget.expires) {
			return errMoveInventoryBound
		}
		budget.remaining--
		if entry.IsDir() && visit == nil {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() {
			size += info.Size()
		}
		if visit != nil {
			visit(name, info)
		}
		return nil
	})
	if errors.Is(err, errMoveInventoryBound) {
		return size, true, nil
	}
	return size, false, err
}

func (s *Service) PreviewRelease(
	ctx context.Context, wt Worktree, expect SnapshotExpectation,
) (ReleasePreview, error) {
	var preview ReleasePreview
	err := s.withRetainedCheckout(ctx, wt, false, func(git moveGit, _ Workspace, item Worktree, _ string) error {
		var err error
		preview, err = git.previewRelease(ctx, item, expect)
		return err
	})
	return preview, err
}

func (g moveGit) previewRelease(
	ctx context.Context, item Worktree, expect SnapshotExpectation,
) (_ ReleasePreview, err error) {
	preview := ReleasePreview{WorktreeID: item.ID, Path: item.Path}
	root, err := os.OpenRoot(item.Path)
	if err != nil {
		return ReleasePreview{}, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	budget := moveInventoryBudget{expires: time.Now().Add(moveInventoryTimeout), remaining: moveInventoryEntries}
	preview.Bytes, preview.BytesPartial, err = inventoryWalk(ctx, root, ".", &budget, nil)
	if err != nil {
		return ReleasePreview{}, err
	}
	err = g.withTemporarySnapshot(ctx, true, func(git moveGit, snapshot moveSnapshot) error {
		headTree, err := git.value(ctx, "rev-parse", "--verify", snapshot.head+"^{tree}")
		if err != nil {
			return err
		}
		preview.DifferingFiles, err = git.moveDifferences(ctx, snapshot, expect)
		if err != nil {
			return err
		}
		ignored, contents, err := git.ignoredInventory(ctx, expect.IgnoredRegenerable, moveInventoryEntries)
		if err != nil {
			return err
		}
		preview.Ignored = ignored
		bound, err := json.Marshal(struct {
			ID, Head, Index, Worktree, Contents string
			Differing                           []MoveDifferingFile
			Ignored                             IgnoredMoveInventory
		}{item.ID, headTree, snapshot.indexTree, snapshot.worktreeTree, contents, preview.DifferingFiles, ignored})
		if err != nil {
			return err
		}
		digest := sha256.Sum256(bound)
		preview.PreviewDigest = hex.EncodeToString(digest[:])
		return nil
	})
	return preview, err
}

func (g moveGit) moveDifferences(
	ctx context.Context, actual moveSnapshot, expect SnapshotExpectation,
) ([]MoveDifferingFile, error) {
	for _, oid := range []string{expect.Head, expect.IndexTree, expect.WorktreeTree} {
		if oid != "" && !moveOID(oid) {
			return nil, errors.New("worktree: invalid release snapshot")
		}
	}
	baseline := actual.expectationAgainst(expect)
	differing := make(map[string]bool)
	for _, pair := range [][2]string{
		{baseline.Head, actual.head},
		{baseline.IndexTree, actual.indexTree},
		{baseline.WorktreeTree, actual.worktreeTree},
	} {
		paths, err := g.changedPaths(ctx, pair[0], pair[1])
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			differing[path] = true
		}
	}
	result := make([]MoveDifferingFile, 0, len(differing))
	for _, path := range slices.Sorted(maps.Keys(differing)) {
		result = append(result, MoveDifferingFile{Path: path, Change: "modified_after_move"})
	}
	return result, nil
}

func (g moveGit) checkReleasePreview(
	ctx context.Context, item Worktree, expect SnapshotExpectation, digest string,
) (ReleasePreview, error) {
	preview, err := g.previewRelease(ctx, item, expect)
	if err != nil {
		return ReleasePreview{}, err
	}
	if digest == "" || digest != preview.PreviewDigest {
		return preview, &MoveReleaseStaleError{Preview: preview}
	}
	if preview.Ignored.BytesPartial {
		return preview, refusal(ErrSafetyCheckFailed, "ignored release inventory is incomplete")
	}
	return preview, nil
}
