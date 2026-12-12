package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type subagentPosition struct {
	CreatedAt string
	ID        string
	// Rank is the last row's urgency rank under SubagentOrderUrgency.
	Rank int `json:",omitempty"`
}

func subagentIDsJSON(ids []string) (string, error) {
	if len(ids) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(ids)
	return string(data), err
}
func (g *SessionRepo) ListSubagents(ctx context.Context, q store.SubagentListQuery) (store.SubagentPage, error) {
	if err := g.checkReady(ctx, "list subagents"); err != nil {
		return store.SubagentPage{}, err
	}
	if strings.TrimSpace(q.WorkspaceID) == "" && strings.TrimSpace(q.ParentSessionID) == "" {
		return store.SubagentPage{}, errors.New("store: subagent workspace or parent is required")
	}
	q, err := normalizeSubagentListQuery(q)
	if err != nil {
		return store.SubagentPage{}, err
	}
	origins, err := subagentIDsJSON(q.Origins)
	if err != nil {
		return store.SubagentPage{}, err
	}
	statuses, err := subagentIDsJSON(q.Statuses)
	if err != nil {
		return store.SubagentPage{}, err
	}
	cursor := q.Cursor
	q.Cursor = ""
	fingerprint, err := listcursor.Fingerprint(q)
	if err != nil {
		return store.SubagentPage{}, err
	}
	var pos subagentPosition
	if cursor != "" {
		pos, err = subagentCursorForQuery(cursor, fingerprint, &q)
		if err != nil {
			return store.SubagentPage{}, err
		}
		if pos.ID == "" {
			return store.SubagentPage{}, listcursor.ErrInvalid
		}
	}
	rows, err := g.listSubagentRows(ctx, q, origins, statuses, pos)
	if err != nil {
		return store.SubagentPage{}, err
	}
	more := len(rows) > q.Limit
	if more {
		rows = rows[:q.Limit]
	}
	out, err := subagentRosterFromSQL(rows)
	if err != nil || !more {
		return out, err
	}
	last := rows[len(rows)-1].SessionSubagent
	next := subagentPosition{CreatedAt: last.CreatedAt, ID: last.ID}
	if q.Order == store.SubagentOrderUrgency {
		next.Rank = store.SubagentUrgencyRank(&out.Items[len(out.Items)-1])
	}
	out.NextCursor, err = listcursor.Encode(subagentCursorVersion(q.Order), "subagents", fingerprint, next)
	return out, err
}

// Older roster cursors describe the same ordering before the archive filter.
func subagentCursorForQuery(cursor, fingerprint string, q *store.SubagentListQuery) (subagentPosition, error) {
	pos, err := decodeSubagentCursor(cursor, q.Order, fingerprint)
	if !errors.Is(err, listcursor.ErrInvalid) ||
		(q.Archive != store.SessionArchiveExclude && q.Archive != store.SessionArchiveInclude) {
		return pos, err
	}
	legacy := *q
	legacy.Archive = ""
	legacyFingerprint, err := listcursor.Fingerprint(legacy)
	if err != nil {
		return pos, err
	}
	return decodeSubagentCursor(cursor, q.Order, legacyFingerprint)
}

// subagentCursorVersion binds a cursor to its order's ranking: version 2 marks
// the active-first urgency rank (#1732).
func subagentCursorVersion(order string) int {
	if order == store.SubagentOrderUrgency {
		return 2
	}
	return 1
}

// decodeSubagentCursor reads a cursor minted for the query's order.
//
// Compatibility shim (#1732, remove in v0.8.0): an urgency cursor minted
// before the upgrade carries version 1 and the older rank (waiting, failed,
// working, queued, settled). It still pages, through legacyUrgencyPosition.
func decodeSubagentCursor(cursor, order, fingerprint string) (subagentPosition, error) {
	version := subagentCursorVersion(order)
	pos, err := listcursor.Decode[subagentPosition](cursor, version, "subagents", fingerprint, 0)
	if err == nil || version == 1 || !errors.Is(err, listcursor.ErrInvalid) {
		return pos, err
	}
	legacy, legacyErr := listcursor.Decode[subagentPosition](cursor, 1, "subagents", fingerprint, 0)
	if legacyErr != nil {
		return pos, err
	}
	return legacyUrgencyPosition(legacy), nil
}

