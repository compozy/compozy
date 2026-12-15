package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

// Only scoped identifiers, ranks and live signals take part in the population sort.
type labelRank struct {
	ID, Root, Tie string
	Class, Rank   int
}

func (f *labelFilter) ranks(ids []string) []labelRank {
	ranks := make([]labelRank, 0, len(ids))
	for _, id := range ids {
		root := f.graph[id].root
		r := labelRank{ID: id, Root: root}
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

func (f *labelFilter) matchingRows(
	ctx context.Context,
	tx *sql.Tx,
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
	folder := q.Folder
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
	partition := ""
	if folder != "" {
		if folder == store.SessionCatalogRootFolder {
			partition = " WHERE NOT EXISTS (SELECT 1 FROM session_placements WHERE session_id=owner AND folder_id IS NOT NULL)"
		} else {
			partition = " WHERE owner IN (SELECT session_id FROM session_placements WHERE folder_id=?)"
			args = append(args, folder)
		}
	}
	statement := `WITH membership AS MATERIALIZED (
 SELECT value->>'ID' AS mid,value->>'Root' AS owner,value->>'Class' AS class,value->>'Rank' AS rank,value->>'Tie' AS tie FROM json_each(?)
 ),live AS MATERIALIZED (
 SELECT value->>'ID' AS lid,value->>'Badge' AS signal,value->>'Match' AS matched,
 value->>'Created' AS created,value->>'Primary' AS pri,value->>'Secondary' AS sec,
 value->>'Band' AS live_band,value->>'Title' AS live_title FROM json_each(?)
 ), hits AS (` + matches + `
 UNION ALL SELECT lid,signal FROM live WHERE matched=1),
 units AS (SELECT member,signal,owner,class,rank,tie,` + unit + ` AS unit,` + key + ` AS sort_id,` + pin + `
 FROM hits JOIN membership ON mid=member` + pinJoin + partition + `),
 keys AS (SELECT id,created_at,updated_at,` + labelSortColumns(q.Sort) + ` FROM sessions),
 ranked AS (
 SELECT units.*,COALESCE(created,created_at) AS stamp,COALESCE(pri,disk_primary) AS primary_at,
 COALESCE(sec,updated_at) AS secondary_at,COALESCE(live_band,disk_band) AS band,
 COALESCE(live_title,disk_title) AS title,folder_rank,manual_rank FROM units
 LEFT JOIN keys ON id=sort_id LEFT JOIN live ON lid=sort_id)
 SELECT member,owner,unit,stamp,signal,pin_position FROM ranked ORDER BY ` + labelRankOrder(q.Sort) + `, member=unit DESC, member=owner DESC,member DESC`
	// dynamic-sql: existing row predicates, pin scopes, workspace partitions and order are structural.
	return tx.QueryContext(ctx, statement, append([]any{string(ranks), string(live)}, args...)...)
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
	f, err := buildLabelFilter(ctx, tx, &q)
	if err != nil {
		return page, err
	}
	now := g.now()
	rows, err := f.matchingRows(ctx, tx, q, store.FormatTimestamp(now))
	if err != nil {
		return page, fmt.Errorf("label population: %w", err)
	}
	ids, err := f.cut(rows, q, &page)
	if err != nil {
		return page, err
	}
	if err = g.hydrateLabelPage(ctx, tx, ids, q, &page); err != nil {
		return page, err
	}
	clearExpiredSessionAttaches(page.Sessions, now)
	return page, tx.Commit()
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
	roots := map[string]bool{}
	working, needs := map[string]bool{}, map[string]bool{}
	units := map[string]bool{}
	after := q.After == nil
	var anchor *store.SessionCatalogPosition
	var count int
	for rows.Next() {
		var id, root, unit, stamp, badge string
		var pin int
		if err = rows.Scan(&id, &root, &unit, &stamp, &badge, &pin); err != nil {
			return nil, err
		}
		roots[root] = true
		switch badge {
		case "running":
			working[unit] = true
		case "needs-attention", "waiting-for-auth", "waiting-for-input", "failed":
			needs[unit] = true
		}
		first := !units[unit]
		units[unit] = true
		if !after {
			if unit == q.After.ID {
				after = true
			}
			continue
		}
		if q.After != nil && unit == q.After.ID {
			continue
		}
		if first {
			count++
		}
		if count > q.Limit {
			p.Next = anchor
			continue
		}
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
				LabelVersion: f.catalog.version(),
			}
			if q.Sort == "pinned" {
				anchor.PinRootID = unit
				anchor.PinPosition = new(pin)
			}
		}
		v := f.projection(id)
		if key := f.winners[root]; key != nil {
			key.CreatedAt = created
			v.Key = key
			anchor.LabelKey = key
		}
		p.Members[id] = v
		for e := f.graph[id]; e != nil && e.parent != "" && e.root != ""; e = f.graph[e.parent] {
			if _, ok := p.Members[e.parent]; ok {
				break
			}
			p.Members[e.parent] = f.projection(e.parent)
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !after {
		return nil, listcursor.ErrInvalid
	}
	page.Total = len(units)
	page.Working = len(working)
	page.NeedsYou = len(needs)
	p.Buckets = f.buckets(roots)
	return ids, nil
}

func (g *SessionRepo) hydrateLabelPage(
	ctx context.Context,
	tx *sql.Tx,
	ids []string,
	q store.SessionCatalogPageQuery,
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
