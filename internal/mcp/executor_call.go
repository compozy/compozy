package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/redact"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpToolCall is one tool call after its server is resolved and authorized.
type mcpToolCall struct {
	resolved  *ResolvedServer
	header    string
	request   toolspkg.MCPToolCallRequest
	limit     time.Duration
	healthErr error
	sent      bool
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
	call := &mcpToolCall{request: req}
	defer func() {
		err = call.dispatchError(err)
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
	call.resolved = &resolved
	call.limit = cmp.Or(resolved.Server.ToolTimeoutDuration(), e.toolCallTimeout)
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
	if e.authGeneration != nil && resolved.Server.EffectiveTransport() == compozyconfig.MCPServerTransportHTTP {
		if _, targetErr := resolved.Target.Key(); targetErr == nil {
			resolved.credentialEpoch, err = e.authGeneration.CredentialEpoch(resolved.Target)
			if err != nil {
				return toolspkg.ToolResult{}, err
			}
		}
	}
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

// A failed setup or an explicit error response has a known outcome. A lost reply does not.
func (call *mcpToolCall) dispatchError(err error) error {
	if err == nil {
		return nil
	}
	network, dial := errors.AsType[*net.OpError](err)
	if !call.sent || dial && network.Op == "dial" {
		return toolspkg.DefiniteToolFailure(redactMCPError(err))
	}
	rpc, ok := errors.AsType[*jsonrpc.Error](err)
	if !ok {
		return redactMCPError(err)
	}
	failure := toolspkg.NewToolError(toolspkg.ErrorCodeBackendFailed, call.request.ToolID,
		redactMCPDiagnosticString(rpc.Message), toolspkg.ErrToolBackendFailed)
	if len(rpc.Data) != 0 {
		var envelope struct {
			Partial json.RawMessage `json:"partial_result"`
		}
		data := rpc.Data
		if json.Unmarshal(data, &envelope) == nil && len(envelope.Partial) > 0 {
			data = envelope.Partial
		} else if !operations.PartialEffect(data) {
			return toolspkg.DefiniteToolFailure(failure)
		}
		partial, redactionErr := redactMCPToolResult(toolspkg.ToolResult{
			Structured: redact.ProcessEngine().RedactJSONEverywhere(data),
		})
		if redactionErr == nil {
			failure = failure.WithPartialResult(partial)
		}
	}
	return toolspkg.DefiniteToolFailure(failure)
}

// sendToolCall sends the call. When the MCP session of an earlier call is gone, the call goes out one more
// time in a new session.
func (e *CallExecutor) sendToolCall(ctx context.Context, call *mcpToolCall) (*mcpsdk.CallToolResult, error) {
	result, resend, err := e.sendToolCallOnce(ctx, call)
	if resend {
		call.healthErr = nil
		call.sent = false
		result, _, err = e.sendToolCallOnce(ctx, call)
	}
	return result, err
}

// sendToolCallOnce opens a client and sends the call. The limit of the tool starts when the request goes out.
func (e *CallExecutor) sendToolCallOnce(
	ctx context.Context, call *mcpToolCall,
) (result *mcpsdk.CallToolResult, resend bool, err error) {
	client, err := e.openToolClient(ctx, call)
	if err != nil {
		if !errors.Is(err, errStdioCallSlotsBusy) {
			call.healthErr = err
		}
		return nil, false, err
	}
	defer func() {
		err = joinMCPClientCleanup(err, client)
	}()
	params, err := mcpCallParams(call.resolved.Server, negotiatedProtocolVersion(client.session), call.request)
	if err != nil {
		return nil, false, err
	}
	limited, budget := startToolCallBudget(ctx, call.resolved.Server.Name, call.limit)
	defer budget.stop()
	defer client.progress.track(params, budget)()
	exchange := &remoteCallExchange{}
	call.sent = true
	result, err = client.session.CallTool(context.WithValue(limited, remoteCallExchangeKey{}, exchange), params)
	alive := observeToolExchange(limited, client, err)
	resend = client.observeRemoteSession(limited, exchange, err)
	if err != nil {
		if !alive {
			call.healthErr = err
		}
		return nil, resend, normalizeMCPErrorWithContext(limited, call.request.ToolID, err, false)
	}
	return result, false, nil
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
	client, err := e.openCallClient(ctx, &resolved, call)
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

// openCallClient reuses the MCP session of a remote server when the call belongs to a CompozyOS session.
// A server without a valid target has no identity for a shared session, so each call opens its own.
func (e *CallExecutor) openCallClient(
	ctx context.Context, resolved *ResolvedServer, call *mcpToolCall,
) (*managedMCPClient, error) {
	sessionID := strings.TrimSpace(call.request.SessionID)
	target, targetErr := resolved.Target.Key()
	if e.remoteSessions == nil || sessionID == "" || targetErr != nil ||
		resolved.Server.EffectiveTransport() != compozyconfig.MCPServerTransportHTTP {
		return e.openClient(ctx, resolved, call.header)
	}
	if err := e.renderHTTPServer(ctx, resolved); err != nil {
		return nil, err
	}
	resolved.remoteAuth = &remoteAuthorization{epoch: resolved.credentialEpoch}
	resolved.remoteAuth.update(call.header, resolved.authRevision)
	return e.remoteSessions.acquire(
		ctx, remoteSessionKey{target: target, session: sessionID}, remoteSessionBinding(resolved), resolved.remoteAuth,
		func() (*managedMCPClient, error) { return e.openRenderedClient(ctx, resolved, call.header) },
	)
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
