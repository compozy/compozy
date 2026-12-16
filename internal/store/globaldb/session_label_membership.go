package globaldb

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// displayParents mirrors labelGraph.resolve. A continuation takes its source's
// place (including deleted continuation receipts), a fork starts a new tree,
// and references to a replaced parent follow the surviving successor. Each
// walk carries the potential owner through continuation receipts only. An
// empty candidate follows a new parent, NULL disallows a child-only root.
// UNION visits each state once. An empty node ends a resolved path, while a
// NULL node ends a path at an unavailable edge. A cycle reaches neither.
const displayParents = `
, edges AS MATERIALIZED (
 SELECT id,ws,profile,source,kind,successor,receipt,child_only
 FROM disk WHERE NOT blocked AND id NOT IN (SELECT value FROM json_each(?))
 UNION ALL
 SELECT value->>'ID',value->>'Workspace',value->>'Profile',value->>'Parent',value->>'Kind','',0,value->>'ChildOnly'
 FROM json_each(?)
), walk(mid,ws,profile,node,candidate) AS (
 SELECT id,ws,profile,id,'' FROM edges WHERE successor='' AND receipt=0
 UNION
 SELECT w.mid,w.ws,w.profile,
  CASE WHEN w.candidate='' AND e.successor<>'' THEN e.successor
       WHEN e.kind='fork' THEN '' ELSE e.source END,
  CASE WHEN w.candidate='' AND e.successor<>'' THEN ''
       WHEN e.kind<>'continue' AND e.kind<>'fork' AND e.source<>'' THEN ''
       WHEN w.candidate IS NOT '' THEN w.candidate
       WHEN NOT e.child_only THEN e.id END
 FROM walk w LEFT JOIN edges e ON e.id=w.node AND e.ws=w.ws AND e.profile=w.profile
  AND (e.receipt=0 OR w.candidate IS NOT '')
  AND (e.kind<>'continue' OR e.source<>'')
 WHERE w.node<>''
), owned AS MATERIALIZED (
 SELECT mid,candidate AS owner FROM walk WHERE node='' AND candidate<>''
)`

// Broad reads must reject any cycle in scope. A positive selection or a
// concrete bucket only depends on the paths of its assignment seeds. Use
// that same boundary whether or not the indexed probe fit in one batch.
const labelCycleSQL = "EXISTS (SELECT 1 FROM label_cycles)"

func (f *labelFilter) ownerPaths(q store.SessionCatalogPageQuery) (string, []any, error) {
	if f.candidates != "" {
		owners := make(map[string]string, len(f.graph))
		for id := range f.graph {
			root, err := f.graph.resolve(id)
			if errors.Is(err, errLabelCycle) {
				// An unrelated live path may also be in this batch. Let the
				// scoped walk classify the cycle against the actual seeds.
				return f.walkOwners(q)
			}
			if err != nil {
				return "", nil, err
			}
			if root != "" {
				owners[id] = root
			}
		}
		raw, err := json.Marshal(owners)
		if err != nil {
			return "", nil, err
		}
		return `owned(mid,owner) AS MATERIALIZED (SELECT key,value FROM json_each(?)),
 label_cycles AS (SELECT 1 WHERE 0)`, []any{string(raw)}, nil
	}
	return f.walkOwners(q)
}

func (f *labelFilter) walkOwners(q store.SessionCatalogPageQuery) (string, []any, error) {
	edges, args, err := labelEdgesSQL(q, labelEdgeFilter{ids: f.candidates})
	if err != nil {
		return "", nil, err
	}
	hidden := append([]string{}, q.LabelHidden...)
	active := make([]store.LabelLiveRow, 0, len(q.LabelLive))
	for _, v := range q.LabelLive {
		e := f.graph[v.ID]
		if e == nil || e.blocked {
			hidden = append(hidden, v.ID)
		} else if e.liveOnly {
			active = append(active, v)
		}
	}
	blocked, err := json.Marshal(hidden)
	if err != nil {
		return "", nil, err
	}
	overlay, err := json.Marshal(active)
	if err != nil {
		return "", nil, err
	}
	relation := "disk(id,ws,profile,source,kind,successor,revision,receipt,blocked,child_only) AS MATERIALIZED (" + edges + ")" + displayParents
	args = append(args, string(blocked), string(overlay))
	// Look up assignments only for paths that never reached an endpoint.
	relation += ", label_cycles AS (SELECT mid FROM walk GROUP BY mid HAVING MAX(node IS NULL OR node='')=0"
	if ids := f.seedLabels(); len(ids) > 0 {
		values, err := json.Marshal(ids)
		if err != nil {
			return "", nil, err
		}
		relation += " AND EXISTS (" + assignedLabelSeeds + " AND session_id=walk.mid)"
		args = append(args, q.ReadScope.ProfileID, string(values))
	}
	relation += ")"
	return relation, args, nil
}

