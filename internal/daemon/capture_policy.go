package daemon

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/api/ginutil"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
	"go.opentelemetry.io/otel/metric"
)

const automaticTraceBytes = 32 << 20

type capturePolicy struct {
	cfg      config.CaptureConfig
	recorder *profiling.FlightRecorder
	archives *profiling.ArchiveStore
	pending  chan string
	busy     atomic.Bool
	cancel   context.CancelFunc
	done     chan struct{}
	logger   *slog.Logger
}

func startCapturePolicy(
	ctx context.Context,
	cfg config.ObservabilityConfig,
	home string,
	logger *slog.Logger,
	traceBytes int,
) *capturePolicy {
	if !cfg.Enabled || !cfg.Capture.Enabled {
		return nil
	}
	limits := cfg.Capture
	if err := limits.Validate(); err != nil {
		logger.WarnContext(ctx, "daemon: invalid capture policy")
		return nil
	}
	archives, err := profiling.OpenArchiveStore(home, limits.MaxCount, limits.MaxBytes)
	if err != nil {
		logger.WarnContext(ctx, "daemon: capture storage unavailable")
		return nil
	}
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	recorder, err := profiling.StartFlightRecorder(run, limits.Sustained, traceBytes, logger)
	if err != nil {
		cancel()
		if err := archives.Close(); err != nil {
			logger.WarnContext(ctx, "daemon: cannot close capture storage")
		}
		logger.WarnContext(ctx, "daemon: flight recorder unavailable", "error", err)
		return nil
	}
	p := &capturePolicy{cfg: limits, recorder: recorder, archives: archives, logger: logger, cancel: cancel,
		pending: make(chan string, 1), done: make(chan struct{})}
	store.SetSlowObserver(p.slowWrite)
	ginutil.SetSlowRequestObserver(p.slowRequest)
	go p.run(run)
	return p
}

func (p *capturePolicy) stop(ctx context.Context) {
	if p == nil {
		return
	}
	ginutil.SetSlowRequestObserver(nil)
	store.SetSlowObserver(nil)
	p.cancel()
	select {
	case <-p.done:
	case <-ctx.Done():
		p.logger.WarnContext(ctx, "daemon: capture worker shutdown timed out")
	}
}

func (p *capturePolicy) slowRequest(time.Duration) { p.trigger("request") }
func (p *capturePolicy) slowWrite(kind string, _ time.Duration) {
	if kind == "write" {
		p.trigger("write")
	}
}

// Hooks run on request and write paths. One slot covers queued work, the
// capture itself and the cooldown. The worker never writes to SQLite.
func (p *capturePolicy) trigger(reason string) {
	if !p.busy.CompareAndSwap(false, true) {
		return
	}
	select {
	case p.pending <- reason:
	default:
		p.busy.Store(false)
	}
}

type cpuWindow struct {
	at   time.Time
	cpu  time.Duration
	high time.Duration
}

func (w *cpuWindow) sample(now time.Time, cpu time.Duration, cfg config.CaptureConfig) bool {
	elapsed, used := now.Sub(w.at), cpu-w.cpu
	first := w.at.IsZero()
	w.at, w.cpu = now, cpu
	if first || elapsed <= 0 || used < 0 || float64(used)*100 < float64(elapsed)*float64(cfg.CPUPercent) {
		w.high = 0
		return false
	}
	w.high += elapsed
	return w.high >= cfg.Sustained
}

func (p *capturePolicy) run(ctx context.Context) {
	defer close(p.done)
	defer func() {
		p.recorder.Stop()
		if err := p.archives.Close(); err != nil {
			p.logger.WarnContext(ctx, "daemon: cannot close capture storage")
		}
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var usage cpuWindow
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cpu, err := daemonCPUTime()
			if err != nil {
				usage = cpuWindow{}
				continue
			}
			if usage.sample(time.Now(), cpu, p.cfg) {
				p.trigger("cpu")
			}
		case reason := <-p.pending:
			if ctx.Err() != nil {
				return
			}
			err := profiling.Operation(
				ctx,
				"profile.capture",
				func(ctx context.Context) error { return p.capture(ctx, reason) },
			)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				p.logger.WarnContext(
					ctx,
					"daemon: automatic capture failed",
					"trigger",
					reason,
					"busy",
					errors.Is(err, profiling.ErrBusy),
				)
			}
			p.count(ctx, err)
			if !waitCaptureCooldown(ctx, p.cfg.Cooldown) {
				return
			}
			usage = cpuWindow{}
			p.busy.Store(false)
		}
	}
}

func (p *capturePolicy) count(ctx context.Context, result error) {
	count, err := telemetry.Meter(telemetry.ScopeObserve).
		Int64Counter(telemetry.MetricProfileCaptures, metric.WithUnit("{capture}"))
	if err != nil {
		p.logger.DebugContext(ctx, "daemon: capture counter unavailable", "error", err)
		return
	}
	count.Add(ctx, 1, metric.WithAttributes(telemetry.AttrOutcome.String(telemetry.Outcome(result))))
}

func waitCaptureCooldown(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
