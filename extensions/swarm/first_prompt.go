package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	waitForAdmission     = "admission"
	whenBusyQueue        = "queue"
	promptStateUnknown   = "unknown"
	promptStateQueued    = "queued"
	turnStateRunning     = "running"
	promptStateCompleted = "completed"
	promptStateFailed    = "failed"
	promptStateCanceled  = "canceled"
)

const (
	promptPending  = "pending"
	promptSending  = "sending"
	promptAdmitted = "admitted"
	firstPrompt    = "first_prompt"
)

func (m *addIntent) promptKey() string {
	return "swarm:" + m.actor.swarmID + ":first:" + m.Name
}

func prepareFirstPrompt(ctx context.Context, c call, m *addIntent) error {
	return c.db.write(ctx, func(tx *sql.Tx) error {
		if err := checkAddFence(ctx, tx, m); err != nil {
			return err
		}
		if m.BriefSeq != 0 {
			return nil
		}
		seq, err := appendMessage(ctx, tx, m.actor.swarmID, messageDraft{
			author: m.actor.name, role: m.actor.role, kind: kindBrief, body: m.input.Brief,
			mention: m.Name, requestID: "add:" + m.input.RequestID,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox
			(swarm_id, target_name, first_unread_seq, reason, origin, state, idempotency_key)
			VALUES (?, ?, ?, ?, 'invocation', 'pending', ?)`,
			m.actor.swarmID, m.Name, seq, firstPrompt, m.promptKey()); err != nil {
			return err
		}
		// The first prompt carries the brief. The feed cursor starts there, so the
		// member does not page through messages that predate its assignment. A message that
		// addressed the member while its session started got no wake, so it stays unread.
		_, err = tx.ExecContext(ctx, `UPDATE members AS m SET brief_seq = ?1, add_step = ?2,
			read_seq = MAX(m.read_seq, COALESCE((SELECT MIN(f.seq) - 1 FROM messages f
				WHERE f.swarm_id = m.swarm_id AND f.seq < ?1 AND f.author_name <> m.name
					AND EXISTS (SELECT 1 FROM json_each(f.mentions_json) WHERE value = m.name)), ?1))
			WHERE m.swarm_id = ?3 AND m.name = ?4`, seq, addStepBriefed, m.actor.swarmID, m.Name)
		m.BriefSeq = seq
		return err
	})
}

func sendFirstPrompt(ctx context.Context, c call, m *addIntent) error {
	key := m.promptKey()
	var state string
	err := c.db.QueryRowContext(ctx, "SELECT state FROM outbox WHERE idempotency_key = ?", key).Scan(&state)
	if err != nil {
		return err
	}
	switch state {
	case promptAdmitted, "consumed":
		return nil
	case promptSending:
		admitted, err := recoverFirstPrompt(ctx, c, m)
		if admitted || err != nil {
			return err
		}
	case promptPending:
	default:
		return invalidState(state)
	}
	if err := claimFirstPrompt(ctx, c.db, m); err != nil {
		return err
	}
	var checkout string
	if m.Worktree != nil && m.input.Workspace == checkoutOwn {
		checkout = fmt.Sprintf("Your own working copy: %s (branch %s, created from commit %s).\n",
			m.Worktree.Path, m.Worktree.Branch, m.Worktree.BaseCommit)
	}
	result, err := submitPrompt(ctx, c, contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: m.SessionID, IdempotencyKey: key, MessageID: key,
		InvocationID: c.invocation, Wait: waitForAdmission, WhenBusy: whenBusyQueue,
		Message: firstPromptText(m, checkout),
	}, firstPromptText(m, ""))
	if err != nil {
		if admitted, lookupErr := recoverFirstPrompt(ctx, c, m); lookupErr != nil || !admitted {
			return errors.Join(err, lookupErr)
		}
		return nil
	}
	return settleFirstPrompt(ctx, c.db, key, string(result.Disposition), admittedTurnID(result), result.QueueEntryID)
}

func claimFirstPrompt(ctx context.Context, db *swarmStore, m *addIntent) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		if err := checkAddFence(ctx, tx, m); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE outbox SET state = 'sending', attempt = attempt + 1
			WHERE idempotency_key = ? AND state IN ('pending', 'sending')`, m.promptKey())
		return err
	})
}

func firstPromptText(m *addIntent, checkout string) string {
	// The first turn receives the assignment even when the feed tools are unavailable.
	return fmt.Sprintf("[swarm %s] Your assignment as %s: %s\n%sBrief #%d:\n\n%s",
		m.actor.swarmID, m.Name, m.input.Assignment, checkout, m.BriefSeq, m.input.Brief)
}

func recoverFirstPrompt(ctx context.Context, c call, m *addIntent) (bool, error) {
	status, err := c.host.SessionPromptStatus(ctx, contracts.SessionPromptStatusParams{
		WorkspaceID: c.workspace, SessionID: m.SessionID, IdempotencyKey: m.promptKey(),
	})
	if err != nil {
		return false, err
	}
	switch status.State {
	case promptStateUnknown:
		return false, nil
	case promptStateQueued:
		return true, settleFirstPrompt(ctx, c.db, m.promptKey(), promptStateQueued, status.TurnID, status.QueueEntryID)
	case turnStateRunning, promptStateCompleted, promptStateFailed, promptStateCanceled:
		return true, settleFirstPrompt(ctx, c.db, m.promptKey(), "started", status.TurnID, status.QueueEntryID)
	default:
		return false, fmt.Errorf("unexpected first prompt status %q", status.State)
	}
}

func settleFirstPrompt(ctx context.Context, db *swarmStore, key, disposition, turnID, queueEntryID string) error {
	_, err := db.ExecContext(
		ctx,
		`UPDATE outbox SET state = 'admitted', disposition = ?, turn_id = ?, queue_entry_id = ?,
		settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE idempotency_key = ? AND state = 'sending'`,
		disposition,
		turnID,
		queueEntryID,
		key,
	)
	return err
}
