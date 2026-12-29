package sessionrows

import (
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type matcher struct {
	s                               *snapshot
	query                           store.SessionCatalogPageQuery
	now                             time.Time
	excluded, types, roles, threads map[string]bool
}

func (s *snapshot) matcher(q store.SessionCatalogPageQuery, now time.Time) *matcher {
	q.ReadScope.ProfileID = strings.TrimSpace(q.ReadScope.ProfileID)
	q.WorkspaceID = strings.TrimSpace(q.WorkspaceID)
	q.WorktreeID = strings.TrimSpace(q.WorktreeID)
	q.State = strings.TrimSpace(q.State)
	q.SessionType = strings.TrimSpace(q.SessionType)
	q.AgentName = strings.TrimSpace(q.AgentName)
	q.ParentSessionID = strings.TrimSpace(q.ParentSessionID)
	q.RootSessionID = strings.TrimSpace(q.RootSessionID)
	q.ExcludeRootSessionID = strings.TrimSpace(q.ExcludeRootSessionID)
	return &matcher{
		s: s, query: q, now: now,
		excluded: exclusionSet(q.ExcludeIDs, false),
		types:    exclusionSet(q.ExcludeSessionTypes, true),
		roles:    exclusionSet(q.ExcludeSpawnRoles, true),
		threads:  s.threadMembers(q.Facets),
	}
}

func exclusionSet(ids []string, lower bool) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if lower {
			id = strings.ToLower(id)
		}
		if id != "" {
			out[id] = true
		}
	}
	return out
}

func (m *matcher) matches(row *store.SessionCatalogRow) bool {
	q := &m.query
	if !m.inScope(row) || row.HiddenMove || row.SessionType == "triage" ||
		q.ExcludeVerdictOnly && row.VerdictOnly || m.s.index.hidden[row.ID] || m.excluded[row.ID] {
		return false
	}
	if !m.matchesIdentity(row) || !m.matchesFacets(row) || !m.matchesShelves(row) ||
		m.excludeAutomation(row) || q.Resumable && !m.resumable(row) {
		return false
	}
	return m.matchesStatus(row)
}

func (m *matcher) matchesStatus(row *store.SessionCatalogRow) bool {
	q := &m.query
	if len(q.Columns) > 0 && !slices.Contains(q.Columns, m.column(row)) {
		return false
	}
	if q.AttentionOnly || len(q.Badges) > 0 {
		badge := m.badge(row)
		return (!q.AttentionOnly || needsYou(badge)) && (len(q.Badges) == 0 || slices.Contains(q.Badges, badge))
	}
	return true
}

func workspaceID(id string) string {
	if id == workspaceaccess.UserSelector {
		return ""
	}
	return id
}

func workspaceIn(ids []string, workspace string) bool {
	for _, id := range ids {
		if workspaceID(id) == workspace {
			return true
		}
	}
	return false
}

func (m *matcher) inScope(row *store.SessionCatalogRow) bool {
	q := &m.query
	if !q.ReadScope.AllProfiles && q.ReadScope.ProfileID != row.ProfileID ||
		q.WorkspaceID != "" && workspaceID(q.WorkspaceID) != row.WorkspaceID {
		return false
	}
	if f := q.Facets; f != nil && f.WorkspaceMatch == store.SessionFacetIsNot {
		return (len(f.WorkspaceScopeIDs) == 0 || workspaceIn(f.WorkspaceScopeIDs, row.WorkspaceID)) &&
			!workspaceIn(q.WorkspaceIDs, row.WorkspaceID)
	}
	return len(q.WorkspaceIDs) == 0 || workspaceIn(q.WorkspaceIDs, row.WorkspaceID)
}

func spawnRole(row *store.SessionCatalogRow) string {
	if row.Lineage == nil {
		return ""
	}
	return row.Lineage.SpawnRole
}

func (m *matcher) matchesIdentity(row *store.SessionCatalogRow) bool {
	q := &m.query
	if q.WorktreeID != "" && q.WorktreeID != row.WorktreeID ||
		q.State != "" && q.State != row.State ||
		q.SessionType != "" && q.SessionType != row.SessionType ||
		q.AgentName != "" && q.AgentName != row.AgentName ||
		len(m.types) != 0 && m.types[strings.ToLower(row.SessionType)] {
		return false
	}
	return m.matchesLineage(row)
}

func (m *matcher) matchesLineage(row *store.SessionCatalogRow) bool {
	q := &m.query
	if q.ParentSessionID != "" && q.ParentSessionID != row.ParentID ||
		q.RootSessionID != "" && q.RootSessionID != row.RootID ||
		q.LineageKind != "" && q.LineageKind != row.Kind ||
		q.HideChildren && child(row) ||
		q.ExcludeRootSessionID != "" && (q.ExcludeRootSessionID == row.ID || q.ExcludeRootSessionID == row.RootID) {
		return false
	}
	role := spawnRole(row)
	subagent := role == store.SubagentSpawnRole
	return (q.Subagents != "exclude" || !subagent) && (q.Subagents != "only" || subagent) &&
		(len(m.roles) == 0 || !m.roles[strings.ToLower(role)])
}

