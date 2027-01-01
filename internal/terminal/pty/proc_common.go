package pty

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"
)

const processGroupGrace = time.Second

// HangupBatch starts one grace period after the last group receives its signal.
type HangupBatch struct {
	signals  sync.WaitGroup
	deadline func() time.Time
}

func NewHangupBatch(count int) *HangupBatch {
	b := &HangupBatch{deadline: sync.OnceValue(func() time.Time { return time.Now().Add(processGroupGrace) })}
	b.signals.Add(count)
	return b
}

func (b *HangupBatch) Member() (func(Proc) error, func()) {
	sent := sync.OnceFunc(b.signals.Done)
	return func(proc Proc) error {
		if p, ok := proc.(interface {
			hangup(func() time.Duration) error
		}); ok {
			return p.hangup(func() time.Duration {
				sent()
				b.signals.Wait()
				return time.Until(b.deadline())
			})
		}
		sent()
		return proc.Kill(SignalHUP)
	}, sent
}

type waitResult struct {
	exit Exit
	err  error
}

type processWaiter struct {
	once   sync.Once
	done   chan struct{}
	result waitResult
}

func newProcessWaiter() processWaiter {
	return processWaiter{done: make(chan struct{})}
}

func (w *processWaiter) start(wait func() waitResult) {
	w.once.Do(func() {
		go func() {
			w.result = wait()
			close(w.done)
		}()
	})
}

func (w *processWaiter) wait(ctx context.Context) (Exit, error) {
	select {
	case <-ctx.Done():
		return Exit{}, ctx.Err()
	case <-w.done:
		return w.result.exit, w.result.err
	}
}

func classifyExit(err error, command *exec.Cmd) Exit {
	if command == nil || command.ProcessState == nil {
		return Exit{Cause: exitCauseUnknown}
	}
	if signal := processSignal(command.ProcessState); signal != "" {
		return Exit{Cause: "signaled", Signal: &signal}
	}
	if _, ok := errors.AsType[*exec.ExitError](err); err == nil || ok {
		return Exit{Cause: exitCauseExited, Code: new(command.ProcessState.ExitCode())}
	}
	return Exit{Cause: exitCauseUnknown}
}
