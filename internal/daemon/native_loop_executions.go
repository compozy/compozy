package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/loop/execution"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeLoopExecutionsInput struct {
	WorkspaceID string           `json:"workspace,omitempty"`
	RunID       string           `json:"run_id,omitempty"`
	NodeID      string           `json:"node_id,omitempty"`
	Kinds       []execution.Kind `json:"kind,omitempty"`
	Status      execution.Status `json:"status,omitempty"`
	Cursor      string           `json:"cursor,omitempty"`
	Limit       int              `json:"limit,omitzero"`
}

type nativeLoopExecutionResultInput struct {
	WorkspaceID string `json:"workspace,omitempty"`
	RunID       string `json:"run_id"`
	ExecutionID string `json:"execution_id"`
	Offset      int64  `json:"offset,omitzero"`
	Limit       int64  `json:"limit,omitzero"`
	Encoding    string `json:"encoding,omitempty"`
}

type nativeLoopBulkReasonInput struct {
	WorkspaceID string `json:"workspace,omitempty"`
	RunID       string `json:"run_id"`
	Reason      string `json:"reason"`
	Note        string `json:"note,omitempty"`
	Limit       int    `json:"limit,omitzero"`
}

type nativeLoopBulkAmendInput struct {
	WorkspaceID string                            `json:"workspace,omitempty"`
	RunID       string                            `json:"run_id"`
	Reason      string                            `json:"reason"`
	Events      []contract.LoopWatchEventOverride `json:"events,omitempty"`
	Note        string                            `json:"note,omitempty"`
	Limit       int                               `json:"limit,omitzero"`
}

