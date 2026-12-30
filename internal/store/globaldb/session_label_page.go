package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

const labelThreadView = store.LabelThreadView
const labelOwnerColumn = "owner"

func labelSortColumns(q store.SessionCatalogPageQuery) string {
	band, primary, title, folder, manual := "0", "updated_at", "''", "0", "0"
	switch q.Sort {
	case "manual":
		folder, manual = sessionCatalogManualFolderRankExpression, sessionCatalogManualPositionExpression
	case "name":
		title = sessionCatalogNameExpression
	case "navigator":
		band, primary = catalogPageRank(q), "COALESCE(attention_changed_at,updated_at)"
	case "attention":
		band, primary = catalogPageRank(q), "COALESCE(attention_changed_at,updated_at)"
	case sessionListSortActivity, sessionCatalogSortPinned:
		primary = catalogPageActivity(q)
	}
	return band + " AS disk_band," + primary + " AS disk_primary," + title + " AS disk_title," +
		folder + " AS folder_rank," + manual + " AS manual_rank"
}

func labelFolderPartition(q store.SessionCatalogPageQuery) (string, []any) {
	if q.Folder == "" {
		return "", nil
	}
	// Projecting owner metadata leaves ordinary row placement intact, including
	// a child's own folder override. Label layouts place the whole thread.
	if q.Labels.View != labelThreadView && q.Sort != sessionCatalogSortLabel && q.Labels.GroupBy == "" {
		predicate, args := sessionCatalogFolderPredicate(q, "member")
		return " WHERE " + predicate, args
	}
	if q.Folder == store.SessionCatalogRootFolder {
		return " WHERE NOT EXISTS (SELECT 1 FROM session_placements WHERE session_id=owner AND folder_id IS NOT NULL)", nil
	}
	return " WHERE owner IN (SELECT session_id FROM session_placements WHERE folder_id=?)", []any{q.Folder}
}

const labelBucketSummary = `(SELECT json_object('counts',json_group_object(bucket,size),
 'archived',json_group_array(json_object('id',l.id,'group_id',l.group_id,'name',l.name,'name_key',l.name_key,
 'color',l.color,'position',l.position,'archived',json('true'))) FILTER(WHERE l.archived_at IS NOT NULL))
 FROM buckets LEFT JOIN session_labels l ON l.id=bucket)`

func (f *labelFilter) decodeBuckets(raw string) ([]store.SessionLabelBucket, error) {
	var sizes struct {
		Counts   map[string]int
		Archived []store.SessionLabel
	}
	if err := json.Unmarshal([]byte(raw), &sizes); err != nil {
		return nil, err
	}
	return f.buckets(sizes.Counts, sizes.Archived), nil
}

func (f *labelFilter) labelPageHits(
	q *store.SessionCatalogPageQuery, now, badge string, ownKeys bool,
) (string, []any, error) {
	where, args, err := sessionCatalogPageFilters(*q, now)
	if err != nil {
		return "", nil, err
	}
	source, sourceArgs, err := sessionCatalogPageSource(*q)
	if err != nil {
		return "", nil, err
	}
	if f.projectRows {
		where = append(
			where,
			"lower(trim(COALESCE(spawn_role,''))) NOT IN ('auto-title', 'action-review', 'background')",
		)
	} else if f.candidates != "" {
		where = append(where, "id IN (SELECT value FROM json_each(?))")
		args = append(args, f.candidates)
	}
	projection := "SELECT id AS member," + badge + " AS signal"
	if ownKeys {
		projection += ",created_at,updated_at," + labelSortColumns(*q)
	}
	matches := store.AppendWhere(projection+" FROM "+source, where)
	return matches, append(sourceArgs, args...), nil
}

func (f *labelFilter) labelPageUnits(q *store.SessionCatalogPageQuery, partition string) string {
	unit, key, pinJoin, pin := "member", "member", "", "'' AS pin_id,0 AS pin_position"
	if q.Labels.View == labelThreadView {
		unit, key = labelOwnerColumn, labelOwnerColumn
	}
	if q.Sort == sessionCatalogSortLabel {
		key = labelOwnerColumn
	}
	if q.Sort == sessionCatalogSortPinned {
		pinJoin = " JOIN (" + sessionPinScopeCTE + "SELECT * FROM pin_scope) ON pin_member=member"
		pin = "pin_root AS pin_id,pin_root_position AS pin_position"
		unit = "pin_root"
	}
	membership := "hits JOIN membership ON mid=member"
	if f.projectRows {
		membership = "(SELECT member,signal,member AS owner,0 AS class,0 AS rank,'' AS tie FROM hits)"
	}
	return ` units AS (SELECT member,signal,owner,class,rank,tie,` + unit + ` AS unit,` + key + ` AS sort_id,` + pin + `
 FROM ` + membership + pinJoin + partition + `)`
}

