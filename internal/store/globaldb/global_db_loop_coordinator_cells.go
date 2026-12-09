package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type coordinatorResultContextPayload struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	Name        string `json:"loop_name,omitempty"`
	ParentRunID string `json:"parent_loop_run_id,omitempty"`
	Generation  int    `json:"generation,omitzero"`
	Status      string `json:"status,omitempty"`
}

func coordinatorResultContext(
	run looppkg.Run,
	generation int,
	status looppkg.Status,
) (json.RawMessage, error) {
	data, err := json.Marshal(coordinatorResultContextPayload{
		WorkspaceID: string(run.WorkspaceID),
		Name:        strings.TrimSpace(run.LoopName),
		ParentRunID: string(run.ParentLoopRunID),
		Generation:  generation,
		Status:      string(status),
	})
	if err != nil {
		return nil, fmt.Errorf("store: marshal coordinator context: %w", err)
	}
	return data, nil
}

func updateCoordinatorResultContext(
	result *looppkg.CoordinatorCompletionResult,
	generation int,
	status looppkg.Status,
) error {
	var payload coordinatorResultContextPayload
	if len(result.Context) > 0 {
		if err := json.Unmarshal(result.Context, &payload); err != nil {
			return fmt.Errorf("store: decode coordinator context: %w", err)
		}
	}
	if generation > 0 {
		payload.Generation = generation
	}
	if strings.TrimSpace(string(status)) != "" {
		payload.Status = string(status)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("store: marshal coordinator context: %w", err)
	}
	result.Context = data
	return nil
}

func validateCoordinatorSnapshotLoopIdentity(
	plan *looppkg.CoordinatorCompletionPlan,
	loopRunID string,
) error {
	want := strings.TrimSpace(loopRunID)
	if want == "" {
		return fmt.Errorf("%w: claimed coordinator loop_run_id is required", execution.ErrValidation)
	}
	for _, candidate := range []struct {
		name     string
		snapshot *looppkg.GenerationSnapshot
	}{
		{name: "snapshot", snapshot: &plan.Snapshot},
		{name: "post-reserve snapshot", snapshot: plan.PostReserveSnapshot},
	} {
		if candidate.snapshot == nil {
			continue
		}
		got := strings.TrimSpace(candidate.snapshot.LoopRunID)
		if got != "" && got != want {
			return fmt.Errorf(
				"%w: coordinator %s loop_run_id %q does not match claimed loop %q",
				execution.ErrValidation, candidate.name, got, want,
			)
		}
	}
	return nil
}

func normalizePostReserveSnapshot(
	postReserveSnapshot *looppkg.GenerationSnapshot,
	base looppkg.GenerationSnapshot,
	loopRunID string,
) *looppkg.GenerationSnapshot {
	if postReserveSnapshot == nil {
		return nil
	}
	snapshot := *postReserveSnapshot
	if strings.TrimSpace(snapshot.LoopRunID) == "" {
		snapshot.LoopRunID = strings.TrimSpace(loopRunID)
	}
	if snapshot.Generation <= 0 {
		snapshot.Generation = base.Generation
	}
	return &snapshot
}

func ensureCoordinatorPlanCellsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	plan *looppkg.CoordinatorCompletionPlan,
	loopRunID string,
	now time.Time,
) error {
	queries := sqlcgen.New(exec)
	formattedAt := store.FormatTimestamp(now.UTC())
	for i := range plan.NodeCells {
		spec := plan.NodeCells[i].Normalize()
		if err := queries.UpsertLoopCellState(ctx, sqlcgen.UpsertLoopCellStateParams{
			LoopRunID:    loopRunID,
			Generation:   int64(spec.Generation),
			NodeID:       string(spec.NodeID),
			ItemIndex:    int64(spec.ItemIndex),
			Label:        spec.Label,
			MetadataJson: nullableExecRawJSON(normalizeExecJSON(spec.Metadata)),
			UpdatedAt:    formattedAt,
		}); err != nil {
			return fmt.Errorf("store: upsert loop cell state %s/%d: %w", spec.NodeID, spec.ItemIndex, err)
		}
	}
	quarantinedContinuations, err := quarantinedLoopContinuationOutputs(plan.PostReserveSnapshot)
	if err != nil {
		return err
	}
	return ensureQuarantinedLoopContinuationCellsWithExecutor(
		ctx, queries, plan.Snapshot, plan.PostReserveSnapshot, quarantinedContinuations, loopRunID, formattedAt,
	)
}

