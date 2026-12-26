package gitsrc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/download"
	"github.com/compozy/compozy/internal/procutil"
)

const (
	gitProgressFlag       = "--progress"
	gitStallLimit         = 30 * time.Second
	gitOutputDelay        = time.Second
	gitMessagesLimit      = 4 << 10
	defaultGitOutputBytes = 16 << 20
)

// gitCommand runs one Git process without the configuration, the credentials and the prompts of the user.
type gitCommand struct {
	executable string
	stdout     io.Writer
	// stall bounds the silence of a transfer, which reports its progress about once per second.
	stall time.Duration
}

func runGitCommand(ctx context.Context, executable string, args ...string) error {
	return gitCommand{executable: executable, stall: gitStallLimit}.run(ctx, args...)
}

// Git can print one line per remote tag. Refuse an oversized listing instead of comparing a partial result.
type gitOutputBuffer struct {
	strings.Builder
	limit int
}

func (b *gitOutputBuffer) Write(data []byte) (int, error) {
	if len(data) > b.limit-b.Len() {
		return 0, fmt.Errorf("gitsrc: Git output exceeds %d bytes", b.limit)
	}
	return b.Builder.Write(data)
}

func runGitOutput(ctx context.Context, executable string, args ...string) (string, error) {
	return runGitOutputWithLimit(ctx, executable, defaultGitOutputBytes, args...)
}

func runGitOutputWithLimit(ctx context.Context, executable string, limit int, args ...string) (string, error) {
	output := gitOutputBuffer{limit: limit}
	command := gitCommand{executable: executable, stdout: &output, stall: gitStallLimit}
	if err := command.run(ctx, args...); err != nil {
		return "", err
	}
	return output.String(), nil
}

// run ends the complete process group with ctx, because a transport helper of Git keeps the output pipes open.
func (g gitCommand) run(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	messages := diagnostics.NewTailBuffer(gitMessagesLimit)
	// #nosec G204 -- the executable is the resolved Git binary and the arguments go without a shell.
	command := exec.CommandContext(ctx, g.executable, args...)
	command.Env = isolatedGitEnvironment()
	command.Stdout = g.stdout
	command.Stderr = messages
	command.WaitDelay = gitOutputDelay
	procutil.ConfigureCommandProcessGroup(command)
	command.Cancel = func() error { return procutil.SignalCommandProcessGroup(command, syscall.SIGKILL) }
	if slices.Contains(args, gitProgressFlag) {
		silence := time.AfterFunc(g.stall, func() { cancel(&download.StallError{Limit: g.stall}) })
		defer silence.Stop()
		command.Stderr = &progressWatch{messages: messages, silence: silence, limit: g.stall}
	}
	if err := command.Start(); err != nil {
		return newGitFailure("", err)
	}
	if err := procutil.RegisterCommandProcessGroup(command); err != nil {
		return errors.Join(newGitFailure("", err), command.Cancel(), command.Wait())
	}
	err := errors.Join(command.Wait(), procutil.ReleaseCommandProcessGroup(command))
	if err == nil {
		return nil
	}
	if stalled, ok := errors.AsType[*download.StallError](context.Cause(ctx)); ok {
		return fmt.Errorf("%w: %w", ErrHostUnreachable, stalled)
	}
	return newGitFailure(messages.String(), err)
}

// progressWatch starts the stall limit again for each message.
type progressWatch struct {
	messages io.Writer
	silence  *time.Timer
	limit    time.Duration
}

var _ io.Writer = (*progressWatch)(nil)

func (w *progressWatch) Write(message []byte) (int, error) {
	w.silence.Reset(w.limit)
	return w.messages.Write(message)
}

// newGitFailure keeps the messages of Git. It drops the progress and the lines that the server wrote.
func newGitFailure(messages string, cause error) error {
	lines := strings.FieldsFunc(messages, func(char rune) bool { return char == '\n' || char == '\r' })
	lines = slices.DeleteFunc(lines, func(line string) bool {
		return !strings.HasPrefix(line, "fatal: ") && !strings.HasPrefix(line, "error: ")
	})
	text := strings.Join(lines, "; ")
	failure := fmt.Errorf("run git: %w", cause)
	if text != "" {
		failure = fmt.Errorf("%w: %s", failure, diagnostics.RedactAndBound(text, gitMessagesLimit))
	}
	for _, known := range gitFailurePhrases {
		if slices.ContainsFunc(known.phrases, func(phrase string) bool { return strings.Contains(text, phrase) }) {
			return fmt.Errorf("%w: %w", known.kind, failure)
		}
	}
	return failure
}

// gitFailurePhrases are the untranslated messages of Git and curl for the failures that a person can correct.
var gitFailurePhrases = []struct {
	kind    error
	phrases []string
}{
	{ErrAuthenticationRequired, []string{
		"could not read Username", "could not read Password", "Authentication failed", "returned error: 403",
	}},
	{ErrRepositoryNotFound, []string{"' not found"}},
	{ErrRefNotFound, []string{
		"not found in upstream", "couldn't find remote ref", "not our ref", "unadvertised object",
		"Needed a single revision",
	}},
	{ErrHostUnreachable, []string{
		"Failed to connect", "Couldn't connect to server", "Connection refused", "timed out", "Could not resolve host",
	}},
}
