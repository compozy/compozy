package swarm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func noticeKey(id string, firstID int64) string {
	return fmt.Sprintf("swarm:%s:wake-notice:%d", id, firstID)
}

type queuedNotice struct {
	firstID     int64
	lead, entry string
}

// Finish owns the lifecycle transition. A paused swarm can still resume and needs its notices.
func cancelFinishedNotices(ctx context.Context, c call, id string) error {
	rows, err := c.db.QueryContext(ctx, `SELECT b.first_id, s.lead_session_id, b.queue_entry_id
		FROM provider_notice_batches b JOIN swarms s ON s.id = b.swarm_id
		WHERE s.id = ? AND s.final_summary IS NOT NULL AND b.queue_entry_id IS NOT NULL
		ORDER BY b.first_id`, id)
	if err != nil {
		return err
	}
	var notices []queuedNotice
	for rows.Next() {
		var notice queuedNotice
		if err := rows.Scan(&notice.firstID, &notice.lead, &notice.entry); err != nil {
			return errors.Join(err, rows.Close())
		}
		notices = append(notices, notice)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var result error
	for _, notice := range notices {
		checkCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
		err := cancelQueuedNotice(checkCtx, c, id, notice)
		cancel()
		if err != nil {
			result = errors.Join(result, fmt.Errorf("withdraw Swarm %s notice %d: %w", id, notice.firstID, err))
		}
	}
	return result
}

func cancelQueuedNotice(ctx context.Context, c call, id string, notice queuedNotice) error {
	w := wake{sessionID: notice.lead, key: noticeKey(id, notice.firstID)}
	status, err := promptStatus(ctx, c, w)
	if isMissingWakeSession(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if status.State == promptStateUnknown || status.State == promptStateQueued && status.QueueEntryID != notice.entry {
		slog.WarnContext(ctx, "Could not confirm queued Swarm notice at finish", "swarm_id", id,
			"session_id", notice.lead, "notice_id", notice.firstID, "state", status.State)
		return nil
	}
	if status.State == promptStateQueued && status.TurnID == "" {
		var reply contracts.SessionPromptResult
		err := c.host.Request(ctx, cancelInputMethod, contracts.SessionInputTargetParams{
			WorkspaceID: c.workspace, SessionID: notice.lead, QueueEntryID: notice.entry,
		}, &reply)
		if err != nil && !isMissingWakeSession(err) {
			// The entry can start between the status lookup and cancellation.
			current, checkErr := promptStatus(ctx, c, w)
			if !isMissingWakeSession(checkErr) && (checkErr != nil ||
				current.State != turnStateRunning && !terminalWakeStatus(current.State)) {
				return errors.Join(err, checkErr)
			}
		}
	}
	_, err = c.db.ExecContext(ctx, `UPDATE provider_notice_batches SET queue_entry_id = NULL
		WHERE swarm_id = ? AND first_id = ? AND queue_entry_id = ?`, id, notice.firstID, notice.entry)
	return err
}
