package session

import (
	"cmp"
	"context"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

type LinkedWorkProjection struct {
	Items               []LinkedWorkItem
	Summary             LinkedWorkSummary
	Own                 PullRequestState
	DirectOpen, Pending bool
}

type repositoryScope struct{ profile, workspace string }

// linkedWorkReads is one page's batch of storage and cache reads.
type linkedWorkReads struct {
	family    []store.SessionWorkMember
	stored    map[string][]store.SessionWorkLink
	snapshots map[string]string
	pending   map[string]bool
	repos     map[repositoryScope]string
	// unresolved holds the scopes whose origin Git did not tell yet.
	unresolved map[repositoryScope]bool
	defaults   map[BranchKey]bool
	views      map[BranchKey]PullRequestView
	keys       []BranchKey
}

type linkedWorkMode uint8

const (
	directCatalogWork linkedWorkMode = iota
	familyWork
	displayedFamilyWork
)

// SessionLinkedWork projects a bounded catalog page and its scoped descendants
// with batch storage/cache reads. No forge request is made per item.
func (m *Manager) SessionLinkedWork(ctx context.Context, infos []*Info) (map[string]LinkedWorkProjection, error) {
	return m.sessionLinkedWork(ctx, infos, familyWork)
}

func (m *Manager) sessionLinkedWork(
	ctx context.Context,
	infos []*Info,
	mode linkedWorkMode,
) (map[string]LinkedWorkProjection, error) {
	m.mu.RLock()
	links, ok := m.branchSnapshots.(WorkLinkStore)
	branches := m.branchSnapshots
	reader := m.pullRequestReader
	m.mu.RUnlock()
	out := make(map[string]LinkedWorkProjection, len(infos))
	if !ok || reader == nil {
		return out, nil
	}
	ids := make([]string, 0, len(infos))
	roots := make(map[string]*Info, len(infos))
	for _, info := range infos {
		if info != nil {
			ids = append(ids, info.ID)
			roots[info.ID] = info
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	reads, refreshedInline, err := readLinkedWork(ctx, links, branches, reader, infos, ids, roots, mode)
	if err != nil {
		return nil, err
	}
	if mode == displayedFamilyWork && !refreshedInline && len(reads.keys) != 0 {
		requestDisplayedLinkedWork(ctx, reader, reads, roots)
	}
	for _, member := range reads.family {
		root := roots[member.RootID]
		if root == nil || root.WorkspaceID != member.WorkspaceID || root.ProfileID != member.ProfileID {
			continue
		}
		out[root.ID] = reads.projectMember(out[root.ID], root, member)
	}
	for id, projection := range out {
		out[id] = finishLinkedWorkProjection(projection)
	}
	return out, nil
}

func readLinkedWork(
	ctx context.Context,
	links WorkLinkStore,
	branches BranchSnapshotReader,
	reader PullRequestReader,
	infos []*Info,
	ids []string,
	roots map[string]*Info,
	mode linkedWorkMode,
) (linkedWorkReads, bool, error) {
	family, err := links.SessionWorkFamily(ctx, ids, mode != directCatalogWork)
	if err != nil || len(family) == 0 {
		return linkedWorkReads{}, false, err
	}
	all, allHaveBranch := collectWorkFamilyIDs(family)
	stored, err := links.SessionWorkLinks(ctx, all)
	if err != nil {
		return linkedWorkReads{}, false, err
	}
	snapshots, hasAnyBranch, err := readWorkFamilyBranches(ctx, branches, family, all, allHaveBranch)
	if err != nil {
		return linkedWorkReads{}, false, err
	}
	pending, err := links.SessionPendingWork(ctx, ids)
	if err != nil {
		return linkedWorkReads{}, false, err
	}
	reads := linkedWorkReads{
		family: family, stored: stored, snapshots: snapshots, pending: pending,
	}
	if len(stored) == 0 && !hasAnyBranch {
		return reads, false, nil
	}
	return resolveLinkedWorkPullRequests(ctx, reader, infos, roots, reads, mode == displayedFamilyWork)
}

func collectWorkFamilyIDs(family []store.SessionWorkMember) ([]string, bool) {
	all := make([]string, 0, len(family))
	allHaveBranch := true
	for _, member := range family {
		all = append(all, member.ID)
		if !member.HasBranch {
			allHaveBranch = false
		}
	}
	// A descendant can appear under several roots. Each storage row is needed only once.
	slices.Sort(all)
	return slices.Compact(all), allHaveBranch
}

func readWorkFamilyBranches(
	ctx context.Context,
	branches BranchSnapshotReader,
	family []store.SessionWorkMember,
	all []string,
	allHaveBranch bool,
) (map[string]string, bool, error) {
	if allHaveBranch {
		snapshots := make(map[string]string, len(all))
		hasAny := false
		for _, member := range family {
			if member.Branch != "" {
				snapshots[member.ID] = member.Branch
				hasAny = true
			}
		}
		return snapshots, hasAny, nil
	}
	snapshots, err := branches.SessionBranches(ctx, all)
	if err != nil {
		return nil, false, err
	}
	hasAny := slices.ContainsFunc(all, func(id string) bool { return snapshots[id] != "" })
	return snapshots, hasAny, nil
}

func resolveLinkedWorkPullRequests(
	ctx context.Context,
	reader PullRequestReader,
	infos []*Info,
	roots map[string]*Info,
	reads linkedWorkReads,
	refresh bool,
) (linkedWorkReads, bool, error) {
	reads.repos, reads.unresolved = linkedWorkRepositories(ctx, reader, infos)
	keys, explicit := reads.branchKeys()
	if r, ok := reader.(interface {
		DefaultBranches(context.Context, []BranchKey) map[BranchKey]bool
	}); ok {
		reads.defaults = r.DefaultBranches(ctx, keys)
	}
	filtered := make([]BranchKey, 0, len(keys))
	for _, key := range keys {
		if !reads.defaults[key] || explicit[key] {
			filtered = append(filtered, key)
		}
	}
	reads.keys = filtered
	if refresh && len(filtered) != 0 {
		if batchReader, ok := reader.(interface {
			PullRequestsWithRefresh(
				ctx context.Context,
				keys []BranchKey,
				refreshKeys map[BranchKey]bool,
			) map[BranchKey]PullRequestView
		}); ok {
			eligible := eligibleRefreshBranchKeys(reads, roots)
			reads.views = batchReader.PullRequestsWithRefresh(ctx, filtered, eligible)
			return reads, true, nil
		}
	}
	reads.views = reader.PullRequests(ctx, filtered)
	return reads, false, nil
}

func linkedWorkRepositories(
	ctx context.Context,
	reader PullRequestReader,
	infos []*Info,
) (repos map[repositoryScope]string, unresolved map[repositoryScope]bool) {
	repos, unresolved = map[repositoryScope]string{}, map[repositoryScope]bool{}
	r, ok := reader.(pullRequestCatalogReader)
	if !ok {
		return repos, unresolved
	}
	resolved := map[repositoryScope]bool{}
	for _, info := range infos {
		if info == nil {
			continue
		}
		scope := repositoryScope{info.ProfileID, info.WorkspaceID}
		if !resolved[scope] {
			keys, defaults := r.CatalogRepositories(
				ctx,
				store.ReadScope{ProfileID: info.ProfileID},
				[]string{info.WorkspaceID},
			)
			repos[scope] = keys[info.WorkspaceID]
			// The default branches are known for each workspace that still has a root.
			_, rooted := defaults[info.WorkspaceID]
			unresolved[scope] = rooted && repos[scope] == ""
			resolved[scope] = true
		}
	}
	return repos, unresolved
}

func (r linkedWorkReads) repository(member store.SessionWorkMember) string {
	return r.repos[repositoryScope{member.ProfileID, member.WorkspaceID}]
}

func (r linkedWorkReads) repositoryUnresolved(member store.SessionWorkMember) bool {
	return r.unresolved[repositoryScope{member.ProfileID, member.WorkspaceID}]
}

func linkedBranchKey(workspaceID, branch string, prNumber int) BranchKey {
	return BranchKey{WorkspaceID: workspaceID, Branch: branch, OriginOnly: prNumber > 0}
}

// branchKeys lists every branch to read, and which of them a link names explicitly.
func (r linkedWorkReads) branchKeys() ([]BranchKey, map[BranchKey]bool) {
	keys := []BranchKey{}
	seen := map[BranchKey]bool{}
	explicit := map[BranchKey]bool{}
	add := func(key BranchKey) {
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for _, member := range r.family {
		for _, link := range r.stored[member.ID] {
			if !link.Unlinked && link.Repository == r.repository(member) {
				key := linkedBranchKey(member.WorkspaceID, link.Branch, link.PRNumber)
				explicit[key] = true
				add(key)
			}
		}
		if branch := r.snapshots[member.ID]; branch != "" {
			add(BranchKey{WorkspaceID: member.WorkspaceID, Branch: branch})
		}
	}
	return keys, explicit
}

// memberLinks adds the member's own branch when no stored link names it.
func (r linkedWorkReads) memberLinks(member store.SessionWorkMember) ([]store.SessionWorkLink, bool) {
	items := r.stored[member.ID]
	branch := r.snapshots[member.ID]
	found := slices.ContainsFunc(items, func(item store.SessionWorkLink) bool {
		return item.Branch == branch &&
			(item.Repository == r.repository(member) || r.repositoryUnresolved(member))
	})
	key := BranchKey{WorkspaceID: member.WorkspaceID, Branch: branch}
	if branch == "" || found || r.defaults[key] && member.WorktreeID == "" {
		return items, found
	}
	return append(append([]store.SessionWorkLink{}, items...), store.SessionWorkLink{
		Repository:   r.repository(member),
		Branch:       branch,
		WorktreeID:   member.WorktreeID,
		WorktreeName: member.WorktreeName,
		Provenance:   LinkProvenanceCreated,
	}), found
}

// linkView is the PR facts a link may show: none that belong to another PR or repository.
func (r linkedWorkReads) linkView(
	member store.SessionWorkMember,
	link store.SessionWorkLink,
	derivedDefault bool,
) PullRequestView {
	view := r.views[linkedBranchKey(member.WorkspaceID, link.Branch, link.PRNumber)]
	if derivedDefault {
		view = PullRequestView{Lookup: PullRequestLookup{State: LookupOK}}
	}
	origin := cmp.Or(view.CanonicalOrigin, link.Repository)
	if pr := view.PullRequest; link.PRNumber > 0 && pr != nil &&
		(pr.Number != link.PRNumber || ValidateWorkPR(origin, link.PRNumber, pr.URL) != nil) {
		view = PullRequestView{
			Lookup: PullRequestLookup{State: LookupError, Cause: "pr_identity_changed", Stale: true},
		}
	}
	if link.Repository != r.repository(member) {
		lookup := PullRequestLookup{State: LookupError, Cause: "repository_changed", Stale: true}
		if r.repositoryUnresolved(member) {
			lookup = PullRequestLookup{State: LookupPending, Stale: true}
		}
		view = PullRequestView{Lookup: lookup}
	}
	return view
}

func (r linkedWorkReads) projectMember(
	projection LinkedWorkProjection,
	root *Info,
	member store.SessionWorkMember,
) LinkedWorkProjection {
	direct := member.ID == root.ID
	currentWorktreeID := member.WorktreeID
	if currentWorktreeID == "" && direct {
		currentWorktreeID = root.WorktreeID
	}
	branch := r.snapshots[member.ID]
	ownKey := BranchKey{WorkspaceID: member.WorkspaceID, Branch: branch}
	items, found := r.memberLinks(member)
	projection.Pending = r.pending[root.ID]
	if direct && !r.defaults[ownKey] {
		if pr := r.views[ownKey].PullRequest; pr != nil {
			projection.Own = pr.State
		}
	}
	for _, link := range items {
		if link.Unlinked {
			continue
		}
		view := r.linkView(member, link, !found && link.Branch == branch && r.defaults[ownKey])
		if !direct && view.PullRequest == nil && link.PRNumber == 0 {
			continue
		}
		item := LinkedWorkItem{
			Repository:      link.Repository,
			Branch:          link.Branch,
			PRNumber:        link.PRNumber,
			WorktreeID:      link.WorktreeID,
			WorktreeName:    link.WorktreeName,
			WorktreeRemoved: link.WorktreeRemoved,
			Provenance:      link.Provenance,
			RunsHere:        direct && currentWorktreeID != "" && currentWorktreeID == link.WorktreeID,
			PullRequestView: view,
		}
		if !direct {
			item.SourceSessionID = member.ID
			item.SourceSessionTitle = member.Name
		}
		if direct && view.PullRequest != nil && view.PullRequest.State == PullRequestOpen {
			projection.DirectOpen = true
		}
		projection.Items = append(projection.Items, item)
	}
	return projection
}

func compareLinkedWorkOwner(a, b LinkedWorkItem) int {
	if (a.SourceSessionID == "") == (b.SourceSessionID == "") {
		return 0
	}
	if a.SourceSessionID == "" {
		return -1
	}
	return 1
}

type linkedWorkDedupKey struct {
	repo   string
	branch string
	pr     int
}

// uniqueLinkedWork keeps the first item for each PR, or for each branch without one.
func uniqueLinkedWork(items []LinkedWorkItem) []LinkedWorkItem {
	if len(items) <= 1 {
		return items
	}
	unique := make([]LinkedWorkItem, 0, len(items))
	seen := make(map[linkedWorkDedupKey]struct{}, len(items))
	for _, item := range items {
		key := linkedWorkDedupKey{repo: item.Repository, branch: item.Branch}
		if item.PullRequest != nil {
			key = linkedWorkDedupKey{repo: item.Repository, pr: item.PullRequest.Number}
		} else if item.PRNumber > 0 {
			key = linkedWorkDedupKey{repo: item.Repository, pr: item.PRNumber}
		}
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			unique = append(unique, item)
		}
	}
	return unique
}

func finishLinkedWorkProjection(p LinkedWorkProjection) LinkedWorkProjection {
	if len(p.Items) > 1 {
		slices.SortStableFunc(p.Items, func(a, b LinkedWorkItem) int {
			if owner := compareLinkedWorkOwner(a, b); owner != 0 {
				return owner
			}
			return cmp.Compare(a.Branch, b.Branch)
		})
		p.Items = uniqueLinkedWork(p.Items)
		if len(p.Items) > 1 {
			slices.SortStableFunc(p.Items, func(a, b LinkedWorkItem) int {
				if rank := cmp.Compare(linkedWorkUrgency(a), linkedWorkUrgency(b)); rank != 0 {
					return rank
				}
				if a.RunsHere != b.RunsHere {
					if a.RunsHere {
						return -1
					}
					return 1
				}
				return compareLinkedWorkOwner(a, b)
			})
		}
	}
	unique := p.Items
	p.Summary.Total = len(unique)
	for _, item := range unique {
		if item.PullRequest != nil || item.PRNumber > 0 {
			p.Summary.PullRequests++
		}
		if linkedWorkUrgency(item) == 0 {
			p.Summary.NeedsYou++
		}
	}
	if len(unique) > 0 {
		lead := unique[0]
		p.Summary.Lead = &lead
	}
	return p
}

func linkedWorkUrgency(item LinkedWorkItem) int {
	pr := item.PullRequest
	if pr != nil && (pr.State == PullRequestMerged || pr.State == PullRequestClosed) {
		return 4
	}
	if item.Lookup.State != LookupOK || item.Lookup.Stale {
		return 3
	}
	if pr != nil && pr.State == PullRequestOpen {
		if pr.Checks.State == ChecksFailing || pr.ReviewDecision == ReviewChangesRequested ||
			pr.Mergeable == MergeableConflicting {
			return 0
		}
		if pr.ReadyToMerge && pr.Draft != nil && !*pr.Draft {
			return 1
		}
	}
	return 2
}
