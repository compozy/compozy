package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

const (
	runtimeMemoryPhaseBaseline       = "baseline"
	runtimeMemoryPhasePeriodic       = "periodic"
	runtimeMemoryPhaseShutdown       = "shutdown"
	runtimeMemoryPhaseDisabled       = "disabled"
	runtimeMemoryResidentKindCurrent = "current"
)

// residentMemory is the memory that the system counts for this process. peakBytes is the highest
// value since the process started.
type residentMemory struct {
	bytes     uint64
	peakBytes uint64
	kind      string
}

type residentMemoryCollector func() (residentMemory, error)

type runtimeMemoryTicker interface {
	C() <-chan time.Time
	Stop()
}

type runtimeMemoryMonitorOptions struct {
	now            func() time.Time
	residentMemory residentMemoryCollector
	newTicker      func(time.Duration) runtimeMemoryTicker
	report         func(doctor.RuntimeMemorySnapshot)
	releaseMemory  func()
}

type sessionMemorySource interface {
	SessionRowsMemory() (count, bytes int64)
	HistoryCacheBytes() int64
}

var _ sessionMemorySource = (*session.Manager)(nil)

type runtimeMemoryMonitor struct {
	interval  time.Duration
	startedAt time.Time
	logger    *slog.Logger
	opts      runtimeMemoryMonitorOptions

	mu       sync.RWMutex
	snapshot doctor.RuntimeMemorySnapshot
	sessions sessionMemorySource
	hosted   *mcp.HostedService
	cancel   context.CancelFunc
	done     chan struct{}
	started  bool
	// Only the monitor loop changes the pressure window.
	pressureAt, lastRelease time.Time
}

var _ doctor.RuntimeMemorySnapshotSource = (*runtimeMemoryMonitor)(nil)

func newRuntimeMemoryMonitor(
	interval time.Duration,
	startedAt time.Time,
	logger *slog.Logger,
	options ...func(*runtimeMemoryMonitorOptions),
) *runtimeMemoryMonitor {
	opts := runtimeMemoryMonitorOptions{
		now:            time.Now,
		residentMemory: collectResidentMemory,
		releaseMemory:  debug.FreeOSMemory,
		newTicker: func(interval time.Duration) runtimeMemoryTicker {
			return wallClockMemoryTicker{Ticker: time.NewTicker(interval)}
		},
	}
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	monitor := &runtimeMemoryMonitor{
		interval:  interval,
		startedAt: startedAt.UTC(),
		logger:    logger,
		opts:      opts,
	}
	if monitor.opts.report == nil {
		monitor.opts.report = monitor.logSnapshot
	}
	return monitor
}

func (m *runtimeMemoryMonitor) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("daemon: runtime memory monitor context is required")
	}
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return errors.New("daemon: runtime memory monitor already started")
	}
	m.started = true
	if m.interval == 0 {
		m.snapshot = doctor.RuntimeMemorySnapshot{Phase: runtimeMemoryPhaseDisabled}
		m.mu.Unlock()
		return nil
	}
	if m.interval < 0 {
		m.mu.Unlock()
		return fmt.Errorf("daemon: runtime memory monitor interval must be zero or positive: %s", m.interval)
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()

	m.capture(runtimeMemoryPhaseBaseline, true)
	ticker := m.opts.newTicker(m.interval)
	go m.run(runCtx, ticker, done)
	return nil
}

func (m *runtimeMemoryMonitor) RuntimeMemorySnapshot() doctor.RuntimeMemorySnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot
}

// The baseline precedes session startup. Publish both sources before the next observation.
func (m *runtimeMemoryMonitor) bindSessionMemory(sessions SessionManager, hosted *mcp.HostedService) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if source, ok := sessions.(sessionMemorySource); ok {
		m.sessions = source
	} else {
		m.sessions = nil
	}
	m.hosted = hosted
}

func (m *runtimeMemoryMonitor) captureOwners(snapshot *doctor.RuntimeMemorySnapshot) {
	m.mu.RLock()
	sessions, hosted := m.sessions, m.hosted
	m.mu.RUnlock()
	snapshot.SQLiteCacheBytes = store.SQLiteCacheBytes()
	snapshot.ToolCatalogs, snapshot.ToolCatalogBytes = toolcatalog.Memory()
	if sessions != nil {
		snapshot.SessionRows, snapshot.SessionRowsBytes = sessions.SessionRowsMemory()
		snapshot.HistoryCacheBytes = sessions.HistoryCacheBytes()
	}
	if hosted != nil {
		snapshot.HostedSessionsHTTP, snapshot.HostedSessionsStdio = hosted.HostedSessionCounts()
	}
}

