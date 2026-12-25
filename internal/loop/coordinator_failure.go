package loop

import (
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	coordinatorFailureCodeNode      = "coordinator_failed"
	coordinatorFailureNodeRecovery  = "Correct the node or the data that it reads, then start a new run."
	coordinatorFailureNodeTextLimit = 512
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

// newNodeEvaluationFailureError names the node whose authored value ended the plan. Only a validation
// error describes authored data, so any other cause keeps its own failure.
func newNodeEvaluationFailureError(nodeID dsl.NodeID, cause error) error {
	if !errors.Is(cause, ErrValidation) {
		return cause
	}
	if _, typed := errors.AsType[*coordinatorFailureError](cause); typed {
		return cause
	}
	failure, err := execution.NewCoordinatorFailure(
		coordinatorFailureCodeNode,
		diagnostics.RedactAndBound(
			fmt.Sprintf("Node %q could not be evaluated: %s", nodeID, authoredFailureDetail(cause)),
			coordinatorFailureNodeTextLimit,
		),
		coordinatorFailureNodeRecovery,
	)
	if err != nil {
		return errors.Join(cause, err)
	}
	return &coordinatorFailureError{cause: fmt.Errorf("evaluate node %q: %w", nodeID, cause), failure: failure}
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