func (f *labelFilter) matchingRows(
	ctx context.Context,
	tx sessionCatalogRowQuerier,
	q store.SessionCatalogPageQuery,
	now string,
) (*sql.Rows, error) {
	live, err := json.Marshal(q.Overlay.LabelLive)
	if err != nil {
		return nil, err
	}
	if f.projectRows {
		q.ExcludeIDs = append(slices.Clone(q.ExcludeIDs), q.Overlay.LabelHidden...)
		q.ExcludeVerdictOnly = true
	}
	// Apply one partition to both durable hits and their live replacements.
	partition, folderArgs := labelFolderPartition(q)
	q.Folder = ""
	// The cursor needs the last ordinal even when the page omits signal counts.
	countSignals := !q.SkipTotal && q.Sort != sessionCatalogSortPinned
	badge, liveBadge := "''", "''"
	if countSignals {
		badge, liveBadge = catalogPageBadge(q), "value->>'Badge'"
	}
	order := labelRankOrder(q.Sort, q.Labels.View)
	window, windowArgs, err := order.window(q.After, q.Sort == sessionCatalogSortLabel)
	if err != nil {
		return nil, err
	}
	// Ordinary rows carry their own keys. Only manual placement needs a durable key for live rows.
	ownKeys := f.projectRows && q.Sort != sessionCatalogSortManual && q.Sort != sessionCatalogSortPinned
	matches, args, err := f.labelPageHits(&q, now, badge, ownKeys)
	if err != nil {
		return nil, err
	}
	if ownKeys {
		statement := `WITH hits AS (` + matches + `
 UNION ALL SELECT value->>'ID',` + liveBadge + `,value->>'Created',value->>'Secondary',
 value->>'Band',value->>'Primary',value->>'Title',0,0 FROM json_each(?) WHERE value->>'Match'=1),
 ranked AS (
 SELECT member,signal,member AS owner,member AS unit,0 AS pin_position,created_at AS stamp,
 updated_at AS secondary_at,disk_band AS band,disk_primary AS primary_at,disk_title AS title
 FROM hits` + partition + "), " + window + order.pageCut("0", false, countSignals)
		// dynamic-sql: the row filters, folder predicate and cursor use the same order as the owner walk.
		return tx.QueryContext(
			ctx, statement, slices.Concat(args, []any{string(live)}, folderArgs, windowArgs, []any{q.Limit})...,
		)
	}
	args = append(args, folderArgs...)
	keys, keyArgs, err := catalogInstanceSource(q, "sessions", nil)
	if err != nil {
		return nil, err
	}
	args = append(args, keyArgs...)
	args = append(args, windowArgs...)
	args = append(args, q.Limit)
	var relation string
	var bindings []any
	cycle := "0"
	if !f.projectRows {
		cycle = labelCycleSQL
		relation, bindings, err = f.ownerRelation(q)
		if err != nil {
			return nil, err
		}
		relation += ","
	}
	statement := "WITH RECURSIVE " + relation + `live AS MATERIALIZED (
 SELECT value->>'ID' AS lid,` + liveBadge + ` AS signal,value->>'Match' AS matched,
 value->>'Created' AS created,value->>'Primary' AS pri,value->>'Secondary' AS sec,
 value->>'Band' AS live_band,value->>'Title' AS live_title FROM json_each(?)
 ), hits AS (` + matches + `
 UNION ALL SELECT lid,signal FROM live WHERE matched=1),
` + f.labelPageUnits(&q, partition) + `,
 keys AS (SELECT id,created_at,updated_at,` + labelSortColumns(q) + ` FROM ` + keys + `),
 ranked AS (
 SELECT units.*,COALESCE(created,created_at) AS stamp,COALESCE(pri,disk_primary) AS primary_at,
 COALESCE(sec,updated_at) AS secondary_at,COALESCE(live_band,disk_band) AS band,
 COALESCE(live_title,disk_title) AS title,folder_rank,manual_rank FROM units
 LEFT JOIN keys ON id=sort_id LEFT JOIN live ON lid=sort_id),
` + window + order.pageCut(cycle, f.query.GroupBy != "", countSignals)
	// dynamic-sql: existing row predicates, pin scopes, workspace partitions and order are structural.
	return tx.QueryContext(ctx, statement, slices.Concat(bindings, []any{string(live)}, args)...)
}