func ensureQuarantinedLoopContinuationCellsWithExecutor(
	ctx context.Context,
	queries *sqlcgen.Queries,
	currentSnapshot looppkg.GenerationSnapshot,
	continuationSnapshot *looppkg.GenerationSnapshot,
	outputs []looppkg.GenerationOutput,
	loopRunID string,
	formattedAt string,
) error {
	if continuationSnapshot == nil || len(outputs) == 0 {
		return nil
	}
	if continuationSnapshot.Generation <= currentSnapshot.Generation {
		return fmt.Errorf("%w: quarantined Loop continuation generation is invalid", execution.ErrValidation)
	}
	for i := range outputs {
		output := &outputs[i]
		existing, err := queries.GetLoopCellState(ctx, sqlcgen.GetLoopCellStateParams{
			LoopRunID:  loopRunID,
			Generation: int64(currentSnapshot.Generation),
			NodeID:     output.NodeID,
			ItemIndex:  int64(output.ItemIndex),
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("store: read quarantined source cell %s/%d: %w", output.NodeID, output.ItemIndex, err)
		}
		metadata, err := quarantinedLoopContinuationMetadata(
			json.RawMessage(existing.MetadataJson.String),
			looppkg.RunID(loopRunID),
			continuationSnapshot.Generation,
			output,
		)
		if err != nil {
			return err
		}
		if err := queries.UpsertLoopCellState(ctx, sqlcgen.UpsertLoopCellStateParams{
			LoopRunID:    loopRunID,
			Generation:   int64(continuationSnapshot.Generation),
			NodeID:       output.NodeID,
			ItemIndex:    int64(output.ItemIndex),
			Label:        existing.Label,
			MetadataJson: nullableExecRawJSON(metadata),
			UpdatedAt:    formattedAt,
		}); err != nil {
			return fmt.Errorf("store: copy quarantined cell %s/%d: %w", output.NodeID, output.ItemIndex, err)
		}
	}
	return nil
}

func quarantinedLoopContinuationOutputs(
	snapshot *looppkg.GenerationSnapshot,
) ([]looppkg.GenerationOutput, error) {
	if snapshot == nil {
		return nil, nil
	}
	payload, err := looppkg.GenerationSnapshotPayloadFrom(snapshot.Payload)
	if err != nil {
		return nil, nil
	}
	outputs := make([]looppkg.GenerationOutput, 0)
	for i := range payload.Outputs {
		if payload.Outputs[i].Status == string(looppkg.AttemptQuarantined) {
			outputs = append(outputs, payload.Outputs[i])
		}
	}
	return outputs, nil
}

func quarantinedLoopContinuationMetadata(
	raw json.RawMessage,
	runID looppkg.RunID,
	generation int,
	output *looppkg.GenerationOutput,
) (json.RawMessage, error) {
	payload := make(map[string]any)
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("store: decode quarantined cell metadata: %w", err)
		}
	}
	payload["loop_run_id"] = string(runID)
	payload[loopRunEventPayloadKeyGeneration] = generation
	payload[loopRunEventPayloadKeyNodeID] = output.NodeID
	payload[loopRunEventPayloadKeyItemIndex] = output.ItemIndex
	payload["index"] = output.ItemIndex
	payload["attempt"] = output.Attempt
	payload["epoch"] = output.Epoch
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("store: encode quarantined continuation cell metadata: %w", err)
	}
	return encoded, nil
}

func reserveCoordinatorPlanExecutionsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	plan *looppkg.CoordinatorCompletionPlan,
	current *execution.Execution,
	origin actor.Origin,
	queuedAt time.Time,
) ([]execution.Execution, error) {
	specs := make([]looppkg.CoordinatorEnqueueSpec, 0, len(plan.NodeExecutions)+1)
	specs = append(specs, plan.NodeExecutions...)
	if plan.NextCoordinator != nil {
		next := plan.NextCoordinator.Normalize()
		next.Kind = execution.KindCoordinator
		if next.LoopRunID == "" {
			next.LoopRunID = current.LoopRunID
		}
		specs = append(specs, next)
	}
	enqueued := make([]execution.Execution, 0, len(specs))
	for i := range specs {
		res, err := coordinatorPlanExecutionReservation(&specs[i], current, origin, queuedAt)
		if err != nil {
			return nil, err
		}
		existing, exists, err := findCoordinatorPlanExecution(ctx, exec, &res)
		if err != nil {
			return nil, err
		}
		if exists {
			if existing.Status == execution.StatusQueued && existing.Kind.IsAction() &&
				existing.CellEpoch < res.CellEpoch {
				updated, syncErr := syncCoordinatorQueuedExecutionEpoch(
					ctx, exec, &existing, res.CellEpoch, res.Metadata,
				)
				if syncErr != nil {
					return nil, syncErr
				}
				enqueued = append(enqueued, updated)
			}
			continue
		}
		reserved, created, err := reserveLoopExecutionWithExecutor(ctx, exec, &res)
		if err != nil {
			return nil, err
		}
		if !reserved.Existing {
			enqueued = append(enqueued, created)
		}
	}
	return enqueued, nil
}

func coordinatorPlanExecutionReservation(
	spec *looppkg.CoordinatorEnqueueSpec,
	current *execution.Execution,
	origin actor.Origin,
	queuedAt time.Time,
) (execution.Reservation, error) {
	normalized := spec.Normalize()
	execID := normalized.ExecutionID
	if execID == "" {
		generated, err := store.NewID(loopExecutionIDPrefix)
		if err != nil {
			return execution.Reservation{}, fmt.Errorf("store: generate coordinator plan execution id: %w", err)
		}
		execID = generated
	}
	loopRunID := normalized.LoopRunID
	if loopRunID == "" {
		loopRunID = current.LoopRunID
	}
	var genPtr, itemPtr *int64
	if normalized.Generation != nil {
		genPtr = new(int64(*normalized.Generation))
	}
	if normalized.ItemIndex != nil {
		itemPtr = new(int64(*normalized.ItemIndex))
	}
	attempt := int64(normalized.Attempt)
	if attempt <= 0 {
		attempt = 1
	}
	return execution.Reservation{
		Key: execution.Key{
			ReadScope:   actor.ReadScope{ProfileID: current.ProfileID},
			WorkspaceID: current.WorkspaceID,
			RunID:       loopRunID,
			ExecutionID: execID,
		},
		Kind:               normalized.Kind,
		Generation:         genPtr,
		NodeID:             normalized.NodeID,
		ItemIndex:          itemPtr,
		Attempt:            attempt,
		CellEpoch:          normalized.CellEpoch,
		GoalControlEpoch:   normalized.GoalControlEpoch,
		MaxAttempts:        10,
		Priority:           current.Priority,
		Origin:             origin,
		IdempotencyKey:     normalized.IdempotencyKey,
		DesignationGroupID: normalized.DesignationGroupID,
		Metadata:           jsontext.Value(normalizeExecJSON(normalized.Metadata)),
		QueuedAt:           queuedAt,
	}, nil
}

