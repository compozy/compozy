package execution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

// ErrCoordinatorInterrupted identifies coordinator work stopped because its Loop run left the live set.
var ErrCoordinatorInterrupted = errors.New("execution: coordinator run interrupted")

// errCoordinatorLeaseLost identifies coordinator work stopped because its claim no longer holds the run.
var errCoordinatorLeaseLost = errors.New("execution: coordinator lease lost")

// LoopRunLivenessReader reports whether a Loop run still accepts coordinator work. The execution
// service consumes it as an optional store capability, so a service without a Loop-owning store
// keeps its in-process behavior.
type LoopRunLivenessReader interface {
	CoordinatedLoopRunLive(ctx context.Context, loopRunID string) (bool, error)
}

type coordinatorExecutionContextKey struct{}

// CoordinatorIdentity identifies one claimed evaluation without exposing its bearer token.
type CoordinatorIdentity struct {
	ExecutionID  string
	LoopRunID    string
	EvaluationID string
}

// CoordinatorExecution returns the current evaluation's process ownership identity.
func CoordinatorExecution(ctx context.Context) (CoordinatorIdentity, bool) {
	identity, ok := ctx.Value(coordinatorExecutionContextKey{}).(CoordinatorIdentity)
	return identity, ok
}

type inFlightCoordinator struct {
	loopRunID string
	claimHash string
	cancel    context.CancelCauseFunc
	done      <-chan struct{}
}

// coordinatorEvaluationKey identifies one in-flight coordinator evaluation. The key must be unique
// per evaluation, not per execution ID: an expired lease requeues the same execution ID, so a
// replacement can start while the superseded attempt is still returning.
type coordinatorEvaluationKey struct {
	executionID string
	seq         uint64
}

// InterruptLoopCoordinatorRuns cancels every in-flight coordinator evaluation for one Loop run and
// reports how many were interrupted, including a replacement that runs alongside a superseded
// attempt whose lease already expired. Subprocesses started under that evaluation observe the
// cancellation through their execution context, so a canceled Run cannot leave a gate command
// running against its workspace.
func (s *Service) InterruptLoopCoordinatorRuns(loopRunID string, reason string) int {
	loopRunID = strings.TrimSpace(loopRunID)
	if s == nil || loopRunID == "" {
		return 0
	}
	cause := fmt.Errorf("%w: loop run %q: %s", ErrCoordinatorInterrupted, loopRunID, coordinatorInterruptReason(reason))
	s.coordinatorMu.Lock()
	defer s.coordinatorMu.Unlock()
	interrupted := 0
	for _, inFlight := range s.inFlightCoordinators {
		if inFlight.loopRunID != loopRunID {
			continue
		}
		inFlight.cancel(cause)
		interrupted++
	}
	return interrupted
}

func coordinatorInterruptReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "coordinator evaluation interrupted"
	}
	return reason
}

