package swarm

import (
	"context"
	"errors"
)

type rosterMessage struct {
	seq          int64
	author, text string
}

func readRosterMessages(
	ctx context.Context, db *swarmStore, id, member string,
) (messages []rosterMessage, err error) {
	rows, err := db.QueryContext(ctx, `SELECT seq, author_name, substr(text, 1, 120) FROM messages
		WHERE swarm_id = ? AND (author_name = ? OR author_name IN (
			SELECT name FROM members WHERE swarm_id = ? AND kind = 'helper' AND added_by = ?
		)) ORDER BY seq DESC LIMIT 5`, id, member, id, member)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var message rosterMessage
		if err := rows.Scan(&message.seq, &message.author, &message.text); err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}