func findCoordinatorPlanExecution(
	ctx context.Context,
	exec globalSQLExecutor,
	res *execution.Reservation,
) (execution.Execution, bool, error) {
	if strings.TrimSpace(res.ExecutionID) == "" {
		return execution.Execution{}, false, nil
	}
	existing, err := getLoopExecutionByIDWithExecutor(ctx, exec, res.ExecutionID)
	if errors.Is(err, execution.ErrNotFound) {
		return execution.Execution{}, false, nil
	}
	if err != nil {
		return execution.Execution{}, false, err
	}
	if existing.Kind != res.Kind ||
		existing.LoopRunID != res.RunID ||
		existing.IdempotencyKey != res.IdempotencyKey {
		return execution.Execution{}, false, fmt.Errorf(
			"%w: coordinator plan execution %q conflicts with existing identity",
			execution.ErrValidation,
			res.ExecutionID,
		)
	}
	return existing, true, nil
}

func syncCoordinatorQueuedExecutionEpoch(
	ctx context.Context,
	exec globalSQLExecutor,
	existing *execution.Execution,
	nextEpoch int64,
	metadata jsontext.Value,
) (execution.Execution, error) {
	rawMeta := string(metadata)
	if strings.TrimSpace(rawMeta) == "" {
		var err error
		rawMeta, err = patchExecutionMetadataEpoch(string(existing.Metadata), nextEpoch)
		if err != nil {
			return execution.Execution{}, err
		}
	}
	if _, err := exec.ExecContext(ctx, `UPDATE loop_executions
		SET cell_epoch = ?,
		    metadata_json = CASE WHEN ? = '' THEN metadata_json ELSE ? END
		WHERE id = ? AND status = 'queued'`,
		nextEpoch, rawMeta, rawMeta, existing.ID); err != nil {
		return execution.Execution{}, fmt.Errorf(
			"store: sync coordinator queued execution %q epoch: %w", existing.ID, err,
		)
	}
	updated := *existing
	updated.CellEpoch = nextEpoch
	if strings.TrimSpace(rawMeta) != "" {
		updated.Metadata = json.RawMessage(rawMeta)
	}
	return updated, nil
}

func applyCoordinatorRunStopsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	specs []looppkg.CoordinatorStopSpec,
	now time.Time,
) error {
	stoppedAny := false
	for _, spec := range specs {
		normalized := spec.Normalize()
		child, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(normalized.LoopRunID))
		if err != nil {
			return err
		}
		if child.Status.Terminal() {
			continue
		}
		if err := updateLoopBoundaryStatusWithEffects(
			ctx, exec, child, looppkg.StatusFailed, looppkg.TransitionCauseContract,
			now, child.Generation, nil, nil, nil,
		); err != nil {
			return err
		}
		stoppedAny = true
	}
	if stoppedAny {
		return sweepOrphanedLoopOutputBlobsWithExecutor(ctx, exec)
	}
	return nil
}

func validateCoordinatorParentClosesWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	parentRunID looppkg.RunID,
	plan *looppkg.CoordinatorCompletionPlan,
) error {
	if len(plan.ParentCloses) == 0 {
		return nil
	}
	if plan.Terminal == nil {
		return fmt.Errorf("%w: parent-close actions require a terminal parent", execution.ErrValidation)
	}
	for _, raw := range plan.ParentCloses {
		spec := raw.Normalize()
		child, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(spec.ChildLoopRunID))
		if err != nil {
			return err
		}
		if child.ParentLoopRunID != parentRunID || spec.ParentLoopRunID != string(parentRunID) {
			return fmt.Errorf(
				"%w: child Loop run %q is not owned by parent %q",
				looppkg.ErrTransitionConflict, child.ID, parentRunID,
			)
		}
		if spec.ParentStatus != strings.TrimSpace(plan.Terminal.Status) {
			return fmt.Errorf(
				"%w: parent-close status %q does not match terminal %q",
				execution.ErrValidation, spec.ParentStatus, plan.Terminal.Status,
			)
		}
	}
	return nil
}
