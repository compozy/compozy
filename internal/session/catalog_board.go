package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (m *Manager) catalogRepositories(
	ctx context.Context, query ListQuery,
) (map[string]string, map[string][]string) {
	m.mu.RLock()
	reader, ok := m.pullRequestReader.(pullRequestCatalogReader)
	m.mu.RUnlock()
	if !ok {
		return nil, nil
	}
	return reader.CatalogRepositories(ctx, query.ReadScope, catalogWorkspaceIDs(query))
}

func (m *Manager) activeBoardSessionCatalogRows(
	ctx context.Context,
	query ListQuery,
) (map[string]*Info, []string, []store.SessionInfo, error) {
	infos, excludedIDs := m.activeCatalogSnapshots(ctx, query)
	return m.projectActiveCatalogRows(ctx, query, infos, excludedIDs, nil)
}

func (m *Manager) projectActiveCatalogRows(
	ctx context.Context,
	query ListQuery,
	infos []*Info,
	excludedIDs []string,
	decorate func(*Info) bool,
) (map[string]*Info, []string, []store.SessionInfo, error) {
	if err := m.overlaySessionAnnotations(ctx, infos); err != nil {
		return nil, nil, nil, err
	}
	if err := m.overlayPinnedAt(ctx, infos); err != nil {
		return nil, nil, nil, err
	}
	if query.Pinned == PinnedExclude || query.Pinned == PinnedOnly {
		if err := m.overlayPinScopes(ctx, infos); err != nil {
			return nil, nil, nil, err
		}
	}
	visible := make([]*Info, 0, len(infos))
	for _, info := range infos {
		overlayCatalogInstance(info, query.InstanceSignals)
		if catalogRelationVisible(info, &query) && (decorate == nil || info.Annotation != nil || decorate(info)) {
			visible = append(visible, info)
		}
	}
	linked, err := m.SessionLinkedWork(ctx, visible)
	if err != nil {
		return nil, nil, nil, err
	}
	m.mu.RLock()
	_, hasLinks := m.branchSnapshots.(WorkLinkStore)
	m.mu.RUnlock()
	var views map[string]PullRequestProjection
	if !hasLinks {
		views, err = m.SessionPullRequests(ctx, visible)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("session: active catalog pull requests: %w", err)
		}
	}
	for _, info := range visible {
		info.linkedWork = linked[info.ID].Items
		state := linked[info.ID].Own
		if pr := views[info.ID].PullRequest; pr != nil {
			state = pr.State
		}
		if info.CatalogInstance != nil {
			continue
		}
		info.BoardColumn = BoardColumnWithLinkedWork(
			BadgeForInfo(info),
			state,
			linked[info.ID].DirectOpen,
			linked[info.ID].Pending,
		)
	}
	active, ids, matches := m.activeSessionCatalogRowsFromInfos(query, infos, excludedIDs)
	matches, err = m.dropAutomationRunMatches(ctx, query, matches)
	if err != nil {
		return nil, nil, nil, err
	}
	matches, err = m.filterInstanceThreadMatches(ctx, query, matches)
	if err != nil {
		return nil, nil, nil, err
	}
	return active, ids, matches, nil
}

