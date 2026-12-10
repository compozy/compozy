package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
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
	if err := restorePausedNodeCellRows(ctx, exec, mutation.RunID, run.Generation, mutation, &itemIndex); err != nil {
		return err
	}
	if err := appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeResumed,
		nodeResumeEventPayload(mutation, 2), mutation.RequestedAt); err != nil {
		return err
	}
	coordinator, err := g.reserveOrReuseOpenLoopCoordinatorExecutionWithExecutor(
		ctx, exec, run, mutation.Actor.Origin, mutation.RequestedAt,
		fmt.Sprintf("loop.node.resume.%s.%s.%d.%d",
			mutation.RunID, mutation.NodeID, itemIndex, mutation.RequestedAt.UnixNano()),
	)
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

const (
	loopOutputStatusPending = "pending"
	loopMetadataEpochKey    = "epoch"
)

type pausedNodeCellRow struct {
	itemIndex     int
	attempt       int
	epoch         int64
	nextAttemptAt sql.NullString
	executionID   sql.NullString
	execStatus    string
	execAttempt   int
	execMetadata  string
}

func restorePausedNodeCellRows(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	generation int,
	mutation looppkg.NodeResumeMutation,
	itemIndex *int,
) error {
	cells, err := listPausedNodeCellRows(ctx, exec, runID, generation, mutation.NodeID, itemIndex)
	if err != nil {
		return err
	}
	for _, cell := range cells {
		if err := reconcilePausedNodeCellRow(ctx, exec, runID, generation, mutation, cell); err != nil {
			return err
		}
	}
	return nil
}

func listPausedNodeCellRows(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	generation int,
	nodeID looppkg.NodeID,
	itemIndex *int,
) (cells []pausedNodeCellRow, err error) {
	query := `SELECT o.item_index, o.attempt, o.epoch, o.next_attempt_at, o.execution_id,
		COALESCE(e.status, ''), COALESCE(e.attempt, 0), COALESCE(e.metadata_json, '')
		FROM loop_generation_outputs AS o
		LEFT JOIN loop_executions AS e ON e.id = o.execution_id
		WHERE o.loop_run_id = ? AND o.generation = ? AND o.node_id = ? AND o.status = 'paused'`
	args := []any{runID, generation, nodeID}
	if itemIndex != nil {
		query += ` AND o.item_index = ?`
		args = append(args, *itemIndex)
	}
	query += ` ORDER BY o.item_index ASC`
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list paused Loop node cells: %w", err)
	}
	defer func() { err = joinRowsCloseError(rows, err, "paused Loop node cells") }()
	for rows.Next() {
		var cell pausedNodeCellRow
		if scanErr := rows.Scan(
			&cell.itemIndex, &cell.attempt, &cell.epoch, &cell.nextAttemptAt, &cell.executionID,
			&cell.execStatus, &cell.execAttempt, &cell.execMetadata,
		); scanErr != nil {
			return nil, fmt.Errorf("store: scan paused Loop node cell: %w", scanErr)
		}
		cells = append(cells, cell)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate paused Loop node cells: %w", err)
	}
	return cells, nil
}

