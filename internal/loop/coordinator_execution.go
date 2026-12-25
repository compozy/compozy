package loop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	storepkg "github.com/compozy/compozy/internal/store"
)

const (
	coordinatorBusyAttempts   = 5
	coordinatorBusyRetryDelay = 100 * time.Millisecond
)

// CoordinatorExecutionService is the Loop execution surface consumed by CoordinatorExecutor.
type CoordinatorExecutionService interface {
	StartCoordinator(context.Context, execution.Fence, actor.Context) (execution.Lease, error)
	RunWithCoordinatorLease(
		context.Context,
		execution.Fence,
		execution.Lease,
		actor.Context,
		func(context.Context) error,
	) error
	GetExecution(context.Context, string) (execution.Execution, error)
	Fail(context.Context, execution.Fence, execution.Failure, actor.Context) (*execution.TerminalState, error)
}

var _ CoordinatorExecutionService = (*execution.Service)(nil)

// CoordinatorPlanStore atomically applies one Loop coordinator completion plan inside a single
// SQLite writer transaction.
type CoordinatorPlanStore interface {
	ApplyLoopCoordinatorPlan(
		context.Context,
		*CoordinatorPlanMutation,
		GenerationStateFinalizer,
	) (CoordinatorCompletionResult, error)
}

// CoordinatorPlanMutation carries the fenced plan inputs into ApplyLoopCoordinatorPlan.
type CoordinatorPlanMutation struct {
	Fence execution.Fence
	Plan  CoordinatorCompletionPlan
	// TokensUsed is the total that the gate judges of this execution spent. The store counts it in the
	// Loop run before it checks the token budget.
	TokensUsed int64
	Actor      actor.Context
	At         time.Time
}

// CoordinatorPublication dispatches post-commit hooks and activations after coordinator settlement.
type CoordinatorPublication interface {
	PublishLoopCoordinator(context.Context, execution.Lease, *CoordinatorCompletionResult, actor.Context) error
}

// CoordinatorExecutor runs a claimed Loop coordinator execution under continuous lease heartbeating,
// applies its advancement plan atomically, and dispatches post-commit effects and publications.
type CoordinatorExecutor struct {
	executions  CoordinatorExecutionService
	store       CoordinatorPlanStore
	runner      CoordinatorPlanner
	finalizer   GenerationStateFinalizer
	postCommit  CoordinatorPostCommitHandler
	timers      CoordinatorTimerArmer
	publication CoordinatorPublication
	now         func() time.Time
}

type CoordinatorExecutorOption func(*CoordinatorExecutor)

func WithCoordinatorExecutionEffects(
	handler CoordinatorPostCommitHandler,
	timers CoordinatorTimerArmer,
) CoordinatorExecutorOption {
	return func(r *CoordinatorExecutor) { r.postCommit, r.timers = handler, timers }
}

func WithCoordinatorExecutionPublication(publication CoordinatorPublication) CoordinatorExecutorOption {
	return func(r *CoordinatorExecutor) { r.publication = publication }
}

func WithCoordinatorExecutionClock(now func() time.Time) CoordinatorExecutorOption {
	return func(r *CoordinatorExecutor) { r.now = now }
}

func NewCoordinatorExecutor(
	executions CoordinatorExecutionService,
	store CoordinatorPlanStore,
	runner CoordinatorPlanner,
	finalizer GenerationStateFinalizer,
	options ...CoordinatorExecutorOption,
) (*CoordinatorExecutor, error) {
	runtime := &CoordinatorExecutor{
		executions: executions,
		store:      store,
		runner:     runner,
		finalizer:  finalizer,
		now:        time.Now,
	}
	for _, option := range options {
		if option != nil {
			option(runtime)
		}
	}
	if runtime.executions == nil || runtime.store == nil || runtime.runner == nil || runtime.finalizer == nil ||
		runtime.now == nil {
		return nil, fmt.Errorf(
			"%w: coordinator execution, store, planner, finalizer and clock are required",
			ErrValidation,
		)
	}
	return runtime, nil
}

