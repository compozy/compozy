package modelcatalog

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

func (s *openCodeV2Server) cleanup(ctx context.Context, opts openCodeV2Options) error {
	// Derive an independent bounded lifetime so caller cancellation never aborts termination.
	cleanupCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		opts.shutdownGrace+opts.killWait+opts.pipeDrainTimeout,
	)
	defer cancel()
	var errs []error
	if err := s.stdin.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		errs = append(errs, err)
	}
	errs = append(
		errs,
		s.waitForExit(cleanupCtx, opts),
		procutil.ReleaseCommandProcessGroup(s.cmd),
		s.drainReaders(cleanupCtx, opts.pipeDrainTimeout),
	)
	return errors.Join(errs...)
}

func (s *openCodeV2Server) waitForExit(ctx context.Context, opts openCodeV2Options) error {
	graceTimer := time.NewTimer(opts.shutdownGrace)
	defer graceTimer.Stop()
	deadline := time.Now().Add(opts.shutdownGrace)
	select {
	case <-s.waitDone:
		var killErr error
		if err := procutil.WaitForCommandProcessGroupExit(s.cmd, time.Until(deadline)); err != nil {
			killErr = procutil.KillCommandProcessGroupAndWait(s.cmd, opts.killWait)
		}
		return errors.Join(killErr, unexpectedOpenCodeV2WaitErr(s.waitErr))
	case <-graceTimer.C:
		return s.killAndWait(ctx, opts.killWait)
	case <-ctx.Done():
		return s.killAndWait(ctx, opts.killWait)
	}
}

func (s *openCodeV2Server) killAndWait(ctx context.Context, killWait time.Duration) error {
	killErr := procutil.KillCommandProcessGroupAndWait(s.cmd, killWait)
	killTimer := time.NewTimer(killWait)
	defer killTimer.Stop()
	select {
	case <-s.waitDone:
		return errors.Join(killErr, unexpectedOpenCodeV2WaitErr(s.waitErr))
	case <-killTimer.C:
		return errors.Join(killErr, procutil.ErrCommandNotReaped)
	case <-ctx.Done():
		return errors.Join(killErr, procutil.ErrCommandNotReaped)
	}
}

func unexpectedOpenCodeV2WaitErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	return err
}

func (s *openCodeV2Server) drainReaders(ctx context.Context, drainTimeout time.Duration) error {
	var errs []error
	readTimer := time.NewTimer(drainTimeout)
	defer readTimer.Stop()
	pipesClosed := false
	stdoutPending, stderrPending := true, true
	var stdoutErr, stderrErr error
	forceDrain := func() {
		errs = append(errs, closeOpenCodeV2Files(s.stdout, s.stderr))
		pipesClosed = true
		if stdoutPending {
			stdoutErr = <-s.stdoutDone
			stdoutPending = false
		}
		if stderrPending {
			stderrErr = <-s.stderrDone
			stderrPending = false
		}
	}
	for stdoutPending || stderrPending {
		select {
		case stdoutErr = <-s.stdoutDone:
			stdoutPending = false
		case stderrErr = <-s.stderrDone:
			stderrPending = false
		case <-readTimer.C:
			forceDrain()
		case <-ctx.Done():
			forceDrain()
		}
	}
	if !pipesClosed {
		errs = append(errs, closeOpenCodeV2Files(s.stdout, s.stderr))
	}
	if stdoutErr != nil && !errors.Is(stdoutErr, os.ErrClosed) {
		errs = append(errs, stdoutErr)
	}
	if stderrErr != nil && !errors.Is(stderrErr, os.ErrClosed) {
		errs = append(errs, stderrErr)
	}
	return errors.Join(errs...)
}

func closeOpenCodeV2Files(files ...*os.File) error {
	errs := make([]error, 0, len(files))
	for _, file := range files {
		if file == nil {
			continue
		}
		if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