func (f *labelFilter) ownerRelation(q store.SessionCatalogPageQuery) (string, []any, error) {
	relation, args, err := f.ownerPaths(q)
	if err != nil {
		return "", nil, err
	}
	if f.projectRows {
		// A projected row keeps its own placement even without a visible owner.
		return relation + ", membership AS MATERIALIZED (SELECT id AS mid,id AS owner,'' AS bucket FROM edges WHERE receipt=0 AND successor='')", args, nil
	}
	roots := []string{"mid=owner"}
	// Each group is an independent condition. Its values are alternatives.
	for _, ids := range f.sets {
		values, err := json.Marshal(ids)
		if err != nil {
			return "", nil, err
		}
		roots = append(roots, `EXISTS (SELECT 1 FROM session_label_assignments a
 WHERE a.session_id=owned.owner AND a.label_id IN (SELECT value FROM json_each(?)))`)
		args = append(args, string(values))
	}
	if bucket := f.query.Bucket; bucket != "" && bucket != "none" {
		roots = append(
			roots,
			"EXISTS (SELECT 1 FROM session_label_assignments a WHERE a.session_id=owned.owner AND a.label_id=?)",
		)
		args = append(args, bucket)
	}
	if f.query.Unlabeled {
		roots = append(roots, "NOT EXISTS (SELECT 1 FROM session_label_assignments a WHERE a.session_id=owned.owner)")
	}
	if len(f.query.Negative) > 0 {
		values, err := json.Marshal(f.query.Negative)
		if err != nil {
			return "", nil, err
		}
		roots = append(roots, `NOT EXISTS (SELECT 1 FROM session_label_assignments a
    WHERE a.session_id=owned.owner AND a.label_id IN (SELECT value FROM json_each(?)))`)
		args = append(args, string(values))
	}
	without := f.query.Without
	if f.query.Bucket == "none" {
		without = append(slices.Clone(without), f.query.GroupBy)
	}
	if len(without) > 0 {
		values, err := json.Marshal(without)
		if err != nil {
			return "", nil, err
		}
		roots = append(
			roots,
			`NOT EXISTS (SELECT 1 FROM session_label_assignments a JOIN session_labels l ON a.label_id=l.id
    WHERE a.session_id=owned.owner AND l.group_id IN (SELECT value FROM json_each(?)))`,
		)
		args = append(args, string(values))
	}
	relation += ", roots AS MATERIALIZED (SELECT owner AS id FROM owned WHERE " + strings.Join(roots, " AND ") + ")"
	return f.rankOwners(relation, args)
}

// Rank each eligible owner once, before counting members or cutting the page.
// Display labels (including archived metadata) are fetched only for selected
// paths and nonempty buckets.
func (f *labelFilter) rankOwners(relation string, args []any) (string, []any, error) {
	bucket := "''"
	if f.query.GroupBy != "" {
		bucket = `COALESCE((SELECT l.id FROM session_label_assignments a JOIN session_labels l ON a.label_id=l.id
   WHERE a.session_id=roots.id AND l.group_id=? ORDER BY l.archived_at IS NOT NULL,l.position,l.id LIMIT 1),'none')`
	}
	rank := "0 AS class,0 AS rank,'' AS tie"
	join := ""
	if f.query.SortGroup != "" {
		order, err := json.Marshal(f.order)
		if err != nil {
			return "", nil, err
		}
		relation += `, positions AS MATERIALIZED (SELECT key AS lid,value AS pos FROM json_each(?))`
		args = append(args, string(order))
		rank = `CASE WHEN winner.id IS NULL THEN 2 ELSE winner.archived_at IS NOT NULL END,
		 CASE WHEN winner.archived_at IS NOT NULL THEN winner.position ELSE COALESCE(pos,0) END,
		 CASE WHEN winner.archived_at IS NOT NULL THEN winner.id ELSE '' END`
		join = ` LEFT JOIN session_labels winner ON winner.id=(
		 SELECT l.id FROM session_label_assignments a JOIN session_labels l ON a.label_id=l.id
		 LEFT JOIN positions p ON p.lid=l.id
		 WHERE a.session_id=roots.id AND l.group_id=?
		 ORDER BY l.archived_at IS NOT NULL,CASE WHEN l.archived_at IS NOT NULL THEN l.position ELSE p.pos END,l.id LIMIT 1
		) LEFT JOIN positions ON positions.lid=winner.id`
	}
	if f.query.GroupBy != "" {
		args = append(args, f.query.GroupBy)
	}
	if join != "" {
		args = append(args, f.query.SortGroup)
	}
	relation += ", owner_keys(owner,bucket,class,rank,tie) AS MATERIALIZED (SELECT roots.id," + bucket + "," + rank + " FROM roots" + join + `),
 membership AS MATERIALIZED (SELECT mid,owner,bucket,class,rank,tie FROM owned JOIN owner_keys USING(owner))`
	return relation, args, nil
}
