package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

type boundToolApprovalIssuer struct {
	tokens   toolspkg.ApprovalTokenIssuer
	registry toolspkg.Registry
	binder   toolspkg.CallInputBinder
}

var _ toolspkg.ApprovalTokenIssuer = (*boundToolApprovalIssuer)(nil)

func (i *boundToolApprovalIssuer) CreateToolApproval(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.ApprovalTokenRequest,
) (toolspkg.ApprovalTokenGrant, error) {
	if len(req.Input) == 0 && strings.TrimSpace(req.InputDigest) != "" {
		return i.tokens.CreateToolApproval(ctx, scope, req)
	}
	view, err := i.registry.Get(ctx, scope, req.ToolID)
	if err != nil {
		return toolspkg.ApprovalTokenGrant{}, err
	}
	if _, err := toolspkg.ApprovalInputDigest(
		toolspkg.ApprovalOperationInput(view.Descriptor, req.Input),
		req.InputDigest,
	); err != nil {
		return toolspkg.ApprovalTokenGrant{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, req.ToolID, "input digest is invalid",
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err), toolspkg.ReasonSchemaInvalid,
		)
	}
	if len(req.Input) == 0 {
		req.Input = json.RawMessage(`{}`)
	}
	boundInput, err := i.bindApprovalInput(ctx, scope, view.Descriptor, req.Input)
	if err != nil {
		return toolspkg.ApprovalTokenGrant{}, err
	}
	req.Input = toolspkg.ApprovalOperationInput(view.Descriptor, boundInput)
	req.InputDigest = ""
	return i.tokens.CreateToolApproval(ctx, scope, req)
}

func (i *boundToolApprovalIssuer) bindApprovalInput(
	ctx context.Context, scope toolspkg.Scope, desc toolspkg.Descriptor, input json.RawMessage,
) (json.RawMessage, error) {
	if registry, ok := i.registry.(*toolspkg.RuntimeRegistry); ok {
		bound, forwarded, err := registry.BindComputerApprovalInput(ctx, scope, desc, input)
		if err != nil || forwarded {
			return bound, err
		}
		input = bound
	}
	return i.binder.BindCallInput(ctx, scope, desc, input)
}

func (d *Daemon) bootToolApprovalServices(
	state *bootState,
) (*toolspkg.ApprovalTokenStore, *toolApprovalBridge, error) {
	grantStore, ok := state.registry.(toolspkg.ApprovalGrantStore)
	if !ok {
		return nil, nil, errors.New("daemon: global registry does not support durable tool approval grants")
	}
	approvalGrants := newToolApprovalGrantService(
		grantStore,
		extensionEventSummaryStore(state.registry),
		state.logger,
		d.now,
	)
	state.approvalProjection = nil
	if observation, ok := state.registry.(mcpProjectionGrantReader); ok {
		approvalGrants.projectionStore = observation
		state.approvalProjection = approvalGrants
	}
	state.deps.ApprovalGrants = approvalGrants
	approvalTokens := toolspkg.NewApprovalTokenStore(state.cfg.Tools.Policy.ApprovalTimeout())
	return approvalTokens, newBootToolApprovalBridge(state, approvalTokens, approvalGrants), nil
}

func newBootToolApprovalBridge(
	state *bootState,
	approvalTokens toolspkg.ApprovalTokenConsumer,
	approvalGrants toolspkg.ApprovalGrantStore,
) *toolApprovalBridge {
	bridge := newToolApprovalBridge(
		sessionPermissionRequesterProvider(state),
		state.cfg.Tools.Policy.ApprovalTimeout(),
		approvalTokens,
		approvalGrants,
		state.logger,
	)
	bridge.actions = state.actions
	bridge.operationState = state
	bridge.hold = state.holdHostedApproval
	bridge.permissionWaitResolver = instancePermissionWaitResolver(state)
	return bridge
}

func sessionPermissionRequesterProvider(state *bootState) func() sessionPermissionRequester {
	if state == nil {
		return nil
	}
	if _, ok := state.sessions.(sessionPermissionRequester); !ok {
		return nil
	}
	return func() sessionPermissionRequester {
		requester, ok := state.sessions.(sessionPermissionRequester)
		if !ok {
			return nil
		}
		return requester
	}
}