// Start transitions a claimed coordinator execution to running, evaluates its plan under a
// heartbeated and interruptible coordinator lease, commits the plan atomically, and executes
// post-commit effects and publications.
func (r *CoordinatorExecutor) Start(
	ctx context.Context,
	fence execution.Fence,
	principal actor.Context,
) (*execution.TerminalState, error) {
	started, err := r.executions.StartCoordinator(ctx, fence, principal)
	if err != nil {
		return nil, err
	}
	lifecycle := context.WithoutCancel(ctx)
	var plan CoordinatorCompletionPlan
	usage := &coordinatorUsage{}
	runErr := r.executions.RunWithCoordinatorLease(
		lifecycle,
		fence,
		started,
		principal,
		func(evalCtx context.Context) error {
			evalCtx = contextWithCoordinatorUsage(evalCtx, usage)
			return retryBusyDatabase(evalCtx, func() error {
				computed, evalErr := r.runner.Run(evalCtx, started.ExecutionID)
				if evalErr != nil {
					return evalErr
				}
				plan = computed
				return nil
			})
		},
	)
	if runErr != nil {
		current, readErr := r.executions.GetExecution(lifecycle, started.ExecutionID)
		if readErr == nil && (current.Status.Terminal() ||
			!actor.VerifyClaimToken(fence.ClaimToken, current.ClaimTokenHash)) {
			if current.Status.Terminal() {
				return &execution.TerminalState{ExecutionID: current.ID, Status: current.Status}, nil
			}
			return &execution.TerminalState{ExecutionID: current.ID, Status: current.Status}, runErr
		}
		return r.fail(lifecycle, fence, started, principal, usage, errors.Join(runErr, readErr))
	}
	plan = plan.Normalize()
	if err := plan.Validate("coordinator.plan"); err != nil {
		return r.fail(lifecycle, fence, started, principal, usage, err)
	}
	if plan.Terminal != nil && !Status(plan.Terminal.Status).Valid() {
		return r.fail(
			lifecycle,
			fence,
			started,
			principal,
			usage,
			fmt.Errorf("%w: invalid coordinator terminal status", ErrValidation),
		)
	}
	result, err := r.apply(lifecycle, &CoordinatorPlanMutation{
		Fence: fence, Plan: plan, TokensUsed: usage.tokens.Load(), Actor: principal,
	})
	if err != nil && result.Execution.ID == "" {
		return r.fail(lifecycle, fence, started, principal, usage, err)
	}
	var effectErr error
	if !result.PlanSuperseded {
		effectErr = r.applyEffects(lifecycle, plan, principal)
	}
	var publicationErr error
	if r.publication != nil {
		publicationErr = r.publication.PublishLoopCoordinator(lifecycle, started, &result, principal)
	}
	return &execution.TerminalState{
		ExecutionID: started.ExecutionID,
		Status:      result.Execution.Status,
	}, errors.Join(err, effectErr, publicationErr)
}

func (r *CoordinatorExecutor) apply(
	ctx context.Context,
	mutation *CoordinatorPlanMutation,
) (CoordinatorCompletionResult, error) {
	result, err := r.commitPlan(ctx, mutation)
	if result.Execution.ID != "" {
		return result, err
	}
	if err == nil {
		return result, fmt.Errorf("%w: coordinator advancement returned no committed execution", ErrValidation)
	}
	type superseded interface {
		error
		CoordinatorPlanSuperseded()
	}
	if _, ok := errors.AsType[superseded](err); !ok {
		return result, err
	}
	fence := mutation.Fence
	replacement := *mutation
	replacement.Plan = CoordinatorCompletionPlan{
		Snapshot:           GenerationSnapshot{LoopRunID: fence.RunID, Generation: mutation.Plan.Snapshot.Generation},
		GenerationInFlight: true,
		Yield:              true,
		PostCommitWakes: []CoordinatorWakeSpec{
			{
				LoopRunID:      fence.RunID,
				IdempotencyKey: fmt.Sprintf("loop.coordinator.superseded.%s.%s", fence.RunID, fence.ExecutionID),
			},
		},
	}
	result, retryErr := r.commitPlan(ctx, &replacement)
	if retryErr != nil && result.Execution.ID == "" {
		return result, errors.Join(err, retryErr)
	}
	result.PlanSuperseded = true
	return result, retryErr
}

