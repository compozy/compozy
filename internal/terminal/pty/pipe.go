package pty

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/subprocess"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/interp"
	"mvdan.cc/sh/v3/syntax"
)

type pipeProc struct {
	reader         *os.File
	input          io.WriteCloser
	closeInputOnce sync.Once
	closeInputErr  error
	cancel         context.CancelFunc
	waiter         processWaiter
	mu             sync.RWMutex
	command        *exec.Cmd
	pid            int
	startedAt      time.Time
	kernelToken    string
	exit           *Exit
	ready          chan struct{}
	readyOnce      sync.Once
	startErr       error
	killSignal     Signal
	closeOnce      sync.Once
	closeErr       error
}

func startPipe(parent context.Context, spec ProcSpec) (Proc, error) {
	if len(spec.Argv) == 0 || strings.TrimSpace(spec.Argv[0]) == "" {
		return nil, errors.New("terminal pipe: command is required")
	}
	environmentList := expand.ListEnviron(launchEnvironment(spec.Env, spec.CredentialKeys, spec.UnsetEnv)...)
	path, err := interp.LookPathDir(spec.Cwd, environmentList, spec.Argv[0])
	if err != nil {
		return nil, fmt.Errorf("terminal pipe: resolve %q: %w", spec.Argv[0], err)
	}
	argv := append([]string(nil), spec.Argv...)
	argv[0] = path
	program, err := syntax.NewParser().Parse(strings.NewReader(`"$@"`), "terminal-exec")
	if err != nil {
		return nil, fmt.Errorf("terminal pipe: parse runner program: %w", err)
	}
	inputReader, inputWriter, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("terminal pipe: open input pipe: %w", err)
	}
	outputReader, outputWriter, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(
			fmt.Errorf("terminal pipe: open output pipe: %w", err),
			inputReader.Close(),
			inputWriter.Close(),
		)
	}
	var input io.WriteCloser = inputWriter
	if spec.CredentialStdin {
		input, err = credentialPipeWriter(inputWriter)
		if err != nil {
			return nil, errors.Join(
				err,
				inputWriter.Close(),
				inputReader.Close(),
				outputReader.Close(),
				outputWriter.Close(),
			)
		}
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	proc := &pipeProc{
		reader: outputReader,
		input:  input,
		cancel: cancel,
		waiter: newProcessWaiter(),
		ready:  make(chan struct{}),
	}
	closeReader := sync.OnceValue(inputReader.Close)
	runner, err := interp.New(
		interp.Dir(spec.Cwd),
		interp.Env(environmentList),
		interp.Params(append([]string{"--"}, argv...)...),
		interp.StdIO(inputReader, outputWriter, outputWriter),
		interp.ExecHandlers(func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
			return proc.execHandler(spec, closeReader)
		}),
	)
	if err != nil {
		cancel()
		return nil, errors.Join(
			fmt.Errorf("terminal pipe: construct interpreter: %w", err),
			inputReader.Close(),
			proc.CloseInput(),
			outputReader.Close(),
			outputWriter.Close(),
		)
	}
	proc.runPipe(ctx, runner, program, func() error { return errors.Join(closeReader(), outputWriter.Close()) })
	<-proc.ready
	proc.mu.RLock()
	startErr := proc.startErr
	proc.mu.RUnlock()
	if startErr != nil {
		closeErr := proc.Close()
		_, waitErr := proc.Wait(context.Background())
		return nil, errors.Join(fmt.Errorf("terminal pipe: start %q: %w", spec.Argv[0], startErr), closeErr, waitErr)
	}
	return proc, nil
}

func (p *pipeProc) runPipe(ctx context.Context, runner *interp.Runner, program *syntax.File, closePipes func() error) {
	p.waiter.start(func() waitResult {
		runErr := runner.Run(ctx, program)
		p.signalReady(runErr)
		closeErr := closePipes()
		exit := p.pipeExit(runErr)
		if _, ok := runErr.(interp.ExitStatus); ok {
			runErr = nil
		}
		// Close cancels the runner. The recorded exit already describes that stop.
		if exit.Cause != exitCauseUnknown && errors.Is(runErr, context.Canceled) {
			runErr = nil
		}
		return waitResult{exit: exit, err: errors.Join(runErr, closeErr)}
	})
}

