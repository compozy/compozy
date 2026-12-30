package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

var _ toolspkg.ExtensionToolInvoker = (*Manager)(nil)

// ProvideTools calls the negotiated runtime descriptor endpoint for one
// tool-provider extension.
func (m *Manager) ProvideTools(
	ctx context.Context,
	extensionName string,
) ([]toolspkg.ExtensionToolRuntimeDescriptor, error) {
	return m.ProvideToolsForInstance(ctx, GlobalInstanceKey(extensionName))
}

// ProvideToolsForInstance resolves the runtime bound to one trusted workspace instance.
func (m *Manager) ProvideToolsForInstance(
	ctx context.Context,
	key InstanceKey,
) ([]toolspkg.ExtensionToolRuntimeDescriptor, error) {
	process, name, err := m.extensionServiceProcessForInstance(
		ctx,
		key,
		extensionprotocol.ExtensionServiceMethodProvideTools,
	)
	if err != nil {
		return nil, err
	}

	var response toolspkg.ExtensionProvideToolsResponse
	if err := process.Call(
		ctx,
		string(extensionprotocol.ExtensionServiceMethodProvideTools),
		struct{}{},
		&response,
	); err != nil {
		return nil, fmt.Errorf("extension: provide tools via %q: %w", name, err)
	}
	return cloneRuntimeToolDescriptors(response.Tools), nil
}

// CallTool invokes one reconciled extension-host tool through the existing
// subprocess JSON-RPC transport.
func (m *Manager) CallTool(
	ctx context.Context,
	extensionName string,
	req toolspkg.ExtensionToolCallRequest,
) (toolspkg.ToolResult, error) {
	return m.CallToolForInstance(ctx, GlobalInstanceKey(extensionName), req)
}

// CallToolForInstance invokes the effective runtime bound to one trusted workspace.
func (m *Manager) CallToolForInstance(
	ctx context.Context,
	key InstanceKey,
	req toolspkg.ExtensionToolCallRequest,
) (result toolspkg.ToolResult, callErr error) {
	sent := false
	defer func() {
		if !sent {
			callErr = toolspkg.DefiniteToolFailure(callErr)
		}
	}()
	if err := req.ToolID.Validate(); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if strings.TrimSpace(req.Handler) == "" {
		return toolspkg.ToolResult{}, toolspkg.NewValidationError(
			"handler",
			toolspkg.ReasonHandlerMissing,
			"handler is required",
		)
	}

	process, instance, err := m.resolveExtensionServiceProcess(
		ctx,
		key,
		extensionprotocol.ExtensionServiceMethodToolsCall,
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}

	finish, err := m.admitToolCall(instance, process)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	defer finish()
	name := instance.Name
	req.Handler = strings.TrimSpace(req.Handler)
	if req.Caller.Kind == "" {
		req.Caller, _ = extensionToolCaller(toolspkg.Scope{SessionID: req.SessionID})
	}
	req.Input = cloneRawMessage(req.Input)
	finishTracking := func() {}
	if m.toolCallTracker != nil {
		invocationID, finish, trackErr := m.toolCallTracker.BeginExtensionToolCall(ctx, instance, req)
		if trackErr != nil {
			return toolspkg.ToolResult{}, fmt.Errorf("extension: begin tool call tracking for %q: %w", name, trackErr)
		}
		req.InvocationID = invocationID
		if finish != nil {
			finishTracking = finish
		}
	}
	defer finishTracking()
	defer toolspkg.BeginHostedWaitProgress(ctx)()
	var response toolspkg.ExtensionToolCallResponse
	sent = true
	if err := process.Call(ctx, string(extensionprotocol.ExtensionServiceMethodToolsCall), req, &response); err != nil {
		failure := extensionDispatchFailure(req.ToolID, err)
		return toolspkg.ToolResult{}, fmt.Errorf("extension: call tool via %q: %w", name, failure)
	}
	return response.Result, nil
}

func extensionDispatchFailure(id toolspkg.ToolID, err error) error {
	failure := extensionToolCallError(id, err)
	if _, answered := errors.AsType[*subprocess.RPCError](err); !answered {
		return failure
	}
	// An extension can lose the upstream response after it sends the request.
	if toolErr, ok := errors.AsType[*toolspkg.ToolError](failure); ok &&
		(toolErr.Code == toolspkg.ErrorCodeTimedOut || toolErr.Code == toolspkg.ErrorCodeCanceled) {
		return failure
	}
	return toolspkg.DefiniteToolFailure(failure)
}

