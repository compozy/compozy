package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

const (
	// DefaultListLimit is the server-owned page size for public session catalogs.
	DefaultListLimit = 50
	// MaxListLimit is the largest public session catalog page.
	MaxListLimit = 100

	sessionCatalogSearchTitleAgent = "title_agent"

	ListSortRecent       = "recent"
	ListSortCreated      = "created"
	ListSortName         = "name"
	ListSortNavigator    = "navigator"
	ListSortLastActivity = "last_activity"
	ListSortAttention    = "attention"
	ListSortManual       = "manual"
	// ListSortPinned lists pinned sessions in pin order; it requires PinnedOnly.
	ListSortPinned = "pinned"

	ArchiveExclude = store.SessionArchiveExclude
	ArchiveOnly    = store.SessionArchiveOnly
	ArchiveInclude = store.SessionArchiveInclude

	LaterExclude = store.SessionLaterExclude
	LaterOnly    = store.SessionLaterOnly
	LaterInclude = store.SessionLaterInclude

	PinnedExclude = store.SessionPinnedExclude
	PinnedOnly    = store.SessionPinnedOnly
	PinnedInclude = store.SessionPinnedInclude

	sessionListCursorVersion = 2
	sessionListCursorKind    = "sessions"
)

var (
	// ErrListQueryInvalid reports unsupported filters, sorts, or limits.
	ErrListQueryInvalid = errors.New("session: list query is invalid")
	// ErrListCursorInvalid reports malformed cursors or cursors reused with another query.
	ErrListCursorInvalid = errors.New("session: list cursor is invalid")
)

// ListQuery describes one public session catalog page.
type ListQuery struct {
	InstanceSignals  store.SessionInstanceSignals
	InstanceCaller   string
	Labels           *store.LabelQuery
	AnnotationFilter *store.SessionAnnotationFilter
	Facets           *store.SessionListFacets
	Columns          []string
	Subagents        string
	ReadScope        store.ReadScope
	WorkspaceID      string
	WorkspaceIDs     []string
	WorktreeID       string
	Folder           string
	State            string
	SessionType      Type
	AgentName        string
	ParentSessionID  string
	RootSessionID    string
	// ExcludeRootSessionID leaves out that session and every session rooted at it.
	ExcludeRootSessionID string
	Search               string
	// parsedSearch lets live rows share one parse of Search. A pointer keeps this by-value struct small.
	parsedSearch *listSearch
	Badges       []Badge
	Archive      store.SessionArchiveFilter
	Later        store.SessionLaterFilter
	// Pinned narrows the read to pinned sessions or leaves them out; empty includes them.
	Pinned           store.SessionPinnedFilter
	Sort             string
	Cursor           string
	Limit            int
	AncestorScope    AncestorScope
	catalogMains     map[string]store.SessionCatalogMainOwner
	InstanceMainIDs  []string
	HideChildren     bool
	AllWorkspaces    bool
	Resumable        bool
	AttentionOnly    bool
	SearchTitleAgent bool // searches the visible title and the agent, not the default fields
	// ExcludeInstanceMain hides InstanceMainIDs from pages and facets.
	ExcludeInstanceMain bool
	InstanceThreads     store.SessionInstanceThreads // removes or isolates the InstanceMainIDs threads
	// ExcludeFinishedAutomation hides settled automation-run sessions from a
	// default read; normalizeListQuery clears it for an explicit lookup.
	ExcludeFinishedAutomation bool
	// ExcludeAutomation hides every automation job or trigger run family the
	// operator has not prompted; normalizeListQuery clears it for an explicit lookup.
	ExcludeAutomation bool
	SkipTotal         bool
	SkipDecorations   bool
	// IncludeAncestors adds hierarchy context to a decorated page.
	IncludeAncestors bool
}

