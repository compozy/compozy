package worktree

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
)

// gitOutputDrainLimit bounds the wait for output after Git exits. A hook can start a background process that
// keeps the output open.
const gitOutputDrainLimit = 5 * time.Second

// gitCommand is one started Git process that owns its process group.
type gitCommand struct {
	cmd         *exec.Cmd
	args        []string
	stdout      *gitOutputWriter
	stderr      *gitOutputWriter
	closeOutput func()
	waitCh      chan error
}

func (c *gitCommand) wait() {
	c.waitCh <- c.cmd.Wait()
}

func (c *gitCommand) finish(ctx context.Context, waitErr error) ([]byte, []byte, error) {
	if err := procutil.ReleaseCommandProcessGroup(c.cmd); err != nil {
		slog.WarnContext(ctx, "worktree: release git process group failed", "pid", c.cmd.Process.Pid, "error", err)
	}
	c.stdout.Flush()
	c.stderr.Flush()
	// Git itself exited with success, so its result stands.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		slog.WarnContext(ctx, "worktree: a background process kept the git output open",
			"command", redactedGitCommand(c.args))
		waitErr = nil
	}
	if waitErr != nil {
		waitErr = gitCommandError(c.args, c.stderr.String(), waitErr)
	}
	return c.stdout.Bytes(), c.stderr.Bytes(), waitErr
}

// stop asks Git to exit before it kills the group. A killed Git process leaves its index and ref lock files,
// and each later command in the checkout then fails.
func (c *gitCommand) stop(cause error) ([]byte, []byte, error) {
	stopErr := procutil.StopCommandProcessGroup(c.cmd, c.waitCh, procutil.CommandStopGrace)
	if errors.Is(stopErr, procutil.ErrCommandNotReaped) {
		// The process can still write to the buffers, so they are not safe to read.
		c.closeOutput()
		return nil, nil, errors.Join(gitCommandError(c.args, "", cause), stopErr)
	}
	c.stdout.Flush()
	c.stderr.Flush()
	return c.stdout.Bytes(), c.stderr.Bytes(), errors.Join(gitCommandError(c.args, c.stderr.String(), cause), stopErr)
}

// serializeGitOutput keeps the two output streams from calling onOutput at the same time. No call reaches
// onOutput after the returned close function returns.
func serializeGitOutput(onOutput GitOutputHandler) (GitOutputHandler, func()) {
	if onOutput == nil {
		return nil, func() {}
	}
	var mu sync.Mutex
	closed := false
	emit := func(output GitOutput) {
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			onOutput(output)
		}
	}
	return emit, func() {
		mu.Lock()
		defer mu.Unlock()
		closed = true
	}
}

func redactedGitCommand(args []string) string {
	return diagnostics.RedactAndBound(strings.Join(args, " "), 2048)
}

var errGitStart = errors.New("worktree: start git")

func gitStartError(args []string, cause error) error {
	return fmt.Errorf("%w %q: %w", errGitStart, redactedGitCommand(args), cause)
}

func gitCommandError(args []string, stderr string, cause error) error {
	command := redactedGitCommand(args)
	detail := diagnostics.RedactAndBound(strings.TrimSpace(stderr), setupDiagnosticLimit)
	if detail == "" {
		return fmt.Errorf("worktree: git %q: %w", command, cause)
	}
	return fmt.Errorf("worktree: git %q: %s: %w", command, detail, cause)
}
