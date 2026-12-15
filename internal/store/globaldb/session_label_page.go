package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

// Only scoped identifiers, ranks and live signals take part in the population sort.
type labelRank struct {
	ID, Root, Tie, Bucket string
	Class, Rank           int
}

func (f *labelFilter) ranks(ids []string) []labelRank {
	ranks := make([]labelRank, 0, len(ids))
	for _, id := range ids {
		root := f.graph[id].root
		r := labelRank{ID: id, Root: root}
		if f.query.GroupBy != "" {
			r.Bucket = f.bucket(f.values[root])
		}
		if k := f.winners[root]; k != nil {
			if k.Position == nil {
				r.Class = 2
			} else {
				r.Rank = *k.Position
				if k.Archived {
					r.Class = 1
					r.Tie = *k.ValueID
				}
			}
		}
		ranks = append(ranks, r)
	}
	return ranks
}
func labelRankOrder(sort string) string {
	switch sort {
	case "label":
		return "class, rank, tie, stamp DESC, owner DESC"
	case "pinned":
		return "pin_position, pin_id"
	case "manual":
		return "folder_rank, manual_rank, stamp DESC, unit DESC"
	case "navigator":
		return "band, primary_at DESC,unit"
	case "attention":
		return "band,primary_at DESC,secondary_at DESC,stamp DESC,unit DESC"
	case "last_activity":
		return "primary_at DESC,secondary_at DESC,stamp DESC,unit DESC"
	case "name":
		return "title,stamp DESC,unit DESC"
	case "created":
		return "stamp DESC,unit DESC"
	default:
		return "primary_at DESC,stamp DESC,unit DESC"
	}
}
func labelSortColumns(sort string) string {
	band, primary, title, folder, manual := "0", "updated_at", "''", "0", "0"
	switch sort {
	case "manual":
		folder, manual = sessionCatalogManualFolderRankExpression, sessionCatalogManualPositionExpression
	case "name":
		title = sessionCatalogNameExpression
	case "navigator":
		band, primary = sessionCatalogNavigatorBandExpression, "COALESCE(attention_changed_at,updated_at)"
	case "attention":
		band, primary = sessionCatalogAttentionRankExpression, "COALESCE(attention_changed_at,updated_at)"
	case "last_activity", "pinned":
		primary = "COALESCE(last_update_at,updated_at)"
	}
	return band + " AS disk_band," + primary + " AS disk_primary," + title + " AS disk_title," + folder + " AS folder_rank," + manual + " AS manual_rank"
}

func labelFolderPartition(q store.SessionCatalogPageQuery) (string, []any) {
	if q.Folder == "" {
		return "", nil
	}
	// Projecting owner metadata leaves ordinary row placement intact, including
	// a child's own folder override. Label layouts place the whole thread.
	if q.Labels.View != "threads" && q.Sort != "label" && q.Labels.GroupBy == "" {
		predicate, args := sessionCatalogFolderPredicate(q, "member")
		return " WHERE " + predicate, args
	}
	if q.Folder == store.SessionCatalogRootFolder {
		return " WHERE NOT EXISTS (SELECT 1 FROM session_placements WHERE session_id=owner AND folder_id IS NOT NULL)", nil
	}
	return " WHERE owner IN (SELECT session_id FROM session_placements WHERE folder_id=?)", []any{q.Folder}
}

