package hooks

import (
	"context"
	"time"
)

const HookLoopExecutionReleased HookEvent = "loop.execution.released"

// LoopExecutionReleasedPayload is delivered after a Loop execution lease is released.
type LoopExecutionReleasedPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	Status             string    `json:"status"`
	PreviousStatus     string    `json:"previous_status"`
	PreviousLeaseUntil time.Time `json:"previous_lease_until"`
	Reason             string    `json:"reason,omitempty"`
}

func (h *Hooks) DispatchLoopExecutionReleased(
	ctx context.Context,
	payload LoopExecutionReleasedPayload,
) (LoopExecutionReleasedPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionReleased, payload,
		dispatchConfig[LoopExecutionReleasedPayload, LoopObservationPatch]{
			match: func(m HookMatcher, p LoopExecutionReleasedPayload) bool { return p.matches(m) },
			apply: applyNoop[LoopExecutionReleasedPayload, LoopObservationPatch],
		})
}
