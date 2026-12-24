package swarm

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// usageTurnLimit is the largest number of turn IDs that the host accepts in one call.
const usageTurnLimit = 200

// unreportedTurn is one ended turn without a token report.
type unreportedTurn struct {
	ended         float64
	turn, session string
}

// compareUnreportedTurns has the order of the query of unreportedTurns.
func compareUnreportedTurns(a, b unreportedTurn) int {
	return cmp.Or(cmp.Compare(b.ended, a.ended), cmp.Compare(a.turn, b.turn), cmp.Compare(a.session, b.session))
}

// turnCycle names one pass through the older turns of a swarm. A pass that can end the checks of the usage is
// separate, because it must ask for each turn after the usage of the sessions is complete.
type turnCycle struct {
	swarm string
	final bool
}

// unreportedTurns lists the ended turns without a token report, from the newest one. A turn counts only when it
// ended inside the membership, with the same limits as finishedUsageWindows.
func unreportedTurns(ctx context.Context, q feedQuery, id string) (turns []unreportedTurn, err error) {
	rows, err := q.QueryContext(ctx, `SELECT unixepoch(t.ended_at, 'subsec') AS ended, t.turn_id, m.session_id
		FROM turn_spans t JOIN members m ON m.swarm_id = t.swarm_id AND m.name = t.member_name
		JOIN swarms s ON s.id = t.swarm_id
		LEFT JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq = m.brief_seq
		WHERE t.swarm_id = ? AND t.total_tokens IS NULL AND m.session_id IS NOT NULL
			AND unixepoch(t.ended_at, 'subsec') >=
				unixepoch(CASE m.kind WHEN 'lead' THEN s.created_at ELSE f.time END, 'subsec')
			AND (m.retired_at IS NULL OR unixepoch(t.ended_at, 'subsec') < unixepoch(m.retired_at, 'subsec'))
			AND (s.finished_at IS NULL OR unixepoch(t.ended_at, 'subsec') < unixepoch(s.finished_at, 'subsec'))
		ORDER BY ended DESC, t.turn_id, m.session_id`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: find turns without a token report: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var turn unreportedTurn
		if err := rows.Scan(&turn.ended, &turn.turn, &turn.session); err != nil {
			return nil, fmt.Errorf("swarm %s: decode turn without a token report: %w", id, err)
		}
		turns = append(turns, turn)
	}
	return turns, rows.Err()
}

// turnsBySession gives the turns the shape of the host request.
func turnsBySession(turns []unreportedTurn) (sessions []contracts.SessionUsageTurns) {
	places := make(map[string]int)
	for _, turn := range turns {
		place, found := places[turn.session]
		if !found {
			place = len(sessions)
			places[turn.session] = place
			sessions = append(sessions, contracts.SessionUsageTurns{SessionID: turn.session})
		}
		sessions[place].TurnIDs = append(sessions[place].TurnIDs, turn.turn)
	}
	return sessions
}

// requestUsage reads the usage of the sessions, and stores the reports of the newest turns that fit in one call.
func requestUsage(
	ctx context.Context, c call, id string, windows []contracts.SessionUsageWindow, turns []unreportedTurn,
) (contracts.SessionsUsageSummaryResult, error) {
	var summary contracts.SessionsUsageSummaryResult
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsUsageSummary, contracts.SessionsUsageSummaryParams{
		WorkspaceID: c.workspace,
		Annotation:  contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
		Windows:     windows,
		Turns:       turnsBySession(turns[:min(len(turns), usageTurnLimit)]),
	}, &summary)
	if err != nil {
		return contracts.SessionsUsageSummaryResult{}, err
	}
	return summary, storeTurnUsage(ctx, c.db, id, summary.Turns)
}

// requestOlderTurns asks for the turns after the newest ones, in pages that the host accepts. The pages have their
// own time limit. A check that reaches the limit saves its place, and the next check continues there. After the
// oldest turn, the next check starts again at the newest one.
func requestOlderTurns(
	ctx context.Context, c call, cycle turnCycle, windows []contracts.SessionUsageWindow, turns []unreportedTurn,
) error {
	ctx, cancel := context.WithTimeout(ctx, c.db.limits().olderTurnsTimeout)
	defer cancel()
	older := turns[min(len(turns), usageTurnLimit):]
	saved, _ := c.db.lastTurnReads.Load(cycle)
	if last, found := saved.(unreportedTurn); found {
		place, exact := slices.BinarySearchFunc(older, last, compareUnreportedTurns)
		if exact {
			place++
		}
		older = older[place:]
	}
	for page := range slices.Chunk(older, usageTurnLimit) {
		if _, err := requestUsage(ctx, c, cycle.swarm, windows, page); err != nil {
			return fmt.Errorf("swarm %s: read the tokens of older turns: %w", cycle.swarm, err)
		}
		c.db.lastTurnReads.Store(cycle, page[len(page)-1])
	}
	c.db.lastTurnReads.Delete(cycle)
	return nil
}

// readOlderTurns reads the reports that readSwarmUsage did not ask for.
func readOlderTurns(ctx context.Context, c call, id string) error {
	turns, err := unreportedTurns(ctx, c.db, id)
	if err != nil {
		return err
	}
	return requestOlderTurns(ctx, c, turnCycle{swarm: id}, nil, turns)
}

// readOlderSwarmTurns runs after the lifecycle decisions. A slow host can then delay only the tokens of old turns.
func readOlderSwarmTurns(ctx context.Context, c call, swarms []swarmCheck) {
	for i := range swarms {
		s := &swarms[i]
		if ctx.Err() != nil {
			return
		}
		if s.state == stateStarting || s.state == stateFinished {
			continue
		}
		if err := readOlderTurns(ctx, c, s.id); err != nil {
			slog.WarnContext(ctx, "Could not read the tokens of all Swarm turns", "swarm_id", s.id, "error", err)
		}
	}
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
