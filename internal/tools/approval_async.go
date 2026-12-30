package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"uuid"

	"github.com/compozy/compozy/internal/diagnostics"
)

const approvalExecutionTimeout = 10 * time.Minute

type asyncApprovalCoordinator struct {
	validateEdit func(context.Context, *ApprovalStatus, json.RawMessage) error
	wakeChanged  func()
	heldResolved func()
	observer     func(context.Context, ApprovalStatus)
	authorize    func(context.Context, *ApprovalStatus, ApprovalResolution) error
	store        ApprovalPendingStore
	dispatcher   ApprovalDispatcher
	now          func() time.Time
	newID        func() string
	logger       *slog.Logger

	ctx         context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	timers      map[string]*time.Timer
	completions map[string]chan struct{}
	wg          sync.WaitGroup
}

var _ HeldApprovalCoordinator = (*asyncApprovalCoordinator)(nil)

// NewApprovalCoordinator creates a durable asynchronous approval coordinator.
func NewApprovalCoordinator(
	store ApprovalPendingStore, dispatcher ApprovalDispatcher, options ...ApprovalCoordinatorOption,
) (RecoverableApprovalCoordinator, error) {
	if store == nil {
		return nil, errors.New("tool approval store is required")
	}
	if dispatcher == nil {
		return nil, errors.New("tool approval dispatcher is required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	coordinator := &asyncApprovalCoordinator{
		store: store, dispatcher: dispatcher,
		now: time.Now, newID: func() string { return "apr_" + uuid.NewV4().String() },
		logger: slog.Default(),
		ctx:    ctx, cancel: cancel, timers: make(map[string]*time.Timer),
		completions: make(map[string]chan struct{}),
	}
	for _, option := range options {
		option(coordinator)
	}
	return coordinator, nil
}

func (c *asyncApprovalCoordinator) Begin(
	ctx context.Context,
	request ApprovalRequest,
) (ApprovalTicket, error) {
	now := c.now().UTC()
	if err := request.validate(now); err != nil {
		return ApprovalTicket{}, err
	}
	if err := request.prepareHeld(); err != nil {
		return ApprovalTicket{}, err
	}
	if request.Origin.Held() {
		if owner, err := ApprovalProfile(ctx); err == nil && owner != request.ProfileID {
			return ApprovalTicket{}, ErrApprovalNotFound
		}
	}
	approvalID := c.newID()
	status, err := c.store.CreateApproval(ctx, approvalID, cloneApprovalRequest(request), now)
	if err != nil {
		return ApprovalTicket{}, fmt.Errorf("begin tool approval: %w", err)
	}
	if id := status.ExpiredPredecessorID; id != "" {
		c.stopExpiry(id)
		c.complete(id)
		c.notifyWake()
	}
	completion := c.registerCompletion(status.ApprovalID)
	if status.ApprovalStatus == ApprovalPending {
		c.armExpiry(&status)
		if status.Origin.Held() {
			if status.ApprovalID == approvalID {
				c.observe(&status)
			}
			// A decision can commit between insertion and subscription.
			latest, readErr := c.Status(WithApprovalProfile(ctx, status.ProfileID), status.ApprovalID)
			if readErr == nil && latest.ApprovalStatus != ApprovalPending {
				c.stopExpiry(status.ApprovalID)
				if latest.ExecutionStatus != ApprovalDispatching {
					c.complete(status.ApprovalID)
				}
				status = latest
			}
		}
	} else {
		c.complete(status.ApprovalID)
	}
	return ApprovalTicket{
		ApprovalID: status.ApprovalID, InvocationID: status.InvocationID, ExpiresAt: status.ExpiresAt,
		Completion: completion, GrantState: status.GrantState,
	}, nil
}

func (c *asyncApprovalCoordinator) Resolve(
	ctx context.Context,
	approvalID string,
	outcome ApprovalOutcome,
) error {
	return c.ResolveWith(ctx, approvalID, ApprovalResolution{Outcome: outcome})
}

func (c *asyncApprovalCoordinator) ResolveWith(ctx context.Context, id string, resolution ApprovalResolution) error {
	if err := validateApprovalOutcome(resolution.Outcome); err != nil {
		return err
	}
	current, err := c.Status(ctx, id)
	if err != nil {
		return err
	}
	if resolution.DecidedBy == "" {
		resolution.DecidedBy = approvalActorHuman
	}
	if err := c.authorizeResolution(ctx, &current, resolution); err != nil {
		return err
	}
	if current.ApprovalStatus != ApprovalPending {
		return ErrApprovalTerminal
	}
	if resolution.AllowAlways ||
		resolution.Note != "" && (!current.Origin.Held() || resolution.Outcome != ApprovalDenied) {
		return ErrApprovalInvalid
	}
	if len(resolution.Edits) > 0 {
		if err := c.prepareApprovalEdit(ctx, &current, &resolution); err != nil {
			return err
		}
	}
	return c.commitResolution(ctx, id, &current, resolution)
}

func (c *asyncApprovalCoordinator) commitResolution(
	ctx context.Context, id string, current *ApprovalStatus, resolution ApprovalResolution,
) error {
	now := c.now().UTC()
	var status ApprovalStatus
	var err error
	late := false
	if current.Origin.Held() {
		store, ok := c.store.(HeldApprovalStore)
		if !ok {
			return ErrApprovalInvalid
		}
		if !now.Before(current.ExpiresAt) && resolution.Outcome != ApprovalTimedOut {
			late = true
			resolution = ApprovalResolution{Outcome: ApprovalTimedOut}
		}
		if resolution.Outcome == ApprovalTimedOut {
			resolution.DecidedBy = "system"
		}
		status, err = store.ResolveHeldApproval(ctx, id, resolution, now)
	} else {
		status, err = c.store.ResolveApproval(ctx, id, resolution.Outcome, now)
	}
	if err != nil {
		return fmt.Errorf("resolve tool approval %q: %w", id, err)
	}
	if status.ProfileID != current.ProfileID {
		return ErrApprovalNotFound
	}
	c.stopExpiry(id)
	c.notifyHeldResolution(current.Origin)
	if status.ApprovalStatus == ApprovalApproved && status.Origin != ApprovalOriginProviderRequest {
		c.dispatch(&status)
	} else {
		c.complete(id)
	}
	if status.WakeState == "due" {
		c.notifyWake()
	}
	if late {
		return ErrApprovalTerminal
	}
	return nil
}

func (c *asyncApprovalCoordinator) Status(ctx context.Context, approvalID string) (ApprovalStatus, error) {
	profileID, err := ApprovalProfile(ctx)
	if err != nil {
		return ApprovalStatus{}, err
	}
	status, err := c.store.GetApproval(ctx, approvalID)
	if err != nil {
		return ApprovalStatus{}, fmt.Errorf("get tool approval %q: %w", approvalID, err)
	}
	if status.ProfileID != profileID {
		return ApprovalStatus{}, ErrApprovalNotFound
	}
	return cloneApprovalStatus(&status), nil
}

func (c *asyncApprovalCoordinator) Cancel(ctx context.Context, approvalID string) error {
	return c.Resolve(ctx, approvalID, ApprovalCanceled)
}

func (c *asyncApprovalCoordinator) Recover(ctx context.Context) error {
	start, err := c.PrepareRecovery(ctx)
	if err != nil {
		return err
	}
	start()
	return nil
}

// PrepareRecovery fences interrupted calls now. The daemon starts unsent calls when their providers are ready.
func (c *asyncApprovalCoordinator) PrepareRecovery(ctx context.Context) (func(), error) {
	now := c.now().UTC()
	expired, err := c.store.ExpireApprovals(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("expire tool approvals during recovery: %w", err)
	}
	for i := range expired {
		status := &expired[i]
		c.stopExpiry(status.ApprovalID)
		c.notifyHeldResolution(status.Origin)
		c.complete(status.ApprovalID)
	}
	recovered, err := c.store.RecoverDispatchingApprovals(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("fence dispatching tool approvals during recovery: %w", err)
	}
	var unsent []ApprovalStatus
	for i := range recovered {
		status := &recovered[i]
		if status.Origin == ApprovalOriginHostedTool && status.ExecutionStatus == ApprovalDispatching &&
			status.DispatchStartedAt == nil {
			unsent = append(unsent, *status)
			continue
		}
		c.observe(status)
		c.complete(status.ApprovalID)
	}
	c.notifyWake()
	pending, err := c.store.ListPendingApprovals(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pending tool approvals during recovery: %w", err)
	}
	for i := range pending {
		c.armExpiry(&pending[i])
	}
	return sync.OnceFunc(func() {
		for i := range unsent {
			c.dispatch(&unsent[i])
		}
	}), nil
}

func (c *asyncApprovalCoordinator) dispatch(source *ApprovalStatus) {
	status := *source
	c.startWorker(func() {
		ctx, cancel := context.WithTimeout(WithApprovalProfile(c.ctx, status.ProfileID), approvalExecutionTimeout)
		defer cancel()
		result, dispatchErr := c.dispatcher.DispatchApproval(ctx, &status)
		if errors.Is(dispatchErr, ErrApprovalDispatchFenced) {
			return
		}
		executionStatus := ApprovalCompleted
		var errorPayload json.RawMessage
		if dispatchErr != nil {
			var failure map[string]string
			executionStatus, failure = approvalExecutionFailure(dispatchErr)
			encoded, err := json.Marshal(failure)
			if err != nil {
				c.logger.Error(
					"encode approved tool execution error",
					"approval_id", status.ApprovalID,
					"error", err,
				)
				return
			}
			errorPayload = encoded
		}
		completeCtx, completeCancel := context.WithTimeout(c.ctx, time.Minute)
		defer completeCancel()
		finished, err := c.store.CompleteApprovalExecution(
			completeCtx, status.ApprovalID, executionStatus, result, errorPayload, c.now().UTC(),
		)
		if err != nil {
			c.logger.Error("complete approved tool execution", "approval_id", status.ApprovalID, "error", err)
			return
		}
		c.observe(&finished)
		if finished.WakeState == "due" {
			c.notifyWake()
		}
		c.complete(status.ApprovalID)
	})
}

func (c *asyncApprovalCoordinator) armExpiry(status *ApprovalStatus) {
	profileID, approvalID := status.ProfileID, status.ApprovalID
	delay := max(status.ExpiresAt.Sub(c.now().UTC()), 0)
	c.mu.Lock()
	if c.ctx.Err() != nil {
		c.mu.Unlock()
		return
	}
	if previous := c.timers[approvalID]; previous != nil {
		previous.Stop()
	}
	c.timers[approvalID] = time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
		defer cancel()
		ctx = WithApprovalProfile(ctx, profileID)
		if err := c.Resolve(
			ctx,
			approvalID,
			ApprovalTimedOut,
		); errors.Is(err, ErrApprovalTerminal) ||
			errors.Is(err, ErrApprovalNotFound) {
			c.stopExpiry(approvalID)
		} else if err != nil {
			c.logger.Error("expire tool approval", "approval_id", approvalID, "error", err)
		}
	})
	c.mu.Unlock()
}

