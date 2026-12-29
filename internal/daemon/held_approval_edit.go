package daemon

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/tools"
)

func (d hostedApprovalDispatcher) validateEdit(
	ctx context.Context,
	status *tools.ApprovalStatus,
	args json.RawMessage,
) error {
	var target hostedApprovalTarget
	if d.state == nil || d.state.toolRegistry == nil || status.Origin != tools.ApprovalOriginHostedTool ||
		status.Target.Kind != tools.ApprovalTargetTool ||
		status.ExecutorKey != status.Target.ToolID.String() ||
		json.Unmarshal(status.Target.Payload, &target) != nil {
		return tools.ErrApprovalInvalid
	}
	if err := d.checkOwner(ctx, status); err != nil {
		return err
	}
	scope := tools.Scope{
		ProfileID:   status.ProfileID,
		WorkspaceID: target.CallerWorkspace,
		SessionID:   status.SessionID,
		RunID:       target.RunID,
		Generation:  target.Generation,
		AgentName:   target.AgentName,
		ActorKind:   target.ActorKind,
		Automation:  target.Automation,
	}
	view, err := d.state.toolRegistry.Get(ctx, scope, status.Target.ToolID)
	if err != nil || !view.Decision.Callable || view.Descriptor.ID != status.Target.ToolID ||
		view.Descriptor.Backend.ExtensionID != target.ExtensionID {
		return tools.ErrApprovalNoLongerValid
	}
	return tools.ValidateEditedInput(view.Descriptor, status, args)
}