func extensionToolCallError(id toolspkg.ToolID, err error) error {
	rpcErr, ok := errors.AsType[*subprocess.RPCError](err)
	if !ok {
		return err
	}
	if len(rpcErr.Data) == 0 {
		if mapped, ok := standardRPCErrorToolError(id, rpcErr); ok {
			return mapped
		}
		return err
	}
	var toolErr toolspkg.ToolError
	if decodeErr := json.Unmarshal(rpcErr.Data, &toolErr); decodeErr != nil {
		// Data may be a valid JSON value that is not the ToolError envelope (a
		// string/array/number). Still honor the standard protocol code rather than
		// collapsing it to a generic backend failure.
		if mapped, ok := standardRPCErrorToolError(id, rpcErr); ok {
			mapped.Err = errors.Join(mapped.Err, fmt.Errorf("extension: decode tool error data: %w", decodeErr))
			return mapped
		}
		return errors.Join(err, fmt.Errorf("extension: decode tool error data: %w", decodeErr))
	}
	if !extensionToolErrorCodeAllowed(toolErr.Code) || strings.TrimSpace(toolErr.Message) == "" {
		if mapped, ok := standardRPCErrorToolError(id, rpcErr); ok {
			return mapped
		}
		return err
	}
	toolErr.ToolID = id
	toolErr.Err = err
	toolErr.PublicMessage = diagnostics.RedactAndBound(toolErr.Message, 2048)
	restoreExtensionDomainError(&toolErr, rpcErr.Data)
	if toolErr.Operator != nil {
		toolErr.Operator.Cause = strings.TrimSpace(toolErr.Operator.Cause)
		toolErr.Operator.Recovery = strings.TrimSpace(toolErr.Operator.Recovery)
		if toolErr.Operator.Cause == "" || toolErr.Operator.Recovery == "" {
			toolErr.Operator = nil
		}
	}
	return &toolErr
}

// Only published extension reasons belong in the public tool error.
func standardRPCErrorToolError(id toolspkg.ToolID, rpcErr *subprocess.RPCError) (*toolspkg.ToolError, bool) {
	var code toolspkg.ErrorCode
	var cause error
	switch rpcErr.Code {
	case -32602:
		code, cause = toolspkg.ErrorCodeInvalidInput, toolspkg.ErrToolInvalidInput
	case -32601:
		code, cause = toolspkg.ErrorCodeNotFound, toolspkg.ErrToolNotFound
	case -32010, -32603:
		var data struct {
			Reason string `json:"error"`
			Code   string `json:"code"`
		}
		if json.Unmarshal(rpcErr.Data, &data) != nil || data.Code != "" || strings.TrimSpace(data.Reason) == "" {
			return nil, false
		}
		code, cause = toolspkg.ErrorCodeBackendFailed, toolspkg.ErrToolBackendFailed
	default:
		return nil, false
	}
	reason := diagnostics.RedactAndBound(extensionRPCErrorMessage(rpcErr), 2048)
	toolErr := toolspkg.NewToolError(code, id, reason, fmt.Errorf("%w: %w", cause, rpcErr))
	toolErr.PublicMessage = reason
	return toolErr, true
}

// extensionRPCErrorMessage prefers the extension-supplied detail carried in the
// JSON-RPC data payload (the SDK puts the concrete reason under "error") over the
// generic protocol message such as "Invalid params".
func extensionRPCErrorMessage(rpcErr *subprocess.RPCError) string {
	if len(rpcErr.Data) > 0 {
		// Decode each candidate independently so a mistyped sibling field cannot
		// make the whole payload fail and discard a valid detail string.
		var errorDetail struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rpcErr.Data, &errorDetail) == nil {
			if msg := strings.TrimSpace(errorDetail.Error); msg != "" {
				return msg
			}
		}
		var messageDetail struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(rpcErr.Data, &messageDetail) == nil {
			if msg := strings.TrimSpace(messageDetail.Message); msg != "" {
				return msg
			}
		}
		// A bare JSON string is a valid data payload and often carries the reason.
		var scalar string
		if json.Unmarshal(rpcErr.Data, &scalar) == nil {
			if msg := strings.TrimSpace(scalar); msg != "" {
				return msg
			}
		}
	}
	return strings.TrimSpace(rpcErr.Message)
}

