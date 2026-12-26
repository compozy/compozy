package daemon

import (
	"context"
	"errors"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

const loopCoordinatorActorRef = "loop-coordinator"

func (s loopMaintenanceSource) RunLoopCoordinatorBackstop(
	ctx context.Context,
	now time.Time,
	principal actorpkg.Context,
) (int, error) {
	// Watch-events gap scan isolates per-subscription errors and must not block due retries,
	// wait resumes, escalations, admission sweeps, or coordinator execution.
	var sweepErrs []error
	if err := s.enqueueWatchEventsGapWakes(ctx, principal.Origin, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if err := s.enqueueDueWatchPolls(ctx, principal.Origin, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if s.eventWaits != nil {
		if err := s.eventWaits.RecoverParkedEventWaits(ctx); err != nil {
			sweepErrs = append(sweepErrs, err)
		}
	}
	if err := s.enqueueDueLoopRetryWakes(ctx, principal.Origin, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if err := s.resumeDueLoopWaits(ctx, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if err := s.escalateDueLoopWaits(ctx, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if err := s.sweepLoopAdmissionClaims(ctx, now); err != nil {
		sweepErrs = append(sweepErrs, err)
	}
	if s.coordinatorBackstop != nil {
		started, err := s.coordinatorBackstop.RunLoopCoordinatorBackstop(ctx, now, principal)
		return started, errors.Join(append(sweepErrs, err)...)
	}
	queue, ok := s.store.(loopCoordinatorExecutionQueue)
	if !ok || s.executions == nil || s.coordinators == nil {
		missingErr := errors.New(
			"daemon: coordinator maintenance requires execution queue and claim service",
		)
		return 0, errors.Join(append(sweepErrs, missingErr)...)
	}
	readScope := actorpkg.ReadScope{AllProfiles: true}
	workspaces, err := queue.ListQueuedLoopCoordinatorWorkspaces(ctx, readScope)
	if err != nil {
		return 0, errors.Join(append(sweepErrs, err)...)
	}
	var batch coordinatorBatch
	if s.coordinatorConcurrency > 1 {
		batch.results = make(chan coordinatorResult, s.coordinatorConcurrency)
	}
	for _, workspaceID := range workspaces {
		runErr := s.runLoopCoordinatorWorkspace(
			ctx,
			queue,
			execution.Scope{ReadScope: readScope, WorkspaceID: workspaceID},
			now,
			principal, &batch,
		)
		if errors.Is(runErr, execution.ErrActiveCoordinatorLease) {
			return batch.join(errors.Join(sweepErrs...))
		}
		if runErr != nil {
			return batch.join(errors.Join(append(sweepErrs, runErr)...))
		}
	}
	s.coordinatorWait.ended()
	return batch.join(errors.Join(sweepErrs...))
}

func (s loopMaintenanceSource) runLoopCoordinatorWorkspace(
	ctx context.Context,
	queue loopCoordinatorExecutionQueue,
	scope execution.Scope,
	now time.Time,
	principal actorpkg.Context,
	batch *coordinatorBatch,
) error {
	claimActor := principal
	claimActor.Actor.Ref = loopCoordinatorActorRef
	for range defaultLoopCoordinatorBackstopLimit {
		if err := batch.waitForSlot(ctx); err != nil {
			return err
		}
		candidate, err := queue.NextQueuedLoopCoordinator(ctx, scope)
		if errors.Is(err, execution.ErrNoClaimableExecution) {
			return nil
		}
		if err != nil {
			return err
		}
		// The previous coordinator can run a gate that is longer than one lease. A claim with the
		// start time of the drain would then be expired, so the claim takes the time of the service.
		claim, err := s.executions.Claim(ctx, execution.ClaimRequest{
			Key:           candidate.Key,
			CellEpoch:     candidate.CellEpoch,
			LeaseDuration: execution.DefaultLeaseDuration,
		}, claimActor)
		if errors.Is(err, execution.ErrNoClaimableExecution) {
			return nil
		}
		if errors.Is(err, execution.ErrActiveCoordinatorLease) {
			s.coordinatorWait.blocked(ctx, candidate.Key, now)
		}
		if err != nil {
			return err
		}
		s.coordinatorWait.ended()
		fence := execution.Fence{Key: claim.Lease.Key, CellEpoch: claim.Lease.CellEpoch, ClaimToken: claim.ClaimToken}
		start := func() coordinatorResult {
			settled, err := s.coordinators.Start(ctx, fence, claimActor)
			if err != nil && settled != nil && settled.Status == execution.StatusFailed &&
				errors.Is(err, looppkg.ErrExecutedDefinitionSnapshot) {
				return coordinatorResult{}
			}
			return coordinatorResult{started: err == nil, err: err}
		}
		if batch.results == nil {
			if err := batch.record(start()); err != nil {
				return err
			}
		} else {
			batch.pending++
			go func() { batch.results <- start() }()
		}
	}
	return nil
}

// Each drain joins all claims before it releases its context. A gate can block one slot only.
type coordinatorBatch struct {
	results  chan coordinatorResult
	pending  int
	started  int
	failures []error
}

type coordinatorResult struct {
	started bool
	err     error
}

// Wait before reading the next candidate when all slots are busy. The first completion
// makes room even when another coordinator is still inside a slow gate.
func (b *coordinatorBatch) waitForSlot(ctx context.Context) error {
	if b.results == nil || b.pending < cap(b.results) {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case result := <-b.results:
		b.pending--
		// A failed start belongs to its run. Report it after the remaining claims finish.
		if err := b.record(result); err != nil {
			b.failures = append(b.failures, err)
		}
		return ctx.Err()
	}
}

func (b *coordinatorBatch) record(result coordinatorResult) error {
	if result.started {
		b.started++
	}
	return result.err
}

func (b *coordinatorBatch) join(err error) (int, error) {
	for range b.pending {
		err = errors.Join(err, b.record(<-b.results))
	}
	return b.started, errors.Join(append(b.failures, err)...)
}
