package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/store"
)

var errScheduledAdmissionDeferred = errors.New("automation: scheduled admission deferred")

func WithDispatcherLocalExecution(check func() error) DispatcherOption {
	return func(d *Dispatcher) { d.localExecution = check }
}

func WithDispatcherSignInWait(wait func(context.Context) error) DispatcherOption {
	return func(d *Dispatcher) { d.waitForSignIn = wait }
}

// WithDispatcherWorkAdmission injects the daemon's drain gate.
func WithDispatcherWorkAdmission(checker admission.Checker) DispatcherOption {
	return func(d *Dispatcher) { d.workAdmission = checker }
}

const runAttributionRecorded = "recorded"

func (d *Dispatcher) checkLocalExecution() error {
	if d.localExecution == nil {
		return nil
	}
	return d.localExecution()
}

func (d *Dispatcher) handleLocalExecutionError(ctx context.Context, req DispatchRequest, err error) (*Run, error) {
	if errors.Is(err, account.ErrSignInRequired) && req.Trigger != nil && req.ReservedRun == nil &&
		req.Envelope != nil && req.Envelope.Source != ActivationSourceWebhook {
		return d.recordEventSkip(ctx, req, string(SchedulerSkipReasonSignInRequired))
	}
	if req.Kind == DispatchKindSchedule {
		return req.ReservedRun, errors.Join(errScheduledAdmissionDeferred, err)
	}
	return nil, err
}

func (d *Dispatcher) dispatchAttempt(ctx context.Context, req DispatchRequest, attempt int) (*Run, error) {
	if err := d.checkLocalExecution(); err != nil {
		return d.handleLocalExecutionError(ctx, req, err)
	}
	if attempt == 1 && req.Kind == DispatchKindSchedule && req.reading != nil {
		if run, err := d.checkScheduled(ctx, &req); run != nil || err != nil {
			return run, err
		}
	}
	if !d.tryAcquire() {
		return nil, fmt.Errorf(
			"%w: active=%d limit=%d",
			ErrConcurrencyLimitReached,
			len(d.gate),
			cap(d.gate),
		)
	}
	defer d.release()
	if d.workAdmission != nil {
		if err := d.workAdmission.Check(ctx); err != nil {
			if req.Kind == DispatchKindSchedule {
				return req.ReservedRun, errors.Join(errScheduledAdmissionDeferred, err)
			}
			return nil, fmt.Errorf("automation: admit dispatch attempt: %w", err)
		}
	}

	if attempt == 1 && req.eventCurrent != nil && !req.eventCurrent(req.Trigger) {
		return nil, errPendingEventChanged
	}
	scheduledRun, err := d.reserveRun(ctx, req, attempt)
	if err != nil {
		return scheduledRun, err
	}
	return d.dispatchReservedRun(ctx, req, scheduledRun, attempt)
}

func (d *Dispatcher) dispatchReservedRun(
	ctx context.Context,
	req DispatchRequest,
	scheduledRun *Run,
	attempt int,
) (*Run, error) {
	if attempt > 1 && req.hasScheduledPrecheck() {
		continuation, err := d.checks.RetryContinuation(ctx, req.Job.ID, scheduledRun.ID, req.reading.Generation)
		if err != nil {
			return d.finishRun(ctx, scheduledRun, RunFailed, err)
		}
		req.reading.Continuation = continuation
	}
	if req.onEventAdmitted != nil {
		req.onEventAdmitted()
	}
	if req.Job != nil && req.Job.IsRetiredTaskTarget() {
		return d.refuseRetiredTarget(ctx, req.Job, scheduledRun)
	}
	if req.targetsAgentInstance() {
		if req.Job != nil && req.Job.EffectiveDeliveryMode() == DeliveryModeAct {
			return d.dispatchAct(ctx, req, scheduledRun, attempt)
		}
		return d.dispatchInstanceEvent(ctx, req, scheduledRun, attempt)
	}
	if req.loopTarget() != nil {
		return d.dispatchLoopBackedAttempt(ctx, req, scheduledRun, attempt)
	}
	if req.onReserved != nil {
		req.onReserved(*cloneRun(scheduledRun))
		ctx = runtimeOwnedContext(ctx)
	}

	return d.dispatchAgentSession(ctx, req, scheduledRun, attempt)
}

