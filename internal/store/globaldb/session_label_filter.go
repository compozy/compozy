package globaldb

import (
	"cmp"
	"context"
	"slices"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type labelFilter struct {
	projectRows bool
	sqlOwners   bool
	query       store.LabelQuery
	catalog     labelCatalog
	graph       labelGraph
	values      map[string][]store.SessionLabel
	sets        map[string][]string
	order       map[string]int
	eligible    map[string]bool
	winners     map[string]*store.SessionLabelSortKey
}

func filterLiveLabelKinds(
	ctx context.Context,
	tx globalSQLExecutor,
	q *store.SessionCatalogPageQuery,
) (map[string]store.SessionCatalogMainOwner, error) {
	if !needsCatalogOverlayMains(q) {
		return nil, nil
	}
	mains, err := readCatalogOverlayMains(ctx, tx, q.ExcludeIDs)
	if err != nil {
		return nil, err
	}
	q.LabelLive = slices.Clone(q.LabelLive)
	for i := range q.LabelLive {
		v := &q.LabelLive[i]
		kind := v.CatalogKind
		if owner, ok := mains[v.ID]; ok && kind != store.SessionKindSubagent && v.Profile == owner.ProfileID &&
			v.Workspace == owner.WorkspaceID {
			kind = store.SessionKindAlwaysOn
		}
		v.Match = v.Match && q.Facets.MatchesKind(kind)
	}
	return mains, nil
}

func buildLabelFilter(
	ctx context.Context,
	tx globalSQLExecutor,
	q *store.SessionCatalogPageQuery,
	page bool,
) (*labelFilter, error) {
	if err := q.Labels.Normalize(q.Sort, q.ReadScope, q.Pinned); err != nil {
		return nil, err
	}
	f := &labelFilter{
		query:    q.Labels,
		sets:     map[string][]string{},
		order:    map[string]int{},
		eligible: map[string]bool{},
		winners:  map[string]*store.SessionLabelSortKey{},
	}
	sqlq := sqlcgen.New(tx)
	if !q.ReadScope.AllProfiles {
		c, err := readDefinitions(ctx, sqlq, q.ReadScope.ProfileID, true)
		if err != nil {
			return nil, err
		}
		f.catalog = c
		if q.After != nil && q.After.LabelVersion != c.version() {
			return nil, listcursor.ErrInvalid
		}
		if err = f.validate(ctx); err != nil {
			return nil, err
		}
	}
	f.projectRows = page && !q.Labels.Scoped() && q.Labels.View != "threads" && q.Sort != "pinned"
	// Broad populations have no selective index seed. Resolve them in SQLite
	// so only the selected page and its owner paths cross the driver boundary.
	f.sqlOwners = page && (q.Labels.Scoped() || q.Labels.View == "threads") &&
		len(q.Labels.Positive) == 0 && (q.Labels.Bucket == "" || q.Labels.Bucket == "none")
	if (f.projectRows || f.sqlOwners) && len(q.LabelLive) == 0 {
		f.graph = labelGraph{}
		return f, nil
	}
	filter, err := f.edgeFilter(q)
	if err != nil {
		return nil, err
	}
	graph, err := readScopedLabelGraph(ctx, tx, *q, q.LabelHidden, filter)
	if err != nil {
		return nil, err
	}
	f.graph = graph
	for _, v := range q.LabelLive {
		if v.Blocked {
			if e := graph[v.ID]; e != nil && e.successor == "" {
				e.blocked = true
			}
			continue
		}
		if e := graph[v.ID]; e != nil {
			if e.profile != v.Profile || e.workspace != v.Workspace {
				e.blocked = true
			}
			continue
		}
		if q.ReadScope.Matches(v.Profile) && (q.WorkspaceID == "" || q.WorkspaceID == labelWorkspace(v.Workspace)) {
			graph[v.ID] = &labelEdge{
				id:        v.ID,
				source:    v.Parent,
				profile:   v.Profile,
				workspace: v.Workspace,
				kind:      v.Kind,
				childOnly: v.ChildOnly,
				liveOnly:  true,
				revision:  "r0",
			}
		}
	}
	for _, id := range q.LabelHidden {
		if e := graph[id]; e != nil {
			e.blocked = true
		}
	}
	roots := []string{}
	for id := range graph {
		root, err := graph.resolve(id)
		if err != nil {
			return nil, err
		}
		if root == id {
			roots = append(roots, id)
		}
	}
	if f.projectRows || f.sqlOwners {
		// Only live hits require early membership. Durable rows use the same
		// visibility predicates in SQL and resolve their labels after paging.
		q.LabelLive = slices.Clone(q.LabelLive)
		for i, v := range q.LabelLive {
			e := graph[v.ID]
			q.LabelLive[i].Match = v.Match && !v.Blocked && e != nil && !e.blocked && !e.receipt && e.successor == ""
		}
		return f, nil
	}
	f.values, err = labelSelections(ctx, sqlq, roots)
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		values := f.values[root]
		if f.matches(values) {
			f.eligible[root] = true
			f.winners[root] = f.sortKey(root, values)
		}
	}
	q.LabelEligible = []string{}
	for id, e := range graph {
		if f.eligible[e.root] ||
			e.root == "" && !f.query.Scoped() && f.query.View != "threads" && !e.blocked && !e.receipt &&
				e.successor == "" {
			q.LabelEligible = append(q.LabelEligible, id)
		}
	}
	return f, nil
}
func (f *labelFilter) validate(ctx context.Context) error {
	q, c := f.query, f.catalog
	if q.Revision != "" {
		if err := store.CheckLabelRevision("catalog", q.Revision, c.version()); err != nil {
			return err
		}
	}
	for _, id := range q.Without {
		if _, ok := c.group(id); !ok {
			return labelMissing()
		}
	}
	for _, id := range q.Positive {
		v, err := c.label(ctx, id)
		if err != nil {
			return err
		}
		if slices.Contains(q.Without, v.GroupID.String) {
			return store.InvalidLabel("label", "group must be missing")
		}
		f.sets[v.GroupID.String] = append(f.sets[v.GroupID.String], id)
	}
	for _, id := range q.Negative {
		if _, err := c.label(ctx, id); err != nil {
			return err
		}
	}
	if q.GroupBy != "" {
		g, ok := c.group(q.GroupBy)
		if !ok {
			return labelMissing()
		}
		if g.Mode != "single" {
			return store.InvalidLabel("label_group_by", "single group required")
		}
		if q.Bucket != "" && q.Bucket != "none" {
			l, err := c.label(ctx, q.Bucket)
			if err != nil {
				return err
			}
			if l.GroupID.String != g.ID {
				return store.InvalidLabel("label_bucket", "wrong group")
			}
		}
	}
	if q.SortGroup != "" && q.SortGroup != "none" {
		if _, ok := c.group(q.SortGroup); !ok {
			return labelMissing()
		}
		var ids []string
		for _, v := range c.labels {
			if v.GroupID.String == q.SortGroup {
				ids = append(ids, v.ID)
			}
		}
		if len(q.Order) > 0 {
			if err := exactLabelOrder(q.Order, ids); err != nil {
				return err
			}
			ids = q.Order
		}
		for i, id := range ids {
			f.order[id] = i
		}
	}
	return nil
}
func (f *labelFilter) matches(labels []store.SessionLabel) bool {
	if f.query.Unlabeled && len(labels) > 0 {
		return false
	}
	hit := map[string]bool{}
	for _, l := range labels {
		if slices.Contains(f.query.Negative, l.ID) || slices.Contains(f.query.Without, l.Group()) {
			return false
		}
		if slices.Contains(f.sets[l.Group()], l.ID) {
			hit[l.Group()] = true
		}
	}
	bucket := f.query.Bucket
	return len(hit) == len(f.sets) && (bucket == "" || f.bucket(labels) == bucket)
}
func (f *labelFilter) bucket(labels []store.SessionLabel) string {
	for _, v := range labels {
		if v.Group() == f.query.GroupBy {
			return v.ID
		}
	}
	return "none"
}
func (f *labelFilter) sortKey(root string, values []store.SessionLabel) *store.SessionLabelSortKey {
	if f.query.SortGroup == "" {
		return nil
	}
	k := &store.SessionLabelSortKey{RootID: root}
	for _, l := range values {
		if l.Group() != f.query.SortGroup {
			continue
		}
		rank := l.Position
		if !l.Archived {
			rank = f.order[l.ID]
		}
		if k.Position == nil || k.Archived && !l.Archived ||
			l.Archived == k.Archived && (rank < *k.Position || rank == *k.Position && l.ID < *k.ValueID) {
			k.Position = new(rank)
			k.Archived = l.Archived
			k.ValueID = new(l.ID)
		}
	}
	return k
}
func (f *labelFilter) buckets(counts map[string]int, used []store.SessionLabel) []store.SessionLabelBucket {
	group := f.query.GroupBy
	if group == "" {
		return nil
	}
	var result []store.SessionLabelBucket
	for _, v := range f.catalog.labels {
		if v.GroupID.String == group {
			result = append(result, store.SessionLabelBucket{LabelID: new(v.ID), Total: counts[v.ID]})
		}
	}
	slices.SortFunc(used, func(a, b store.SessionLabel) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID))
	})
	for _, v := range used {
		result = append(
			result,
			store.SessionLabelBucket{LabelID: new(v.ID), Total: counts[v.ID], ArchivedLabel: new(v)},
		)
	}
	return append(result, store.SessionLabelBucket{Total: counts["none"]})
}
func (f *labelFilter) projection(id string) store.LabelProjection {
	e := f.graph[id]
	if e == nil || e.root == "" {
		return store.LabelProjection{}
	}
	v := store.LabelProjection{RootID: e.root, Key: f.winners[e.root]}
	if id == e.root {
		v.Revision = e.revision
		v.Labels = append([]store.SessionLabel{}, f.values[id]...)
	}
	return v
}
