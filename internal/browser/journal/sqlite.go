package journal

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"math"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

// Workspace binds the database and the generated insert and delete queries
// to the same workspace. DeleteArtifact also queues path removal after commit.
type Workspace interface {
	Database(context.Context, Scope) (*sql.DB, error)
	Insert(context.Context, Scope, Entry) error
	DeleteEntry(context.Context, *sql.Tx, Scope, string) error
	DeleteArtifact(context.Context, *sql.Tx, Scope, string) error
	OpenPNG(context.Context, Scope, string) (io.ReadCloser, error)
}

type SQLite struct{ Workspace }

var _ Repository = SQLite{}
var _ Retention = SQLite{}

const effectiveOutcome = `coalesce(outcome,CASE WHEN kind='error' THEN 'failed' ELSE 'ok' END)`

func predicates(scope Scope, f Filter) ([]string, []any) {
	where := []string{
		"profile_id = ?",
		`NOT EXISTS (SELECT 1 FROM browser_tabs t WHERE t.id=j.tab_id
 AND t.profile_id=j.profile_id AND t.browser_profile='incognito')`,
	}
	args := []any{scope.ProfileID}
	for _, field := range []struct{ predicate, value string }{
		{"tab_id = ?", f.TabID},
		{"session_id = ?", f.SessionID},
		{"kind = ?", f.Kind},
		{"actor_kind = ?", string(f.ActorKind)},
		{effectiveOutcome + " = ?", string(f.Outcome)},
	} {
		if field.value != "" {
			where = append(where, field.predicate)
			args = append(args, field.value)
		}
	}
	if !f.Since.IsZero() {
		where = append(where, "created_at >= ?")
		args = append(args, f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		where = append(where, "created_at <= ?")
		args = append(args, f.Until.UnixMilli())
	}

	if f.Q != "" {
		where = append(
			where,
			`(instr(compozy_search_key(summary),?)>0 OR instr(compozy_search_key(url),?)>0
 OR instr(compozy_search_key(tab_title),?)>0 OR instr(compozy_search_key(actor_label),?)>0)`,
		)
		args = append(args, f.Q, f.Q, f.Q, f.Q)
	}
	return where, args
}

func (s SQLite) Facets(
	ctx context.Context,
	scope Scope,
	req browser.JournalListRequest,
) (browser.JournalFacets, error) {
	out := browser.JournalFacets{
		Tabs:     []browser.JournalFacet{},
		Sessions: []browser.JournalFacet{},
		Kinds:    []browser.JournalFacet{},
		Actors:   []browser.JournalFacet{},
		Outcomes: []browser.JournalFacet{},
	}
	f, err := journalFilter(req)
	if err != nil || scope.ProfileID == "" {
		return out, invalid()
	}
	db, err := s.Database(ctx, scope)
	if err != nil {
		return out, err
	}
	where, args := predicates(scope, f)
	const source = `WITH filtered AS (
 SELECT tab_id,tab_title,url,session_id,kind,actor_kind,actor_label,` + effectiveOutcome + ` AS result
 FROM browser_journal_entries j`
	var query strings.Builder
	query.WriteString(store.AppendWhere(source, where))
	query.WriteString(`)
 SELECT 'tab',tab_id,coalesce(max(nullif(tab_title,'')),max(nullif(url,'')),tab_id),count(*)
 FROM filtered GROUP BY tab_id
 UNION ALL SELECT 'session',session_id,session_id,count(*) FROM filtered WHERE session_id<>'' GROUP BY session_id
 UNION ALL SELECT 'kind',kind,kind,count(*) FROM filtered GROUP BY kind
 UNION ALL SELECT 'actor',actor_kind,coalesce(max(nullif(actor_label,'')),actor_kind),count(*)
 FROM filtered GROUP BY actor_kind
 UNION ALL SELECT 'outcome',result,result,count(*) FROM filtered GROUP BY result
 ORDER BY 1,4 DESC,2`)
	rows, err := db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var group string
		var item browser.JournalFacet
		if err := rows.Scan(&group, &item.Value, &item.Label, &item.Count); err != nil {
			return out, err
		}
		switch group {
		case "tab":
			out.Tabs = append(out.Tabs, item)
		case "session":
			out.Sessions = append(out.Sessions, item)
		case "kind":
			out.Kinds = append(out.Kinds, item)
		case "actor":
			out.Actors = append(out.Actors, item)
		case "outcome":
			out.Outcomes = append(out.Outcomes, item)
		}
	}
	return out, rows.Err()
}