// RunWithCoordinatorLease executes evaluate under a verified, continuously heartbeated
// coordinator lease so the lease backstop cannot dispatch a second attempt while long gate
// commands run, and any interruption or lease loss cancels the evaluation context immediately.
func (s *Service) RunWithCoordinatorLease(
	ctx context.Context,
	fence Fence,
	started Lease,
	principal actor.Context,
	evaluate func(context.Context) error,
) error {
	fence, err := fence.Normalize()
	if err != nil {
		return err
	}
	if err := requireSettlementAuthority(principal); err != nil {
		return err
	}
	if evaluate == nil {
		return fmt.Errorf("%w: coordinator evaluation callback is required", ErrValidation)
	}
	execCtx, cancel := context.WithCancelCause(ctx)
	key, unregister := s.registerInFlightCoordinator(started, cancel)
	execCtx = context.WithValue(execCtx, coordinatorExecutionContextKey{}, CoordinatorIdentity{
		ExecutionID:  started.ExecutionID,
		LoopRunID:    started.RunID,
		EvaluationID: fmt.Sprintf("%s:%d", key.executionID, key.seq),
	})
	var confirmedDeadline atomic.Int64
	confirmedDeadline.Store(started.LeaseUntil.UnixNano())
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		s.watchCoordinatorLease(execCtx, cancel, started, &confirmedDeadline)
	}()
	defer func() {
		cancel(nil)
		<-watchDone
	}()
	// Cancellation can commit between the claim and the registration above, when the sweep had no
	// entry to interrupt. A registered evaluation therefore re-reads the Loop run before doing any
	// work, so it cannot start a gate command for a canceled Run.
	if !s.loopRunAcceptsCoordinator(execCtx, started.RunID) {
		unregister()
		cancel(nil)
		return fmt.Errorf(
			"%w: loop run %q is no longer running",
			ErrCoordinatorInterrupted,
			strings.TrimSpace(started.RunID),
		)
	}
	now := s.now().UTC()
	firstDue := now.Add(coordinatorFirstHeartbeatDelay(
		coordinatorHeartbeatInterval(coordinatorLeaseDuration(started)), started.LeaseUntil, now,
	))
	heartbeatDone := make(chan error, 1)
	go func() {
		heartbeatDone <- s.heartbeatCoordinatorLease(execCtx, cancel, fence, started, &confirmedDeadline, firstDue)
	}()
	runErr := s.evaluateClaimedCoordinator(execCtx, key, fence, started, evaluate)
	unregister()
	// An interruption or a lost claim invalidates whatever the evaluator computed under it.
	interruption := context.Cause(execCtx)
	cancel(nil)
	heartbeatErr := <-heartbeatDone
	if runErr == nil && heartbeatErr == nil {
		// Completion fences transactionally as well; transient reads do not fail a healthy gate.
		if err := s.checkCoordinatorClaim(ctx, fence); CoordinatorLeaseLost(err) {
			heartbeatErr = err
		}
	}
	return coordinatorEvaluationOutcome(runErr, interruption, heartbeatErr)
}

func (s *Service) evaluateClaimedCoordinator(
	ctx context.Context,
	key coordinatorEvaluationKey,
	fence Fence,
	started Lease,
	evaluate func(context.Context) error,
) error {
	// The heartbeat already runs before synchronous ownership admission.
	if err := s.checkCoordinatorClaim(ctx, fence); err != nil {
		return err
	}
	if err := s.retireSupersededCoordinators(ctx, key, started); err != nil {
		return err
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return evaluate(ctx)
}

// coordinatorEvaluationOutcome discards work computed under an interruption or a lost claim. The
// heartbeat's own lease-loss error is joined in because the evaluator can finish first: the
// wrapper's cancel(nil) then sets the cause, so the heartbeat's later cancel cannot record the loss.
func coordinatorEvaluationOutcome(runErr error, interruption error, heartbeatErr error) error {
	switch {
	case interruption == nil:
		interruption = heartbeatErr
	case heartbeatErr == nil || errors.Is(interruption, heartbeatErr):
		// The heartbeat's own cancel already recorded this loss; a second copy only repeats it.
	default:
		interruption = errors.Join(interruption, heartbeatErr)
	}
	if interruption != nil {
		return errors.Join(interruption, runErr)
	}
	return runErr
}

// loopRunAcceptsCoordinator re-reads Loop-run liveness through the optional store capability. A read
// failure leaves the evaluation running, because the renewed claim stays the ownership proof.
func (s *Service) loopRunAcceptsCoordinator(ctx context.Context, loopRunID string) bool {
	loopRunID = strings.TrimSpace(loopRunID)
	if s.liveness == nil || loopRunID == "" {
		return true
	}
	live, err := s.liveness.CoordinatedLoopRunLive(ctx, loopRunID)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.WarnContext(
				ctx,
				"execution: re-read loop run liveness for coordinator",
				"loop_run_id", loopRunID,
				"error", err,
			)
		}
		return true
	}
	return live
}

func (s *Service) registerInFlightCoordinator(
	started Lease,
	cancel context.CancelCauseFunc,
) (coordinatorEvaluationKey, func()) {
	executionID := strings.TrimSpace(started.ExecutionID)
	s.coordinatorMu.Lock()
	if s.inFlightCoordinators == nil {
		s.inFlightCoordinators = make(map[coordinatorEvaluationKey]inFlightCoordinator)
	}
	s.coordinatorSeq++
	key := coordinatorEvaluationKey{executionID: executionID, seq: s.coordinatorSeq}
	done := make(chan struct{})
	s.inFlightCoordinators[key] = inFlightCoordinator{
		loopRunID: strings.TrimSpace(started.RunID),
		claimHash: started.ClaimTokenHash,
		cancel:    cancel,
		done:      done,
	}
	s.coordinatorMu.Unlock()
	// Unregistering deletes only this evaluation's key. A replacement registered for the same
	// execution ID while this evaluation finishes therefore stays reachable for interruption.
	return key, sync.OnceFunc(func() {
		s.coordinatorMu.Lock()
		delete(s.inFlightCoordinators, key)
		close(done)
		s.coordinatorMu.Unlock()
	})
}