// execHandler starts the payload at its actor-bound priority before reporting readiness.
func (p *pipeProc) execHandler(
	spec ProcSpec, closeReader func() error,
) interp.ExecHandlerFunc {
	return func(ctx context.Context, args []string) error {
		handler := interp.HandlerCtx(ctx)
		path, err := interp.LookPathDir(handler.Dir, handler.Env, args[0])
		if err != nil {
			return fmt.Errorf("terminal pipe: resolve %q: %w", args[0], err)
		}
		command := exec.CommandContext(ctx, path, args[1:]...)
		command.Dir = handler.Dir
		command.Env = launchEnvironment(spec.Env, spec.CredentialKeys, spec.UnsetEnv)
		command.Stdin = handler.Stdin
		command.Stdout = handler.Stdout
		command.Stderr = handler.Stderr
		configurePipeCommand(command)
		// The group stop is the only owner of a cancel. The default cancel kills the leader at once,
		// so the command would never see TERM. Wait returns after Cancel, so the read below is safe.
		var cancellationErr error
		command.Cancel = func() error {
			cancellationErr = forcePipeCommand(command)
			return cancellationErr
		}
		if err := subprocess.StartWithLaunchNiceness(spec.Logger, spec.Niceness, command, command.Start); err != nil {
			return fmt.Errorf("terminal pipe: start %q: %w", args[0], err)
		}
		*spec.created = true
		// Only the child may hold the read end when its decision to close stdin must interrupt the writer.
		if spec.CredentialStdin {
			if err := closeReader(); err != nil {
				killErr := forcePipeCommand(command)
				return errors.Join(err, killErr, normalizeExecWaitError(command.Wait()))
			}
		}
		startedAt, err := procutil.StartedAt(command.Process.Pid)
		if err != nil {
			killErr := forcePipeCommand(command)
			waitErr := command.Wait()
			return errors.Join(
				fmt.Errorf("terminal pipe: observe %q start time: %w", args[0], err),
				killErr,
				normalizeExecWaitError(waitErr),
			)
		}
		if err := registerPipeCommand(command); err != nil {
			killErr := forcePipeCommand(command)
			waitErr := command.Wait()
			return errors.Join(
				fmt.Errorf("terminal pipe: register %q: %w", args[0], err),
				killErr,
				normalizeExecWaitError(waitErr),
			)
		}
		p.recordCommand(command, startedAt)
		p.signalReady(nil)
		waitErr := command.Wait()
		canceled := ctx.Err() != nil
		if canceled {
			// A cancel hides the success of the leader behind the context error. The process state is exact.
			waitErr = nil
		}
		commandExit := classifyExit(waitErr, command)
		forced := false
		descendantErr := escalatePipeCommand(command, processGroupGrace, func() { forced = true })
		p.recordCommandExit(command, commandExit, forced && !canceled, descendantErr)
		if canceled {
			// The owner ordered this stop, so only a group that survived it is a failure.
			if err := errors.Join(cancellationErr, descendantErr); err != nil {
				return err
			}
			return ctx.Err()
		}
		return pipeCommandError(args[0], waitErr, descendantErr)
	}
}

// A cleanup error does not change the exit code or signal of the command leader.
// Store the outcome with the exit so later waits can report it without signaling a reused group ID.
func (p *pipeProc) recordCommandExit(command *exec.Cmd, exit Exit, forced bool, cleanupErr error) {
	exit.BackgroundCleanupFailed = cleanupErr != nil
	exit.BackgroundProcessesStopped = forced && cleanupErr == nil
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.command == command {
		p.command = nil
	}
	p.exit = &exit
}

// pipeCommandError reports the end of a command that nobody canceled.
func pipeCommandError(name string, waitErr, descendantErr error) error {
	if waitErr == nil {
		return descendantErr
	}
	exitErr, ok := waitErr.(*exec.ExitError)
	if !ok {
		return errors.Join(fmt.Errorf("terminal pipe: wait %q: %w", name, waitErr), descendantErr)
	}
	if descendantErr != nil {
		return descendantErr
	}
	exitCode := exitErr.ExitCode()
	if exitCode < 0 || exitCode > math.MaxUint8 {
		exitCode = 1
	}
	return interp.ExitStatus(exitCode)
}

