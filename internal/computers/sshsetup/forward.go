package sshsetup

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

type forwardKey struct {
	owner context.Context
	route string
}

type forwardProcess struct {
	cancel  context.CancelFunc
	changed chan struct{}
	address string
	err     error
}

type forwardPool struct {
	ssh       sshRunner
	pins      string
	ask       func(context.Context, string) askpassPrompt
	take      func(address string) *sharedConnection
	mu        sync.Mutex
	processes map[forwardKey]*forwardProcess
	workers   sync.WaitGroup
	closed    bool
}

func (m *Manager) Forward(ctx, owner context.Context, route store.ComputerRoute) (string, error) {
	return m.forwards.address(ctx, owner, route)
}

func (p *forwardPool) address(ctx, owner context.Context, route store.ComputerRoute) (string, error) {
	if route.SSH == nil {
		return "", invalidSSHRequest()
	}
	t, err := targetFromAddress(route.SSH.Alias, route.Address)
	if err != nil {
		return "", err
	}
	listener, err := netip.ParseAddrPort(cmp.Or(route.SSH.TunnelAddress, config.DefaultRemoteListener))
	if err != nil || !listener.Addr().Unmap().IsLoopback() || listener.Port() == 0 {
		return "", invalidSSHRequest()
	}
	p.mu.Lock()
	if p.closed || owner.Err() != nil {
		p.mu.Unlock()
		return "", context.Canceled
	}
	key := forwardKey{owner, route.ID}
	process := p.processes[key]
	if process == nil {
		process = p.start(key, t, listener.String())
	}
	for {
		addr, result, changed := process.address, process.err, process.changed
		p.mu.Unlock()
		if addr != "" || result != nil {
			return addr, result
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-owner.Done():
			return "", owner.Err()
		case <-changed:
			p.mu.Lock()
		}
	}
}

func (p *forwardPool) start(key forwardKey, t target, destination string) *forwardProcess {
	// #nosec G118 -- the route owner or Close cancels the process worker.
	ctx, cancel := context.WithCancel(key.owner)
	process := &forwardProcess{cancel: cancel, changed: make(chan struct{})}
	p.processes[key] = process
	p.workers.Go(func() {
		defer cancel()
		defer func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.processes, key)
		}()
		shared := p.take(t.address())
		delay := time.Second
		for ctx.Err() == nil {
			var ready bool
			var err error
			if shared != nil {
				ready, err = p.forwardShared(ctx, process, shared, t, destination)
				shared = nil
			}
			if !ready && ctx.Err() == nil {
				ready, err = p.connect(ctx, process, t, destination)
			}
			p.publish(process, "", cmp.Or(err, error(errInterrupted)))
			if ready {
				delay = time.Second
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
			timer.Stop()
			delay = min(2*delay, retryLimit(err))
		}
	})
	return process
}

func (p *forwardPool) publish(process *forwardProcess, address string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	process.address, process.err = address, err
	close(process.changed)
	process.changed = make(chan struct{})
}

// forwardShared adds the forward to the connection of a setup, so the operator does not answer again.
// It owns the connection and returns when the connection ends.
func (p *forwardPool) forwardShared(
	ctx context.Context, process *forwardProcess, shared *sharedConnection, t target, destination string,
) (bool, error) {
	defer shared.close()
	address, err := freeLoopbackAddress(ctx)
	if err != nil {
		return false, err
	}
	request, cancel := context.WithTimeout(ctx, connectBudget)
	defer cancel()
	args := slices.Concat(shared.args, sshArgs(t, p.pins),
		[]string{"-O", "forward", "-L", address + ":" + destination, "--", t.Alias})
	if result, err := p.ssh.run(request, args, nil, nil); err != nil {
		return false, sshFailure(t, result, err)
	}
	shared.hide()
	p.publish(process, address, nil)
	select {
	case <-ctx.Done():
	case <-shared.done:
	}
	shared.close()
	return true, sshFailure(t, shared.result, shared.err)
}

