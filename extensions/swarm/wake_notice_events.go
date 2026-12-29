package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func recordWakeRefusal(ctx context.Context, tx *sql.Tx, w wake, reason string) error {
	if reason == wakeRefusalHopLimit {
		return recordHopLimitNotice(ctx, tx, w)
	}
	// Only the latched operator stop identifies an episode. A bare host refusal has no stop sequence.
	if reason != wakeRefusalStopped || !w.operatorStopped || w.stopSeq == 0 {
		return nil
	}
	key := fmt.Sprintf("stop:%s:%s%d", w.target, generationPrefix(w.restarts), w.stopSeq)
	res, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1) ON CONFLICT (swarm_id, event_key) DO NOTHING`, w.swarmID, key, w.id)
	if err != nil {
		return fmt.Errorf("swarm %s: record stop event %s: %w", w.swarmID, key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect stop event %s: %w", w.swarmID, key, err)
	}
	if n != 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, markWakeNoticeBatchedSQL, w.id); err != nil {
		return fmt.Errorf("swarm %s: mark repeated stop for wake %d batched: %w", w.swarmID, w.id, err)
	}
	return nil
}

type noticeEvent struct {
	rowID                      int64
	key, message, target, code string
	covered, cursor, done      int
	assignmentOpen             bool
}

func pendingNoticeEvents(ctx context.Context, tx *sql.Tx, id string) ([]noticeEvent, error) {
	// SQLite does not guarantee the order of UPDATE RETURNING rows.
	rows, err := tx.QueryContext(ctx, `SELECT e.rowid, e.event_key, e.message, COALESCE(o.target_name, ''),
		COALESCE(o.last_error, o.state, ''),
		COALESCE(o.covered_seq, 0), COALESCE(m.read_seq, 0),
		COALESCE(m.done_summary_seq, 0), COALESCE(m.assignment_state = 'open', 0)
		FROM provider_notice_events e
		LEFT JOIN outbox o ON o.swarm_id = e.swarm_id AND o.id = CASE
			WHEN e.event_key GLOB 'wake:*' THEN CAST(substr(e.event_key, ?) AS INTEGER)
			WHEN e.event_key GLOB 'hop_limit:notice:*' THEN CAST(substr(e.event_key, ?) AS INTEGER) END
		LEFT JOIN members m ON m.swarm_id = o.swarm_id AND m.name = o.target_name
		WHERE e.swarm_id = ? AND e.batched = 0 ORDER BY e.rowid LIMIT ?`,
		len(wakeNoticeKeyPrefix)+1, len(hopLimitNoticeKeyPrefix)+1, id, maxWakeNoticeItems)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: query pending notice events: %w", id, err)
	}
	var events []noticeEvent
	for rows.Next() {
		var event noticeEvent
		if err := rows.Scan(
			&event.rowID,
			&event.key,
			&event.message,
			&event.target,
			&event.code,
			&event.covered,
			&event.cursor,
			&event.done,
			&event.assignmentOpen,
		); err != nil {
			return nil, fmt.Errorf("swarm %s: scan notice event: %w", id, errors.Join(err, rows.Close()))
		}
		events = append(events, event)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("swarm %s: finish reading notice events: %w", id, err)
	}
	return events, nil
}

func formatNoticeBatch(id string, events []noticeEvent) string {
	body := fmt.Appendf(nil, "[swarm %s] Updates for the lead:\n", id)
	var failures, lost, memberFailure, readFeed bool
	for len(events) > 0 {
		event := events[0]
		events = events[1:]
		body = fmt.Appendf(body, "- %s", event.message)
		if event.code == "" {
			readFeed = true
			body = append(body, '\n')
			continue
		}
		failures = true
		lost = lost || event.code == wakeLost
		memberFailure = memberFailure || event.target != roleLead
		if event.covered > 0 {
			body = fmt.Appendf(body, " (feed #%d", event.covered)
			earliest, latest := event.covered, event.covered
			for len(events) > 0 && event.code == wakeLost && events[0].code == wakeLost &&
				events[0].target == event.target && events[0].covered > 0 {
				seq := events[0].covered
				events = events[1:]
				earliest, latest = min(earliest, seq), max(latest, seq)
				body = fmt.Appendf(body, ", #%d", seq)
			}
			if event.cursor > 0 {
				body = fmt.Appendf(body, ", recipient cursor at #%d", event.cursor)
			}
			if event.done > earliest {
				body = fmt.Appendf(body, ", %s reported done at #%d", event.target, event.done)
				if event.assignmentOpen {
					body = append(body, ", assignment reopened"...)
				}
			}
			readFeed = readFeed || event.target == roleLead && latest > event.cursor
			body = append(body, ')')
		}
		body = append(body, '\n')
	}
	if failures {
		body = append(body, "The feed messages are saved. Wake attempts do not establish task status. "...)
		if lost {
			body = append(body, "Delivery of a lost wake is unknown. The host did not confirm admission. "...)
		}
	}
	if memberFailure {
		body = append(body, "Send a new mention only if the member still needs to act. "...)
	}
	if readFeed {
		body = append(body, "Read the feed with ext__swarm__read."...)
	}
	return strings.TrimSpace(string(body))
}
