package subprocess

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	exec "os/exec"

	"sync"
	"time"

	"github.com/compozy/compozy/internal/toolruntime"
)

const (
	// DefaultMaxMessageBytes bounds each extension protocol frame.
	DefaultMaxMessageBytes  = 10 << 20
	defaultShutdownTimeout  = 10 * time.Second
	defaultPostSignalGrace  = 250 * time.Millisecond
	defaultProcessGroupWait = time.Second
	// defaultStderrDrainWait bounds Wait after the leader exits and a child still holds its stderr.
	// It is below the last wait of a shutdown, so such a child cannot fail the shutdown.
	defaultStderrDrainWait     = 500 * time.Millisecond
	defaultHealthFailureThresh = 2

	initializeMethod = "initialize"
	shutdownMethod   = "shutdown"
)

var (
	// ErrNotInitialized reports that an operational request was attempted before initialize completed.
	ErrNotInitialized = errors.New("subprocess: not initialized")
	// ErrShutdownInProgress reports that the process is draining and will not accept new requests.
	ErrShutdownInProgress = errors.New("subprocess: shutdown in progress")
	// ErrTransportDisabled reports that JSON-RPC transport methods were called on a raw-process launch.
	ErrTransportDisabled = errors.New("subprocess: transport disabled")
)

type processState int

const (
	processStateStarting processState = iota
	processStateReady
	processStateDraining
	processStateStopped
)

// LaunchConfig configures a managed subprocess.
type LaunchConfig struct {
	Command string
	// Executable carries a previously resolved absolute path so callers can bind
	// validation and launch to one executable identity without a second PATH lookup.
	Executable string
	Args       []string
	Dir        string
	// Env inherits when nil; explicit empty excludes parent entries except OS-required variables.
	Env []string

	Logger *slog.Logger

	// StderrSink receives stderr only after StderrTransform has scrubbed it.
	StderrSink io.Writer
	// StderrTransform scrubs complete stderr records before diagnostic capture or forwarding.
	StderrTransform func(string) string

	// DisableTransport leaves stdout unread so callers like ACP can attach their own protocol layer.
	DisableTransport bool

	// TrackInbound registers a request before asynchronous dispatch. It must not block on I/O.
	TrackInbound InboundTracker

	// MaxMessageBytes bounds a single encoded JSON-RPC frame when transport is enabled.
	MaxMessageBytes int

	// ShutdownTimeout bounds the cooperative shutdown wait before signal escalation.
	ShutdownTimeout time.Duration
	// PostSignalGrace bounds the wait between SIGTERM and SIGKILL escalation.
	PostSignalGrace time.Duration
	// ShutdownReason is sent as the shutdown RPC reason when transport is enabled.
	ShutdownReason string

	// HealthFailureThreshold overrides the consecutive probe failures needed to mark the process unhealthy.
	HealthFailureThreshold int

	// Niceness lowers the CPU scheduling priority of the launched process group
	// on Unix so descendants inherit it; zero leaves the priority unchanged.
	// Failure to apply it is logged and never fails the launch.
	Niceness int

	// ProcessRegistry checkpoints ownership for long-running subprocesses.
	ProcessRegistry *toolruntime.Registry
	ProcessRecord   toolruntime.RegisterConfig
}

// Process manages one subprocess and its optional JSON-RPC transport.
type Process struct {
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	stdout         io.ReadCloser
	stderr         *boundedBuffer
	stderrPipeline *stderrPipeline
	logger         *slog.Logger

	transport *transport

	lifecycleCtx    context.Context
	cancelLifecycle context.CancelFunc

	done          chan struct{}
	waitMu        sync.RWMutex
	waitErr       error
	exitStatusMu  sync.RWMutex
	exitStatus    ExitStatus
	hasExitStatus bool
	stopRequested bool
	stopMu        sync.RWMutex
	closeInputMu  sync.Mutex
	inputClosed   bool

	stateMu sync.RWMutex
	state   processState

	transportErrMu sync.RWMutex
	transportErr   error
	shutdownMu     sync.Mutex
	shutdownOp     *processShutdownOperation

	shutdownTimeout time.Duration
	postSignalGrace time.Duration
	shutdownReason  string

	healthThreshold int
	health          healthMonitor
	processRecord   *toolruntime.Handle
}

type launchRuntimeConfig struct {
	logger          *slog.Logger
	maxMessageBytes int
	shutdownTimeout time.Duration
	postSignalGrace time.Duration
	healthThreshold int
}

