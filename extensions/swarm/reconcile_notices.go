package swarm

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

const stallNotice = "The swarm has been standing by. Review the feed and decide whether to continue or finish."

type stallCheck struct {
	open    bool
	quiet   bool
	stalled bool
	minutes int
	since   *int64
	notice  *string
}

func reconcileNotices(ctx context.Context, c call, id string, now time.Time, canNotify bool) error {
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		after, err := readStallCheck(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := evaluateStall(ctx, tx, id, &after, now); err != nil {
			return err
		}
		return queueUnreadReportNotice(ctx, tx, id)
	})
	if err != nil || !canNotify {
		return err
	}
	// Serialize admission with finish, just as the post path does.
	unlock, err := c.db.lockLifecycle(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return sendWakeNotice(ctx, c, id, now)
}

func readStallCheck(ctx context.Context, tx *sql.Tx, id string) (s stallCheck, err error) {
	err = tx.QueryRowContext(ctx, `SELECT state = 'open', stalled_since IS NOT NULL,
		stall_minutes, quiet_since_ms, last_stall_notice_at,
		NOT EXISTS (SELECT 1 FROM members m WHERE m.swarm_id = s.id AND (
			m.state IN ('adding', 'retiring') OR (m.state = 'live' AND (
				m.pending_questions > 0 OR m.pending_approvals > 0 OR m.pending_credentials > 0 OR
				(m.activity <> 'standing_by' AND NOT (m.kind = 'lead' AND m.activity = 'working'
					AND EXISTS (SELECT 1 FROM turn_spans t WHERE t.swarm_id = m.swarm_id
						AND t.member_name = m.name AND t.turn_id = m.latest_turn_id AND t.provider_notice = 1)))
			)))) AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.swarm_id = s.id
				AND o.state IN ('pending', 'held', 'sending', 'admitted'))
		FROM swarms s WHERE s.id = ?`, id).
		Scan(&s.open, &s.stalled, &s.minutes, &s.since, &s.notice, &s.quiet)
	return s, err
}

func evaluateStall(ctx context.Context, tx *sql.Tx, id string, s *stallCheck, now time.Time) error {
	at := now.UnixMilli()
	period := (time.Duration(s.minutes) * time.Minute).Milliseconds()
	switch {
	case !s.open || !s.quiet:
		s.stalled = false
		_, err := tx.ExecContext(ctx, `UPDATE swarms SET quiet_since_ms = NULL, last_stall_notice_at = NULL,
			stalled_since = NULL WHERE id = ?`, id)
		return err
	case s.since == nil:
		s.stalled = false
		_, err := tx.ExecContext(ctx, "UPDATE swarms SET quiet_since_ms = ?, stalled_since = NULL WHERE id = ?", at, id)
		return err
	case at-*s.since < period || s.stalled:
		return nil
	case s.notice == nil:
		return recordStallNotice(ctx, tx, id, now)
	}
	noticeAt, err := time.Parse(time.RFC3339Nano, *s.notice)
	if err != nil || at-noticeAt.UnixMilli() < period {
		return err
	}
	s.stalled = true
	_, err = tx.ExecContext(
		ctx, "UPDATE swarms SET stalled_since = ? WHERE id = ?", now.UTC().Format(time.RFC3339Nano), id,
	)
	return err
}

func recordStallNotice(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	repeated, err := stallNoticeRepeats(ctx, tx, id)
	if err != nil {
		return err
	}
	if repeated {
		// Keep the timer that flags a stalled swarm, but do not wake the lead again.
		if _, err := tx.ExecContext(ctx, "UPDATE swarms SET last_stall_notice_at = ? WHERE id = ?",
			now.UTC().Format(time.RFC3339Nano), id); err != nil {
			return fmt.Errorf("swarm %s: defer a repeated stall notice: %w", id, err)
		}
		return nil
	}
	open, err := openAssignments(ctx, tx, id)
	if err != nil {
		return err
	}
	seq, err := appendMessage(ctx, tx, id, messageDraft{author: system, role: system, kind: system, body: stallNotice})
	if err != nil {
		return err
	}
	if err := queueProviderNotice(ctx, tx, id, fmt.Sprintf("stall:%d", seq), stallNotice+open); err != nil {
		return err
	}
	return scheduleStallNotice(ctx, tx, id, now)
}

func scheduleStallNotice(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE swarms SET last_stall_notice_at = ?,
		wake_notice_due_ms = COALESCE(wake_notice_due_ms, ?) WHERE id = ?`,
		now.UTC().Format(time.RFC3339Nano), now.UnixMilli(), id)
	return err
}

func queueUnreadReportNotice(ctx context.Context, tx *sql.Tx, id string) error {
	var seq int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(f.seq), 0) FROM members m
		JOIN swarms s ON s.id = m.swarm_id AND s.state = 'open'
		JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq > m.read_seq
		WHERE m.swarm_id = ? AND m.kind = 'lead' AND m.state = 'live' AND m.activity = 'standing_by'
			AND m.outstanding_wake_id IS NULL AND f.kind IN ('done','blocked','error')
			AND f.author_kind <> 'system' AND f.author_name <> m.name`, id).Scan(&seq)
	if err != nil {
		return fmt.Errorf("swarm %s: find unread reports for the lead: %w", id, err)
	}
	// A reminder covers the entire unread range. Recheck it before freezing a batch for retries.
	key := fmt.Sprintf("unread:%d", seq)
	_, err = tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND batched = 0 AND event_key GLOB 'unread:*' AND event_key <> ?`, id, key)
	if err != nil {
		return fmt.Errorf("swarm %s: discard stale unread reminders: %w", id, err)
	}
	if seq == 0 {
		return nil
	}
	if err := queueProviderNotice(ctx, tx, id, key, fmt.Sprintf("Unread reports through #%d.", seq)); err != nil {
		return fmt.Errorf("swarm %s: queue unread reminder through #%d: %w", id, seq, err)
	}
	return nil
}

func reportProviderError(ctx context.Context, tx *sql.Tx, id, body string) error {
	seq, err := appendMessage(ctx, tx, id, messageDraft{author: system, role: system, kind: kindError, body: body})
	if err != nil {
		return err
	}
	return queueProviderNotice(ctx, tx, id, fmt.Sprintf("error:%d", seq), body)
}
