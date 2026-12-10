package loop

import (
	"fmt"

	"github.com/compozy/compozy/internal/loop/dsl"
)

const initialGoalSegmentEpoch int64 = 1

// GoalSegmentRunID returns the epoch-scoped execution identity for one Goal segment.
func GoalSegmentRunID(
	loopRunID RunID,
	generation int,
	nodeID dsl.NodeID,
	itemIndex int,
	controlEpoch int64,
) string {
	return fmt.Sprintf(
		"%s:goal-segment:%d",
		coordinatorNodeRunID(loopRunID, generation, nodeID, itemIndex),
		controlEpoch,
	)
}

// GoalSegmentIdempotencyKey returns the epoch-scoped deduplication key for one Goal segment.
func GoalSegmentIdempotencyKey(
	loopRunID RunID,
	generation int,
	nodeID dsl.NodeID,
	itemIndex int,
	controlEpoch int64,
) string {
	return fmt.Sprintf(
		"%s:goal-segment:%d",
		coordinatorNodeIdempotencyKey(loopRunID, generation, nodeID, itemIndex),
		controlEpoch,
	)
}