// heartbeatCoordinatorLease renews the claim at a third of its lease duration. A lost claim
// cancels the evaluation through its cancel cause and is also returned, so the caller keeps the
// loss even when the evaluation finishes first. A transient renewal failure is retried well before
// the lease expires; only a claim the store rejects stops the evaluation.
func (s *Service) heartbeatCoordinatorLease(
	ctx context.Context,
	cancel context.CancelCauseFunc,
	fence Fence,
	started Lease,
	confirmedDeadline *atomic.Int64,
	firstDue time.Time,
) error {
	leaseDuration := coordinatorLeaseDuration(started)
	interval := coordinatorHeartbeatInterval(leaseDuration)
	confirmedUntil := started.LeaseUntil
	firstDelay := max(firstDue.Sub(s.now().UTC()), time.Millisecond)
	poll := s.coordinatorPollInterval(interval, firstDelay)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	next := firstDue
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			err := s.checkCoordinatorClaim(ctx, fence)
			if err == nil && !s.loopRunAcceptsCoordinator(ctx, started.RunID) {
				err = ErrCoordinatorInterrupted
			}
			if CoordinatorLeaseLost(err) {
				return failCoordinatorLeaseLost(cancel, started.ExecutionID, err)
			}
			if errors.Is(err, ErrCoordinatorInterrupted) {
				cancel(err)
				return err
			}
			if ctx.Err() != nil {
				return nil
			}
			now := s.now().UTC()
			if err == nil && !now.Before(next) {
				renewed, renewErr := s.Heartbeat(ctx, fence, Usage{LeaseDuration: leaseDuration})
				err = renewErr
				if CoordinatorLeaseLost(err) {
					return failCoordinatorLeaseLost(cancel, started.ExecutionID, err)
				}
				if ctx.Err() != nil {
					return nil
				}
				delay, _ := coordinatorHeartbeatStep(interval, err)
				next = now.Add(delay)
				if err == nil {
					confirmedUntil = renewed.LeaseUntil
					confirmedDeadline.Store(confirmedUntil.UnixNano())
					poll = s.coordinatorPollInterval(interval, interval)
					ticker.Reset(poll)
				}
			}
			if err != nil {
				s.logger.WarnContext(
					ctx,
					"execution: observe or renew coordinator lease",
					"execution_id", started.ExecutionID,
					"error", err,
				)
			}
			// Generic storage failures must not leave shell work alive beyond the last
			// confirmed claim. Re-read the clock after I/O, which may have stalled.
			if !s.now().UTC().Add(poll).Before(confirmedUntil) {
				leaseErr := fmt.Errorf("%w: %w", errCoordinatorLeaseLost, errors.Join(ErrLeaseExpired, err))
				cancel(leaseErr)
				return leaseErr
			}
		}
	}
}

func failCoordinatorLeaseLost(cancel context.CancelCauseFunc, executionID string, err error) error {
	leaseErr := fmt.Errorf(
		"%w: coordinator execution %q: %w",
		errCoordinatorLeaseLost,
		executionID,
		err,
	)
	cancel(leaseErr)
	return leaseErr
}

func (s *Service) checkCoordinatorClaim(ctx context.Context, fence Fence) error {
	current, err := s.store.ReadExecutionLease(ctx, fence.Key)
	if err != nil {
		return err
	}
	if !actor.VerifyClaimToken(fence.ClaimToken, current.ClaimTokenHash) || current.Status != StatusRunning {
		return ErrInvalidClaimToken
	}
	if !current.LeaseUntil.After(s.now().UTC()) {
		return ErrLeaseExpired
	}
	return nil
}

// CoordinatorLeaseLost reports whether err indicates the coordinator no longer owns its claim.
func CoordinatorLeaseLost(err error) bool {
	return errors.Is(err, errCoordinatorLeaseLost) ||
		errors.Is(err, ErrInvalidClaimToken) ||
		errors.Is(err, ErrLeaseExpired) ||
		errors.Is(err, ErrInvalidStatusTransition) ||
		errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrConflict)
}