func (m *runtimeMemoryMonitor) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("daemon: runtime memory monitor shutdown context is required")
	}
	m.mu.RLock()
	started := m.started
	cancel := m.cancel
	done := m.done
	m.mu.RUnlock()
	if !started || cancel == nil || done == nil {
		return nil
	}

	cancel()
	select {
	case <-done:
		m.capture(runtimeMemoryPhaseShutdown, false)
		return nil
	case <-ctx.Done():
		return fmt.Errorf("daemon: join runtime memory monitor: %w", ctx.Err())
	}
}

func (m *runtimeMemoryMonitor) run(
	ctx context.Context,
	ticker runtimeMemoryTicker,
	done chan<- struct{},
) {
	defer close(done)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			profiling.Do(
				ctx,
				func(context.Context) { m.capture(runtimeMemoryPhasePeriodic, true) },
				"operation",
				"runtime.memory",
			)
		}
	}
}

func (m *runtimeMemoryMonitor) capture(phase string, active bool) {
	var memoryStats runtime.MemStats
	runtime.ReadMemStats(&memoryStats)
	now := m.opts.now().UTC()
	if phase == runtimeMemoryPhasePeriodic && m.releaseIdleMemory(now, &memoryStats) {
		runtime.ReadMemStats(&memoryStats)
	}
	resident, residentErr := m.opts.residentMemory()
	snapshot := doctor.RuntimeMemorySnapshot{
		Enabled:                 true,
		Active:                  active,
		CapturedAt:              now,
		Phase:                   phase,
		ResidentMemoryBytes:     resident.bytes,
		ResidentMemoryPeakBytes: resident.peakBytes,
		ResidentMemoryKind:      resident.kind,
		ResidentMemoryAvailable: residentErr == nil,
		HeapAllocBytes:          memoryStats.HeapAlloc,
		HeapInUseBytes:          memoryStats.HeapInuse,
		HeapIdleBytes:           memoryStats.HeapIdle,
		HeapReleasedBytes:       memoryStats.HeapReleased,
		RuntimeSysBytes:         memoryStats.Sys,
		Goroutines:              runtime.NumGoroutine(),
		UptimeSeconds:           int64(max(now.Sub(m.startedAt).Seconds(), 0)),
	}
	m.captureOwners(&snapshot)
	if residentErr != nil {
		m.logger.Warn("[memory] resident memory unavailable", "error", residentErr, "phase", phase)
	}
	m.mu.Lock()
	m.snapshot = snapshot
	m.mu.Unlock()
	m.opts.report(snapshot)
}

// FreeOSMemory forces a collection. Use it only when the normal scavenger has left a large
// reusable heap idle across samples for at least one minute. RSS includes non-Go mappings.
func (m *runtimeMemoryMonitor) releaseIdleMemory(now time.Time, stats *runtime.MemStats) bool {
	const minimumIdle = 256 << 20
	if stats.HeapIdle <= stats.HeapReleased || stats.HeapIdle-stats.HeapReleased < max(minimumIdle, stats.HeapInuse/2) {
		m.pressureAt = time.Time{}
		return false
	}
	if m.pressureAt.IsZero() || now.Before(m.pressureAt) {
		m.pressureAt = now
		return false
	}
	if now.Sub(m.pressureAt) < time.Minute || (!m.lastRelease.IsZero() && now.Sub(m.lastRelease) < 5*time.Minute) {
		return false
	}
	m.pressureAt, m.lastRelease = time.Time{}, now
	m.opts.releaseMemory()
	m.logger.Info("[memory] requested idle heap release", "idle_unreleased_bytes", stats.HeapIdle-stats.HeapReleased)
	return true
}

func (m *runtimeMemoryMonitor) logSnapshot(snapshot doctor.RuntimeMemorySnapshot) {
	fields := []any{
		"phase", snapshot.Phase,
		"resident_memory_bytes", snapshot.ResidentMemoryBytes,
		"resident_memory_peak_bytes", snapshot.ResidentMemoryPeakBytes,
		"resident_memory_kind", snapshot.ResidentMemoryKind,
		"resident_memory_available", snapshot.ResidentMemoryAvailable,
		"heap_alloc_bytes", snapshot.HeapAllocBytes,
		"heap_in_use_bytes", snapshot.HeapInUseBytes,
		"heap_idle_bytes", snapshot.HeapIdleBytes,
		"heap_released_bytes", snapshot.HeapReleasedBytes,
		"runtime_sys_bytes", snapshot.RuntimeSysBytes,
		"goroutines", snapshot.Goroutines,
		"uptime_seconds", snapshot.UptimeSeconds,
	}
	for name, value := range snapshot.MemoryByOwner() {
		fields = append(fields, name, value)
	}
	m.logger.Info("[memory] runtime snapshot", fields...)
}

type wallClockMemoryTicker struct {
	*time.Ticker
}

func (t wallClockMemoryTicker) C() <-chan time.Time { return t.Ticker.C }
