package globaldb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ execution.LoopRunLivenessReader = (*LoopRepo)(nil)

// ReconcileLoopCoordinatorsOnBoot re-enqueues missing coordinators and parked
// watch-events runs with durable cursor gaps.
func (g *LoopRepo) ReconcileLoopCoordinatorsOnBoot(
	ctx context.Context,
	origin actor.Origin,
	now time.Time,
) ([]execution.Execution, error) {
	if err := g.checkReady(ctx, "reconcile loop coordinators on boot"); err != nil {
		return nil, err
	}
	normalizedOrigin, err := normalizeLoopCoordinatorReconcileOrigin(origin)
	if err != nil {
		return nil, err
	}
	now = g.normalizeLoopCoordinatorReconcileTime(now)

	enqueued, err := g.reconcileLoopCoordinators(ctx, "", normalizedOrigin, now)
	if err != nil {
		return nil, err
	}
	watchEventsExecs, err := g.EnqueueWatchEventsGapWakes(ctx, normalizedOrigin, now)
	enqueued = append(enqueued, watchEventsExecs...)
	if err != nil && ctx.Err() != nil {
		return enqueued, err
	}
	if err != nil {
		// The Loop maintenance repeats this scan, so one broken subscription must not stop the daemon start.
		slog.WarnContext(ctx, "globaldb: watch-events gap scan failed on boot", "error", err)
	}
	return enqueued, nil
}

// ResumeProfileLoops repairs only the runs of the profile that became active.
func (g *LoopRepo) ResumeProfileLoops(ctx context.Context, profileID string) error {
	if err := g.checkReady(ctx, "resume profile loops"); err != nil {
		return err
	}
	if strings.TrimSpace(profileID) == "" {
		return fmt.Errorf("%w: profile_id is required", execution.ErrValidation)
	}
	_, err := g.reconcileLoopCoordinators(ctx, profileID, loopCoordinatorStartOrigin(), g.now())
	return err
}

