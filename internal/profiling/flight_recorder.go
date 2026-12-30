package profiling

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"runtime/trace"
	"sync"
	"time"
)

// Go's flight recorder retains an entire trace generation before applying its size hint.
// Use a bounded stream and keep only traces that Go finishes without exceeding the limit.
type flightWindow struct {
	mu       sync.Mutex
	data     []byte
	limit    int
	rejected int
}

var _ io.Writer = (*flightWindow)(nil)

func (w *flightWindow) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rejected != 0 {
		return len(p), nil
	}
	size := len(w.data) + len(p)
	if size > w.limit {
		w.rejected = size
		w.data = w.data[:0]
		return len(p), nil
	}
	if size > cap(w.data) {
		data := make([]byte, len(w.data), min(w.limit, max(size, 2*cap(w.data))))
		copy(data, w.data)
		w.data = data
	}
	w.data = append(w.data, p...)
	return len(p), nil
}

type traceSessionState struct {
	sync.Mutex
	recorder *FlightRecorder
	manual   bool
}

var traceSession traceSessionState

type flightRotation uint8

const (
	captureRotation flightRotation = iota
	scheduledRotation
	manualRotation
)

func (s *traceSessionState) resume() {
	if r := s.recorder; r != nil {
		if err := r.start(); err != nil {
			r.logger.WarnContext(r.ctx, "profiling: cannot resume flight recorder", "error", err)
		}
	}
}

// FlightRecorder keeps a bounded recent execution trace for automatic captures.
type FlightRecorder struct {
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	logger      *slog.Logger
	period      time.Duration
	window      flightWindow
	previous    []byte
	savedAt     time.Time
	savedOnTick bool
	active      bool
}

func StartFlightRecorder(
	ctx context.Context,
	period time.Duration,
	limit int,
	logger *slog.Logger,
) (*FlightRecorder, error) {
	traceSession.Lock()
	defer traceSession.Unlock()
	if traceSession.recorder != nil {
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &FlightRecorder{
		ctx: ctx, cancel: cancel, done: make(chan struct{}), logger: logger,
		period: period, window: flightWindow{limit: limit},
	}
	if !traceSession.manual {
		if err := r.start(); err != nil {
			cancel()
			return nil, err
		}
	}
	traceSession.recorder = r
	go r.run()
	return r, nil
}

func (r *FlightRecorder) run() {
	defer close(r.done)
	ticker := time.NewTicker(r.period)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			traceSession.Lock()
			r.finish(captureRotation)
			traceSession.recorder = nil
			r.previous, r.window.data = nil, nil
			traceSession.Unlock()
			return
		case <-ticker.C:
			r.rotateOnTick()
		}
	}
}

func (r *FlightRecorder) rotateOnTick() {
	traceSession.Lock()
	defer traceSession.Unlock()
	r.rotate(scheduledRotation)
}

func (r *FlightRecorder) Stop() {
	r.cancel()
	<-r.done
}

// Snapshot returns a recent complete execution trace, if available.
func (r *FlightRecorder) Snapshot() []byte {
	traceSession.Lock()
	defer traceSession.Unlock()
	// Keep the preceding history until the new window contains at least half its target interval.
	if !r.keepScheduledWindow() {
		r.rotate(captureRotation)
	}
	if time.Since(r.savedAt) > r.period {
		return nil
	}
	return bytes.Clone(r.previous)
}

func (r *FlightRecorder) keepScheduledWindow() bool {
	return r.savedOnTick && time.Since(r.savedAt) < r.period/2
}

// The trace session lock serializes rotations, snapshots, shutdown and manual captures.
func (r *FlightRecorder) rotate(reason flightRotation) {
	if r.ctx.Err() == nil && !traceSession.manual {
		r.finish(reason)
		traceSession.resume()
	}
}

func (r *FlightRecorder) start() error {
	if r.ctx.Err() != nil {
		return nil
	}
	if err := trace.Start(&r.window); err != nil {
		return err
	}
	r.active = true
	return nil
}

func (r *FlightRecorder) finish(reason flightRotation) {
	if !r.active {
		return
	}
	trace.Stop()
	r.active = false

	r.window.mu.Lock()
	defer r.window.mu.Unlock()
	if r.window.rejected != 0 {
		r.logger.WarnContext(r.ctx, "profiling: discarded execution trace window at byte limit",
			"limit_bytes", r.window.limit, "observed_bytes", r.window.rejected)
	} else if reason != manualRotation || !r.keepScheduledWindow() {
		r.previous, r.window.data = r.window.data, r.previous
		r.savedAt = time.Now()
		r.savedOnTick = reason == scheduledRotation
	}
	r.window.data = r.window.data[:0]
	r.window.rejected = 0
}
