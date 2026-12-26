package sessioncheckpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

func (s *Store) DiffTrees(ctx context.Context, checkoutRoot, fromTreeOID, toTreeOID string) (DiffStats, error) {
	if !validOID(fromTreeOID) || !validOID(toTreeOID) {
		return DiffStats{}, errors.New("invalid checkpoint tree ID")
	}
	shadow := s.shadow(checkoutRoot)
	args := []string{
		"diff-tree",
		"--no-commit-id",
		"--no-renames",
		"--no-ext-diff",
		"--no-textconv",
		"--no-abbrev",
		"-r",
		"-z",
	}
	raw, err := shadow.run(ctx, append(args, "--raw", fromTreeOID, toTreeOID, "--")...)
	if err != nil {
		return DiffStats{}, err
	}
	numbers, err := shadow.run(ctx, append(args, "--numstat", fromTreeOID, toTreeOID, "--")...)
	if err != nil {
		return DiffStats{}, err
	}
	stats, err := parseChanges(raw, numbers, fromTreeOID)
	if err != nil {
		return DiffStats{}, err
	}
	return stats, nil
}

func parseChanges(raw, numbers []byte, from string) (DiffStats, error) {
	var diff DiffStats
	numstat := make(map[string][2]int)
	for record := range strings.SplitSeq(string(numbers), "\x00") {
		if record == "" {
			continue
		}
		parts := strings.SplitN(record, "\t", 3)
		if len(parts) != 3 {
			return diff, errors.New("invalid checkpoint line counts")
		}
		counts := [2]int{}
		for i := range counts {
			if parts[i] != "-" {
				n, err := strconv.Atoi(parts[i])
				if err != nil {
					return diff, err
				}
				counts[i] = n
			}
		}
		numstat[parts[2]] = counts
	}
	for data := string(raw); data != ""; {
		meta, rest, ok := strings.Cut(data, "\x00")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 5 || !strings.HasPrefix(fields[0], ":") {
			return diff, errors.New("invalid checkpoint change record")
		}
		name, tail, ok := strings.Cut(rest, "\x00")
		if !ok {
			return diff, errors.New("incomplete checkpoint change record")
		}
		data = tail
		if _, err := localPath(name); err != nil {
			return diff, err
		}
		counts, ok := numstat[name]
		if !ok {
			return diff, errors.New("missing checkpoint line counts")
		}
		change := FileChange{
			Path:        name,
			Mode:        fields[1],
			Insertions:  counts[0],
			Deletions:   counts[1],
			currentTree: from,
			targetOID:   fields[3],
		}
		switch fields[4] {
		case "M", "T":
			change.Action = FileActionModified
		case "A":
			change.Action = FileActionCreated
		case "D":
			change.Action = FileActionDeleted
			change.Mode = strings.TrimPrefix(fields[0], ":")
		default:
			return diff, errors.New("invalid checkpoint action")
		}
		diff.add(change)
	}
	slices.SortFunc(diff.Files, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	return diff, nil
}

func (d *DiffStats) add(file FileChange) {
	d.Files = append(d.Files, file)
	d.FilesChanged++
	d.Insertions += file.Insertions
	d.Deletions += file.Deletions
}

func (s *Store) DiffWorkingTreeToBaseline(
	ctx context.Context, checkoutRoot, baselineTreeOID, baselineHead string,
	baselineSkippedPaths, baselineIgnoreRules []string, opts CaptureOptions,
) (RestorePlan, error) {
	var plan RestorePlan
	ctx, cancel := captureContext(ctx, opts)
	defer cancel()
	root, err := fileutil.CanonicalExistingDirectoryExact(checkoutRoot)
	if err != nil {
		return plan, err
	}
	if root != checkoutRoot {
		return plan, ErrSkippedPathConflict
	}
	opts.protected = make(map[string]bool, len(baselineSkippedPaths))
	for _, name := range baselineSkippedPaths {
		opts.protected[strings.TrimSuffix(name, "/")] = true
	}
	current, err := s.snapshot(ctx, root, opts)
	if err != nil {
		return plan, err
	}
	if current.UnavailableReason != "" {
		return plan, fmt.Errorf("checkpoint unavailable: %s", current.UnavailableReason)
	}
	conflict, err := (gitRepo{dir: root}).committedConflict(ctx, baselineHead, current.HeadSHA, opts.protected)
	if err != nil || conflict != "" {
		return RestorePlan{SkippedConflict: conflict}, err
	}
	diff, err := s.DiffTrees(ctx, root, current.TreeOID, baselineTreeOID)
	if err != nil {
		return plan, err
	}
	plan = RestorePlan{CheckoutRoot: root, CurrentHeadSHA: current.HeadSHA, CurrentTreeOID: current.TreeOID,
		BaselineTreeOID: baselineTreeOID, SkippedPaths: current.SkippedPaths}
	if conflict := directoryConflict(diff.Files); conflict != "" {
		plan.SkippedConflict = conflict
		return plan, nil
	}
	files, err := current.verifyOmittedLFS(ctx, diff.Files)
	if err != nil {
		return plan, err
	}
	if err := s.filterRestoreFiles(ctx, &plan, files, opts.protected, baselineIgnoreRules); err != nil {
		return plan, err
	}
	payload, err := json.Marshal(struct {
		Plan        RestorePlan
		IgnoreRules []string
	}{plan, current.BaselineIgnoreRules})
	if err != nil {
		return plan, err
	}
	plan.Digest = "sha256:" + checksum(string(payload))
	return plan, nil
}

// A saved file absent only because of the live LFS budget appears as a creation.
// Compare its raw bytes and mode against the saved blob before omitting that change.
// Files excluded by both snapshots never require this read.
func (current CaptureResult) verifyOmittedLFS(ctx context.Context, files []FileChange) ([]FileChange, error) {
	if len(current.omittedLFS) == 0 {
		return files, nil
	}
	check := RestorePlan{CheckoutRoot: current.CheckoutRoot}
	remaining := files[:0]
	for _, file := range files {
		if file.Action == FileActionCreated && current.omittedLFS[file.Path] {
			check.Diff.Files = append(check.Diff.Files, file)
			continue
		}
		remaining = append(remaining, file)
	}
	if len(check.Diff.Files) != 0 {
		if err := check.VerifyRestoredPaths(ctx); err != nil {
			if errors.Is(err, ErrPreimageChanged) {
				return nil, ErrSkippedPathConflict
			}
			return nil, err
		}
	}
	return remaining, nil
}

// Git status cannot report protected paths that changed in a new commit.
func (g gitRepo) committedConflict(
	ctx context.Context, baselineHead, currentHead string, protected map[string]bool,
) (string, error) {
	if len(protected) == 0 || baselineHead == "" || baselineHead == currentHead {
		return "", nil
	}
	if !validOID(baselineHead) || !validOID(currentHead) {
		return "", ErrSkippedPathConflict
	}
	paths, err := g.run(
		ctx,
		"diff-tree",
		"-r",
		"--relative",
		"--ignore-submodules=all",
		"--no-renames",
		"--no-ext-diff",
		"--no-textconv",
		"--name-only",
		"--no-commit-id",
		"-z",
		baselineHead,
		currentHead,
		"--",
		".",
	)
	if err != nil {
		return "", err
	}
	for name := range strings.SplitSeq(string(paths), "\x00") {
		if protected[name] {
			return name, nil
		}
	}
	return "", nil
}

// Only files that pass both snapshots' exclusions and ignore rules can enter the restore plan.
func (s *Store) filterRestoreFiles(
	ctx context.Context, plan *RestorePlan, files []FileChange, excluded map[string]bool, baselineIgnoreRules []string,
) error {
	for _, p := range plan.SkippedPaths {
		excluded[strings.TrimSuffix(p, "/")] = true
	}
	parents := excludedParents(excluded)
	names := make([]string, 0, len(files))
	for _, file := range files {
		if !collides(file.Path, excluded, parents) {
			names = append(names, file.Path)
		}
	}
	baselineIgnored, err := s.shadow(plan.CheckoutRoot).baselineIgnored(ctx, baselineIgnoreRules, names)
	if err != nil {
		return err
	}
	liveIgnored, err := (gitRepo{dir: plan.CheckoutRoot}).ignored(ctx, names)
	if err != nil {
		return err
	}
	for _, file := range files {
		if collides(file.Path, excluded, parents) || baselineIgnored[file.Path] || liveIgnored[file.Path] {
			if plan.SkippedConflict == "" {
				plan.SkippedConflict = file.Path
			}
			continue
		}
		plan.Diff.add(file)
	}
	return nil
}

// A file and its descendants cannot both pass the restore preconditions.
func directoryConflict(files []FileChange) string {
	paths := make(map[string]bool, len(files))
	for _, file := range files {
		paths[file.Path] = true
	}
	for _, file := range files {
		for parent := path.Dir(file.Path); parent != "."; parent = path.Dir(parent) {
			if paths[parent] {
				return parent
			}
		}
	}
	return ""
}

// DiffTurn counts only changes covered by both snapshots. An excluded file
// that first appears in the after tree is not a new file.
func (s *Store) DiffTurn(
	ctx context.Context,
	baselineTree, skippedJSON string,
	after CaptureResult,
) (DiffStats, error) {
	diff, err := s.DiffTrees(ctx, after.CheckoutRoot, baselineTree, after.TreeOID)
	if err != nil || len(diff.Files) == 0 {
		return diff, err
	}
	before, err := s.ReadSkippedPaths(ctx, after.CheckoutRoot, skippedJSON)
	if err != nil {
		return DiffStats{}, err
	}
	if len(before) == 0 && len(after.SkippedPaths) == 0 {
		return diff, nil
	}
	excluded := make(map[string]bool, len(before)+len(after.SkippedPaths))
	for _, paths := range [][]string{before, after.SkippedPaths} {
		for _, name := range paths {
			excluded[strings.TrimSuffix(name, "/")] = true
		}
	}
	parents := excludedParents(excluded)
	var covered DiffStats
	for _, file := range diff.Files {
		if !collides(file.Path, excluded, parents) {
			covered.add(file)
		}
	}
	return covered, nil
}

// A large protected set must not require a linear scan for every file in the diff.
func excludedParents(excluded map[string]bool) map[string]bool {
	parents := make(map[string]bool)
	for name := range excluded {
		for dir := path.Dir(name); dir != "." && !parents[dir]; dir = path.Dir(dir) {
			parents[dir] = true
		}
	}
	return parents
}

func collides(name string, excluded, parents map[string]bool) bool {
	for candidate := name; candidate != "."; candidate = path.Dir(candidate) {
		if excluded[candidate] {
			return true
		}
	}
	return parents[name]
}
