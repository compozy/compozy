package profiling

import (
	"bytes"
	"context"
	"io"
	"sync"
)

// One foreground request may reserve the profiler while a background sample stops.
type cpuOwner struct {
	mu         sync.Mutex
	foreground bool
	interrupt  context.CancelCauseFunc
	done       chan struct{}
}

var cpuCapture cpuOwner

func (c *cpuOwner) acquire(ctx context.Context) error {
	c.mu.Lock()
	if c.foreground {
		c.mu.Unlock()
		return ErrBusy
	}
	c.foreground = true
	done := c.done
	if done != nil {
		c.interrupt(ErrBusy)
	}
	c.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			c.release()
			return ctx.Err()
		}
	}
	return nil
}

func (c *cpuOwner) release() {
	c.mu.Lock()
	c.foreground = false
	c.mu.Unlock()
}

// CaptureBackgroundCPU yields to manual and automatic captures. Discard interrupted samples.
func CaptureBackgroundCPU(ctx context.Context, dst io.Writer, seconds int) error {
	if err := Validate(cpuKind, seconds); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c := &cpuCapture
	c.mu.Lock()
	if c.foreground || c.done != nil {
		c.mu.Unlock()
		return ErrBusy
	}
	run, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	c.interrupt = cancel
	c.done = make(chan struct{})
	c.mu.Unlock()
	active.Add(1)
	defer active.Add(-1)
	defer func() {
		c.mu.Lock()
		close(c.done)
		c.done = nil
		c.interrupt = nil
		c.mu.Unlock()
	}()
	var raw bytes.Buffer
	err := sampleCPU(run, &raw, seconds)
	if cause := context.Cause(run); cause != nil {
		return cause
	}
	if err != nil {
		return err
	}
	return sanitizeProfile(dst, raw.Bytes())
}
