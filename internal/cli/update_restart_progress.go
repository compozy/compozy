package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// defaultRestartMigrationIdleTimeout bounds how long a migrating replacement may report no progress.
// Progress is written at least once per acknowledged migration batch, so a healthy upgrade advances
// far more often; there is deliberately no wall-clock cap while progress keeps advancing.
const defaultRestartMigrationIdleTimeout = 5 * time.Minute

// restartMigrationCountIdleFactor extends the idle window while a stage is still sizing its work.
const restartMigrationCountIdleFactor = 3

// restartProgressWatch tracks replacement migration progress across restart polling windows.
type restartProgressWatch struct {
	idleTimeout  time.Duration
	now          func() time.Time
	processAlive func(int) bool
	onProgress   func(contract.RestartProgress)
	// onStatus receives each new restart state. It is optional.
	onStatus func(contract.RestartOperationStatus)
	// acceptServing ends the wait at a replacement that serves reads. Nil waits until it is ready.
	acceptServing func(ctx context.Context, oldPID int) bool
	last          *contract.RestartProgress
	lastAdvance   time.Time
	lastStatus    contract.RestartOperationStatus
}

func newRestartProgressWatch(deps commandDeps, onProgress func(contract.RestartProgress)) *restartProgressWatch {
	now := deps.now
	if now == nil {
		now = time.Now
	}
	alive := deps.processAlive
	if alive == nil {
		alive = procutil.Alive
	}
	idle := deps.restartMigrationIdleTimeout
	if idle <= 0 {
		idle = defaultRestartMigrationIdleTimeout
	}
	return &restartProgressWatch{
		idleTimeout:  idle,
		now:          now,
		processAlive: alive,
		onProgress:   onProgress,
	}
}

// observe reports advancing progress and fails a migration that stopped advancing. The replacement
// clears progress once the migration and its trailing schema steps finish, so later boot work is
// never subject to this window. Measuring idleness on the observer's clock keeps a stale journal
// timestamp from failing a live upgrade.
func (w *restartProgressWatch) observe(status SettingsRestartStatusRecord) error {
	if w == nil {
		return nil
	}
	if status.Status != w.lastStatus {
		w.lastStatus = status.Status
		if w.onStatus != nil {
			w.onStatus(status.Status)
		}
	}
	if status.Progress == nil {
		return nil
	}
	progress := *status.Progress
	now := w.now()
	if w.last == nil || progress.Stage != w.last.Stage || progress.Completed != w.last.Completed ||
		progress.Total != w.last.Total {
		w.last = &progress
		w.lastAdvance = now
		if w.onProgress != nil {
			w.onProgress(progress)
		}
		return nil
	}
	if restartStageHasNoLimit(progress.Stage) && (status.NewPID <= 0 || w.processAlive(status.NewPID)) {
		return nil
	}
	idle := w.idleTimeout
	if progress.Total <= 0 {
		// Counting a large frozen table publishes no intermediate progress, so it gets a longer bound.
		idle *= restartMigrationCountIdleFactor
	}
	if now.Sub(w.lastAdvance) < idle {
		return nil
	}
	return &cliContextError{render: func(format OutputFormat) string {
		elapsed := idle.String()
		if format == OutputHuman {
			elapsed = humanDuration(elapsed)
		}
		return fmt.Sprintf(
			format.label("cli: daemon data upgrade %q stopped progressing at %s of %s rows for %s"),
			progress.Stage, format.number(progress.Completed), format.number(progress.Total), elapsed,
		)
	}}
}

// serves reports a replacement that the caller accepts before it is ready.
func (w *restartProgressWatch) serves(ctx context.Context, status SettingsRestartStatusRecord) bool {
	return w != nil && w.acceptServing != nil && status.Status == contract.RestartOperationStarting &&
		w.acceptServing(ctx, status.OldPID)
}

// restartStageHasNoLimit reports a stage without an idle window. A database upgrade reports no counts,
// and a session check is boot work after the upgrade.
func restartStageHasNoLimit(stage string) bool {
	return stage == globaldb.MigrationStageDatabaseUpgrade || stage == globaldb.MigrationStageSessionRecovery
}

// restartProgressPercent converts migration progress into a bounded whole percentage; an unknown
// total (still counting) reads as 0%.
func restartProgressPercent(progress contract.RestartProgress) int {
	if progress.Total <= 0 || progress.Completed <= 0 {
		return 0
	}
	if progress.Completed >= progress.Total {
		return 100
	}
	return int(progress.Completed * 100 / progress.Total)
}
