package searchdb

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

// Each statement selects the messages before one position, which is a time and an ID.
const (
	// The full-text table leads this join, so a rare word costs its own rows and not the permitted
	// sessions. CROSS JOIN keeps the planner from another order.
	selectPhraseMatches = `SELECT m.id
FROM messages_fts CROSS JOIN messages AS m ON m.id = messages_fts.rowid
WHERE messages_fts MATCH ? AND m.session_id IN (SELECT value FROM json_each(?))
	AND m.author IN (SELECT value FROM json_each(?))
	AND (m.occurred_at, m.id) < (?, ?) AND m.occurred_at >= ?
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`

	// The unary plus keeps the index on session_id out, so the time index supplies the order and the
	// read stops at the limit.
	selectNewestMessages = `SELECT m.id
FROM messages AS m
WHERE +m.session_id IN (SELECT value FROM json_each(?))
	AND m.author IN (SELECT value FROM json_each(?))
	AND (m.occurred_at, m.id) < (?, ?) AND m.occurred_at >= ?
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`

	selectPickedMessages = `SELECT m.id, m.session_id, m.author, m.occurred_at, m.content
FROM json_each(?) AS pick CROSS JOIN messages AS m ON m.id = pick.value`

	selectMessagesBefore = `SELECT m.id, m.session_id, m.author, m.occurred_at, m.content
FROM messages AS m
WHERE (m.occurred_at, m.id) < (?, ?) AND m.occurred_at >= ?
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`
)

const (
	// timeBlock is the number of messages that a read by time takes before it compares the costs again.
	timeBlock = 500
	// messageCost is the cost to read and fold one message, in matches that the full-text index finds,
	// checks and sorts.
	messageCost = 3
)

var everyAuthor = []Author{AuthorOperator, AuthorAgent, AuthorSession, AuthorAutomation}

// indexedForm joins the few characters that the full-text tokenizer does not separate, and a match key does.
var indexedForm = strings.NewReplacer(
	"\ufffe", "\ufffd", "\uffff", "\ufffd",
	"\u017f", "s", "\u00b5", "\u03bc", "\u03d0", "\u03b2", "\u03d1", "\u03b8", "\u03d5", "\u03c6",
	"\u03d6", "\u03c0", "\u03f0", "\u03ba", "\u03f1", "\u03c1", "\u03f5", "\u03b5",
)

// TextQuery selects the messages that a search must read.
type TextQuery struct {
	// SessionIDs are the only sessions that can give a message or use a part of the limit.
	SessionIDs []string
	// Phrases are match keys of three or more characters. A message must have every phrase. Without
	// a phrase, the query selects the newest messages.
	Phrases []string
	// Authors are the only authors that can give a message. Without one, every author can.
	Authors []Author
	Period  Period
	Limit   int
}

// Candidate is one message that can match. Key is the match key of its text, valid only during the visit.
type Candidate struct {
	ID         int64
	SessionID  string
	Author     Author
	OccurredAt int64
	Key        string
}

// SearchMessages visits the newest candidates one at a time, because their text can be larger than
// the memory that one search may use. It reports true when it left older candidates out.
func (s *Store) SearchMessages(ctx context.Context, query TextQuery, visit func(*Candidate)) (more bool, err error) {
	if len(query.SessionIDs) == 0 {
		return false, nil
	}
	if len(query.Authors) == 0 {
		query.Authors = everyAuthor
	}
	reader := messageReader{query: &query, left: query.Limit, visit: visit}
	reader.from, reader.at = query.Period.bounds()
	reader.id = math.MinInt64
	err = s.snapshot(ctx, func(tx *sql.Tx) error {
		if len(query.Phrases) > 0 {
			if done, err := reader.readByTime(ctx, tx); done || err != nil {
				return err
			}
		}
		return reader.readPicked(ctx, tx)
	})
	return reader.more && err == nil, err
}

// messageReader reads the messages of one query from the newest to the oldest.
type messageReader struct {
	query *TextQuery
	visit func(*Candidate)
	// from is the first time of the period. The next message is before the position of at and id.
	from, at, id int64
	// left is the number of candidates that the limit still permits.
	left int
	more bool
}

