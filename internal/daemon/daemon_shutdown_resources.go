package daemon

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// shutdownPersistentResources preserves replacement discovery after singleton ownership ends.
func (d *Daemon) shutdownPersistentResources(
	ctx context.Context,
	targets *shutdownTargets,
	terminal bool,
	errs *[]error,
) {
	// Flush pending tab activations on process exit while the layout store is open.
	if terminal || !targets.sessionShutdownIncomplete {
		if targets.viewPatches != nil {
			targets.viewPatches.CloseViewPatches()
		}
		if targets.windowManagers != nil {
			appendWrappedError(errs, "daemon: close window managers", targets.windowManagers.Close())
		}
	}
	if targets.sessionShutdownIncomplete {
		checkpointDatabaseAfterIncompleteShutdown(ctx, targets, errs)
		return
	}
	if targets.windowManagerStore != nil {
		appendWrappedError(errs, "daemon: close window-manager store", targets.windowManagerStore.Close())
	}
	if targets.marketplace != nil {
		appendWrappedError(errs, "daemon: shutdown marketplace", targets.marketplace.Shutdown(ctx))
	}
	if targets.lock != nil && !targets.lock.released.Load() {
		if err := RemoveInfo(targets.infoPath); err != nil {
			*errs = append(*errs, err)
		}
	}
	if !targets.operatorStop && !d.restartInProgress() {
		appendWrappedError(
			errs,
			"daemon: record clean exit",
			targets.recordExit(ctx, systemExit),
		)
	}
	if targets.registry != nil {
		appendWrappedError(errs, "daemon: close global database", targets.registry.Close(ctx))
	}
	if targets.lock != nil {
		if err := targets.lock.Release(); err != nil {
			*errs = append(*errs, err)
		}
	}
	if targets.closeLogger != nil {
		appendWrappedError(errs, "daemon: close logger", targets.closeLogger())
	}
}

// Logger cleanup can fail after the database closes and the singleton changes hands.
func (targets *shutdownTargets) recordExit(ctx context.Context, exit string) error {
	if targets.lock != nil && targets.lock.released.Load() {
		return nil
	}
	return targets.restartHistory.save(ctx, targets.registry, exit)
}

// walCheckpointSource exposes the open database of a registry that owns a write-ahead log.
type walCheckpointSource interface {
	DB() *sql.DB
}

// A writer still owns storage. Leave the connections open until a retry joins it or the process exits.
func checkpointDatabaseAfterIncompleteShutdown(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	if source, ok := targets.registry.(walCheckpointSource); ok {
		appendWrappedError(errs, "daemon: checkpoint global database", store.CheckpointPassive(ctx, source.DB()))
	}
}

func appendWrappedError(errs *[]error, prefix string, err error) {
	if errs == nil || err == nil {
		return
	}
	*errs = append(*errs, fmt.Errorf("%s: %w", prefix, err))
}
