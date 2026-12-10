package globaldb

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func appendLoopNodeRunningEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	at time.Time,
) error {
	if current == nil || !current.IsLoopWorker() {
		return nil
	}
	loopRun, metadata, ok, err := loopRunAndNodeMetadataForExecution(ctx, exec, current)
	if err != nil || !ok {
		return err
	}
	payload := map[string]any{
		loopRunEventPayloadKeyNodeID:      metadata.NodeID,
		loopRunEventPayloadKeyGeneration:  metadata.Generation,
		loopRunEventPayloadKeyItemIndex:   metadata.ItemIndex,
		loopRunEventPayloadKeyExecutionID: current.ID,
		loopRunEventPayloadKeyStatus:      loopRunNodeOutputRunning,
	}
	return appendLoopRunEventWithExecutor(
		ctx, exec, loopRun.ID, loopRun.WorkspaceID, loopRunEventNodeRunning, payload, at,
	)
}

func appendLoopNodeTerminalEventsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	outcome string,
	outputRef string,
	tokensUsed int64,
	at time.Time,
) error {
	if current == nil || !current.IsLoopWorker() {
		return nil
	}
	loopRun, metadata, ok, err := loopRunAndNodeMetadataForExecution(ctx, exec, current)
	if err != nil || !ok {
		return err
	}
	kind := loopRunEventNodeSucceeded
	status := loopNodeOutputSucceeded
	runStatus := string(execution.StatusCompleted)
	if outcome == loopNodeOutcomeFailure {
		kind = loopRunEventNodeFailed
		status = loopNodeOutputFailed
		runStatus = string(execution.StatusFailed)
	}
	if err := appendLoopRunEventWithExecutor(ctx, exec, loopRun.ID, loopRun.WorkspaceID, kind, map[string]any{
		loopRunEventPayloadKeyNodeID:      metadata.NodeID,
		loopRunEventPayloadKeyGeneration:  metadata.Generation,
		loopRunEventPayloadKeyItemIndex:   metadata.ItemIndex,
		loopRunEventPayloadKeyExecutionID: current.ID,
		loopRunEventPayloadKeyStatus:      status,
		loopRunEventPayloadKeyRunStatus:   runStatus,
		"output_ref":                      strings.TrimSpace(outputRef),
	}, at); err != nil {
		return err
	}
	return appendLoopTokenTickEventWithExecutor(
		ctx, exec, loopRun.ID, loopRun.WorkspaceID, current.ID, tokensUsed, true, at,
	)
}

func loopRunAndNodeMetadataForExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
) (looppkg.Run, loopNodeExecutionMetadata, bool, error) {
	metadata, ok, err := loopNodeMetadataFromExecution(current)
	if err != nil || !ok {
		return looppkg.Run{}, loopNodeExecutionMetadata{}, false, err
	}
	loopRun, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(strings.TrimSpace(current.LoopRunID)))
	if err != nil {
		return looppkg.Run{}, loopNodeExecutionMetadata{}, false, err
	}
	return loopRun, metadata, true, nil
}

func appendLoopTokenTickEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	ws looppkg.WorkspaceID,
	executionID string,
	tokensUsed int64,
	terminal bool,
	at time.Time,
) error {
	if !terminal {
		ok, err := shouldPersistLoopTokenTick(ctx, exec, runID, tokensUsed, at)
		if err != nil || !ok {
			return err
		}
	}
	return appendLoopRunEventWithExecutor(ctx, exec, runID, ws, loopRunEventTokenTick, map[string]any{
		loopRunEventPayloadKeyExecutionID: strings.TrimSpace(executionID),
		columnTokensUsed:                  tokensUsed,
		loopRunEventPayloadKeyTerminal:    terminal,
	}, at)
}

func shouldPersistLoopTokenTick(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	tokensUsed int64,
	at time.Time,
) (bool, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := sqlcgen.New(exec).GetLastLoopTokenTick(ctx, sqlcgen.GetLastLoopTokenTickParams{
		LoopRunID: string(runID),
		Kind:      loopRunEventTokenTick,
	})
	if errorsIsNoRows(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: load last loop token tick: %w", err)
	}
	var last map[string]json.RawMessage
	if err := json.Unmarshal([]byte(row.PayloadJson), &last); err != nil {
		return false, fmt.Errorf("store: decode last loop token tick: %w", err)
	}
	var lastTokensUsed int64
	if err := json.Unmarshal(last[columnTokensUsed], &lastTokensUsed); err != nil {
		return false, fmt.Errorf("store: decode last loop token tick tokens_used: %w", err)
	}
	if at.Sub(row.At.UTC()) < loopTokenTickMinInterval {
		return false, nil
	}
	delta := tokensUsed - lastTokensUsed
	if delta < 0 {
		delta = -delta
	}
	return delta >= loopTokenTickMinDelta, nil
}
