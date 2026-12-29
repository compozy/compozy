package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// SearchableSession is one session that a text search can use, with the session that the list shows
// at the top of its thread.
type SearchableSession struct {
	ID             string
	Title          string
	AgentName      string
	ActivityAt     time.Time
	TitleMatch     bool
	RootID         string
	RootTitle      string
	RootActivityAt time.Time
	// Ancestors has every session above this one in the thread, also one that the scope leaves out.
	Ancestors []string
	// WorkspaceID is empty for work outside a project.
	WorkspaceID string
	Archived    bool
	Later       bool
}

// SearchableCatalog has the sessions that a text search can use, and the names of their scope.
type SearchableCatalog struct {
	Sessions []SearchableSession
	// Projects and Agents have only the names of sessions in the scope, also of a session that a facet
	// or a label leaves out. They never tell that a name exists outside the scope.
	Projects map[string]string
	Agents   []string
}

// SearchableSessions returns every session of the query scope, before any limit. The search text
// marks title matches and does not make the list shorter.
func (m *Manager) SearchableSessions(ctx context.Context, query ListQuery) (SearchableCatalog, error) {
	if ctx == nil {
		return SearchableCatalog{}, fmt.Errorf("%w: context is required", ErrListQueryInvalid)
	}
	query.SearchTitleAgent = true
	normalized, err := normalizeListQuery(query)
	if err != nil {
		return SearchableCatalog{}, err
	}
	reader, ok := m.sessionCatalog.(store.SearchableSessionReader)
	if !ok {
		return SearchableCatalog{}, errors.New("session: searchable session catalog is required")
	}
	shelf := normalized.searchShelf()
	infos, excluded := m.activeCatalogSnapshots(ctx, shelf)
	active, activeIDs, live, err := m.projectActiveCatalogRows(ctx, shelf, infos, excluded, nil)
	if err != nil {
		return SearchableCatalog{}, err
	}
	durableQuery := sessionCatalogPageQuery(normalized, nil, activeIDs)
	if normalized.Search != "" {
		durableQuery.RepositoryKeys, durableQuery.DefaultBranches = m.catalogRepositories(ctx, normalized)
	}
	if normalized.Labels != nil {
		durableQuery.Overlay = &store.SessionCatalogOverlay{LabelLive: labelLiveRows(shelf, active, live)}
	}
	stored, err := reader.SearchableSessions(ctx, durableQuery)
	if err != nil {
		if _, ok := errors.AsType[*store.LabelError](err); ok {
			return SearchableCatalog{}, err
		}
		return SearchableCatalog{}, fmt.Errorf("session: read searchable sessions: %w", err)
	}
	m.overlaySearchableSessions(&stored, normalized, active, live)
	catalog := SearchableCatalog{Sessions: searchableThreads(&stored)}
	catalog.Projects, catalog.Agents = searchableNames(&stored)
	return catalog, nil
}

// searchableNames reads the names from the sessions of the shelf, so that a project or an agent that
// the caller cannot read is equal to one that does not exist.
func searchableNames(stored *store.SearchableSessions) (projects map[string]string, agents []string) {
	projects = make(map[string]string)
	names := make(map[string]struct{})
	for index := range stored.Sessions {
		row := &stored.Sessions[index]
		names[row.AgentName] = struct{}{}
		if name := stored.ProjectNames[row.WorkspaceID]; name != "" {
			projects[row.WorkspaceID] = name
		}
	}
	return projects, slices.Sorted(maps.Keys(names))
}

// searchShelf keeps the scope and the shelves. A top-level session stays in it when only a facet, a
// label or the text leaves it out.
func (query *ListQuery) searchShelf() ListQuery {
	return ListQuery{
		OmitPermissionPolicy: query.OmitPermissionPolicy,
		ReadScope:            query.ReadScope, WorkspaceID: query.WorkspaceID, WorkspaceIDs: query.WorkspaceIDs,
		AllWorkspaces: query.AllWorkspaces, Archive: query.Archive, Later: query.Later, Pinned: query.Pinned,
		Sort: query.Sort, Limit: query.Limit, Facets: query.Facets.WorkspaceOnly(),
		InstanceSignals: query.InstanceSignals, parsedSearch: parseListSearch(""),
	}
}

// overlaySearchableSessions adds the live rows, which the stored read leaves out.
func (m *Manager) overlaySearchableSessions(
	stored *store.SearchableSessions,
	query ListQuery,
	active map[string]*Info,
	live []store.SessionInfo,
) {
	now := m.now().UTC()
	facets := query
	facets.Search, facets.parsedSearch, facets.catalogMains = "", parseListSearch(""), stored.OverlayMains
	for index := range live {
		row := &live[index]
		info := active[row.ID]
		if info == nil {
			continue
		}
		_, labeled := stored.LabelMembers[row.ID]
		permitted := (labeled || stored.LabelMembers == nil) && sessionMatchesListQuery(info, &facets, now)
		stored.Sessions = append(stored.Sessions, store.SearchableSession{
			ID: row.ID, Title: sessionCatalogDisplayTitle(info), AgentName: info.AgentName,
			ActivityAt: catalogLastActivity(row), Permitted: permitted, WorkspaceID: row.WorkspaceID,
			Archived: info.ArchivedAt != nil, Later: info.Later != nil,
			TitleMatch: permitted && query.Search != "" && sessionMatchesSearch(info, &query),
		})
	}
	for id, info := range active {
		if info == nil || info.Lineage == nil {
			continue
		}
		stored.Edges[id] = store.SessionThreadEdge{
			ParentID: strings.TrimSpace(info.Lineage.ParentSessionID), Kind: info.Lineage.Kind,
		}
	}
}

