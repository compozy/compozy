package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var errLabelCycle = errors.New("cyclic label hierarchy")

type labelEdge struct {
	id, workspace, profile, source, kind, successor, revision string
	parent, root                                              string
	receipt, blocked, childOnly, liveOnly                     bool
	resolving, resolved                                       bool
	resolveErr                                                error
}
type labelGraph map[string]*labelEdge

// The scope applies to each edge, including tombstones used to bridge a continued child.
func readLabelGraph(
	ctx context.Context,
	exec globalSQLExecutor,
	q store.SessionCatalogPageQuery,
	hidden []string,
) (labelGraph, error) {
	return readScopedLabelGraph(ctx, exec, q, hidden, labelEdgeFilter{})
}

func labelEdgeScope(q store.SessionCatalogPageQuery) ([]string, []any, error) {
	where, args := store.BuildClauses(
		store.ReadScopeClause("profile_id", q.ReadScope),
		store.SessionWorkspaceClause(q.WorkspaceID),
	)
	scope := q
	if q.Facets != nil {
		scope.Facets = &store.SessionListFacets{
			WorkspaceMatch:    q.Facets.WorkspaceMatch,
			WorkspaceScopeIDs: q.Facets.WorkspaceScopeIDs,
		}
	}
	return appendSessionCatalogListFacets(where, args, &scope)
}

func labelEdgesSQL(q store.SessionCatalogPageQuery, filter labelEdgeFilter) (string, []any, error) {
	where, args, err := labelEdgeScope(q)
	if err != nil {
		return "", nil, err
	}
	prefix, bindings := filter.walk(where, args)
	edgeWhere := slices.Clip(where)
	receiptWhere := append(slices.Clone(where), "kind='continue' AND child_deleted_at IS NOT NULL")
	if filter.ids != "" {
		edgeWhere = append(edgeWhere, "id IN (SELECT value FROM json_each(?))")
		receiptWhere = append(receiptWhere, "child_session_id IN (SELECT value FROM json_each(?))")
		args = append(args, filter.ids)
	} else if prefix != "" {
		edgeWhere = append(edgeWhere, "(id,workspace_id,profile_id) IN (SELECT * FROM needed)")
		receiptWhere = append(receiptWhere, "(child_session_id,workspace_id,profile_id) IN (SELECT * FROM needed)")
	}
	structural := store.AppendWhere(`SELECT id,workspace_id,profile_id,COALESCE(parent_session_id,''),lineage_kind,
 COALESCE((SELECT child_session_id FROM session_replacements WHERE source_session_id=sessions.id),''),
 COALESCE((SELECT revision FROM session_label_state WHERE session_id=sessions.id),0),0,
 session_type='triage' OR NOT (`+sessionSideVisible+`) OR NOT `+sessionCatalogVisibleMove+` OR `+sessionCatalogVerdictOnlyExpression+`
 OR lower(trim(COALESCE(spawn_role,''))) IN ('auto-title', 'action-review', 'background'), COALESCE(spawn_role,'')='subagent' OR `+sessionCatalogAutomationRunExpression+` FROM sessions`, edgeWhere)
	receipts := store.AppendWhere(
		`SELECT child_session_id,workspace_id,profile_id,source_session_id,kind,'',0,1,0,0 FROM session_derivations`,
		receiptWhere,
	)
	return prefix + structural + " UNION ALL " + receipts, slices.Concat(bindings, args, args), nil
}

