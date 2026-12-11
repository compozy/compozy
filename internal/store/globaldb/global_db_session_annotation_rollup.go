package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

func (g *SessionRepo) readAnnotatedCatalogCounts(
	ctx context.Context,
	query store.SessionCatalogRelationsQuery,
) (counts map[string]store.SessionBoardCounts, err error) {
	if len(query.AnnotatedRootIDs) == 0 {
		return nil, nil
	}
	statement, args, err := annotatedCatalogCountsSQL(query)
	if err != nil {
		return nil, err
	}
	// dynamic-sql: catalog scope and repository joins determine the recursive rollup's population and columns.
	rows, err := g.queryRead(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query annotated session counts: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinCleanupError(&err, fmt.Errorf("store: close annotated session counts: %w", closeErr))
		}
	}()
	counts = make(map[string]store.SessionBoardCounts, len(query.AnnotatedRootIDs))
	for rows.Next() {
		var id, column string
		var n int
		if err := rows.Scan(&id, &column, &n); err != nil {
			return nil, fmt.Errorf("store: scan annotated session counts: %w", err)
		}
		total := counts[id]
		total.Add(column, n)
		counts[id] = total
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate annotated session counts: %w", err)
	}
	return counts, nil
}

func annotatedCatalogCountsSQL(query store.SessionCatalogRelationsQuery) (string, []any, error) {
	roots, err := json.Marshal(query.AnnotatedRootIDs)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode annotated root IDs: %w", err)
	}
	live, err := json.Marshal(query.ActiveColumns)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode live session columns: %w", err)
	}
	where, args := store.BuildClauses(
		store.ReadScopeClause("profile_id", query.ReadScope),
		store.SessionWorkspaceClause(query.WorkspaceID),
	)
	where, args, err = appendSessionWorkspaceIDsFilter(where, args, query.WorkspaceIDs)
	if err != nil {
		return "", nil, err
	}
	where = append(where, "annotation_namespace IS NOT NULL", "id IN (SELECT value FROM json_each(?))")
	targets := store.AppendWhere(`SELECT id AS root_id, profile_id, workspace_id,
		annotation_namespace AS owner, annotation_key AS group_key FROM `+relationSessions, where)
	board, boardArgs, err := sessionCatalogBoardSourceFrom(
		relationSessions,
		query.RepositoryKeys,
		query.DefaultBranches,
	)
	if err != nil {
		return "", nil, err
	}
	// Carry group identity through unannotated intermediates instead of joining
	// every descendant back to targets. UNION still breaks cycles. Materialize
	// just the two bucket fields so filtering live shadows never repeats board work.
	statement := fmt.Sprintf(`
WITH RECURSIVE targets AS MATERIALIZED (%s),
walk(root_id, member_id, profile_id, workspace_id, owner, group_key) AS (
 SELECT root_id, root_id, profile_id, workspace_id, owner, group_key FROM targets
 UNION
 SELECT walk.root_id, child.id, walk.profile_id, walk.workspace_id, walk.owner, walk.group_key
 FROM walk JOIN sessions AS child INDEXED BY idx_sessions_parent ON child.parent_session_id = walk.member_id
 AND child.profile_id = walk.profile_id AND child.workspace_id = walk.workspace_id
 WHERE child.lineage_kind NOT IN ('%s', '%s', '%s')
), buckets AS MATERIALIZED (
 SELECT walk.root_id, COALESCE(json_extract(?, '$.' || json_quote(sessions.id)), %s) AS bucket
 FROM walk CROSS JOIN %s ON sessions.id = walk.member_id
 WHERE walk.member_id <> walk.root_id AND annotation_namespace = walk.owner AND annotation_key = walk.group_key
 AND archived_at IS NULL AND parked_at IS NULL AND session_type <> 'triage' AND COALESCE(spawn_role, '') <> 'auto-title'
 AND %s
)
SELECT root_id, '', 0 FROM targets
UNION ALL
SELECT root_id, bucket, COUNT(1) FROM buckets WHERE bucket <> '' GROUP BY root_id, bucket`,
		targets, store.LineageKindContinue, store.LineageKindFork, store.LineageKindSide,
		sessionCatalogBoardColumnExpression, board, sessionSideVisible,
	)
	return statement, append(append(args, string(roots), string(live)), boardArgs...), nil
}