// ListPage contains one bounded public session catalog result.
type ListPage struct {
	Labels   store.LabelPage
	Sessions []*Info
	// Ancestors provides missing parents outside the ranked page.
	Ancestors  []*Info
	NextCursor string
	HasMore    bool
	Total      int
	// Working counts the sessions in Total whose badge is running, with the facets' working
	// notion: durable rows by their catalog badge, live rows by their live badge. It is nil
	// when Total is skipped or counts pins (pinned sort).
	Working *int
	// NeedsYou counts the sessions in Total whose badge needs the operator, with the facets'
	// needs-you notion and the same presence rule as Working.
	NeedsYou *int
	Limit    int
	// Placements carries folder membership for page sessions that have one.
	Placements map[string]store.SessionPlacement
}

type sessionListFingerprint struct {
	InstanceCaller  string                     `json:"instance_caller,omitempty"`
	Labels          *store.LabelQuery          `json:"labels,omitzero"`
	Facets          *store.SessionListFacets   `json:"facets,omitempty"`
	Columns         []string                   `json:"columns,omitempty"`
	HideChildren    bool                       `json:"hide_children,omitempty"`
	Subagents       string                     `json:"subagents,omitempty"`
	ProfileID       string                     `json:"profile_id"`
	AllProfiles     bool                       `json:"all_profiles"`
	WorkspaceID     string                     `json:"workspace_id"`
	WorkspaceIDs    []string                   `json:"workspace_ids,omitempty"`
	AllWorkspaces   bool                       `json:"all_workspaces"`
	WorktreeID      string                     `json:"worktree_id"`
	Folder          string                     `json:"folder,omitempty"`
	State           string                     `json:"state"`
	SessionType     Type                       `json:"type"`
	AgentName       string                     `json:"agent"`
	ParentSessionID string                     `json:"parent"`
	RootSessionID   string                     `json:"root"`
	ExcludeRoot     string                     `json:"exclude_root,omitempty"`
	SearchFields    string                     `json:"search_fields,omitempty"`
	Search          string                     `json:"q"`
	Resumable       bool                       `json:"resumable"`
	AttentionOnly   bool                       `json:"attention"`
	Badges          []Badge                    `json:"badges"`
	Archive         store.SessionArchiveFilter `json:"archive"`
	// Later stays empty for the default exclusion so pre-Later cursors remain valid.
	Later store.SessionLaterFilter `json:"later,omitempty"`
	// Pinned stays empty for the default inclusion so pre-pin cursors remain valid.
	Pinned store.SessionPinnedFilter `json:"pinned,omitempty"`
	Sort   string                    `json:"sort"`
	// ExcludeInstanceMain binds the population, not the current main IDs, so a
	// rotation between pages keeps the cursor valid.
	ExcludeInstanceMain bool `json:"exclude_instance_main,omitempty"`
	// InstanceThreads stays empty for include so existing cursors remain valid.
	InstanceThreads store.SessionInstanceThreads `json:"instance_threads,omitempty"`
	// ExcludeFinishedAutomation stays empty when unset so existing cursors remain valid.
	ExcludeFinishedAutomation bool `json:"exclude_finished_automation,omitempty"`
	// ExcludeAutomation stays empty when unset so existing cursors remain valid.
	ExcludeAutomation bool `json:"exclude_automation,omitempty"`

	AnnotationFilter *store.SessionAnnotationFilter `json:"annotation,omitempty"`
}

// cutSessionCatalogPage keeps one page of the merged candidates with its total and whether more
// follow. A pinned page counts and cuts pins; the rows each pin carries list with it.
func cutSessionCatalogPage(
	candidates []store.SessionInfo,
	normalized ListQuery,
	durable store.SessionCatalogPage,
	activeMatches []store.SessionInfo,
	position func(*store.SessionInfo) store.SessionCatalogPosition,
) (page []store.SessionInfo, total int, hasMore bool) {
	if normalized.Sort == ListSortPinned {
		total = sessionCatalogPinnedTotal(durable.PinnedRootIDs, activeMatches)
		page, hasMore = cutSessionCatalogPinnedPage(candidates, normalized.Limit, position)
		return page, total, hasMore
	}
	total = durable.Total + len(activeMatches)
	if len(candidates) > normalized.Limit {
		return candidates[:normalized.Limit], total, true
	}
	return candidates, total, false
}