// legacyUrgencyPosition maps a version 1 urgency position onto the current
// rank so the rest of the list still pages and no unseen row is skipped.
// Waiting (0), queued (3) and settled (4) keep their rank and the rows before
// them, so their position carries over. The old rank swapped failed (1) and
// working (2): a failed position has shown no working row yet, so it resumes
// right after the waiting rows; a working position resumes in the working
// rank. Either may repeat failed rows the client already holds, never hide one.
func legacyUrgencyPosition(pos subagentPosition) subagentPosition {
	switch pos.Rank {
	case 1:
		// No row has an empty creation instant, so ("", id) sorts after every waiting row.
		return subagentPosition{CreatedAt: "", ID: pos.ID, Rank: 0}
	case 2:
		pos.Rank = 1
	}
	return pos
}

// normalizeSubagentListQuery bounds the page size and canonicalizes the
// filters and order the cursor fingerprint binds.
func normalizeSubagentListQuery(q store.SubagentListQuery) (store.SubagentListQuery, error) {
	q.Limit = min(q.Limit, 200)
	if q.Limit <= 0 {
		q.Limit = 50
	}
	if q.Order == store.SubagentOrderNewest {
		q.Order = ""
	}
	if q.Order != "" && (q.Order != store.SubagentOrderUrgency || q.ParentSessionID == "") {
		return q, fmt.Errorf("store: unsupported subagent order %q", q.Order)
	}
	if err := q.Archive.Validate(); err != nil {
		return q, err
	}
	q.Origins = slices.Sorted(slices.Values(q.Origins))
	q.Statuses = slices.Sorted(slices.Values(q.Statuses))
	return q, nil
}

type subagentRosterRow = sqlcgen.ListSubagentsByParentRow

func subagentRosterFromSQL(rows []subagentRosterRow) (store.SubagentPage, error) {
	out := store.SubagentPage{
		Items:       make([]store.SessionSubagent, 0, len(rows)),
		ChildFields: make(map[string]store.SubagentChildFields),
	}
	for i := range rows {
		row, err := subagentFromSQL(&rows[i].SessionSubagent)
		if err != nil {
			return store.SubagentPage{}, err
		}
		archivedAt, err := parseOptionalSessionInputTimestamp(rows[i].ChildArchivedAt)
		if err != nil {
			return store.SubagentPage{}, err
		}
		if archivedAt != nil {
			out.ChildFields[row.ID] = store.SubagentChildFields{ArchivedAt: archivedAt}
		}
		out.Items = append(out.Items, row)
	}
	return out, nil
}

// listSubagentRows reads one page plus a lookahead row in the query's order.
func (g *SessionRepo) listSubagentRows(
	ctx context.Context, q store.SubagentListQuery, origins, statuses string, pos subagentPosition,
) ([]subagentRosterRow, error) {
	limit := int64(q.Limit) + 1
	switch {
	case q.Order == store.SubagentOrderUrgency:
		rows, err := g.readQueries.ListSubagentsByParentUrgency(ctx, sqlcgen.ListSubagentsByParentUrgencyParams{
			Workspace: q.WorkspaceID, Parent: q.ParentSessionID, Origins: origins, Statuses: statuses,
			ArchiveFilter: string(q.Archive), CursorID: pos.ID, CursorRank: int64(pos.Rank),
			CursorTime: pos.CreatedAt, PageLimit: limit,
		})
		out := make([]subagentRosterRow, 0, len(rows))
		for i := range rows {
			out = append(out, subagentRosterRow(rows[i]))
		}
		return out, err
	case q.ParentSessionID != "":
		return g.readQueries.ListSubagentsByParent(ctx, sqlcgen.ListSubagentsByParentParams{
			Workspace: q.WorkspaceID, Parent: q.ParentSessionID, Origins: origins, Statuses: statuses,
			ArchiveFilter: string(q.Archive), CursorID: pos.ID, CursorTime: pos.CreatedAt, PageLimit: limit,
		})
	default:
		rows, err := g.readQueries.ListSubagentsByWorkspace(ctx, sqlcgen.ListSubagentsByWorkspaceParams{
			Workspace: q.WorkspaceID, Origins: origins, Statuses: statuses,
			ArchiveFilter: string(q.Archive), CursorID: pos.ID, CursorTime: pos.CreatedAt, PageLimit: limit,
		})
		out := make([]subagentRosterRow, 0, len(rows))
		for i := range rows {
			out = append(out, subagentRosterRow(rows[i]))
		}
		return out, err
	}
}

