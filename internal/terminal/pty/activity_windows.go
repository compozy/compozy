//go:build windows

package pty

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

func (p *windowsProc) HangupIfIdle(ctx context.Context, admit HangupAdmission) (bool, error) {
	activity := p.ProcessActivity(ctx)
	if !activity.Verified || activity.Subprocess || ctx.Err() != nil {
		return false, nil
	}
	return admit(func() error { return p.Kill(SignalHUP) })
}

func (p *windowsProc) PromptInputDrained(ctx context.Context) bool {
	if ctx.Err() != nil || p.io.begin() != nil {
		return false
	}
	defer p.io.end()
	timeout := windowsConsoleModeWaitMS
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline).Milliseconds()
		if remaining <= 0 {
			return false
		}
		if remaining < int64(timeout) {
			timeout = uint32(remaining)
		}
	}
	status, err := p.runConsoleModeHelperWithTimeout("drained", timeout)
	return err == nil && status == 0 && ctx.Err() == nil
}

func (p *windowsProc) ProcessActivity(ctx context.Context) ProcessActivity {
	if ctx.Err() != nil || p.startedAt.IsZero() {
		return ProcessActivity{}
	}
	p.job.mu.Lock()
	defer p.job.mu.Unlock()
	if p.job.handle == 0 {
		return ProcessActivity{}
	}
	count, err := procutil.ActiveJobProcesses(p.job.handle, p.pid)
	if err != nil || count == 0 {
		return ProcessActivity{}
	}
	startedAt, err := procutil.StartedAt(p.pid)
	if err != nil || !startedAt.Equal(p.startedAt) {
		return ProcessActivity{}
	}
	return ProcessActivity{Verified: true, Subprocess: count > 1}
}

// TerminalState counts the processes of the job with one call. ConPTY has no foreground group,
// and a read of the console mode must start a helper process. Both facts stay unknown here.
func (p *windowsProc) TerminalState() (TerminalState, error) {
	p.job.mu.Lock()
	defer p.job.mu.Unlock()
	if p.job.handle == 0 {
		return TerminalState{}, errors.New("terminal pty: job object is closed")
	}
	count, err := procutil.ActiveJobProcesses(p.job.handle, p.pid)
	if err != nil {
		return TerminalState{}, fmt.Errorf("terminal pty: count job processes: %w", err)
	}
	if count == 0 {
		return TerminalState{}, errors.New("terminal pty: job object has no process")
	}
	return TerminalState{Foreground: count > 1}, nil
}
