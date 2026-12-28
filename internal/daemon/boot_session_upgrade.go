package daemon

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

const (
	minBootSessionWorkers = 4
	// maxBootSessionWorkers bounds memory: each worker can hold the largest transcript entry of a session.
	maxBootSessionWorkers = 12
)

// bootSessionWorkers bounds per-session boot work that has to open a session database. The work is
// CPU-bound and the daemon serves no reads yet, so it uses half of the available processors.
var bootSessionWorkers = bootSessionWorkerCount(runtime.GOMAXPROCS(0))

func bootSessionWorkerCount(processors int) int {
	return min(max(processors/2, minBootSessionWorkers), maxBootSessionWorkers)
}

type sessionDatabaseUpgrader interface {
	UpgradeSessionDatabase(context.Context, string) error
}

type sessionRewindReader interface {
	HasPendingRewind(context.Context, string) (bool, error)
}

type sessionRestartReader interface {
	RestartInterruptionSettled(context.Context, string) (bool, error)
}

type bootSessionUpgradeOutcome int

const (
	bootSessionUpgradeSkipped bootSessionUpgradeOutcome = iota
	bootSessionUpgradeUnchanged
	bootSessionUpgradeOpened
	bootSessionUpgradeDeferred
	bootSessionUpgradeRefused
)

// bootSessionProgress serializes the restart journal's counts of one stage across the worker pool.
// A nil progress reports nothing.
type bootSessionProgress struct {
	mu        sync.Mutex
	report    globaldb.MigrationProgressFunc
	stage     string
	total     int64
	completed int64
}

// startBootSessionProgress reports a stage with a fixed total. A pass without work reports nothing.
func startBootSessionProgress(
	report globaldb.MigrationProgressFunc, stage string, total int,
) *bootSessionProgress {
	if total == 0 {
		return nil
	}
	report.Report(globaldb.MigrationProgress{Stage: stage, Total: int64(total)})
	return &bootSessionProgress{report: report, stage: stage, total: int64(total)}
}

// finish clears the stage from the journal. Each stage calls it on every exit, so a later boot step
// never inherits its idle window.
func (p *bootSessionProgress) finish() {
	if p == nil {
		return
	}
	p.report.Report(globaldb.MigrationProgress{Stage: p.stage, Done: true})
}

// advance counts finished work. The last count is reported by the stage clearing instead.
func (p *bootSessionProgress) advance(count int64) {
	if p == nil || count <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.completed += count
	if p.completed >= p.total {
		return
	}
	p.report.Report(globaldb.MigrationProgress{Stage: p.stage, Completed: p.completed, Total: p.total})
}

