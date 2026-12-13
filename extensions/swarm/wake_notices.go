package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	wakeNoticeInterval      = time.Minute
	maxWakeNoticeItems      = 64
	wakeRefusalHopLimit     = "message_hop_limit"
	hopLimitActiveKey       = "hop_limit:active"
	hopLimitNoticeKeyPrefix = "hop_limit:notice:"
	hopLimitTargetKeyPrefix = "hop_limit:target:"
)

type wakeNotice struct {
	firstID int64
	session string
	message string
}

func sendWakeNotice(ctx context.Context, c call, id string, now time.Time) error {
	if c.db.readOnly || c.host == nil {
		return nil
	}
	var notice wakeNotice
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		notice, err = claimWakeNotice(ctx, tx, id, now)
		return err
	})
	if err != nil || notice.firstID == 0 {
		return err
	}
	key := fmt.Sprintf("swarm:%s:wake-notice:%d", id, notice.firstID)
	noticeCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
	defer cancel()
	_, err = c.host.PromptSession(noticeCtx, contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: notice.session, Message: notice.message, IdempotencyKey: key,
		MessageID: key, Wait: waitForAdmission, WhenBusy: whenBusyQueue, RefuseIfStoppedBy: []string{stopActorHuman},
	})
	if err != nil {
		return err
	}
	_, err = c.db.ExecContext(noticeCtx, `UPDATE provider_notice_batches SET sent = 1
		WHERE swarm_id = ? AND first_id = ?`, id, notice.firstID)
	return err
}

func claimWakeNotice(ctx context.Context, tx *sql.Tx, id string, now time.Time) (wakeNotice, error) {
	var notice wakeNotice
	at := now.UnixMilli()
	if err := scheduleWakeNotice(ctx, tx, id, at+wakeNoticeInterval.Milliseconds()); err != nil {
		return notice, err
	}
	err := tx.QueryRowContext(ctx, `SELECT lead_session_id FROM swarms WHERE id = ? AND state = 'open'
		AND NOT EXISTS (SELECT 1 FROM provider_notice_batches WHERE swarm_id = ? AND last_attempt_ms > ?)`,
		id, id, at-wakeNoticeInterval.Milliseconds()).Scan(&notice.session)
	if errors.Is(err, sql.ErrNoRows) {
		return wakeNotice{}, nil
	}
	if err != nil {
		return wakeNotice{}, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE provider_notice_batches SET last_attempt_ms = ?
		WHERE swarm_id = ? AND sent = 0 RETURNING first_id, message`, at, id).
		Scan(&notice.firstID, &notice.message)
	if !errors.Is(err, sql.ErrNoRows) {
		return notice, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE swarms SET wake_notice_due_ms = NULL
		WHERE id = ? AND wake_notice_due_ms <= ? RETURNING lead_session_id`, id, at).Scan(&notice.session)
	if errors.Is(err, sql.ErrNoRows) {
		return wakeNotice{}, nil
	}
	if err != nil {
		return wakeNotice{}, err
	}
	return reserveWakeNotice(ctx, tx, id, notice.session, at)
}

