package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
)

const loopExecutionActivationTimeout = 30 * time.Second

type loopExecutionActivationStore interface {
	GetExecution(ctx context.Context, id string) (execution.Execution, error)
	ListExecutionsByStatus(ctx context.Context, statuses []execution.Status) ([]execution.Execution, error)
}

type loopExecutionActivationDispatcher struct {
	store       loopExecutionActivationStore
	loopActions loopExecutionEnqueuedObserver
	logger      *slog.Logger
}

var _ loopExecutionEnqueuedObserver = (*loopExecutionActivationDispatcher)(nil)

func newLoopExecutionActivationDispatcher(
	store loopExecutionActivationStore,
	loopActions loopExecutionEnqueuedObserver,
	logger *slog.Logger,
) (*loopExecutionActivationDispatcher, error) {
	if store == nil {
		return nil, errors.New("daemon: loop execution activation store is required")
	}
	if loopActions == nil {
		return nil, errors.New("daemon: loop execution activation target is required")
	}
	return &loopExecutionActivationDispatcher{
		store:       store,
		loopActions: loopActions,
		logger:      logger,
	}, nil
}

func loopExecutionActivationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), loopExecutionActivationTimeout)
}

func (d *loopExecutionActivationDispatcher) OnLoopExecutionEnqueued(
	ctx context.Context,
	payload hooks.LoopExecutionEnqueuedPayload,
) error {
	if d == nil || ctx == nil {
		return nil
	}
	key, err := (execution.Key{
		ReadScope:   actor.ReadScope{ProfileID: payload.ProfileID},
		WorkspaceID: payload.WorkspaceID,
		RunID:       payload.LoopRunID,
		ExecutionID: payload.ExecutionID,
	}).Normalize()
	if err != nil {
		return err
	}
	actCtx, cancel := loopExecutionActivationContext(ctx)
	defer cancel()
	exec, err := d.store.GetExecution(actCtx, key.ExecutionID)
	if err != nil {
		return err
	}
	committed, err := loopExecutionEnqueuedPayload(&exec)
	if err != nil {
		return err
	}
	if committed.ProfileID != key.ReadScope.ProfileID || committed.WorkspaceID != key.WorkspaceID ||
		committed.LoopRunID != key.RunID || committed.Kind != payload.Kind {
		return fmt.Errorf("%w: activation does not match the committed execution owner", execution.ErrConflict)
	}
	if committed.Kind == string(execution.KindCoordinator) {
		return nil
	}
	if d.loopActions == nil {
		return errors.New("daemon: Loop execution activation target is unavailable")
	}
	return d.loopActions.OnLoopExecutionEnqueued(actCtx, payload)
}

func (d *loopExecutionActivationDispatcher) ActivateExecution(
	ctx context.Context,
	exec *execution.Execution,
) {
	if d == nil || exec == nil {
		return
	}
	payload, err := loopExecutionEnqueuedPayload(exec)
	if err != nil {
		d.logError("daemon: build execution activation payload", err, exec.ID, exec.LoopRunID)
		return
	}
	if err := d.OnLoopExecutionEnqueued(ctx, payload); err != nil {
		d.logError("daemon: activate committed Loop execution", err, exec.ID, exec.LoopRunID)
	}
}

func (d *loopExecutionActivationDispatcher) Recover(ctx context.Context) {
	if d == nil || d.store == nil || ctx == nil {
		return
	}
	actCtx, cancel := loopExecutionActivationContext(ctx)
	defer cancel()
	executions, err := d.store.ListExecutionsByStatus(actCtx, []execution.Status{execution.StatusQueued})
	if err != nil {
		d.logError("daemon: list queued Loop executions for activation", err, "", "")
		return
	}
	for idx := range executions {
		exec := &executions[idx]
		if !exec.IsLoopWorker() {
			continue
		}
		d.ActivateExecution(actCtx, exec)
	}
}

