package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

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
) (toolspkg.ToolResult, error) {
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
	if err := process.Call(ctx, string(extensionprotocol.ExtensionServiceMethodToolsCall), req, &response); err != nil {
		return toolspkg.ToolResult{}, fmt.Errorf(
			"extension: call tool via %q: %w",
			name,
			extensionToolCallError(req.ToolID, err),
		)
	}
	return response.Result, nil
}

func extensionToolCallError(id toolspkg.ToolID, err error) error {
	rpcErr, ok := errors.AsType[*subprocess.RPCError](err)
	if !ok || len(rpcErr.Data) == 0 {
		return err
	}
	var toolErr toolspkg.ToolError
	if decodeErr := json.Unmarshal(rpcErr.Data, &toolErr); decodeErr != nil {
		return errors.Join(err, fmt.Errorf("extension: decode tool error data: %w", decodeErr))
	}
	if !extensionToolErrorCodeAllowed(toolErr.Code) || strings.TrimSpace(toolErr.Message) == "" {
		return err
	}
	toolErr.ToolID = id
	toolErr.Err = err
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
		cloned[index].Command = cloneExtensionCommandSpec(src[index].Command)
	}
	return cloned
}
