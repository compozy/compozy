package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A member can post its report shortly after the turn event arrives.
const silentTurnDelay = time.Minute

const maxOpenAssignments = 8

// stallNoticeRepeats reports whether the swarm is as quiet as it was at the last
// stall notice. A lead turn or lead note alone does not count as progress.
func stallNoticeRepeats(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var repeats bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messages n
		WHERE n.swarm_id = ? AND n.seq = (SELECT MAX(s.seq) FROM messages s WHERE s.swarm_id = n.swarm_id
			AND EXISTS (SELECT 1 FROM provider_notice_events e WHERE e.swarm_id = s.swarm_id
				AND e.event_key = 'stall:' || s.seq))
			AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = n.swarm_id AND f.seq > n.seq
				AND f.author_kind NOT IN ('system', 'lead'))
			AND NOT EXISTS (SELECT 1 FROM turn_spans t WHERE t.swarm_id = n.swarm_id
				AND t.member_name <> 'lead' AND julianday(t.started_at) > julianday(n.time)))`, id).Scan(&repeats)
	if err != nil {
		return false, fmt.Errorf("swarm %s: check progress since the last stall notice: %w", id, err)
	}
	return repeats, nil
}

// openAssignments names who still owes a report, so the lead can act on the notice
// without a separate status call.
func openAssignments(ctx context.Context, tx *sql.Tx, id string) (text string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.name, COALESCE((SELECT MAX(f.seq) FROM messages f
		WHERE f.swarm_id = m.swarm_id AND f.author_name = m.name), 0) FROM members m
		WHERE m.swarm_id = ? AND m.kind <> 'lead' AND m.state = 'live' AND m.assignment_state = 'open'
		ORDER BY m.rowid LIMIT ?`, id, maxOpenAssignments+1)
	if err != nil {
		return "", fmt.Errorf("swarm %s: list open assignments: %w", id, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("swarm %s: close open assignments: %w", id, closeErr))
		}
	}()
	var open []string
	for rows.Next() {
		var name string
		var seq int
		if err := rows.Scan(&name, &seq); err != nil {
			return "", fmt.Errorf("swarm %s: scan open assignment: %w", id, err)
		}
		last := "no post"
		if seq > 0 {
			last = fmt.Sprintf("last post #%d", seq)
		}
		open = append(open, name+" ("+last+")")
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("swarm %s: read open assignments: %w", id, err)
	}
	if len(open) == 0 {
		return "", nil
	}
	if len(open) > maxOpenAssignments {
		open = append(open[:maxOpenAssignments], "and more in ext__swarm__status")
	}
	return " Open assignments: " + strings.Join(open, ", ") + ".", nil
}

// silentMembersSQL selects each member m that ended its turn after instruction i, still
// has an open assignment, and did not post since. The member got the instruction when it
// read it, or when the turn that ended came from its brief or from a wake that covers it.
// An instruction is the last message that mentions the member, also a handoff from a peer.
// A wake can also cover an instruction that arrived after that turn. No other wake follows.
// Parameters: swarm ID, latest time for the turn end and the instruction.
const silentMembersSQL = `
	FROM members m JOIN swarms s ON s.id = m.swarm_id AND s.state = 'open'
	JOIN turn_spans t ON t.swarm_id = m.swarm_id AND t.member_name = m.name AND t.turn_id = m.latest_turn_id
	JOIN messages i ON i.swarm_id = m.swarm_id AND i.seq = (SELECT MAX(f.seq) FROM messages f
		WHERE f.swarm_id = m.swarm_id AND f.author_name <> m.name AND f.mentions_json <> '[]'
			AND f.author_kind <> 'system'
			AND EXISTS (SELECT 1 FROM json_each(f.mentions_json) WHERE value = m.name))
	WHERE m.swarm_id = ?1 AND m.kind <> 'lead' AND m.state = 'live' AND m.assignment_state = 'open'
		AND m.activity = 'standing_by' AND m.pending_questions = 0 AND m.pending_approvals = 0 AND m.pending_credentials = 0
		AND m.outstanding_wake_id IS NULL
		AND (((m.read_seq >= i.seq OR m.brief_seq = i.seq) AND julianday(t.ended_at) > julianday(i.time))
			OR EXISTS (SELECT 1 FROM outbox o
				WHERE o.swarm_id = m.swarm_id AND o.target_name = m.name AND o.state = 'consumed'
					AND o.turn_id = t.turn_id AND COALESCE(o.last_error, '') = ''
					AND MAX(o.first_unread_seq, o.covered_seq) >= i.seq))
		AND julianday(t.ended_at) <= julianday(?2) AND julianday(i.time) <= julianday(?2)
		AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = m.swarm_id
			AND f.author_name = m.name AND f.seq > i.seq)`

// reportSilentMembers tells the lead once per instruction that a member ended its turn
// without a report. The delay already gave the member time to post, so the notice is due now.
func reportSilentMembers(ctx context.Context, db *swarmStore, id string, now time.Time) error {
	err := db.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message)
			SELECT m.swarm_id, 'silent:' || m.name || ':' || i.seq, m.name || ' ended its turn without a post since #' ||
				i.seq || '. Read its last answer with compozy__session_history (session_id ' || m.session_id ||
				', type agent_message, limit 1), or mention it with the next step.'`+silentMembersSQL+`
			ON CONFLICT (swarm_id, event_key) DO NOTHING`,
			id, now.Add(-silentTurnDelay).UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		if added, err := result.RowsAffected(); err != nil || added == 0 {
			return err
		}
		at := now.UnixMilli()
		_, err = tx.ExecContext(ctx, `UPDATE swarms
			SET wake_notice_due_ms = MIN(COALESCE(wake_notice_due_ms, ?), ?) WHERE id = ?`, at, at, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("swarm %s: report members that ended without a post: %w", id, err)
	}
	return nil
}

// dropObsoleteSilence removes the notices that a post, a new turn or a retirement
// answered while they waited for the batch.
func dropObsoleteSilence(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ?1 AND batched = 0 AND event_key GLOB 'silent:*'
			AND event_key NOT IN (SELECT 'silent:' || m.name || ':' || i.seq`+silentMembersSQL+`)`,
		id, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("swarm %s: clear obsolete silence notices: %w", id, err)
	}
	return nil
}
