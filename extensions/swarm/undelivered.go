package swarm

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// undeliveredMessage is an operator message that did not reach a member that it addresses.
type undeliveredMessage struct {
	seq      int64
	at       string
	headline string
	receipts []messageReceipt
}

// loadUndelivered checks only the newest operator message to each member. A later message to the same
// member, an operator reply to the message, or a citation of it replaces it.
func loadUndelivered(ctx context.Context, q feedQuery, id string) (failed []undeliveredMessage, err error) {
	rows, err := q.QueryContext(ctx, `SELECT m.seq, m.time, COALESCE(m.headline, ''), m.text FROM messages m
		WHERE m.swarm_id = ?1 AND m.seq IN (SELECT newest.seq FROM
				(SELECT MAX(seq) AS seq, read_at FROM message_receipts WHERE swarm_id = ?1 GROUP BY member_name) newest
				WHERE newest.read_at IS NULL)
			AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = m.swarm_id AND f.seq > m.seq
				AND f.author_kind = 'operator'
				AND (f.reply_to = m.seq OR m.seq IN (SELECT value FROM json_each(f.cites_json))))
		ORDER BY m.seq`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: find operator messages without a reader: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var numbers []int64
	for rows.Next() {
		var message undeliveredMessage
		var text string
		if err := rows.Scan(&message.seq, &message.at, &message.headline, &text); err != nil {
			return nil, err
		}
		message.headline = storedHeadline(message.headline, text)
		failed, numbers = append(failed, message), append(numbers, message.seq)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	receipts, err := readReceipts(ctx, q, id, numbers)
	if err != nil {
		return nil, err
	}
	for i := range failed {
		failed[i].receipts = receipts[failed[i].seq]
	}
	return slices.DeleteFunc(failed, func(message undeliveredMessage) bool {
		return !deliveryFailed(message.receipts)
	}), nil
}

// deliveryFailed is true when a notification was refused, or when all the readers left.
func deliveryFailed(receipts []messageReceipt) bool {
	left := 0
	for _, receipt := range receipts {
		switch receipt.State {
		case receiptNotNotified:
			return true
		case receiptNotDelivered:
			left++
		}
	}
	return left > 0 && left == len(receipts)
}
