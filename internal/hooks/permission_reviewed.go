package hooks

import "context"

// PermissionReviewedPayload omits tool arguments and the input digest.
type PermissionReviewedPayload struct {
	PayloadBase
	SessionContext
	DecisionID string `json:"decision_id"`
	InstanceID string `json:"instance_id"`
	ToolID     string `json:"tool_id"`
	Verdict    string `json:"verdict"`
	Risk       string `json:"risk,omitempty"`
	Reason     string `json:"reason"`
	Model      string `json:"model,omitempty"`
	Summary    string `json:"summary"`
}

type PermissionReviewedPatch struct{}

func (h *Hooks) DispatchPermissionReviewed(ctx context.Context, p PermissionReviewedPayload) error {
	_, err := h.executeDispatch(
		ctx,
		HookPermissionReviewed,
		p,
		dispatchConfig[PermissionReviewedPayload, PermissionReviewedPatch]{
			match: func(m HookMatcher, p PermissionReviewedPayload) bool {
				return m.matchSessionContext(p.SessionContext, false) && m.matchPermission(p.ToolID, p.Verdict)
			},
			apply: applyNoop[PermissionReviewedPayload, PermissionReviewedPatch],
		},
	)
	return err
}