// Scan builds the filtered statement before the page cut. All user values
// are arguments. Only the fixed predicates below contribute SQL syntax.
func (s SQLite) Scan(ctx context.Context, scope Scope, f Filter, before Position, limit int) ([]Entry, error) {
	db, err := s.Database(ctx, scope)
	if err != nil {
		return nil, err
	}
	const source = `SELECT id,tab_id,profile_id,actor_kind,actor_id,coalesce(session_id,''),coalesce(loop_run_id,''),
 kind,url,
 summary,coalesce(detail_json,''),coalesce(artifact_id,''),duration_ms,created_at,
 coalesce(tab_title,''),coalesce(actor_label,''),coalesce(error_code,''),` + effectiveOutcome + `
 FROM browser_journal_entries j`
	where, args := predicates(scope, f)
	if before.ID != "" {
		where = append(where, "(created_at,id) < (?,?)")
		args = append(args, before.CreatedAt, before.ID)
	}
	var query strings.Builder
	query.WriteString(store.AppendWhere(source, where))
	query.WriteString(" ORDER BY created_at DESC,id DESC LIMIT ?")
	rows, err := db.QueryContext(ctx, query.String(), append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Entry
	for rows.Next() {
		var e Entry
		var detail string
		if err := rows.Scan(
			&e.ID,
			&e.TabID,
			&e.ProfileID,
			&e.ActorKind,
			&e.ActorID,
			&e.SessionID,
			&e.LoopRunID,
			&e.Kind,
			&e.URL,
			&e.Summary,
			&detail,
			&e.ArtifactID,
			&e.DurationMS,
			&e.CreatedAt, &e.TabTitle, &e.ActorLabel, &e.ErrorCode, &e.Outcome,
		); err != nil {
			return nil, err
		}
		if detail != "" {
			e.Detail = []byte(detail)
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

type pruneTx struct {
	tx        *sql.Tx
	workspace Workspace
	scope     Scope
}

var _ PruneTx = pruneTx{}

func (s SQLite) PruneTransaction(ctx context.Context, scope Scope, run func(PruneTx) error) error {
	db, err := s.Database(ctx, scope)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = run(pruneTx{tx, s.Workspace, scope}); err != nil {
		rollback := tx.Rollback()
		if errors.Is(rollback, sql.ErrTxDone) {
			return err
		}
		return errors.Join(err, rollback)
	}
	return tx.Commit()
}

func (p pruneTx) DeleteEntriesBefore(ctx context.Context, ms int64) error {
	if err := p.remove(ctx, ms, false); err != nil {
		return err
	}
	return workspacedb.PruneClosedBrowserTabs(ctx, p.tx, p.scope.ProfileID, ms)
}
func (p pruneTx) DeleteUnreferencedBefore(ctx context.Context, ms int64) error {
	return p.remove(ctx, ms, true)
}

func (p pruneTx) remove(ctx context.Context, ms int64, artifacts bool) error {
	query := `SELECT id,created_at FROM browser_journal_entries
WHERE profile_id=? AND created_at<? AND id>? ORDER BY id LIMIT 200`
	remove := p.workspace.DeleteEntry
	if artifacts {
		query = `SELECT id,expires_at FROM browser_artifacts INDEXED BY idx_browser_artifacts_expires
WHERE profile_id=? AND expires_at<=? AND (expires_at,id)>(?,?)
AND NOT EXISTS (SELECT 1 FROM browser_journal_entries j WHERE j.artifact_id=browser_artifacts.id)
ORDER BY expires_at,id LIMIT 200`
		remove = p.workspace.DeleteArtifact
	}
	after := ""
	expiry := int64(math.MinInt64)
	for {
		args := []any{p.scope.ProfileID, ms, after}
		if artifacts {
			args = []any{p.scope.ProfileID, ms, expiry, after}
		}
		rows, err := p.tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err = rows.Scan(&id, &expiry); err != nil {
				return errors.Join(err, rows.Close())
			}
			ids = append(ids, id)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range ids {
			if err := remove(ctx, p.tx, p.scope, id); err != nil {
				return err
			}
			after = id
		}
		if len(ids) < 200 {
			return nil
		}
	}
}
