package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"math"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.SearchableSessionReader = (*SessionRepo)(nil)

// SearchableSessions reads every session of the scope with one snapshot. It has no limit, because a
// text search must know the complete permitted set before it cuts its candidates.
func (g *SessionRepo) SearchableSessions(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
) (result store.SearchableSessions, err error) {
	if err := g.checkReady(ctx, "read searchable sessions"); err != nil {
		return result, err
	}
	if err := query.Validate(); err != nil {
		return result, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, fmt.Errorf("store: begin searchable session read: %w", err)
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "searchable sessions")) }()
	now := store.FormatTimestamp(g.now())
	if needsCatalogOverlayMains(&query) {
		result.OverlayMains, err = readCatalogOverlayMains(ctx, tx, query.ExcludeIDs)
		if err != nil {
			return result, err
		}
	}
	result.Sessions, err = readSearchShelf(ctx, tx, query.SearchShelf(), now)
	if err != nil {
		return result, err
	}
	if err := readSearchNames(ctx, tx, &result); err != nil {
		return result, err
	}
	if query.Labels.Enabled() && query.Labels.Scoped() {
		result.LabelMembers, err = readSearchLabelMembers(ctx, tx, query, now)
		if err != nil {
			return result, err
		}
	}
	if err := markSearchableSessions(ctx, tx, query, now, &result); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func readSearchShelf(
	ctx context.Context, tx *sql.Tx, shelf store.SessionCatalogPageQuery, now string,
) (sessions []store.SearchableSession, err error) {
	where, args, err := sessionCatalogPageFilters(shelf, now)
	if err != nil {
		return nil, err
	}
	statement := store.AppendWhere("SELECT id, "+sessionCatalogDisplayTitleExpression+", agent_name, "+
		catalogPageActivity(shelf)+
		", workspace_id, archived_at IS NOT NULL, parked_at IS NOT NULL FROM sessions", where)
	// dynamic-sql: the scope, the shelves and the live exclusions alter the predicates.
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query searchable sessions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "searchable sessions") }()
	for rows.Next() {
		var session store.SearchableSession
		var activity string
		if err := rows.Scan(
			&session.ID, &session.Title, &session.AgentName, &activity,
			&session.WorkspaceID, &session.Archived, &session.Later,
		); err != nil {
			return nil, fmt.Errorf("store: scan searchable session: %w", err)
		}
		session.ActivityAt, err = store.ParseTimestamp(activity)
		if err != nil {
			return nil, fmt.Errorf("store: parse activity of session %q: %w", session.ID, err)
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate searchable sessions: %w", err)
	}
	return sessions, nil
}

// readSearchNames reads the thread links and the project names of the same snapshot.
func readSearchNames(ctx context.Context, tx *sql.Tx, result *store.SearchableSessions) error {
	queries := sqlcgen.New(tx)
	projects, err := queries.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("store: read project names: %w", err)
	}
	result.ProjectNames = make(map[string]string, len(projects))
	for index := range projects {
		result.ProjectNames[projects[index].ID] = projects[index].Name
	}
	edges, err := queries.ListSessionThreadEdges(ctx)
	if err != nil {
		return fmt.Errorf("store: read session thread edges: %w", err)
	}
	result.Edges = make(map[string]store.SessionThreadEdge, len(edges))
	for _, edge := range edges {
		result.Edges[edge.ID] = store.SessionThreadEdge{ParentID: edge.ParentID, Kind: store.LineageKind(edge.Kind)}
	}
	replacements, err := queries.ListSessionReplacements(ctx)
	if err != nil {
		return fmt.Errorf("store: read session replacements: %w", err)
	}
	result.Successors = make(map[string]string, len(replacements))
	for _, replacement := range replacements {
		result.Successors[replacement.SourceSessionID] = replacement.ChildSessionID
	}
	return nil
}

// markSearchableSessions reads each narrower population only when the query has one.
func markSearchableSessions(
	ctx context.Context,
	tx *sql.Tx,
	query store.SessionCatalogPageQuery,
	now string,
	result *store.SearchableSessions,
) error {
	query.Labels = nil
	narrowed := query
	narrowed.Search = ""
	var permitted, titles map[string]struct{}
	var err error
	facets := query.Facets
	if len(query.Badges) > 0 || query.AgentName != "" ||
		facets != nil && len(facets.Kinds)+len(facets.Agents)+len(facets.Models) > 0 {
		if permitted, err = readCatalogSessionIDs(ctx, tx, narrowed, now); err != nil {
			return err
		}
	}
	if query.Search != "" {
		if titles, err = readCatalogSessionIDs(ctx, tx, query, now); err != nil {
			return err
		}
	}
	for index := range result.Sessions {
		session := &result.Sessions[index]
		session.Permitted = inSearchSet(permitted, session.ID) && inSearchSet(result.LabelMembers, session.ID)
		_, matches := titles[session.ID]
		session.TitleMatch = session.Permitted && matches
	}
	return nil
}

// inSearchSet treats a nil set as no restriction.
func inSearchSet(set map[string]struct{}, id string) bool {
	_, ok := set[id]
	return ok || set == nil
}

func readCatalogSessionIDs(
	ctx context.Context, tx *sql.Tx, query store.SessionCatalogPageQuery, now string,
) (ids map[string]struct{}, err error) {
	where, args, err := sessionCatalogPageFilters(query, now)
	if err != nil {
		return nil, err
	}
	source, sourceArgs, err := sessionCatalogPageSource(query)
	if err != nil {
		return nil, err
	}
	// dynamic-sql: use the same instance projection and filters as the catalog page.
	rows, err := tx.QueryContext(
		ctx,
		store.AppendWhere("SELECT id FROM "+source, where),
		append(sourceArgs, args...)...)
	if err != nil {
		return nil, fmt.Errorf("store: query searchable session IDs: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "searchable session IDs") }()
	ids = make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan searchable session ID: %w", err)
		}
		ids[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate searchable session IDs: %w", err)
	}
	return ids, nil
}

// readSearchLabelMembers uses the label relation of the session list, so that both reads select the
// same sessions. The facets and the words apply outside of it.
func readSearchLabelMembers(
	ctx context.Context, tx *sql.Tx, query store.SessionCatalogPageQuery, now string,
) (members map[string]struct{}, err error) {
	shelf := query.SearchShelf()
	shelf.Labels, shelf.Overlay = query.Labels, catalogOverlay(query.Overlay)
	shelf.Limit = math.MaxInt32
	filter, err := buildLabelFilter(ctx, tx, &shelf)
	if err != nil {
		return nil, err
	}
	rows, err := filter.matchingRows(ctx, tx, shelf, now)
	if err != nil {
		return nil, fmt.Errorf("store: query labeled searchable sessions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "labeled searchable sessions") }()
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("store: read labeled session columns: %w", err)
	}
	var id string
	var cyclic bool
	var order int
	values := make([]any, len(columns))
	for index := range values {
		values[index] = new(any)
	}
	values[0], values[len(values)-2], values[len(values)-1] = &id, &cyclic, &order
	members = make(map[string]struct{})
	for rows.Next() {
		if err := rows.Scan(values...); err != nil {
			return nil, fmt.Errorf("store: scan labeled searchable session: %w", err)
		}
		// The first row has the totals of the relation.
		if order != 0 {
			members[id] = struct{}{}
		} else if cyclic {
			return nil, errLabelCycle
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate labeled searchable sessions: %w", err)
	}
	return members, nil
}