func scheduleWakeNotice(ctx context.Context, tx *sql.Tx, id string, due int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE swarms SET wake_notice_due_ms = ?
		WHERE id = ? AND state = 'open' AND wake_notice_due_ms IS NULL AND (
			EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = ? AND batched = 0) OR
			EXISTS (SELECT 1 FROM outbox WHERE swarm_id = ? AND notice_batched = 0
				AND reason IN ('mention','report') AND state IN ('lost','refused')
				AND NOT (state = 'refused' AND COALESCE(last_error, '') = ?
					AND EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = ? AND event_key = ?))))`,
		due, id, id, id, wakeRefusalHopLimit, id, hopLimitActiveKey)
	return err
}

func reserveWakeNotice(ctx context.Context, tx *sql.Tx, id, lead string, at int64) (wakeNotice, error) {
	events, err := batchNoticeEvents(ctx, tx, id)
	if err != nil || len(events) == 0 {
		return wakeNotice{}, err
	}
	var body strings.Builder
	fmt.Fprintf(&body, "[swarm %s] Updates for the lead:\n", id)
	for _, event := range events {
		fmt.Fprintf(&body, "- %s\n", event)
	}
	body.WriteString("Read the feed with ext__swarm__read.")
	notice := wakeNotice{session: lead, message: body.String()}
	err = tx.QueryRowContext(ctx, `INSERT INTO provider_notice_batches (swarm_id, first_id, message, last_attempt_ms)
		SELECT ?, COALESCE(MAX(first_id), 0) + 1, ?, ? FROM provider_notice_batches WHERE swarm_id = ?
		RETURNING first_id`, id, notice.message, at, id).Scan(&notice.firstID)
	return notice, err
}

func batchNoticeEvents(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	if err := foldUnbatchedHopLimitWakes(ctx, tx, id); err != nil {
		return nil, err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id, event_key, message)
		SELECT swarm_id, 'wake:' || id, 'Wake to ' || target_name || ': ' || COALESCE(last_error, state)
		FROM outbox WHERE swarm_id = ? AND notice_batched = 0 AND reason IN ('mention','report')
		AND state IN ('lost','refused') AND NOT (state = 'refused' AND COALESCE(last_error, '') = ?)
		ORDER BY id LIMIT ?`, id, wakeRefusalHopLimit, maxWakeNoticeItems)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `UPDATE provider_notice_events SET batched = 1
		WHERE rowid IN (SELECT rowid FROM provider_notice_events WHERE swarm_id = ? AND batched = 0
			ORDER BY rowid LIMIT ?) RETURNING event_key, message`, id, maxWakeNoticeItems)
	if err != nil {
		return nil, err
	}
	var messages, keys []string
	for rows.Next() {
		var key, message string
		if err := rows.Scan(&key, &message); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		keys, messages = append(keys, key), append(messages, message)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, key := range keys {
		if wakeID, ok := strings.CutPrefix(key, "wake:"); ok {
			if _, err := tx.ExecContext(ctx, "UPDATE outbox SET notice_batched = 1 WHERE id = ?", wakeID); err != nil {
				return nil, err
			}
		}
	}
	return messages, nil
}

