package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"math"
	"unicode/utf8"

	sdk "github.com/compozy/compozy/sdk/go"
)

const (
	defaultReadLimit = 20
	maxReadLimit     = 100
	maxReadBytes     = 256 * 1024
)

type readInput struct {
	After      *int   `json:"after,omitempty"`
	Limit      *int   `json:"limit,omitempty"`
	Seq        *int   `json:"seq,omitempty"`
	Author     string `json:"author,omitempty"`
	Kind       string `json:"kind,omitempty"`
	MentionsMe bool   `json:"mentions_me,omitempty"`
	Advance    *bool  `json:"advance,omitempty"`
	SwarmID    string `json:"swarm_id,omitempty"`
}

type readResult struct {
	Messages []feedMessage `json:"messages"`
	ReadSeq  *int          `json:"read_seq,omitempty"`
	More     bool          `json:"more"`
	Limit    int           `json:"limit"`
	Warnings []string      `json:"warnings,omitempty"`
}

type feedMessage struct {
	Seq       int           `json:"seq"`
	Time      string        `json:"time"`
	Author    messageAuthor `json:"author"`
	Kind      string        `json:"kind"`
	Text      string        `json:"text"`
	Mentions  []string      `json:"mentions"`
	Cites     []int         `json:"cites"`
	Captures  []capture     `json:"captures,omitempty"`
	Truncated bool          `json:"truncated,omitempty"`
}

type messageAuthor struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func read(ctx context.Context, c call, in readInput) (readResult, error) {
	if err := validateRead(in); err != nil {
		return readResult{}, err
	}
	a, err := c.actor(ctx)
	if err != nil {
		return readResult{}, err
	}
	a.swarmID, err = resolveSwarm(a, in.SwarmID)
	if err != nil {
		return readResult{}, err
	}
	if c.db.readOnly || !a.hasRoster() {
		return readFeed(ctx, c.db, a, in, false)
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		return readResult{}, err
	}
	var result readResult
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		result, err = readFeed(ctx, tx, a, in, true)
		return err
	})
	unlock()
	if err == nil && c.host != nil && len(result.Messages) > 0 {
		if err := reconcileReadAdmission(ctx, c, a); err != nil {
			// The read is already committed. Reconcile again from its durable cursor.
			slog.WarnContext(ctx, "Could not settle a Swarm wake after reading", "swarm_id", a.swarmID, "error", err)
		}
	}
	return result, err
}

func validateRead(in readInput) error {
	switch {
	case in.After != nil && *in.After < 0:
		return invalid("after", "use a nonnegative message number")
	case in.Limit != nil && *in.Limit < 1:
		return invalid(fieldLimit, "use a positive page limit")
	case in.Seq != nil && *in.Seq < 1:
		return invalid("seq", "use a positive message number")
	}
	switch in.Kind {
	case "", "brief", kindNote, kindBlocked, kindDone, kindError, system:
		return nil
	default:
		return invalid("kind", "use a feed message kind")
	}
}

func (a actor) hasRoster() bool {
	return a.role == roleLead || a.role == roleMember || a.role == roleHelper
}

