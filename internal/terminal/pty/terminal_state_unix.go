//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package pty

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"

	"github.com/compozy/compozy/internal/procutil"
	"golang.org/x/sys/unix"
)

func foregroundGroup(fd int) (int, error) {
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil {
		return 0, err
	}
	if group <= 0 {
		return 0, errors.New("terminal pty: no foreground process group")
	}
	return group, nil
}

// terminalProbe repeats one cheap read of the PTY master. It keeps its connection and its callback,
// so a read does not allocate. The master reports the group and the line mode of the slave.
type terminalProbe struct {
	conn    syscall.RawConn
	openErr error
	read    func(uintptr)

	mu        sync.Mutex
	group     int
	canonical bool
	echo      bool
	err       error
}

func newTerminalProbe(master *os.File) *terminalProbe {
	probe := &terminalProbe{}
	probe.conn, probe.openErr = master.SyscallConn()
	probe.read = probe.sample
	return probe
}

func (t *terminalProbe) sample(fd uintptr) {
	if t.group, t.err = foregroundGroup(int(fd)); t.err != nil {
		return
	}
	mode, err := getTermios(int(fd))
	if err != nil {
		t.err = err
		return
	}
	t.canonical = mode.Lflag&unix.ICANON != 0
	t.echo = mode.Lflag&unix.ECHO != 0
}

// TerminalState reads the foreground group and the line mode with two calls on one descriptor.
// It does not take inputMu, because a blocked write must not stop the reader.
func (p *unixProc) TerminalState() (TerminalState, error) {
	if err := p.io.begin(); err != nil {
		return TerminalState{}, err
	}
	defer p.io.end()
	if p.probe.openErr != nil {
		return TerminalState{}, fmt.Errorf("terminal pty: open terminal probe: %w", p.probe.openErr)
	}
	p.probe.mu.Lock()
	defer p.probe.mu.Unlock()
	if err := p.probe.conn.Control(p.probe.read); err != nil {
		return TerminalState{}, fmt.Errorf("terminal pty: read terminal state: %w", err)
	}
	if p.probe.err != nil {
		return TerminalState{}, fmt.Errorf("terminal pty: read terminal state: %w", p.probe.err)
	}
	state := TerminalState{
		Foreground: p.probe.group != p.ProcessGroupID(), LineModeKnown: true,
		Canonical: p.probe.canonical, Echo: p.probe.echo,
	}
	if state.Foreground {
		state.ForegroundGroup = p.probe.group
	}
	return state, nil
}

// interruptForeground sends INT to the program that holds the terminal, as Ctrl-C does. A job
// control shell gives that program its own group. It returns false when the group is unknown,
// belongs to the shell, or refuses the signal.
func (p *unixProc) interruptForeground() (bool, error) {
	state, err := p.TerminalState()
	if err != nil || state.ForegroundGroup <= 0 {
		return false, nil
	}
	err = procutil.SignalProcessGroupID(state.ForegroundGroup, syscall.SIGINT)
	if errors.Is(err, syscall.EPERM) {
		// A program of another user, for example under sudo, refuses the signal. The caller then
		// keeps the target it had, so a stop can still end the terminal.
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("terminal pty: interrupt foreground process group: %w", err)
	}
	return true, nil
}
