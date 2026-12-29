package searchdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

const selectConversation = `SELECT entry_key, sequence, author, occurred_at, content, sender_title
FROM messages
WHERE session_id = ?
ORDER BY sequence, id`

// Period selects the times from From, and before Before. A zero time is no limit.
type Period struct {
	From   time.Time
	Before time.Time
}

// Contains tells if the period has one time.
func (p Period) Contains(at time.Time) bool {
	from, before := p.bounds()
	return at.UnixMilli() >= from && at.UnixMilli() < before
}

func (p Period) bounds() (from, before int64) {
	from, before = math.MinInt64, math.MaxInt64
	if !p.From.IsZero() {
		from = p.From.UnixMilli()
	}
	if !p.Before.IsZero() {
		before = p.Before.UnixMilli()
	}
	return from, before
}

// FoundMessage is one stored message with its session.
type FoundMessage struct {
	ID        int64
	SessionID string
	Message
}

// snapshot runs every statement of read against the same state of the database.
func (s *Store) snapshot(ctx context.Context, read func(tx *sql.Tx) error) (err error) {
	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("store: begin search: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("store: close search: %w", rollbackErr))
		}
	}()
	return read(tx)
}

// pick returns the IDs of the first rows that a statement selects, as one operand for json_each. The last
// operand of the statement is its limit. It reports true when rows are left out.
func pick(ctx context.Context, tx *sql.Tx, statement string, args []any, limit int) (string, bool, error) {
	ids, more, err := pickIDs(ctx, tx, statement, args, limit)
	if err != nil {
		return "", false, err
	}
	picked, err := jsonList(ids)
	return picked, more, err
}

func pickIDs(
	ctx context.Context, tx *sql.Tx, statement string, args []any, limit int,
) (ids []int64, more bool, err error) {
	ids = []int64{}
	// dynamic-sql: sqlc cannot parse the MATCH operand of a table that it knows as a virtual table.
	err = readRows(ctx, tx, statement, append(args, limit+1), func(rows *sql.Rows) error {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	})
	return ids[:min(limit, len(ids))], len(ids) > limit, err
}

// jsonList writes values as one operand for json_each.
func jsonList[T any](values []T) (string, error) {
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("store: encode search values: %w", err)
	}
	return string(encoded), nil
}

// matchExpression quotes each phrase, so that no operator of the full-text syntax comes from a user.
func matchExpression(phrases []string, operator string) string {
	quoted := make([]string, len(phrases))
	for index, phrase := range phrases {
		quoted[index] = `"` + strings.ReplaceAll(phrase, `"`, `""`) + `"`
	}
	return strings.Join(quoted, operator)
}

// VisitConversation visits the indexed messages of one session in transcript order.
func (s *Store) VisitConversation(ctx context.Context, sessionID string, visit func(*Message)) error {
	// dynamic-sql: sqlc returns complete results, and this read must stream.
	return readRows(ctx, s.readDB, selectConversation, []any{sessionID}, func(rows *sql.Rows) error {
		var found Message
		if err := rows.Scan(
			&found.EntryKey, &found.Sequence, &found.Author, &found.OccurredAt, &found.Content, &found.SenderTitle,
		); err != nil {
			return err
		}
		visit(&found)
		return nil
	})
}

// VisitConversationWindow limits each side of the anchor. Without an anchor, the limit applies to the tail.
func (s *Store) VisitConversationWindow(
	ctx context.Context, sessionID string, anchor *int64, limit int, visit func(*Message),
) error {
	if limit <= 0 {
		return errors.New("store: the conversation window limit must be positive")
	}
	queries := sqlcgen.New(s.readDB)
	var rows []sqlcgen.Message
	var err error
	if anchor == nil {
		rows, err = queries.ListConversationTail(ctx, sqlcgen.ListConversationTailParams{
			SessionID: sessionID, RowLimit: int64(limit),
		})
		slices.Reverse(rows)
	} else {
		rows, err = queries.ListConversationNeighbors(ctx, sqlcgen.ListConversationNeighborsParams{
			SessionID: sessionID, Anchor: *anchor, RowLimit: int64(limit),
		})
	}
	if err != nil {
		return fmt.Errorf("store: read conversation window: %w", err)
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("store: visit conversation window: %w", err)
		}
		visit(&Message{
			EntryKey: row.EntryKey, Sequence: row.Sequence, Author: Author(row.Author),
			OccurredAt: row.OccurredAt, Content: row.Content, SenderTitle: row.SenderTitle,
		})
	}
	return nil
}

type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readRows(
	ctx context.Context, db rowQuerier, statement string, args []any, scan func(*sql.Rows) error,
) (err error) {
	rows, err := db.QueryContext(ctx, statement, args...)
	if err != nil {
		return fmt.Errorf("store: search: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("store: scan search row: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate search rows: %w", err)
	}
	return nil
}

// MessagesByID returns the messages that still exist, by their row ID.
func (s *Store) MessagesByID(ctx context.Context, ids []int64) (map[int64]FoundMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, err := jsonList(ids)
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.readDB).ListMessagesByID(ctx, encoded)
	if err != nil {
		return nil, fmt.Errorf("store: read found messages: %w", err)
	}
	messages := make(map[int64]FoundMessage, len(rows))
	for _, row := range rows {
		messages[row.ID] = FoundMessage{
			ID: row.ID, SessionID: row.SessionID,
			EntryKey: row.EntryKey, Sequence: row.Sequence, Author: Author(row.Author),
			OccurredAt: row.OccurredAt, Content: row.Content, SenderTitle: row.SenderTitle,
		}
	}
	return messages, nil
}
