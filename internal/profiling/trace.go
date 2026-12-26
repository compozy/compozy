package profiling

import (
	"context"
	"errors"
	"io"
	"runtime/trace"
	"sync"
)

const (
	traceKind     = "trace"
	maxTraceBytes = 64 << 20
)

var errLimit = errors.New("profiling: capture exceeds the size limit")

// The runtime ignores writer errors. Retain the first failure until trace.Stop returns.
type traceWriter struct {
	mu        sync.Mutex
	dst       io.Writer
	remaining int
	err       error
}

func (w *traceWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return 0, w.err
	}
	if len(p) > w.remaining {
		w.err = errLimit
		return 0, w.err
	}
	n, err := w.dst.Write(p)
	w.remaining -= n
	if n != len(p) && err == nil {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func captureTrace(ctx context.Context, dst io.Writer, seconds int) error {
	w := &traceWriter{dst: dst, remaining: maxTraceBytes}
	if err := trace.Start(w); err != nil {
		return ErrBusy
	}
	err := wait(ctx, seconds)
	trace.Stop()
	w.mu.Lock()
	defer w.mu.Unlock()
	return errors.Join(err, w.err)
}

// Snapshot copies the pre-trigger window without interrupting the recorder.
func Snapshot(ctx context.Context, fr *trace.FlightRecorder, dst io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := fr.WriteTo(&traceWriter{dst: dst, remaining: maxTraceBytes})
	return err
}
