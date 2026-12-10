package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/goal"
)

type runAgentBindingMetadata struct {
	NodeKind      string `json:"node_kind"`
	SessionHandle string `json:"session_handle"`
	Epoch         int64  `json:"epoch"`
}

func closeTerminalRunAgentBinding(
	ctx context.Context,
	exec globalSQLExecutor,
	current *execution.Execution,
	terminalAt time.Time,
) error {
	if current == nil || !current.IsLoopWorker() || len(current.Metadata) == 0 {
		return nil
	}
	var metadata runAgentBindingMetadata
	if err := json.Unmarshal(current.Metadata, &metadata); err != nil {
		return fmt.Errorf("store: decode terminal run-agent metadata: %w", err)
	}
	if dsl.ActionKind(strings.TrimSpace(metadata.NodeKind)) != dsl.ActionRunAgent {
		return nil
	}
	metadata.SessionHandle = strings.TrimSpace(metadata.SessionHandle)
	if metadata.SessionHandle == "" || metadata.Epoch < 0 || metadata.Epoch == math.MaxInt64 {
		return fmt.Errorf("%w: terminal run-agent binding identity is invalid", looppkg.ErrValidation)
	}
	key := goal.BindingKey{
		WorkspaceID: looppkg.WorkspaceID(strings.TrimSpace(current.WorkspaceID)),
		LoopRunID:   looppkg.RunID(strings.TrimSpace(current.LoopRunID)),
		Handle:      metadata.SessionHandle,
	}
	if err := key.Validate(); err != nil {
		return err
	}
	binding, found, err := findSessionBindingAttemptWithExecutor(ctx, exec, key, metadata.Epoch+1)
	if err != nil || !found {
		return err
	}
	if binding.Ownership != goal.BindingOwnershipRunOwned || binding.State == goal.BindingStateFailed {
		return nil
	}
	if binding.State == goal.BindingStateCreating {
		_, err := failStaleBindingCreationWithCleanup(ctx, exec, binding, terminalAt)
		return err
	}
	return closeGoalBindingWithCleanup(
		ctx,
		exec,
		key,
		binding.BindingEpoch,
		binding.SessionID,
		looppkg.SessionCleanupCauseTerminal,
		terminalAt,
	)
}

type runAgentSnapshotSettlement struct {
	Payload    looppkg.GenerationSnapshotPayload
	Generation int
	TerminalAt time.Time
}

func closeSettledRunAgentBindings(
	ctx context.Context,
	exec globalSQLExecutor,
	settlement *runAgentSnapshotSettlement,
) error {
	for i := range settlement.Payload.Attempts {
		attempt := &settlement.Payload.Attempts[i]
		if attempt.Disposition == looppkg.AttemptRetried || attempt.Disposition == looppkg.AttemptResumed {
			continue
		}
		executionID := settledAttemptExecutionID(settlement.Payload.Outputs, attempt, settlement.Generation)
		if executionID == "" {
			continue
		}
		current, err := getLoopExecutionByIDWithExecutor(ctx, exec, executionID)
		if err != nil {
			return err
		}
		if err := closeTerminalRunAgentBinding(ctx, exec, &current, settlement.TerminalAt); err != nil {
			return err
		}
	}
	return nil
}

func settledAttemptExecutionID(
	outputs []looppkg.GenerationOutput,
	attempt *looppkg.NodeAttempt,
	snapshotGeneration int,
) string {
	for i := range outputs {
		output := &outputs[i]
		outputGeneration := output.Generation
		if outputGeneration == 0 {
			outputGeneration = snapshotGeneration
		}
		if outputGeneration == attempt.Generation && output.NodeID == string(attempt.NodeID) &&
			output.ItemIndex == attempt.ItemIndex && output.Attempt == attempt.Attempt {
			return strings.TrimSpace(output.ExecutionID)
		}
	}
	return ""
}

func closeCanceledRunAgentLaneBinding(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.CancellationMutation,
	generation int,
) error {
	if mutation.ItemIndex == nil {
		return fmt.Errorf("%w: run-agent lane cancellation requires item_index", looppkg.ErrValidation)
	}
	var executionID sql.NullString
	err := exec.QueryRowContext(
		ctx,
		`SELECT execution_id FROM loop_generation_outputs
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?`,
		mutation.RunID,
		generation,
		mutation.NodeID,
		*mutation.ItemIndex,
	).Scan(&executionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: load canceled run-agent lane execution: %w", err)
	}
	if !executionID.Valid || strings.TrimSpace(executionID.String) == "" {
		return nil
	}
	current, err := getLoopExecutionByIDWithExecutor(ctx, exec, executionID.String)
	if err != nil {
		return err
	}
	return closeTerminalRunAgentBinding(ctx, exec, &current, mutation.RequestedAt)
}