// upgradeBootSessionDatabases verifies recovery candidates before serving. It hands idle histories
// to the storage worker. A first read can upgrade a history before the worker reaches it.
// The restart journal counts each decision and reports a fixed total across the worker pool.
// A session that cannot be opened is held back and its files stay unchanged: corruption, a missing or
// foreign database, an incompatible schema or a timeout of one session never stops the start.
func upgradeBootSessionDatabases(
	ctx context.Context,
	state *bootState,
	infos []*session.Info,
	progress globaldb.MigrationProgressFunc,
	watermarks *bootSessionWatermarks,
) ([]*session.Info, error) {
	upgrader, ok := state.sessions.(sessionDatabaseUpgrader)
	if !ok {
		return infos, nil
	}
	startedAt := time.Now()
	tracker := startBootSessionProgress(progress, globaldb.MigrationStageSessionHistoryUpgrade, len(infos))
	defer tracker.finish()

	refusals := make([]error, len(infos))
	outcomes, pending := planBootSessionUpgrades(infos, watermarks)
	pending = state.queueIdleUpgrades(infos, outcomes, pending, watermarks)
	tracker.advance(int64(len(infos) - len(pending)))

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(bootSessionWorkers)
	for _, index := range pending {
		if groupCtx.Err() != nil {
			break
		}
		info := infos[index]
		group.Go(func() error {
			return upgradeOneBootSession(
				groupCtx, state, upgrader, watermarks, tracker, info,
				&outcomes[index], &refusals[index],
			)
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("daemon: retained session database upgrade canceled: %w", err)
	}

	ready := make([]*session.Info, 0, len(infos))
	counts := make(map[bootSessionUpgradeOutcome]int, 4)
	for index, outcome := range outcomes {
		counts[outcome]++
		// A refused session leaves the set: its files stay untouched and the recovery holds
		// it for the operator, while the other sessions keep serving. A deferred session stays
		// in the set: the idle worker opens it later.
		if outcome != bootSessionUpgradeSkipped && outcome != bootSessionUpgradeRefused {
			ready = append(ready, infos[index])
		}
	}
	failures := bootSessionFailures(infos, refusals)
	// An unchanged session counts as readable, because its boot proof reads the database file.
	if err := sharedSessionStorageFailure(len(ready)-counts[bootSessionUpgradeDeferred], failures); err != nil {
		return nil, err
	}
	for index := range failures {
		state.holdSession(ctx, bootStepDatabaseUpgrade, failures[index])
	}
	// A refused session counts as ready-but-held: its files stay untouched and the recovery owns it.
	state.logger.InfoContext(ctx, "daemon: retained session databases ready",
		"sessions", len(infos),
		"unchanged_sessions", counts[bootSessionUpgradeUnchanged],
		"opened_sessions", counts[bootSessionUpgradeOpened],
		"deferred_sessions", counts[bootSessionUpgradeDeferred],
		"refused_sessions", counts[bootSessionUpgradeRefused],
		"failed_sessions", len(failures),
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return ready, nil
}

// upgradeOneBootSession opens one retained history and records its outcome. A refused or
// damaged session never stops the boot: the failure belongs to that session, and the
// recovery holds it for the operator. A cancellation ends the boot.
func upgradeOneBootSession(
	ctx context.Context,
	state *bootState,
	upgrader sessionDatabaseUpgrader,
	watermarks *bootSessionWatermarks,
	tracker *bootSessionProgress,
	info *session.Info,
	outcome *bootSessionUpgradeOutcome,
	refusal *error,
) error {
	opened, err := upgradeBootSessionDatabaseCause(ctx, state, upgrader, info)
	if err != nil {
		// A cancellation ends the boot; every other failure belongs to one session.
		if canceled := bootPassCanceled(ctx, err); canceled != nil {
			return fmt.Errorf("daemon: retained session database upgrade canceled: %w", canceled)
		}
	}
	if opened == bootSessionUpgradeRefused || err != nil {
		// A refused session keeps its files untouched, and the recovery holds it for the
		// operator with the cause the refusal named.
		*refusal = err
		*outcome = opened
		tracker.advance(1)
		return nil
	}
	*outcome = opened
	if opened == bootSessionUpgradeOpened {
		recordUpgradedBootSession(ctx, state, watermarks, info)
	}
	tracker.advance(1)
	return nil
}

// planBootSessionUpgrades finds the sessions without a current proof.
func planBootSessionUpgrades(
	infos []*session.Info,
	watermarks *bootSessionWatermarks,
) ([]bootSessionUpgradeOutcome, []int) {
	outcomes := make([]bootSessionUpgradeOutcome, len(infos))
	pending := make([]int, 0, len(infos))
	for index, info := range infos {
		switch {
		case info == nil || strings.TrimSpace(info.ID) == "":
		case watermarks.verified(info.ID):
			outcomes[index] = bootSessionUpgradeUnchanged
		default:
			pending = append(pending, index)
		}
	}
	return outcomes, pending
}

// recordUpgradedBootSession records what this boot proved about a session it opened. The recovery reads
// run here because the pool still holds the reader of the upgrade; recovery then opens only the
// sessions without that proof. A failed read is no proof, and recovery reports it.
func recordUpgradedBootSession(
	ctx context.Context,
	state *bootState,
	watermarks *bootSessionWatermarks,
	info *session.Info,
) {
	if watermarks == nil {
		return
	}
	before, stamped := watermarks.stamp(info.ID)
	rewindClear, restartSettled := false, false
	if reader, ok := state.sessions.(sessionRewindReader); ok && stamped {
		pending, err := reader.HasPendingRewind(ctx, info.ID)
		rewindClear = err == nil && !pending
	}
	// Only a session that a shutdown stopped is a candidate for the restart pass.
	if reader, ok := state.sessions.(sessionRestartReader); ok && stamped && info.StopReason == store.StopShutdown {
		settled, err := reader.RestartInterruptionSettled(ctx, info.ID)
		restartSettled = err == nil && settled
	}
	watermarks.recordVerified(info.ID)
	watermarks.recordRecoveryReads(info.ID, before, rewindClear, restartSettled)
}

// upgradeBootSessionDatabase opens one retained history. A refused open keeps the session and its
// files unchanged: corruption or a foreign database is the operator's diagnosis, not boot's.
func upgradeBootSessionDatabase(
	ctx context.Context,
	state *bootState,
	upgrader sessionDatabaseUpgrader,
	info *session.Info,
) (bootSessionUpgradeOutcome, error) {
	outcome, err := upgradeBootSessionDatabaseCause(ctx, state, upgrader, info)
	if outcome == bootSessionUpgradeRefused {
		// A refusal isolates the session: its files stay untouched and the caller records the
		// cause for the recovery.
		return outcome, nil
	}
	return outcome, err
}

// upgradeBootSessionDatabaseCause opens one retained history and names the cause of a refusal
// alongside its outcome.
func upgradeBootSessionDatabaseCause(
	ctx context.Context,
	_ *bootState,
	upgrader sessionDatabaseUpgrader,
	info *session.Info,
) (bootSessionUpgradeOutcome, error) {
	if err := ctx.Err(); err != nil {
		return bootSessionUpgradeSkipped, fmt.Errorf("daemon: retained session database upgrade canceled: %w", err)
	}
	err := upgrader.UpgradeSessionDatabase(ctx, info.ID)
	if err == nil {
		return bootSessionUpgradeOpened, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return bootSessionUpgradeSkipped,
			fmt.Errorf("daemon: retained session database upgrade canceled: %w", ctxErr)
	}
	// A cancellation ends the boot, even when the identity was refused too.
	if canceled := bootPassCanceled(ctx, err); canceled != nil {
		return bootSessionUpgradeSkipped, canceled
	}
	identityRefused := errors.Is(err, sessiondb.ErrSessionDBOwnerMismatch) ||
		errors.Is(err, sessiondb.ErrSessionDBOwnerMissing) ||
		errors.Is(err, sessiondb.ErrSessionDBFamilyChanged)
	corrupt := errors.Is(err, store.ErrSQLiteCorrupt)
	if (identityRefused || corrupt) &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		// The refusal keeps the session and its files untouched; the recovery holds it and
		// names the cause for the operator.
		return bootSessionUpgradeRefused, err
	}
	return bootSessionUpgradeSkipped, fmt.Errorf("daemon: upgrade retained session database %q: %w", info.ID, err)
}