func queueProviderNotice(ctx context.Context, tx *sql.Tx, id, key, message string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message)
		VALUES (?, ?, ?) ON CONFLICT (swarm_id, event_key) DO NOTHING`, id, key, message)
	return err
}

func hopLimitNoticeEventKey(wakeID int64) string {
	return hopLimitNoticeKeyPrefix + strconv.FormatInt(wakeID, 10)
}

func hopLimitTargetEventKey(target string) string {
	return hopLimitTargetKeyPrefix + target
}

func hopLimitNoticeMessage(target string) string {
	return fmt.Sprintf(
		"Wake to %s: %s (8-hop chain limit reached). Ask the operator to send a prompt or steer "+
			"to reset the hop budget, or end the active turn before re-mentioning %s.",
		target,
		wakeRefusalHopLimit,
		target,
	)
}

func recordHopLimitNotice(ctx context.Context, tx *sql.Tx, w wake) error {
	if _, err := tx.ExecContext(ctx, "UPDATE outbox SET notice_batched = 1 WHERE id = ?", w.id); err != nil {
		return fmt.Errorf("swarm %s: mark hop-limit wake %d batched: %w", w.swarmID, w.id, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, '', 1) ON CONFLICT (swarm_id, event_key) DO NOTHING`,
		w.swarmID, hopLimitTargetEventKey(w.target)); err != nil {
		return fmt.Errorf("swarm %s: record hop-limit target %q for wake %d: %w", w.swarmID, w.target, w.id, err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		VALUES (?, ?, ?, 1) ON CONFLICT (swarm_id, event_key) DO NOTHING`,
		w.swarmID, hopLimitActiveKey, strconv.FormatInt(w.id, 10))
	if err != nil {
		return fmt.Errorf("swarm %s: open hop-limit episode for wake %d: %w", w.swarmID, w.id, err)
	}
	opened, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect hop-limit episode for wake %d: %w", w.swarmID, w.id, err)
	}
	if opened == 0 {
		return nil
	}
	if err := queueProviderNotice(
		ctx, tx, w.swarmID, hopLimitNoticeEventKey(w.id), hopLimitNoticeMessage(w.target),
	); err != nil {
		return fmt.Errorf("swarm %s: queue hop-limit notice for wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}

func foldUnbatchedHopLimitWakes(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, `SELECT o.id, o.target_name, EXISTS (
			SELECT 1 FROM outbox o2
			WHERE o2.swarm_id = o.swarm_id
				AND o2.target_name = o.target_name
				AND o2.reason IN ('mention', 'report')
				AND o2.id > o.id
				AND (o2.state = 'admitted' OR (o2.state = 'consumed'
					AND (COALESCE(o2.turn_id, '') <> '' OR o2.disposition = 'queued')))
		)
		FROM outbox o
		WHERE o.swarm_id = ? AND o.notice_batched = 0 AND o.reason IN ('mention','report')
		AND o.state = 'refused' AND o.last_error = ? ORDER BY o.id`, id, wakeRefusalHopLimit)
	if err != nil {
		return fmt.Errorf("swarm %s: query unbatched hop-limit wakes: %w", id, err)
	}
	type legacyHopWake struct {
		wake      wake
		recovered bool
	}
	var wakes []legacyHopWake
	for rows.Next() {
		item := legacyHopWake{wake: wake{swarmID: id}}
		if err := rows.Scan(&item.wake.id, &item.wake.target, &item.recovered); err != nil {
			return fmt.Errorf("swarm %s: scan unbatched hop-limit wake: %w", id, errors.Join(err, rows.Close()))
		}
		wakes = append(wakes, item)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("swarm %s: read unbatched hop-limit wakes: %w", id, err)
	}
	historicalQueued := false
	for _, item := range wakes {
		if !item.recovered {
			if err := recordHopLimitNotice(ctx, tx, item.wake); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			"UPDATE outbox SET notice_batched = 1 WHERE id = ?",
			item.wake.id,
		); err != nil {
			return fmt.Errorf("swarm %s: mark recovered hop-limit wake %d batched: %w", id, item.wake.id, err)
		}
		if !historicalQueued {
			if err := queueProviderNotice(
				ctx, tx, id, hopLimitNoticeEventKey(item.wake.id), hopLimitNoticeMessage(item.wake.target),
			); err != nil {
				return fmt.Errorf("swarm %s: queue historical hop-limit notice for wake %d: %w", id, item.wake.id, err)
			}
			historicalQueued = true
		}
	}
	return nil
}

func clearHopLimitNoticeOnRecovery(ctx context.Context, tx *sql.Tx, w wake) error {
	res, err := tx.ExecContext(ctx,
		"DELETE FROM provider_notice_events WHERE swarm_id = ? AND event_key = ?",
		w.swarmID, hopLimitTargetEventKey(w.target))
	if err != nil {
		return fmt.Errorf("swarm %s: clear hop-limit target %q after wake %d: %w", w.swarmID, w.target, w.id, err)
	}
	cleared, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: inspect hop-limit target clear after wake %d: %w", w.swarmID, w.id, err)
	}
	if cleared == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND (event_key = ? OR substr(event_key, 1, ?) = ?)`,
		w.swarmID, hopLimitActiveKey, len(hopLimitTargetKeyPrefix), hopLimitTargetKeyPrefix)
	if err != nil {
		return fmt.Errorf("swarm %s: clear hop-limit episode after wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}