func (f *labelFilter) matchingRows(
	ctx context.Context,
	tx sessionCatalogRowQuerier,
	q store.SessionCatalogPageQuery,
	now string,
) (*sql.Rows, error) {
	ranks, err := json.Marshal(f.ranks(q.LabelEligible))
	if err != nil {
		return nil, err
	}
	live, err := json.Marshal(q.LabelLive)
	if err != nil {
		return nil, err
	}
	q.LabelEligible = nil
	if f.projectRows {
		q.ExcludeIDs = append(slices.Clone(q.ExcludeIDs), q.LabelHidden...)
		q.ExcludeVerdictOnly = true
	}
	// Apply one partition to both durable hits and their live replacements.
	partition, folderArgs := labelFolderPartition(q)
	q.Folder = ""
	where, args, err := sessionCatalogPageFilters(q, now)
	if err != nil {
		return nil, err
	}
	source, sourceArgs, err := sessionCatalogPageSource(q)
	if err != nil {
		return nil, err
	}
	badge := sessionCatalogBadgeExpression
	if len(q.Columns) > 0 {
		badge = "board_badge"
	}
	if f.projectRows {
		where = append(where, "lower(trim(COALESCE(spawn_role,''))) <> 'auto-title'")
	} else if !f.sqlOwners {
		// Constrain the durable scan before evaluating per-session signals.
		where = append(where, "id IN (SELECT mid FROM membership)")
	}
	matches := store.AppendWhere("SELECT id AS member,"+badge+" AS signal FROM "+source, where)
	args = append(sourceArgs, args...)
	unit, key, pinJoin, pin := "member", "member", "", "'' AS pin_id,0 AS pin_position"
	if q.Labels.View == "threads" {
		unit, key = "owner", "owner"
	}
	if q.Sort == "label" {
		key = "owner"
	}
	if q.Sort == "pinned" {
		pinJoin = " JOIN (" + sessionPinScopeCTE + "SELECT * FROM pin_scope) ON pin_member=member"
		pin = "pin_root AS pin_id,pin_root_position AS pin_position"
		unit = "pin_root"
	}
	args = append(args, folderArgs...)
	order := labelRankOrder(q.Sort)
	if q.Sort == "label" && q.Labels.View == "rows" {
		order += ", member=owner DESC, member DESC"
	}
	tuple := strings.ReplaceAll(order, " DESC", "")
	anchor := ""
	if q.After != nil {
		anchor = q.After.ID
	}
	args = append(args, anchor, q.Limit)
	membership := "hits JOIN membership ON mid=member"
	if f.projectRows {
		membership = "(SELECT member,signal,member AS owner,'' AS bucket,0 AS class,0 AS rank,'' AS tie FROM hits)"
	}
	relation := `membership AS MATERIALIZED (
 SELECT value->>'ID' AS mid,value->>'Root' AS owner,value->>'Bucket' AS bucket,value->>'Class' AS class,value->>'Rank' AS rank,value->>'Tie' AS tie FROM json_each(?)
 )`
	bindings := []any{string(ranks)}
	cycle := "0"
	if f.sqlOwners {
		cycle = labelCycleSQL
		relation, bindings, err = f.ownerRelation(q)
		if err != nil {
			return nil, err
		}
	}
	statement := "WITH RECURSIVE " + relation + `,live AS MATERIALIZED (
 SELECT value->>'ID' AS lid,value->>'Badge' AS signal,value->>'Match' AS matched,
 value->>'Created' AS created,value->>'Primary' AS pri,value->>'Secondary' AS sec,
 value->>'Band' AS live_band,value->>'Title' AS live_title FROM json_each(?)
 ), hits AS (` + matches + `
 UNION ALL SELECT lid,signal FROM live WHERE matched=1),
 units AS (SELECT member,signal,owner,bucket,class,rank,tie,` + unit + ` AS unit,` + key + ` AS sort_id,` + pin + `
 FROM ` + membership + pinJoin + partition + `),
 keys AS (SELECT id,created_at,updated_at,` + labelSortColumns(q.Sort) + ` FROM sessions),
 ranked AS (
 SELECT units.*,COALESCE(created,created_at) AS stamp,COALESCE(pri,disk_primary) AS primary_at,
 COALESCE(sec,updated_at) AS secondary_at,COALESCE(live_band,disk_band) AS band,
 COALESCE(live_title,disk_title) AS title,folder_rank,manual_rank FROM units
 LEFT JOIN keys ON id=sort_id LEFT JOIN live ON lid=sort_id),
 numbered AS MATERIALIZED (
 SELECT *,dense_rank() OVER(ORDER BY ` + order + `) AS ordinal,json_array(` + tuple + `) AS anchor FROM ranked
 ), boundary AS (
 SELECT COALESCE(MAX(ordinal),0) AS start,COALESCE(MAX(anchor),'') AS previous FROM numbered WHERE unit=?
 ), counts AS (
 SELECT COALESCE(MAX(ordinal),0) AS total,
 COUNT(DISTINCT unit) FILTER (WHERE signal='running') AS working,
 COUNT(DISTINCT unit) FILTER (WHERE signal IN ('needs-attention','waiting-for-auth','waiting-for-input','failed')) AS needs
 FROM numbered
 ), buckets AS (
 SELECT bucket,count(DISTINCT owner) AS size FROM numbered WHERE bucket<>'' GROUP BY bucket
 ), selected AS (
 SELECT member,owner,unit,stamp,pin_position,anchor,ordinal,
 row_number() OVER (ORDER BY ordinal,member=unit DESC,member=owner DESC,primary_at DESC,secondary_at DESC,stamp DESC,member DESC) AS member_order
 FROM numbered,boundary WHERE ordinal>start AND ordinal<=start+?
 )
 SELECT '', '', '', '', 0, previous,start,total,working,needs,(SELECT json_object('counts',json_group_object(bucket,size),
 'archived',json_group_array(json_object('id',l.id,'group_id',l.group_id,'name',l.name,'name_key',l.name_key,
 'color',l.color,'position',l.position,'archived',json('true'))) FILTER(WHERE l.archived_at IS NOT NULL))
 FROM buckets LEFT JOIN session_labels l ON l.id=bucket),` + cycle + ` AS cyclic,0 AS member_order
 FROM boundary,counts
 UNION ALL SELECT member,owner,unit,stamp,pin_position,anchor,ordinal,0,0,0,'',0,member_order FROM selected
 ORDER BY member_order`
	// dynamic-sql: existing row predicates, pin scopes, workspace partitions and order are structural.
	return tx.QueryContext(ctx, statement, slices.Concat(bindings, []any{string(live)}, args)...)
}

