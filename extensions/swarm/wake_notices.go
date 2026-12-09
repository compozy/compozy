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
	noticeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
	defer cancel()
	_, err = c.host.PromptSession(noticeCtx, contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: notice.session, Message: notice.message, IdempotencyKey: key,
		MessageID: key, Wait: "admission", WhenBusy: "queue",
	})
	if err != nil {
		return err
	}
	_, err = c.db.ExecContext(noticeCtx, "UPDATE wake_notices SET sent = 1 WHERE swarm_id = ? AND first_id = ?",
		id, notice.firstID)
	return err
}

func claimWakeNotice(ctx context.Context, tx *sql.Tx, id string, now time.Time) (wakeNotice, error) {
	var notice wakeNotice
	at := now.UnixMilli()
	err := tx.QueryRowContext(ctx, `SELECT lead_session_id FROM swarms WHERE id = ? AND state = 'open'
		AND NOT EXISTS (SELECT 1 FROM wake_notices WHERE swarm_id = ? AND last_attempt_ms > ?)`,
		id, id, at-wakeNoticeInterval.Milliseconds()).Scan(&notice.session)
	if errors.Is(err, sql.ErrNoRows) {
		return wakeNotice{}, nil
	}
	if err != nil {
		return wakeNotice{}, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE wake_notices SET last_attempt_ms = ?
		WHERE swarm_id = ? AND sent = 0 RETURNING first_id, message`, at, id).
		Scan(&notice.firstID, &notice.message)
	if !errors.Is(err, sql.ErrNoRows) {
		return notice, err
	}
	return reserveWakeNotice(ctx, tx, id, notice.session, at)
}

func reserveWakeNotice(ctx context.Context, tx *sql.Tx, id, lead string, at int64) (wakeNotice, error) {
	ids, message, err := wakeNoticeSummary(ctx, tx, id)
	if err != nil || len(ids) == 0 {
		return wakeNotice{}, err
	}
	first := ids[0]
	_, err = tx.ExecContext(ctx, `INSERT INTO wake_notices (swarm_id, first_id, message, last_attempt_ms)
		VALUES (?, ?, ?, ?)`, id, first, message, at)
	if err != nil {
		return wakeNotice{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE outbox SET notice_batched = 1 WHERE swarm_id = ?
		AND id BETWEEN ? AND ? AND state IN ('lost','refused')`, id, first, ids[len(ids)-1])
	return wakeNotice{firstID: first, session: lead, message: message}, err
}

func wakeNoticeSummary(ctx context.Context, tx *sql.Tx, id string) (ids []int64, message string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, target_name, COALESCE(last_error, state) FROM outbox
		WHERE swarm_id = ? AND notice_batched = 0 AND reason IN ('mention','report')
		AND state IN ('lost','refused') ORDER BY id LIMIT ?`, id, maxWakeNoticeItems)
	if err != nil {
		return nil, "", err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var body strings.Builder
	fmt.Fprintf(&body, "[swarm %s] Some wakes were not delivered:\n", id)
	for rows.Next() {
		var wakeID int64
		var target, reason string
		if err := rows.Scan(&wakeID, &target, &reason); err != nil {
			return nil, "", err
		}
		ids = append(ids, wakeID)
		fmt.Fprintf(&body, "- %s (%s)\n", target, reason)
	}
	body.WriteString("Read the feed with ext__swarm__read.")
	return ids, body.String(), rows.Err()
}
