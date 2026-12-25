package providers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

// providerAuthCommandWaitDelay is the time between the stop signal and the kill. A command that
// received a new token stores it in this time. It also bounds a completed command that leaked its
// output pipe to a lingering child, which would block Wait forever.
const providerAuthCommandWaitDelay = 5 * time.Second

// authStatusCommands owns the running status commands of this process. A status command can redeem
// a single-use refresh token, and a killed command loses the new one. So a command outlives the
// caller that stopped waiting for it, and shutdown joins it here.
type authStatusCommands struct {
	mu      sync.Mutex
	running int
	// waiters close when the last running command ends.
	waiters []chan struct{}
}

type authStatusCommandOutcome struct {
	result ProviderAuthCommandResult
	err    error
}

var defaultAuthStatusCommands authStatusCommands

// DefaultProviderAuthCommandRunner runs a non-interactive auth status command. The end of ctx ends
// the wait, not the command. The command stops by itself or at its own time limit.
func DefaultProviderAuthCommandRunner(
	ctx context.Context,
	spec ProviderAuthCommandSpec,
) (ProviderAuthCommandResult, error) {
	return defaultAuthStatusCommands.run(ctx, spec)
}

// WaitProviderAuthCommands waits until no status command runs or ctx ends.
func WaitProviderAuthCommands(ctx context.Context) error {
	return defaultAuthStatusCommands.wait(ctx)
}

func (c *authStatusCommands) run(
	ctx context.Context,
	spec ProviderAuthCommandSpec,
) (ProviderAuthCommandResult, error) {
	if err := ctx.Err(); err != nil {
		return ProviderAuthCommandResult{}, err
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = DefaultProviderAuthCommandTimeout
	}
	// The command can outlive the caller, which owns these slices.
	spec.Env, spec.Args = slices.Clone(spec.Env), slices.Clone(spec.Args)
	finished := make(chan authStatusCommandOutcome, 1)
	end := c.begin()
	go func() {
		defer end()
		commandCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		result, err := runAuthStatusCommand(commandCtx, spec)
		finished <- authStatusCommandOutcome{result: result, err: err}
	}()
	select {
	case outcome := <-finished:
		return outcome.result, outcome.err
	case <-ctx.Done():
		return ProviderAuthCommandResult{}, ctx.Err()
	}
}

func (c *authStatusCommands) begin() (end func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.running--
		if c.running > 0 {
			return
		}
		for _, waiter := range c.waiters {
			close(waiter)
		}
		c.waiters = nil
	}
}

func (c *authStatusCommands) wait(ctx context.Context) error {
	c.mu.Lock()
	if c.running == 0 {
		c.mu.Unlock()
		return nil
	}
	idle := make(chan struct{})
	c.waiters = append(c.waiters, idle)
	c.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("provider auth: wait for the running status commands: %w", ctx.Err())
	}
}

// runAuthStatusCommand runs one status command until it ends or commandCtx stops it.
func runAuthStatusCommand(
	commandCtx context.Context,
	spec ProviderAuthCommandSpec,
) (ProviderAuthCommandResult, error) {
	startedAt := time.Now()
	execCmd, err := commandContext(commandCtx, spec)
	if err != nil {
		return ProviderAuthCommandResult{}, err
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr
	execCmd.Cancel = func() error { return requestCommandStop(execCmd.Process) }
	execCmd.WaitDelay = providerAuthCommandWaitDelay
	err = execCmd.Run()
	result := ProviderAuthCommandResult{
		ExitCode:   commandExitCode(execCmd, err),
		Stdout:     RedactAuthProbeOutput(stdout.String(), 4096),
		Stderr:     RedactAuthProbeOutput(stderr.String(), 4096),
		DurationMs: time.Since(startedAt).Milliseconds(),
	}
	if commandCtx.Err() != nil {
		return result, commandCtx.Err()
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return result, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr != nil {
		return result, nil
	}
	return result, fmt.Errorf("provider auth: run command: %w", err)
}

// requestCommandStop lets the command finish its writes. Windows has no such signal, so the command
// is killed there.
func requestCommandStop(process *os.Process) error {
	err := process.Signal(syscall.SIGTERM)
	if err == nil || errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return process.Kill()
}