func (g *SessionRepo) pageLabels(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (page store.SessionCatalogPage, err error) {
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "page labels")) }()
	page, err = readLabelPage(ctx, tx, q, g.now())
	if err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func readLabelPage(
	ctx context.Context,
	tx globalSQLExecutor,
	q store.SessionCatalogPageQuery,
	now time.Time,
) (page store.SessionCatalogPage, err error) {
	page.OverlayMains, err = filterLiveLabelKinds(ctx, tx, &q)
	if err != nil {
		return page, err
	}
	f, err := buildLabelFilter(ctx, tx, &q, true)
	if err != nil {
		return page, err
	}
	rows, err := f.matchingRows(ctx, tx, q, store.FormatTimestamp(now))
	if err != nil {
		return page, fmt.Errorf("label population: %w", err)
	}
	ids, err := f.cut(rows, q, &page)
	if err != nil {
		return page, err
	}
	if f.projectRows || f.sqlOwners {
		if err = f.projectPageRows(ctx, tx, q, ids, &page); err != nil {
			return page, err
		}
	}
	if err = hydrateLabelPage(ctx, tx, ids, &page); err != nil {
		return page, err
	}
	clearExpiredSessionAttaches(page.Sessions, now)
	return page, nil
}

func (f *labelFilter) cut(
	rows *sql.Rows,
	q store.SessionCatalogPageQuery,
	page *store.SessionCatalogPage,
) (ids []string, err error) {
	defer func() { joinCleanupError(&err, rows.Close()) }()
	p := &page.Labels
	p.Members = map[string]store.LabelProjection{}
	p.Revision = q.Labels.Revision
	if q.Labels.View == "threads" {
		p.Unit = "thread"
	}
	var anchor *store.SessionCatalogPosition
	var cursorUnit int
	for rows.Next() {
		var id, root, unit, stamp, tuple, buckets string
		var pin, ordinal, total, working, needs, memberOrder int
		var cyclic bool
		if err = rows.Scan(
			&id,
			&root,
			&unit,
			&stamp,
			&pin,
			&tuple,
			&ordinal,
			&total,
			&working,
			&needs,
			&buckets,
			&cyclic,
			&memberOrder,
		); err != nil {
			return nil, err
		}
		if memberOrder == 0 {
			if cyclic {
				return nil, errLabelCycle
			}
			if q.After != nil && (ordinal == 0 || q.After.LabelAnchor != labelTupleDigest(tuple)) {
				return nil, listcursor.ErrInvalid
			}
			page.Total, page.Working, page.NeedsYou = total, working, needs
			var sizes struct {
				Counts   map[string]int
				Archived []store.SessionLabel
			}
			if err := json.Unmarshal([]byte(buckets), &sizes); err != nil {
				return nil, err
			}
			p.Buckets = f.buckets(sizes.Counts, sizes.Archived)
			cursorUnit = ordinal + q.Limit
			continue
		}
		first := anchor == nil || anchor.ID != unit
		created, parseErr := store.ParseTimestamp(stamp)
		if parseErr != nil {
			return nil, parseErr
		}
		if first {
			anchor = &store.SessionCatalogPosition{
				ID:           unit,
				CreatedAt:    created,
				PrimaryAt:    created,
				SecondaryAt:  created,
				LabelVersion: f.catalog.version(), LabelAnchor: labelTupleDigest(tuple),
			}
			if q.Sort == "pinned" {
				anchor.PinRootID = unit
				anchor.PinPosition = new(pin)
			}
		}
		if f.sqlOwners {
			p.Members[id] = store.LabelProjection{RootID: root}
			if q.Sort == "label" {
				if f.winners[root] == nil {
					f.winners[root] = &store.SessionLabelSortKey{RootID: root, CreatedAt: created}
				}
				anchor.LabelKey = f.winners[root]
			}
		} else if !f.projectRows {
			if key := f.winners[root]; key != nil {
				key.CreatedAt = created
				anchor.LabelKey = key
			}
			f.projectPath(id, p)
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if page.Total > cursorUnit {
		p.Next = anchor
	}
	return ids, nil
}

// Keep names and other sort data out of the cursor. A changed anchor invalidates the page.
func labelTupleDigest(tuple string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(tuple))) }

func hydrateLabelPage(
	ctx context.Context,
	tx sessionCatalogRowQuerier,
	ids []string,
	page *store.SessionCatalogPage,
) error {
	byID := map[string]store.SessionInfo{}
	for chunk := range slices.Chunk(ids, store.MaxSessionPlacementLookup) {
		encoded, err := json.Marshal(chunk)
		if err != nil {
			return err
		}
		rows, err := querySessionCatalogRows(
			ctx,
			tx,
			store.SessionCatalogPageQuery{Sort: "created", Limit: len(chunk)},
			[]string{"id IN (SELECT value FROM json_each(?))"},
			[]any{string(encoded)},
		)
		if err != nil {
			return err
		}
		for i := range rows {
			byID[rows[i].ID] = rows[i]
		}
	}
	for _, id := range ids {
		row := byID[id]
		row.ID = id
		page.Sessions = append(page.Sessions, row)
	}
	return nil
}
