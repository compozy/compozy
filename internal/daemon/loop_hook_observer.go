package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

type loopHookCoordinatorStore interface {
	AdvanceLoopRunProgress(ctx context.Context, loopRunID string, at time.Time) error
	EnqueueLoopCoordinatorWake(
		ctx context.Context,
		loopRunID string,
		idempotencyKey string,
		origin actorpkg.Origin,
		now time.Time,
	) (execution.Execution, bool, error)
	PromoteOldestQueuedLoopRun(
		ctx context.Context,
		workspaceID string,
		profileID string,
		loopName string,
		origin actorpkg.Origin,
		now time.Time,
	) (execution.Execution, bool, error)
	LookupLoopGenerationOutputStatus(
		ctx context.Context,
		workspaceID string,
		loopRunID string,
		executionID string,
	) (string, bool, error)
	ListGenerationOutputs(
		ctx context.Context,
		workspaceID looppkg.WorkspaceID,
		runID looppkg.RunID,
		generation int,
	) ([]looppkg.GenerationOutput, error)
	GetExecution(ctx context.Context, id string) (execution.Execution, error)
}

type loopNodeTerminalDispatcher interface {
	DispatchLoopNodeTerminal(
		context.Context,
		hookspkg.LoopNodeTerminalPayload,
	) (hookspkg.LoopNodeTerminalPayload, error)
}

type loopCoordinatorBackstopRunner interface {
	RunLoopCoordinatorBackstop(context.Context, time.Time, actorpkg.Context) (int, error)
}

type loopNativeHookObserver struct {
	store      loopHookCoordinatorStore
	dispatcher loopNodeTerminalDispatcher
	backstop   loopCoordinatorBackstopRunner
	actor      actorpkg.Context
	now        func() time.Time
}

var _ loopStartedObserver = (*loopNativeHookObserver)(nil)
var _ loopTerminalObserver = (*loopNativeHookObserver)(nil)

