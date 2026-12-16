package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// The walk only bounds candidates. The display graph still decides ownership,
// visibility, continuation and replacement semantics. UNION stops cycles.
const labelAncestorsSQL = `
 UNION SELECT s.parent_session_id,w.workspace_id,w.profile_id
 FROM needed w JOIN sessions s ON s.id=w.id AND s.workspace_id=w.workspace_id AND s.profile_id=w.profile_id
 WHERE s.parent_session_id IS NOT NULL
 UNION SELECT d.source_session_id,w.workspace_id,w.profile_id
 FROM needed w JOIN session_derivations d ON d.child_session_id=w.id
  AND d.workspace_id=w.workspace_id AND d.profile_id=w.profile_id
 WHERE d.kind='continue' AND d.child_deleted_at IS NOT NULL
 UNION SELECT r.child_session_id,w.workspace_id,w.profile_id
 FROM needed w JOIN session_replacements r ON r.source_session_id=w.id
 JOIN sessions target ON target.id=r.child_session_id
  AND target.workspace_id=w.workspace_id AND target.profile_id=w.profile_id`

const labelDescendantsSQL = `
 UNION SELECT s.id,w.workspace_id,w.profile_id
 FROM needed w JOIN sessions s ON s.parent_session_id=w.id
  AND s.workspace_id=w.workspace_id AND s.profile_id=w.profile_id
 UNION SELECT d.child_session_id,w.workspace_id,w.profile_id
 FROM needed w JOIN session_derivations d ON d.source_session_id=w.id
  AND d.workspace_id=w.workspace_id AND d.profile_id=w.profile_id
 WHERE d.kind='continue' AND d.child_deleted_at IS NOT NULL
 UNION SELECT r.source_session_id,w.workspace_id,w.profile_id
 FROM needed w JOIN session_replacements r ON r.child_session_id=w.id
 JOIN sessions target ON target.id=r.source_session_id
  AND target.workspace_id=w.workspace_id AND target.profile_id=w.profile_id`

type labelEdgeFilter struct {
	ids     string
	seeds   string
	args    []any
	descend bool
}

func (filter labelEdgeFilter) walk(where []string, args []any) (string, []any) {
	if filter.seeds == "" {
		return "", nil
	}
	sql := "WITH RECURSIVE seeds(id) AS (" + filter.seeds + "), needed(id,workspace_id,profile_id) AS (" +
		store.AppendWhere(
			"SELECT id,workspace_id,profile_id FROM sessions",
			append(where, "id IN (SELECT id FROM seeds)"),
		) +
		" UNION " + store.AppendWhere(
		"SELECT child_session_id,workspace_id,profile_id FROM session_derivations",
		append(
			where,
			"child_session_id IN (SELECT id FROM seeds) AND kind='continue' AND child_deleted_at IS NOT NULL",
		),
	) +
		labelAncestorsSQL
	if filter.descend {
		sql += labelDescendantsSQL
	}
	return sql + ") ", slices.Concat(filter.args, args, args)
}

// Use the covering index for the family probe and for checks correlated
// with a single cyclic path, even when a label covers most of the profile.
const assignedLabelSeeds = `SELECT session_id FROM session_label_assignments INDEXED BY idx_session_label_assignments
 WHERE profile_id=? AND label_id IN (SELECT value FROM json_each(?))`

// Only assignments to these labels can supply an owner. Live rows expand the
// graph needed for projection, but do not expand this set of assignments.
func (f *labelFilter) seedLabels() []string {
	if bucket := f.query.Bucket; bucket != "" && bucket != store.LabelNone {
		return []string{bucket}
	}
	return f.query.Positive
}

func (f *labelFilter) edgeFilter(q *store.SessionCatalogPageQuery, candidates bool) (labelEdgeFilter, error) {
	ids := f.seedLabels()
	if candidates && len(ids) == 0 {
		return labelEdgeFilter{}, nil
	}
	live := make([]string, 0, 2*len(q.Overlay.LabelLive))
	for _, v := range q.Overlay.LabelLive {
		live = append(live, v.ID)
		if v.Parent != "" {
			live = append(live, v.Parent)
		}
	}
	raw, err := json.Marshal(live)
	if err != nil {
		return labelEdgeFilter{}, err
	}
	filter := labelEdgeFilter{seeds: "SELECT value FROM json_each(?)", args: []any{string(raw)}}
	if !candidates {
		return filter, nil
	}
	// A positive set or a concrete bucket supplies a necessary condition.
	// Use the profile/label index before loading any assignment details.
	values, err := json.Marshal(ids)
	if err != nil {
		return labelEdgeFilter{}, err
	}
	filter.seeds += " UNION " + assignedLabelSeeds
	filter.descend = true
	filter.args = append(filter.args, q.ReadScope.ProfileID, string(values))
	return filter, nil
}

