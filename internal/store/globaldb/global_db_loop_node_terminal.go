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
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type loopNodeExecutionMetadata struct {
	Generation int    `json:"generation"`
	NodeID     string `json:"node_id"`
	ItemIndex  int    `json:"item_index"`
	Attempt    int    `json:"attempt"`
	Epoch      int64  `json:"epoch"`
}

const (
	loopNodeOutcomeFailure  = "failure"
	loopNodeOutputFailed    = "failed"
	loopNodeOutputSucceeded = "succeeded"
	loopNodeOutputWaiting   = "waiting"
)

func recordLoopNodeTerminalWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	outcome string,
	resultPayload json.RawMessage,
	explicitOutputRef string,
	terminalAt time.Time,
) error {
	if current == nil || !current.IsLoopWorker() {
		return nil
	}
	loopRunID := strings.TrimSpace(current.LoopRunID)
	status := loopNodeOutputSucceeded
	if outcome == loopNodeOutcomeFailure {
		status = loopNodeOutputFailed
	}
	outputRef := strings.TrimSpace(explicitOutputRef)
	externalizeBlob := false
	if outcome != loopNodeOutcomeFailure {
		if outputRef == "" && looppkg.OutputPayloadRequiresRef(resultPayload) {
			outputRef = looppkg.OutputRefForPayload(resultPayload)
			externalizeBlob = true
		} else if outputRef == "" {
			outputRef = loopNodeTerminalOutputRef("", resultPayload)
		}
	}
	recorded, err := updateLoopNodeOutputStatusWithExecutor(ctx, exec, current, loopRunID, status, outputRef)
	if err != nil {
		return err
	}
	if !recorded {
		// Late arrival: leave newer cell & loop_output_blobs untouched, but still count late tokens!
		if _, err := refreshLoopTokensUsedWithExecutor(ctx, exec, loopRunID); err != nil {
			return err
		}
		return appendLoopNodeLateArrivalWithExecutor(ctx, exec, current, outcome, terminalAt)
	}
	if externalizeBlob {
		if err := upsertLoopOutputBlobWithExecutor(ctx, exec, outputRef, resultPayload, terminalAt); err != nil {
			return err
		}
	}
	affected, err := sqlcgen.New(exec).UpdateLoopRunNodeTerminal(ctx, sqlcgen.UpdateLoopRunNodeTerminalParams{
		TerminalAt: terminalAt.UTC(),
		ID:         loopRunID,
	})
	if err != nil {
		return fmt.Errorf("store: record loop run %q node terminal progress: %w", loopRunID, err)
	}
	if affected == 0 {
		return fmt.Errorf("store: loop run %q: %w", loopRunID, looppkg.ErrRunNotFound)
	}
	tokensUsed, err := refreshLoopTokensUsedWithExecutor(ctx, exec, loopRunID)
	if err != nil {
		return err
	}
	return appendLoopNodeTerminalEventsWithExecutor(
		ctx, exec, current, outcome, outputRef, tokensUsed, terminalAt,
	)
}

func appendLoopNodeLateArrivalWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	outcome string,
	at time.Time,
) error {
	metadata, ok, err := loopNodeMetadataFromExecution(current)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: loop worker %q has invalid lifecycle metadata", looppkg.ErrValidation, current.ID)
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(current.LoopRunID))
	if err != nil {
		return err
	}
	return appendLoopRunEventWithExecutor(
		ctx,
		exec,
		loopRun.ID,
		loopRun.WorkspaceID,
		loopRunEventLateArrival,
		map[string]any{
			loopRunEventPayloadKeyGeneration:  metadata.Generation,
			loopRunEventPayloadKeyNodeID:      metadata.NodeID,
			loopRunEventPayloadKeyItemIndex:   metadata.ItemIndex,
			loopRunEventPayloadKeyExecutionID: current.ID,
			watchEventsPayloadAttemptKey:      metadata.Attempt,
			loopRunEventPayloadKeyIssuedEpoch: metadata.Epoch,
			globalDBOutcomeKey:                strings.TrimSpace(outcome),
		},
		at,
	)
}

func updateLoopNodeOutputStatusWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	loopRunID string,
	status string,
	outputRef string,
) (bool, error) {
	metadata, ok, err := loopNodeMetadataFromExecution(current)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf(
			"%w: loop worker %q has invalid lifecycle metadata", looppkg.ErrValidation, current.ID,
		)
	}
	trimmedRef := strings.TrimSpace(outputRef)
	result, err := exec.ExecContext(
		ctx,
		`UPDATE loop_generation_outputs
		 SET status = ?,
		     output_ref = CASE WHEN ? = '' THEN output_ref ELSE ? END,
		     execution_id = ?
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
		   AND execution_id = ? AND epoch = ?`,
		status, trimmedRef, trimmedRef, current.ID,
		loopRunID, metadata.Generation, metadata.NodeID, metadata.ItemIndex, current.ID, metadata.Epoch,
	)
	if err != nil {
		return false, fmt.Errorf(
			"store: update loop run %q node output for execution %q: %w", loopRunID, current.ID, err,
		)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: inspect loop node terminal write: %w", err)
	}
	if affected > 0 {
		return true, nil
	}
	return inspectRejectedLoopNodeOutputWrite(ctx, exec, current, loopRunID, metadata)
}

func inspectRejectedLoopNodeOutputWrite(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	loopRunID string,
	metadata loopNodeExecutionMetadata,
) (bool, error) {
	var currentEpoch int64
	var currentExecutionID sql.NullString
	err := exec.QueryRowContext(
		ctx,
		`SELECT epoch, execution_id
		 FROM loop_generation_outputs
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`,
		loopRunID, metadata.Generation, metadata.NodeID, metadata.ItemIndex,
	).Scan(&currentEpoch, &currentExecutionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf(
				"%w: output %s/%d is missing for execution %q",
				looppkg.ErrValidation, metadata.NodeID, metadata.ItemIndex, current.ID,
			)
		}
		return false, fmt.Errorf("store: inspect current loop node output: %w", err)
	}
	if currentEpoch != metadata.Epoch || currentExecutionID.String != current.ID {
		return false, nil
	}
	return false, fmt.Errorf(
		"%w: output %s/%d rejected execution %q at epoch %d",
		looppkg.ErrStaleGenerationOutput, metadata.NodeID, metadata.ItemIndex, current.ID, metadata.Epoch,
	)
}

func loopNodeMetadataFromExecution(current *execution.Execution) (loopNodeExecutionMetadata, bool, error) {
	if current != nil && current.Generation != nil && current.NodeID != nil && current.ItemIndex != nil {
		nodeID := strings.TrimSpace(*current.NodeID)
		if *current.Generation > 0 && nodeID != "" && *current.ItemIndex >= 0 &&
			current.Attempt >= 1 && current.CellEpoch >= 0 {
			return loopNodeExecutionMetadata{
				Generation: int(*current.Generation),
				NodeID:     nodeID,
				ItemIndex:  int(*current.ItemIndex),
				Attempt:    int(current.Attempt),
				Epoch:      current.CellEpoch,
			}, true, nil
		}
	}
	if current == nil || len(current.Metadata) == 0 {
		return loopNodeExecutionMetadata{}, false, nil
	}
	var metadata loopNodeExecutionMetadata
	if err := json.Unmarshal(current.Metadata, &metadata); err != nil {
		return loopNodeExecutionMetadata{}, false, fmt.Errorf("store: decode loop node execution metadata: %w", err)
	}
	metadata.NodeID = strings.TrimSpace(metadata.NodeID)
	if metadata.Generation <= 0 || metadata.NodeID == "" || metadata.ItemIndex < 0 ||
		metadata.Attempt < 1 || metadata.Epoch < 0 {
		return loopNodeExecutionMetadata{}, false, nil
	}
	return metadata, true, nil
}

func loopFailureOutputRef(failure execution.Failure) string {
	if outputRef, ok := looppkg.ActionFailureOutputRefFromMetadata(failure.Metadata); ok {
		return outputRef
	}
	type reasonEnvelope struct {
		ReasonCode string `json:"reason_code"`
		Code       string `json:"code"`
	}
	var envelope reasonEnvelope
	if len(failure.Metadata) == 0 || json.Unmarshal(failure.Metadata, &envelope) != nil {
		return ""
	}
	if strings.TrimSpace(envelope.ReasonCode) != "" {
		return strings.TrimSpace(envelope.ReasonCode)
	}
	return strings.TrimSpace(envelope.Code)
}
