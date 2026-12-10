package hooks

import (
	"context"
	"encoding/json"
	"strings"
)

const (
	HookLoopExecutionCompleted HookEvent = "loop.execution.completed"
	HookLoopExecutionFailed    HookEvent = "loop.execution.failed"
)

// LoopExecutionTerminalPayload is delivered after a Loop execution settles as completed or failed.
type LoopExecutionTerminalPayload struct {
	PayloadBase
	ProfileID       string          `json:"profile_id"`
	WorkspaceID     string          `json:"workspace_id"`
	ExecutionID     string          `json:"execution_id"`
	LoopRunID       string          `json:"loop_run_id"`
	LoopName        string          `json:"loop_name"`
	NodeID          string          `json:"node_id"`
	Kind            string          `json:"kind"`
	Attempt         int64           `json:"attempt"`
	SessionID       string          `json:"session_id"`
	AgentName       string          `json:"agent_name,omitempty"`
	Status          string          `json:"status"`
	TokensUsed      int64           `json:"tokens_used"`
	ActorKind       string          `json:"actor_kind"`
	ActorID         string          `json:"actor_id"`
	OriginKind      string          `json:"origin_kind"`
	OriginRef       string          `json:"origin_ref"`
	Error           string          `json:"error,omitempty"`
	FailureMetadata json.RawMessage `json:"failure_metadata,omitempty"`
}

func (p LoopExecutionTerminalPayload) HookProfileID() string { return strings.TrimSpace(p.ProfileID) }

func (p LoopExecutionTerminalPayload) hookSessionContext() SessionContext {
	return SessionContext{
		ProfileID:   p.ProfileID,
		WorkspaceID: p.WorkspaceID,
		SessionID:   p.SessionID,
		AgentName:   p.AgentName,
	}
}

func (p LoopExecutionTerminalPayload) cloneForAsync() LoopExecutionTerminalPayload {
	p.FailureMetadata = cloneRawJSON(p.FailureMetadata)
	return p
}

func (h *Hooks) DispatchLoopExecutionCompleted(
	ctx context.Context, payload LoopExecutionTerminalPayload,
) (LoopExecutionTerminalPayload, error) {
	return h.dispatchLoopExecutionTerminal(ctx, HookLoopExecutionCompleted, payload)
}

func (h *Hooks) DispatchLoopExecutionFailed(
	ctx context.Context, payload LoopExecutionTerminalPayload,
) (LoopExecutionTerminalPayload, error) {
	return h.dispatchLoopExecutionTerminal(ctx, HookLoopExecutionFailed, payload)
}

func (h *Hooks) dispatchLoopExecutionTerminal(
	ctx context.Context, event HookEvent, payload LoopExecutionTerminalPayload,
) (LoopExecutionTerminalPayload, error) {
	return h.executeDispatch(ctx, event, payload,
		dispatchConfig[LoopExecutionTerminalPayload, LoopObservationPatch]{
			match: func(matcher HookMatcher, payload LoopExecutionTerminalPayload) bool {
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
			apply: applyNoop[LoopExecutionTerminalPayload, LoopObservationPatch],
		})
}
