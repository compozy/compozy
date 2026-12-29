package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func operationStore(state *bootState) core.OperationStore {
	if repo := operationRepository(state); repo != nil {
		return repo
	}
	return nil
}

func operationRepository(state *bootState) *globaldb.OperationRepo {
	if provider, ok := state.registry.(interface {
		Operations() *globaldb.OperationRepo
	}); ok {
		return provider.Operations()
	}
	return nil
}

func bindOperationObserver(state *bootState) {
	repo := operationRepository(state)
	if repo == nil {
		return
	}
	repo.SetObserver(func(ctx context.Context, op operations.Operation) {
		if op.State == operations.Resolved && op.Resolution != nil && op.Resolution.By == "human" {
			state.notifyApprovalWake()
		}
		if op.State != operations.Uncertain || state.hookDispatcher == nil {
			return
		}
		ctx = context.WithoutCancel(ctx)
		p := hooks.OperationUncertainPayload{
			PayloadBase: hooks.PayloadBase{Event: hooks.HookOperationUncertain, Timestamp: op.FinishedAt},
			OperationID: op.ID,
			InstanceID:  op.InstanceID,
			ToolID:      op.ToolID,
			ApprovalID:  op.ApprovalID,
			ReadTool:    op.ReadTool,
		}
		if state.sessions != nil {
			if info, err := state.sessions.Status(ctx, op.SessionID); err == nil && info != nil {
				p.SessionContext = hookSessionInfoContext(info)
			}
		}
		if p.ProfileID == "" {
			provider, ok := state.registry.(instanceRepositoryProvider)
			if !ok {
				return
			}
			owner, err := provider.Instances().Get(ctx, op.InstanceID)
			if err != nil {
				return
			}
			p.ProfileID, p.WorkspaceID, p.AgentName = owner.ProfileID, owner.WorkspaceID, owner.AgentName
		}
		p.SessionID = op.SessionID
		if err := state.hookDispatcher.DispatchOperationUncertain(ctx, p); err != nil {
			state.logger.WarnContext(ctx, "Cannot dispatch the uncertain operation hook", "operation_id", op.ID)
		}
	})
}