// Keep small indexed families selective. If the walk exceeds one batch,
// discard the hint and let the scoped SQL relation resolve all owners.
// The probe never truncates membership and stays in the page transaction.
func (f *labelFilter) selectCandidates(
	ctx context.Context,
	tx globalSQLExecutor,
	q *store.SessionCatalogPageQuery,
) error {
	filter, err := f.edgeFilter(q, true)
	if err != nil || filter.seeds == "" {
		return err
	}
	where, args, err := labelEdgeScope(*q)
	if err != nil {
		return err
	}
	prefix, bindings := filter.walk(where, args)
	const batch = 64
	// dynamic-sql: bounded probe of the same scoped lineage walk used for projections.
	return tx.QueryRowContext(ctx, prefix+`SELECT CASE WHEN COUNT(*) > ? THEN '' ELSE json_group_array(id) END
 FROM (SELECT id FROM needed LIMIT ?)`, append(bindings, batch, batch+1)...).Scan(&f.candidates)
}

func (f *labelFilter) projectPageRows(
	ctx context.Context,
	tx globalSQLExecutor,
	q store.SessionCatalogPageQuery,
	ids []string,
	page *store.SessionCatalogPage,
) error {
	// Fetch only selected paths from the same snapshot used for ranking.
	var missing []string
	for _, id := range ids {
		if f.graph[id] == nil {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		raw, err := json.Marshal(missing)
		if err != nil {
			return err
		}
		extra, err := readScopedLabelGraph(ctx, tx, q, q.Overlay.LabelHidden, labelEdgeFilter{
			seeds: "SELECT value FROM json_each(?)", args: []any{string(raw)},
		})
		if err != nil {
			return err
		}
		for id, e := range extra {
			if f.graph[id] == nil {
				f.graph[id] = e
			}
		}
	}
	roots := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		root, err := f.graph.resolve(id)
		if err != nil {
			return err
		}
		if !f.projectRows && (root == "" || page.Labels.Members[id].RootID != root) {
			return errors.New("inconsistent label owner for selected member")
		}
		if root != "" && !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	values, err := labelSelections(ctx, sqlcgen.New(tx), roots)
	if err != nil {
		return err
	}
	f.values = values
	for _, root := range roots {
		if key := f.winners[root]; key != nil {
			created := key.CreatedAt
			*key = *f.sortKey(root, values[root])
			key.CreatedAt = created
		}
	}
	for _, id := range ids {
		f.projectPath(id, &page.Labels)
	}
	return nil
}

func (f *labelFilter) projectPath(id string, p *store.LabelPage) {
	p.Members[id] = f.projection(id)
	for e := f.graph[id]; e != nil && e.parent != "" && e.root != ""; e = f.graph[e.parent] {
		if _, ok := p.Members[e.parent]; ok {
			break
		}
		p.Members[e.parent] = f.projection(e.parent)
	}
}

// An indexed batch can also contain live members outside the selection.
// On a cycle, check only the affected seeds before preparing ranks or facets.
func (f *labelFilter) prepareCandidateOwners(
	ctx context.Context, tx globalSQLExecutor, q store.SessionCatalogPageQuery,
) error {
	if f.candidates == "" {
		return nil
	}
	owners := make(map[string]string, len(f.graph))
	for id := range f.graph {
		root, err := f.graph.resolve(id)
		if errors.Is(err, errLabelCycle) {
			return f.checkCyclicSeeds(ctx, tx, q)
		}
		if err != nil {
			return err
		}
		if root != "" {
			owners[id] = root
		}
	}
	raw, err := json.Marshal(owners)
	if err != nil {
		return err
	}
	f.owners = string(raw)
	return nil
}

func (f *labelFilter) checkCyclicSeeds(
	ctx context.Context, tx globalSQLExecutor, q store.SessionCatalogPageQuery,
) error {
	relation, args, err := f.walkOwners(q)
	if err != nil {
		return err
	}
	var cyclic bool
	statement := "WITH RECURSIVE " + relation + " SELECT " + labelCycleSQL
	// dynamic-sql: same scoped owner walk used by membership and facets.
	if err := tx.QueryRowContext(ctx, statement, args...).Scan(&cyclic); err != nil {
		return err
	}
	if cyclic {
		return errLabelCycle
	}
	return nil
}