func coordinatorLeaseDuration(started Lease) time.Duration {
	since := started.HeartbeatAt
	if since.IsZero() {
		since = started.ClaimedAt
	}
	if !since.IsZero() && started.LeaseUntil.After(since) {
		return min(started.LeaseUntil.Sub(since), MaxLeaseDuration)
	}
	return DefaultLeaseDuration
}

func coordinatorHeartbeatInterval(leaseDuration time.Duration) time.Duration {
	return max(leaseDuration/3, time.Millisecond)
}

// coordinatorFirstHeartbeatDelay keeps the first renewal inside the claimed lease. The transitions
// before execution can consume part of the lease before the heartbeat starts, so the
// first wait uses at most one third of what remains; later renewals keep the steady cadence.
func coordinatorFirstHeartbeatDelay(interval time.Duration, leaseUntil time.Time, now time.Time) time.Duration {
	const minimumDelay = time.Millisecond
	if interval <= 0 {
		return minimumDelay
	}
	if leaseUntil.IsZero() || now.IsZero() {
		return interval
	}
	remaining := leaseUntil.Sub(now.UTC())
	if remaining < minimumDelay {
		return minimumDelay
	}
	return max(min(remaining/3, interval), minimumDelay)
}

// coordinatorHeartbeatRetryInterval keeps a failed renewal inside the same lease window instead of
// waiting a full heartbeat interval, which would let the claim expire after two failures.
func coordinatorHeartbeatRetryInterval(interval time.Duration) time.Duration {
	return max(interval/3, time.Millisecond)
}

// coordinatorHeartbeatStep decides when the next renewal runs. A claim the store rejects stops the
// heartbeat; any other failure retries inside the lease window so a transient error cannot let the
// claim expire and hand the run to a second attempt.
func coordinatorHeartbeatStep(interval time.Duration, err error) (time.Duration, bool) {
	switch {
	case CoordinatorLeaseLost(err):
		return 0, true
	case err != nil:
		return coordinatorHeartbeatRetryInterval(interval), false
	default:
		return interval, false
	}
}

// watchCoordinatorLease is independent of storage admission. A stalled read or write
// cannot prevent execution cancellation at the last confirmed ownership deadline.
func (s *Service) watchCoordinatorLease(
	ctx context.Context,
	cancel context.CancelCauseFunc,
	started Lease,
	confirmed *atomic.Int64,
) {
	interval := coordinatorHeartbeatInterval(coordinatorLeaseDuration(started))
	first := coordinatorFirstHeartbeatDelay(interval, started.LeaseUntil, s.now().UTC())
	poll := s.coordinatorPollInterval(interval, first)
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.now().UTC().Add(poll).Before(time.Unix(0, confirmed.Load())) {
				cancel(fmt.Errorf("%w: %w", errCoordinatorLeaseLost, ErrLeaseExpired))
				return
			}
			poll = s.coordinatorPollInterval(interval, time.Unix(0, confirmed.Load()).Sub(s.now().UTC())/3)
			ticker.Reset(poll)
		}
	}
}

func (s *Service) coordinatorPollInterval(interval, firstDelay time.Duration) time.Duration {
	ceiling := s.coordinatorPollMax
	if ceiling <= 0 {
		ceiling = time.Second
	}
	return max(min(interval/3, ceiling, firstDelay), time.Millisecond)
}

// Called only after verifying this evaluation's claim. Capture exact older keys,
// never interrupt by the shared execution ID: a late old caller must not hit a replacement.
func (s *Service) retireSupersededCoordinators(
	ctx context.Context,
	current coordinatorEvaluationKey,
	started Lease,
) error {
	var pending []<-chan struct{}
	s.coordinatorMu.Lock()
	for key, evaluation := range s.inFlightCoordinators {
		if key.executionID != current.executionID ||
			key.seq >= current.seq ||
			evaluation.claimHash == started.ClaimTokenHash {
			continue
		}
		evaluation.cancel(fmt.Errorf("%w: %w", errCoordinatorLeaseLost, ErrInvalidClaimToken))
		pending = append(pending, evaluation.done)
	}
	s.coordinatorMu.Unlock()
	for _, done := range pending {
		select {
		case <-done:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	return nil
}