type feedQuery interface {
	rowQuery
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func readFeed(ctx context.Context, q feedQuery, a actor, in readInput, update bool) (readResult, error) {
	state, err := messageSwarmState(ctx, q, a.swarmID)
	if err != nil {
		return readResult{}, err
	}
	page := readResult{Messages: []feedMessage{}, Limit: defaultReadLimit}
	if in.Limit != nil {
		page.Limit = min(*in.Limit, maxReadLimit)
		if *in.Limit > maxReadLimit {
			page.Warnings = []string{"Read limit was reduced to 100. Larger limits will be rejected from v0.9.0."}
		}
	}
	after := 0
	if a.hasRoster() {
		page.ReadSeq = new(int)
		err := q.QueryRowContext(ctx, "SELECT read_seq, state FROM members WHERE swarm_id = ? AND name = ?",
			a.swarmID, a.name).Scan(page.ReadSeq, &a.memberState)
		if err != nil {
			return readResult{}, err
		}
		after = *page.ReadSeq
	}
	if in.After != nil {
		after = *in.After
	}
	if in.Seq != nil {
		page.Limit = 1
	}
	if err := loadReadPage(ctx, q, a, in, &page, after); err != nil {
		return readResult{}, err
	}
	if in.Seq != nil && len(page.Messages) == 0 {
		return readResult{}, failure("message_not_found", "Message not found.", details{"seq": *in.Seq})
	}
	if update && state != stateFinished && a.memberState == stateLive {
		err = applyRead(ctx, q, a, in, &page)
	}
	return page, err
}

func loadReadPage(
	ctx context.Context, q feedQuery, a actor, in readInput, result *readResult, after int,
) (err error) {
	var seq any
	if in.Seq != nil {
		seq, after, in.Author, in.Kind, in.MentionsMe = *in.Seq, 0, "", "", false
	}
	rows, err := q.QueryContext(ctx, `SELECT seq, time, author_name, author_kind, kind, text, mentions_json, cites_json,
		(SELECT json_group_array(json_object('id', c.id, 'series', c.series, 'caption', c.caption,
			'bytes', c.bytes, 'width', c.width, 'height', c.height) ORDER BY c.rowid)
		 FROM captures c WHERE c.swarm_id = m.swarm_id AND c.seq = m.seq)
		FROM messages m WHERE swarm_id = ? AND seq > ? AND (? IS NULL OR seq = ?)
			AND (? = '' OR author_name = ?) AND (? = '' OR kind = ?)
			AND (NOT ? OR EXISTS (SELECT 1 FROM json_each(m.mentions_json) WHERE value = ?))
		ORDER BY seq LIMIT ?`, a.swarmID, after, seq, seq, in.Author, in.Author, in.Kind, in.Kind,
		in.MentionsMe, a.name, result.Limit+1)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	return collectReadPage(rows, result)
}

func collectReadPage(rows *sql.Rows, result *readResult) error {
	size, err := readPageOverhead(result)
	if err != nil {
		return err
	}
	for rows.Next() {
		if len(result.Messages) == result.Limit {
			result.More = true
			break
		}
		message, err := scanFeedMessage(rows)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(message)
		if err != nil {
			return err
		}
		if len(result.Messages) > 0 {
			size++ // comma between messages
		}
		if size+len(encoded) > maxReadBytes {
			if len(result.Messages) > 0 {
				result.More = true
				break
			}
			message, encoded, err = truncateFeedMessage(message, maxReadBytes-size)
			if err != nil {
				return err
			}
		}
		size += len(encoded)
		result.Messages = append(result.Messages, message)
	}
	return rows.Err()
}

func truncateFeedMessage(message feedMessage, limit int) (feedMessage, []byte, error) {
	message.Truncated = true
	// Limit historical metadata first. Preserve the message number so callers can page past it.
	message.Captures = message.Captures[:min(maxCaptures, len(message.Captures))]
	for i := range message.Captures {
		message.Captures[i].Caption = feedExcerpt(message.Captures[i].Caption, maxCaptionBytes)
		message.Captures[i].Series = feedExcerpt(message.Captures[i].Series, maxSeriesBytes)
	}
	message.Mentions = message.Mentions[:min(len(message.Mentions), 64)]
	for i := range message.Mentions {
		message.Mentions[i] = feedExcerpt(message.Mentions[i], maxSeriesBytes)
	}
	message.Cites = message.Cites[:min(len(message.Cites), 64)]
	encoded, err := json.Marshal(message)
	if err == nil && len(encoded) > limit {
		message.Text = feedExcerpt(message.Text, 8*1024)
		encoded, err = json.Marshal(message)
	}
	return message, encoded, err
}

func feedExcerpt(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}

func readPageOverhead(result *readResult) (int, error) {
	// Reserve the widest cursor and envelope counters before selecting messages.
	base := *result
	if base.ReadSeq != nil {
		base.ReadSeq = new(math.MaxInt)
	}
	envelope, err := sdk.StructuredResult(base)
	if err != nil {
		return 0, err
	}
	envelope.Bytes, envelope.DurationMS = maxReadBytes, math.MaxInt64
	encoded, err := json.Marshal(envelope)
	return len(encoded), err
}

func scanFeedMessage(rows *sql.Rows) (feedMessage, error) {
	var message feedMessage
	var mentions, cites, captures string
	if err := rows.Scan(&message.Seq, &message.Time, &message.Author.Name, &message.Author.Kind,
		&message.Kind, &message.Text, &mentions, &cites, &captures); err != nil {
		return feedMessage{}, err
	}
	return message, errors.Join(
		jsonv2.Unmarshal([]byte(mentions), &message.Mentions),
		jsonv2.Unmarshal([]byte(cites), &message.Cites),
		jsonv2.Unmarshal([]byte(captures), &message.Captures),
	)
}

func applyRead(ctx context.Context, q feedQuery, a actor, in readInput, page *readResult) error {
	var lastReturned int
	if n := len(page.Messages); n > 0 {
		lastReturned = page.Messages[n-1].Seq
		if err := consumeReadWake(ctx, q, a, lastReturned); err != nil {
			return err
		}
	}
	filtered := in.Author != "" || in.Kind != "" || in.MentionsMe
	advance := !filtered
	if in.Advance != nil {
		advance = *in.Advance
	}
	if in.Seq != nil || !advance {
		return nil
	}
	if lastReturned <= *page.ReadSeq {
		return nil
	}
	_, err := q.ExecContext(ctx, "UPDATE members SET read_seq = ? WHERE swarm_id = ? AND name = ?",
		lastReturned, a.swarmID, a.name)
	page.ReadSeq = new(lastReturned)
	return err
}