func extensionToolErrorCodeAllowed(code toolspkg.ErrorCode) bool {
	switch code {
	case toolspkg.ErrorCodeNotFound,
		toolspkg.ErrorCodeConflict,
		toolspkg.ErrorCodeUnavailable,
		toolspkg.ErrorCodeDenied,
		toolspkg.ErrorCodeApprovalRequired,
		toolspkg.ErrorCodeInvalidInput,
		toolspkg.ErrorCodeResultTooLarge,
		toolspkg.ErrorCodeBackendFailed,
		toolspkg.ErrorCodeCanceled,
		toolspkg.ErrorCodeTimedOut,
		toolspkg.ErrorCodeModelNotFound,
		toolspkg.ErrorCodeReasoningEffortUnsupported:
		return true
	default:
		return false
	}
}

func (m *Manager) extensionServiceProcess(
	ctx context.Context,
	extensionName string,
	method extensionprotocol.ExtensionServiceMethod,
) (processHandle, string, error) {
	return m.extensionServiceProcessForInstance(ctx, GlobalInstanceKey(extensionName), method)
}

func (m *Manager) extensionServiceProcessForInstance(
	ctx context.Context,
	key InstanceKey,
	method extensionprotocol.ExtensionServiceMethod,
) (processHandle, string, error) {
	process, resolved, err := m.resolveExtensionServiceProcess(ctx, key, method)
	return process, resolved.Name, err
}

func (m *Manager) resolveExtensionServiceProcess(
	ctx context.Context,
	key InstanceKey,
	method extensionprotocol.ExtensionServiceMethod,
) (processHandle, InstanceKey, error) {
	if ctx == nil {
		return nil, InstanceKey{}, ErrContextRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, InstanceKey{}, err
	}
	if m == nil {
		return nil, InstanceKey{}, ErrManagerRequired
	}
	requestedKey := key.Normalize()
	key, err := m.ensureProfileRuntime(ctx, requestedKey)
	if err != nil {
		return nil, requestedKey, err
	}
	return m.extensionServiceProcessForRuntime(key, method)
}

func (m *Manager) extensionServiceProcessForRuntime(
	key InstanceKey,
	method extensionprotocol.ExtensionServiceMethod,
) (processHandle, InstanceKey, error) {
	name := key.Name
	methodName := string(method)
	if strings.TrimSpace(methodName) == "" {
		return nil, InstanceKey{}, errors.New("extension: service method is required")
	}

	m.mu.RLock()
	ext := m.instanceLocked(key)
	if ext == nil && !key.IsGlobal() {
		ext = m.extensions[name]
	}
	if ext == nil || ext.process == nil || !ext.active {
		m.mu.RUnlock()
		return nil, key, fmt.Errorf("extension: extension %q is not active: %w", name, toolspkg.ErrToolUnavailable)
	}
	grantedMethods := extensionprotocol.CapabilityServiceMethods(ext.info.Capabilities.Provides)
	if ext.manifest != nil {
		manifestMethods := extensionprotocol.CapabilityServiceMethods(ext.manifest.Capabilities.Provides)
		if len(manifestMethods) > 0 {
			grantedMethods = manifestMethods
		}
	}
	process := ext.process
	resolved := ext.instanceKey()
	if resolved.Name == "" {
		resolved = key
	}
	initialize := cloneInitializeResponse(ext.initialize)
	m.mu.RUnlock()

	if !slices.Contains(grantedMethods, methodName) {
		return nil, key, fmt.Errorf(
			"extension: extension %q is not granted service method %q: %w",
			name,
			methodName,
			toolspkg.ErrToolUnavailable,
		)
	}
	if initialize == nil || !slices.Contains(initialize.ImplementedMethods, methodName) {
		return nil, key, fmt.Errorf(
			"extension: extension %q does not implement %q: %w",
			name,
			methodName,
			toolspkg.ErrToolUnavailable,
		)
	}
	return process, resolved, nil
}

func cloneRuntimeToolDescriptors(
	src []toolspkg.ExtensionToolRuntimeDescriptor,
) []toolspkg.ExtensionToolRuntimeDescriptor {
	if len(src) == 0 {
		return nil
	}
	cloned := make([]toolspkg.ExtensionToolRuntimeDescriptor, len(src))
	for index := range src {
		cloned[index] = src[index]
		cloned[index].Capabilities = slices.Clone(src[index].Capabilities)
		cloned[index].Approval = cloneToolApproval(src[index].Approval)
		cloned[index].Command = cloneExtensionCommandSpec(src[index].Command)
	}
	return cloned
}
