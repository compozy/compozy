package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

type loopCoordinatorPublication struct {
	store interface {
		GetLoopRunByID(context.Context, loop.RunID) (loop.Run, error)
	}
	notifier *hooksNotifier
	now      func() time.Time
}

var _ loop.CoordinatorPublication = loopCoordinatorPublication{}

func (p loopCoordinatorPublication) PublishLoopCoordinator(
	ctx context.Context,
	owner execution.Lease,
	result *loop.CoordinatorCompletionResult,
	principal actor.Context,
) error {
	if p.notifier == nil || result == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loopExecutionActivationTimeout)
	defer cancel()
	var errs []error
	for idx := range result.EnqueuedExecutions {
		exec := &result.EnqueuedExecutions[idx]
		if exec.ProfileID != owner.ReadScope.ProfileID || exec.WorkspaceID != owner.WorkspaceID ||
			exec.LoopRunID != owner.RunID {
			errs = append(
				errs,
				fmt.Errorf("%w: committed coordinator reservation has a different owner", execution.ErrConflict),
			)
			continue
		}
		payload, err := loopExecutionEnqueuedPayload(exec)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		payload.Timestamp = p.now().UTC()
		if payload.LoopName == "" {
			payload.LoopName = owner.LoopName
		}
		payload.WorkspaceID = owner.WorkspaceID
		payload.ActorKind, payload.ActorID = string(principal.Actor.Kind), principal.Actor.Ref
		payload.OriginKind, payload.OriginRef = string(principal.Origin.Kind), principal.Origin.Ref
		payload.IdempotencyKey = exec.IdempotencyKey
		_, err = p.notifier.DispatchLoopExecutionEnqueued(ctx, payload)
		errs = append(errs, err)
	}
	if result.Execution.Status == execution.StatusCompleted {
		tokensUsed := max(result.Execution.TokensUsed, result.TokensUsed)
		_, err := p.notifier.DispatchLoopExecutionCompleted(ctx, hooks.LoopExecutionTerminalPayload{
			PayloadBase: hooks.PayloadBase{
				Event:     hooks.HookLoopExecutionCompleted,
				Timestamp: p.now().UTC(),
			},
			ProfileID:   owner.ReadScope.ProfileID,
			WorkspaceID: owner.WorkspaceID,
			ExecutionID: owner.ExecutionID,
			LoopRunID:   owner.RunID,
			LoopName:    owner.LoopName,
			Kind:        string(execution.KindCoordinator),
			Attempt:     owner.Attempt,
			Status:      string(execution.StatusCompleted),
			TokensUsed:  tokensUsed,
			ActorKind:   string(principal.Actor.Kind),
			ActorID:     principal.Actor.Ref,
			OriginKind:  string(principal.Origin.Kind),
			OriginRef:   principal.Origin.Ref,
		})
		errs = append(errs, err)
	}
	errs = append(errs, p.publishTerminal(ctx, &owner, result, principal))
	return errors.Join(errs...)
}

func (p loopCoordinatorPublication) publishTerminal(
	ctx context.Context,
	owner *execution.Lease,
	result *loop.CoordinatorCompletionResult,
	principal actor.Context,
) error {
	var committed struct {
		Name        string      `json:"loop_name"`
		ParentRunID string      `json:"parent_loop_run_id"`
		Generation  int         `json:"generation"`
		Status      loop.Status `json:"status"`
	}
	if len(result.Context) != 0 {
		if err := json.Unmarshal(result.Context, &committed); err != nil {
			return fmt.Errorf("daemon: decode coordinator terminal context: %w", err)
		}
	} else {
		run, err := p.store.GetLoopRunByID(ctx, loop.RunID(owner.RunID))
		if err != nil {
			return err
		}
		if run.ProfileID != owner.ReadScope.ProfileID || string(run.WorkspaceID) != owner.WorkspaceID {
			return execution.ErrConflict
		}
		committed.Name = run.LoopName
		committed.ParentRunID = string(run.ParentLoopRunID)
		committed.Generation = run.Generation
		committed.Status = run.Status
	}
	if !committed.Status.Terminal() {
		return nil
	}
	_, err := p.notifier.DispatchLoopTerminal(ctx, hooks.LoopTerminalPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopTerminal,
			Timestamp: p.now().UTC(),
		},
		LoopContext: hooks.LoopContext{
			ProfileID:       owner.ReadScope.ProfileID,
			WorkspaceID:     owner.WorkspaceID,
			LoopRunID:       owner.RunID,
			LoopName:        committed.Name,
			ParentLoopRunID: committed.ParentRunID,
			ExecutionID:     owner.ExecutionID,
			RunKind:         string(execution.KindCoordinator),
			Generation:      committed.Generation,
			ActorKind:       string(principal.Actor.Kind),
			ActorID:         principal.Actor.Ref,
			OriginKind:      string(principal.Origin.Kind),
			OriginRef:       principal.Origin.Ref,
		},
		Status: string(committed.Status),
	})
	return err
}
