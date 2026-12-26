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
	beforePosition = `(m.occurred_at, m.id) < (?, ?) AND m.occurred_at >= ?
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT ?`

	newestPermitted = `m.session_id IN (SELECT value FROM json_each(?))
	AND m.author IN (SELECT value FROM json_each(?))
	AND ` + beforePosition

	// The inner query sorts only IDs. Its LIMIT preserves its order and keeps SQLite from flattening
	// it into the outer join. CROSS JOIN streams the text in that order without a second ID list.
	phraseIDs = `SELECT msg.id, msg.session_id, msg.author, msg.occurred_at, msg.content
FROM (SELECT m.id
FROM messages_fts CROSS JOIN messages AS m ON m.id = messages_fts.rowid
WHERE messages_fts MATCH ? AND `
	phraseText          = `) AS pick CROSS JOIN messages AS msg ON msg.id = pick.id`
	selectPhraseMatches = phraseIDs + newestPermitted + phraseText
	selectProbeMessages = phraseIDs + beforePosition + phraseText

	// The unary plus keeps the index on session_id out, so the time index supplies the order and the
	// read stops at the limit.
	selectNewestMessages = `SELECT m.id, m.session_id, m.author, m.occurred_at, m.content
FROM messages AS m WHERE +` + newestPermitted

	// Without the name of the index, the planner can read every session in the order of time.
	selectSessionMessages = `SELECT m.id FROM messages AS m INDEXED BY messages_by_session WHERE ` + newestPermitted

	// The limit stops the count, and the join reads no session after it.
	countSessionMessages = `SELECT COUNT(*) FROM (
	SELECT 1 FROM json_each(?) AS scope CROSS JOIN messages AS m ON m.session_id = scope.value LIMIT ?
)`

	selectPickedMessages = `SELECT m.id, m.session_id, m.author, m.occurred_at, m.content
FROM json_each(?) AS pick CROSS JOIN messages AS m ON m.id = pick.value`

	selectMessagesBefore = `SELECT m.id, m.session_id, m.author, m.occurred_at, m.content
FROM messages AS m WHERE ` + beforePosition
)

const (
	// readBlock is the number of messages that a read takes before it decides again if it continues.
	readBlock = 500
	// messageCost is the cost to read and fold one message, in matches that the full-text index finds,
	// checks and sorts.
	messageCost = 3
	// scopeMessages is the largest number of IDs that a read by session holds in memory. The sessions give
	// their messages without a check of the words, so the number of candidates is no limit for them.
	scopeMessages = 10_000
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
		if len(query.Phrases) == 0 {
			return reader.readPicked(ctx, tx)
		}
		if done, err := reader.readByTime(ctx, tx); done || err != nil {
			return err
		}
		if done, err := reader.readBySession(ctx, tx); done || err != nil {
			return err
		}
		return reader.readPicked(ctx, tx)
	})
	return reader.more && err == nil, err
}

// messageReader reads the messages of one query from the newest to the oldest.
type messageReader struct {
	query    *TextQuery
	visit    func(*Candidate)
	sessions map[string]struct{}
	// phrases are the phrases of the query in the form of the full-text index.
	phrases []string
	// probe is one trigram that matched only complete phrases in the time sample.
	probe string
	// from is the first time of the period. The next message is before the position of at and id.
	from, at, id int64
	// left is the number of candidates that the limit still permits.
	left int
	more bool
	// indexCost is the cost of the full-text index for the candidates that are left.
	indexCost int64
}