func searchableThreads(stored *store.SearchableSessions) []SearchableSession {
	shelf := make(map[string]*store.SearchableSession, len(stored.Sessions))
	for index := range stored.Sessions {
		shelf[stored.Sessions[index].ID] = &stored.Sessions[index]
	}
	result := make([]SearchableSession, 0, len(stored.Sessions))
	for index := range stored.Sessions {
		row := &stored.Sessions[index]
		if !row.Permitted {
			continue
		}
		root, ancestors := searchableRoot(stored, shelf, row)
		result = append(result, SearchableSession{
			ID: row.ID, Title: row.Title, AgentName: row.AgentName, ActivityAt: row.ActivityAt,
			TitleMatch: row.TitleMatch, RootID: root.ID, RootTitle: root.Title, RootActivityAt: root.ActivityAt,
			Ancestors: ancestors, WorkspaceID: row.WorkspaceID, Archived: row.Archived, Later: row.Later,
		})
	}
	return result
}

// searchableRoot climbs the display hierarchy. It returns only a session of the shelf, so that a row
// never shows a parent that the caller did not ask for or cannot read. ancestors has the IDs of the
// complete climb.
func searchableRoot(
	stored *store.SearchableSessions, shelf map[string]*store.SearchableSession, row *store.SearchableSession,
) (root *store.SearchableSession, ancestors []string) {
	root = row
	for id, hops := row.ID, 0; hops < maxCatalogAncestorHops; hops++ {
		id = searchableParent(stored, id)
		if id == "" {
			break
		}
		ancestors = append(ancestors, id)
		if parent := shelf[id]; parent != nil {
			root = parent
		}
	}
	return root, ancestors
}

// searchableParent follows the rules of the list: a fork is top-level, a continuation has the place
// of its first predecessor, and a replaced parent gives its children to its successor.
func searchableParent(stored *store.SearchableSessions, id string) string {
	edge := stored.Edges[id]
	for range maxCatalogAncestorHops {
		if edge.Kind != store.LineageKindContinue {
			break
		}
		edge = stored.Edges[edge.ParentID]
	}
	if edge.Kind.Derived() {
		return ""
	}
	parent := edge.ParentID
	for range maxCatalogAncestorHops {
		successor := stored.Successors[parent]
		if successor == "" {
			break
		}
		parent = successor
	}
	return parent
}

// SearchResultPage reads the rows of a search answer in the order of ids. The scope and the shelves
// of the query apply again, so a session that left them after the search gives no row.
func (m *Manager) SearchResultPage(ctx context.Context, query ListQuery, ids []string) (ListPage, error) {
	if ctx == nil {
		return ListPage{}, fmt.Errorf("%w: context is required", ErrListQueryInvalid)
	}
	normalized, err := normalizeListQuery(query)
	if err != nil {
		return ListPage{}, err
	}
	page := ListPage{Placements: map[string]store.SessionPlacement{}}
	if len(ids) == 0 {
		return page, nil
	}
	reader, ok := m.catalogReadSource().(store.SessionCatalogAncestorReader)
	if !ok {
		return ListPage{}, errors.New("session: catalog row reader is required")
	}
	shelf := normalized.searchShelf()
	infos, excluded := m.activeCatalogSnapshots(ctx, shelf)
	active, activeIDs, live, err := m.projectActiveCatalogRows(ctx, shelf, infos, excluded, nil)
	if err != nil {
		return ListPage{}, err
	}
	durableQuery := sessionCatalogPageQuery(shelf, nil, activeIDs)
	durableQuery.RepositoryKeys, durableQuery.DefaultBranches = m.catalogRepositories(ctx, shelf)
	rows, err := reader.SessionCatalogAncestors(ctx, durableQuery, ids)
	if err != nil {
		return ListPage{}, fmt.Errorf("session: read search result rows: %w", err)
	}
	applyCatalogInstances(rows, shelf.InstanceSignals)
	rows = orderedSearchRows(ids, rows, live)
	page.Sessions, err = m.projectSessionMoves(ctx, m.projectSessionCatalogPage(rows, active), false)
	if err != nil {
		return ListPage{}, err
	}
	page.Placements, err = m.sessionCatalogPlacements(ctx, rows, nil)
	if err != nil {
		return ListPage{}, err
	}
	if err := m.decorateCatalogPage(ctx, shelf, durableQuery, active, live, &page); err != nil {
		return ListPage{}, err
	}
	return page, nil
}

func orderedSearchRows(ids []string, groups ...[]store.SessionInfo) []store.SessionInfo {
	byID := make(map[string]*store.SessionInfo)
	for _, group := range groups {
		for index := range group {
			byID[group[index].ID] = &group[index]
		}
	}
	rows := make([]store.SessionInfo, 0, len(ids))
	for _, id := range ids {
		if row := byID[id]; row != nil {
			rows = append(rows, *row)
		}
	}
	return rows
}
