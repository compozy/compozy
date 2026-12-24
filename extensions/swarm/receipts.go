package swarm

import (
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

const (
	receiptRead             = "read"
	receiptNotDelivered     = "not_delivered"
	receiptWaitingForResume = "waiting_for_resume"
	receiptNotNotified      = "not_notified"
	receiptNotConfirmed     = "not_confirmed"
	receiptWaiting          = "waiting"
)

// messageReceipt is the state of one member that an operator message addresses.
type messageReceipt struct {
	Name  string
	State string
	// Cause is the host code of a refused notification.
	Cause string
}

type receiptFacts struct {
	read        bool
	memberState string
	paused      bool
	wakeState   string
	wakeError   string
}

func recordReceipts(ctx context.Context, tx *sql.Tx, id string, seq int, targets []wakeTarget) error {
	for _, target := range targets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_receipts (swarm_id, seq, member_name)
			VALUES (?, ?, ?)`, id, seq, target.name); err != nil {
			return fmt.Errorf("swarm %s: record receipt of message %d for %s: %w", id, seq, target.name, err)
		}
	}
	return nil
}

func requireReplyTarget(ctx context.Context, q rowQuery, id string, replyTo int) error {
	if replyTo == 0 {
		return nil
	}
	var found bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM messages WHERE swarm_id = ? AND seq = ?)",
		id, replyTo).Scan(&found)
	if err != nil {
		return fmt.Errorf("swarm %s: find message %d to reply to: %w", id, replyTo, err)
	}
	if !found {
		return invalid(fieldReplyTo, "use the number of an earlier message")
	}
	return nil
}

// markReceiptsRead records only the messages that this read returned. The read cursor proves nothing,
// because a filtered read can move it past a message that the member did not see.
func markReceiptsRead(ctx context.Context, q feedQuery, a actor, messages []feedMessage) error {
	numbers := make([]int, 0, len(messages))
	for i := range messages {
		if messages[i].Author.Kind == roleOperator {
			numbers = append(numbers, messages[i].Seq)
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	encoded, err := jsonv2.Marshal(numbers)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE message_receipts SET read_at = ?
		WHERE swarm_id = ? AND member_name = ? AND read_at IS NULL
			AND seq IN (SELECT value FROM json_each(?))`,
		time.Now().UTC().Format(time.RFC3339Nano), a.swarmID, a.name, string(encoded))
	if err != nil {
		return fmt.Errorf("swarm %s: record messages read by %s: %w", a.swarmID, a.name, err)
	}
	return nil
}

func receiptState(name string, f receiptFacts) messageReceipt {
	receipt := messageReceipt{Name: name, State: receiptWaiting}
	switch {
	case f.read:
		receipt.State = receiptRead
	case memberLeft(f.memberState):
		receipt.State = receiptNotDelivered
	case f.paused || f.wakeState == wakeHeld:
		receipt.State = receiptWaitingForResume
	case f.wakeState == wakeRefused:
		receipt.State, receipt.Cause = receiptNotNotified, firstNonempty(f.wakeError, wakeRefused)
	case f.wakeState == wakeLost:
		receipt.State = receiptNotConfirmed
	}
	return receipt
}

func memberLeft(state string) bool {
	return state == stateRetiring || state == stateRetired || state == stateAddFailed
}

// readReceipts returns the receipts of the given messages by message number. A message from
// before the receipt migration has none.
func readReceipts(ctx context.Context, q feedQuery, id string, numbers []int64) (
	receipts map[int64][]messageReceipt, err error,
) {
	receipts = make(map[int64][]messageReceipt)
	if len(numbers) == 0 {
		return receipts, nil
	}
	encoded, err := jsonv2.Marshal(numbers)
	if err != nil {
		return nil, err
	}
	// The newest notification that covers the message wins, so a retry replaces a failed attempt.
	rows, err := q.QueryContext(ctx, `SELECT r.seq, r.member_name, r.read_at IS NOT NULL, m.state,
		s.state = 'paused', COALESCE(o.state, ''), COALESCE(o.last_error, '')
		FROM message_receipts r
		JOIN swarms s ON s.id = r.swarm_id
		JOIN members m ON m.swarm_id = r.swarm_id AND m.name = r.member_name
		LEFT JOIN outbox o ON o.id = (SELECT MAX(w.id) FROM outbox w
			WHERE w.swarm_id = r.swarm_id AND w.target_name = r.member_name
				AND w.reason IN ('mention', 'report', 'first_prompt')
				AND w.first_unread_seq <= r.seq AND r.seq <= MAX(w.first_unread_seq, w.covered_seq))
		WHERE r.swarm_id = ? AND r.seq IN (SELECT value FROM json_each(?))
		ORDER BY r.seq, m.rowid`, id, string(encoded))
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read message receipts: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var number int64
		var name string
		var facts receiptFacts
		if err := rows.Scan(&number, &name, &facts.read, &facts.memberState, &facts.paused,
			&facts.wakeState, &facts.wakeError); err != nil {
			return nil, err
		}
		receipts[number] = append(receipts[number], receiptState(name, facts))
	}
	return receipts, rows.Err()
}