func readScopedLabelGraph(
	ctx context.Context,
	exec globalSQLExecutor,
	q store.SessionCatalogPageQuery,
	hidden []string,
	filter labelEdgeFilter,
) (graph labelGraph, err error) {
	statement, bindings, err := labelEdgesSQL(q, filter)
	if err != nil {
		return nil, err
	}
	// dynamic-sql: project and profile restrictions apply to sessions and receipts alike.
	rows, err := exec.QueryContext(ctx, statement, bindings...)
	if err != nil {
		return nil, fmt.Errorf("label edges: %w", err)
	}
	defer func() { joinCleanupError(&err, rows.Close()) }()
	graph = make(labelGraph)
	for rows.Next() {
		e := &labelEdge{}
		var rev int64
		if err := rows.Scan(
			&e.id,
			&e.workspace,
			&e.profile,
			&e.source,
			&e.kind,
			&e.successor,
			&rev,
			&e.receipt,
			&e.blocked,
			&e.childOnly,
		); err != nil {
			return nil, err
		}
		if _, ok := graph[e.id]; ok {
			return nil, errors.New("ambiguous label edge")
		}
		e.revision = "r" + strconv.FormatInt(rev, 10)
		graph[e.id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range hidden {
		if e := graph[id]; e != nil {
			e.blocked = true
		}
	}
	return graph, nil
}
func (g labelGraph) within(from *labelEdge, id string) *labelEdge {
	e := g[id]
	if e == nil || e.workspace != from.workspace || e.profile != from.profile || e.blocked {
		return nil
	}
	return e
}
func (g labelGraph) resolve(id string) (root string, err error) {
	e := g[id]
	if e == nil || e.blocked || e.receipt || e.successor != "" {
		return "", nil
	}
	if e.resolved {
		return e.root, e.resolveErr
	}
	if e.resolving {
		return "", errLabelCycle
	}
	e.resolving = true
	// A failed walk must remain an error when another member reaches it.
	defer func() {
		e.resolving = false
		e.resolved = true
		e.resolveErr = err
	}()
	origin := e
	for hops := 0; origin.kind == "continue"; hops++ {
		if hops >= len(g) {
			return "", fmt.Errorf("%w: cyclic continuation", errLabelCycle)
		}
		origin = g.within(e, origin.source)
		if origin == nil {
			return "", nil
		}
	}
	if origin.kind == "fork" || origin.source == "" {
		if !e.childOnly {
			e.root = id
		}
		return e.root, nil
	}
	parent := g.within(e, origin.source)
	for hops := 0; parent != nil && parent.successor != ""; hops++ {
		if hops >= len(g) {
			return "", fmt.Errorf("%w: cyclic replacement", errLabelCycle)
		}
		parent = g.within(e, parent.successor)
	}
	if parent == nil {
		return "", nil
	}
	e.parent = parent.id
	e.root, err = g.resolve(e.parent)
	return e.root, err
}
func labelWorkspace(id string) string {
	if id == "" {
		return workspaceaccess.UserSelector
	}
	return id
}
func labelSelections(ctx context.Context, q *sqlcgen.Queries, ids []string) (map[string][]store.SessionLabel, error) {
	b, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.ReadSelectedLabels(ctx, string(b))
	if err != nil {
		return nil, err
	}
	result := map[string][]store.SessionLabel{}
	for _, row := range rows {
		l := labelDefinition(
			sqlcgen.SessionLabel{
				ID:         row.ID,
				Name:       row.Name,
				NameKey:    row.NameKey,
				Color:      row.Color,
				GroupID:    row.GroupID,
				Position:   row.Position,
				ArchivedAt: row.ArchivedAt,
			},
		)
		result[row.SessionID] = append(result[row.SessionID], l)
	}
	return result, nil
}

func labelLineageRoots(
	ctx context.Context,
	exec globalSQLExecutor,
	workspace string,
	updates []sqlcgen.UpdateSessionLineageHierarchyParams,
) (map[string]bool, error) {
	graph, err := readLabelGraph(
		ctx,
		exec,
		store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: labelWorkspace(workspace),
		},
		nil,
	)
	if err != nil {
		return nil, err
	}
	roots := map[string]bool{}
	for _, v := range updates {
		id, err := graph.resolve(v.ID)
		if err != nil {
			return nil, err
		}
		roots[v.ID] = id == v.ID
	}
	return roots, nil
}

func reconcileLabelLineage(
	ctx context.Context,
	exec globalSQLExecutor,
	workspace string,
	updates []sqlcgen.UpdateSessionLineageHierarchyParams,
	before map[string]bool,
) error {
	after, err := labelLineageRoots(ctx, exec, workspace, updates)
	if err != nil {
		return err
	}
	q := sqlcgen.New(exec)
	for id, root := range after {
		if root == before[id] {
			continue
		}
		if err := q.AdvanceRootRevision(ctx, id); err != nil {
			return err
		}
		copyValues, clearValues := q.SuspendRootSelection, q.ClearRootSelection
		if root {
			copyValues, clearValues = q.ResumeRootSelection, q.ClearRootSnapshot
		}
		if err := copyValues(ctx, id); err != nil {
			return err
		}
		if err := clearValues(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
