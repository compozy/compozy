package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	daemonStarting    = "daemon_starting"
	daemonDraining    = "daemon_draining"
	wakePointerUnread = "pointer_unread"
)

// The daemon refuses new work while it starts or drains. It checks admission
// before it records a prompt, so the refusal leaves no receipt.
func daemonUnavailable(code string) bool {
	return code == daemonStarting || code == daemonDraining
}

// deferredWake keeps the wake for reconciliation and does not count the attempt.
// The invocation of the sender ends before the daemon accepts work again. Without
// a receipt to replay, Swarm sends the pointer as its own notice. That notice starts
// a new hop chain, as the lead notice for a lost wake does. A chain can restart this
// way only once for each time the daemon starts or drains.
func deferredWake(code string, receiptMissing bool) wakeSettlement {
	return wakeSettlement{state: promptPending, reason: code, unsent: true, background: receiptMissing}
}

// wakePointer names the first unread message. If a later message is the one that
// addresses the member, the pointer names it too. A retry must repeat the text of
// its idempotency key. Both numbers are fixed when Swarm reserves the wake, because
// the message that reserves it stores its targets, including the lead of a report.
func wakePointer(ctx context.Context, db *swarmStore, w wake) (string, error) {
	text := unreadPointer(w)
	var seq int
	var author string
	err := db.QueryRowContext(ctx, `SELECT f.seq, f.author_name FROM messages f
		WHERE f.swarm_id = ? AND f.seq >= ? AND f.author_name <> ?
			AND EXISTS (SELECT 1 FROM json_each(f.mentions_json) WHERE value = ?)
		ORDER BY f.seq LIMIT 1`, w.swarmID, w.firstUnread, w.target, w.target).Scan(&seq, &author)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return "", fmt.Errorf("swarm %s: find the message that addresses %s: %w", w.swarmID, w.target, err)
	case seq != w.firstUnread:
		text += fmt.Sprintf(" #%d (from: %s) addresses you.", seq, author)
	}
	return text + readPointer, nil
}

const readPointer = " Read them with ext__swarm__read."

func unreadPointer(w wake) string {
	return fmt.Sprintf("[swarm %s] New messages from #%d (from: %s).", w.swarmID, w.firstUnread, w.author)
}

// submitPrompt repeats a refused prompt with the text that Swarm v0.8.14 used for the
// same key. A prompt reserved before an upgrade keeps its original text in the host.
// It does this only while the host still holds a reservation without an admission.
// Remove previous in v0.9.0.
func submitPrompt(
	ctx context.Context, c call, params contracts.SessionsPromptParams, previous string,
) (contracts.SessionPromptResult, error) {
	result, err := c.host.PromptSession(ctx, params)
	if err == nil || params.Message == previous {
		return result, err
	}
	if code, _ := hostError(err); code != wakeIdentityConflict {
		return result, err
	}
	status, statusErr := c.host.SessionPromptStatus(ctx, contracts.SessionPromptStatusParams{
		WorkspaceID: params.WorkspaceID, SessionID: params.SessionID, IdempotencyKey: params.IdempotencyKey,
	})
	if statusErr != nil {
		// The caller checks the status again and reports a lookup that still fails.
		return result, err
	}
	if status.State != promptStateUnknown || !status.ReservationRetryable {
		return result, err
	}
	params.Message = previous
	return c.host.PromptSession(ctx, params)
}