func (g *SessionRepo) Summaries(ctx context.Context, parentIDs []string) (map[string]store.SubagentSummary, error) {
	return g.subagentSummaries(ctx, parentIDs, 0)
}

func (g *SessionRepo) VisibleSubagentSummaries(
	ctx context.Context,
	parentIDs []string,
) (map[string]store.SubagentSummary, error) {
	return g.subagentSummaries(ctx, parentIDs, 1)
}

func (g *SessionRepo) subagentSummaries(
	ctx context.Context, parentIDs []string, visibleOnly int64,
) (map[string]store.SubagentSummary, error) {
	if err := g.checkReady(ctx, "summarize subagents"); err != nil {
		return nil, err
	}
	ids, err := subagentIDsJSON(parentIDs)
	if err != nil {
		return nil, err
	}
	rows, err := g.readQueries.SubagentSummaries(
		ctx,
		sqlcgen.SubagentSummariesParams{ParentIds: ids, VisibleOnly: visibleOnly},
	)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.SubagentSummary, len(rows))
	for _, row := range rows {
		live := int64(row.Live.Float64)
		failed := int64(row.Failed.Float64)
		attention := int64(row.Attention.Float64)
		resumed := int64(row.Resumed.Float64)
		v := store.SubagentSummary{
			Total:     int(row.Total),
			Live:      int(live),
			Resumed:   int(resumed),
			Failed:    int(failed),
			Attention: int(attention),
		}
		switch {
		case attention > 0:
			v.MostUrgent = "attention"
		case failed > 0:
			v.MostUrgent = loopNodeOutputFailed
		case live+resumed > 0:
			v.MostUrgent = runtimeStatusRunning
		}
		out[row.ParentSessionID] = v
	}
	return out, nil
}
func (g *SessionRepo) ListStaleReserved(ctx context.Context, olderThan time.Time) ([]store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "list stale subagents"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListStaleReservedSubagents(ctx, store.FormatTimestamp(olderThan))
	if err != nil {
		return nil, err
	}
	return subagentsFromSQL(rows)
}
func (g *SessionRepo) ListUnfinalizedDelegated(ctx context.Context) ([]store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "list unfinalized subagents"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListUnfinalizedDelegatedSubagents(ctx)
	if err != nil {
		return nil, err
	}
	return subagentsFromSQL(rows)
}
func (g *SessionRepo) ListPending(ctx context.Context, parentID string) ([]store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "list pending subagents"); err != nil {
		return nil, err
	}
	var rows []sqlcgen.SessionSubagent
	var err error
	if parentID = strings.TrimSpace(parentID); parentID == "" {
		rows, err = g.readQueries.ListPendingSubagents(ctx)
	} else {
		rows, err = g.readQueries.ListPendingSubagentsByParent(ctx, parentID)
	}
	if err != nil {
		return nil, err
	}
	return subagentsFromSQL(rows)
}
func (g *SessionRepo) ListOrphanSubagentSessions(ctx context.Context) ([]string, error) {
	if err := g.checkReady(ctx, "list orphan subagent sessions"); err != nil {
		return nil, err
	}
	return g.readQueries.ListOrphanSubagentSessions(ctx)
}

func (g *SessionRepo) ListUnfinalizedNative(ctx context.Context) ([]store.SessionSubagent, error) {
	if err := g.checkReady(ctx, "list unfinalized native subagents"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListUnfinalizedNativeSubagents(ctx)
	if err != nil {
		return nil, err
	}
	return subagentsFromSQL(rows)
}

func (g *SessionRepo) ListNativeReplayCandidates(
	ctx context.Context,
	since time.Time,
	after store.NativeReplayCursor,
	limit int,
) ([]store.SessionSubagent, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("store: invalid native replay candidate limit %d", limit)
	}
	if err := g.checkReady(ctx, "list native subagents missing results"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListNativeReplayCandidatesSubagents(
		ctx,
		sqlcgen.ListNativeReplayCandidatesSubagentsParams{
			Since:      sql.NullString{String: store.FormatTimestamp(since), Valid: true},
			CursorID:   after.ID,
			CursorTime: sql.NullString{String: store.FormatTimestamp(after.SettledAt), Valid: after.ID != ""},
			RowLimit:   int64(limit),
		},
	)
	if err != nil {
		return nil, err
	}
	return subagentsFromSQL(rows)
}