func (g *LoopRepo) reconcileLoopCoordinators(
	ctx context.Context,
	profileID string,
	origin actor.Origin,
	now time.Time,
) ([]execution.Execution, error) {
	var enqueued []execution.Execution
	err := g.withImmediateTransaction(ctx, "reconcile loop coordinators", func(exec globalSQLExecutor) error {
		missing, err := loopRunsMissingActiveCoordinator(ctx, exec, profileID)
		if err != nil {
			return err
		}
		queued, err := queuedLoopRunsReadyForPromotion(ctx, exec, profileID)
		if err != nil {
			return err
		}
		enqueued = make([]execution.Execution, 0, len(missing)+len(queued))
		for _, candidate := range append(missing, queued...) {
			created, added, err := g.recoverLoopCandidate(ctx, exec, candidate, origin, now)
			if err != nil {
				return err
			}
			if added {
				enqueued = append(enqueued, created)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return enqueued, nil
}

// EnqueueLoopCoordinatorWake reserves a coordinator execution for one loop_run.
func (g *LoopRepo) EnqueueLoopCoordinatorWake(
	ctx context.Context,
	loopRunID string,
	idempotencyKey string,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	return g.enqueueLoopCoordinatorWakeWithID(ctx, loopRunID, "", idempotencyKey, origin, now)
}

func (g *LoopRepo) enqueueLoopCoordinatorWakeWithID(
	ctx context.Context,
	loopRunID string,
	executionID string,
	idempotencyKey string,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	if err := g.checkReady(ctx, "enqueue loop coordinator wake"); err != nil {
		return execution.Execution{}, false, err
	}
	trimmedLoopRunID := strings.TrimSpace(loopRunID)
	if trimmedLoopRunID == "" {
		return execution.Execution{}, false, fmt.Errorf("%w: loop_run_id is required", execution.ErrValidation)
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return execution.Execution{}, false, fmt.Errorf("%w: idempotency_key is required", execution.ErrValidation)
	}
	normalizedOrigin, err := normalizeLoopCoordinatorReconcileOrigin(origin)
	if err != nil {
		return execution.Execution{}, false, err
	}
	now = g.normalizeLoopCoordinatorReconcileTime(now)

	var (
		created execution.Execution
		added   bool
	)
	if err := g.withImmediateTransaction(
		ctx,
		"enqueue loop coordinator wake",
		func(exec globalSQLExecutor) error {
			current, err := getLoopRunByIDWithExecutor(ctx, exec, looppkg.RunID(trimmedLoopRunID))
			if err != nil {
				return err
			}
			openID, err := findOpenCoordinatorExecutionIDWithExecutor(ctx, exec, trimmedLoopRunID)
			if err != nil {
				return err
			}
			if openID != "" {
				created, err = getLoopExecutionByIDWithExecutor(ctx, exec, openID)
				return err
			}
			wakeKey := key
			if current.Status == looppkg.StatusWatching {
				if wakeKey, err = parkedLoopWakeKey(ctx, exec, trimmedLoopRunID, key); err != nil {
					return err
				}
			}
			created, added, err = g.reserveLoopCoordinatorExecutionWithExecutor(
				ctx, exec, current, normalizedOrigin, now, executionID, wakeKey,
			)
			return err
		},
	); err != nil {
		return execution.Execution{}, false, err
	}
	return created, added, nil
}

// parkedLoopWakeKey names one wake of a parked watch. The reservation of a key outlives its execution,
// so a key that names only the run and the node would refuse each later event of the same watch.
func parkedLoopWakeKey(
	ctx context.Context,
	exec globalSQLExecutor,
	loopRunID string,
	key string,
) (string, error) {
	var coordinators int64
	if err := exec.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM loop_executions WHERE loop_run_id = ? AND kind = 'coordinator'",
		loopRunID,
	).Scan(&coordinators); err != nil {
		return "", fmt.Errorf("store: count coordinator executions of loop run %q: %w", loopRunID, err)
	}
	return fmt.Sprintf("%s.%d", key, coordinators), nil
}

// PromoteOldestQueuedLoopRun promotes the FIFO queued run for one workspace/profile loop when no run is live.
func (g *LoopRepo) PromoteOldestQueuedLoopRun(
	ctx context.Context,
	workspaceID string,
	profileID string,
	loopName string,
	origin actor.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	if err := g.checkReady(ctx, "promote oldest queued loop run"); err != nil {
		return execution.Execution{}, false, err
	}
	normalizedOrigin, err := normalizeLoopCoordinatorReconcileOrigin(origin)
	if err != nil {
		return execution.Execution{}, false, err
	}
	now = g.normalizeLoopCoordinatorReconcileTime(now)

	var (
		created execution.Execution
		added   bool
	)
	if err := g.withImmediateTransaction(
		ctx,
		"promote oldest queued loop run",
		func(exec globalSQLExecutor) error {
			candidate, err := oldestQueuedLoopRunReadyForPromotion(
				ctx, exec, strings.TrimSpace(workspaceID), strings.TrimSpace(profileID), strings.TrimSpace(loopName),
			)
			if err != nil || candidate == nil {
				return err
			}
			created, added, err = g.promoteQueuedLoopCoordinator(ctx, exec, *candidate, normalizedOrigin, now)
			return err
		},
	); err != nil {
		return execution.Execution{}, false, err
	}
	return created, added, nil
}

func normalizeLoopCoordinatorReconcileOrigin(origin actor.Origin) (actor.Origin, error) {
	normalized := actor.Origin{
		Kind: origin.Kind.Normalize(),
		Ref:  strings.TrimSpace(origin.Ref),
	}
	if err := normalized.Validate("loop_coordinator_reconcile.origin"); err != nil {
		return actor.Origin{}, err
	}
	return normalized, nil
}

// CoordinatedLoopRunLive reports whether one Loop run still accepts coordinator work.
func (g *LoopRepo) CoordinatedLoopRunLive(ctx context.Context, loopRunID string) (bool, error) {
	trimmedLoopRunID := strings.TrimSpace(loopRunID)
	if trimmedLoopRunID == "" {
		return false, nil
	}
	run, err := g.GetLoopRunByID(ctx, looppkg.RunID(trimmedLoopRunID))
	if errors.Is(err, looppkg.ErrRunNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return run.Status.Live(), nil
}

// AdvanceLoopRunProgress updates last_progress_at for a non-terminal Loop run.
func (g *LoopRepo) AdvanceLoopRunProgress(ctx context.Context, loopRunID string, at time.Time) error {
	if err := g.checkReady(ctx, "advance loop run progress"); err != nil {
		return err
	}
	trimmedLoopRunID := strings.TrimSpace(loopRunID)
	if trimmedLoopRunID == "" {
		return nil
	}
	if at.IsZero() {
		at = g.now()
	}
	at = at.UTC()
	if err := g.executeWriteQuery(
		ctx,
		"globaldb.AdvanceLoopRunProgress",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			owner, err := queries.GetLoopRunByID(ctx, trimmedLoopRunID)
			if err != nil {
				return err
			}
			if looppkg.Status(owner.Status).Terminal() {
				return nil
			}
			return queries.AdvanceLoopRunProgress(ctx, sqlcgen.AdvanceLoopRunProgressParams{
				ProgressAt: at,
				ID:         trimmedLoopRunID,
			})
		},
	); err != nil {
		return fmt.Errorf("store: advance loop run %q progress: %w", trimmedLoopRunID, err)
	}
	return nil
}

func (g *LoopRepo) normalizeLoopCoordinatorReconcileTime(now time.Time) time.Time {
	if now.IsZero() {
		return g.now()
	}
	return now.UTC()
}