// commitPlan applies one plan and repeats the commit while the database is busy. A result with an
// execution is committed, so its error belongs to the work after the commit and never repeats it.
func (r *CoordinatorExecutor) commitPlan(
	ctx context.Context,
	mutation *CoordinatorPlanMutation,
) (CoordinatorCompletionResult, error) {
	var result CoordinatorCompletionResult
	var commitErr error
	err := retryBusyDatabase(ctx, func() error {
		attempt := *mutation
		attempt.At = r.now().UTC()
		result, commitErr = r.store.ApplyLoopCoordinatorPlan(ctx, &attempt, r.finalizer)
		if result.Execution.ID != "" {
			return nil
		}
		return commitErr
	})
	if result.Execution.ID != "" {
		return result, commitErr
	}
	return result, err
}

// retryBusyDatabase repeats one coordinator step while SQLite refuses it for a moment. A busy database
// says nothing about the Loop, so it must not end the run.
func retryBusyDatabase(ctx context.Context, step func() error) error {
	delay := coordinatorBusyRetryDelay
	for attempt := 1; ; attempt++ {
		err := step()
		if err == nil || attempt >= coordinatorBusyAttempts || !databaseBusy(err) {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(err, context.Cause(ctx))
		case <-timer.C:
		}
		delay *= 2
	}
}

func databaseBusy(err error) bool {
	if _, contended := errors.AsType[*storepkg.WriteContentionError](err); contended {
		return true
	}
	return storepkg.IsSQLiteBusy(err)
}

func (r *CoordinatorExecutor) fail(
	ctx context.Context,
	fence execution.Fence,
	started execution.Lease,
	principal actor.Context,
	usage *coordinatorUsage,
	cause error,
) (*execution.TerminalState, error) {
	failure := execution.SafeCoordinatorFailure(cause)
	failure.TokensUsed = usage.tokens.Load()
	failure.At = r.now().UTC()
	state, err := r.executions.Fail(ctx, fence, failure, principal)
	var publicationErr error
	if state != nil && r.publication != nil {
		publicationErr = r.publication.PublishLoopCoordinator(
			ctx,
			started,
			&CoordinatorCompletionResult{
				Execution: execution.Execution{ID: state.ExecutionID, Status: execution.StatusFailed},
				LoopRunID: fence.RunID,
			},
			principal,
		)
	}
	return state, errors.Join(
		fmt.Errorf("loop: coordinator execution %q failed: %w", fence.ExecutionID, cause),
		err,
		publicationErr,
	)
}

func (r *CoordinatorExecutor) applyEffects(
	ctx context.Context,
	plan CoordinatorCompletionPlan,
	principal actor.Context,
) error {
	var errs []error
	if len(plan.ParentCloses) != 0 || len(plan.LaneCancels) != 0 {
		if r.postCommit == nil {
			errs = append(errs, fmt.Errorf("%w: coordinator parent-close handler is required", ErrValidation))
		} else {
			errs = append(
				errs,
				r.postCommit.ApplyCoordinatorPostCommit(ctx, plan.ParentCloses, plan.LaneCancels, principal),
			)
		}
	}
	for _, timer := range plan.PostCommitTimers {
		if r.timers == nil {
			errs = append(errs, fmt.Errorf("%w: coordinator timer armer is required", ErrValidation))
			break
		}
		errs = append(errs, r.timers.ArmCoordinatorTimer(ctx, timer.Normalize(), principal))
	}
	return errors.Join(errs...)
}
