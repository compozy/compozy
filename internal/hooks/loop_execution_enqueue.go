package hooks

import (
	"context"
	"time"
)

const HookLoopExecutionEnqueued HookEvent = "loop.execution.enqueued"

// LoopExecutionEnqueuedPayload is delivered after a Loop execution reservation commits.
type LoopExecutionEnqueuedPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	QueuedAt       time.Time `json:"queued_at"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
}

func (h *Hooks) DispatchLoopExecutionEnqueued(
	ctx context.Context,
	payload LoopExecutionEnqueuedPayload,
) (LoopExecutionEnqueuedPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionEnqueued, payload,
		dispatchConfig[LoopExecutionEnqueuedPayload, LoopObservationPatch]{
			match: func(m HookMatcher, p LoopExecutionEnqueuedPayload) bool { return p.matches(m) },
			apply: applyNoop[LoopExecutionEnqueuedPayload, LoopObservationPatch],
		})
}
