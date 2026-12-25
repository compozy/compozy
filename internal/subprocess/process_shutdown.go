package subprocess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

type processShutdownOperation struct {
	done chan struct{}
	err  error
}

// PID returns the operating-system process identifier.
func (p *Process) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Stdin exposes the subprocess stdin writer for callers that disable the shared transport.
func (p *Process) Stdin() io.WriteCloser {
	if p == nil {
		return nil
	}
	return p.stdin
}

// Stdout exposes the subprocess stdout reader for callers that disable the shared transport.
// Drain it to EOF or close it explicitly to release the reader, including after Wait.
func (p *Process) Stdout() io.ReadCloser {
	if p == nil {
		return nil
	}
	return p.stdout
}

// Done closes when the subprocess exits.
func (p *Process) Done() <-chan struct{} {
	if p == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.done
}

// Wait blocks until the subprocess exits and returns its final error state.
func (p *Process) Wait() error {
	if p == nil {
		return nil
	}
	<-p.Done()
	p.waitMu.RLock()
	defer p.waitMu.RUnlock()
	return p.waitErr
}

// Stderr returns the captured stderr tail for diagnostics.
func (p *Process) Stderr() string {
	if p == nil || p.stderr == nil {
		return ""
	}
	return p.stderr.String()
}

// HandleMethod registers an inbound JSON-RPC request handler.
func (p *Process) HandleMethod(method string, handler HandlerFunc) error {
	if p == nil {
		return errors.New("subprocess: process is required")
	}
	if p.transport == nil {
		return ErrTransportDisabled
	}
	return p.transport.handleMethod(method, handler)
}