// ListPage returns a stable, bounded union of durable and active sessions.
// Active snapshots replace their durable rows before filtering, counting, and cutting.
func (m *Manager) ListPage(ctx context.Context, query ListQuery) (ListPage, error) {
	if ctx == nil {
		return ListPage{}, fmt.Errorf("%w: context is required", ErrListQueryInvalid)
	}
	normalized, err := normalizeListQuery(query)
	if err != nil {
		return ListPage{}, err
	}
	if err := ctx.Err(); err != nil {
		return ListPage{}, fmt.Errorf("session: list page canceled: %w", err)
	}
	pager, ok := m.sessionCatalog.(store.SessionCatalogPager)
	if !ok || pager == nil {
		return ListPage{}, errors.New("session: paged session catalog is required")
	}
	fingerprint, after, err := sessionListPageCursor(normalized)
	if err != nil {
		return ListPage{}, err
	}

	var repositoryKeys map[string]string
	var defaultBranches map[string][]string
	if !normalized.SkipDecorations || len(normalized.Columns) > 0 {
		repositoryKeys, defaultBranches = m.catalogRepositories(ctx, normalized)
	}
	durableQuery := sessionCatalogPageQuery(normalized, after, nil)
	durableQuery.RepositoryKeys = repositoryKeys
	durableQuery.DefaultBranches = defaultBranches
	if normalized.Labels.Enabled() {
		return m.labelListPage(ctx, pager, normalized, durableQuery, fingerprint)
	}
	durable, activeByID, activeMatches, err := m.readCatalogPageRows(ctx, pager, normalized, durableQuery)
	if err != nil {
		return ListPage{}, err
	}

	return m.mergeCatalogPage(ctx, normalized, durableQuery, fingerprint, durable, activeByID, activeMatches)
}

func (m *Manager) mergeCatalogPage(
	ctx context.Context,
	normalized ListQuery,
	durableQuery store.SessionCatalogPageQuery,
	fingerprint string,
	durable store.SessionCatalogPage,
	activeByID map[string]*Info,
	activeMatches []store.SessionInfo,
) (ListPage, error) {
	after := durableQuery.After
	var err error
	var placements map[string]store.SessionPlacement
	if catalogPageNeedsPlacement(normalized) {
		placements, err = m.sessionCatalogPlacements(ctx, durable.Sessions, activeMatches)
		if err != nil {
			return ListPage{}, err
		}
	}
	position := func(info *store.SessionInfo) store.SessionCatalogPosition {
		return sessionCatalogPlacedPosition(info, normalized.Sort, placements)
	}

	candidates := mergeSessionCatalogCandidates(durable.Sessions, activeMatches, after, position, normalized)

	page := ListPage{Limit: normalized.Limit}
	candidates, page.Total, page.HasMore = cutSessionCatalogPage(
		candidates, normalized, durable, activeMatches, position,
	)
	if !normalized.SkipTotal && normalized.Sort != ListSortPinned {
		working, needsYou := signalSessionCatalogMatches(activeMatches, activeByID)
		page.Working = new(durable.Working + working)
		page.NeedsYou = new(durable.NeedsYou + needsYou)
	}
	page.Sessions, err = m.projectSessionMoves(ctx, m.projectSessionCatalogPage(candidates, activeByID), false)
	if err != nil {
		return ListPage{}, err
	}
	if !normalized.SkipDecorations {
		page.Placements = pageSessionPlacements(candidates, placements)
		if err := m.decorateCatalogPage(ctx, normalized, durableQuery, activeByID, activeMatches, &page); err != nil {
			return ListPage{}, err
		}
	}
	if page.HasMore && len(candidates) > 0 {
		page.NextCursor, err = encodeSessionListCursor(
			fingerprint,
			position(&candidates[len(candidates)-1]),
		)
		if err != nil {
			return ListPage{}, err
		}
	}
	return page, nil
}

