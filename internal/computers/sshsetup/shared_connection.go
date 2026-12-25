package sshsetup

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	// promptBudget is the time for one answer of the operator. It matches the login limit of an SSH server.
	promptBudget = 2 * time.Minute
	// maxControlPath leaves room for the suffix that OpenSSH adds while it creates a unix socket.
	maxControlPath = 86
)

// sshProcess is an OpenSSH connection without a remote command.
type sshProcess struct {
	// ready closes after the authentication and after OpenSSH binds the forwards of the command line.
	ready chan struct{}
	// done closes when the process ends. The two fields below are complete at that time.
	done   chan struct{}
	result commandResult
	err    error
}

// awaitReady returns nil when the connection works. After an error, the caller must end the process.
func (p *sshProcess) awaitReady(ctx context.Context) error {
	select {
	case <-p.done:
	case <-ctx.Done():
		return errors.Join(ctx.Err(), context.Cause(ctx))
	case <-p.ready:
		select {
		case <-p.done:
		default:
			return nil
		}
	}
	return cmp.Or(p.err, errors.New("the SSH connection closed"))
}

// sharedConnection is one authenticated connection that the commands of a setup use in turn, so the operator
// answers the SSH prompts once. Its control socket is private. The sockets of the operator stay unused.
type sharedConnection struct {
	*sshProcess
	cancel context.CancelFunc
	// args make an OpenSSH command use this connection.
	args []string
	// hide removes the control socket. The connection and its forwards stay open without it.
	hide func()
}

func (c *sharedConnection) close() {
	c.cancel()
	<-c.done
	c.hide()
}

// shareConnection returns the connection of the setup and opens it when none is open. It returns nil where
// OpenSSH cannot share a connection. Each command then connects and asks by itself.
func (m *Manager) shareConnection(job *setupRun, t target) (*sharedConnection, commandResult, error) {
	if shared := job.shared; shared != nil {
		select {
		case <-shared.done:
			shared.close()
			job.shared = nil
		default:
			return shared, commandResult{}, nil
		}
	}
	socket, err := m.controlSocket()
	if err != nil || socket == "" {
		return nil, commandResult{}, err
	}
	hide := func() {
		if err := os.RemoveAll(filepath.Dir(socket)); err != nil {
			m.logger.WarnContext(m.ctx, "computers.ssh_socket_not_removed", "error", err)
		}
	}
	limit := limitCommand(job.ctx, commandBudget)
	defer limit.stop()
	env, stop, err := serveAskpass(limit.ctx, limit.prompts(m.ask(job)))
	if err != nil {
		hide()
		return nil, commandResult{}, err
	}
	defer stop()
	control := []string{"-o", "ControlPath=" + sshConfigQuote(socket)}
	// #nosec G118 -- the setup or the forward that takes the connection cancels it.
	lifetime, cancel := context.WithCancel(m.ctx)
	shared := &sharedConnection{
		sshProcess: m.ssh.start(lifetime, slices.Concat(control, shareArgs(t, m.pins)), env),
		cancel:     cancel, args: control, hide: hide,
	}
	if err := shared.awaitReady(limit.ctx); err != nil {
		shared.close()
		return nil, shared.result, err
	}
	job.shared = shared
	return shared, commandResult{}, nil
}

func shareArgs(t target, pins string) []string {
	return slices.Concat([]string{"-o", "ControlMaster=yes"}, sshArgs(t, pins), []string{
		"-o", "ClearAllForwardings=yes", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"-o", "NumberOfPasswordPrompts=3", "-o", "BatchMode=no", "-N", "--", t.Alias,
	})
}

func (m *Manager) controlSockets() string { return filepath.Join(filepath.Dir(m.pins), "setup") }

// controlSocket creates a private directory and returns the socket path in it. The path is empty where
// OpenSSH has no control sockets or cannot read the path.
func (m *Manager) controlSocket() (string, error) {
	const longestName = "/4294967295/s"
	parent := m.controlSockets()
	if runtime.GOOS == "windows" || len(parent)+len(longestName) > maxControlPath ||
		strings.ContainsAny(parent, "%$\"'\\#") {
		return "", nil
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(parent, "")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "s"), nil
}

// offerConnection lets the forward of the new route take the connection of the setup.
func (m *Manager) offerConnection(job *setupRun) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job.offered, job.shared = job.shared, nil
}

func (m *Manager) takeConnection(address string) *sharedConnection {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, job := range m.runs {
		if job.row.HostKey == address && job.offered != nil {
			shared := job.offered
			job.offered = nil
			return shared
		}
	}
	return nil
}

// closeConnection ends the connection that no forward took.
func (m *Manager) closeConnection(job *setupRun) {
	m.mu.Lock()
	offered := job.offered
	job.offered = nil
	m.mu.Unlock()
	for _, shared := range []*sharedConnection{job.shared, offered} {
		if shared != nil {
			shared.close()
		}
	}
	job.shared = nil
}

// commandLimit ends an SSH command that uses more than its budget. A prompt has its own limit, and the
// budget starts again after the answer, so the time of the operator does not count.
type commandLimit struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	budget time.Duration
	timer  *time.Timer
}

func limitCommand(parent context.Context, budget time.Duration) *commandLimit {
	// #nosec G118 -- stop cancels the context.
	ctx, cancel := context.WithCancelCause(parent)
	return &commandLimit{
		ctx: ctx, cancel: cancel, budget: budget,
		timer: time.AfterFunc(budget, func() { cancel(context.DeadlineExceeded) }),
	}
}

func (l *commandLimit) stop() {
	l.timer.Stop()
	l.cancel(nil)
}

func (l *commandLimit) prompts(ask askpassPrompt) askpassPrompt {
	return func(ctx context.Context, kind string, write func(string) error) error {
		l.timer.Reset(promptBudget)
		defer l.timer.Reset(l.budget)
		return ask(ctx, kind, write)
	}
}
