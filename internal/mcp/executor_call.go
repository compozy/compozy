package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpToolCall is one tool call after its server is resolved and authorized.
type mcpToolCall struct {
	resolved  *ResolvedServer
	header    string
	request   toolspkg.MCPToolCallRequest
	limit     time.Duration
	healthErr error
}

// CallTool invokes one configured MCP tool.
func (e *CallExecutor) CallTool(
	ctx context.Context,
	source toolspkg.SourceRef,
	req toolspkg.MCPToolCallRequest,
) (result toolspkg.ToolResult, err error) {
	if e == nil {
		return toolspkg.ToolResult{}, toolspkg.NewValidationError(
			"executor",
			toolspkg.ReasonDependencyMissing,
			"mcp executor is required",
		)
	}
	if ctx == nil {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeCanceled,
			req.ToolID,
			"mcp call context is required",
			toolspkg.ErrToolCanceled,
			toolspkg.ReasonCallCanceled,
		)
	}
	ctx, releaseRedactions := withMCPRequestRedactions(ctx)
	defer releaseRedactions()
	defer func() {
		err = redactMCPError(err)
	}()
	// The preparation has its own limit, so a slow sign-in takes no time from the tool.
	setup, cancelSetup := e.callContext(ctx)
	defer cancelSetup()
	resolved, err := e.resolveServer(setup, source, "")
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := e.authorizeServer(setup, source, &resolved); err != nil {
		return toolspkg.ToolResult{}, err
	}
	call := &mcpToolCall{
		resolved: &resolved, request: req,
		limit: cmp.Or(resolved.Server.ToolTimeoutDuration(), e.toolCallTimeout),
	}
	healthObservation := e.runtimeHealth.Begin(resolved.HealthKey)
	defer func() {
		e.recordBearerRejection(ctx, &resolved, call.healthErr)
		if call.healthErr != nil {
			// The SDK error identifies bearer rejection. The returned error
			// also carries the normalized reason for the operator.
			e.runtimeHealth.RecordFailure(healthObservation, err)
			return
		}
		e.runtimeHealth.RecordSuccess(healthObservation)
	}()
	if call.header, err = e.prepareAuthorization(setup, &resolved); err != nil {
		call.healthErr = err
		return toolspkg.ToolResult{}, err
	}
	mcpResult, err := e.sendToolCall(ctx, call)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := validateMCPToolResultCapabilities(req.ToolID, mcpResult); err != nil {
		call.healthErr = err
		return toolspkg.ToolResult{}, err
	}
	if result, err = toolResultFromMCP(mcpResult); err != nil {
		call.healthErr = err
		return toolspkg.ToolResult{}, err
	}
	return redactMCPToolResult(result)
}

// sendToolCall opens a client and sends the call. The limit of the tool starts when the request goes out.
func (e *CallExecutor) sendToolCall(
	ctx context.Context, call *mcpToolCall,
) (result *mcpsdk.CallToolResult, err error) {
	client, err := e.openToolClient(ctx, call)
	if err != nil {
		if !errors.Is(err, errStdioCallSlotsBusy) {
			call.healthErr = err
		}
		return nil, err
	}
	defer func() {
		err = joinMCPClientCleanup(err, client)
	}()
	params, err := mcpCallParams(call.resolved.Server, negotiatedProtocolVersion(client.session), call.request)
	if err != nil {
		return nil, err
	}
	limited, budget := startToolCallBudget(ctx, call.resolved.Server.Name, call.limit)
	defer budget.stop()
	defer client.progress.track(params, budget)()
	result, err = client.session.CallTool(limited, params)
	alive := observeToolExchange(limited, client, err)
	if err != nil {
		if !alive {
			call.healthErr = err
		}
		return nil, normalizeMCPErrorWithContext(limited, call.request.ToolID, err, false)
	}
	return result, nil
}

// openToolClient opens the client of one call. A stdio server starts within the limit of the pool. A remote
// server connects within the preparation limit.
func (e *CallExecutor) openToolClient(ctx context.Context, call *mcpToolCall) (*managedMCPClient, error) {
	resolved := *call.resolved
	resolved.toolCallLimit = call.limit
	if resolved.Server.EffectiveTransport() == compozyconfig.MCPServerTransportHTTP {
		connect, cancel := e.callContext(ctx)
		defer cancel()
		ctx = connect
	}
	client, err := e.openClient(ctx, &resolved, call.header)
	if err == nil {
		return client, nil
	}
	if ctx.Err() != nil && context.Cause(ctx) == errMCPExecutorDeadline {
		return nil, mcpTimeoutError(call.request.ToolID, fmt.Sprintf(
			"MCP server %q did not accept a connection in %s. The tool call did not start.",
			resolved.Server.Name, e.timeout,
		), toolspkg.ErrToolTimedOut)
	}
	return nil, normalizeMCPErrorWithContext(ctx, call.request.ToolID, err, false)
}

func mcpCallParams(
	server compozyconfig.MCPServer,
	protocolVersion string,
	req toolspkg.MCPToolCallRequest,
) (*mcpsdk.CallToolParams, error) {
	if err := validateMCPTransportToolName(server, protocolVersion, req.RawToolName); err != nil {
		return nil, err
	}
	arguments, err := decodeArguments(req.Input)
	if err != nil {
		return nil, err
	}
	return &mcpsdk.CallToolParams{Name: req.RawToolName, Arguments: arguments}, nil
}

func decodeArguments(raw json.RawMessage) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			"",
			"mcp tool input is invalid JSON",
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		)
	}
	return value, nil
}