// signalSessionCatalogMatches counts the live matches whose live badge is running or needs
// the operator, as CatalogFacets counts its active overlay.
func signalSessionCatalogMatches(
	activeMatches []store.SessionInfo,
	activeByID map[string]*Info,
) (working, needsYou int) {
	for index := range activeMatches {
		info := activeCatalogMatch(&activeMatches[index], activeByID)
		badge := BadgeForInfo(info)
		if badge == BadgeRunning {
			working++
		}
		if ClassForBadge(badge) == AttentionNeedsYou {
			needsYou++
		}
	}
	return working, needsYou
}

func mergeSessionCatalogCandidates(
	durable, activeMatches []store.SessionInfo,
	after *store.SessionCatalogPosition,
	position func(*store.SessionInfo) store.SessionCatalogPosition,
	query ListQuery,
) []store.SessionInfo {
	type candidate struct {
		info     *store.SessionInfo
		position store.SessionCatalogPosition
	}
	candidates := make([]candidate, 0, len(durable)+len(activeMatches))
	for index := range durable {
		info := &durable[index]
		candidates = append(candidates, candidate{info: info, position: position(info)})
	}
	for index := range activeMatches {
		info := &activeMatches[index]
		key := position(info)
		if after == nil || sessionCatalogAfter(key, *after) {
			candidates = append(candidates, candidate{info: info, position: key})
		}
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return compareSessionCatalogPosition(a.position, b.position)
	})

	// Keep one lookahead row for HasMore. A pin can carry an entire subtree.
	if query.Sort != ListSortPinned && len(candidates) > query.Limit+1 {
		candidates = candidates[:query.Limit+1]
	}
	result := make([]store.SessionInfo, len(candidates))
	for index, candidate := range candidates {
		result[index] = *candidate.info
	}
	return result
}

func sessionCatalogPageQuery(
	normalized ListQuery,
	after *store.SessionCatalogPosition,
	excludedIDs []string,
) store.SessionCatalogPageQuery {
	query := store.SessionCatalogPageQuery{
		InstanceSignals:      normalized.InstanceSignals,
		Labels:               normalized.Labels,
		AnnotationFilter:     normalized.AnnotationFilter,
		Facets:               normalized.Facets,
		Columns:              normalized.Columns,
		HideChildren:         normalized.HideChildren,
		Subagents:            normalized.Subagents,
		SkipTotal:            normalized.SkipTotal,
		ReadScope:            normalized.ReadScope,
		WorkspaceID:          normalized.WorkspaceID,
		WorkspaceIDs:         normalized.WorkspaceIDs,
		WorktreeID:           normalized.WorktreeID,
		Folder:               normalized.Folder,
		State:                normalized.State,
		SessionType:          string(normalized.SessionType),
		AgentName:            normalized.AgentName,
		ParentSessionID:      normalized.ParentSessionID,
		RootSessionID:        normalized.RootSessionID,
		ExcludeRootSessionID: normalized.ExcludeRootSessionID,
		SearchTitleAgent:     normalized.SearchTitleAgent,
		Search:               normalized.Search,
		AttentionOnly:        normalized.AttentionOnly,
		Badges:               badgeStrings(normalized.Badges),
		Resumable:            normalized.Resumable,
		Archive:              normalized.Archive,
		Later:                normalized.Later,
		Pinned:               normalized.Pinned,
		Sort:                 normalized.Sort,
		Limit:                normalized.Limit + 1,
		After:                after,
		ExcludeIDs:           excludedIDs,
		ExcludeSpawnRoles:    []string{SpawnRoleAutoTitle},

		ExcludeFinishedAutomation: normalized.ExcludeFinishedAutomation,
		ExcludeAutomation:         normalized.ExcludeAutomation,
	}
	if normalized.SessionType == "" {
		query.ExcludeVerdictOnly = true
	}
	query.Facets = withInstanceThreads(normalized.Facets, normalized.InstanceThreads, normalized.InstanceMainIDs)
	return query
}

