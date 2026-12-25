package worktree

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"golang.org/x/sys/execabs"
)

const (
	defaultGitTimeout      = 30 * time.Second
	maxGitOutputBytes      = 1 << 20
	maxGitStreamChunkBytes = 64 << 10
)

type GitRunner interface {
	Run(context.Context, string, ...string) ([]byte, []byte, error)
}

type GitOutputStream string

const (
	GitOutputStdout GitOutputStream = "stdout"
	GitOutputStderr GitOutputStream = "stderr"
)

type GitOutput struct {
	Stream GitOutputStream
	Chunk  []byte
}

type GitOutputHandler func(GitOutput)

type StreamingGitRunner interface {
	RunStreaming(context.Context, string, GitOutputHandler, ...string) ([]byte, []byte, error)
}

type GitInputRunner interface {
	RunWithInput(context.Context, string, string, ...string) ([]byte, []byte, error)
}

type GitIndexRunner interface {
	RunWithIndex(context.Context, string, string, ...string) ([]byte, []byte, error)
}

// GitTimeoutRunner runs one command under its own budget instead of the
// runner default, for operations whose duration scales with the checkout.
type GitTimeoutRunner interface {
	RunWithTimeout(context.Context, string, time.Duration, ...string) ([]byte, []byte, error)
}

type RealGitRunner struct {
	executable string
	timeout    time.Duration
	drainLimit time.Duration
	environ    func() []string
}

type cappedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

type gitOutputWriter struct {
	buffer   *cappedBuffer
	pending  []byte
	stream   GitOutputStream
	onOutput GitOutputHandler
}

func (w *gitOutputWriter) Write(value []byte) (int, error) {
	if w.buffer == nil {
		w.buffer = newCappedBuffer(maxGitOutputBytes)
	}
	written, err := w.buffer.Write(value)
	if err != nil {
		return written, err
	}
	if w.onOutput != nil && written > 0 {
		w.pending = append(w.pending, value[:written]...)
		for {
			newline := bytes.IndexByte(w.pending, '\n')
			if newline < 0 {
				break
			}
			w.emitPending(newline + 1)
		}
		for len(w.pending) >= maxGitStreamChunkBytes {
			w.emitPending(maxGitStreamChunkBytes)
		}
	}
	return written, nil
}

func (w *gitOutputWriter) Flush() {
	if len(w.pending) > 0 {
		w.emitPending(len(w.pending))
	}
}

func (w *gitOutputWriter) emitPending(length int) {
	w.onOutput(GitOutput{Stream: w.stream, Chunk: append([]byte(nil), w.pending[:length]...)})
	w.pending = w.pending[length:]
}

func (w *gitOutputWriter) Bytes() []byte {
	if w.buffer == nil {
		return nil
	}
	return w.buffer.Bytes()
}

func (w *gitOutputWriter) String() string {
	if w.buffer == nil {
		return ""
	}
	return w.buffer.String()
}

func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

func (b *cappedBuffer) Write(value []byte) (int, error) {
	written := len(value)
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			value = value[:remaining]
		}
		if _, err := b.buffer.Write(value); err != nil {
			return 0, err
		}
	}
	return written, nil
}

func (b *cappedBuffer) String() string {
	return b.buffer.String()
}

func (b *cappedBuffer) Bytes() []byte {
	return b.buffer.Bytes()
}

func NewRealGitRunner(timeout time.Duration) (*RealGitRunner, error) {
	path, err := findGit()
	if err != nil {
		return nil, err
	}
	runner := NewDeferredGitRunner(timeout)
	runner.executable = path
	return runner, nil
}

// NewDeferredGitRunner looks for Git at each command, so an installation of Git needs no restart.
func NewDeferredGitRunner(timeout time.Duration) *RealGitRunner {
	if timeout <= 0 {
		timeout = defaultGitTimeout
	}
	return &RealGitRunner{timeout: timeout, environ: os.Environ}
}

func findGit() (string, error) {
	path, err := execabs.LookPath("git")
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrGitUnavailable, err)
	}
	return path, nil
}

func (r *RealGitRunner) gitExecutable() (string, error) {
	if r == nil {
		return "", ErrGitUnavailable
	}
	if r.executable != "" {
		return r.executable, nil
	}
	return findGit()
}

func (r *RealGitRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	return r.run(ctx, dir, nil, args...)
}

func (r *RealGitRunner) RunStreaming(
	ctx context.Context,
	dir string,
	onOutput GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	return r.run(ctx, dir, onOutput, args...)
}

func (r *RealGitRunner) run(
	ctx context.Context,
	dir string,
	onOutput GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, "", "", onOutput, 0, nil, args...)
}

// RunWithIndex uses the delivery limit. A new index has no file data, so Git reads the complete checkout.
func (r *RealGitRunner) RunWithIndex(ctx context.Context, dir, index string, args ...string) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, index, "", nil, deliveryCommandTimeout, nil, args...)
}

func (r *RealGitRunner) RunWithInput(ctx context.Context, dir, input string, args ...string) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, "", input, nil, 0, nil, args...)
}

func (r *RealGitRunner) RunWithTimeout(
	ctx context.Context,
	dir string,
	timeout time.Duration,
	args ...string,
) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, "", "", nil, timeout, nil, args...)
}