// dropAutomationRunMatches applies the durable ExcludeAutomation rule to live
// rows, which the page overlays instead of reading from the catalog.
func (m *Manager) dropAutomationRunMatches(
	ctx context.Context,
	query ListQuery,
	matches []store.SessionInfo,
) ([]store.SessionInfo, error) {
	if !query.ExcludeAutomation || len(matches) == 0 {
		return matches, nil
	}
	candidates := make([]store.SessionAutomationRunCandidate, 0, len(matches))
	for index := range matches {
		if candidate, ok := automationRunCandidate(&matches[index]); ok {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return matches, nil
	}
	reader, ok := m.sessionCatalog.(store.SessionAutomationRunReader)
	if !ok || reader == nil {
		return nil, errors.New("session: automation run catalog is required")
	}
	hidden, err := reader.AutomationRunSessionIDs(ctx, candidates)
	if err != nil {
		return nil, fmt.Errorf("session: read automation run sessions: %w", err)
	}
	if len(hidden) == 0 {
		return matches, nil
	}
	return slices.DeleteFunc(matches, func(info store.SessionInfo) bool {
		return slices.Contains(hidden, info.ID)
	}), nil
}

// automationRunCandidate names an automation-initiated hierarchy member and
// its family root. A fork or continuation names its source only as provenance,
// so it is a new top-level session the rule never hides.
func automationRunCandidate(info *store.SessionInfo) (store.SessionAutomationRunCandidate, bool) {
	if info.InitiatorKind != string(workspaceaccess.ActorAutomation) {
		return store.SessionAutomationRunCandidate{}, false
	}
	candidate := store.SessionAutomationRunCandidate{ID: info.ID, InitiatorID: info.InitiatorID}
	lineage := info.Lineage
	if lineage == nil {
		return candidate, true
	}
	root := strings.TrimSpace(lineage.RootSessionID)
	if store.HierarchyParentSessionID(lineage) != "" {
		candidate.FamilyRootID = cmp.Or(root, strings.TrimSpace(lineage.ParentSessionID))
		return candidate, true
	}
	if root != "" && root != info.ID {
		return store.SessionAutomationRunCandidate{}, false
	}
	return candidate, true
}

func (m *Manager) activeCatalogSnapshots(ctx context.Context, query ListQuery) ([]*Info, []string) {
	if query.IncludeAncestors && query.AncestorScope == AncestorScopeThread {
		query = query.threadAncestorQuery()
	}
	return m.activeCatalogSnapshotsWithSides(ctx, query, false)
}

// Usage includes side chats while sharing the catalog's scope and live projection.
func (m *Manager) activeCatalogSnapshotsWithSides(
	ctx context.Context,
	query ListQuery,
	includeSides bool,
) ([]*Info, []string) {
	sessions := m.activeSessions()
	infos := make([]*Info, 0, len(sessions))
	excludedIDs := make([]string, 0)
	var parents map[sideFamilyKey]sideFamilyEntry
	for _, target := range sessions {
		target.mu.RLock()
		identity := Info{ProfileID: target.ProfileID, WorkspaceID: target.WorkspaceID, Lineage: target.Lineage}
		if (!includeSides && target.replacedBySessionID != "") || !catalogRelationScopeMatches(&identity, &query) ||
			target.Type == SessionTypeTriage ||
			(identity.Lineage != nil && IsInternalSpawnRole(identity.Lineage.SpawnRole)) ||
			(!includeSides && isSideLineage(identity.Lineage)) {
			excludedIDs = append(excludedIDs, target.ID)
			target.mu.RUnlock()
			continue
		}
		info := target.infoSummaryLocked()
		target.mu.RUnlock()
		if !includeSides && store.HierarchyParentSessionID(info.Lineage) != "" {
			if parents == nil {
				parents = make(map[sideFamilyKey]sideFamilyEntry, len(sessions))
				for _, s := range sessions {
					s.mu.RLock()
					parents[sideFamilyKey{s.ProfileID, s.ID}] = sideFamilyEntry{lineage: s.Lineage}
					s.mu.RUnlock()
				}
			}
			readCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
			hidden, ancestryErr := m.sideFamilyMembershipIn(
				readCtx,
				info.ID,
				info.WorkspaceID,
				info.ProfileID,
				info.Lineage,
				parents,
			)
			cancel()
			if hidden || ancestryErr != nil {
				excludedIDs = append(excludedIDs, info.ID)
				continue
			}
		}
		m.projectPendingSessionStart(info)
		infos = append(infos, info)
	}
	visible, err := m.projectSessionMoves(ctx, infos, true)
	if err != nil {
		m.logger.WarnContext(ctx, "session: read live catalog move visibility", "error", err)
		return nil, excludedIDs
	}
	return visible, excludedIDs
}

// PopulateSessionRelations enriches one already-authorized detail with scoped family metadata.
func (m *Manager) PopulateSessionRelations(ctx context.Context, info *Info) error {
	if info == nil {
		return nil
	}
	workspace := info.WorkspaceID
	if workspace == "" {
		workspace = workspaceaccess.UserSelector
	}
	query := ListQuery{ReadScope: store.ReadScope{ProfileID: info.ProfileID}, WorkspaceID: workspace}
	active := make(map[string]*Info)
	children := make([]*Info, 0)
	for _, candidate := range m.activeSessionFamily(info) {
		if !catalogRelationVisible(candidate, &query) {
			continue
		}
		if info.Lineage != nil && candidate.ID == info.Lineage.ParentSessionID {
			active[candidate.ID] = candidate
		}
		if store.HierarchyParentSessionID(candidate.Lineage) == info.ID {
			active[candidate.ID] = candidate
			children = append(children, candidate)
		}
	}
	if len(children) > 0 {
		linked, err := m.SessionLinkedWork(ctx, children)
		if err != nil {
			return err
		}
		m.mu.RLock()
		_, hasLinks := m.branchSnapshots.(WorkLinkStore)
		m.mu.RUnlock()
		if !hasLinks {
			views, readErr := m.SessionPullRequests(ctx, children)
			if readErr != nil {
				return readErr
			}
			for id, view := range views {
				p := linked[id]
				if view.PullRequest != nil {
					p.Own = view.PullRequest.State
				}
				linked[id] = p
			}
		}
		for _, child := range children {
			view := linked[child.ID]
			child.BoardColumn = BoardColumnWithLinkedWork(BadgeForInfo(child), view.Own, view.DirectOpen, view.Pending)
		}
	}
	repositories, defaults := m.catalogRepositories(ctx, query)
	return m.populateCatalogRelations(ctx, &query, []*Info{info}, active, repositories, defaults, false)
}

func (m *Manager) activeSessionFamily(info *Info) []*Info {
	parentID := ""
	if info.Lineage != nil {
		parentID = info.Lineage.ParentSessionID
	}
	m.mu.RLock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, candidate := range m.sessions {
		sessions = append(sessions, candidate)
	}
	m.mu.RUnlock()
	family := make([]*Info, 0)
	for _, candidate := range sessions {
		candidate.mu.RLock()
		related := parentID != "" && candidate.ID == parentID ||
			candidate.Lineage != nil && candidate.Lineage.ParentSessionID == info.ID
		candidate.mu.RUnlock()
		if related {
			family = append(family, m.sessionSummaryInfoForRead(candidate))
		}
	}
	return family
}

func catalogWorkspaceIDs(query ListQuery) []string {
	if query.WorkspaceID != "" {
		return []string{query.WorkspaceID}
	}
	return query.CatalogWorkspaceIDs()
}

// filterInstanceThreadMatches applies the durable InstanceThreads rule to live
// rows, which the page overlays instead of reading from the catalog. A live
// hierarchy child the catalog has not saved yet joins through its parent.
func (m *Manager) filterInstanceThreadMatches(
	ctx context.Context,
	query ListQuery,
	matches []store.SessionInfo,
) ([]store.SessionInfo, error) {
	if query.InstanceThreads == store.SessionInstanceThreadsInclude || len(matches) == 0 {
		return matches, nil
	}
	members := make(map[string]struct{}, len(matches))
	if len(query.InstanceMainIDs) > 0 {
		reader, ok := m.sessionCatalog.(store.SessionInstanceThreadReader)
		if !ok || reader == nil {
			return nil, errors.New("session: instance thread catalog is required")
		}
		candidates := make([]string, 0, 2*len(matches))
		for index := range matches {
			candidates = append(candidates, matches[index].ID)
			if parent := store.HierarchyParentSessionID(matches[index].Lineage); parent != "" {
				candidates = append(candidates, parent)
			}
		}
		ids, err := reader.InstanceThreadSessionIDs(ctx, query.InstanceMainIDs, candidates)
		if err != nil {
			return nil, fmt.Errorf("session: read instance thread sessions: %w", err)
		}
		for _, id := range ids {
			members[id] = struct{}{}
		}
	}
	only := query.InstanceThreads == store.SessionInstanceThreadsOnly
	return slices.DeleteFunc(matches, func(info store.SessionInfo) bool {
		_, member := members[info.ID]
		if !member {
			_, member = members[store.HierarchyParentSessionID(info.Lineage)]
		}
		return member != only
	}), nil
}

// withInstanceThreads carries the thread mode and its seeds on a copy of the
// list facets, leaving the caller's facets, and so its cursor, untouched.
func withInstanceThreads(
	facets *store.SessionListFacets, mode store.SessionInstanceThreads, mainIDs []string,
) *store.SessionListFacets {
	if mode == store.SessionInstanceThreadsInclude {
		return facets
	}
	scoped := store.SessionListFacets{}
	if facets != nil {
		scoped = *facets
	}
	scoped.InstanceThreads, scoped.InstanceThreadMainIDs = mode, mainIDs
	return &scoped
}
