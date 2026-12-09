package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	loopActionRuntimeActorRef       = "loop-action"
	loopActionRuntimeOriginRef      = "daemon.loop-action"
	loopActionHeartbeatMaxInterval  = 5 * time.Minute
	loopActionRuntimeReasonEnqueued = "loop_execution_enqueued"
	loopActionRuntimeReasonRecover  = "recovery"
	loopActionRuntimeReasonKey      = "reason"
)

type loopActionExecutionService interface {
	Claim(context.Context, execution.ClaimRequest, actorpkg.Context) (*execution.Claim, error)
	StartAction(context.Context, execution.Fence, actorpkg.Context) (execution.Lease, error)
	BindSession(context.Context, execution.Fence, string) error
	Heartbeat(context.Context, execution.Fence, execution.Usage) (execution.Lease, error)
	ReserveSettlement(context.Context, execution.Fence, time.Time, actorpkg.Context) (func(), error)
	Complete(context.Context, execution.Fence, execution.Completion, actorpkg.Context) (*execution.TerminalState, error)
	Fail(context.Context, execution.Fence, execution.Failure, actorpkg.Context) (*execution.TerminalState, error)
}

var _ loopActionExecutionService = (*execution.Service)(nil)

type loopActionRuntimeStore interface {
	GetExecution(context.Context, string) (execution.Execution, error)
	ListExecutionsByStatus(context.Context, []execution.Status) ([]execution.Execution, error)
}

type loopActionRunner interface {
	ExecuteActionRun(context.Context, execution.Execution, actorpkg.Context) (execution.ActionResult, error)
	ActionRunTimeout(context.Context, execution.Execution) (time.Duration, bool, error)
}

type claimedLoopAction struct {
	exec  execution.Execution
	fence execution.Fence
}

type loopActionRuntime struct {
	executions loopActionExecutionService
	store      loopActionRuntimeStore
	runner     loopActionRunner
	sessions   loopActionSessionStatus
	logger     *slog.Logger
	now        func() time.Time

	root                      context.Context
	cancel                    context.CancelFunc
	sem                       chan struct{}
	spawnMu                   sync.Mutex
	wg                        sync.WaitGroup
	stopping                  atomic.Bool
	heartbeatInterval         func(time.Duration) time.Duration
	livenessPollInterval      func(time.Duration) time.Duration
	claimRetryInterval        time.Duration
	persistenceAttemptTimeout time.Duration
}

var _ loopExecutionEnqueuedObserver = (*loopActionRuntime)(nil)

const loopActionConcurrencyLimit = 64

func newLoopActionRuntime(
	store loopActionRuntimeStore,
	runner loopActionRunner,
	sessions loopActionSessionStatus,
	logger *slog.Logger,
	now func() time.Time,
	executions loopActionExecutionService,
) (*loopActionRuntime, error) {
	if executions == nil {
		return nil, errors.New("daemon: loop action runtime requires execution service")
	}
	if store == nil {
		return nil, errors.New("daemon: loop action runtime requires execution store")
	}
	if runner == nil {
		return nil, errors.New("daemon: loop action runtime requires coordinator runner")
	}
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	root, cancel := context.WithCancel(context.Background())
	return &loopActionRuntime{
		executions:           executions,
		store:                store,
		runner:               runner,
		sessions:             sessions,
		logger:               logger,
		now:                  now,
		root:                 root,
		cancel:               cancel,
		sem:                  make(chan struct{}, loopActionConcurrencyLimit),
		heartbeatInterval:    loopActionHeartbeatInterval,
		livenessPollInterval: loopActionLivenessPollInterval,
		claimRetryInterval:   loopActionClaimRetryInterval,
	}, nil
}

func (r *loopActionRuntime) OnLoopExecutionEnqueued(
	ctx context.Context,
	payload hookspkg.LoopExecutionEnqueuedPayload,
) error {
	if r == nil {
		return nil
	}
	actCtx, cancel := loopExecutionActivationContext(ctx)
	defer cancel()
	executionID := strings.TrimSpace(payload.ExecutionID)
	if executionID == "" {
		r.logError("daemon: loop action enqueue payload missing execution id", nil, &payload)
		return nil
	}
	exec, err := r.store.GetExecution(actCtx, executionID)
	if err != nil {
		r.logError("daemon: load loop action execution", err, &payload)
		return err
	}
	r.startQueuedRun(actCtx, &exec, loopActionRuntimeReasonEnqueued, &payload)
	return nil
}

