package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

// A replay owns one invocation. It must not borrow the identity of a later prompt.
type heldRunKey struct{}
type heldNativeRun struct {
	tool                                                      tools.ToolID
	approval, sessionID, profile, workspace, agent, turn, run string
	generation                                                int64
}

func withHeldNativeRun(ctx context.Context, scope tools.Scope, call tools.CallRequest) context.Context {
	return context.WithValue(ctx, heldRunKey{}, &heldNativeRun{
		tool: call.ToolID, approval: call.CorrelationID, sessionID: scope.SessionID,
		profile: scope.ProfileID, workspace: scope.WorkspaceID, agent: scope.AgentName,
		turn: call.TurnID, run: scope.RunID, generation: scope.Generation,
	})
}

func heldRunFor(ctx context.Context, req *tools.CallRequest) *heldNativeRun {
	held, ok := ctx.Value(heldRunKey{}).(*heldNativeRun)
	if !ok || held == nil || held.approval == "" || held.tool != req.ToolID || held.approval != req.CorrelationID ||
		held.sessionID != req.SessionID || held.turn != req.TurnID || held.run != req.RunID ||
		held.generation != req.Generation || held.agent != req.AgentName {
		return nil
	}
	return held
}

func (h *heldNativeRun) identity(info *session.Info) (session.PromptRunIdentity, error) {
	if info == nil || info.ID != h.sessionID || info.State != session.StateActive || info.ArchivedAt != nil ||
		info.ProfileID != h.profile || info.WorkspaceID != h.workspace || info.AgentName != h.agent || h.agent == "" ||
		info.ReplacedBySessionID != "" {
		return session.PromptRunIdentity{}, tools.ErrApprovalNoLongerValid
	}
	return session.PromptRunIdentity{SessionID: info.ID, ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID,
		TurnID: h.turn, RunID: "approval:" + h.approval, Generation: max(info.RuntimeGeneration, 1)}, nil
}
