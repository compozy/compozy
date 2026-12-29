package hooks

import "context"

// OperationUncertainPayload excludes account data, arguments, and receipts.
type OperationUncertainPayload struct {
	PayloadBase
	SessionContext
	OperationID string `json:"operation_id"`
	InstanceID  string `json:"instance_id"`
	ToolID      string `json:"tool_id"`
	ApprovalID  string `json:"approval_id,omitempty"`
	ReadTool    string `json:"read_tool,omitempty"`
}

type OperationUncertainPatch struct{}

func (h *Hooks) DispatchOperationUncertain(ctx context.Context, p OperationUncertainPayload) error {
	_, err := h.executeDispatch(
		ctx,
		HookOperationUncertain,
		p,
		dispatchConfig[OperationUncertainPayload, OperationUncertainPatch]{
			match: func(m HookMatcher, p OperationUncertainPayload) bool {
				return m.matchSessionContext(p.SessionContext, false) && m.matchPermission(p.ToolID, "uncertain")
			},
			apply: applyNoop[OperationUncertainPayload, OperationUncertainPatch],
		},
	)
	return err
}