// readByTime reads each message in the order of time and stops at the limit. The full-text index finds and
// sorts every match before it knows the newest ones, so a common word costs less here. It returns false
// when another read must find the other candidates.
func (r *messageReader) readByTime(ctx context.Context, tx *sql.Tx) (done bool, err error) {
	// The last ID is near the number of messages, and a count reads all of them.
	stored, err := sqlcgen.New(tx).GetLastMessageID(ctx)
	if err != nil {
		return false, fmt.Errorf("store: read the last message: %w", err)
	}
	r.sessions = idSet(r.query.SessionIDs)
	for _, phrase := range r.query.Phrases {
		r.phrases = append(r.phrases, indexedForm.Replace(phrase))
	}
	r.probe = firstTrigram(r.phrases)
	for {
		var read, matched, taken int64
		position := []any{r.at, r.id, r.from, readBlock}
		// dynamic-sql: sqlc returns complete results, and this read must stream.
		err := readRows(ctx, tx, selectMessagesBefore, position, func(rows *sql.Rows) error {
			if r.more {
				return nil
			}
			found, err := scanCandidate(rows)
			if err != nil {
				return err
			}
			read++
			r.at, r.id = found.OccurredAt, found.ID
			if !r.sampleMatch(found.Key) {
				return nil
			}
			matched++
			if r.permits(&found) {
				taken++
				r.take(&found)
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		if r.more || read < readBlock {
			return true, nil
		}
		if !r.timeCostsLess(matched, taken, stored) {
			if taken < 2 || taken != matched {
				r.probe = ""
			}
			return false, nil
		}
	}
}

func (r *messageReader) permits(found *Candidate) bool {
	_, ok := r.sessions[found.SessionID]
	return ok && slices.Contains(r.query.Authors, found.Author)
}

func (r *messageReader) sampleMatch(key string) bool {
	if hasPhrases(key, r.phrases) {
		return true
	}
	if r.probe != "" && strings.Contains(key, r.probe) {
		r.probe = ""
	}
	return false
}

// firstTrigram selects one posting list for a single word. Other queries use the full index expression.
func firstTrigram(phrases []string) string {
	const width = 3
	if len(phrases) != 1 || len(phrases[0]) <= width {
		return ""
	}
	start := phrases[0][:width]
	for _, char := range start {
		if char < 'a' || char > 'z' {
			return ""
		}
	}
	return start
}

// timeCostsLess compares the read by time with the full-text index for the candidates that are left. The last
// block gives the share of the messages that match, and the share that the search takes.
func (r *messageReader) timeCostsLess(matched, taken, stored int64) bool {
	left := int64(r.left) + 1
	byTime := stored
	if taken > 0 {
		byTime = min(left*readBlock/taken, stored)
	}
	r.indexCost = stored*matched/readBlock + messageCost*min(left, stored*taken/readBlock)
	return messageCost*byTime <= r.indexCost
}

// readBySession reads the messages of the permitted sessions only. It returns false when they are too many,
// because the full-text index then costs less or holds fewer IDs.
func (r *messageReader) readBySession(ctx context.Context, tx *sql.Tx) (done bool, err error) {
	most := int(min(r.indexCost/messageCost, scopeMessages))
	if len(r.query.SessionIDs) > most {
		return false, nil
	}
	args, err := r.permitted()
	if err != nil {
		return false, err
	}
	var stored int
	// dynamic-sql: the statement stays beside the reads that it selects, and every value is parameterized.
	if err := tx.QueryRowContext(ctx, countSessionMessages, args[0], most+1).Scan(&stored); err != nil {
		return false, fmt.Errorf("store: count the messages of a scope: %w", err)
	}
	if stored > most {
		return false, nil
	}
	ids, _, err := pickIDs(ctx, tx, selectSessionMessages, args, stored)
	if err != nil {
		return false, err
	}
	for block := range slices.Chunk(ids, readBlock) {
		picked, err := jsonList(block)
		if err != nil {
			return false, err
		}
		if err := r.readText(ctx, tx, picked, func(found *Candidate) {
			if hasPhrases(found.Key, r.phrases) {
				r.take(found)
			}
		}); err != nil {
			return false, err
		}
		if r.more {
			break
		}
	}
	return true, nil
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

// permitted returns the operands of newestPermitted without its limit.
func (r *messageReader) permitted() ([]any, error) {
	sessions, err := jsonList(r.query.SessionIDs)
	if err != nil {
		return nil, err
	}
	authors, err := jsonList(r.query.Authors)
	if err != nil {
		return nil, err
	}
	return []any{sessions, authors, r.at, r.id, r.from}, nil
}

// readPicked streams the permitted candidates with one extra row to detect truncation.
func (r *messageReader) readPicked(ctx context.Context, tx *sql.Tx) error {
	if r.probe != "" {
		if done, err := r.readProbe(ctx, tx); done || err != nil {
			return err
		}
	}
	statement := selectNewestMessages
	args, err := r.permitted()
	if err != nil {
		return err
	}
	if len(r.query.Phrases) > 0 {
		statement = selectPhraseMatches
		args = append([]any{matchExpression(r.query.Phrases, " AND ")}, args...)
	}
	// dynamic-sql: sqlc cannot parse MATCH on the full-text table. The row data must stream.
	return readRows(ctx, tx, statement, append(args, r.left+1), func(rows *sql.Rows) error {
		if r.left == 0 {
			r.more = true
			return nil
		}
		found, err := scanCandidate(rows)
		if err != nil {
			return err
		}
		r.take(&found)
		return nil
	})
}

// readProbe skips the positional intersection of the posting lists when one trigram
// was as selective as the full phrase. Check each key before it uses the limit. If the
// estimate was wrong, resume the exact query strictly after the last examined row.
func (r *messageReader) readProbe(ctx context.Context, tx *sql.Tx) (done bool, err error) {
	// As in the time sample, the SQL limit bounds inspected rows. The caller's scope,
	// author and full phrase decide which rows may consume the candidate limit.
	limit, read := r.left+1, 0
	args := []any{matchExpression([]string{r.probe}, " AND "), r.at, r.id, r.from, limit}
	// dynamic-sql: sqlc cannot parse MATCH on the full-text table. The row data must stream.
	err = readRows(ctx, tx, selectProbeMessages, args, func(rows *sql.Rows) error {
		found, content, err := scanMessage(rows)
		if err != nil {
			return err
		}
		read++
		r.at, r.id = found.OccurredAt, found.ID
		if !r.permits(&found) {
			return nil
		}
		found.Key = searchtext.MatchKey(content)
		if hasPhrases(found.Key, r.phrases) {
			r.take(&found)
		}
		return nil
	})
	return r.more || read < limit, err
}

func (r *messageReader) readText(ctx context.Context, tx *sql.Tx, picked string, visit func(*Candidate)) error {
	// dynamic-sql: sqlc returns complete results, and this read must stream.
	return readRows(ctx, tx, selectPickedMessages, []any{picked}, func(rows *sql.Rows) error {
		found, err := scanCandidate(rows)
		if err != nil {
			return err
		}
		visit(&found)
		return nil
	})
}

func scanCandidate(rows *sql.Rows) (Candidate, error) {
	found, content, err := scanMessage(rows)
	found.Key = searchtext.MatchKey(content)
	return found, err
}

func scanMessage(rows *sql.Rows) (Candidate, string, error) {
	var found Candidate
	var author, content string
	err := rows.Scan(&found.ID, &found.SessionID, &author, &found.OccurredAt, &content)
	found.Author = Author(author)
	return found, content, err
}