// Launch starts a managed subprocess and optionally attaches the shared JSON-RPC transport.
func Launch(ctx context.Context, cfg LaunchConfig) (*Process, error) {
	if ctx == nil {
		return nil, errors.New("subprocess: context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.Command == "" {
		return nil, errors.New("subprocess: command is required")
	}

	runtime := resolveLaunchRuntime(cfg)
	cmd, stdin, stdout, stderr, stderrPipeline, err := startManagedCommand(ctx, cfg)
	if err != nil {
		return nil, err
	}
	lifecycleCtx, cancelLifecycle := context.WithCancel(context.Background())
	process := &Process{
		cmd:             cmd,
		stdin:           stdin,
		stdout:          stdout,
		stderr:          stderr,
		stderrPipeline:  stderrPipeline,
		logger:          runtime.logger,
		lifecycleCtx:    lifecycleCtx,
		cancelLifecycle: cancelLifecycle,
		done:            make(chan struct{}),
		state:           processStateStarting,
		shutdownTimeout: runtime.shutdownTimeout,
		postSignalGrace: runtime.postSignalGrace,
		shutdownReason:  cfg.defaultShutdownReason(),
		healthThreshold: runtime.healthThreshold,
	}
	ApplyLaunchNiceness(runtime.logger, process.PID(), cfg.Niceness)
	if cfg.ProcessRegistry != nil {
		recordCfg := cfg.ProcessRecord
		if recordCfg.Source == "" {
			recordCfg.Source = toolruntime.ProcessSourceSubprocess
		}
		recordCfg.PID = process.PID()
		if recordCfg.ProcessGroupID <= 0 {
			recordCfg.ProcessGroupID = process.PID()
		}
		if recordCfg.Command == "" {
			recordCfg.Command = cfg.Command
		}
		if recordCfg.Args == nil {
			recordCfg.Args = append([]string(nil), cfg.Args...)
		}
		if recordCfg.Cwd == "" {
			recordCfg.Cwd = cfg.Dir
		}
		recordCfg.Interrupt = func(ctx context.Context, _ toolruntime.ProcessRecord) error {
			return process.Shutdown(ctx)
		}
		handle, err := cfg.ProcessRegistry.Register(ctx, recordCfg)
		if err != nil {
			cancelLifecycle()
			return nil, errors.Join(
				fmt.Errorf("subprocess: register process record: %w", err),
				cleanupStartedManagedCommand(cmd),
				closeCommandPipes(stdout),
			)
		}
		process.processRecord = handle
	}

	if !cfg.DisableTransport {
		process.transport = newTransport(process, runtime.maxMessageBytes)
		process.transport.trackInbound = cfg.TrackInbound
		process.transport.start()
	}

	waitCtx := context.WithoutCancel(ctx)
	go process.waitForExit(waitCtx)

	return process, nil
}

func resolveLaunchRuntime(cfg LaunchConfig) launchRuntimeConfig {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	maxMessageBytes := cfg.MaxMessageBytes
	if maxMessageBytes <= 0 {
		maxMessageBytes = DefaultMaxMessageBytes
	}

	shutdownTimeout := cfg.ShutdownTimeout
	if shutdownTimeout <= 0 {
		shutdownTimeout = defaultShutdownTimeout
	}

	postSignalGrace := cfg.PostSignalGrace
	if postSignalGrace <= 0 {
		postSignalGrace = defaultPostSignalGrace
	}

	healthThreshold := cfg.HealthFailureThreshold
	if healthThreshold <= 0 {
		healthThreshold = defaultHealthFailureThresh
	}

	return launchRuntimeConfig{
		logger:          logger,
		maxMessageBytes: maxMessageBytes,
		shutdownTimeout: shutdownTimeout,
		postSignalGrace: postSignalGrace,
		healthThreshold: healthThreshold,
	}
}

// startManagedCommand binds executable resolution, priority inheritance, and process ownership.
func startManagedCommand(
	ctx context.Context,
	cfg LaunchConfig,
) (*exec.Cmd, io.WriteCloser, io.ReadCloser, *boundedBuffer, *stderrPipeline, error) {
	environment := effectiveEnvironment(cfg.Env)
	commandPath, commandArgs, err := resolvedCommand(
		cfg.Command,
		cfg.Executable,
		cfg.Args,
		environment,
		cfg.Dir,
	)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}

	cmd := &exec.Cmd{
		Path: commandPath,
		Args: commandArgs,
	}
	configureManagedCommand(cmd)
	cmd.Dir = cfg.Dir
	cmd.Env = environment
	if err := applyWindowsBatchShaping(ctx, cmd); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("subprocess: start %q: %w", cfg.Command, err)
	}

	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("subprocess: open stdout pipe: %w", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, nil, errors.Join(
			fmt.Errorf("subprocess: open stdin pipe: %w", err),
			closeCommandPipes(stdout, stdoutWriter),
		)
	}
	// An explicitly owned pipe keeps Wait from closing unread stdout.
	cmd.Stdout = stdoutWriter

	stderr := &boundedBuffer{limit: 128 * 1024}
	stderrPipeline := newStderrPipeline(stderr, cfg.StderrSink, cfg.StderrTransform)
	cmd.Stderr = stderrPipeline
	cmd.WaitDelay = defaultStderrDrainWait
	start := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return cmd.Start()
	}
	if err := StartWithLaunchNiceness(resolveLaunchRuntime(cfg).logger, cfg.Niceness, cmd, start); err != nil {
		return nil, nil, nil, nil, nil, errors.Join(
			fmt.Errorf("subprocess: start %q: %w", cfg.Command, err),
			closeCommandPipes(stdin, stdout, stdoutWriter),
		)
	}
	if err := stdoutWriter.Close(); err != nil {
		return nil, nil, nil, nil, nil, errors.Join(
			fmt.Errorf("subprocess: close parent stdout writer: %w", err),
			cleanupStartedManagedCommand(cmd),
			closeCommandPipes(stdin, stdout),
		)
	}
	if err := registerManagedCommand(cmd); err != nil {
		cleanupErr := cleanupStartedManagedCommand(cmd)
		return nil, nil, nil, nil, nil, errors.Join(
			fmt.Errorf("subprocess: register process tree for %q: %w", cfg.Command, err),
			cleanupErr,
			closeCommandPipes(stdin, stdout),
		)
	}

	return cmd, stdin, newStdoutReader(stdout), stderr, stderrPipeline, nil
}

func cleanupStartedManagedCommand(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	var errs []error
	if err := killManagedProcess(cmd); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: kill after start cleanup: %w", err))
	}
	if err := waitManagedCommand(cmd); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: wait after start cleanup: %w", err))
	}
	if err := forceManagedProcessGroupExit(cmd, defaultProcessGroupWait); err != nil {
		errs = append(errs, fmt.Errorf("subprocess: wait for process tree after start cleanup: %w", err))
	}
	return errors.Join(errs...)
}
