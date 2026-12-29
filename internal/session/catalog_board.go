package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	loggerpkg "github.com/compozy/compozy/internal/logger"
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
	if err := m.projectCatalogBoard(ctx, query, infos, decorate); err != nil {
		return nil, nil, nil, err
	}
	active, ids, matches := m.activeSessionCatalogRowsFromInfos(query, infos, excludedIDs)
	matches, err := m.dropAutomationRunMatches(ctx, query, matches)
	if err != nil {
		return nil, nil, nil, err
	}
	matches, err = m.filterInstanceThreadMatches(ctx, query, matches)
	if err != nil {
		return nil, nil, nil, err
	}
	return active, ids, matches, nil
}

func (m *Manager) projectCatalogBoard(
	ctx context.Context,
	query ListQuery,
	infos []*Info,
	decorate func(*Info) bool,
) error {
	if query.SkipDecorations && len(query.Columns) == 0 && query.Search == "" {
		for _, info := range infos {
			overlayCatalogInstance(info, query.InstanceSignals)
		}
		return nil
	}
	visible := make([]*Info, 0, len(infos))
	for _, info := range infos {
		overlayCatalogInstance(info, query.InstanceSignals)
		if catalogRelationVisible(info, &query) && (decorate == nil || info.Annotation != nil || decorate(info)) {
			visible = append(visible, info)
		}
	}
	// The board and catalog search use direct links. Displayed summaries include descendants.
	linked, err := m.sessionLinkedWork(ctx, visible, directCatalogWork)
	if err != nil {
		return err
	}
	m.mu.RLock()
	_, hasLinks := m.branchSnapshots.(WorkLinkStore)
	m.mu.RUnlock()
	var views map[string]PullRequestProjection
	if !hasLinks {
		views, err = m.SessionPullRequests(ctx, visible)
		if err != nil {
			return fmt.Errorf("session: active catalog pull requests: %w", err)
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
	return nil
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
		m.logger.Log(
			ctx, loggerpkg.ErrorLevel(err, slog.LevelWarn),
			"session: read live catalog move visibility", "error", err,
		)
		// The live rows are newer than the stored rows that would replace them.
		return infos, excludedIDs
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
		linked, err := m.sessionLinkedWork(ctx, children, directCatalogWork)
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
// rows, which the page overlays instead of reading from the catalog.
func (m *Manager) filterInstanceThreadMatches(
	ctx context.Context,
	query ListQuery,
	matches []store.SessionInfo,
) ([]store.SessionInfo, error) {
	if query.InstanceThreads == store.SessionInstanceThreadsInclude || len(matches) == 0 {
		return matches, nil
	}
	members, err := m.liveInstanceThreadMembers(ctx, query.InstanceMainIDs, matches)
	if err != nil {
		return nil, err
	}
	only := query.InstanceThreads == store.SessionInstanceThreadsOnly
	return slices.DeleteFunc(matches, func(info store.SessionInfo) bool {
		return members[info.ID] != only
	}), nil
}

// liveInstanceThreadMembers reports which live rows belong to a thread seeded by
// mainIDs. The catalog answers for saved rows. A live row the catalog has not
// saved yet, such as a derived continuation before its receipt commits, joins
// through its thread parent, walked transitively among the live rows, when it
// shares that parent's workspace and profile, as the catalog walk requires.
func (m *Manager) liveInstanceThreadMembers(
	ctx context.Context, mainIDs []string, matches []store.SessionInfo,
) (map[string]bool, error) {
	members := make(map[string]bool, len(matches))
	if len(mainIDs) == 0 {
		return members, nil
	}
	reader, ok := m.sessionCatalog.(store.SessionInstanceThreadReader)
	if !ok || reader == nil {
		return nil, errors.New("session: instance thread catalog is required")
	}
	parents := make(map[string]string, len(matches))
	scopes := make(map[string][2]string, 2*len(matches))
	candidates := make([]string, 0, 2*len(matches))
	for index := range matches {
		parent := instanceThreadParentID(matches[index].Lineage, mainIDs)
		parents[matches[index].ID] = parent
		scopes[matches[index].ID] = [2]string{matches[index].WorkspaceID, matches[index].ProfileID}
		candidates = append(candidates, matches[index].ID)
		if parent != "" {
			candidates = append(candidates, parent)
		}
	}
	saved, err := reader.InstanceThreadMembers(ctx, mainIDs, candidates)
	if err != nil {
		return nil, fmt.Errorf("session: read instance thread sessions: %w", err)
	}
	for _, member := range saved {
		members[member.ID] = true
		scopes[member.ID] = [2]string{member.WorkspaceID, member.ProfileID}
	}
	var resolve func(id string) bool
	resolve = func(id string) bool {
		member, known := members[id]
		parent, live := parents[id]
		if known || !live {
			return member
		}
		members[id] = false // a malformed lineage cycle resolves outside the thread
		members[id] = parent != "" && resolve(parent) && scopes[parent] == scopes[id]
		return members[id]
	}
	for id := range parents {
		resolve(id)
	}
	return members, nil
}

// instanceThreadParentID names the session a row joins a thread through,
// matching the catalog walk: its hierarchy parent, or the source of a
// continuation unless that source is a main.
func instanceThreadParentID(lineage *store.SessionLineage, mainIDs []string) string {
	if parent := store.HierarchyParentSessionID(lineage); parent != "" {
		return parent
	}
	if lineage == nil || store.LineageKind(strings.TrimSpace(string(lineage.Kind))) != store.LineageKindContinue {
		return ""
	}
	if source := strings.TrimSpace(lineage.ParentSessionID); !slices.Contains(mainIDs, source) {
		return source
	}
	return ""
}

// withInstanceThreads carries the thread mode and its seeds on a copy of the
// list facets, leaving the caller's facets, and so its cursor, untouched. A
// non-nil result does not imply a Filter facet is set.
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
