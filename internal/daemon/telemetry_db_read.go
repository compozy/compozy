package daemon

import (
	"log/slog"

	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
)

func startSlowDiagnostics(
	cfg config.ObservabilitySlowConfig, status telemetry.Status, logger *slog.Logger, memory *runtimeMemoryMonitor,
) {
	store.SetSlowStatementThreshold(cfg.StatementThreshold)
	ginutil.SetSlowRequestThreshold(cfg.RequestThreshold)
	if status.State != telemetry.StateOK || !status.Metrics.Enabled {
		return
	}
	if memory != nil && memory.interval > 0 {
		err := telemetry.RegisterMemoryOwners(telemetry.Meter(telemetry.ScopeObserve), func() map[string]int64 {
			return memory.RuntimeMemorySnapshot().MemoryByOwner()
		})
		if err != nil {
			logger.Warn("daemon: memory gauges unavailable", "error", err)
		}
	}
	if err := telemetry.RegisterSQLiteCache(store.SQLiteCacheBytes); err != nil {
		logger.Warn("daemon: SQLite page cache metric unavailable")
	}
	record, err := telemetry.RegisterDBReadMetrics(telemetry.Meter(telemetry.ScopeStore), store.SQLitePoolWaits)
	if err != nil {
		logger.Warn("daemon: SQLite read metrics unavailable")
		return
	}
	store.SetStatementObserver(func(sample store.StatementObservation) {
		if sample.Read {
			record(sample.Database, sample.Duration)
		}
	})
}

func stopSlowDiagnostics() {
	store.SetStatementObserver(nil)
	store.SetSlowStatementThreshold(0)
	ginutil.SetSlowRequestThreshold(0)
}