func newLoopNativeHookObserver(
	store loopHookCoordinatorStore,
	dispatcher loopNodeTerminalDispatcher,
	backstop loopCoordinatorBackstopRunner,
	now func() time.Time,
) (*loopNativeHookObserver, error) {
	if store == nil {
		return nil, fmt.Errorf("daemon: loop native hook observer requires coordinator store")
	}
	if dispatcher == nil {
		return nil, fmt.Errorf("daemon: loop native hook observer requires loop dispatcher")
	}
	if backstop == nil {
		return nil, fmt.Errorf("daemon: loop native hook observer requires coordinator backstop")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	actor, err := actorpkg.DeriveDaemonContext("loop-hook-observer", "loop.hooks")
	if err != nil {
		return nil, fmt.Errorf("daemon: derive loop hook actor: %w", err)
	}
	return &loopNativeHookObserver{
		store:      store,
		dispatcher: dispatcher,
		backstop:   backstop,
		actor:      actor,
		now:        now,
	}, nil
}

func (o *loopNativeHookObserver) OnLoopStarted(
	ctx context.Context,
	payload hookspkg.LoopStartedPayload,
) error {
	if looppkg.Status(strings.TrimSpace(payload.Status)) != looppkg.StatusRunning {
		return nil
	}
	return o.startLoopCoordinatorBackstop(ctx)
}

func (o *loopNativeHookObserver) observeExecutionCellTerminal(
	ctx context.Context,
	executionID string,
	node *hookspkg.LoopNodeTerminalPayload,
) error {
	if o == nil || node == nil {
		return nil
	}
	loopRunID := strings.TrimSpace(node.LoopRunID)
	if loopRunID == "" {
		return nil
	}
	var errs []error
	if err := o.store.AdvanceLoopRunProgress(ctx, loopRunID, node.Timestamp); err != nil {
		errs = append(errs, err)
	}
	suppress, suppressErr := o.suppressIntermediateGoalTerminal(
		ctx,
		node.WorkspaceID,
		loopRunID,
		executionID,
	)
	if suppressErr != nil {
		errs = append(errs, suppressErr)
	}
	if err := o.enqueueNodeTerminalWake(ctx, loopRunID, executionID); err != nil {
		errs = append(errs, err)
	}
	if !suppress && suppressErr == nil {
		if _, err := o.dispatcher.DispatchLoopNodeTerminal(ctx, *node); err != nil {
			errs = append(errs, fmt.Errorf("dispatch loop.node.terminal: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (o *loopNativeHookObserver) suppressIntermediateGoalTerminal(
	ctx context.Context,
	workspaceID string,
	loopRunID string,
	executionID string,
) (bool, error) {
	status, found, err := o.store.LookupLoopGenerationOutputStatus(
		ctx,
		strings.TrimSpace(workspaceID),
		loopRunID,
		strings.TrimSpace(executionID),
	)
	if err != nil {
		return true, fmt.Errorf("lookup loop generation output status: %w", err)
	}
	if !found {
		return false, nil
	}
	return status == looppkg.GenerationOutputStatusControlPending ||
		status == looppkg.GenerationOutputStatusAwaitingGoal, nil
}

func (o *loopNativeHookObserver) enqueueNodeTerminalWake(
	ctx context.Context,
	loopRunID string,
	executionID string,
) error {
	_, added, err := o.store.EnqueueLoopCoordinatorWake(
		ctx,
		strings.TrimSpace(loopRunID),
		loopNodeTerminalWakeKey(loopRunID, executionID),
		o.actor.Origin,
		o.now().UTC(),
	)
	if err := normalizeLoopWakeError(err); err != nil {
		return err
	}
	if added {
		return o.startLoopCoordinatorBackstop(ctx)
	}
	return nil
}

func (o *loopNativeHookObserver) OnLoopTerminal(
	ctx context.Context,
	payload hookspkg.LoopTerminalPayload,
) error {
	var errs []error
	if err := o.dispatchSettledGoalNodeTerminals(ctx, &payload); err != nil {
		errs = append(errs, err)
	}
	parentWakeAdded, err := o.enqueueParentAwaitWake(ctx, &payload)
	if err != nil {
		errs = append(errs, err)
	}
	queuedPromotionAdded, err := o.promoteQueuedLoop(ctx, &payload)
	if err != nil {
		errs = append(errs, err)
	}
	if parentWakeAdded || queuedPromotionAdded {
		if err := o.startLoopCoordinatorBackstop(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (o *loopNativeHookObserver) dispatchSettledGoalNodeTerminals(
	ctx context.Context,
	payload *hookspkg.LoopTerminalPayload,
) error {
	loopStatus := looppkg.Status(strings.TrimSpace(payload.Status))
	if loopStatus != looppkg.StatusBlocked && loopStatus != looppkg.StatusExhausted {
		return nil
	}
	if payload.Generation <= 0 {
		return fmt.Errorf("daemon: settled Goal node hook requires a positive generation")
	}
	outputs, err := o.store.ListGenerationOutputs(
		ctx,
		looppkg.WorkspaceID(payload.WorkspaceID),
		looppkg.RunID(payload.LoopRunID),
		payload.Generation,
	)
	if err != nil {
		return fmt.Errorf("daemon: list settled Goal outputs: %w", err)
	}
	var errs []error
	for idx := range outputs {
		output := &outputs[idx]
		if output.Status != hookAgentEventsFailedKey || strings.TrimSpace(output.ExecutionID) == "" {
			continue
		}
		if err := o.dispatchSettledGoalNodeTerminal(ctx, payload, output); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (o *loopNativeHookObserver) dispatchSettledGoalNodeTerminal(
	ctx context.Context,
	payload *hookspkg.LoopTerminalPayload,
	output *looppkg.GenerationOutput,
) error {
	exec, err := o.store.GetExecution(ctx, strings.TrimSpace(output.ExecutionID))
	if err != nil {
		return fmt.Errorf("daemon: load settled Goal execution %q: %w", output.ExecutionID, err)
	}
	result := exec.ResultValue()
	if exec.Status.Normalize() != execution.StatusCompleted || !isLoopActionControlEnvelope(result) {
		return nil
	}
	control, err := looppkg.DecodeActionControlResult(result)
	if err != nil {
		return fmt.Errorf("daemon: decode settled Goal execution %q: %w", exec.ID, err)
	}
	if control.Disposition != looppkg.ActionDispositionBlocked &&
		control.Disposition != looppkg.ActionDispositionExhausted {
		return nil
	}
	details, err := json.Marshal(control)
	if err != nil {
		return fmt.Errorf("daemon: marshal settled Goal control: %w", err)
	}
	nodePayload := hookspkg.LoopNodeTerminalPayload{
		PayloadBase: hookspkg.PayloadBase{
			Event:     hookspkg.HookLoopNodeTerminal,
			Timestamp: payload.Timestamp,
		},
		LoopContext: hookspkg.LoopContext{
			ProfileID:   strings.TrimSpace(exec.ProfileID),
			LoopRunID:   strings.TrimSpace(payload.LoopRunID),
			WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
			LoopName:    strings.TrimSpace(payload.LoopName),
			Generation:  output.Generation,
			ExecutionID: strings.TrimSpace(exec.ID),
			RunID:       strings.TrimSpace(exec.ID),
			RunKind:     string(exec.Kind.Normalize()),
			NodeID:      strings.TrimSpace(output.NodeID),
			SessionID:   strings.TrimSpace(exec.SessionID),
			ActorKind:   strings.TrimSpace(payload.ActorKind),
			ActorID:     strings.TrimSpace(payload.ActorID),
			OriginKind:  string(exec.Origin.Kind.Normalize()),
			OriginRef:   strings.TrimSpace(exec.Origin.Ref),
		},
		RunStatus:   string(exec.Status.Normalize()),
		Disposition: string(looppkg.AttemptEscalated),
		Attempt:     int(exec.Attempt),
		Error:       string(control.Cause),
		Details:     details,
	}
	if _, err := o.dispatcher.DispatchLoopNodeTerminal(ctx, nodePayload); err != nil {
		return fmt.Errorf("dispatch settled Goal loop.node.terminal: %w", err)
	}
	return nil
}

func loopNodeHookDisposition(status string) string {
	switch execution.Status(status).Normalize() {
	case execution.StatusCompleted:
		return string(looppkg.AttemptSucceeded)
	case execution.StatusCanceled:
		return string(looppkg.AttemptCanceled)
	default:
		return ""
	}
}

func isLoopActionControlEnvelope(raw json.RawMessage) bool {
	var envelope struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return false
	}
	return strings.TrimSpace(envelope.Kind) == looppkg.CoordinatorControlKindLoopAction
}

func (o *loopNativeHookObserver) enqueueParentAwaitWake(
	ctx context.Context,
	payload *hookspkg.LoopTerminalPayload,
) (bool, error) {
	parentLoopRunID := strings.TrimSpace(payload.ParentLoopRunID)
	if parentLoopRunID == "" {
		return false, nil
	}
	_, added, err := o.store.EnqueueLoopCoordinatorWake(
		ctx,
		parentLoopRunID,
		loopParentAwaitWakeKey(payload),
		o.actor.Origin,
		o.now().UTC(),
	)
	if err := normalizeLoopWakeError(err); err != nil {
		return false, err
	}
	return added, nil
}

func (o *loopNativeHookObserver) promoteQueuedLoop(
	ctx context.Context,
	payload *hookspkg.LoopTerminalPayload,
) (bool, error) {
	workspaceID := strings.TrimSpace(payload.WorkspaceID)
	loopName := strings.TrimSpace(payload.LoopName)
	if loopName == "" {
		return false, nil
	}
	_, added, err := o.store.PromoteOldestQueuedLoopRun(
		ctx,
		workspaceID,
		payload.ProfileID,
		loopName,
		o.actor.Origin,
		o.now().UTC(),
	)
	if err := normalizeLoopWakeError(err); err != nil {
		return false, err
	}
	return added, nil
}

func (o *loopNativeHookObserver) startLoopCoordinatorBackstop(ctx context.Context) error {
	_, err := o.backstop.RunLoopCoordinatorBackstop(ctx, o.now().UTC(), o.actor)
	return err
}

func loopNodeTerminalWakeKey(loopRunID string, executionID string) string {
	return fmt.Sprintf(
		"loop.coordinator.node_terminal.%s.%s",
		strings.TrimSpace(loopRunID),
		strings.TrimSpace(executionID),
	)
}

func loopParentAwaitWakeKey(payload *hookspkg.LoopTerminalPayload) string {
	return fmt.Sprintf(
		"loop.coordinator.child_terminal.%s.%s",
		strings.TrimSpace(payload.ParentLoopRunID),
		strings.TrimSpace(payload.LoopRunID),
	)
}

func normalizeLoopWakeError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, execution.ErrInvalidStatusTransition),
		errors.Is(err, execution.ErrConflict),
		errors.Is(err, looppkg.ErrInvalidTransition):
		return nil
	default:
		return err
	}
}