func (p *pipeProc) recordCommand(command *exec.Cmd, startedAt time.Time) {
	kernelToken := procutil.CreationProcessToken(command.Process.Pid)
	if identity, err := procutil.InspectProcess(command.Process.Pid); err == nil {
		startedAt = identity.StartedAt
		kernelToken = identity.KernelToken
	}
	p.mu.Lock()
	p.command = command
	p.pid = command.Process.Pid
	p.startedAt = startedAt
	p.kernelToken = kernelToken
	p.mu.Unlock()
}

func (p *pipeProc) Reader() io.Reader { return p.reader }

func (p *pipeProc) PID() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.pid
}

func (p *pipeProc) ProcessGroupID() int { return p.PID() }

func (p *pipeProc) StartedAt() time.Time {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.startedAt
}

func (p *pipeProc) KernelToken() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.kernelToken
}

func (p *pipeProc) Write(input []byte) (int, error) {
	written, err := p.input.Write(input)
	if err != nil {
		return written, fmt.Errorf("terminal pipe: write input: %w", err)
	}
	return written, nil
}

func (p *pipeProc) Resize(uint16, uint16) error { return ErrInteractiveUnavailable }

func (p *pipeProc) Wait(ctx context.Context) (Exit, error) {
	exit, err := p.waiter.wait(ctx)
	if err != nil {
		return exit, err
	}
	p.mu.RLock()
	signal := p.killSignal
	p.mu.RUnlock()
	return reportedExitForSignal(signal, exit), nil
}

func (p *pipeProc) Kill(signal Signal) error                { return p.kill(signal, nil) }
func (p *pipeProc) hangup(grace func() time.Duration) error { return p.kill(SignalHUP, grace) }
func (p *pipeProc) kill(signal Signal, grace func() time.Duration) error {
	p.mu.Lock()
	command := p.command
	if command == nil {
		p.mu.Unlock()
		if signal == SignalKILL || signal == SignalTERM || signal == SignalHUP {
			p.cancel()
			return nil
		}
		return errors.New("terminal pipe: no running external command")
	}
	previousSignal := p.killSignal
	p.killSignal = signal
	p.mu.Unlock()
	if err := signalPipeCommand(command, signal); err != nil {
		p.mu.Lock()
		if p.command == command && p.killSignal == signal {
			p.killSignal = previousSignal
		}
		p.mu.Unlock()
		return fmt.Errorf("terminal pipe: signal: %w", err)
	}
	if signal == SignalHUP || signal == SignalTERM {
		wait := processGroupGrace
		if grace != nil {
			wait = grace()
		}
		if err := escalatePipeCommand(command, wait, func() {
			p.mu.Lock()
			p.killSignal = SignalKILL
			p.mu.Unlock()
		}); err != nil {
			return fmt.Errorf("terminal pipe: escalate process group: %w", err)
		}
	}
	return nil
}

func (p *pipeProc) CloseInput() error {
	p.closeInputOnce.Do(func() { p.closeInputErr = p.input.Close() })
	return p.closeInputErr
}

func (p *pipeProc) Close() error {
	p.closeOnce.Do(func() {
		p.cancel()
		p.closeErr = errors.Join(p.CloseInput(), p.reader.Close())
	})
	return p.closeErr
}

func (p *pipeProc) pipeExit(err error) Exit {
	p.mu.RLock()
	if p.exit != nil {
		exit := *p.exit
		p.mu.RUnlock()
		return exit
	}
	p.mu.RUnlock()
	if status, ok := errors.AsType[interp.ExitStatus](err); ok {
		return Exit{Cause: exitCauseExited, Code: new(int(status))}
	}
	if err == nil {
		return Exit{Cause: exitCauseExited, Code: new(0)}
	}
	return Exit{Cause: exitCauseUnknown}
}

func (p *pipeProc) signalReady(err error) {
	p.readyOnce.Do(func() {
		p.mu.Lock()
		p.startErr = err
		p.mu.Unlock()
		close(p.ready)
	})
}

func normalizeExecWaitError(err error) error {
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	return err
}