func (c *asyncApprovalCoordinator) stopExpiry(approvalID string) {
	c.mu.Lock()
	timer := c.timers[approvalID]
	delete(c.timers, approvalID)
	c.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (c *asyncApprovalCoordinator) registerCompletion(approvalID string) <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if completion := c.completions[approvalID]; completion != nil {
		return completion
	}
	completion := make(chan struct{})
	if c.ctx.Err() != nil {
		close(completion)
		return completion
	}
	c.completions[approvalID] = completion
	return completion
}

func (c *asyncApprovalCoordinator) complete(approvalID string) {
	c.mu.Lock()
	completion := c.completions[approvalID]
	delete(c.completions, approvalID)
	c.mu.Unlock()
	if completion != nil {
		close(completion)
	}
}

func (c *asyncApprovalCoordinator) Close() error {
	c.cancel()
	c.mu.Lock()
	for approvalID, timer := range c.timers {
		timer.Stop()
		delete(c.timers, approvalID)
	}
	for approvalID, completion := range c.completions {
		close(completion)
		delete(c.completions, approvalID)
	}
	c.mu.Unlock()
	c.wg.Wait()
	return nil
}

func cloneApprovalRequest(request ApprovalRequest) ApprovalRequest {
	request.EditableInput = append([]EditableField(nil), request.EditableInput...)
	request.OriginalArgs = append(json.RawMessage(nil), request.OriginalArgs...)
	request.Args = append(json.RawMessage(nil), request.Args...)
	request.Target.Payload = append(json.RawMessage(nil), request.Target.Payload...)
	return request
}

