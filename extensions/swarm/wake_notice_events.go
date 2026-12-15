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
	key := fmt.Sprintf("stop:%s:%d", w.target, w.stopSeq)
	res, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1) ON CONFLICT (swarm_id, event_key) DO NOTHING`, w.swarmID, key, w.id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, markWakeNoticeBatchedSQL, w.id)
	return err
}

type noticeEvent struct {
	rowID                      int64
	key, message, target, code string
	covered, cursor, done      int
}

func pendingNoticeEvents(ctx context.Context, tx *sql.Tx, id string) (events []noticeEvent, err error) {
	// SQLite does not guarantee the order of UPDATE RETURNING rows.
	rows, err := tx.QueryContext(ctx, `SELECT e.rowid, e.event_key, e.message, COALESCE(o.target_name, ''),
		COALESCE(o.last_error, o.state, ''),
		COALESCE(o.covered_seq, 0), COALESCE(m.read_seq, 0),
		CASE WHEN m.assignment_state = 'finished' THEN COALESCE(m.done_summary_seq, 0) ELSE 0 END
		FROM provider_notice_events e
		LEFT JOIN outbox o ON o.swarm_id = e.swarm_id AND o.id = CASE
			WHEN e.event_key GLOB 'wake:*' THEN CAST(substr(e.event_key, ?) AS INTEGER)
			WHEN e.event_key GLOB 'hop_limit:notice:*' THEN CAST(substr(e.event_key, ?) AS INTEGER) END
		LEFT JOIN members m ON m.swarm_id = o.swarm_id AND m.name = o.target_name
		WHERE e.swarm_id = ? AND e.batched = 0 ORDER BY e.rowid LIMIT ?`,
		len(wakeNoticeKeyPrefix)+1, len(hopLimitNoticeKeyPrefix)+1, id, maxWakeNoticeItems)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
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
		); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func formatNoticeBatch(id string, events []noticeEvent) string {
	var body strings.Builder
	fmt.Fprintf(&body, "[swarm %s] Updates for the lead:\n", id)
	var failures, lost, memberFailure, readFeed bool
	for len(events) > 0 {
		event := events[0]
		events = events[1:]
		fmt.Fprintf(&body, "- %s", event.message)
		if event.code == "" {
			readFeed = true
			body.WriteByte('\n')
			continue
		}
		failures = true
		lost = lost || event.code == wakeLost
		memberFailure = memberFailure || event.target != roleLead
		if event.covered > 0 {
			fmt.Fprintf(&body, " (feed #%d", event.covered)
			for len(events) > 0 && event.code == wakeLost && events[0].code == wakeLost &&
				events[0].target == event.target && events[0].covered > 0 {
				event, events = events[0], events[1:]
				fmt.Fprintf(&body, ", #%d", event.covered)
			}
			if event.cursor > 0 {
				fmt.Fprintf(&body, ", recipient cursor at #%d", event.cursor)
			}
			if event.done > event.covered {
				fmt.Fprintf(&body, ", %s reported done at #%d", event.target, event.done)
			}
			readFeed = readFeed || event.target == roleLead && event.covered > event.cursor
			body.WriteByte(')')
		}
		body.WriteByte('\n')
	}
	if failures {
		body.WriteString("The feed messages are saved. Wake attempts do not establish task status. ")
		if lost {
			body.WriteString("Delivery of a lost wake is unknown. ")
		}
	}
	if memberFailure {
		body.WriteString("Send a new mention only if the member still needs to act. ")
	}
	if readFeed {
		body.WriteString("Read the feed with ext__swarm__read.")
	}
	return strings.TrimSpace(body.String())
}