func (order labelOrder) pageCut(cycle string, grouped, countSignals bool) string {
	buckets := "SELECT '' AS bucket,0 AS size WHERE 0"
	if grouped {
		buckets = `SELECT bucket,count(DISTINCT owner) AS size
 FROM numbered JOIN owner_buckets USING(owner) GROUP BY bucket`
	}
	signals := "0 AS working,0 AS needs"
	if countSignals {
		signals = `COUNT(DISTINCT unit) FILTER (WHERE signal='running') AS working,
 COUNT(DISTINCT unit) FILTER (WHERE signal IN
 ('needs-attention','waiting-for-auth','waiting-for-input','failed')) AS needs`
	}
	// Only selected rows and digest-only cursor checks need an encoded tuple.
	return `, counts AS (
 SELECT COALESCE(MAX(ordinal),0) AS total,` + signals + `
 FROM numbered
 ), buckets AS (` + buckets + `), selected AS (
 SELECT member,owner,unit,stamp,primary_at,pin_position,` + order.anchorSQL() + ` AS anchor,ordinal,
 row_number() OVER (ORDER BY ordinal,member=unit DESC,member=owner DESC,
 primary_at DESC,secondary_at DESC,stamp DESC,member DESC) AS member_order
 FROM numbered,boundary WHERE ordinal>start AND ordinal<=start+?
 )
 SELECT '', '', '', '', '', 0, previous,start,total,working,needs,displaced,prefix,
 ` + labelBucketSummary + `,` + cycle + ` AS cyclic,0 AS member_order
 FROM boundary,counts
 UNION ALL
 SELECT member,owner,unit,stamp,primary_at,pin_position,anchor,ordinal,0,0,0,'',NULL,'',0,member_order FROM selected
 ORDER BY member_order`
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
	q.Overlay = catalogOverlay(q.Overlay)
	page.OverlayMains, err = filterLiveLabelKinds(ctx, tx, &q)
	if err != nil {
		return page, err
	}
	f, err := buildLabelFilter(ctx, tx, &q)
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
	if err := f.projectPageRows(ctx, tx, q, ids, &page); err != nil {
		return page, err
	}
	if err := f.hydrateLabelPage(ctx, tx, ids, &page); err != nil {
		return page, err
	}
	expireSessionCatalogState(page.Sessions, now)
	return page, nil
}

