package worktree

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// deliveryCommandTimeout bounds one Git command of a commit or a push. The hooks of the user, the size of the
// checkout and the network set its duration, so the short default of the runner stops correct work.
const deliveryCommandTimeout = 15 * time.Minute

// deliveryLimitError reports a command that used all of deliveryCommandTimeout.
type deliveryLimitError struct{ cause error }

func (e *deliveryLimitError) Error() string { return deliveryLimitMessage() + " " + e.cause.Error() }
func (e *deliveryLimitError) Unwrap() error { return e.cause }

func deliveryLimitMessage() string {
	return fmt.Sprintf(
		"Git did not finish in %d minutes. Make the Git hooks faster, or run the command in a terminal.",
		int(deliveryCommandTimeout.Minutes()),
	)
}

// deliveryResultError names the limit only when the command itself used it. A parent deadline stays as it is.
func deliveryResultError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return &deliveryLimitError{cause: err}
	}
	return err
}

// runDeliveryGit runs one command of a commit or a push. onOutput receives the output while the command runs,
// and nil keeps the output for the result only.
func (s *Service) runDeliveryGit(
	ctx context.Context,
	dir string,
	onOutput GitOutputHandler,
	args ...string,
) (stdout, stderr []byte, err error) {
	streaming, canStream := s.runner.(GitBudgetStreamRunner)
	budgeted, canLimit := s.runner.(GitTimeoutRunner)
	switch {
	case onOutput != nil && canStream:
		stdout, stderr, err = streaming.RunStreamingWithTimeout(ctx, dir, deliveryCommandTimeout, onOutput, args...)
	case canLimit:
		stdout, stderr, err = budgeted.RunWithTimeout(ctx, dir, deliveryCommandTimeout, args...)
	default:
		stdout, stderr, err = s.runner.Run(ctx, dir, args...)
	}
	return stdout, stderr, deliveryResultError(ctx, err)
}

// exitHookOutput publishes the output of a commit or push command while its hooks run.
func (s *Service) exitHookOutput(
	ctx context.Context,
	operation ExitOperation,
	action ExitAction,
	phase ExitPhase,
) GitOutputHandler {
	return func(output GitOutput) {
		chunk := redactExitHookChunk(string(output.Chunk))
		if chunk == "" {
			return
		}
		s.emitExit(ctx, EventExitHookOutput, operation, ExitEventPayload{
			OperationID: operation.ID,
			Action:      action,
			Phase:       phase,
			Stream:      string(output.Stream),
			Chunk:       chunk,
		})
	}
}