func (m *Manager) activeSessionCatalogRowsFromInfos(
	query ListQuery,
	activeInfos []*Info,
	excludedIDs []string,
) (map[string]*Info, []string, []store.SessionInfo) {
	activeByID := make(map[string]*Info, len(activeInfos)+len(excludedIDs))
	activeIDs := make([]string, 0, len(activeInfos)+len(excludedIDs))
	for _, id := range excludedIDs {
		// Exclude stale durable identities even when their live owner moved outside the requested scope.
		activeByID[id] = nil
		activeIDs = append(activeIDs, id)
	}
	activeMatches := make([]store.SessionInfo, 0, len(activeInfos))
	now := m.now().UTC()
	for _, info := range activeInfos {
		if info == nil || strings.TrimSpace(info.ID) == "" {
			continue
		}
		info = normalizeExpiredSessionAttach(info, now)
		activeByID[info.ID] = info
		activeIDs = append(activeIDs, info.ID)
		if sessionMatchesListQuery(info, &query, now) {
			activeMatches = append(activeMatches, sessionCatalogInfoFromRuntime(info))
		}
	}
	return activeByID, activeIDs, activeMatches
}

func sessionListFingerprintForQuery(query ListQuery) (string, error) {
	fingerprint, err := listcursor.Fingerprint(sessionListFingerprint{
		InstanceCaller:  query.InstanceCaller,
		Labels:          query.Labels,
		Facets:          query.Facets,
		Columns:         query.Columns,
		HideChildren:    query.HideChildren,
		Subagents:       query.Subagents,
		ProfileID:       query.ReadScope.ProfileID,
		AllProfiles:     query.ReadScope.AllProfiles,
		WorkspaceID:     query.WorkspaceID,
		WorkspaceIDs:    query.WorkspaceIDs,
		AllWorkspaces:   query.AllWorkspaces,
		WorktreeID:      query.WorktreeID,
		Folder:          query.Folder,
		State:           query.State,
		SessionType:     query.SessionType,
		AgentName:       query.AgentName,
		ParentSessionID: query.ParentSessionID,
		RootSessionID:   query.RootSessionID,
		ExcludeRoot:     query.ExcludeRootSessionID,
		SearchFields:    query.searchFields(),
		Search:          query.Search,
		Resumable:       query.Resumable,
		AttentionOnly:   query.AttentionOnly,
		Badges:          append([]Badge(nil), query.Badges...),
		Archive:         query.Archive,
		Later:           laterFingerprint(query.Later),
		Pinned:          query.Pinned,
		Sort:            query.Sort,

		ExcludeInstanceMain:       query.ExcludeInstanceMain,
		InstanceThreads:           query.InstanceThreads,
		ExcludeFinishedAutomation: query.ExcludeFinishedAutomation,
		ExcludeAutomation:         query.ExcludeAutomation,

		AnnotationFilter: query.AnnotationFilter,
	})
	if err != nil {
		return "", fmt.Errorf("session: fingerprint list query: %w", err)
	}
	return fingerprint, nil
}

func (m *Manager) projectSessionCatalogPage(
	sessions []store.SessionInfo,
	activeByID map[string]*Info,
) []*Info {
	infos := make([]*Info, 0, len(sessions))
	for index := range sessions {
		stored := &sessions[index]
		if active := activeByID[stored.ID]; active != nil {
			m.hydrateCatalogLiveDetails(active)
			active.InstanceID = stored.InstanceID
			infos = append(infos, active)
			continue
		}
		infos = append(infos, sessionInfoFromCatalog(stored))
	}
	return infos
}

func normalizeSubagentListFilter(value string) (string, error) {
	switch value {
	case "", childrenInclude:
		return "", nil
	case childrenExclude, "only":
		return value, nil
	default:
		return "", fmt.Errorf("%w: unsupported subagents %q", ErrListQueryInvalid, value)
	}
}

func catalogPageNeedsPlacement(query ListQuery) bool {
	return !query.SkipDecorations || query.Sort == ListSortManual || query.Folder != ""
}