func (r *DispatchRequest) targetsAgentInstance() bool {
	return (r.Trigger != nil && r.Trigger.TargetKind.Normalize() == TargetKindAgentInstance) ||
		(r.Job != nil && r.Job.TargetKind.Normalize() == TargetKindAgentInstance)
}

// refuseRetiredTarget cancels the reserved run of a job that still has a retired task target.
func (d *Dispatcher) refuseRetiredTarget(ctx context.Context, job *Job, reserved *Run) (*Run, error) {
	retiredErr := job.ValidateForWrite("dispatch.job")
	d.logger.Warn(
		"automation.dispatch.retired_target_skipped",
		"job_id", strings.TrimSpace(job.ID),
		"job_name", strings.TrimSpace(job.Name),
		"target", "task",
	)
	if reserved == nil {
		return nil, retiredErr
	}
	return d.finishRun(ctx, reserved, RunCancelled, retiredErr)
}

func (d *Dispatcher) recordEventSkip(ctx context.Context, req DispatchRequest, reason string) (*Run, error) {
	if req.ReservedRun != nil {
		return d.transitionRun(ctx, req.ReservedRun, func(run *Run, now time.Time) {
			run.Status = RunCancelled
			run.StartedAt, run.EndedAt = &now, &now
			run.Metadata = map[string]any{SchedulerSkipReasonMetadataKey: reason}
		})
	}
	now := d.now()
	run, err := d.runs.CreateRun(ctx, Run{
		ProfileID: req.profileID(), WorkspaceID: new(req.Trigger.WorkspaceID), TriggerID: req.Trigger.ID,
		Attribution: runAttributionRecorded, Status: RunCancelled, Attempt: 1, StartedAt: &now, EndedAt: &now,
		Metadata: map[string]any{SchedulerSkipReasonMetadataKey: reason},
	})
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (d *Dispatcher) dispatchAgentSession(
	ctx context.Context,
	req DispatchRequest,
	scheduledRun *Run,
	attempt int,
) (*Run, error) {
	prompt, promptErr := req.prompt()
	if promptErr != nil {
		return d.finishRun(ctx, scheduledRun, RunFailed, promptErr)
	}
	prompt, canceled, hookErr := d.dispatchPreFireHook(ctx, req, prompt, attempt)
	if hookErr != nil {
		return d.finishUnstartedSessionRun(ctx, req, scheduledRun, hookErr)
	}
	if canceled {
		return d.finishRun(ctx, scheduledRun, RunCancelled, nil)
	}

	prompt, promptErr = req.sessionMessage(prompt)
	if promptErr != nil {
		return d.finishRun(ctx, scheduledRun, RunFailed, promptErr)
	}
	createOpts := d.createOpts(req)
	retry := req.retryConfig()
	createOpts.DiscardStartFailureWhen = func(err error) bool {
		return ctx.Err() == nil && retry.Strategy == RetryStrategyBackoff && attempt <= retry.MaxRetries &&
			retryableSessionStartup(err)
	}
	createdSession, createErr := d.sessions.Create(ctx, &(createOpts))
	if createErr != nil {
		return d.finishUnstartedSessionRun(ctx, req, scheduledRun, &sessionStartupError{err: createErr})
	}
	if createdSession == nil || strings.TrimSpace(createdSession.ID) == "" {
		return d.finishRun(
			ctx,
			scheduledRun,
			RunFailed,
			errors.New("automation: session creator returned empty session"),
		)
	}

	defer d.trackSessionDepth(ctx, createdSession.ID)()

	runningRun, err := d.transitionRun(ctx, scheduledRun, func(run *Run, _ time.Time) {
		run.Status = RunRunning
		run.SessionID = strings.TrimSpace(createdSession.ID)
	})
	if err != nil {
		return cloneRun(scheduledRun), err
	}

	events, promptErr := d.sessions.Prompt(ctx, createdSession.ID, prompt)
	if promptErr != nil {
		return d.finishRunAfterSessionStop(
			ctx,
			runningRun,
			createdSession.ID,
			classifyDispatchError(promptErr),
			promptErr,
		)
	}
	if req.onAdmitted != nil {
		req.onAdmitted(*cloneRun(runningRun))
	}
	ctx = store.WithoutMutationCommitGuard(ctx)
	d.dispatchPostFireHook(ctx, req, *runningRun)

	runErr := collectPromptError(ctx, events)
	if runErr != nil {
		return d.finishRunAfterSessionStop(ctx, runningRun, createdSession.ID, classifyDispatchError(runErr), runErr)
	}

	return d.finishRunAfterSessionStop(ctx, runningRun, createdSession.ID, RunCompleted, nil)
}

// The scheduler atomically restores unstarted reservations with their retry cursor.
func (d *Dispatcher) finishUnstartedSessionRun(
	ctx context.Context,
	req DispatchRequest,
	run *Run,
	runErr error,
) (*Run, error) {
	if scheduledAdmissionInterrupted(ctx, req, runErr) {
		if req.ReservedRun.Status == RunFailed {
			return d.finishRun(ctx, run, RunFailed, runErr)
		}
		return cloneRun(run), errors.Join(errScheduledAdmissionDeferred, runErr)
	}
	status := classifyDispatchError(runErr)
	if _, accepted := errors.AsType[*acp.FailureError](runErr); accepted &&
		(ctx.Err() == nil || !errors.Is(runErr, ctx.Err())) {
		status = RunFailed
	}
	return d.finishRun(ctx, run, status, runErr)
}

// scheduledAdmissionInterrupted preserves the fire when dispatch itself was interrupted.
func scheduledAdmissionInterrupted(ctx context.Context, req DispatchRequest, err error) bool {
	if req.Kind == DispatchKindSchedule && req.ReservedRun != nil && ctx.Err() != nil &&
		errors.Is(err, ctx.Err()) {
		return true
	}
	// Accepted startup failures retain wrapped timeout errors but must consume the fire.
	if _, accepted := errors.AsType[*acp.FailureError](err); accepted {
		return false
	}
	return req.Kind == DispatchKindSchedule && req.ReservedRun != nil &&
		(errors.Is(err, admission.ErrDraining) || errors.Is(err, admission.ErrStarting) ||
			errors.Is(err, account.ErrSignInRequired) || errors.Is(err, context.Canceled) ||
			errors.Is(err, context.DeadlineExceeded))
}

func (d *Dispatcher) reserveRun(ctx context.Context, req DispatchRequest, attempt int) (*Run, error) {
	if req.ReservedRun != nil {
		return d.reserveExistingRun(ctx, req, attempt)
	}

	now := d.now()
	run := Run{
		ProfileID:   req.profileID(),
		Attribution: runAttributionRecorded,
		Status:      RunScheduled,
		Attempt:     attempt,
		StartedAt:   new(now),
		Metadata:    webhookRunMetadata(req),
	}
	if req.Job != nil {
		run.JobID = req.Job.ID
		if req.Job.ActionID != "" {
			revision, err := d.actionRevision(ctx, req.Job)
			if err != nil {
				return nil, err
			}
			run.Metadata = map[string]any{actionIDKey: req.Job.ActionID, actionRevisionKey: revision}
		}
		if revision := actRevision(*req.Job); revision != "" {
			run.Metadata = map[string]any{"act_revision": revision}
		}
		run.WorkspaceID = new(req.Job.WorkspaceID)
	} else {
		run.TriggerID = req.Trigger.ID
		run.WorkspaceID = new(req.Trigger.WorkspaceID)
	}

	result, window, err := d.reserveWithinFireLimit(ctx, req, run, "", "", 0, now)
	if err != nil {
		return nil, err
	}
	if !result.Reserved {
		limit := fireLimitErrorFromReservation(result, req.fireLimitConfig().Max, window)
		if req.isInternalEvent() {
			canceled, skipErr := d.recordEventSkip(ctx, req, "fire_limit")
			return canceled, errors.Join(limit, skipErr)
		}
		return nil, limit
	}
	return cloneRun(&result.Run), nil
}

func webhookRunMetadata(req DispatchRequest) map[string]any {
	if req.Envelope == nil || req.Envelope.Source != ActivationSourceWebhook {
		return nil
	}
	deliveryID, ok := req.Envelope.Data[triggerDeliveryIDKey].(string)
	if !ok {
		return nil
	}
	deliveryID = strings.TrimSpace(deliveryID)
	if deliveryID == "" {
		return nil
	}
	return map[string]any{triggerDeliveryIDKey: deliveryID}
}

func (d *Dispatcher) reserveExistingRun(ctx context.Context, req DispatchRequest, attempt int) (*Run, error) {
	reserved := cloneRun(req.ReservedRun)
	if reserved == nil {
		return nil, errors.New("automation: reserved run is required")
	}
	if strings.TrimSpace(reserved.ID) == "" {
		return nil, errors.New("automation: reserved run id is required")
	}
	expectedStatus := reserved.Status
	expectedAttempt := reserved.Attempt
	if reserved.Attempt < attempt {
		reserved.Attempt = attempt
	}
	if req.Job != nil && strings.TrimSpace(reserved.JobID) != strings.TrimSpace(req.Job.ID) {
		return nil, errors.New("automation: reserved run job_id does not match dispatch job")
	}
	if req.Trigger != nil && strings.TrimSpace(reserved.TriggerID) != strings.TrimSpace(req.Trigger.ID) {
		return nil, errors.New("automation: reserved run trigger_id does not match dispatch trigger")
	}

	now := d.now()
	if isPendingEvent(*reserved) {
		reserved.StartedAt = &now
		reserved.Metadata = nil
	}
	result, window, err := d.reserveWithinFireLimit(
		ctx,
		req,
		*reserved,
		reserved.ID,
		expectedStatus,
		expectedAttempt,
		now,
	)
	if err != nil {
		if reserved.Status == RunScheduled && scheduledAdmissionInterrupted(ctx, req, err) {
			return reserved, errors.Join(errScheduledAdmissionDeferred, err)
		}
		if reserved.Status == RunScheduled && req.Kind != DispatchKindSchedule {
			// The webhook claim never started, so the ingress can release it for a later delivery.
			return nil, err
		}
		return reserved, err
	}
	if !result.Reserved {
		fireLimitErr := fireLimitErrorFromReservation(result, req.fireLimitConfig().Max, window)
		if req.isInternalEvent() {
			canceled, skipErr := d.recordEventSkip(ctx, req, "fire_limit")
			return canceled, errors.Join(fireLimitErr, skipErr)
		}
		return d.finishRun(ctx, reserved, fireLimitRunStatus(req.Kind), fireLimitErr)
	}
	return cloneRun(&result.Run), nil
}

func fireLimitRunStatus(kind DispatchKind) RunStatus {
	if kind == DispatchKindSchedule {
		return RunCancelled
	}
	return RunFailed
}

func (d *Dispatcher) reserveWithinFireLimit(
	ctx context.Context,
	req DispatchRequest,
	run Run,
	existingRunID string,
	expectedStatus RunStatus,
	expectedAttempt int,
	now time.Time,
) (RunReservationResult, time.Duration, error) {
	fireLimit := req.fireLimitConfig()
	window, err := time.ParseDuration(fireLimit.Window)
	if err != nil {
		return RunReservationResult{}, 0, fmt.Errorf("automation: parse fire-limit window: %w", err)
	}

	result, err := d.runs.ReserveRun(ctx, RunReservation{
		Run:             run,
		ExistingRunID:   strings.TrimSpace(existingRunID),
		ExpectedStatus:  expectedStatus,
		ExpectedAttempt: expectedAttempt,
		Since:           now.Add(-window),
		Until:           now,
		Window:          window,
		Limit:           fireLimit.Max,
		CountedStatuses: fireLimitCountedStatuses(),
	})
	if err != nil {
		return RunReservationResult{}, 0, fmt.Errorf("automation: reserve scheduled run: %w", err)
	}
	return result, window, nil
}

func fireLimitErrorFromReservation(
	result RunReservationResult,
	limit int,
	window time.Duration,
) *FireLimitError {
	return &FireLimitError{
		Count:   result.Count,
		Limit:   limit,
		Window:  window,
		RetryAt: result.RetryAt,
	}
}

func fireLimitCountedStatuses() []RunStatus {
	return []RunStatus{
		RunScheduled,
		RunRunning,
		RunDelegated,
		RunCompleted,
		RunFailed,
	}
}
