package hooks

import (
	"context"
	"strings"
	"time"
)

const HookLoopExecutionLeaseExtended HookEvent = "loop.execution.lease_extended"

// LoopExecutionLeaseExtendedPayload is delivered after a Loop execution lease heartbeat commits.
type LoopExecutionLeaseExtendedPayload struct {
	PayloadBase
	ProfileID   string    `json:"profile_id"`
	WorkspaceID string    `json:"workspace_id"`
	ExecutionID string    `json:"execution_id"`
	LoopRunID   string    `json:"loop_run_id"`
	LoopName    string    `json:"loop_name"`
	NodeID      string    `json:"node_id"`
	Kind        string    `json:"kind"`
	Attempt     int64     `json:"attempt"`
	SessionID   string    `json:"session_id"`
	AgentName   string    `json:"agent_name,omitempty"`
	Status      string    `json:"status"`
	LeaseUntil  time.Time `json:"lease_until"`
	TokensUsed  int64     `json:"tokens_used"`
}

func (p LoopExecutionLeaseExtendedPayload) HookProfileID() string {
	return strings.TrimSpace(p.ProfileID)
}

func (p LoopExecutionLeaseExtendedPayload) hookSessionContext() SessionContext {
	return SessionContext{
		ProfileID:   p.ProfileID,
		WorkspaceID: p.WorkspaceID,
		SessionID:   p.SessionID,
		AgentName:   p.AgentName,
	}
}

func (h *Hooks) DispatchLoopExecutionLeaseExtended(
	ctx context.Context,
	payload LoopExecutionLeaseExtendedPayload,
) (LoopExecutionLeaseExtendedPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionLeaseExtended, payload,
		dispatchConfig[LoopExecutionLeaseExtendedPayload, LoopObservationPatch]{
			match: func(matcher HookMatcher, payload LoopExecutionLeaseExtendedPayload) bool {
				return matcher.MatchesLoop(LoopContext{
					ExecutionID: payload.ExecutionID,
					ProfileID:   payload.ProfileID,
					WorkspaceID: payload.WorkspaceID,
					LoopRunID:   payload.LoopRunID,
					LoopName:    payload.LoopName,
					NodeID:      payload.NodeID,
					SessionID:   payload.SessionID,
					AgentName:   payload.AgentName,
				})
			},
			apply: applyNoop[LoopExecutionLeaseExtendedPayload, LoopObservationPatch],
		})
}