func (r *loopActionRuntime) Recover(ctx context.Context) {
	if r == nil || ctx == nil {
		return
	}
	executions, err := r.store.ListExecutionsByStatus(ctx, []execution.Status{execution.StatusQueued})
	if err != nil {
		r.logError("daemon: list queued loop action executions", err, nil)
		return
	}
	for idx := range executions {
		exec := &executions[idx]
		if !isQueuedLoopActionExecution(exec) {
			continue
		}
		payload := loopActionPayload(exec)
		r.startQueuedRun(ctx, exec, loopActionRuntimeReasonRecover, &payload)
	}
}

func (r *loopActionRuntime) startQueuedRun(
	ctx context.Context,
	exec *execution.Execution,
	reason string,
	payload *hookspkg.LoopExecutionEnqueuedPayload,
) {
	if r == nil || exec == nil {
		return
	}
	snapshot := *exec
	var payloadCopy hookspkg.LoopExecutionEnqueuedPayload
	if payload != nil {
		payloadCopy = *payload
	}
	r.spawnMu.Lock()
	defer r.spawnMu.Unlock()
	if r.stopping.Load() {
		return
	}
	r.wg.Go(func() {
		// Preserve composition-root recovery admission while the runtime owns cancellation.
		runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		stop := context.AfterFunc(r.root, cancel)
		defer func() { stop(); cancel() }()
		if err := r.executeStartedRun(runCtx, &snapshot, reason); err != nil &&
			!errors.Is(err, context.Canceled) {
			r.logError("daemon: execute loop action run", err, &payloadCopy)
		}
	})
}

func (r *loopActionRuntime) executeQueuedRun(
	ctx context.Context,
	exec *execution.Execution,
	reason string,
) error {
	if !isQueuedLoopActionExecution(exec) {
		return nil
	}
	actor, err := actorpkg.DeriveDaemonContext(
		loopActionRuntimeActorRef,
		loopActionRuntimeOriginRef,
	)
	if err != nil {
		return err
	}
	policy, err := r.actionLivenessPolicyForRun(ctx, exec)
	if err != nil {
		return err
	}
	claimed, err := r.claimQueuedRun(ctx, exec, policy.leaseDuration, actor)
	if err != nil {
		if errors.Is(err, execution.ErrNoClaimableExecution) {
			return nil
		}
		return err
	}
	result, controlled, err := r.executeClaimedRun(
		ctx,
		claimed,
		actor,
		policy.leaseDuration,
		policy.actionTimeout,
		policy.timeoutReason,
		looppkg.WorkspaceID(claimed.exec.WorkspaceID),
		policy.silenceWindow,
		policy.deathStreakLimit,
	)
	if controlled {
		return err
	}
	return r.settleExecutedRun(ctx, claimed, actor, reason, result, err)
}

func (r *loopActionRuntime) claimQueuedRun(
	ctx context.Context,
	exec *execution.Execution,
	leaseDuration time.Duration,
	actor actorpkg.Context,
) (*claimedLoopAction, error) {
	var claim *execution.Claim
	err := retrySQLitePersistence(ctx, r.persistenceAttemptTimeout, func(attemptCtx context.Context) error {
		var claimErr error
		claim, claimErr = r.executions.Claim(attemptCtx, execution.ClaimRequest{
			Key:           exec.Key(),
			CellEpoch:     exec.CellEpoch,
			LeaseDuration: leaseDuration,
			At:            r.now().UTC(),
		}, actor)
		return claimErr
	})
	if err != nil {
		return nil, err
	}
	fence := execution.Fence{
		Key:        claim.Lease.Key,
		ClaimToken: claim.ClaimToken,
		CellEpoch:  claim.Lease.CellEpoch,
	}
	started := claim.Lease
	// Goal segments checkpoint their durable state in loop_goal_checkpoints and intentionally keep
	// loop_executions.session_id empty; leaving them claimed lets boot recovery requeue the same
	// generation instead of failing the segment and advancing to a fresh generation on restart.
	if exec.Kind.Normalize() != execution.KindGoalSegment {
		err = retrySQLitePersistence(ctx, r.persistenceAttemptTimeout, func(attemptCtx context.Context) error {
			var startErr error
			started, startErr = r.executions.StartAction(attemptCtx, fence, actor)
			return startErr
		})
		if err != nil {
			return nil, err
		}
	}
	active := *exec
	active.Status = started.Status
	active.ClaimedBy = started.ClaimedBy
	active.ClaimedAt = started.ClaimedAt
	active.LeaseUntil = started.LeaseUntil
	active.ClaimTokenHash = started.ClaimTokenHash
	return &claimedLoopAction{exec: active, fence: fence}, nil
}

