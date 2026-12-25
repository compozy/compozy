package subprocess

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/toolruntime"
)

func (p *Process) checkpointShutdownRequested(ctx context.Context) error {
	if p == nil || p.processRecord == nil {
		return nil
	}
	recordCtx, cancel := p.processRecordContext(ctx)
	defer cancel()
	if err := p.processRecord.Checkpoint(recordCtx, toolruntime.ProcessCheckpoint{
		State: toolruntime.ProcessStateInterrupting,
		Error: "subprocess shutdown requested",
	}); err != nil {
		return fmt.Errorf("subprocess: checkpoint process interrupt: %w", err)
	}
	return nil
}

// waitManagedCommand joins the leader. A child that still holds its stderr does not change the result
// of the leader, and the exit of the process group ends that child.
func waitManagedCommand(cmd *exec.Cmd) error {
	if err := cmd.Wait(); !errors.Is(err, exec.ErrWaitDelay) {
		return err
	}
	return nil
}

func (p *Process) waitForExit(ctx context.Context) {
	waitErr := waitManagedCommand(p.cmd)
	p.captureExitStatus(p.cmd.ProcessState)
	if p.stderrPipeline != nil {
		if flushErr := p.stderrPipeline.Flush(); flushErr != nil {
			waitErr = errors.Join(waitErr, fmt.Errorf("subprocess: flush stderr: %w", flushErr))
		}
	}
	p.cancelLifecycle()

	groupWaitErr := forceManagedProcessGroupExit(p.cmd, defaultProcessGroupWait)

	if p.stopWasRequested() {
		waitErr = nil
		if groupWaitErr != nil {
			waitErr = fmt.Errorf("subprocess: wait for process tree exit: %w", groupWaitErr)
		}
	} else {
		if waitErr != nil {
			waitErr = fmt.Errorf("subprocess: process exited: %w", attachStderr(waitErr, p.Stderr()))
		}
		if groupWaitErr != nil {
			waitErr = errors.Join(waitErr, fmt.Errorf("subprocess: release process tree: %w", groupWaitErr))
		}
	}

	if p.transport != nil {
		waitErr = errors.Join(waitErr, p.waitForStdout(p.transport.readerDone))
		p.transport.shutdown(waitErr)
	}
	p.stopHealthMonitor()
	p.setState(processStateStopped)

	transportErr := p.currentTransportError()
	if p.stopWasRequested() && isBenignTransportShutdownError(transportErr) {
		transportErr = nil
	}
	if waitErr == nil && transportErr != nil {
		waitErr = transportErr
	} else if waitErr != nil && transportErr != nil {
		waitErr = errors.Join(waitErr, transportErr)
	}

	if p.processRecord != nil {
		recordCtx, cancel := p.processRecordContext(ctx)
		if err := p.processRecord.Complete(recordCtx, toolruntime.ProcessCompletion{Err: waitErr}); err != nil {
			waitErr = errors.Join(waitErr, fmt.Errorf("subprocess: complete process record: %w", err))
		}
		cancel()
	}

	p.waitMu.Lock()
	p.waitErr = waitErr
	p.waitMu.Unlock()
	close(p.done)
}

func (p *Process) processRecordContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), p.shutdownTimeout)
}

func (p *Process) waitWithContext(ctx context.Context, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = time.Millisecond
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	select {
	case <-p.Done():
		return nil
	case <-waitCtx.Done():
		return waitCtx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Process) closeInput() error {
	p.closeInputMu.Lock()
	defer p.closeInputMu.Unlock()
	if p.inputClosed || p.stdin == nil {
		return nil
	}
	p.inputClosed = true
	if err := p.stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	return nil
}

func (p *Process) currentState() processState {
	p.stateMu.RLock()
	defer p.stateMu.RUnlock()
	return p.state
}

func (p *Process) setState(state processState) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	if p.state == processStateStopped {
		return
	}
	p.state = state
}

func (p *Process) markReady() {
	p.setState(processStateReady)
}

func (p *Process) markStopRequested() {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()
	p.stopRequested = true
}

func (p *Process) stopWasRequested() bool {
	p.stopMu.RLock()
	defer p.stopMu.RUnlock()
	return p.stopRequested
}

func (p *Process) recordTransportError(err error) {
	if err == nil {
		return
	}
	p.transportErrMu.Lock()
	defer p.transportErrMu.Unlock()
	if p.transportErr == nil {
		p.transportErr = err
	}
}

func (p *Process) currentTransportError() error {
	p.transportErrMu.RLock()
	defer p.transportErrMu.RUnlock()
	return p.transportErr
}

func attachStderr(err error, stderr string) error {
	if stderr == "" {
		return err
	}
	return fmt.Errorf("%w: stderr=%s", err, stderr)
}

func isBenignTransportShutdownError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrClosed)
}

func (cfg LaunchConfig) defaultShutdownReason() string {
	if cfg.ShutdownReason != "" {
		return cfg.ShutdownReason
	}
	return "daemon_shutdown"
}

type boundedBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return len(p), nil
	}

	if len(p) >= b.limit {
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		return len(p), nil
	}

	if overflow := len(b.buf) + len(p) - b.limit; overflow > 0 {
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
	}

	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