func cloneApprovalStatus(source *ApprovalStatus) ApprovalStatus {
	status := *source
	status.EditableInput = append([]EditableField(nil), status.EditableInput...)
	status.OriginalArgs = append(json.RawMessage(nil), status.OriginalArgs...)
	status.Args = append(json.RawMessage(nil), status.Args...)
	status.Target.Payload = append(json.RawMessage(nil), status.Target.Payload...)
	status.Result = append(json.RawMessage(nil), status.Result...)
	status.Error = append(json.RawMessage(nil), status.Error...)
	return status
}

func approvalExecutionFailure(err error) (ApprovalExecutionStatus, map[string]string) {
	status := ApprovalFailed
	if outcome, ok := errors.AsType[*approvalOutcomeError](err); ok {
		status = outcome.status
	}
	message := err.Error()
	failure := make(map[string]string)
	if toolErr, ok := errors.AsType[*ToolError](err); ok {
		failure["code"] = string(toolErr.Code)
		if toolErr.PublicMessage != "" {
			message = toolErr.PublicMessage
		}
	}
	if errors.Is(err, ErrApprovalNoLongerValid) {
		failure["code"] = ErrApprovalNoLongerValid.Error()
	}
	failure["message"] = diagnostics.RedactAndBound(message, 2048)
	return status, failure
}