func (d *loopExecutionActivationDispatcher) RecoverNode(ctx context.Context, runID, nodeID string) {
	if d == nil || d.store == nil || ctx == nil {
		return
	}
	targetRunID := strings.TrimSpace(runID)
	targetNodeID := strings.TrimSpace(nodeID)
	if targetRunID == "" || targetNodeID == "" {
		return
	}
	actCtx, cancel := loopExecutionActivationContext(ctx)
	defer cancel()
	executions, err := d.store.ListExecutionsByStatus(actCtx, []execution.Status{execution.StatusQueued})
	if err != nil {
		d.logError("daemon: list queued Loop executions for node resume", err, "", targetRunID)
		return
	}
	for idx := range executions {
		exec := &executions[idx]
		if !exec.IsLoopWorker() || strings.TrimSpace(exec.LoopRunID) != targetRunID {
			continue
		}
		if executionNodeID(exec) != targetNodeID {
			continue
		}
		d.ActivateExecution(actCtx, exec)
	}
}

func executionNodeID(exec *execution.Execution) string {
	if exec == nil {
		return ""
	}
	if exec.NodeID != nil && strings.TrimSpace(*exec.NodeID) != "" {
		return strings.TrimSpace(*exec.NodeID)
	}
	if len(exec.Metadata) == 0 {
		return ""
	}
	var metadata struct {
		NodeID string `json:"node_id"`
	}
	if err := json.Unmarshal(exec.Metadata, &metadata); err != nil {
		return ""
	}
	return strings.TrimSpace(metadata.NodeID)
}

func (d *loopExecutionActivationDispatcher) logError(
	msg string,
	err error,
	executionID string,
	loopRunID string,
) {
	if d == nil || d.logger == nil {
		return
	}
	d.logger.Error(
		msg,
		"error", err,
		daemonExecutionIDKey, strings.TrimSpace(executionID),
		daemonLoopRunIDKey, strings.TrimSpace(loopRunID),
	)
}

func loopExecutionEnqueuedPayload(exec *execution.Execution) (hooks.LoopExecutionEnqueuedPayload, error) {
	if exec == nil {
		return hooks.LoopExecutionEnqueuedPayload{}, fmt.Errorf("%w: execution is required", execution.ErrValidation)
	}
	key, err := exec.Key().Normalize()
	if err != nil {
		return hooks.LoopExecutionEnqueuedPayload{}, err
	}
	var metadata struct {
		LoopName         string `json:"loop_name"`
		NodeID           string `json:"node_id"`
		AgentName        string `json:"agent_name"`
		GoalSegmentEpoch *int64 `json:"goal_segment_epoch"`
	}
	if len(exec.Metadata) != 0 {
		if err := json.Unmarshal(exec.Metadata, &metadata); err != nil {
			return hooks.LoopExecutionEnqueuedPayload{}, fmt.Errorf(
				"%w: invalid execution activation metadata",
				execution.ErrValidation,
			)
		}
	}
	kind := exec.Kind.Normalize()
	if kind == execution.KindWorker && (exec.GoalControlEpoch != nil || metadata.GoalSegmentEpoch != nil) {
		kind = execution.KindGoalSegment
	}
	if !kind.Valid() {
		return hooks.LoopExecutionEnqueuedPayload{}, fmt.Errorf("%w: invalid activation kind", execution.ErrValidation)
	}
	nodeID := strings.TrimSpace(metadata.NodeID)
	if exec.NodeID != nil && strings.TrimSpace(*exec.NodeID) != "" {
		nodeID = strings.TrimSpace(*exec.NodeID)
	}
	loopName := strings.TrimSpace(exec.LoopName)
	if loopName == "" {
		loopName = strings.TrimSpace(metadata.LoopName)
	}
	agentName := strings.TrimSpace(exec.AgentName)
	if agentName == "" {
		agentName = strings.TrimSpace(metadata.AgentName)
	}
	return hooks.LoopExecutionEnqueuedPayload{
		PayloadBase: hooks.PayloadBase{
			Event: hooks.HookLoopExecutionEnqueued,
		},
		LoopExecutionClaimContext: hooks.LoopExecutionClaimContext{
			ProfileID:   key.ReadScope.ProfileID,
			WorkspaceID: key.WorkspaceID,
			ExecutionID: key.ExecutionID,
			LoopRunID:   key.RunID,
			LoopName:    loopName,
			NodeID:      nodeID,
			Kind:        string(kind),
			Attempt:     exec.Attempt,
			AgentName:   agentName,
			OriginKind:  string(exec.Origin.Kind),
			OriginRef:   exec.Origin.Ref,
		},
		QueuedAt:       exec.QueuedAt,
		IdempotencyKey: exec.IdempotencyKey,
	}, nil
}
