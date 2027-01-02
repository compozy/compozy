package daemon

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Recovery can commit the previous decision before the daemon loads hook bindings.
// The current boot cannot settle until it publishes readiness.
func (s *bootState) recoverRestartDecision(ctx context.Context, db *globaldb.GlobalDB, started, now time.Time) error {
	db.SetRestartSettlementSignal(func(ctx context.Context, result globaldb.RestartSettlement) {
		payload := restartObservation(ctx, s.logger, started, result)
		s.recoveredRestart = &payload
	})
	defer db.SetRestartSettlementSignal(nil)
	return db.RecoverRestartDecision(ctx, now)
}

func (s *bootState) attachRestartObserver(ctx context.Context) {
	db, ok := s.registry.(*globaldb.GlobalDB)
	if !ok {
		return
	}
	dispatcher, logger, started := s.hookDispatcher, s.logger, s.startedAt
	if logger == nil {
		logger = slog.Default()
	}
	dispatch := func(ctx context.Context, payload hooks.DaemonRestartSettledPayload) {
		if err := dispatcher.DispatchDaemonRestartSettled(ctx, payload); err != nil {
			logger.WarnContext(
				ctx,
				"daemon: cannot dispatch restart hook",
				"restart_id",
				payload.RestartID,
				"error",
				err,
			)
		}
	}
	db.SetRestartSettlementSignal(func(ctx context.Context, result globaldb.RestartSettlement) {
		dispatch(ctx, restartObservation(ctx, logger, started, result))
	})
	if s.recoveredRestart != nil {
		dispatch(ctx, *s.recoveredRestart)
		s.recoveredRestart = nil
	}
}

func restartObservation(
	ctx context.Context,
	logger *slog.Logger,
	started time.Time,
	result globaldb.RestartSettlement,
) hooks.DaemonRestartSettledPayload {
	if logger == nil {
		logger = slog.Default()
	}
	c := result.Counts
	logger.InfoContext(ctx, "daemon: restart settled", "restart_id", result.ID, "kind", result.Kind,
		"continued", c.Continued, "relaunched", c.Relaunched, "reopened", c.Reopened, "ended", c.Ended,
		"needs_you", c.NeedsYou, "pending", c.Pending, "live_terminals", result.LiveTerminals,
		"time_to_ready_ms", max(0, result.ReadyAt.Sub(started).Milliseconds()))
	return hooks.DaemonRestartSettledPayload{
		PayloadBase: hooks.PayloadBase{Event: hooks.HookDaemonRestartSettled, Timestamp: result.At},
		RestartID:   result.ID, Kind: result.Kind, Counts: hooks.DaemonRestartCounts(c),
	}
}

// RestartPaused reports only the published boot, including a pause without interrupted turns.
func (d *Daemon) RestartPaused() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restartHistory.Paused
}
