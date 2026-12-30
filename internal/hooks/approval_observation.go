package hooks

import "context"

// ApprovalObservationPayload contains identifiers and state only. Observers cannot edit a held call.
type ApprovalObservationPayload struct {
	PayloadBase
	SessionContext
	ApprovalID      string `json:"approval_id"`
	InstanceID      string `json:"instance_id"`
	Origin          string `json:"origin"`
	ToolID          string `json:"tool_id,omitempty"`
	ApprovalStatus  string `json:"approval_status"`
	ExecutionStatus string `json:"execution_status,omitempty"`
}

type ApprovalObservationPatch struct{}

func (h *Hooks) DispatchApprovalObservation(ctx context.Context, p ApprovalObservationPayload) error {
	_, err := h.executeDispatch(ctx, p.Event, p, dispatchConfig[ApprovalObservationPayload, ApprovalObservationPatch]{
		match: func(m HookMatcher, p ApprovalObservationPayload) bool {
			return m.matchSessionContext(p.SessionContext, false) && m.matchPermission(p.ToolID, p.ApprovalStatus)
		},
		apply: applyNoop[ApprovalObservationPayload, ApprovalObservationPatch],
	})
	return err
}
