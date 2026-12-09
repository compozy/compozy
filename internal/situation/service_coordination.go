package situation

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
)

func activeExecutionsSorted(executions []execution.Execution) []*execution.Execution {
	active := make([]*execution.Execution, 0, len(executions))
	for i := range executions {
		item := &executions[i]
		if activeExecutionRank(item.Status) < 0 {
			continue
		}
		active = append(active, item)
	}
	slices.SortStableFunc(active, compareActiveExecutions)
	return active
}

func selectActiveExecution(executions []execution.Execution) (*execution.Execution, bool) {
	active := activeExecutionsSorted(executions)
	if len(active) == 0 {
		return nil, false
	}
	return active[0], true
}

func compareActiveExecutions(left, right *execution.Execution) int {
	leftRank := activeExecutionRank(left.Status)
	rightRank := activeExecutionRank(right.Status)
	if leftRank != rightRank {
		return cmp.Compare(leftRank, rightRank)
	}
	leftTime := executionActivityTime(left)
	rightTime := executionActivityTime(right)
	if !leftTime.Equal(rightTime) {
		if leftTime.After(rightTime) {
			return -1
		}
		return 1
	}
	return strings.Compare(left.ID, right.ID)
}

func sortExecutionPointersByAttempt(executions []*execution.Execution) {
	slices.SortStableFunc(executions, func(left, right *execution.Execution) int {
		if left.Attempt != right.Attempt {
			return cmp.Compare(right.Attempt, left.Attempt)
		}
		leftTime := executionActivityTime(left)
		rightTime := executionActivityTime(right)
		if !leftTime.Equal(rightTime) {
			if leftTime.After(rightTime) {
				return -1
			}
			return 1
		}
		return strings.Compare(left.ID, right.ID)
	})
}

func activeExecutionRank(status execution.Status) int {
	switch status.Normalize() {
	case execution.StatusRunning:
		return 0
	case execution.StatusStarting:
		return 1
	case execution.StatusClaimed:
		return 2
	case execution.StatusQueued:
		return 3
	default:
		return -1
	}
}

func executionActivityTime(exec *execution.Execution) time.Time {
	return latestTime(exec.QueuedAt, exec.ClaimedAt, exec.StartedAt, exec.EndedAt)
}