func (r *RealGitRunner) runCommand(
	ctx context.Context,
	dir, index, input string,
	onOutput GitOutputHandler,
	timeout time.Duration,
	options *moveGitOptions,
	args ...string,
) ([]byte, []byte, error) {
	executable, err := r.gitExecutable()
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, gitStartError(args, err)
	}
	// Cancellation goes through gitCommand.stop, because exec.CommandContext kills at once.
	// The executable comes from the operator environment; callers supply structured git arguments.
	cmd := execabs.CommandContext(context.WithoutCancel(ctx), executable, args...) // #nosec G204
	cmd.WaitDelay = cmp.Or(r.drainLimit, gitOutputDrainLimit)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = gitEnvironment(r.environ())
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	procutil.ConfigureCommandProcessGroup(cmd)
	emit, closeOutput := serializeGitOutput(onOutput)
	command := &gitCommand{
		cmd:         cmd,
		args:        args,
		stdout:      &gitOutputWriter{stream: GitOutputStdout, onOutput: emit},
		stderr:      &gitOutputWriter{stream: GitOutputStderr, onOutput: emit},
		closeOutput: closeOutput,
		waitCh:      make(chan error, 1),
	}
	cmd.Stdout, cmd.Stderr = command.stdout, command.stderr
	if options != nil {
		options.configureCommand(cmd)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, gitStartError(args, err)
	}
	if err := procutil.RegisterCommandProcessGroup(cmd); err != nil {
		killErr := procutil.KillCommandProcessGroupAndWait(cmd, time.Second)
		waitErr := cmd.Wait()
		command.stdout.Flush()
		command.stderr.Flush()
		return command.stdout.Bytes(), command.stderr.Bytes(), errors.Join(
			fmt.Errorf("worktree: register git process group: %w", err), killErr, waitErr,
		)
	}
	go command.wait()
	timer := time.NewTimer(r.commandTimeout(timeout))
	defer timer.Stop()

	select {
	case waitErr := <-command.waitCh:
		return command.finish(ctx, waitErr)
	case <-ctx.Done():
		return command.stop(ctx.Err())
	case <-timer.C:
		return command.stop(context.DeadlineExceeded)
	}
}

// commandTimeout prefers a per-call budget, then the runner's, then the default.
func (r *RealGitRunner) commandTimeout(requested time.Duration) time.Duration {
	if requested > 0 {
		return requested
	}
	if r.timeout > 0 {
		return r.timeout
	}
	return defaultGitTimeout
}

func gitEnvironment(parent []string) []string {
	filtered := make([]string, 0, len(parent)+3)
	for _, entry := range parent {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(name)) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OPTIONAL_LOCKS",
			"GIT_TERMINAL_PROMPT", "GCM_INTERACTIVE":
			continue
		default:
			if redact.IsSensitiveKey(name) || redact.String(entry) != entry {
				continue
			}
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
}

type moveGitOptions struct {
	input      io.Reader
	output     io.Writer
	index      string
	objects    string
	alternates string
	protocols  string
	timeout    time.Duration
	locale     GitLocale
}

type moveGitRunner interface {
	runMoveGit(context.Context, string, moveGitOptions, ...string) error
}

func (r *RealGitRunner) runMoveGit(ctx context.Context, dir string, options moveGitOptions, args ...string) error {
	_, _, err := r.runCommand(ctx, dir, options.index, "", nil, options.timeout, &options, args...)
	return err
}

var _ moveGitRunner = (*RealGitRunner)(nil)

var _ GitRunner = (*RealGitRunner)(nil)
var _ StreamingGitRunner = (*RealGitRunner)(nil)

var _ GitIndexRunner = (*RealGitRunner)(nil)

var _ GitInputRunner = (*RealGitRunner)(nil)

var _ GitTimeoutRunner = (*RealGitRunner)(nil)

func (options *moveGitOptions) configureCommand(cmd *exec.Cmd) {
	if options.input != nil {
		cmd.Stdin = options.input
	}
	if options.output != nil {
		cmd.Stdout = options.output
	}
	if options.protocols != "" {
		cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL="+options.protocols)
	}
	cmd.Env = append(cmd.Env, options.locale.environment(cmd.Env)...)
	if options.objects != "" {
		cmd.Env = append(cmd.Env,
			"GIT_OBJECT_DIRECTORY="+options.objects,
			"GIT_ALTERNATE_OBJECT_DIRECTORIES="+options.alternates,
		)
	}
}

// GitBudgetStreamRunner streams output under a caller budget. RunStreaming always
// uses the runner default, and Run caps output at 1 MiB.
type GitBudgetStreamRunner interface {
	RunStreamingWithTimeout(context.Context, string, time.Duration, GitOutputHandler, ...string) ([]byte, []byte, error)
}

var _ GitBudgetStreamRunner = (*RealGitRunner)(nil)

func (r *RealGitRunner) RunStreamingWithTimeout(
	ctx context.Context,
	dir string,
	timeout time.Duration,
	output GitOutputHandler,
	args ...string,
) ([]byte, []byte, error) {
	return r.runCommand(ctx, dir, "", "", output, timeout, nil, args...)
}
