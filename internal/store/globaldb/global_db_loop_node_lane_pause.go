package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

func (g *LoopRepo) pauseNodeLane(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	mutation looppkg.NodePauseMutation,
	result *looppkg.NodePauseResult,
) error {
	itemIndex := *mutation.ItemIndex
	var status string
	if err := exec.QueryRowContext(ctx, `SELECT status FROM loop_generation_outputs
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`,
		mutation.RunID, run.Generation, mutation.NodeID, itemIndex).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: node lane %s/%d not found", looppkg.ErrValidation, mutation.NodeID, itemIndex)
		}
		return fmt.Errorf("store: load Loop node lane pause target: %w", err)
	}
	insert, err := exec.ExecContext(ctx, `INSERT OR IGNORE INTO loop_node_lane_pauses (
		workspace_id, loop_run_id, generation, node_id, item_index, actor_kind, actor_id, reason, mode, requested_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, mutation.WorkspaceID, mutation.RunID, run.Generation,
		mutation.NodeID, itemIndex, mutation.Actor.Actor.Kind, mutation.Actor.Actor.Ref, mutation.Reason,
		mutation.Mode, mutation.RequestedAt.UTC())
	if err != nil {
		return fmt.Errorf("store: insert Loop node lane pause: %w", err)
	}
	affected, err := insert.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: inspect Loop node lane pause: %w", err)
	}
	if affected == 0 {
		result.Control = pausedNodeControl(mutation, 1)
		return nil
	}
	if mutation.Mode == looppkg.NodePauseCancel {
		result.SessionIDs, err = listNodeCancellationSessions(ctx, exec, looppkg.CancellationMutation{
			WorkspaceID: mutation.WorkspaceID, RunID: mutation.RunID, NodeID: mutation.NodeID,
			ItemIndex: mutation.ItemIndex,
		})
		if err != nil {
			return err
		}
	}
	statuses := "'pending','enqueued','retrying'"
	if mutation.Mode == looppkg.NodePauseCancel {
		statuses += ",'running','control_pending','awaiting_goal'"
	}
	if _, err := exec.ExecContext(ctx, `UPDATE loop_generation_outputs SET status = 'paused', epoch = epoch + 1
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		AND status IN (`+statuses+`)`, mutation.RunID, run.Generation, mutation.NodeID, itemIndex); err != nil {
		return fmt.Errorf("store: park Loop node lane: %w", err)
	}
	if err := appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodePaused,
		nodePauseEventPayload(mutation, 1), mutation.RequestedAt); err != nil {
		return err
	}
	result.Control = pausedNodeControl(mutation, 1)
	result.Applied = true
	return nil
}

func (g *LoopRepo) resumeNodeLane(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	mutation looppkg.NodeResumeMutation,
	result *looppkg.NodeResumeResult,
) error {
	itemIndex := *mutation.ItemIndex
	pausedAt, err := deletePausedNodeLane(ctx, exec, run, mutation, itemIndex)
	if err != nil {
		return err
	}
	pauseDuration := max(mutation.RequestedAt.UTC().Sub(pausedAt.UTC()), 0)
	shiftedAnchor, err := shiftedLoopCellFirstScheduledAt(
		ctx, exec, mutation.RunID, run.Generation, mutation.NodeID, itemIndex, pauseDuration,
	)
	if err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `UPDATE loop_generation_outputs
		SET first_scheduled_at = ?
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`, shiftedAnchor, mutation.RunID,
		run.Generation, mutation.NodeID, itemIndex); err != nil {
		return fmt.Errorf("store: shift Loop node lane action clock: %w", err)
	}
	statusExpression, attemptExpression, nextAttemptExpression, args := nodeLaneResumeExpressions(mutation)
	args = append(args, mutation.RunID, run.Generation, mutation.NodeID, itemIndex)
	if _, err := exec.ExecContext(ctx, `UPDATE loop_generation_outputs SET status = `+statusExpression+`,
		attempt = `+attemptExpression+`, next_attempt_at = `+nextAttemptExpression+`, execution_id = NULL,
		output_ref = CASE WHEN `+statusExpression+` = 'pending' THEN NULL ELSE output_ref END,
		epoch = epoch + 1 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		AND status = 'paused'`, args...); err != nil {
		return fmt.Errorf("store: restore Loop node lane: %w", err)
	}
	if err := appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeResumed,
		nodeResumeEventPayload(mutation, 2), mutation.RequestedAt); err != nil {
		return err
	}
	coordinator, _, err := g.reserveLoopCoordinatorExecutionWithExecutor(ctx, exec, run, mutation.Actor.Origin,
		mutation.RequestedAt, "", fmt.Sprintf("loop.node.resume.%s.%s.%d.%d",
			mutation.RunID, mutation.NodeID, itemIndex, mutation.RequestedAt.UnixNano()))
	if err != nil {
		return err
	}
	generation := run.Generation
	workers, err := listResumedNodeWorkerExecutions(ctx, exec, run.ID, mutation.NodeID, &generation, &itemIndex)
	if err != nil {
		return err
	}
	control, found, err := loadNodePauseControl(ctx, exec, run.WorkspaceID, run.ID, mutation.NodeID)
	if err != nil {
		return err
	}
	if !found {
		control = looppkg.NodeControl{
			LoopRunID: mutation.RunID,
			NodeID:    mutation.NodeID,
			Paused:    false,
			Revision:  2,
			UpdatedAt: mutation.RequestedAt.UTC(),
		}
	}
	result.Control = control
	result.Coordinator = &coordinator
	result.Workers = workers
	result.Applied = true
	return nil
}

func deletePausedNodeLane(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	mutation looppkg.NodeResumeMutation,
	itemIndex int,
) (time.Time, error) {
	var pausedAt time.Time
	if err := exec.QueryRowContext(ctx, `SELECT requested_at FROM loop_node_lane_pauses
		WHERE workspace_id = ? AND loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`,
		mutation.WorkspaceID, mutation.RunID, run.Generation, mutation.NodeID, itemIndex).Scan(&pausedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, loopLifecycleReasonError(looppkg.ReasonCodeNodeNotPaused,
				fmt.Errorf("%w: node lane %s/%d is not paused", looppkg.ErrInvalidTransition,
					mutation.NodeID, itemIndex), nodeLifecycleStateActive,
				nodeLifecycleAllowedTransitions(nodeLifecycleStateActive), nil)
		}
		return time.Time{}, fmt.Errorf("store: load Loop node lane pause: %w", err)
	}
	removed, err := exec.ExecContext(ctx, `DELETE FROM loop_node_lane_pauses
		WHERE workspace_id = ? AND loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`,
		mutation.WorkspaceID, mutation.RunID, run.Generation, mutation.NodeID, itemIndex)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: release Loop node lane pause: %w", err)
	}
	affected, err := removed.RowsAffected()
	if err != nil {
		return time.Time{}, fmt.Errorf("store: inspect Loop node lane resume: %w", err)
	}
	if affected != 1 {
		return time.Time{}, loopLifecycleReasonError(looppkg.ReasonCodeNodeNotPaused,
			fmt.Errorf("%w: node lane %s/%d is not paused", looppkg.ErrInvalidTransition,
				mutation.NodeID, itemIndex), nodeLifecycleStateActive,
			nodeLifecycleAllowedTransitions(nodeLifecycleStateActive), nil)
	}
	return pausedAt, nil
}

func nodeLaneResumeExpressions(mutation looppkg.NodeResumeMutation) (string, string, string, []any) {
	statusExpression := "CASE WHEN next_attempt_at IS NOT NULL AND next_attempt_at > ? THEN 'retrying' ELSE 'pending' END"
	attemptExpression := watchEventsPayloadAttemptKey
	nextAttemptExpression := loopNextAttemptAtColumn
	args := []any{}
	if mutation.Mode == looppkg.NodeResumePlain {
		args = append(args, mutation.RequestedAt.UTC(), mutation.RequestedAt.UTC())
	}
	if mutation.Mode == looppkg.NodeResumeImmediate {
		statusExpression = loopPendingSQLLiteral
		nextAttemptExpression = sqlNullLiteral
	}
	if mutation.Mode == looppkg.NodeResumeResetAttempts {
		statusExpression = loopPendingSQLLiteral
		attemptExpression = "1"
		nextAttemptExpression = sqlNullLiteral
	}
	return statusExpression, attemptExpression, nextAttemptExpression, args
}

func listResumedNodeWorkerExecutions(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	nodeID looppkg.NodeID,
	generation *int,
	itemIndex *int,
) (workers []execution.Execution, err error) {
	// #nosec G202 -- column list and predicates are fixed templates with bound placeholders only.
	query := `SELECT ` + loopExecutionSelectColumns + `
		FROM loop_executions AS e
		JOIN loop_runs AS lr ON lr.id = e.loop_run_id
		WHERE e.loop_run_id = ?
		  AND e.node_id = ?
		  AND e.kind IN ('worker', 'goal_segment')
		  AND e.status = 'queued'
		  AND lr.historical = 0
		  AND lr.pause_requested = 0
		  AND lr.status IN ('running', 'watching')
		  AND EXISTS (
		      SELECT 1 FROM loop_generation_outputs AS o
		      WHERE o.loop_run_id = e.loop_run_id
		        AND o.generation = e.generation
		        AND o.node_id = e.node_id
		        AND o.item_index = e.item_index
		        AND o.epoch = e.cell_epoch
		        AND o.execution_id = e.id
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM loop_node_controls AS lnc
		      WHERE lnc.loop_run_id = e.loop_run_id
		        AND lnc.node_id = e.node_id
		        AND (lnc.paused = 1 OR lnc.quarantined = 1 OR COALESCE(lnc.cancel_state, '') <> '')
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM loop_node_lane_pauses AS lnlp
		      WHERE lnlp.loop_run_id = e.loop_run_id
		        AND lnlp.generation = e.generation
		        AND lnlp.node_id = e.node_id
		        AND lnlp.item_index = e.item_index
		  )`
	args := []any{string(runID), string(nodeID)}
	if generation != nil {
		query += ` AND e.generation = ?`
		args = append(args, *generation)
	}
	if itemIndex != nil {
		query += ` AND e.item_index = ?`
		args = append(args, *itemIndex)
	}
	query += ` ORDER BY e.queued_at ASC, e.id ASC`
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list resumed Loop node worker executions: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "resumed Loop node worker executions") }()
	for rows.Next() {
		scanned, scanErr := scanLoopExecutionRow(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("store: scan resumed Loop node worker execution: %w", scanErr)
		}
		parsed, mapErr := executionFromRow(&scanned)
		if mapErr != nil {
			return nil, mapErr
		}
		workers = append(workers, parsed)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate resumed Loop node worker executions: %w", err)
	}
	return workers, nil
}
