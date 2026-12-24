package swarm

import (
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// The kinds of an entry, in the order of two entries with the same time.
const (
	activityTurn = iota
	activityMessage
)

// activityKey orders the entries by time, then kind, then ID. A new entry never changes the key of another one.
type activityKey struct {
	at   int64
	kind int
	id   string
}

func (k activityKey) cursor() string {
	return strconv.FormatInt(k.at, 10) + ":" + strconv.Itoa(k.kind) + ":" + k.id
}

func parseActivityCursor(cursor string) (activityKey, error) {
	fields := strings.SplitN(cursor, ":", 3)
	if len(fields) != 3 {
		return activityKey{}, wrongPartCursor()
	}
	at, atErr := strconv.ParseInt(fields[0], 10, 64)
	kind, kindErr := strconv.Atoi(fields[1])
	key := activityKey{at: at, kind: kind, id: fields[2]}
	if atErr != nil || kindErr != nil || kind != activityTurn && kind != activityMessage || key.id == "" ||
		key.cursor() != cursor {
		return activityKey{}, wrongPartCursor()
	}
	return key, nil
}

// requireActivityKey refuses a key that no entry of the swarm has. A key of an earlier page always has one.
func requireActivityKey(ctx context.Context, q rowQuery, id string, key activityKey) error {
	var found bool
	if err := q.QueryRowContext(ctx, activityKeysSQL+`SELECT 1 FROM keys WHERE (at, kind, id) = (?2, ?3, ?4))
		SELECT EXISTS (SELECT 1 FROM page)`, id, key.at, key.kind, key.id).Scan(&found); err != nil {
		return fmt.Errorf("swarm %s: find the activity cursor: %w", id, err)
	}
	if !found {
		return wrongPartCursor()
	}
	return nil
}

// activityEntry is one turn as a span, or one message as a mark.
type activityEntry struct {
	key  activityKey
	span contracts.PanelSpan
	mark contracts.PanelMark
}

const activityKeysSQL = `WITH keys AS (
	SELECT CAST(ROUND(unixepoch(t.started_at, 'subsec') * 1000) AS INTEGER) AS at, 0 AS kind,
		t.turn_id || ' ' || t.member_name AS id, t.member_name AS lane, t.rowid AS item
	FROM turn_spans t JOIN members r ON r.swarm_id = t.swarm_id AND r.name = t.member_name
	WHERE t.swarm_id = ?1 AND unixepoch(t.started_at) IS NOT NULL AND r.state NOT IN ('adding', 'add_failed')
	UNION ALL
	SELECT CAST(ROUND(unixepoch(m.time, 'subsec') * 1000) AS INTEGER), 1, printf('%012d', m.seq), m.author_name, m.rowid
	FROM messages m WHERE m.swarm_id = ?1 AND m.author_kind <> 'system' AND unixepoch(m.time) IS NOT NULL
), page AS (`

const activityPageSQL = `SELECT at, kind, id, item FROM keys
	WHERE ?2 IS NULL OR (at, kind, id) < (?2, ?3, ?4) ORDER BY at DESC, kind DESC, id DESC LIMIT ?5`

const lastTurnsSQL = `SELECT at, kind, id, item FROM (
		SELECT *, ROW_NUMBER() OVER (PARTITION BY lane ORDER BY at DESC, id DESC) AS place FROM keys WHERE kind = 0
	) WHERE place <= 2`

// A cut text is enough for the first sentence.
const activityRowsSQL = `)
SELECT p.at, p.kind, p.id, COALESCE(t.member_name, m.author_name), COALESCE(t.turn_id, ''),
	COALESCE(t.ended_at, r.retired_at, CASE WHEN p.kind = 0 THEN s.finished_at END, ''),
	COALESCE(t.end_reason, ''), COALESCE(t.model, ''), t.total_tokens,
	COALESCE(m.seq, 0), COALESCE(m.kind, ''), COALESCE(m.headline, ''),
	CASE WHEN COALESCE(m.headline, '') = '' THEN COALESCE(substr(m.text, 1, 4096), '') ELSE '' END,
	COALESCE(m.mentions_json, '[]'), COALESCE(m.cites_json, '[]'), COALESCE(m.reply_to, 0)
FROM page p JOIN swarms s ON s.id = ?1
LEFT JOIN turn_spans t ON p.kind = 0 AND t.rowid = p.item
LEFT JOIN members r ON r.swarm_id = t.swarm_id AND r.name = t.member_name
LEFT JOIN messages m ON p.kind = 1 AND m.rowid = p.item
ORDER BY p.at DESC, p.kind DESC, p.id DESC`

// loadActivity reads one entry more than a page, from the newest entry before the key.
func loadActivity(ctx context.Context, q feedQuery, r *statusResult, before *activityKey) ([]activityEntry, error) {
	args := []any{r.SwarmID, nil, nil, nil, activityEntryLimit + 1}
	if before != nil {
		args[1], args[2], args[3] = before.at, before.kind, before.id
	}
	return queryActivity(ctx, q, r, activityPageSQL, args...)
}

func loadLastTurns(ctx context.Context, q feedQuery, r *statusResult) ([]activityEntry, error) {
	return queryActivity(ctx, q, r, lastTurnsSQL, r.SwarmID)
}

func queryActivity(
	ctx context.Context, q feedQuery, r *statusResult, page string, args ...any,
) (entries []activityEntry, err error) {
	rows, err := q.QueryContext(ctx, activityKeysSQL+page+activityRowsSQL, args...)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read activity entries: %w", r.SwarmID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		entry, err := scanActivity(rows, r)
		if err != nil {
			return nil, fmt.Errorf("swarm %s: decode activity entry: %w", r.SwarmID, err)
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func scanActivity(rows *sql.Rows, r *statusResult) (activityEntry, error) {
	var entry activityEntry
	var lane, ended, reason, mentions, cites string
	message := feedMessage{}
	turn := contracts.PanelSpan{Status: spanWork, Tone: activityWorking}
	if err := rows.Scan(
		&entry.key.at, &entry.key.kind, &entry.key.id, &lane,
		&turn.ID, &ended, &reason, &turn.Model, &turn.Tokens,
		&message.Seq, &message.Kind, &message.Headline, &message.Text, &mentions, &cites, &message.ReplyTo,
	); err != nil {
		return entry, err
	}
	if entry.key.kind == activityTurn {
		turn.Lane, turn.From = lane, entry.key.at
		if ended != "" {
			turn.To, turn.Tone = max(turn.From, panelTime(ended).UnixMilli()), kindDone
		}
		if reason == kindError {
			turn.Status, turn.Tone = spanFailed, spanFailed
		}
		entry.span = turn
		return entry, nil
	}
	if err := errors.Join(
		jsonv2.Unmarshal([]byte(mentions), &message.Mentions),
		jsonv2.Unmarshal([]byte(cites), &message.Cites),
	); err != nil {
		return entry, err
	}
	number := strconv.Itoa(message.Seq)
	entry.mark = contracts.PanelMark{
		ID: "message:" + number, Ref: number, Lane: lane, At: entry.key.at, To: message.Mentions, Kind: message.Kind,
		Headline: messageHeadline(message.Headline, message.Kind, message.Text, r.locale),
		ReplyTo:  int64(message.parent()),
		Part:     panelPartRef(partKindText, r.SwarmID, partSourceMessage, number),
	}
	return entry, nil
}

// lastMessage returns the number of the newest message.
func lastMessage(ctx context.Context, q rowQuery, id string) (int64, error) {
	var seq int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM messages WHERE swarm_id = ?`, id).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("swarm %s: read the newest message number: %w", id, err)
	}
	return seq, nil
}
