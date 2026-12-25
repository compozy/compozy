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
	"github.com/compozy/compozy/internal/searchtext"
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
	search, err := r.prepareCaseSearch(query, access)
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
	if err := search.count(ctx, tx, &page); err != nil {
		return page, err
	}
	positions, err := search.positions(ctx, tx)
	if err != nil {
		return page, err
	}
	if len(positions) > query.Limit {
		positions = positions[:query.Limit]
		page.NextCursor, err = listcursor.Encode(1, "cases", search.fingerprint, positions[len(positions)-1])
		if err != nil {
			return page, err
		}
	}
	q := sqlcgen.New(tx)
	page.BackfillPending, err = caseBackfillPending(ctx, q)
	if err != nil {
		return page, err
	}
	for _, p := range positions {
		summary, err := catalogCase(ctx, q, p.ID, &query, access)
		if err != nil {
			return page, err
		}
		page.Cases = append(page.Cases, summary)
	}
	return page, tx.Commit()
}

// caseSearch is one bound catalog query, shared by the counts and the page.
type caseSearch struct {
	where       string
	args        []any
	stage       string
	position    casePosition
	fingerprint string
	limit       int
}

func (r *CaseRepo) prepareCaseSearch(query cases.Query, access cases.AccessFilter) (*caseSearch, error) {
	bound := query
	bound.Cursor = ""
	fingerprint, err := listcursor.Fingerprint(struct {
		Query  cases.Query
		Access cases.AccessFilter
	}{bound, access})
	if err != nil {
		return nil, err
	}
	search := &caseSearch{
		fingerprint: fingerprint,
		limit:       query.Limit,
		position:    casePosition{At: store.FormatTimestamp(r.now())},
		stage:       "1",
	}
	if query.Cursor != "" {
		search.position, err = listcursor.Decode[casePosition](query.Cursor, 1, "cases", fingerprint, 4096)
		if err != nil {
			return nil, cases.ErrCursorInvalid
		}
	}
	switch query.Stage {
	case "worked":
		search.stage = "c.worked = 1"
	case "no_work":
		search.stage = "c.worked = 0"
	}
	search.where, search.args, err = casePredicate(query, access)
	if err != nil {
		return nil, err
	}
	return search, nil
}

// cutoff is the placeholder that follows the predicate arguments.
func (s *caseSearch) cutoff() string {
	return fmt.Sprintf("?%d", len(s.args)+1)
}

func (s *caseSearch) boundArgs() []any {
	return append(append([]any{}, s.args...), s.position.At)
}

func (s *caseSearch) count(ctx context.Context, tx *sql.Tx, page *cases.Page) error {
	// #nosec G202 -- predicates are fixed templates with bound placeholders only.
	statement := "SELECT COALESCE(SUM(CASE WHEN " + s.stage + " THEN 1 ELSE 0 END),0), " +
		"COALESCE(SUM(CASE WHEN c.worked = 0 THEN 1 ELSE 0 END),0), " +
		"COALESCE(SUM(CASE WHEN c.updated_at > " + s.cutoff() + " AND " + s.stage + " THEN 1 ELSE 0 END),0) " +
		"FROM cases c WHERE " + s.where
	return tx.QueryRowContext(ctx, statement, s.boundArgs()...).
		Scan(&page.Total, &page.NoWorkTotal, &page.ChangedSince)
}

