package loop

import (
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	coordinatorFailureCodeWatchPoll = "watch_poll_failed"
	coordinatorFailureWatchCause    = "The watch source failed before it could produce a generation."
	coordinatorFailureWatchRecovery = "Verify the Loop watch provider and workspace prerequisites, then start a new run."
)

type coordinatorFailureError struct {
	cause   error
	failure execution.Failure
}

func newWatchPollFailureError(cause error) error {
	failure, err := execution.NewCoordinatorFailure(
		coordinatorFailureCodeWatchPoll,
		coordinatorFailureWatchCause,
		coordinatorFailureWatchRecovery,
	)
	if err != nil {
		return errors.Join(cause, err)
	}
	return &coordinatorFailureError{cause: cause, failure: failure}
}

func (e *coordinatorFailureError) Error() string {
	return fmt.Sprintf("loop coordinator: %v", e.cause)
}

func (e *coordinatorFailureError) Unwrap() error {
	return e.cause
}

func (e *coordinatorFailureError) SafeExecutionFailure() execution.Failure {
	return execution.Failure{
		Error:    e.failure.Error,
		Metadata: cloneRawMessage(e.failure.Metadata),
	}
}
