package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// confirmFlagRequiredRelease is the release that requires --yes when no person can answer.
// Remove the warning of confirmDestructive in that release and return an error.
const confirmFlagRequiredRelease = "v0.10.0"

// readUntilCanceled runs a blocking read and returns when the read or the context ends.
// Nothing can interrupt a terminal read in a portable way. After Ctrl-C the read stays behind,
// the command returns, and the read ends with the process.
func readUntilCanceled[T any](ctx context.Context, read func() (T, error)) (T, error) {
	return readWithNotice(ctx, 0, nil, read)
}

// readWithNotice is readUntilCanceled with one call of notice when the read takes longer than delay.
func readWithNotice[T any](
	ctx context.Context,
	delay time.Duration,
	notice func(),
	read func() (T, error),
) (T, error) {
	var zero T
	if ctx == nil {
		// Cobra sets the context of a command only when the command runs.
		return read()
	}
	if err := ctx.Err(); err != nil {
		return zero, promptEndError(err)
	}
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := read()
		done <- result{value: value, err: err}
	}()
	var slow <-chan time.Time
	if notice != nil {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		slow = timer.C
	}
	for {
		select {
		case answer := <-done:
			return answer.value, answer.err
		case <-slow:
			notice()
		case <-ctx.Done():
			return zero, promptEndError(ctx.Err())
		}
	}
}

func promptEndError(err error) error {
	if errors.Is(err, context.Canceled) {
		return stoppedByUserError(err)
	}
	return err
}

// promptReadError adds the label to a failed read. The end of a prompt by the user needs no label.
func promptReadError(label string, err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return wrapCLIError(label, err)
}

// readPromptAnswer reads one line after a question. It returns io.EOF with the text when the input
// ends before the line. A canceled read ends the line of the question, so the error starts its own.
func readPromptAnswer(ctx context.Context, input io.Reader, output io.Writer) (string, error) {
	line, err := readUntilCanceled(ctx, func() (string, error) {
		return bufio.NewReader(input).ReadString('\n')
	})
	return line, endCanceledPrompt(ctx, output, err)
}

// readPromptLine reads one answer. The end of the input also ends the answer.
func readPromptLine(ctx context.Context, input io.Reader, output io.Writer, label string) (string, error) {
	line, err := readPromptAnswer(ctx, input, output)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return line, promptReadError(label, err)
}

func endCanceledPrompt(ctx context.Context, output io.Writer, err error) error {
	if err == nil || ctx == nil || ctx.Err() == nil {
		return err
	}
	if _, writeErr := fmt.Fprintln(output); writeErr != nil {
		return errors.Join(err, wrapCLIError("cli: end the prompt line", writeErr))
	}
	return err
}

// readCommandInput reads standard input to its end.
func readCommandInput(ctx context.Context, input io.Reader, label string) ([]byte, error) {
	data, err := readUntilCanceled(ctx, func() ([]byte, error) { return io.ReadAll(input) })
	return data, promptReadError(label, err)
}

// readHiddenPrompt runs a read that turns off the terminal echo. A canceled read turns it on again.
func readHiddenPrompt[T any](
	ctx context.Context,
	file *os.File,
	output io.Writer,
	read func() (T, error),
) (T, error) {
	fd := int(file.Fd())
	state, stateErr := term.GetState(fd)
	value, err := readUntilCanceled(ctx, read)
	if err == nil || ctx == nil || ctx.Err() == nil {
		return value, err
	}
	if stateErr == nil {
		if restoreErr := term.Restore(fd, state); restoreErr != nil {
			err = errors.Join(err, wrapCLIError("cli: restore terminal", restoreErr))
		}
	}
	return value, endCanceledPrompt(ctx, output, err)
}

// bindConfirmFlag adds --yes to a command that asks with confirmDestructive.
func bindConfirmFlag(cmd *cobra.Command, yes *bool) {
	cmd.Flags().BoolVar(yes, yesFlagName, false, "Confirm removal without prompting")
}

// confirmDestructive asks a person before a command deletes data that nothing can restore. The
// question names what the command deletes. A script has no person who can answer, so it gets a
// warning until confirmFlagRequiredRelease.
func confirmDestructive(cmd *cobra.Command, deps commandDeps, question string, yes bool) error {
	if yes {
		return nil
	}
	mode, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode != OutputHuman || deps.inputIsTerminal == nil || !deps.inputIsTerminal(cmd.InOrStdin()) {
		// Cobra runs this hook only after a success. A failed command writes only its error.
		cmd.PostRun = func(cmd *cobra.Command, _ []string) {
			cmd.PrintErrf(
				commandLabel(cmd, "warning: %s ran without a confirmation. Add --yes: %s requires it.\n"),
				cmd.CommandPath(),
				confirmFlagRequiredRelease,
			)
		}
		return nil
	}
	if _, err := fmt.Fprint(cmd.ErrOrStderr(), question+humanLabel(" [y/N]")+" "); err != nil {
		return wrapCLIError("cli: write confirmation", err)
	}
	line, err := readPromptLine(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr(), "cli: read confirmation")
	if err != nil {
		return err
	}
	if !promptYes(strings.ToLower(strings.TrimSpace(line))) {
		return cliErrorf("cli: not confirmed; nothing was changed")
	}
	return nil
}