func (n *daemonNativeTools) loopExecutions(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopExecutionsInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.Limit < 0 || input.Limit > execution.MaxPageSize {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, execution.ErrValidation)
	}
	workspaceID, err := n.nativeLoopWorkspaceID(ctx, req.ToolID, input.WorkspaceID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	reader, err := n.nativeLoopExecutionReader(req.ToolID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := reader.ListLoopExecutions(ctx, execution.Query{
		ReadScope:   readScope,
		WorkspaceID: workspaceID,
		RunID:       strings.TrimSpace(input.RunID), NodeID: strings.TrimSpace(input.NodeID), Kinds: input.Kinds,
		Status: input.Status, Cursor: strings.TrimSpace(input.Cursor), Limit: input.Limit,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopExecutionError(req.ToolID, err)
	}
	preview := fmt.Sprintf("%d of %d executions", len(response.Executions), response.Page.Total)
	if response.Page.HasMore {
		preview += "; more available"
	}
	return structuredResult(response, preview)
}

func (n *daemonNativeTools) loopExecutionResult(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopExecutionResultInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.Offset < 0 || input.Limit < 0 || input.Limit > execution.MaxResultPageBytes {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, execution.ErrInvalidRange)
	}
	asText, err := nativeTextPageRequested(req.ToolID, input.Encoding)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	limit := input.Limit
	if asText {
		limit = nativeTextPageLimit(limit, execution.DefaultResultPageBytes)
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	executionID, err := requiredNativeString(req.ToolID, "execution_id", input.ExecutionID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	reader, err := n.nativeLoopExecutionReader(req.ToolID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	page, err := reader.ReadLoopExecutionResult(ctx, execution.Key{
		ReadScope: readScope, WorkspaceID: workspaceID, RunID: runID, ExecutionID: executionID,
	}, input.Offset, limit)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopExecutionError(req.ToolID, err)
	}
	if asText {
		return nativeLoopExecutionTextResult(req.ToolID, page, limit)
	}
	return structuredResult(
		page, nativeLoopExecutionResultPreview(page.Offset, page.NextOffset, page.TotalBytes),
	)
}

func nativeLoopExecutionResultPreview(offset int64, nextOffset int64, totalBytes int64) string {
	return fmt.Sprintf("execution result bytes %d–%d of %d", offset, nextOffset, totalBytes)
}

func (n *daemonNativeTools) loopNodesRequeue(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.loopBulkReasonAction(ctx, scope, req, func(
		svc core.LoopBulkQuarantineService,
		workspaceID, runID string,
		body contract.LoopBulkNodeReasonRequest,
		actor toolspkg.Scope,
	) (contract.LoopBulkNodeResponse, error) {
		ctxActor, err := actorContextFromScope(actor)
		if err != nil {
			return contract.LoopBulkNodeResponse{}, err
		}
		return svc.BulkRequeueLoopNodes(ctx, workspaceID, runID, body, ctxActor)
	}, "requeued")
}

func (n *daemonNativeTools) loopNodesCancel(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.loopBulkReasonAction(ctx, scope, req, func(
		svc core.LoopBulkQuarantineService,
		workspaceID, runID string,
		body contract.LoopBulkNodeReasonRequest,
		actor toolspkg.Scope,
	) (contract.LoopBulkNodeResponse, error) {
		ctxActor, err := actorContextFromScope(actor)
		if err != nil {
			return contract.LoopBulkNodeResponse{}, err
		}
		return svc.BulkCancelLoopNodes(ctx, workspaceID, runID, body, ctxActor)
	}, "canceled")
}

func (n *daemonNativeTools) loopBulkReasonAction(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	fn func(
		core.LoopBulkQuarantineService,
		string,
		string,
		contract.LoopBulkNodeReasonRequest,
		toolspkg.Scope,
	) (contract.LoopBulkNodeResponse, error),
	verb string,
) (toolspkg.ToolResult, error) {
	var input nativeLoopBulkReasonInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	reason, err := requiredNativeString(req.ToolID, "reason", input.Reason)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	svc, err := n.nativeLoopBulkQuarantineService(req.ToolID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := fn(svc, workspaceID, runID, contract.LoopBulkNodeReasonRequest{
		Reason: reason,
		Note:   strings.TrimSpace(input.Note),
		Limit:  input.Limit,
	}, scope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	preview := fmt.Sprintf("bulk %s %d nodes (%d skipped, %d failed)",
		verb, response.Succeeded, response.Skipped, response.Failed)
	return structuredResult(response, preview)
}

func (n *daemonNativeTools) loopNodesAmend(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeLoopBulkAmendInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, runID, err := n.nativeLoopWorkspaceAndRunID(ctx, req.ToolID, input.WorkspaceID, input.RunID, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	reason, err := requiredNativeString(req.ToolID, "reason", input.Reason)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := actorContextFromScope(scope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	svc, err := n.nativeLoopBulkQuarantineService(req.ToolID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	response, err := svc.BulkAmendLoopNodes(ctx, workspaceID, runID, contract.LoopBulkNodeAmendRequest{
		Reason: reason,
		Events: input.Events,
		Note:   strings.TrimSpace(input.Note),
		Limit:  input.Limit,
	}, actor)
	if err != nil {
		return toolspkg.ToolResult{}, nativeLoopToolError(req.ToolID, err)
	}
	preview := fmt.Sprintf("bulk amended %d nodes (%d skipped, %d failed)",
		response.Succeeded, response.Skipped, response.Failed)
	return structuredResult(response, preview)
}

func (n *daemonNativeTools) nativeLoopExecutionReader(id toolspkg.ToolID) (execution.Reader, error) {
	reader, ok := n.loopService().(execution.Reader)
	if !ok {
		return nil, toolspkg.NewToolError(toolspkg.ErrorCodeUnavailable, id, "Loop execution reader is unavailable",
			toolspkg.ErrToolUnavailable, toolspkg.ReasonDependencyMissing)
	}
	return reader, nil
}

func (n *daemonNativeTools) loopExecutionAvailability() *toolspkg.NativeAvailabilityGroup {
	return n.dependencyAvailability(func() bool {
		_, ok := n.loopService().(execution.Reader)
		return ok
	})
}

func (n *daemonNativeTools) nativeLoopBulkQuarantineService(
	id toolspkg.ToolID,
) (core.LoopBulkQuarantineService, error) {
	svc, ok := n.loopService().(core.LoopBulkQuarantineService)
	if !ok {
		return nil, toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			id,
			"Loop bulk quarantine service is unavailable",
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	}
	return svc, nil
}

func (n *daemonNativeTools) loopBulkQuarantineAvailability() *toolspkg.NativeAvailabilityGroup {
	return n.dependencyAvailability(func() bool {
		_, ok := n.loopService().(core.LoopBulkQuarantineService)
		return ok
	})
}

func nativeLoopExecutionError(id toolspkg.ToolID, err error) error {
	var code toolspkg.ErrorCode
	var message string
	switch {
	case errors.Is(err, execution.ErrNotFound):
		code, message = "loop_execution_not_found", "Loop execution not found."
	case errors.Is(err, execution.ErrResultNotFound):
		code, message = "loop_execution_result_not_found", "Loop execution result not found."
	case errors.Is(err, execution.ErrValidation), errors.Is(err, execution.ErrInvalidRange):
		return nativeInputError(id, err)
	default:
		return nativeLoopToolError(id, err)
	}
	toolErr := toolspkg.NewToolError(code, id, message, fmt.Errorf("%w: %w", toolspkg.ErrToolNotFound, err))
	toolErr.HTTPStatus, toolErr.PublicMessage = http.StatusNotFound, message
	return toolErr
}
