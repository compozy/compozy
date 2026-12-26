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
	ctx context.Context, checkoutRoot, baselineTreeOID string,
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
	current, err := s.snapshot(ctx, root, opts)
	if err != nil {
		return plan, err
	}
	if current.UnavailableReason != "" {
		return plan, fmt.Errorf("checkpoint unavailable: %s", current.UnavailableReason)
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
	excluded := make(map[string]bool)
	for _, p := range append(slices.Clone(current.SkippedPaths), baselineSkippedPaths...) {
		excluded[strings.TrimSuffix(p, "/")] = true
	}
	names := make([]string, 0, len(diff.Files))
	for _, file := range diff.Files {
		if !collides(file.Path, excluded) {
			names = append(names, file.Path)
		}
	}
	baselineIgnored, err := s.shadow(root).baselineIgnored(ctx, baselineIgnoreRules, names)
	if err != nil {
		return plan, err
	}
	liveIgnored, err := (gitRepo{dir: root}).ignored(ctx, names)
	if err != nil {
		return plan, err
	}
	for _, file := range diff.Files {
		if collides(file.Path, excluded) || baselineIgnored[file.Path] || liveIgnored[file.Path] {
			if plan.SkippedConflict == "" {
				plan.SkippedConflict = file.Path
			}
			continue
		}
		plan.Diff.add(file)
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

func collides(name string, excluded map[string]bool) bool {
	for candidate := name; candidate != "."; candidate = path.Dir(candidate) {
		if excluded[candidate] {
			return true
		}
	}
	for candidate := range excluded {
		if strings.HasPrefix(candidate, name+"/") {
			return true
		}
	}
	return false
}
