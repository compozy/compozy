package globaldb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

const maxDueLoopWatchPollPageLimit = 1000

// EnqueueDueLoopWatchPollsPage wakes the coordinator of each watching run whose watch source has a
// due poll. The watch source has no event that wakes the run, so this scan is its only clock. A node
// without a stored poll time is due. The page isolates each run and returns the cursor for the next scan.
func (g *LoopRepo) EnqueueDueLoopWatchPollsPage(
	ctx context.Context,
	origin actor.Origin,
	now time.Time,
	after looppkg.ParkedWatchEventScanCursor,
	limit int,
) ([]execution.Execution, looppkg.ParkedWatchEventScanCursor, error) {
	if err := g.checkReady(ctx, "enqueue due loop watch polls"); err != nil {
		return nil, after, err
	}
	normalizedOrigin, err := normalizeLoopCoordinatorReconcileOrigin(origin)
	if err != nil {
		return nil, after, err
	}
	now = g.normalizeLoopCoordinatorReconcileTime(now)
	due, err := g.listDueLoopWatchPolls(ctx, now, after, limit)
	if err != nil {
		return nil, after, err
	}
	enqueued := make([]execution.Execution, 0, len(due))
	completed := after
	var rowErrs []error
	for _, poll := range due {
		created, added, wakeErr := g.EnqueueLoopCoordinatorWake(
			ctx, poll.LoopRunID, loopWatchPollWakeKey(poll.LoopRunID, poll.NodeID), normalizedOrigin, now,
		)
		if wakeErr = normalizeWatchEventsGapWakeError(wakeErr); wakeErr != nil {
			rowErrs = append(rowErrs, fmt.Errorf(
				"store: enqueue due watch poll for Loop run %q node %q: %w", poll.LoopRunID, poll.NodeID, wakeErr,
			))
			if stopsLoopDuePage(ctx, wakeErr) {
				return enqueued, completed, errors.Join(rowErrs...)
			}
		}
		if added {
			enqueued = append(enqueued, created)
		}
		completed = poll
	}
	if len(due) < limit {
		completed = looppkg.ParkedWatchEventScanCursor{}
	}
	return enqueued, completed, errors.Join(rowErrs...)
}

func (g *LoopRepo) listDueLoopWatchPolls(
	ctx context.Context,
	now time.Time,
	after looppkg.ParkedWatchEventScanCursor,
	limit int,
) (due []looppkg.ParkedWatchEventScanCursor, returnErr error) {
	if limit <= 0 || limit > maxDueLoopWatchPollPageLimit {
		return nil, fmt.Errorf(
			"%w: due watch poll page limit must be between 1 and %d",
			looppkg.ErrValidation, maxDueLoopWatchPollPageLimit,
		)
	}
	rows, err := g.readDB.QueryContext(ctx, `WITH parked AS (
		SELECT run.workspace_id, run.id AS loop_run_id, output.node_id,
			CASE WHEN json_valid(output.output_ref) THEN output.output_ref ELSE '{}' END AS state
		FROM loop_runs AS run
		JOIN loop_generation_outputs AS output
		  ON output.loop_run_id = run.id AND output.generation = run.generation
		LEFT JOIN loop_node_controls AS control
		  ON control.loop_run_id = run.id AND control.node_id = output.node_id
		WHERE run.status = 'watching' AND output.status = 'pending'
		  AND COALESCE(control.paused, 0) = 0 AND COALESCE(control.quarantined, 0) = 0
		  AND COALESCE(control.cancel_state, '') = ''
		  AND NOT EXISTS (
			SELECT 1 FROM loop_executions AS coordinator
			WHERE coordinator.loop_run_id = run.id AND coordinator.kind = 'coordinator'
			  AND coordinator.status IN ('queued', 'claimed', 'starting', 'running')
		  )
	)
	SELECT workspace_id, loop_run_id, node_id FROM parked
	WHERE json_extract(state, '$.kind') = 'watch_source_pending'
	  AND COALESCE(json_extract(state, '$.next_poll_at'), '') <= ?
	  AND (workspace_id, loop_run_id, node_id) > (?, ?, ?)
	ORDER BY workspace_id ASC, loop_run_id ASC, node_id ASC
	LIMIT ?`,
		now.UTC().Format(time.RFC3339),
		strings.TrimSpace(after.WorkspaceID), strings.TrimSpace(after.LoopRunID), strings.TrimSpace(after.NodeID),
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("store: query due loop watch polls: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("store: close due loop watch polls: %w", closeErr))
		}
	}()
	due = make([]looppkg.ParkedWatchEventScanCursor, 0, limit)
	for rows.Next() {
		var poll looppkg.ParkedWatchEventScanCursor
		if err := rows.Scan(&poll.WorkspaceID, &poll.LoopRunID, &poll.NodeID); err != nil {
			return nil, fmt.Errorf("store: scan due loop watch poll: %w", err)
		}
		due = append(due, poll)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate due loop watch polls: %w", err)
	}
	return due, nil
}

func loopWatchPollWakeKey(loopRunID string, nodeID string) string {
	return fmt.Sprintf("loop.coordinator.watch_poll.%s.%s", loopRunID, nodeID)
}
