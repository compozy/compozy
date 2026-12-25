package loop

import (
	"context"
	"fmt"
)

// upsertGenerationOutputSQL fences stale same-epoch snapshots while it preserves completed run-loop await
// refinement.
const upsertGenerationOutputSQL = `INSERT INTO loop_generation_outputs (
		loop_run_id, generation, node_id, item_index, status, output_id, artifact_name,
		output_ref, execution_id, child_loop_run_id, resolved_runtime_json, attempt, next_attempt_at,
		first_scheduled_at, epoch
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(loop_run_id, generation, node_id, item_index) DO UPDATE SET
		status = excluded.status,
		output_id = excluded.output_id,
		artifact_name = excluded.artifact_name,
		output_ref = excluded.output_ref,
		execution_id = excluded.execution_id,
		child_loop_run_id = excluded.child_loop_run_id,
		resolved_runtime_json = COALESCE(
			excluded.resolved_runtime_json,
			loop_generation_outputs.resolved_runtime_json
		),
		attempt = excluded.attempt,
		next_attempt_at = excluded.next_attempt_at,
		first_scheduled_at = COALESCE(
			loop_generation_outputs.first_scheduled_at,
			excluded.first_scheduled_at
		),
		epoch = excluded.epoch
	WHERE loop_generation_outputs.epoch = ? AND NOT (
		loop_generation_outputs.epoch = excluded.epoch
		AND loop_generation_outputs.status IN ('succeeded', 'partial', 'failed', 'canceled', 'quarantined')
		AND excluded.status IN ('pending', 'enqueued', 'running', 'retrying', 'waiting',
			'paused', 'awaiting_child', 'control_pending', 'awaiting_goal')
		AND NOT (
			loop_generation_outputs.status = 'succeeded'
			AND excluded.status = 'awaiting_child'
			AND excluded.execution_id IS NOT NULL
			AND loop_generation_outputs.execution_id IS excluded.execution_id
			AND loop_generation_outputs.child_loop_run_id IS NULL AND excluded.child_loop_run_id IS NOT NULL
		)
	) AND NOT (
		loop_generation_outputs.epoch = excluded.epoch
		AND loop_generation_outputs.status = 'control_pending'
		AND excluded.status IN ('enqueued', 'running')
		AND loop_generation_outputs.execution_id IS excluded.execution_id
	)`

func writeGenerationOutput(
	ctx context.Context,
	tx Tx,
	loopRunID string,
	generation int,
	output GenerationOutput, resolvedRuntime any,
) error {
	expectedEpoch := output.Epoch
	if output.ExpectedEpoch != nil {
		expectedEpoch = *output.ExpectedEpoch
	}
	result, err := tx.ExecContext(
		ctx,
		upsertGenerationOutputSQL,
		loopRunID,
		generation,
		output.NodeID,
		output.ItemIndex,
		output.Status,
		sqlNullString(output.OutputID),
		sqlNullString(output.ArtifactName),
		sqlNullString(output.OutputRef),
		sqlNullString(output.ExecutionID),
		sqlNullString(output.ChildLoopRunID),
		resolvedRuntime,
		output.Attempt,
		output.NextAttemptAt,
		output.FirstScheduledAt,
		output.Epoch,
		expectedEpoch,
	)
	if err != nil {
		return fmt.Errorf("loop: write generation output %s/%d: %w", output.NodeID, output.ItemIndex, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("loop: inspect generation output %s/%d write: %w", output.NodeID, output.ItemIndex, err)
	}
	if affected > 0 {
		return nil
	}
	settled, err := workerSettledObservedOutput(ctx, tx, loopRunID, generation, &output, expectedEpoch)
	if err != nil {
		return err
	}
	if settled {
		return nil
	}
	return staleGenerationOutputError{
		nodeID:        output.NodeID,
		itemIndex:     output.ItemIndex,
		expectedEpoch: expectedEpoch,
	}
}

// workerSettledObservedOutput reports whether the worker that the planner saw in flight settled its own
// cell before the plan was committed. A gate can take many minutes, so this is normal. The plan did not
// change that cell, and it keeps the generation in flight. The settled row stays and the verdict is kept.
func workerSettledObservedOutput(
	ctx context.Context,
	tx Tx,
	loopRunID string,
	generation int,
	output *GenerationOutput,
	expectedEpoch int64,
) (bool, error) {
	inFlight := output.Status == generationOutputEnqueued || output.Status == generationOutputRunning
	if !inFlight || output.ExecutionID == "" || output.Epoch != expectedEpoch {
		return false, nil
	}
	var settled bool
	if err := tx.QueryRowContext(
		ctx,
		`SELECT EXISTS (
			SELECT 1 FROM loop_generation_outputs
			WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
			  AND epoch = ? AND execution_id = ?
			  AND status IN ('succeeded', 'partial', 'failed', 'canceled', 'quarantined', 'control_pending')
		)`,
		loopRunID,
		generation,
		output.NodeID,
		output.ItemIndex,
		expectedEpoch,
		output.ExecutionID,
	).Scan(&settled); err != nil {
		return false, fmt.Errorf(
			"loop: read settled generation output %s/%d: %w", output.NodeID, output.ItemIndex, err,
		)
	}
	return settled, nil
}