func reconcilePausedNodeCellRow(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	generation int,
	mutation looppkg.NodeResumeMutation,
	cell pausedNodeCellRow,
) error {
	targetStatus, targetAttempt, clearNextAttempt, err := resolvedPausedCellResumeTarget(mutation, cell)
	if err != nil {
		return err
	}
	nextEpoch := cell.epoch + 1
	execID := strings.TrimSpace(cell.executionID.String)
	if cell.executionID.Valid && execID != "" && cell.execStatus == string(execution.StatusQueued) {
		if targetStatus == loopOutputStatusPending && cell.execAttempt == targetAttempt {
			reused, reuseErr := advanceQueuedCellExecutionEpoch(ctx, exec, execID, cell.execMetadata, nextEpoch)
			if reuseErr != nil {
				return reuseErr
			}
			if reused {
				if _, err := exec.ExecContext(ctx, `UPDATE loop_generation_outputs
					SET status = 'enqueued', attempt = ?, next_attempt_at = NULL, output_ref = NULL, epoch = ?
					WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
					  AND status = 'paused'`,
					targetAttempt, nextEpoch, runID, generation, mutation.NodeID, cell.itemIndex); err != nil {
					return fmt.Errorf("store: re-link resumed Loop node cell: %w", err)
				}
				return nil
			}
		}
		if _, err := exec.ExecContext(ctx, `UPDATE loop_executions
			SET status = 'canceled', ended_at = ?, failure_kind = ''
			WHERE id = ? AND status = 'queued'`,
			store.FormatTimestamp(mutation.RequestedAt.UTC()), execID); err != nil {
			return fmt.Errorf("store: cancel superseded queued Loop worker %q: %w", execID, err)
		}
	}
	_, err = exec.ExecContext(ctx, `UPDATE loop_generation_outputs
		SET status = ?,
		    attempt = ?,
		    next_attempt_at = CASE WHEN ? THEN NULL ELSE next_attempt_at END,
		    execution_id = NULL,
		    output_ref = CASE WHEN ? = 'pending' THEN NULL ELSE output_ref END,
		    epoch = ?
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		  AND status = 'paused'`,
		targetStatus, targetAttempt, clearNextAttempt, targetStatus, nextEpoch,
		runID, generation, mutation.NodeID, cell.itemIndex)
	if err != nil {
		return fmt.Errorf("store: restore paused Loop node cell: %w", err)
	}
	return nil
}

func resolvedPausedCellResumeTarget(
	mutation looppkg.NodeResumeMutation,
	cell pausedNodeCellRow,
) (status string, attempt int, clearNextAttempt bool, err error) {
	attempt = cell.attempt
	switch mutation.Mode {
	case looppkg.NodeResumeImmediate:
		return loopOutputStatusPending, attempt, true, nil
	case looppkg.NodeResumeResetAttempts:
		return loopOutputStatusPending, 1, true, nil
	default:
		if cell.nextAttemptAt.Valid && strings.TrimSpace(cell.nextAttemptAt.String) != "" {
			parsed, parseErr := parseLoopRunTimestamp(cell.nextAttemptAt.String)
			if parseErr != nil {
				return "", 0, false, fmt.Errorf("store: parse paused cell next_attempt_at: %w", parseErr)
			}
			if parsed.UTC().After(mutation.RequestedAt.UTC()) {
				return "retrying", attempt, false, nil
			}
		}
		return loopOutputStatusPending, attempt, false, nil
	}
}

func advanceQueuedCellExecutionEpoch(
	ctx context.Context,
	exec globalSQLExecutor,
	executionID, rawMetadata string,
	nextEpoch int64,
) (bool, error) {
	updatedMeta, err := patchExecutionMetadataEpoch(rawMetadata, nextEpoch)
	if err != nil {
		return false, err
	}
	res, err := exec.ExecContext(ctx, `UPDATE loop_executions
		SET cell_epoch = ?,
		    metadata_json = CASE WHEN ? = '' THEN metadata_json ELSE ? END
		WHERE id = ? AND status = 'queued'`,
		nextEpoch, updatedMeta, updatedMeta, executionID)
	if err != nil {
		return false, fmt.Errorf("store: advance resumed Loop worker %q epoch: %w", executionID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: inspect resumed Loop worker %q epoch update: %w", executionID, err)
	}
	return affected == 1, nil
}

func patchExecutionMetadataEpoch(raw string, nextEpoch int64) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || payload == nil {
		return "", nil
	}
	encodedEpoch, err := json.Marshal(nextEpoch)
	if err != nil {
		return "", fmt.Errorf("store: marshal resumed worker execution epoch: %w", err)
	}
	payload[loopMetadataEpochKey] = json.RawMessage(encodedEpoch)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("store: marshal resumed worker execution metadata: %w", err)
	}
	return string(encoded), nil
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
