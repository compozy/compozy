package worktree

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	donorCommitLimit           = 8
	donorSelectionTimeout      = 5 * time.Second
	donorUnavailable           = "donor_unavailable"
	donorNearest               = "nearest"
	cloneUnsupportedPlatform   = "unsupported_platform"
	cloneUnsupportedFilesystem = "unsupported_filesystem"
)

// A nonempty Reason selects plain Git. Only a nearest donor has a ranked Target and Changed count.
type cloneChoice struct {
	Donor, Source, Target string
	Changed               int
	Modes                 cloneModes
	Reason                string
}

type donorEntry struct {
	path     string
	position int
}

type donorGroup struct {
	Commit  string
	Entries []donorEntry
	Changed int
}

type donorSearch struct {
	service         *Service
	item            *Worktree
	root, commonDir string
	excludedDevices map[uint64]bool
	lastFailure     string
}

// chooseClone returns an error only when the creation context ends.
func (s *Service) chooseClone(
	ctx context.Context, workspace Workspace, commonDir string, item Worktree, donor string,
) (cloneChoice, error) {
	selection, cancel := context.WithTimeout(ctx, donorSelectionTimeout)
	defer cancel()
	search := donorSearch{
		service: s, item: &item, root: workspace.Root, commonDir: commonDir,
		excludedDevices: make(map[uint64]bool), lastFailure: donorUnavailable,
	}
	settings, _ := s.worktreeSettings(workspace)
	choice := search.selectDonor(selection, settings.CloneChildCheckouts, donor)
	if err := ctx.Err(); err != nil {
		return cloneChoice{}, err
	}
	deadline, _ := selection.Deadline()
	if selection.Err() != nil || time.Until(deadline) <= 0 {
		return cloneChoice{Reason: donorUnavailable}, nil
	}
	return choice, nil
}

func (d *donorSearch) selectDonor(ctx context.Context, enabled bool, donor string) cloneChoice {
	if !enabled {
		return cloneChoice{Reason: "disabled"}
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return cloneChoice{Reason: cloneUnsupportedPlatform}
	}
	if reason := d.service.cloneRepositoryReason(ctx, d.root); reason != "" {
		return cloneChoice{Reason: reason}
	}
	if donor == "" {
		return d.nearest(ctx)
	}
	choice := d.try(ctx, donor)
	if choice.Reason == "" {
		choice.Source = "caller"
	}
	return choice
}

func (d *donorSearch) nearest(ctx context.Context) cloneChoice {
	unavailable := cloneChoice{Reason: donorUnavailable}
	out, _, err := d.service.checkoutCommand(ctx, d.root, false,
		cloneRevParseCommand, "--verify", "refs/heads/"+d.item.Branch+"^{commit}")
	target := strings.TrimSpace(string(out))
	if err != nil || ctx.Err() != nil || !validDonorCommit(target) {
		return unavailable
	}
	list, err := d.service.streamWorktreeList(ctx, d.root, d.commonDir)
	if err != nil || ctx.Err() != nil {
		return unavailable
	}
	groups := groupDonors(list, d.item.Path)
	exact := slices.IndexFunc(groups, func(group donorGroup) bool { return group.Commit == target })
	if exact >= 0 {
		choice := d.firstUsable(ctx, target, groups[exact:exact+1])
		if choice.Reason == "" || ctx.Err() != nil {
			return choice
		}
		groups = slices.Delete(groups, exact, exact+1)
	}
	if len(groups) == 0 {
		return cloneChoice{Reason: d.lastFailure}
	}
	ranked, distant, ok := d.rank(ctx, target, groups)
	if !ok {
		return unavailable
	}
	if choice := d.firstUsable(ctx, target, ranked); choice.Reason == "" {
		return choice
	}
	if distant {
		return cloneChoice{Reason: "donor_distant"}
	}
	return cloneChoice{Reason: d.lastFailure}
}

func validDonorCommit(id string) bool {
	return len(id) == 40 && moveOID(id) && strings.Trim(id, "0") != ""
}

func groupDonors(list []GitWorktree, destination string) []donorGroup {
	var groups []donorGroup
	byCommit := make(map[string]int)
	for i, entry := range list {
		if entry.Bare || entry.Prunable || (entry.Locked && entry.LockReason == gitAddLockReason) ||
			!validDonorCommit(entry.HeadSHA) || filepath.Clean(entry.Path) == destination {
			continue
		}
		index, found := byCommit[entry.HeadSHA]
		if !found {
			index = len(groups)
			byCommit[entry.HeadSHA] = index
			groups = append(groups, donorGroup{Commit: entry.HeadSHA})
		}
		groups[index].Entries = append(groups[index].Entries, donorEntry{path: entry.Path, position: i})
	}
	return groups
}

type rankedDonor struct {
	donorEntry
	changed int
}

