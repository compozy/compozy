package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ cases.Ledger = (*CaseRepo)(nil)

type casePosition struct {
	At, UpdatedAt, ID string
	NeedsOperator     int64
}

func (r *CaseRepo) Find(
	ctx context.Context,
	query cases.Query,
	access cases.AccessFilter,
) (page cases.Page, err error) {
	page = cases.Page{Cases: []cases.Summary{}, Stage: query.Stage}
	bound := query
	bound.Cursor = ""
	fingerprint, err := listcursor.Fingerprint(struct {
		Query  cases.Query
		Access cases.AccessFilter
	}{bound, access})
	if err != nil {
		return page, err
	}
	position := casePosition{At: store.FormatTimestamp(r.now())}
	if query.Cursor != "" {
		position, err = listcursor.Decode[casePosition](query.Cursor, 1, "cases", fingerprint, 4096)
		if err != nil {
			return page, cases.ErrCursorInvalid
		}
	}
	where, args, err := casePredicate(query, access)
	if err != nil {
		return page, err
	}
	tx, err := r.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer func() {
		rollbackErr := tx.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	stage := "1"
	if query.Stage == "worked" {
		stage = "c.worked = 1"
	} else if query.Stage == "no_work" {
		stage = "c.worked = 0"
	}
	cutoff := fmt.Sprintf("?%d", len(args)+1)
	countSQL := "SELECT COALESCE(SUM(CASE WHEN " + stage + " THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN c.worked = 0 THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN c.updated_at > " + cutoff + " AND " + stage + " THEN 1 ELSE 0 END),0) FROM cases c WHERE " + where
	countArgs := append(append([]any{}, args...), position.At)
	if err = tx.QueryRowContext(ctx, countSQL, countArgs...).
		Scan(&page.Total, &page.NoWorkTotal, &page.ChangedSince); err != nil {
		return page, err
	}
	selectSQL := "SELECT c.id, c.needs_operator, c.updated_at FROM cases c WHERE " + where + " AND " + stage + " AND c.updated_at <= " + cutoff
	selectArgs := append(append([]any{}, args...), position.At)
	if position.ID != "" {
		selectSQL += " AND (c.needs_operator,c.updated_at,c.id) < (?,?,?)"
		selectArgs = append(selectArgs, position.NeedsOperator, position.UpdatedAt, position.ID)
	}
	selectSQL += " ORDER BY c.needs_operator DESC,c.updated_at DESC,c.id DESC LIMIT ?"
	selectArgs = append(selectArgs, query.Limit+1)
	rows, err := tx.QueryContext(ctx, selectSQL, selectArgs...)
	if err != nil {
		return page, err
	}
	positions := []casePosition{}
	for rows.Next() {
		p := casePosition{At: position.At}
		if err = rows.Scan(&p.ID, &p.NeedsOperator, &p.UpdatedAt); err != nil {
			return page, errors.Join(err, rows.Close())
		}
		positions = append(positions, p)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return page, err
	}
	if len(positions) > query.Limit {
		positions = positions[:query.Limit]
		page.NextCursor, err = listcursor.Encode(1, "cases", fingerprint, positions[len(positions)-1])
		if err != nil {
			return page, err
		}
	}
	q := sqlcgen.New(tx)
	metadata, metadataErr := q.GetAppMetadata(ctx, caseBackfillKey)
	if metadataErr != nil && !errors.Is(metadataErr, sql.ErrNoRows) {
		return page, metadataErr
	}
	positionState := caseBackfillPosition{}
	if metadataErr == nil {
		if err := json.Unmarshal([]byte(metadata), &positionState); err != nil {
			return page, err
		}
	}
	page.BackfillPending = !positionState.Complete
	for _, p := range positions {
		snapshot, err := loadCaseSnapshot(ctx, q, p.ID)
		if err != nil {
			return page, err
		}
		assembled, err := cases.AssembleForAccess(snapshot, access)
		if err != nil {
			return page, err
		}
		summary := assembled.Summary
		if summary.Origin.Accessible && query.Search != "" {
			needle := strings.ToLower(query.Search)
			for _, signal := range summary.Origin.Signals {
				if strings.Contains(strings.ToLower(signal.Key), needle) ||
					strings.Contains(strings.ToLower(signal.Title), needle) ||
					strings.Contains(strings.ToLower(signal.URL), needle) {
					title, _ := cases.BoundText(signal.Title, 280)
					summary.MatchedSignal = &cases.MatchedSignal{Key: signal.Key, Title: title}
					break
				}
			}
		}
		summary.Title, _ = cases.BoundText(summary.Title, 280)
		for i := range summary.Origin.Signals {
			signal := &summary.Origin.Signals[i]
			var clipped bool
			signal.Title, clipped = cases.BoundText(signal.Title, 280)
			signal.Truncated = signal.Truncated || clipped
			signal.Summary, clipped = cases.BoundText(signal.Summary, 280)
			signal.Truncated = signal.Truncated || clipped
		}
		if summary.Origin.Accessible {
			signals := summary.Origin.Signals
			if len(signals) > 0 {
				summary.Origin.Signals = signals[:1]
			}
		}
		page.Cases = append(page.Cases, summary)
	}
	return page, tx.Commit()
}

// Catalog predicates share one owner so counts and pages cannot disagree on access.
func casePredicate(q cases.Query, access cases.AccessFilter) (string, []any, error) {
	args := []any{}
	bind := func(value any) string { args = append(args, value); return fmt.Sprintf("?%d", len(args)) }
	encode := func(values []string) (string, error) { data, err := json.Marshal(values); return string(data), err }
	spaces, err := encode(access.WorkspaceIDs)
	if err != nil {
		return "", nil, err
	}
	origin, session := "1", "1"
	if !access.AllProfiles {
		profile := bind(access.ProfileID)
		origin = "c.profile_id = " + profile
		session = "COALESCE(s.profile_id,a.profile_id) = " + profile
	}
	if !access.AllWorkspaces {
		workspaces := bind(spaces)
		origin += " AND c.workspace_id IN (SELECT value FROM json_each(" + workspaces + "))"
		session += " AND COALESCE(s.workspace_id,a.workspace_id) IN (SELECT value FROM json_each(" + workspaces + "))"
	}
	where := []string{
		"((" + origin + ") OR EXISTS (SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id WHERE a.case_id=c.id AND " + session + "))",
	}
	if q.Search != "" {
		search := bind(q.Search)
		where = append(
			where,
			"("+origin+") AND (EXISTS (SELECT 1 FROM case_keys k WHERE k.case_id=c.id AND k.key="+search+") OR EXISTS (SELECT 1 FROM case_signals sig WHERE sig.case_id=c.id AND (sig.url="+search+" OR instr(compozy_unicode_lower(sig.title),compozy_unicode_lower("+search+"))>0)) OR instr(compozy_unicode_lower(c.title),compozy_unicode_lower("+search+"))>0)",
		)
	}
	for _, filter := range []struct {
		values []string
		column string
	}{{q.States, "c.state"}, {q.Sources, "c.source_id"}} {
		if len(filter.values) == 0 {
			continue
		}
		encoded, err := encode(filter.values)
		if err != nil {
			return "", nil, err
		}
		where = append(where, filter.column+" IN (SELECT value FROM json_each("+bind(encoded)+"))")
	}
	if len(q.Sources) > 0 {
		where = append(where, "("+origin+")")
	}
	if len(q.WorkspaceIDs) > 0 {
		encoded, err := encode(q.WorkspaceIDs)
		if err != nil {
			return "", nil, err
		}
		spaces := bind(encoded)
		where = append(
			where,
			"((("+origin+") AND c.workspace_id IN (SELECT value FROM json_each("+spaces+"))) OR EXISTS (SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id WHERE a.case_id=c.id AND "+session+" AND COALESCE(s.workspace_id,a.workspace_id) IN (SELECT value FROM json_each("+spaces+"))))",
		)
	}
	if len(q.Agents) > 0 {
		encoded, err := encode(q.Agents)
		if err != nil {
			return "", nil, err
		}
		agents := bind(encoded)
		where = append(
			where,
			"(EXISTS (SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id WHERE a.case_id=c.id AND "+session+" AND a.agent_name IN (SELECT value FROM json_each("+agents+"))) OR (("+origin+") AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=c.instance_id AND i.agent_name IN (SELECT value FROM json_each("+agents+")))))",
		)
	}
	if q.SessionID != "" {
		where = append(
			where,
			"EXISTS (SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id WHERE a.case_id=c.id AND "+session+" AND a.session_id="+bind(
				q.SessionID,
			)+")",
		)
	}
	if !q.Since.IsZero() {
		where = append(where, "c.updated_at >= "+bind(store.FormatTimestamp(q.Since)))
	}
	if !q.Until.IsZero() {
		where = append(where, "c.updated_at < "+bind(store.FormatTimestamp(q.Until)))
	}
	return strings.Join(where, " AND "), args, nil
}