// readByTime reads each message in the order of time and stops at the limit. The full-text index finds and
// sorts every match before it knows the newest ones, so a common word costs less here. It returns false
// when the index must find the other candidates.
func (r *messageReader) readByTime(ctx context.Context, tx *sql.Tx) (done bool, err error) {
	// The last ID is near the number of messages, and a count reads all of them.
	stored, err := sqlcgen.New(tx).GetLastMessageID(ctx)
	if err != nil {
		return false, fmt.Errorf("store: read the last message: %w", err)
	}
	permitted := idSet(r.query.SessionIDs)
	phrases := make([]string, len(r.query.Phrases))
	for index, phrase := range r.query.Phrases {
		phrases[index] = indexedForm.Replace(phrase)
	}
	for {
		var read, matched int64
		// dynamic-sql: sqlc returns complete results, and this read must stream.
		err := readRows(
			ctx,
			tx,
			selectMessagesBefore,
			[]any{r.at, r.id, r.from, timeBlock},
			func(rows *sql.Rows) error {
				if r.more {
					return nil
				}
				found, err := scanCandidate(rows)
				if err != nil {
					return err
				}
				read++
				r.at, r.id = found.OccurredAt, found.ID
				if _, ok := permitted[found.SessionID]; ok && r.accepts(&found) && hasPhrases(found.Key, phrases) {
					matched++
					r.take(&found)
				}
				return nil
			},
		)
		if err != nil {
			return false, err
		}
		if r.more || read < timeBlock {
			return true, nil
		}
		if !timeCostsLess(matched, int64(r.left)+1, stored) {
			return false, nil
		}
	}
}

// timeCostsLess compares the two reads for the candidates that are left, with the share of the messages
// that matched in the last block.
func timeCostsLess(matched, left, stored int64) bool {
	if matched == 0 {
		return false
	}
	byTime := min(left*timeBlock/matched, stored)
	byIndex := stored * matched / timeBlock
	return messageCost*byTime <= byIndex+messageCost*min(left, byIndex)
}

func (r *messageReader) accepts(found *Candidate) bool {
	return slices.Contains(r.query.Authors, found.Author)
}

// hasPhrases tells if the full-text index finds the message of key. The index has no text after a zero
// character, because the SQL function that folds the text reads it as a C string.
func hasPhrases(key string, phrases []string) bool {
	key, _, _ = strings.Cut(key, "\x00")
	return containsAll(key, phrases) || containsAll(indexedForm.Replace(key), phrases)
}

func containsAll(key string, phrases []string) bool {
	for _, phrase := range phrases {
		if !strings.Contains(key, phrase) {
			return false
		}
	}
	return true
}

func (r *messageReader) take(found *Candidate) {
	if r.left == 0 {
		r.more = true
		return
	}
	r.left--
	r.visit(found)
}

// readPicked selects the candidates first and then reads their text in the same order.
func (r *messageReader) readPicked(ctx context.Context, tx *sql.Tx) error {
	permitted, err := jsonList(r.query.SessionIDs)
	if err != nil {
		return err
	}
	authors, err := jsonList(r.query.Authors)
	if err != nil {
		return err
	}
	statement, args := selectNewestMessages, []any{permitted, authors, r.at, r.id, r.from}
	if len(r.query.Phrases) > 0 {
		statement = selectPhraseMatches
		args = append([]any{matchExpression(r.query.Phrases, " AND ")}, args...)
	}
	picked, more, err := pick(ctx, tx, statement, args, r.left)
	if err != nil {
		return err
	}
	r.more = more
	// dynamic-sql: sqlc returns complete results, and this read must stream.
	return readRows(ctx, tx, selectPickedMessages, []any{picked}, func(rows *sql.Rows) error {
		found, err := scanCandidate(rows)
		if err != nil {
			return err
		}
		r.visit(&found)
		return nil
	})
}

func scanCandidate(rows *sql.Rows) (Candidate, error) {
	var found Candidate
	var author, content string
	err := rows.Scan(&found.ID, &found.SessionID, &author, &found.OccurredAt, &content)
	found.Author, found.Key = Author(author), searchtext.MatchKey(content)
	return found, err
}
