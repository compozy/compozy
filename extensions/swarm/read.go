package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/compozy/compozy/sdk/go"
)

const (
	defaultReadLimit = 20
	maxReadLimit     = 100
	maxReadBytes     = 256 * 1024
	viewFull         = "full"
	viewFocus        = "focus"
	focusExcerpt     = 500
	emptyReadHint    = "No new messages. Do not poll. Swarm wakes you when a message addresses you."
)

type readInput struct {
	After      *int   `json:"after,omitempty"`
	Limit      *int   `json:"limit,omitempty"`
	Seq        *int   `json:"seq,omitempty"`
	Author     string `json:"author,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Highlights bool   `json:"highlights,omitempty"`
	MentionsMe bool   `json:"mentions_me,omitempty"`
	Advance    *bool  `json:"advance,omitempty"`
	View       string `json:"view,omitempty"`
	SwarmID    string `json:"swarm_id,omitempty"`
}

type readResult struct {
	Messages []feedMessage `json:"messages"`
	ReadSeq  *int          `json:"read_seq,omitempty"`
	More     bool          `json:"more"`
	Limit    int           `json:"limit"`
	Warnings []string      `json:"warnings,omitempty"`
	Next     string        `json:"next,omitempty"`
}

type feedMessage struct {
	Seq       int           `json:"seq"`
	Time      string        `json:"time"`
	Author    messageAuthor `json:"author"`
	Kind      string        `json:"kind"`
	Headline  string        `json:"headline,omitempty"`
	Text      string        `json:"text"`
	ReplyTo   int           `json:"reply_to,omitempty"`
	Via       string        `json:"via,omitempty"`
	Mentions  []string      `json:"mentions"`
	Cites     []int         `json:"cites"`
	Captures  []capture     `json:"captures,omitempty"`
	Truncated bool          `json:"truncated,omitempty"`
	Excerpt   bool          `json:"excerpt,omitempty"`
	// ReportedBy is "operator" when the CLI filed this report for the author.
	ReportedBy string `json:"reported_by,omitempty"`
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
	a, a.swarmID, err = resolveReadableSwarm(a, in.SwarmID)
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
		if err := a.checkSession(ctx, tx); err != nil {
			return err
		}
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
	case in.View != "" && in.View != viewFull && in.View != viewFocus:
		return invalid("view", "use full or focus")
	case in.Highlights && (in.Kind != "" || in.Seq != nil):
		return invalid("highlights", "do not combine it with kind or seq")
	}
	switch in.Kind {
	case "", kindBrief, kindNote, kindBlocked, kindDone, kindError, kindQuestion, kindDecision, kindHandoff, system:
		return nil
	default:
		return invalid(fieldKind, "use brief, note, blocked, done, error, question, decision, handoff, or system")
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
	if a.hasRoster() && in.After == nil && !in.filtered() && len(page.Messages) == 0 {
		page.Next = emptyReadHint
	}
	if !update {
		return page, nil
	}
	// The answer is the evidence of a read, also after the member or the swarm ended.
	if err := markReceiptsRead(ctx, q, a, page.Messages); err != nil {
		return page, err
	}
	if state != stateFinished && a.memberState == stateLive {
		err = advanceRead(ctx, q, a, in, &page)
	}
	return page, err
}

// filtered reports a read that can skip messages. Such a read keeps the cursor unless the caller advances it.
func (in *readInput) filtered() bool {
	return in.Author != "" || in.Kind != "" || in.Highlights || in.MentionsMe
}

// highlightSQL selects the messages that a person reads first from row m.
const highlightSQL = `(m.kind IN ('question', 'decision', 'handoff', 'blocked', 'error', 'done')
	OR m.author_kind = 'operator' OR 'operator' IN (SELECT value FROM json_each(m.mentions_json)))`

func loadReadPage(
	ctx context.Context, q feedQuery, a actor, in readInput, result *readResult, after int,
) (err error) {
	var seq any
	if in.Seq != nil {
		seq, after, in.Author, in.Kind, in.MentionsMe = *in.Seq, 0, "", "", false
	}
	focused := in.View == viewFocus && in.Seq == nil && a.hasRoster()
	var cited []int
	if focused {
		if cited, err = citedForMember(ctx, q, a, after); err != nil {
			return err
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT seq, time, author_name, author_kind, kind, text, mentions_json, cites_json,
		(SELECT json_group_array(json_object('id', c.id, 'series', c.series, 'caption', c.caption,
			'bytes', c.bytes, 'width', c.width, 'height', c.height) ORDER BY c.rowid)
		 FROM captures c WHERE c.swarm_id = m.swarm_id AND c.seq = m.seq),
		COALESCE(json_extract(m.post_receipt, '$.reported_by'), ''),
		COALESCE(headline, ''), COALESCE(reply_to, 0), COALESCE(via, '')
		FROM messages m WHERE swarm_id = ? AND seq > ? AND (? IS NULL OR seq = ?)
			AND (? = '' OR author_name = ?) AND (? = '' OR kind = ?)
			AND (NOT ? OR EXISTS (SELECT 1 FROM json_each(m.mentions_json) WHERE value = ?))
			AND (NOT ? OR `+highlightSQL+`)
		ORDER BY seq LIMIT ?`, a.swarmID, after, seq, seq, in.Author, in.Author, in.Kind, in.Kind,
		in.MentionsMe, a.name, in.Highlights, result.Limit+1)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	return collectReadPage(rows, result, func(message *feedMessage) {
		if focused && len(message.Text) > focusExcerpt && !message.concerns(a.name) &&
			!slices.Contains(cited, message.Seq) {
			message.Text, message.Excerpt = feedExcerpt(message.Text, focusExcerpt), true
		}
	})
}

