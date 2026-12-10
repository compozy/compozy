package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleLoopExecutions(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.LoopExecutionsParams
	if err := decodeHostAPIParamsStrict(raw, &params); err != nil {
		return nil, err
	}
	scope, err := h.loopExecutionScope(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	query := execution.Query{
		Scope: scope, RunID: params.RunID, NodeID: params.NodeID,
		Kinds: params.Kind, Status: params.Status, Cursor: params.Cursor, Limit: params.Limit,
	}
	if params.EndedSince != nil {
		query.EndedSince = *params.EndedSince
	}
	result, err := h.loopExecutions.ListLoopExecutions(ctx, query)
	if err != nil {
		return nil, mapLoopExecutionRPCError("", err)
	}
	return result, nil
}

func (h *HostAPIHandler) handleLoopExecutionGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.LoopExecutionParams
	if err := decodeHostAPIParamsStrict(raw, &params); err != nil {
		return nil, err
	}
	key, err := h.loopExecutionKey(ctx, params)
	if err != nil {
		return nil, err
	}
	result, err := h.loopExecutions.GetLoopExecution(ctx, key)
	if err != nil {
		return nil, mapLoopExecutionRPCError(key.ExecutionID, err)
	}
	return result, nil
}

func (h *HostAPIHandler) handleLoopExecutionResult(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.LoopExecutionResultParams
	if err := decodeHostAPIParamsStrict(raw, &params); err != nil {
		return nil, err
	}
	key, err := h.loopExecutionKey(ctx, params.LoopExecutionParams)
	if err != nil {
		return nil, err
	}
	result, err := h.loopExecutions.ReadLoopExecutionResult(ctx, key, params.Offset, params.Limit)
	if err != nil {
		return nil, mapLoopExecutionRPCError(key.ExecutionID, err)
	}
	return result, nil
}

func (h *HostAPIHandler) loopExecutionKey(
	ctx context.Context, params extensioncontract.LoopExecutionParams,
) (execution.Key, error) {
	scope, err := h.loopExecutionScope(ctx, params.WorkspaceID)
	if err != nil {
		return execution.Key{}, err
	}
	key, err := (execution.Key{
		ReadScope: scope.ReadScope, WorkspaceID: scope.WorkspaceID,
		RunID: params.RunID, ExecutionID: params.ExecutionID,
	}).Normalize()
	if err != nil {
		return execution.Key{}, invalidParamsRPCError(err)
	}
	return key, nil
}

func (h *HostAPIHandler) loopExecutionScope(ctx context.Context, workspace string) (execution.Scope, error) {
	if h.loopExecutions == nil {
		return execution.Scope{}, unavailableRPCError(errors.New("loop execution reader is not configured"))
	}
	key, ok := hostAPIInstanceKeyFromContext(ctx)
	if !ok || key.Validate() != nil {
		return execution.Scope{}, unavailableRPCError(errors.New("extension instance identity is required"))
	}
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		workspace = key.WorkspaceID
	}
	if workspace == "" {
		return execution.Scope{}, invalidParamsRPCError(errors.New("workspace_id is required"))
	}
	scope := execution.Scope{ReadScope: actor.ReadScope{ProfileID: hostAPIProfileID(ctx)}}
	if workspace == workspaceaccess.UserSelector {
		if key.WorkspaceID != "" {
			return execution.Scope{}, invalidParamsRPCError(
				errors.New("workspace_id conflicts with the bound workspace"),
			)
		}
		return scope, nil
	}
	workspaceID, err := h.resolveWorkspaceRegistrationID(ctx, workspace)
	if err != nil {
		return execution.Scope{}, invalidParamsRPCError(err)
	}
	if key.WorkspaceID != "" {
		boundID, err := h.resolveRequiredWorkspaceID(ctx, key.WorkspaceID)
		if err != nil {
			return execution.Scope{}, unavailableRPCError(err)
		}
		if boundID != workspaceID {
			return execution.Scope{}, invalidParamsRPCError(
				errors.New("workspace_id conflicts with the bound workspace"),
			)
		}
	}
	scope.WorkspaceID = workspaceID
	return scope, nil
}

func mapLoopExecutionRPCError(id string, err error) error {
	switch {
	case errors.Is(err, execution.ErrNotFound), errors.Is(err, execution.ErrResultNotFound):
		return notFoundRPCError("loop_execution", id, err)
	case errors.Is(err, execution.ErrValidation), errors.Is(err, execution.ErrInvalidRange):
		return invalidParamsRPCError(err)
	default:
		return unavailableRPCError(err)
	}
}
