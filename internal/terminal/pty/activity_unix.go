//go:build darwin || linux

package pty

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/unix"
)

// Only the verified shell receives HUP. An unconfirmed close never escalates or signals a new child.
func (p *unixProc) HangupIfIdle(ctx context.Context, admit func() bool) (bool, error) {
	p.signalMu.Lock()
	defer p.signalMu.Unlock()
	activity := p.ProcessActivity(ctx)
	if !activity.Verified || activity.Foreground || activity.Subprocess || ctx.Err() != nil || !admit() {
		return false, nil
	}
	if err := p.command.Process.Signal(syscall.SIGHUP); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return false, fmt.Errorf("terminal pty: hang up idle shell: %w", err)
	}
	grace := time.NewTimer(processGroupGrace)
	defer grace.Stop()
	// Most shells exit before the first tick. A trap can start a new job instead.
	check := time.NewTicker(100 * time.Millisecond)
	defer check.Stop()
	for {
		select {
		case <-p.waiter.done:
			return true, nil
		case <-ctx.Done():
			return false, nil
		case <-grace.C:
			return false, nil
		case <-check.C:
			if now := p.ProcessActivity(ctx); now.Foreground || now.Subprocess {
				return false, nil
			}
		}
	}
}

func (p *unixProc) ProcessActivity(ctx context.Context) ProcessActivity {
	if p.io.begin() != nil {
		return ProcessActivity{}
	}
	defer p.io.end()
	pid := p.PID()
	if pid <= 1 || p.startedAt.IsZero() {
		return ProcessActivity{}
	}
	tree, err := procutil.ScanProcessDescendants(ctx, []int{pid}, nil)
	if err != nil || !tree.Supported || !tree.Complete || ctx.Err() != nil {
		return ProcessActivity{}
	}
	var foreground int
	err = p.controlTerminal(func(fd int) error {
		var readErr error
		foreground, readErr = unix.IoctlGetInt(fd, unix.TIOCGPGRP)
		return readErr
	})
	if err != nil || foreground <= 0 {
		return ProcessActivity{}
	}
	return p.classifyProcesses(tree.Processes, foreground)
}

func (p *unixProc) classifyProcesses(rows []procutil.ScannedProcess, foreground int) ProcessActivity {
	var result ProcessActivity
	for _, row := range rows {
		if row.Zombie || row.KernelThread {
			continue
		}
		if row.PID == p.PID() {
			if row.PGID != p.ProcessGroupID() || !row.StartedAt.Equal(p.startedAt) ||
				(p.kernelToken != "" && row.KernelToken != p.kernelToken) {
				return ProcessActivity{}
			}
			result.Verified = true
			result.Foreground = foreground != row.PGID
		}
		// Linux can return a host-wide fallback snapshot. Every live branch
		// rooted at the shell has a direct child, even with job control off.
		if row.PPID == p.PID() {
			result.Subprocess = true
			// Use only the direct foreground group leader from this shell.
			// A fallback scan may include unrelated processes.
			if row.PID == foreground && row.PGID == foreground {
				result.ForegroundName = row.KernelName
			}
		}
	}
	if !result.Verified {
		return ProcessActivity{}
	}
	return result
}
