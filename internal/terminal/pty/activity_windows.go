//go:build windows

package pty

import (
	"context"

	"github.com/compozy/compozy/internal/procutil"
)

func (p *windowsProc) HangupIfIdle(ctx context.Context, admit func() bool) (bool, error) {
	activity := p.ProcessActivity(ctx)
	if !activity.Verified || activity.Subprocess || ctx.Err() != nil || !admit() {
		return false, nil
	}
	return true, p.Kill(SignalHUP)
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
