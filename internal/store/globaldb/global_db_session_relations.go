package globaldb

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

// SessionCatalogRelations reads direct-child aggregates and parent titles for a scoped page.
// Replacement successors count under their display parent. Forks and plain continuations keep their provenance.
func (g *SessionRepo) SessionCatalogRelations(
	ctx context.Context,
	query store.SessionCatalogRelationsQuery,
) (result store.SessionCatalogRelations, err error) {
	if err := g.checkReady(ctx, "session catalog relations"); err != nil {
		return result, err
	}
	if err := query.ReadScope.Validate(); err != nil {
		return result, err
	}
	result.Children = make(map[string]store.SessionBoardCounts)
	result.ParentTitles = make(map[string]string)
	result.ContinuedTreeParents = make(map[store.SessionContinuationSource]string)
	if len(query.SessionIDs) == 0 {
		return result, nil
	}
	if err := g.readContinuedTreeParents(ctx, query, result.ContinuedTreeParents); err != nil {
		return result, err
	}
	displayParentIDs := append([]string(nil), query.ParentIDs...)
	for _, id := range result.ContinuedTreeParents {
		displayParentIDs = append(displayParentIDs, id)
	}
	result.ReplacementParents, err = g.readReplacementDisplayParents(ctx, displayParentIDs)
	if err != nil {
		return result, err
	}
	var pageIDsJSON string
	if len(query.ParentIDs) == 0 && len(query.AnnotatedRootIDs) == 0 {
		var possible bool
		possible, pageIDsJSON, err = g.catalogChildrenPossible(ctx, query.SessionIDs)
		if err != nil || !possible {
			return result, err
		}
	}
	result.Annotated, err = g.readAnnotatedCatalogCounts(ctx, query)
	if err != nil {
		return result, err
	}
	statement, args, err := sessionCatalogRelationsSQL(query, store.FormatTimestamp(g.now()), pageIDsJSON)
	if err != nil {
		return result, err
	}
	// dynamic-sql: scoped page identifiers and active overlay exclusions share catalog filters.
	rows, err := g.queryRead(ctx, statement, args...)
	if err != nil {
		return result, fmt.Errorf("store: query session relations: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close session relations: %w", closeErr))
		}
	}()
	for rows.Next() {
		var id, kind, value string
		var count int
		if err := rows.Scan(&id, &kind, &value, &count); err != nil {
			return result, fmt.Errorf("store: scan session relations: %w", err)
		}
		if kind == "parent" {
			result.ParentTitles[id] = value
			continue
		}
		counts := result.Children[id]
		counts.Add(value, count)
		result.Children[id] = counts
	}
	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("store: iterate session relations: %w", err)
	}
	return result, nil
}

// An edge or replacement hit still requires the full visibility query, which can reuse the page JSON.
func (g *SessionRepo) catalogChildrenPossible(
	ctx context.Context, ids []string,
) (possible bool, pageIDsJSON string, err error) {
	const edges = `EXISTS (SELECT 1 FROM sessions INDEXED BY idx_sessions_parent WHERE parent_session_id = requested)
 OR EXISTS (SELECT 1 FROM session_replacements WHERE child_session_id = requested) LIMIT 1`
	const scalarProbe = "SELECT 1 FROM (SELECT ? AS requested) WHERE " + edges
	const pageProbe = "SELECT 1 FROM (SELECT value AS requested FROM json_each(?)) WHERE " + edges
	statement, arg := scalarProbe, ids[0]
	if len(ids) > 1 {
		encoded, err := json.Marshal(ids)
		if err != nil {
			return false, "", fmt.Errorf("store: encode relation candidates: %w", err)
		}
		pageIDsJSON = string(encoded)
		statement, arg = pageProbe, pageIDsJSON
	}
	// dynamic-sql: detail reads bind a scalar, pages use a single JSON table.
	rows, err := g.queryRead(ctx, statement, arg)
	if err != nil {
		return false, "", fmt.Errorf("store: probe session children: %w", err)
	}
	possible = rows.Next()
	if closeErr := rows.Close(); closeErr != nil {
		err = fmt.Errorf("store: close session children probe: %w", closeErr)
	}
	if readErr := rows.Err(); readErr != nil {
		joinCleanupError(&err, fmt.Errorf("store: read session children probe: %w", readErr))
	}
	return possible, pageIDsJSON, err
}

