package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// usageTurnLimit is the largest number of turn IDs that the host accepts in one call.
const usageTurnLimit = 200

// unreportedTurns lists the ended turns without a token report, from the newest one. A turn counts only when it
// ended inside the membership, with the same limits as finishedUsageWindows.
func unreportedTurns(ctx context.Context, q feedQuery, id string) (turns []contracts.SessionUsageTurns, err error) {
	rows, err := q.QueryContext(ctx, `SELECT m.session_id, t.turn_id
		FROM turn_spans t JOIN members m ON m.swarm_id = t.swarm_id AND m.name = t.member_name
		JOIN swarms s ON s.id = t.swarm_id
		LEFT JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq = m.brief_seq
		WHERE t.swarm_id = ? AND t.total_tokens IS NULL AND m.session_id IS NOT NULL
			AND unixepoch(t.ended_at, 'subsec') >=
				unixepoch(CASE m.kind WHEN 'lead' THEN s.created_at ELSE f.time END, 'subsec')
			AND (m.retired_at IS NULL OR unixepoch(t.ended_at, 'subsec') < unixepoch(m.retired_at, 'subsec'))
			AND (s.finished_at IS NULL OR unixepoch(t.ended_at, 'subsec') < unixepoch(s.finished_at, 'subsec'))
		ORDER BY unixepoch(t.ended_at, 'subsec') DESC, t.turn_id LIMIT ?`, id, usageTurnLimit)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: find turns without a token report: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	places := make(map[string]int)
	for rows.Next() {
		var session, turn string
		if err := rows.Scan(&session, &turn); err != nil {
			return nil, fmt.Errorf("swarm %s: decode turn without a token report: %w", id, err)
		}
		place, found := places[session]
		if !found {
			place = len(turns)
			places[session] = place
			turns = append(turns, contracts.SessionUsageTurns{SessionID: session})
		}
		turns[place].TurnIDs = append(turns[place].TurnIDs, turn)
	}
	return turns, rows.Err()
}

// storeTurnUsage keeps the first report of a turn. A turn without an answer stays open for the next check.
func storeTurnUsage(ctx context.Context, db *swarmStore, id string, turns []contracts.SessionTurnUsage) error {
	if db.readOnly || len(turns) == 0 {
		return nil
	}
	err := db.write(ctx, func(tx *sql.Tx) error {
		for _, turn := range turns {
			if _, err := tx.ExecContext(ctx, `UPDATE turn_spans SET total_tokens = ?
				WHERE swarm_id = ? AND turn_id = ? AND total_tokens IS NULL
					AND member_name IN (SELECT name FROM members WHERE swarm_id = ? AND session_id = ?)`,
				max(0, turn.TotalTokens), id, turn.TurnID, id, turn.SessionID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("swarm %s: store the tokens of the turns: %w", id, err)
	}
	return nil
}

// saveTurnRuntime stores the runtime that the session change of an open turn reports. A turn without
// such a change has no model.
func saveTurnRuntime(
	ctx context.Context, db *swarmStore, id string, m memberCheck, row contracts.AnnotatedSessionSummary,
) error {
	runtime := row.Runtime.Effective
	if row.Turn == nil || row.Turn.State != turnStateRunning || runtime == nil || runtime.Model == "" {
		return nil
	}
	_, err := db.ExecContext(ctx, `UPDATE turn_spans SET provider = ?, model = ?
		WHERE swarm_id = ? AND member_name = ? AND turn_id = ? AND model IS NULL AND ended_at IS NULL`,
		runtime.Provider, runtime.Model, id, m.name, row.Turn.ID)
	if err != nil {
		return fmt.Errorf("swarm %s: store the model of turn %s: %w", id, row.Turn.ID, err)
	}
	return nil
}
