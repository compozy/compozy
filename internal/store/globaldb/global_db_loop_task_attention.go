package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

func projectLoopExecutionAttentionWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	diagnostic string,
	at time.Time,
) error {
	metadata, loopRun, bound, err := loadBoundLoopExecutionCell(ctx, exec, current)
	if err != nil || !bound {
		return err
	}
	var previousFlag string
	err = exec.QueryRowContext(
		ctx,
		`SELECT attention_flag FROM loop_node_controls WHERE loop_run_id = ? AND node_id = ?`,
		current.LoopRunID,
		metadata.NodeID,
	).Scan(&previousFlag)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: load Loop execution attention: %w", err)
	}
	if at.IsZero() {
		at = current.QueuedAt.UTC()
	}
	if _, err := exec.ExecContext(ctx, `INSERT INTO loop_node_controls (
		loop_run_id, node_id, attention_flag, attention_reason, revision, updated_at
	) VALUES (?, ?, ?, ?, 1, ?)
	ON CONFLICT(loop_run_id, node_id) DO UPDATE SET
		attention_flag = CASE
			WHEN attention_flag = '' OR attention_flag = ? THEN excluded.attention_flag
			ELSE attention_flag
		END,
		attention_reason = CASE
			WHEN attention_flag = '' OR attention_flag = ? THEN excluded.attention_reason
			ELSE attention_reason
		END,
		revision = revision + 1,
		updated_at = excluded.updated_at`,
		current.LoopRunID,
		metadata.NodeID,
		looppkg.AttentionWaitIntervention,
		diagnostic,
		at.UTC(),
		looppkg.AttentionSilence,
		looppkg.AttentionSilence,
	); err != nil {
		return fmt.Errorf("store: project Loop execution attention: %w", err)
	}
	if previousFlag != "" && previousFlag != looppkg.AttentionSilence {
		return nil
	}
	return appendLoopRunEventWithExecutor(
		ctx,
		exec,
		loopRun.ID,
		loopRun.WorkspaceID,
		loopRunEventNodeAttentionFlagged,
		map[string]any{
			loopRunEventPayloadKeyGeneration:    metadata.Generation,
			loopRunEventPayloadKeyNodeID:        metadata.NodeID,
			loopRunEventPayloadKeyItemIndex:     metadata.ItemIndex,
			loopRunEventPayloadKeyExecutionID:   current.ID,
			loopRunEventPayloadKeyAttentionFlag: looppkg.AttentionWaitIntervention,
			loopRunEventPayloadKeyReason:        diagnostic,
		},
		at.UTC(),
	)
}

func loadBoundLoopExecutionCell(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
) (loopNodeExecutionMetadata, looppkg.Run, bool, error) {
	metadata, ok, err := loopNodeMetadataFromExecution(current)
	if err != nil || !ok {
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, err
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(strings.TrimSpace(current.LoopRunID)))
	if err != nil {
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, err
	}
	if strings.TrimSpace(current.WorkspaceID) != string(loopRun.WorkspaceID) {
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, nil
	}
	var status string
	err = exec.QueryRowContext(ctx, `SELECT status FROM loop_generation_outputs
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		  AND execution_id = ? AND epoch = ?`,
		current.LoopRunID,
		metadata.Generation,
		metadata.NodeID,
		metadata.ItemIndex,
		current.ID,
		metadata.Epoch,
	).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, nil
	}
	if err != nil {
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, fmt.Errorf("store: load Loop execution cell: %w", err)
	}
	switch status {
	case loopRunNodeOutputRunning, goalGenerationOutputEnqueued, loopGenerationOutputAwaitingGoal:
		return metadata, loopRun, true, nil
	default:
		return loopNodeExecutionMetadata{}, looppkg.Run{}, false, nil
	}
}
