package daemon

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/tools"
)

func (s *bootState) notifyHeldReminders() {
	if push := s.runtimeWorkers.push; push != nil {
		push.NotifyReminders()
	}
}

// The coordinator calls the observer only after a new hold or an execution result commits.
func heldActionObserver(state *bootState) func(context.Context, tools.ApprovalStatus) {
	return func(ctx context.Context, status tools.ApprovalStatus) {
		state.notifyHeldReminders()
		if state.hookDispatcher == nil || status.InstanceID == "" || status.SessionID == "" {
			return
		}
		event, at := hooks.HookApprovalHeld, status.RequestedAt
		if status.ApprovalStatus != tools.ApprovalPending {
			if status.ExecutionStatus == "" {
				return
			}
			event, at = hooks.HookApprovalExecuted, time.Now().UTC()
			if status.ExecutedAt != nil {
				at = *status.ExecutedAt
			}
		}
		session := hooks.SessionContext{
			ProfileID: status.ProfileID, SessionID: status.SessionID, WorkspaceID: status.WorkspaceID,
		}
		if state.sessions != nil {
			info, err := state.sessions.Status(ctx, status.SessionID)
			if err == nil && info != nil && info.ProfileID == status.ProfileID &&
				info.WorkspaceID == status.WorkspaceID {
				session = hookSessionInfoContext(info)
			}
		}
		err := state.hookDispatcher.DispatchApprovalObservation(ctx, hooks.ApprovalObservationPayload{
			Event: event, Timestamp: at,
			SessionContext: session, ApprovalID: status.ApprovalID, InstanceID: status.InstanceID,
			ToolID: string(status.Target.ToolID), Origin: string(status.Origin),
			ApprovalStatus: string(status.ApprovalStatus), ExecutionStatus: string(status.ExecutionStatus),
		})
		if err != nil {
			state.logger.WarnContext(
				ctx,
				"Cannot dispatch the approval event",
				"event",
				event,
				"approval_id",
				status.ApprovalID,
			)
		}
	}
}