// Drive board lookups from the hierarchy, even without planner statistics.
// A profile or workspace index can otherwise pull in the entire catalog.
const relationSessions = "sessions INDEXED BY sqlite_autoindex_sessions_1"

func sessionCatalogRelationsSQL(
	query store.SessionCatalogRelationsQuery, now, pageIDsJSON string,
) (string, []any, error) {
	source, sourceArgs, err := sessionCatalogBoardSourceFrom(
		relationSessions,
		query.RepositoryKeys,
		query.DefaultBranches,
	)
	if err != nil {
		return "", nil, err
	}
	if pageIDsJSON == "" {
		children, err := json.Marshal(query.SessionIDs)
		if err != nil {
			return "", nil, fmt.Errorf("store: encode child relation ids: %w", err)
		}
		pageIDsJSON = string(children)
	}
	where, args, err := sessionCatalogPageFilters(store.SessionCatalogPageQuery{
		ReadScope:         query.ReadScope,
		WorkspaceID:       query.WorkspaceID,
		WorkspaceIDs:      query.WorkspaceIDs,
		Archive:           store.SessionArchiveExclude,
		Later:             store.SessionLaterExclude,
		ExcludeIDs:        query.ActiveIDs,
		ExcludeSpawnRoles: store.InternalSpawnRoles(),
	}, now)
	if err != nil {
		return "", nil, err
	}
	where = append(where, "("+sessionCatalogHierarchyChildExpression+" OR EXISTS ("+
		"SELECT 1 FROM session_replacements WHERE child_session_id = sessions.id))")
	combinedArgs := append([]any{pageIDsJSON}, sourceArgs...)
	combinedArgs = append(combinedArgs, args...)
	statement := sessionCatalogDisplayChildrenCTE + store.AppendWhere(
		"SELECT display_parent, 'children', "+sessionCatalogBoardColumnExpression+", COUNT(1)"+
			" FROM catalog_children AS display_child CROSS JOIN "+source+" ON display_child.member = sessions.id",
		where,
	)
	statement += " GROUP BY display_parent, 3"
	if len(query.ParentIDs) == 0 {
		return statement, combinedArgs, nil
	}
	parents, err := json.Marshal(query.ParentIDs)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode parent relation ids: %w", err)
	}
	statement += " UNION ALL "
	parentWhere, parentArgs := store.BuildClauses(
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.SessionWorkspaceClause(query.WorkspaceID),
	)
	parentWhere, parentArgs, err = appendSessionWorkspaceIDsFilter(parentWhere, parentArgs, query.WorkspaceIDs)
	if err != nil {
		return "", nil, err
	}
	parentWhere = append(parentWhere, "id IN (SELECT value FROM json_each(?))")
	statement += store.AppendWhere(
		"SELECT id, 'parent', "+sessionCatalogDisplayTitleExpression+", 0 FROM "+relationSessions,
		parentWhere,
	)
	combinedArgs = append(combinedArgs, parentArgs...)
	combinedArgs = append(combinedArgs, string(parents))
	return statement, combinedArgs, nil
}

// Resolve direct children under visible parents, including the predecessors of those parents.
const sessionCatalogDisplayChildrenCTE = `WITH RECURSIVE display_parents(display_parent, member) AS (
 SELECT value, value FROM json_each(?)
 UNION
 SELECT parents.display_parent, replacement.source_session_id
 FROM display_parents AS parents
 JOIN session_replacements AS replacement ON replacement.child_session_id = parents.member
), catalog_children(display_parent, member) AS (
 SELECT parents.display_parent, child.id FROM display_parents AS parents
 CROSS JOIN sessions AS child INDEXED BY idx_sessions_parent ON child.parent_session_id = parents.member
 WHERE child.lineage_kind NOT IN ('continue', 'fork')
 UNION
 SELECT children.display_parent, child.id FROM catalog_children AS children
 CROSS JOIN sessions AS child INDEXED BY idx_sessions_parent ON child.parent_session_id = children.member
 WHERE child.lineage_kind = 'continue'
) `