// concerns also matches a plain name, because authors discuss a member's work without a mention.
func (m *feedMessage) concerns(name string) bool {
	return m.Author.Kind == roleOperator || slices.Contains(m.Mentions, name) ||
		m.Author.Name != name && namesMember(m.Text, name)
}

func namesMember(text, name string) bool {
	for start := 0; ; {
		found := strings.Index(text[start:], name)
		if found < 0 {
			return false
		}
		begin := start + found
		end := begin + len(name)
		if referenceBoundary(text, begin, end) && !strings.HasSuffix(text[:begin], "-") {
			return true
		}
		start = end
	}
}

// citedForMember lists the messages that unread messages to the member cite.
func citedForMember(ctx context.Context, q feedQuery, a actor, after int) ([]int, error) {
	var encoded string
	err := q.QueryRowContext(ctx, `SELECT json_group_array(DISTINCT c.value)
		FROM messages f, json_each(f.cites_json) c WHERE f.swarm_id = ? AND f.seq > ? AND f.author_name <> ?
			AND f.cites_json <> '[]' AND f.mentions_json <> '[]'
			AND EXISTS (SELECT 1 FROM json_each(f.mentions_json) WHERE value = ?)`,
		a.swarmID, after, a.name, a.name).Scan(&encoded)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: list messages cited for %s: %w", a.swarmID, a.name, err)
	}
	var cited []int
	err = jsonv2.Unmarshal([]byte(encoded), &cited)
	return cited, err
}

func collectReadPage(rows *sql.Rows, result *readResult, project func(*feedMessage)) error {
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
		project(&message)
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
		&message.Kind, &message.Text, &mentions, &cites, &captures, &message.ReportedBy,
		&message.Headline, &message.ReplyTo, &message.Via); err != nil {
		return feedMessage{}, err
	}
	return message, errors.Join(
		jsonv2.Unmarshal([]byte(mentions), &message.Mentions),
		jsonv2.Unmarshal([]byte(cites), &message.Cites),
		jsonv2.Unmarshal([]byte(captures), &message.Captures),
	)
}

// advanceRead moves the cursor past the messages of the page, and uses the wake that covers them.
func advanceRead(ctx context.Context, q feedQuery, a actor, in readInput, page *readResult) error {
	advance := !in.filtered()
	if in.Advance != nil {
		advance = *in.Advance
	}
	if in.Seq != nil || !advance || len(page.Messages) == 0 {
		return nil
	}
	lastReturned := page.Messages[len(page.Messages)-1].Seq
	if lastReturned <= *page.ReadSeq {
		return nil
	}
	if err := consumeReadWake(ctx, q, a, lastReturned); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, "UPDATE members SET read_seq = ? WHERE swarm_id = ? AND name = ?",
		lastReturned, a.swarmID, a.name)
	page.ReadSeq = new(lastReturned)
	return err
}