func (m *matcher) kind(row *store.SessionCatalogRow) string {
	if spawnRole(row) == store.SubagentSpawnRole {
		return store.SessionKindSubagent
	}
	if owner, ok := m.s.index.mains[row.ID]; ok &&
		owner.ProfileID == row.ProfileID && owner.WorkspaceID == row.WorkspaceID {
		return store.SessionKindAlwaysOn
	}
	if child(row) {
		return store.SessionKindChild
	}
	return store.SessionKindRoot
}

func (m *matcher) matchesFacets(row *store.SessionCatalogRow) bool {
	f := m.query.Facets
	if f == nil {
		return true
	}
	if len(f.Kinds) > 0 && !f.MatchesKind(m.kind(row)) ||
		len(f.Agents) > 0 && slices.Contains(f.Agents, row.AgentName) == (f.AgentsMatch == store.SessionFacetIsNot) ||
		f.InstanceThreads != store.SessionInstanceThreadsInclude &&
			m.threads[row.ID] != (f.InstanceThreads == store.SessionInstanceThreadsOnly) {
		return false
	}
	for _, selector := range f.Models {
		provider, model, _ := strings.Cut(selector, "/")
		if provider == row.Provider && (model == "*" || model == row.Model) {
			return f.ModelMatch != store.SessionFacetIsNot
		}
	}
	return len(f.Models) == 0 || f.ModelMatch == store.SessionFacetIsNot
}

func (m *matcher) matchesShelves(row *store.SessionCatalogRow) bool {
	q := &m.query
	archived := row.ArchivedAt != nil
	later := row.LaterState()
	parked := later != nil && (later.ReturnAt == nil || later.ReturnAt.After(m.now))
	_, pinned := m.s.index.pins[row.ID]
	return (q.Archive != store.SessionArchiveOnly || archived) &&
		(q.Archive != store.SessionArchiveExclude || !archived) &&
		(q.Later != store.SessionLaterOnly || parked) &&
		(q.Later != store.SessionLaterExclude || !parked) &&
		(q.Pinned != store.SessionPinnedOnly || pinned) &&
		(q.Pinned != store.SessionPinnedExclude || !pinned) &&
		(q.Folder == "" || m.folderMember(row.ID) != (q.Folder == store.SessionCatalogRootFolder))
}

func (m *matcher) folderMember(id string) bool {
	q := &m.query
	seed := m.s.index.folders[id]
	return seed != nil && seed.PlacementProfileID == q.ReadScope.ProfileID &&
		seed.WorkspaceID == workspaceID(q.WorkspaceID) &&
		(q.Folder == store.SessionCatalogRootFolder || seed.FolderID == q.Folder)
}

func (m *matcher) folderMemberIDs() map[string]struct{} {
	q := &m.query
	if q.Folder == "" || len(q.ExcludeIDs) == 0 {
		return nil
	}
	result := make(map[string]struct{})
	for _, id := range q.ExcludeIDs {
		if m.folderMember(id) {
			result[id] = struct{}{}
		}
	}
	return result
}

func (m *matcher) overlayMains() map[string]store.SessionCatalogMainOwner {
	q := &m.query
	if q.Facets == nil || len(q.Facets.Kinds) == 0 || len(q.ExcludeIDs) == 0 {
		return nil
	}
	result := make(map[string]store.SessionCatalogMainOwner)
	for _, id := range q.ExcludeIDs {
		if owner, ok := m.s.index.mains[id]; ok {
			result[id] = owner
		}
	}
	return result
}

func (m *matcher) excludeAutomation(row *store.SessionCatalogRow) bool {
	q := &m.query
	if (!q.ExcludeAutomation && !q.ExcludeFinishedAutomation) ||
		row.InitiatorKind != "automation" || row.FamilyRootID != row.ID && !child(row) {
		return false
	}
	facts := m.s.index.families[row.FamilyRootID]
	if facts.prompted {
		return false
	}
	return q.ExcludeAutomation && (row.AutomationInitiator || row.AutomationRun) ||
		q.ExcludeFinishedAutomation && !facts.unsettled && row.AutomationFinishedRun
}

func (m *matcher) resumable(row *store.SessionCatalogRow) bool {
	if row.State != "active" || row.ArchivedAt != nil || row.Failure != nil && row.Failure.Kind != "" ||
		row.Liveness != nil && row.Liveness.StallState != "" {
		return false
	}
	expires := row.AttachExpiresAtValue()
	return row.AttachedToValue() == "" || expires == nil || !expires.After(m.now)
}