func (g *SessionRepo) readReplacementDisplayParents(
	ctx context.Context, parentIDs []string,
) (map[string]string, error) {
	result := make(map[string]string)
	if len(parentIDs) == 0 {
		return result, nil
	}
	ids, err := json.Marshal(parentIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode replacement parent IDs: %w", err)
	}
	rows, err := g.readQueries.ListReplacementDisplayParents(ctx, string(ids))
	if err != nil {
		return nil, fmt.Errorf("store: read replacement parents: %w", err)
	}
	for _, row := range rows {
		result[row.SourceID] = row.SuccessorID
	}
	return result, nil
}

// UNION visits each predecessor once per scoped source. Repeating an edge
// terminates a malformed cycle without cutting off a valid long chain.
// Only a deleted continuation can supply a missing predecessor. A fork
// and a top-level origin have no hierarchy parent.
var sessionContinuedTreeParentsQuery = fmt.Sprintf(
	`WITH RECURSIVE continuation_chain(source_id,current_id,ws,profile) AS (
 SELECT value->>'ID',value->>'ID',value->>'WorkspaceID',value->>'ProfileID' FROM json_each(?)
 UNION
 SELECT chain.source_id, COALESCE(predecessor.parent_session_id, receipt.source_session_id), chain.ws, chain.profile
 FROM continuation_chain AS chain
 LEFT JOIN sessions AS predecessor INDEXED BY sqlite_autoindex_sessions_1 ON predecessor.id = chain.current_id
 LEFT JOIN session_derivations AS receipt
  ON predecessor.id IS NULL AND receipt.child_session_id = chain.current_id AND receipt.kind = '%[1]s'
  AND receipt.child_deleted_at IS NOT NULL AND receipt.workspace_id=chain.ws AND receipt.profile_id=chain.profile
 WHERE (predecessor.lineage_kind = '%[1]s' AND COALESCE(predecessor.parent_session_id, '') <> ''
        AND predecessor.workspace_id=chain.ws AND predecessor.profile_id=chain.profile)
    OR (predecessor.id IS NULL AND COALESCE(receipt.source_session_id, '') <> '')
)
SELECT chain.source_id, chain.ws, chain.profile, origin.parent_session_id
FROM continuation_chain AS chain
CROSS JOIN sessions AS origin INDEXED BY sqlite_autoindex_sessions_1 ON origin.id = chain.current_id
JOIN sessions AS parent ON parent.id=origin.parent_session_id AND parent.workspace_id=chain.ws
  AND parent.profile_id=chain.profile
WHERE origin.workspace_id=chain.ws AND origin.profile_id=chain.profile
 AND COALESCE(origin.parent_session_id, '') <> ''
 AND origin.lineage_kind NOT IN ('%[1]s', '%[2]s')`,
	store.LineageKindContinue,
	store.LineageKindFork,
)

// readContinuedTreeParents resolves the tree position each continued source stands in for.
// Only identifiers cross the read: a parent outside the caller's page or scope stays unrendered.
func (g *SessionRepo) readContinuedTreeParents(
	ctx context.Context,
	query store.SessionCatalogRelationsQuery,
	treeParents map[store.SessionContinuationSource]string,
) (err error) {
	sources := make([]store.SessionContinuationSource, 0, len(query.ContinuedSources))
	for _, source := range query.ContinuedSources {
		workspace := labelWorkspace(source.WorkspaceID)
		if query.ReadScope.Matches(source.ProfileID) &&
			(query.WorkspaceID == "" || query.WorkspaceID == workspace) &&
			(len(query.WorkspaceIDs) == 0 || slices.Contains(query.WorkspaceIDs, workspace)) {
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 {
		return nil
	}
	encoded, err := json.Marshal(sources)
	if err != nil {
		return fmt.Errorf("store: encode continued source ids: %w", err)
	}
	// dynamic-sql: a recursive lineage walk over a variable source set has no static sqlc shape.
	rows, err := g.queryRead(ctx, sessionContinuedTreeParentsQuery, string(encoded))
	if err != nil {
		return fmt.Errorf("store: query continued tree parents: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close continued tree parents: %w", closeErr))
		}
	}()
	for rows.Next() {
		var source store.SessionContinuationSource
		var parentID string
		if err := rows.Scan(&source.ID, &source.WorkspaceID, &source.ProfileID, &parentID); err != nil {
			return fmt.Errorf("store: scan continued tree parents: %w", err)
		}
		treeParents[source] = parentID
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate continued tree parents: %w", err)
	}
	return nil
}
