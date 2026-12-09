package hooks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	HookLoopExecutionPreClaim HookEvent = "loop.execution.pre_claim"
	HookLoopExecutionClaimed  HookEvent = "loop.execution.claimed"
)

// LoopExecutionClaimContext carries ownership and identity fields shared across Loop execution hooks.
type LoopExecutionClaimContext struct {
	ProfileID   string `json:"profile_id"`
	WorkspaceID string `json:"workspace_id"`
	ExecutionID string `json:"execution_id"`
	LoopRunID   string `json:"loop_run_id"`
	LoopName    string `json:"loop_name"`
	NodeID      string `json:"node_id"`
	Kind        string `json:"kind"`
	Attempt     int64  `json:"attempt"`
	SessionID   string `json:"session_id,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	ActorKind   string `json:"actor_kind"`
	ActorID     string `json:"actor_id"`
	OriginKind  string `json:"origin_kind"`
	OriginRef   string `json:"origin_ref"`
}

func (c LoopExecutionClaimContext) HookProfileID() string { return strings.TrimSpace(c.ProfileID) }

func (c LoopExecutionClaimContext) hookSessionContext() SessionContext {
	return SessionContext{
		ProfileID:   c.ProfileID,
		WorkspaceID: c.WorkspaceID,
		SessionID:   c.SessionID,
		AgentName:   c.AgentName,
	}
}

func (c LoopExecutionClaimContext) matches(matcher HookMatcher) bool {
	return matcher.MatchesLoop(LoopContext{
		ExecutionID: c.ExecutionID,
		ProfileID:   c.ProfileID,
		WorkspaceID: c.WorkspaceID,
		LoopRunID:   c.LoopRunID,
		LoopName:    c.LoopName,
		NodeID:      c.NodeID,
		SessionID:   c.SessionID,
		AgentName:   c.AgentName,
	})
}

// LoopExecutionClaimCriteria carries the mutable claim criteria exposed to loop.execution.pre_claim hooks.
type LoopExecutionClaimCriteria struct {
	RequiredCapabilities []string `json:"required_capabilities,omitempty"`
	PriorityMin          int      `json:"priority_min,omitzero"`
}

// LoopExecutionPreClaimPayload is delivered before a Loop execution claim transaction begins.
type LoopExecutionPreClaimPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	Criteria   LoopExecutionClaimCriteria `json:"criteria"`
	Denied     bool                       `json:"denied,omitzero"`
	DenyReason string                     `json:"deny_reason,omitempty"`
}

func (p LoopExecutionPreClaimPayload) cloneForAsync() LoopExecutionPreClaimPayload {
	p.Criteria.RequiredCapabilities = slices.Clone(p.Criteria.RequiredCapabilities)
	return p
}

// LoopExecutionPreClaimPatch denies or monotonically narrows Loop execution claim criteria.
type LoopExecutionPreClaimPatch struct {
	ControlPatch
	AddRequiredCapabilities []string `json:"add_required_capabilities,omitempty"`
	PriorityMin             *int     `json:"priority_min,omitzero"`
}

// LoopExecutionClaimedPayload is delivered after a Loop execution claim commits.
type LoopExecutionClaimedPayload struct {
	PayloadBase
	LoopExecutionClaimContext
	ClaimedAt  time.Time `json:"claimed_at"`
	LeaseUntil time.Time `json:"lease_until"`
}

func (h *Hooks) DispatchLoopExecutionPreClaim(
	ctx context.Context,
	payload LoopExecutionPreClaimPayload,
) (LoopExecutionPreClaimPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionPreClaim, payload,
		dispatchConfig[LoopExecutionPreClaimPayload, LoopExecutionPreClaimPatch]{
			match: func(m HookMatcher, p LoopExecutionPreClaimPayload) bool { return p.matches(m) },
			apply: func(p LoopExecutionPreClaimPayload, patch LoopExecutionPreClaimPatch) LoopExecutionPreClaimPayload {
				if patch.Deny {
					p.Denied, p.DenyReason = true, patch.DenyReason
				}
				p.Criteria.RequiredCapabilities = unionStringSet(
					p.Criteria.RequiredCapabilities,
					patch.AddRequiredCapabilities,
				)
				if patch.PriorityMin != nil {
					p.Criteria.PriorityMin = max(p.Criteria.PriorityMin, *patch.PriorityMin)
				}
				return p
			},
			denied: func(patch LoopExecutionPreClaimPatch) bool { return patch.Deny },
			denyErr: func(_ LoopExecutionPreClaimPayload, report dispatchReport) error {
				return hookDeniedError(HookLoopExecutionPreClaim, report.DenyReason)
			},
			guard: func(
				_ context.Context,
				hook RegisteredHook,
				p LoopExecutionPreClaimPayload,
				patch LoopExecutionPreClaimPatch,
			) error {
				if patch.PriorityMin != nil && *patch.PriorityMin < p.Criteria.PriorityMin {
					return fmt.Errorf("%w: hook %q cannot lower claim priority_min", ErrHookPatchRejected, hook.Name)
				}
				for _, capability := range patch.AddRequiredCapabilities {
					if strings.TrimSpace(capability) == "" ||
						strings.ContainsAny(strings.TrimSpace(capability), " \t\r\n,") {
						return fmt.Errorf(
							"%w: hook %q added an invalid claim capability",
							ErrHookPatchRejected,
							hook.Name,
						)
					}
				}
				return nil
			},
		})
}

func (h *Hooks) DispatchLoopExecutionClaimed(
	ctx context.Context,
	payload LoopExecutionClaimedPayload,
) (LoopExecutionClaimedPayload, error) {
	return h.executeDispatch(ctx, HookLoopExecutionClaimed, payload,
		dispatchConfig[LoopExecutionClaimedPayload, LoopObservationPatch]{
			match: func(m HookMatcher, p LoopExecutionClaimedPayload) bool { return p.matches(m) },
			apply: applyNoop[LoopExecutionClaimedPayload, LoopObservationPatch],
		})
}