// Call sends an outbound JSON-RPC request and decodes the response.
func (p *Process) Call(ctx context.Context, method string, params, result any) error {
	if ctx == nil {
		return errors.New("subprocess: context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p == nil {
		return errors.New("subprocess: process is required")
	}
	if p.transport == nil {
		return ErrTransportDisabled
	}

	switch p.currentState() {
	case processStateStarting:
		if method != initializeMethod {
			return fmt.Errorf("subprocess: call %q: %w", method, ErrNotInitialized)
		}
	case processStateDraining:
		if method != shutdownMethod {
			return fmt.Errorf("subprocess: call %q: %w", method, ErrShutdownInProgress)
		}
	case processStateStopped:
		if waitErr := p.Wait(); waitErr != nil {
			return waitErr
		}
		return errors.New("subprocess: process already stopped")
	}

	return p.transport.call(ctx, method, params, result)
}

// WaitIdle returns when no outbound call waits for its response, or when ctx ends.
// A new call can start after it returns, so the caller must stop new work first.
func (p *Process) WaitIdle(ctx context.Context) error {
	if ctx == nil {
		return errors.New("subprocess: context is required")
	}
	if p == nil || p.transport == nil {
		return nil
	}
	return p.transport.waitIdle(ctx)
}

// ShutdownBudget includes the cooperative deadline, both process group waits,
// and time for the caller to observe the final process state.
func (p *Process) ShutdownBudget() time.Duration {
	return p.shutdownTimeout + p.postSignalGrace + 2*defaultProcessGroupWait + time.Second
}

// Shutdown performs cooperative shutdown when transport is enabled, then escalates signals if needed.
func (p *Process) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("subprocess: context is required")
	}
	if p == nil {
		return errors.New("subprocess: process is required")
	}

	select {
	case <-p.Done():
		return p.Wait()
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	operation := p.startShutdown(ctx)
	select {
	case <-operation.done:
		return operation.err
	default:
	}
	select {
	case <-operation.done:
		return operation.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Process) startShutdown(ctx context.Context) *processShutdownOperation {
	p.shutdownMu.Lock()
	defer p.shutdownMu.Unlock()
	if p.shutdownOp != nil {
		return p.shutdownOp
	}
	operation := &processShutdownOperation{done: make(chan struct{})}
	p.shutdownOp = operation
	operationCtx := context.WithoutCancel(ctx)
	go func() {
		err := p.runShutdown(operationCtx)
		operation.err = err
		if err != nil {
			// Released before the close so every caller that observes the failure can escalate again.
			p.releaseShutdownOperation(operation)
		}
		close(operation.done)
	}()
	return operation
}

func (p *Process) releaseShutdownOperation(operation *processShutdownOperation) {
	p.shutdownMu.Lock()
	defer p.shutdownMu.Unlock()
	if p.shutdownOp == operation {
		p.shutdownOp = nil
	}
}

func (p *Process) runShutdown(ctx context.Context) error {
	select {
	case <-p.Done():
		return p.Wait()
	default:
	}

	p.markStopRequested()
	var errs []error
	if err := p.checkpointShutdownRequested(ctx); err != nil {
		errs = append(errs, err)
	}
	p.setState(processStateDraining)

	var stopCtxErr error
	shutdownCtx, cancel := context.WithTimeout(ctx, p.shutdownTimeout)
	defer cancel()
	if p.transport != nil && p.currentState() != processStateStopped {
		var response ShutdownResponse
		err := p.Call(shutdownCtx, shutdownMethod, ShutdownRequest{
			Reason:     p.shutdownReason,
			DeadlineMS: p.shutdownTimeout.Milliseconds(),
		}, &response)
		if err != nil && !cooperativeShutdownCanEscalate(ctx, shutdownCtx, err) {
			errs = append(errs, fmt.Errorf("subprocess: cooperative shutdown: %w", err))
		}
	}

	if err := p.closeInput(); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: close stdin: %w", err))
	}

	if waitErr := p.waitWithContext(shutdownCtx, p.shutdownTimeout); waitErr == nil {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		return joinShutdownResult(errs, p.Wait(), stopCtxErr)
	} else if shutdownWaitInterruptedByCaller(ctx, waitErr) {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
	} else if !errors.Is(waitErr, context.DeadlineExceeded) {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		return joinShutdownResult(errs, waitErr, stopCtxErr)
	}
	stopCtxErr = shutdownContextError(ctx, stopCtxErr)

	if err := terminateManagedProcess(p.cmd); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: terminate process tree: %w", err))
	}

	waitCtx := shutdownWaitContext(ctx, stopCtxErr)
	if waitErr := p.waitWithContext(waitCtx, p.postSignalGrace); waitErr == nil {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		return joinShutdownResult(errs, p.Wait(), stopCtxErr)
	} else if shutdownWaitInterruptedByCaller(ctx, waitErr) {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		waitCtx = shutdownWaitContext(ctx, stopCtxErr)
	} else if !errors.Is(waitErr, context.DeadlineExceeded) {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		return joinShutdownResult(errs, waitErr, stopCtxErr)
	}
	stopCtxErr = shutdownContextError(ctx, stopCtxErr)

	if err := forceManagedProcessGroupExit(p.cmd, defaultProcessGroupWait); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: kill process tree: %w", err))
	}

	waitErr := p.waitWithContext(waitCtx, defaultProcessGroupWait)
	if waitErr == nil {
		stopCtxErr = shutdownContextError(ctx, stopCtxErr)
		return joinShutdownResult(errs, p.Wait(), stopCtxErr)
	}
	stopCtxErr = shutdownContextError(ctx, stopCtxErr)
	return joinShutdownResult(errs, waitErr, stopCtxErr)
}

func joinShutdownResult(errs []error, waitErr error, stopCtxErr error) error {
	joined := errors.Join(append(errs, waitErr)...)
	if stopCtxErr == nil {
		return joined
	}
	return errors.Join(joined, stopCtxErr)
}

func shutdownContextError(ctx context.Context, existing error) error {
	if existing != nil || ctx == nil {
		return existing
	}
	return ctx.Err()
}

func shutdownWaitInterruptedByCaller(ctx context.Context, waitErr error) bool {
	if ctx == nil || waitErr == nil {
		return false
	}
	ctxErr := ctx.Err()
	return ctxErr != nil && errors.Is(waitErr, ctxErr)
}

func shutdownWaitContext(ctx context.Context, stopCtxErr error) context.Context {
	if stopCtxErr != nil {
		return context.WithoutCancel(ctx)
	}
	return ctx
}

func cooperativeShutdownCanEscalate(ctx context.Context, shutdownCtx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrTransportClosedBeforeResponse) {
		return true
	}
	if shutdownCtx == nil || shutdownCtx.Err() == nil {
		return false
	}
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
