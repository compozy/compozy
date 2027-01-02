package daemon

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
)

type hostedOperations interface {
	Operations() *globaldb.OperationRepo
}

func (s *bootState) bindHostedOperation(
	ctx context.Context,
	scope tools.Scope,
	req *tools.CallRequest,
	d tools.Descriptor,
	class actiongate.Class,
	owner string,
) error {
	read := tools.AccessOf(d) == tools.AccessRead && class == actiongate.ClassRead
	effect := req.ApprovedDispatch() || class == actiongate.ClassPersonOnly || class == actiongate.ClassOutward
	if !effect && !read {
		return nil
	}
	if effect && req.SessionID != "" {
		if repo, ok := s.registry.(tools.AutomationEffects); ok {
			if req.TurnID == "" {
				req.TurnID = s.hostedComponentTurnID(ctx, req.SessionID, scope.RunID, scope.Generation)
			}
			req.BindAutomationEffects(repo)
		}
	}
	if owner == "" {
		provider, ok := s.registry.(instanceRepositoryProvider)
		if !ok {
			return nil
		}
		var err error
		owner, err = provider.Instances().OriginatingInstanceID(ctx, req.SessionID)
		if err != nil {
			return err
		}
		if owner == "" {
			return nil
		}
	}
	provider, ok := s.registry.(hostedOperations)
	if !ok {
		return operations.ErrTransition
	}
	if req.TurnID == "" {
		req.TurnID = s.hostedComponentTurnID(ctx, req.SessionID, scope.RunID, scope.Generation)
	}
	op := operations.Operation{InstanceID: owner, SessionID: req.SessionID, ToolID: string(req.ToolID)}
	if req.ApprovedDispatch() {
		op.RequestKey = req.CorrelationID
		op.ApprovalID = req.CorrelationID
	} else {
		identity, err := json.Marshal([]string{req.SessionID, req.TurnID, req.RunID, req.ToolCallID})
		if err != nil {
			return err
		}
		op.RequestKey = string(identity)
	}
	return req.BindOperation(ctx, provider.Operations(), op, d, read, effect, s.toolRegistry, scope)
}