// positions reads one more row than the page, so the caller knows whether a next page exists.
func (s *caseSearch) positions(ctx context.Context, tx *sql.Tx) ([]casePosition, error) {
	// #nosec G202 -- predicates are fixed templates with bound placeholders only.
	statement := "SELECT c.id, c.needs_operator, c.updated_at FROM cases c WHERE " + s.where +
		" AND " + s.stage + " AND c.updated_at <= " + s.cutoff()
	args := s.boundArgs()
	if s.position.ID != "" {
		statement += " AND (c.needs_operator,c.updated_at,c.id) < (?,?,?)"
		args = append(args, s.position.NeedsOperator, s.position.UpdatedAt, s.position.ID)
	}
	statement += " ORDER BY c.needs_operator DESC,c.updated_at DESC,c.id DESC LIMIT ?"
	args = append(args, s.limit+1)
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	positions := []casePosition{}
	for rows.Next() {
		p := casePosition{At: s.position.At}
		if err := rows.Scan(&p.ID, &p.NeedsOperator, &p.UpdatedAt); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		positions = append(positions, p)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return positions, nil
}

func caseBackfillPending(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
	metadata, err := q.GetAppMetadata(ctx, caseBackfillKey)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	position := caseBackfillPosition{}
	if err := json.Unmarshal([]byte(metadata), &position); err != nil {
		return false, err
	}
	return !position.Complete, nil
}

// catalogCase loads one case and bounds it to what a catalog row shows.
func catalogCase(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
	query *cases.Query,
	access cases.AccessFilter,
) (cases.Summary, error) {
	snapshot, err := loadCaseSnapshot(ctx, q, id)
	if err != nil {
		return cases.Summary{}, err
	}
	assembled, err := cases.AssembleForAccess(&snapshot, access)
	if err != nil {
		return cases.Summary{}, err
	}
	summary := assembled.Summary
	if summary.Origin.Accessible && query.Search != "" {
		summary.MatchedSignal = matchedCaseSignal(summary.Origin.Signals, query.Search)
	}
	if query.SessionID != "" {
		summary.SessionAttemptID = latestSessionAttempt(assembled.Steps, query.SessionID)
	}
	summary.Title, _ = cases.BoundText(summary.Title, 280)
	boundCaseSignals(summary.Origin.Signals)
	if summary.Origin.Accessible && len(summary.Origin.Signals) > 0 {
		summary.Origin.Signals = summary.Origin.Signals[:1]
	}
	return summary, nil
}

// latestSessionAttempt is the latest attempt of a session among those that the reader may see.
func latestSessionAttempt(steps []cases.Step, sessionID string) string {
	latest, startedAt := "", ""
	for i := range steps {
		for j := range steps[i].Attempts {
			a := &steps[i].Attempts[j]
			if a.Session != nil && a.Session.Accessible && a.Session.SessionID == sessionID &&
				(latest == "" || a.StartedAt > startedAt) {
				latest, startedAt = a.ID, a.StartedAt
			}
		}
	}
	return latest
}

func matchedCaseSignal(signals []cases.Signal, search string) *cases.MatchedSignal {
	needle := searchtext.MatchKey(search)
	for index := range signals {
		signal := &signals[index]
		if strings.Contains(searchtext.MatchKey(signal.Key), needle) ||
			strings.Contains(searchtext.MatchKey(signal.Title), needle) ||
			strings.Contains(searchtext.MatchKey(signal.URL), needle) {
			title, _ := cases.BoundText(signal.Title, 280)
			return &cases.MatchedSignal{Key: signal.Key, Title: title}
		}
	}
	return nil
}

func boundCaseSignals(signals []cases.Signal) {
	for i := range signals {
		signal := &signals[i]
		var clipped bool
		signal.Title, clipped = cases.BoundText(signal.Title, 280)
		signal.Truncated = signal.Truncated || clipped
		signal.Summary, clipped = cases.BoundText(signal.Summary, 280)
		signal.Truncated = signal.Truncated || clipped
	}
}

// casePredicateBuilder collects the WHERE clauses with their bound arguments.
type casePredicateBuilder struct {
	args            []any
	where           []string
	origin, session string
}

// Catalog predicates share one owner so counts and pages cannot disagree on access.
func casePredicate(q cases.Query, access cases.AccessFilter) (string, []any, error) {
	b := &casePredicateBuilder{args: []any{}, origin: "1", session: "1"}
	if err := b.access(access); err != nil {
		return "", nil, err
	}
	b.search(q.Search)
	if err := b.filters(q); err != nil {
		return "", nil, err
	}
	b.window(q)
	return strings.Join(b.where, " AND "), b.args, nil
}

func (b *casePredicateBuilder) bind(value any) string {
	b.args = append(b.args, value)
	return fmt.Sprintf("?%d", len(b.args))
}

// bindList binds the values as one JSON array and returns the subquery that reads it.
func (b *casePredicateBuilder) bindList(values []string) (string, error) {
	data, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return "(SELECT value FROM json_each(" + b.bind(string(data)) + "))", nil
}

// attempts matches a case through an attempt the caller may read.
func (b *casePredicateBuilder) attempts(condition string) string {
	return "EXISTS (SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id " +
		"WHERE a.case_id=c.id AND " + b.session + condition + ")"
}

func (b *casePredicateBuilder) access(access cases.AccessFilter) error {
	spaces, err := json.Marshal(access.WorkspaceIDs)
	if err != nil {
		return err
	}
	if !access.AllProfiles {
		profile := b.bind(access.ProfileID)
		b.origin = "c.profile_id = " + profile
		b.session = "COALESCE(s.profile_id,a.profile_id) = " + profile
	}
	if !access.AllWorkspaces {
		workspaces := "(SELECT value FROM json_each(" + b.bind(string(spaces)) + "))"
		b.origin += " AND c.workspace_id IN " + workspaces
		b.session += " AND COALESCE(s.workspace_id,a.workspace_id) IN " + workspaces
	}
	b.where = append(b.where, "(("+b.origin+") OR "+b.attempts("")+")")
	return nil
}

func (b *casePredicateBuilder) search(text string) {
	if text == "" {
		return
	}
	search := b.bind(text)
	title := "instr(compozy_search_key(%s),compozy_search_key(" + search + "))>0"
	b.where = append(
		b.where,
		"("+b.origin+") AND (EXISTS (SELECT 1 FROM case_keys k WHERE k.case_id=c.id AND k.key="+search+")"+
			" OR EXISTS (SELECT 1 FROM case_signals sig WHERE sig.case_id=c.id AND (sig.url="+search+
			" OR "+fmt.Sprintf(title, "sig.title")+")) OR "+fmt.Sprintf(title, "c.title")+")",
	)
}

func (b *casePredicateBuilder) filters(q cases.Query) error {
	for _, filter := range []struct {
		values []string
		column string
	}{{q.States, "c.state"}, {q.Sources, "c.source_id"}} {
		if len(filter.values) == 0 {
			continue
		}
		list, err := b.bindList(filter.values)
		if err != nil {
			return err
		}
		b.where = append(b.where, filter.column+" IN "+list)
	}
	if len(q.States) > 0 {
		b.where = append(b.where, b.stateDisclosure())
	}
	if len(q.Sources) > 0 {
		b.where = append(b.where, "("+b.origin+")")
	}
	if len(q.WorkspaceIDs) > 0 {
		spaces, err := b.bindList(q.WorkspaceIDs)
		if err != nil {
			return err
		}
		b.where = append(
			b.where,
			"((("+b.origin+") AND c.workspace_id IN "+spaces+") OR "+
				b.attempts(" AND COALESCE(s.workspace_id,a.workspace_id) IN "+spaces)+")",
		)
	}
	if len(q.Agents) > 0 {
		agents, err := b.bindList(q.Agents)
		if err != nil {
			return err
		}
		b.where = append(
			b.where,
			"("+b.attempts(" AND a.agent_name IN "+agents)+" OR (("+b.origin+") AND "+
				"EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=c.instance_id AND i.agent_name IN "+agents+")))",
		)
	}
	return nil
}

// stateDisclosure keeps a state filter from revealing what the reader cannot see. The stored state is computed
// with full access. A reader of only part of a case matches it by the states that come from live attempts alone,
// which every reader shares. A stall does not qualify: a hidden result can cover it.
func (b *casePredicateBuilder) stateDisclosure() string {
	return "(c.state IN ('needs_operator','in_progress') OR ((" + b.origin + ") AND NOT EXISTS (" +
		"SELECT 1 FROM case_attempts a LEFT JOIN sessions s ON s.id=a.session_id " +
		"WHERE a.case_id=c.id AND NOT (" + b.session + "))))"
}

func (b *casePredicateBuilder) window(q cases.Query) {
	if q.SessionID != "" {
		b.where = append(b.where, b.attempts(" AND a.session_id="+b.bind(q.SessionID)))
	}
	if !q.Since.IsZero() {
		b.where = append(b.where, "c.updated_at >= "+b.bind(store.FormatTimestamp(q.Since)))
	}
	if !q.Until.IsZero() {
		b.where = append(b.where, "c.updated_at < "+b.bind(store.FormatTimestamp(q.Until)))
	}
}
