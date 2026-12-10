package hooks

import (
	"context"
	"time"
)

const (
	HookLoopExecutionLeaseExpired   HookEvent = "loop.execution.lease_expired"
	HookLoopExecutionLeaseRecovered HookEvent = "loop.execution.lease_recovered"
)

// LoopExecutionLeaseExpiredPayload is delivered after an expired Loop execution lease is detected and committed.
type LoopExecutionLeaseExpiredPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	Status             string    `json:"status"`
	PreviousStatus     string    `json:"previous_status"`
	PreviousSessionID  string    `json:"previous_session_id,omitempty"`
	PreviousLeaseUntil time.Time `json:"previous_lease_until"`
	ExpiredAt          time.Time `json:"expired_at"`
	RecoveryCount      int64     `json:"recovery_count"`
	Reason             string    `json:"reason,omitempty"`
}

// LoopExecutionLeaseRecoveredPayload is delivered after expired Loop execution lease recovery commits.
type LoopExecutionLeaseRecoveredPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	Status             string    `json:"status"`
	PreviousStatus     string    `json:"previous_status"`
	PreviousSessionID  string    `json:"previous_session_id,omitempty"`
	PreviousLeaseUntil time.Time `json:"previous_lease_until"`
	RecoveredAt        time.Time `json:"recovered_at"`
	RecoveryAction     string    `json:"recovery_action,omitempty"`
	RecoveryReason     string    `json:"recovery_reason,omitempty"`
	RecoveryCount      int64     `json:"recovery_count"`
}

func (h *Hooks) DispatchLoopExecutionLeaseExpired(
	ctx context.Context,
	payload LoopExecutionLeaseExpiredPayload,
) (LoopExecutionLeaseExpiredPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionLeaseExpired, payload,
		dispatchConfig[LoopExecutionLeaseExpiredPayload, LoopObservationPatch]{
			match: func(m HookMatcher, p LoopExecutionLeaseExpiredPayload) bool { return p.matches(m) },
			apply: applyNoop[LoopExecutionLeaseExpiredPayload, LoopObservationPatch],
		})
}

func (h *Hooks) DispatchLoopExecutionLeaseRecovered(
	ctx context.Context,
	payload LoopExecutionLeaseRecoveredPayload,
) (LoopExecutionLeaseRecoveredPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionLeaseRecovered, payload,
		dispatchConfig[LoopExecutionLeaseRecoveredPayload, LoopObservationPatch]{
			match: func(m HookMatcher, p LoopExecutionLeaseRecoveredPayload) bool { return p.matches(m) },
			apply: applyNoop[LoopExecutionLeaseRecoveredPayload, LoopObservationPatch],
		})
}
