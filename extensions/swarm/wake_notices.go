package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	wakeNoticeInterval = time.Minute
	maxWakeNoticeItems = 64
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
				AND reason IN ('mention','report') AND state IN ('lost','refused')))`, due, id, id, id)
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
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id, event_key, message)
		SELECT swarm_id, 'wake:' || id, 'Wake to ' || target_name || ': ' || COALESCE(last_error, state)
		FROM outbox WHERE swarm_id = ? AND notice_batched = 0 AND reason IN ('mention','report')
		AND state IN ('lost','refused')
		ORDER BY id LIMIT ?`, id, maxWakeNoticeItems)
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