func (f *labelFilter) cut(
	rows *sql.Rows,
	q store.SessionCatalogPageQuery,
	page *store.SessionCatalogPage,
) (ids []string, err error) {
	defer func() { joinCleanupError(&err, rows.Close()) }()
	p := initLabelPage(q, page)
	var anchor *store.SessionCatalogPosition
	var cursorUnit int
	var prefix labelPrefix
	var displaced []string
	for rows.Next() {
		var id, root, unit, stamp, primary, tuple, pending, buckets string
		var pin, ordinal, total, working, needs, memberOrder int
		var cyclic bool
		var rawPrefix []byte
		if err := rows.Scan(
			&id,
			&root,
			&unit,
			&stamp,
			&primary,
			&pin,
			&tuple,
			&ordinal,
			&total,
			&working,
			&needs,
			&pending,
			&rawPrefix,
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
			if q.After != nil &&
				(tuple == "" || q.After.LabelAnchor != labelTupleDigest(tuple, q.After)) {
				return nil, listcursor.ErrInvalid
			}
			page.Total, page.Working, page.NeedsYou = total, working, needs
			p.Buckets, err = f.decodeBuckets(buckets)
			if err != nil {
				return nil, err
			}
			displaced, err = prefix.resume(q.After, rawPrefix, pending, q.Sort == sessionCatalogSortLabel)
			if err != nil {
				return nil, err
			}
			cursorUnit = ordinal + q.Limit
			continue
		}
		if anchor == nil || anchor.ID != unit {
			if anchor != nil && q.Sort == sessionCatalogSortLabel {
				prefix.add(anchor.ID)
			}
			anchor, err = f.pageAnchor(p, q.Sort, unit, stamp, primary, tuple, pin)
			if err != nil {
				return nil, err
			}
		}
		f.recordMember(p, anchor, q.Sort, id, root, unit, pin)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if page.Total > cursorUnit {
		p.Next, err = nextLabelAnchor(anchor, displaced, &prefix)
	}
	return ids, err
}

func nextLabelAnchor(
	anchor *store.SessionCatalogPosition, displaced []string, prefix *labelPrefix,
) (*store.SessionCatalogPosition, error) {
	anchor.LabelDisplaced = displaced
	if anchor.LabelKey != nil {
		anchor.LabelPrefix = prefix.signature()
	}
	// Reserve space for the tuple, label key and envelope. The session encoder
	// also checks the exact wire size because IDs and sort values can vary.
	const maxDisplacedUnits = 64
	if len(anchor.LabelDisplaced) > maxDisplacedUnits {
		return nil, store.LabelFailure("stale", nil)
	}
	anchor.LabelAnchor = labelTupleDigest(anchor.LabelTuple, anchor)
	return anchor, nil
}

func (f *labelFilter) pageAnchor(
	p *store.LabelPage, sort, unit, stamp, primary, tuple string, pin int,
) (*store.SessionCatalogPosition, error) {
	created, err := store.ParseTimestamp(stamp)
	if err != nil {
		return nil, err
	}
	anchor := &store.SessionCatalogPosition{
		ID: unit, CreatedAt: created, PrimaryAt: created, SecondaryAt: created,
		LabelVersion: f.catalog.version(), LabelTuple: tuple,
	}
	switch sort {
	case sessionListSortActivity:
		// Use the rank snapshot even if the owner is loaded as context after this read.
		at, err := store.ParseTimestamp(primary)
		if err != nil {
			return nil, err
		}
		p.LastActivityAt[unit] = &at
	case sessionCatalogSortPinned:
		anchor.PinRootID = unit
		anchor.PinPosition = new(pin)
	}
	return anchor, nil
}

func labelTupleDigest(tuple string, anchor *store.SessionCatalogPosition) string {
	if len(anchor.LabelDisplaced) != 0 {
		tuple += fmt.Sprintf("%q", anchor.LabelDisplaced)
	}
	tuple += anchor.LabelPrefix
	return fmt.Sprintf("%x", sha256.Sum256([]byte(tuple)))
}

func (f *labelFilter) hydrateLabelPage(
	ctx context.Context,
	tx sessionCatalogRowQuerier,
	ids []string,
	page *store.SessionCatalogPage,
) error {
	byID := make(map[string]*store.SessionInfo, len(ids))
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
			byID[rows[i].ID] = &rows[i]
		}
	}
	if len(ids) == 0 {
		return nil
	}
	page.Sessions = make([]store.SessionInfo, len(ids))
	for i, id := range ids {
		if row := byID[id]; row != nil {
			page.Sessions[i] = *row
		}
		if len(f.pins) > 0 {
			page.Sessions[i].PinScope = &f.pins[i]
		}
		page.Sessions[i].ID = id
	}
	return nil
}

func (f *labelFilter) recordMember(
	p *store.LabelPage, anchor *store.SessionCatalogPosition, sort, id, root, unit string, pin int,
) {
	if !f.projectRows {
		p.Members[id] = store.LabelProjection{RootID: root}
		if sort == sessionCatalogSortLabel {
			if f.winners[root] == nil {
				f.winners[root] = &store.SessionLabelSortKey{RootID: root, CreatedAt: anchor.CreatedAt}
			}
			anchor.LabelKey = f.winners[root]
		}
	}
	if sort == sessionCatalogSortPinned {
		f.pins = append(f.pins, store.SessionPinScope{RootID: unit, Position: pin})
	}
}

func initLabelPage(q store.SessionCatalogPageQuery, page *store.SessionCatalogPage) *store.LabelPage {
	p := &page.Labels
	p.Members = map[string]store.LabelProjection{}
	if q.Sort == sessionListSortActivity {
		p.LastActivityAt = make(map[string]*time.Time)
	}
	p.Revision = q.Labels.Revision
	if q.Labels.View == labelThreadView {
		p.Unit = "thread"
	}
	return p
}
