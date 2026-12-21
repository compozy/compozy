//go:build darwin || linux

package pty

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/unix"
)

// Only the verified shell receives HUP. An unconfirmed close never escalates or signals a new child.
func (p *unixProc) HangupIfIdle(ctx context.Context, admit HangupAdmission) (bool, error) {
	p.signalMu.Lock()
	defer p.signalMu.Unlock()
	activity := p.ProcessActivity(ctx)
	if !activity.Verified || activity.Foreground || activity.Subprocess || ctx.Err() != nil {
		return false, nil
	}
	sent, err := admit(func() error { return p.command.Process.Signal(syscall.SIGHUP) })
	if errors.Is(err, os.ErrProcessDone) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("terminal pty: hang up idle shell: %w", err)
	}
	if !sent {
		return false, nil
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

// PromptInputDrained inspects the slave without consuming keystrokes. Polling
// the master instead would report terminal output. Linux closes the parent's
// slave after launch, so open a short-lived, non-controlling descriptor.
func (p *unixProc) PromptInputDrained(ctx context.Context) bool {
	if ctx.Err() != nil || p.io.begin() != nil {
		return false
	}
	defer p.io.end()
	if runtime.GOOS == "darwin" {
		conn, err := p.device.Slave().SyscallConn()
		if err != nil {
			return false
		}
		var drained bool
		err = conn.Control(func(fd uintptr) { drained = terminalInputDrained(int(fd)) })
		return err == nil && drained && ctx.Err() == nil
	}
	fd, err := unix.Open(p.device.SlaveName(), unix.O_RDONLY|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	drained := terminalInputDrained(fd)
	return unix.Close(fd) == nil && drained && ctx.Err() == nil
}

func terminalInputDrained(fd int) bool {
	if fd < 0 || fd > math.MaxInt32 {
		return false
	}
	// An integrated shell returns to its line editor after the prompt hook.
	// A canonical read can still be a builtin waiting for input.
	state, err := getTermios(fd)
	if err != nil || state.Lflag&unix.ICANON != 0 {
		return false
	}
	ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0)
	return err == nil && ready == 0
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