func (r *loopActionRuntime) settleExecutedRun(
	ctx context.Context,
	claimed *claimedLoopAction,
	actor actorpkg.Context,
	reason string,
	result execution.ActionResult,
	err error,
) error {
	if err != nil && ctx.Err() != nil {
		return err
	}
	settleCtx, cancel := loopActionSettlementContext(ctx)
	defer cancel()
	settledAt := r.now().UTC()
	var release func()
	reserveErr := retrySQLitePersistence(
		settleCtx,
		r.persistenceAttemptTimeout,
		func(attemptCtx context.Context) error {
			var resErr error
			release, resErr = r.executions.ReserveSettlement(attemptCtx, claimed.fence, settledAt, actor)
			return resErr
		},
	)
	if reserveErr != nil {
		return errors.Join(err, reserveErr)
	}
	defer release()
	if err == nil {
		err = looppkg.ValidateActionRunResult(claimed.exec, result)
	}
	var stored []byte
	if err == nil {
		stored, err = result.StoredValue()
	}
	if err != nil {
		return r.failClaimedRun(settleCtx, claimed, actor, reason, result.TokensUsed, settledAt, err)
	}
	var completed *execution.TerminalState
	var completionErr error
	err = retrySQLitePersistence(settleCtx, r.persistenceAttemptTimeout, func(attemptCtx context.Context) error {
		completed, completionErr = r.executions.Complete(attemptCtx, claimed.fence, execution.Completion{
			Result:         stored,
			ControlPending: result.CoordinatorControl != nil,
			TokensUsed:     result.TokensUsed,
			At:             settledAt,
		}, actor)
		if completed != nil {
			return nil
		}
		return completionErr
	})
	if completed != nil {
		return completionErr
	}
	if err != nil && settleCtx.Err() == nil {
		return r.failClaimedRun(settleCtx, claimed, actor, reason, result.TokensUsed, settledAt, err)
	}
	return err
}

func (r *loopActionRuntime) failClaimedRun(
	ctx context.Context,
	claimed *claimedLoopAction,
	actor actorpkg.Context,
	reason string,
	tokensUsed int64,
	settledAt time.Time,
	cause error,
) error {
	if claimed == nil {
		return cause
	}
	metadata, err := marshalLoopActionFailureMetadata(reason, cause)
	if err != nil {
		return errors.Join(cause, err)
	}
	var failureErr error
	retryErr := retrySQLitePersistence(ctx, r.persistenceAttemptTimeout, func(settleCtx context.Context) error {
		failed, err := r.executions.Fail(settleCtx, claimed.fence, execution.Failure{
			Error:      cause.Error(),
			Metadata:   metadata,
			TokensUsed: tokensUsed,
			At:         settledAt,
		}, actor)
		failureErr = err
		if failed != nil {
			return nil
		}
		return err
	})
	return errors.Join(cause, failureErr, retryErr)
}

func (r *loopActionRuntime) shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.spawnMu.Lock()
	if r.stopping.CompareAndSwap(false, true) && r.cancel != nil {
		r.cancel()
	}
	r.spawnMu.Unlock()
	return r.wait(ctx)
}

func (r *loopActionRuntime) wait(ctx context.Context) error {
	if r == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("daemon: wait for loop action runtime: %w", ctx.Err())
	}
}

func isQueuedLoopActionExecution(exec *execution.Execution) bool {
	return exec != nil &&
		exec.Status.Normalize() == execution.StatusQueued &&
		exec.Kind.Normalize().IsAction() &&
		strings.TrimSpace(exec.LoopRunID) != ""
}

func loopActionPayload(exec *execution.Execution) hookspkg.LoopExecutionEnqueuedPayload {
	if exec == nil {
		return hookspkg.LoopExecutionEnqueuedPayload{}
	}
	return hookspkg.LoopExecutionEnqueuedPayload{
		LoopExecutionClaimContext: hookspkg.LoopExecutionClaimContext{
			ProfileID:   strings.TrimSpace(exec.ProfileID),
			WorkspaceID: strings.TrimSpace(exec.WorkspaceID),
			ExecutionID: strings.TrimSpace(exec.ID),
			LoopRunID:   strings.TrimSpace(exec.LoopRunID),
			Kind:        string(exec.Kind.Normalize()),
		},
	}
}

func (r *loopActionRuntime) logError(
	msg string,
	err error,
	payload *hookspkg.LoopExecutionEnqueuedPayload,
) {
	if r == nil || r.logger == nil {
		return
	}
	executionID := ""
	loopRunID := ""
	if payload != nil {
		executionID = strings.TrimSpace(payload.ExecutionID)
		loopRunID = strings.TrimSpace(payload.LoopRunID)
	}
	args := []any{
		daemonExecutionIDKey, executionID,
		daemonLoopRunIDKey, loopRunID,
	}
	if err != nil {
		args = append(args, "error", err)
	}
	r.logger.Error(msg, args...)
}

func (r *loopActionRuntime) String() string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("%s:%p", loopActionRuntimeActorRef, r)
}
