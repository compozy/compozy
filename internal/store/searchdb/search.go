package searchdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

// The full-text table leads this join, so a rare word costs its own rows and not the permitted
// sessions. CROSS JOIN keeps the planner from another order.
const selectPhraseMatches = `SELECT m.id
FROM messages_fts CROSS JOIN messages AS m ON m.id = messages_fts.rowid
WHERE messages_fts MATCH ? AND m.session_id IN (SELECT value FROM json_each(?))
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`

// The unary plus keeps the index on session_id out, so the time index supplies the order and the
// read stops at the limit.
const selectNewestMessages = `SELECT m.id
FROM messages AS m
WHERE +m.session_id IN (SELECT value FROM json_each(?))
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`

const selectPickedMessages = `SELECT m.id, m.session_id, m.sequence, m.author, m.occurred_at, m.content
FROM json_each(?) AS pick CROSS JOIN messages AS m ON m.id = pick.value`

const selectConversation = `SELECT entry_key, sequence, author, occurred_at, content, sender_title
FROM messages
WHERE session_id = ?
ORDER BY sequence`

// TextQuery selects the messages that a search must read.
type TextQuery struct {
	// SessionIDs are the only sessions that can give a message or use a part of the limit.
	SessionIDs []string
	// Phrases are match keys of three or more characters. A message must have every phrase. Without
	// a phrase, the query selects the newest messages.
	Phrases []string
	Limit   int
}

// Candidate is one message that can match. Content is valid only during the visit.
type Candidate struct {
	ID         int64
	SessionID  string
	Sequence   int64
	Author     Author
	OccurredAt int64
	Content    string
}

// FoundMessage is one stored message with its session.
type FoundMessage struct {
	ID        int64
	SessionID string
	Message
}

// SearchMessages visits the newest candidates one at a time, because their text can be larger than
// the memory that one search may use. It reports true when it left older candidates out.
func (s *Store) SearchMessages(ctx context.Context, query TextQuery, visit func(*Candidate)) (more bool, err error) {
	if len(query.SessionIDs) == 0 {
		return false, nil
	}
	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, fmt.Errorf("store: begin message search: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("store: close message search: %w", rollbackErr))
		}
	}()
	ids, err := selectCandidates(ctx, tx, query)
	if err != nil {
		return false, err
	}
	if len(ids) > query.Limit {
		ids, more = ids[:query.Limit], true
	}
	picked, err := json.Marshal(ids)
	if err != nil {
		return false, fmt.Errorf("store: encode message candidates: %w", err)
	}
	return more, visitCandidates(ctx, tx, string(picked), visit)
}

func selectCandidates(ctx context.Context, tx *sql.Tx, query TextQuery) (ids []int64, err error) {
	permitted, err := json.Marshal(query.SessionIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode permitted sessions: %w", err)
	}
	statement, args := selectNewestMessages, []any{string(permitted), query.Limit + 1}
	if len(query.Phrases) > 0 {
		statement, args = selectPhraseMatches, append([]any{matchExpression(query.Phrases)}, args...)
	}
	// dynamic-sql: sqlc cannot parse the MATCH operand of a table that it knows as a virtual table.
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search messages: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	ids = []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan message candidate: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate message candidates: %w", err)
	}
	return ids, nil
}

// matchExpression quotes each phrase, so that no operator of the full-text syntax comes from a user.
func matchExpression(phrases []string) string {
	quoted := make([]string, len(phrases))
	for index, phrase := range phrases {
		quoted[index] = `"` + strings.ReplaceAll(phrase, `"`, `""`) + `"`
	}
	return strings.Join(quoted, " AND ")
}

func visitCandidates(ctx context.Context, tx *sql.Tx, picked string, visit func(*Candidate)) error {
	// dynamic-sql: sqlc returns complete results, and this read must stream.
	return readRows(ctx, tx, selectPickedMessages, picked, func(rows *sql.Rows) error {
		var found Candidate
		if err := rows.Scan(
			&found.ID, &found.SessionID, &found.Sequence, &found.Author, &found.OccurredAt, &found.Content,
		); err != nil {
			return err
		}
		visit(&found)
		return nil
	})
}

// VisitConversation visits the indexed messages of one session in transcript order.
func (s *Store) VisitConversation(ctx context.Context, sessionID string, visit func(*Message)) error {
	// dynamic-sql: sqlc returns complete results, and this read must stream.
	return readRows(ctx, s.readDB, selectConversation, sessionID, func(rows *sql.Rows) error {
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

type rowQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readRows(
	ctx context.Context, db rowQuerier, statement, argument string, scan func(*sql.Rows) error,
) (err error) {
	rows, err := db.QueryContext(ctx, statement, argument)
	if err != nil {
		return fmt.Errorf("store: read messages: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("store: scan message: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate messages: %w", err)
	}
	return nil
}

// MessagesByID returns the messages that still exist, by their row ID.
func (s *Store) MessagesByID(ctx context.Context, ids []int64) (map[int64]FoundMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("store: encode message IDs: %w", err)
	}
	rows, err := sqlcgen.New(s.readDB).ListMessagesByID(ctx, string(encoded))
	if err != nil {
		return nil, fmt.Errorf("store: read found messages: %w", err)
	}
	messages := make(map[int64]FoundMessage, len(rows))
	for _, row := range rows {
		messages[row.ID] = FoundMessage{ID: row.ID, SessionID: row.SessionID, Message: Message{
			EntryKey: row.EntryKey, Sequence: row.Sequence, Author: Author(row.Author),
			OccurredAt: row.OccurredAt, Content: row.Content, SenderTitle: row.SenderTitle,
		}}
	}
	return messages, nil
}
