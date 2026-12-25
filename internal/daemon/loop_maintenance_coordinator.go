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
	started := 0
	for _, workspaceID := range workspaces {
		count, runErr := s.runLoopCoordinatorWorkspace(
			ctx,
			queue,
			execution.Scope{ReadScope: readScope, WorkspaceID: workspaceID},
			now,
			principal,
		)
		started += count
		if errors.Is(runErr, execution.ErrActiveCoordinatorLease) {
			return started, errors.Join(sweepErrs...)
		}
		if runErr != nil {
			return started, errors.Join(append(sweepErrs, runErr)...)
		}
	}
	s.coordinatorWait.ended()
	return started, errors.Join(sweepErrs...)
}

func (s loopMaintenanceSource) runLoopCoordinatorWorkspace(
	ctx context.Context,
	queue loopCoordinatorExecutionQueue,
	scope execution.Scope,
	now time.Time,
	principal actorpkg.Context,
) (int, error) {
	started := 0
	claimActor := principal
	claimActor.Actor.Ref = loopCoordinatorActorRef
	for range defaultLoopCoordinatorBackstopLimit {
		candidate, err := queue.NextQueuedLoopCoordinator(ctx, scope)
		if errors.Is(err, execution.ErrNoClaimableExecution) {
			return started, nil
		}
		if err != nil {
			return started, err
		}
		// The previous coordinator can run a gate that is longer than one lease. A claim with the
		// start time of the drain would then be expired, so the claim takes the time of the service.
		claim, err := s.executions.Claim(ctx, execution.ClaimRequest{
			Key:           candidate.Key,
			CellEpoch:     candidate.CellEpoch,
			LeaseDuration: execution.DefaultLeaseDuration,
		}, claimActor)
		if errors.Is(err, execution.ErrNoClaimableExecution) {
			return started, nil
		}
		if errors.Is(err, execution.ErrActiveCoordinatorLease) {
			s.coordinatorWait.blocked(ctx, candidate.Key, now)
		}
		if err != nil {
			return started, err
		}
		s.coordinatorWait.ended()
		settled, err := s.coordinators.Start(ctx, execution.Fence{
			Key:        claim.Lease.Key,
			CellEpoch:  claim.Lease.CellEpoch,
			ClaimToken: claim.ClaimToken,
		}, claimActor)
		if err != nil {
			if settled != nil && settled.Status == execution.StatusFailed &&
				errors.Is(err, looppkg.ErrExecutedDefinitionSnapshot) {
				continue
			}
			return started, err
		}
		started++
	}
	return started, nil
}