func (d *donorSearch) rank(
	ctx context.Context, target string, groups []donorGroup,
) ([]donorGroup, bool, bool) {
	args := []string{
		"rev-list", "--no-walk=unsorted", "--ignore-missing", "--no-commit-header", "--format=%H %ct", target,
	}
	for _, group := range groups {
		args = append(args, group.Commit)
	}
	dates, _, err := d.service.checkoutCommand(ctx, d.root, true, args...)
	if err != nil || ctx.Err() != nil {
		return nil, false, false
	}
	groups, ok := closestDonorDates(dates, target, groups)
	if !ok || len(groups) == 0 {
		return nil, false, ok
	}
	files, ok := d.countPaths(ctx, "ls-tree", "-r", "--name-only", "-z", target)
	if !ok {
		return nil, false, false
	}
	var ranked []donorGroup
	distant := false
	for _, group := range groups {
		group.Changed, ok = d.countPaths(ctx, "diff-tree", "-r", "--no-renames", "--name-only",
			"--no-commit-id", "-z", target, group.Commit)
		if !ok {
			return nil, false, false
		}
		if group.Changed > files/2 {
			distant = true
			continue
		}
		ranked = append(ranked, group)
	}
	return ranked, distant, true
}

// Equal distances can interleave checkouts of different commits.
func (d *donorSearch) firstUsable(ctx context.Context, target string, groups []donorGroup) cloneChoice {
	var candidates []rankedDonor
	for _, group := range groups {
		for _, entry := range group.Entries {
			candidates = append(candidates, rankedDonor{donorEntry: entry, changed: group.Changed})
		}
	}
	slices.SortFunc(candidates, func(a, b rankedDonor) int {
		return cmp.Or(cmp.Compare(a.changed, b.changed), cmp.Compare(a.position, b.position))
	})
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		if choice := d.try(ctx, candidate.path); choice.Reason == "" {
			choice.Source, choice.Target, choice.Changed = donorNearest, target, candidate.changed
			return choice
		}
	}
	return cloneChoice{Reason: d.lastFailure}
}

func closestDonorDates(raw []byte, target string, groups []donorGroup) ([]donorGroup, bool) {
	dates := make(map[string]int64)
	for line := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\n"), "\n") {
		commit, seconds, found := strings.Cut(line, " ")
		date, err := strconv.ParseInt(seconds, 10, 64)
		if !found || !validDonorCommit(commit) || err != nil || date < 0 {
			return nil, false
		}
		dates[commit] = date
	}
	base, found := dates[target]
	if !found {
		return nil, false
	}
	groups = slices.DeleteFunc(groups, func(group donorGroup) bool {
		_, ok := dates[group.Commit]
		return !ok
	})
	gap := func(id string) int64 {
		return max(dates[id], base) - min(dates[id], base)
	}
	slices.SortStableFunc(groups, func(a, b donorGroup) int {
		return cmp.Compare(gap(a.Commit), gap(b.Commit))
	})
	return groups[:min(len(groups), donorCommitLimit)], true
}

func (d *donorSearch) countPaths(ctx context.Context, args ...string) (int, bool) {
	out, _, err := d.service.checkoutCommand(ctx, d.root, true, args...)
	if err != nil || ctx.Err() != nil {
		return 0, false
	}
	if len(out) == 0 {
		return 0, args[0] == "diff-tree"
	}
	if out[len(out)-1] != 0 || out[0] == 0 || bytes.Contains(out, []byte{0, 0}) {
		return 0, false
	}
	return bytes.Count(out, []byte{0}), true
}

func probeSource(root string) (string, os.FileInfo, error) {
	source := filepath.Join(root, ".git")
	info, err := os.Stat(source)
	if err == nil && info.IsDir() {
		source = filepath.Join(source, removalHeadRef)
		info, err = os.Stat(source)
	}
	return source, info, err
}

func (d *donorSearch) excluded(donor string) bool {
	if len(d.excludedDevices) == 0 {
		return false
	}
	_, info, err := probeSource(donor)
	if err != nil {
		return false
	}
	id, known := cloneIdentity(info)
	return known && d.excludedDevices[id.dev]
}

func (d *donorSearch) try(ctx context.Context, donor string) cloneChoice {
	failed := cloneChoice{Reason: d.lastFailure}
	if ctx.Err() != nil {
		return failed
	}
	info, err := os.Stat(donor)
	if err != nil || !info.IsDir() || d.excluded(donor) {
		return failed
	}
	root, ok := d.service.cloneDonorRoot(ctx, d.commonDir, donor)
	if !ok || ctx.Err() != nil {
		return failed
	}
	source, info, err := probeSource(root)
	if err != nil {
		d.lastFailure = cloneUnsupportedFilesystem
		return cloneChoice{Reason: d.lastFailure}
	}
	identity, known := cloneIdentity(info)
	if known && d.excludedDevices[identity.dev] {
		return failed
	}
	modes, err := d.probeClone(source, identity.dev, known)
	if err == nil && ctx.Err() == nil {
		return cloneChoice{Donor: root, Modes: modes}
	}
	d.lastFailure = cloneUnsupportedFilesystem
	if errors.Is(err, errCloneUnsupported) {
		d.lastFailure = cloneUnsupportedPlatform
	}
	return cloneChoice{Reason: d.lastFailure}
}