func (p *forwardPool) connect(
	ctx context.Context, process *forwardProcess, t target, destination string,
) (bool, error) {
	address, err := freeLoopbackAddress(ctx)
	if err != nil {
		return false, err
	}
	lifetime, cancel := context.WithCancel(ctx)
	defer cancel()
	startup := limitCommand(lifetime, commandBudget)
	defer startup.stop()
	env, stop, interactive, err := p.forwardAskpass(startup, t)
	if err != nil {
		return false, err
	}
	defer stop()
	connection := p.ssh.start(lifetime, forwardArgs(t, p.pins, address, destination, interactive), env)
	ready := connection.awaitReady(startup.ctx) == nil
	if ready {
		p.publish(process, address, nil)
	} else {
		cancel()
	}
	<-connection.done
	err = sshFailure(t, connection.result, connection.err)
	if !interactive {
		err = reconnectFailure(err)
	}
	return ready, err
}

func (p *forwardPool) forwardAskpass(startup *commandLimit, t target) ([]string, func(), bool, error) {
	ask := p.ask(startup.ctx, t.address())
	if ask == nil {
		return nil, func() {}, false, nil
	}
	env, stop, err := serveAskpass(startup.ctx, startup.prompts(ask))
	return env, stop, true, err
}

func freeLoopbackAddress(ctx context.Context) (string, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	return listener.Addr().String(), listener.Close()
}

func authenticationFailed(err error) bool {
	fault, ok := errors.AsType[*Failure](err)
	return ok && fault.Code == CodeAuthFailed
}

// reconnectFailure tells why a route stays offline when nobody can answer its SSH prompt.
func reconnectFailure(err error) error {
	if !authenticationFailed(err) {
		return err
	}
	return failure(http.StatusServiceUnavailable, CodeAuthFailed,
		"This computer needs an SSH key or agent to reconnect. CompozyOS does not store SSH passwords. "+
			"Load a key, or run compozy computer update to enter the password again.")
}

// retryLimit is the longest wait between two attempts. A host that refused the authentication accepts it only
// after a change of the operator, and many attempts can block the controller there.
func retryLimit(err error) time.Duration {
	if authenticationFailed(err) {
		return 5 * time.Minute
	}
	return 30 * time.Second
}

func forwardArgs(t target, pins, local, remote string, interactive bool) []string {
	batch := "BatchMode=yes"
	if interactive {
		batch = "BatchMode=no"
	}
	return append(sshArgs(t, pins),
		"-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"-o", "NumberOfPasswordPrompts=3", "-o", batch, "-N", "-L", local+":"+remote, "--", t.Alias)
}

func (p *forwardPool) close() {
	p.mu.Lock()
	p.closed = true
	for _, process := range p.processes {
		process.cancel()
	}
	p.mu.Unlock()
	p.workers.Wait()
}

func (m *Manager) Uninstall(ctx context.Context, route store.ComputerRoute) error {
	if route.SSH == nil {
		return invalidSSHRequest()
	}
	t, err := targetFromAddress(route.SSH.Alias, route.Address)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, commandBudget)
	defer cancel()
	command := "bin=$(" + findCompozy + "); test -n \"$bin\" || exit 0; " +
		"\"$bin\" service uninstall --json >/dev/null && " +
		"if test \"$bin\" = \"$HOME/.compozy/bin/compozy\"; then " +
		"rm -f \"$bin\" && rm -rf \"$HOME/.compozy/runtime\"; fi"
	args := commandArgs(t, m.pins, command)
	for i, arg := range args {
		if strings.HasPrefix(arg, "BatchMode=") {
			args[i] = "BatchMode=yes"
		}
	}
	result, err := m.ssh.run(ctx, args, nil, nil)
	return sshFailure(t, result, errors.Join(err, ctx.Err()))
}
