package session

import (
	"context"
	"maps"
)

// SessionDisplayedLinkedWork refreshes the facts that contribute to an authorized visible page.
func (m *Manager) SessionDisplayedLinkedWork(
	ctx context.Context,
	infos []*Info,
) (map[string]LinkedWorkProjection, error) {
	return m.sessionLinkedWork(ctx, infos, displayedFamilyWork)
}

// SessionDisplayedPullRequestsAndLinkedWork computes both pull-request and linked-work
// projections for a displayed page in a single batched pass instead of reading branches,
// defaults, and PR caches twice.
func (m *Manager) SessionDisplayedPullRequestsAndLinkedWork(
	ctx context.Context,
	infos []*Info,
) (map[string]PullRequestProjection, map[string]LinkedWorkProjection, error) {
	m.mu.RLock()
	links, hasLinks := m.branchSnapshots.(WorkLinkStore)
	branches := m.branchSnapshots
	reader := m.pullRequestReader
	m.mu.RUnlock()
	if !hasLinks || reader == nil {
		prs, err := m.SessionPullRequests(ctx, infos)
		if err != nil {
			return nil, nil, err
		}
		return prs, make(map[string]LinkedWorkProjection, len(infos)), nil
	}
	ids := make([]string, 0, len(infos))
	roots := make(map[string]*Info, len(infos))
	for _, info := range infos {
		if info != nil {
			ids = append(ids, info.ID)
			roots[info.ID] = info
		}
	}
	prOut := make(map[string]PullRequestProjection, len(ids))
	linkedOut := make(map[string]LinkedWorkProjection, len(ids))
	if len(ids) == 0 {
		return prOut, linkedOut, nil
	}
	reads, refreshedInline, err := readLinkedWork(ctx, links, branches, reader, infos, ids, roots, displayedFamilyWork)
	if err != nil {
		return nil, nil, err
	}
	if !refreshedInline && len(reads.keys) != 0 {
		requestDisplayedLinkedWork(ctx, reader, reads, roots)
	}
	rootSeen := make(map[string]bool, len(ids))
	for _, member := range reads.family {
		root := roots[member.RootID]
		if root == nil || root.WorkspaceID != member.WorkspaceID || root.ProfileID != member.ProfileID {
			continue
		}
		if member.ID == root.ID {
			rootSeen[root.ID] = true
		}
		linkedOut[root.ID] = reads.projectMember(linkedOut[root.ID], root, member)
	}
	for id, projection := range linkedOut {
		linkedOut[id] = finishLinkedWorkProjection(projection)
	}
	prOut, missing := projectDisplayedPullRequests(infos, rootSeen, reads)
	if len(missing) > 0 {
		fallback, err := m.SessionPullRequests(ctx, missing)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(prOut, fallback)
	}
	return prOut, linkedOut, nil
}

func projectDisplayedPullRequests(
	infos []*Info,
	rootSeen map[string]bool,
	reads linkedWorkReads,
) (map[string]PullRequestProjection, []*Info) {
	prOut := make(map[string]PullRequestProjection, len(infos))
	var missing []*Info
	for _, info := range infos {
		if info == nil {
			continue
		}
		if !rootSeen[info.ID] {
			missing = append(missing, info)
			continue
		}
		branch := reads.snapshots[info.ID]
		if branch == "" {
			continue
		}
		key := BranchKey{WorkspaceID: info.WorkspaceID, Branch: branch}
		if !reads.defaults[key] {
			prOut[info.ID] = PullRequestProjection{
				Branch:          branch,
				PullRequestView: reads.views[key],
			}
		}
	}
	return prOut, missing
}

func eligibleRefreshBranchKeys(
	reads linkedWorkReads,
	roots map[string]*Info,
) map[BranchKey]bool {
	eligible := make(map[BranchKey]bool)
	for _, member := range reads.family {
		root := roots[member.RootID]
		if root == nil || root.WorkspaceID != member.WorkspaceID || root.ProfileID != member.ProfileID {
			continue
		}
		if branch := reads.snapshots[member.ID]; branch != "" {
			eligible[BranchKey{WorkspaceID: member.WorkspaceID, Branch: branch}] = true
		}
		for _, link := range reads.stored[member.ID] {
			if !link.Unlinked && !link.WorktreeRemoved && link.Repository == reads.repository(member) {
				eligible[linkedBranchKey(member.WorkspaceID, link.Branch, link.PRNumber)] = true
			}
		}
	}
	return eligible
}

func requestDisplayedLinkedWork(
	ctx context.Context,
	reader PullRequestReader,
	reads linkedWorkReads,
	roots map[string]*Info,
) {
	requester, ok := reader.(interface {
		RequestPullRequests(context.Context, []BranchKey)
	})
	if !ok {
		return
	}
	eligible := eligibleRefreshBranchKeys(reads, roots)
	keys := make([]BranchKey, 0, len(reads.keys))
	for _, key := range reads.keys {
		if eligible[key] {
			keys = append(keys, key)
		}
	}
	requester.RequestPullRequests(ctx, keys)
}
