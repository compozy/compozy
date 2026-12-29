package compozysdk

import (
	"context"
	"slices"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// ExtensionToolApproval describes payments, editable fields and an optional idempotency key.
type ExtensionToolApproval = contracts.ExtensionToolApproval

// EditableField identifies one input that a person can edit before approval.
type EditableField = contracts.EditableField

func cloneSDKApproval(src *ExtensionToolApproval) *ExtensionToolApproval {
	if src == nil {
		return nil
	}
	out := *src
	out.Editable = slices.Clone(src.Editable)
	return &out
}

// GetImplementedMethods returns the sorted method list advertised during initialize.
func (e *Extension) GetImplementedMethods() []string {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	methods := map[string]struct{}{
		healthCheckMethod: {},
		shutdownMethod:    {},
	}
	for method := range e.handlers {
		methods[method] = struct{}{}
	}
	if len(e.toolHandlers) > 0 {
		methods[ExtensionServiceMethodProvideTools] = struct{}{}
		methods[ExtensionServiceMethodToolsCall] = struct{}{}
	}
	if len(e.heartbeatHandlers) > 0 {
		methods[ExtensionServiceMethodHeartbeatSourcePoll] = struct{}{}
	}
	if len(e.watchHandlers) > 0 {
		methods[ExtensionServiceMethodWatchPoll] = struct{}{}
	}
	out := make([]string, 0, len(methods))
	for method := range methods {
		out = append(out, method)
	}
	slices.Sort(out)
	return out
}

// GetToolDescriptors returns runtime descriptors registered by Tool.
func (e *Extension) GetToolDescriptors() []ExtensionToolRuntimeDescriptor {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	descriptors := make([]ExtensionToolRuntimeDescriptor, 0, len(e.toolHandlers))
	for _, tool := range e.toolHandlers {
		descriptor := tool.descriptor
		descriptor.Capabilities = slices.Clone(descriptor.Capabilities)
		descriptor.InputSchema = cloneRawMessage(descriptor.InputSchema)
		descriptor.OutputSchema = cloneRawMessage(descriptor.OutputSchema)
		descriptor.Approval = cloneSDKApproval(descriptor.Approval)
		descriptor.Command = cloneSDKCommandSpec(descriptor.Command)
		descriptors = append(descriptors, descriptor)
	}
	slices.SortFunc(descriptors, func(a, b ExtensionToolRuntimeDescriptor) int {
		return strings.Compare(a.Handler, b.Handler)
	})
	return descriptors
}

func (e *Extension) registerTool(
	handler string,
	options ToolOptions,
	fn func(context.Context, rawToolRequest) (ToolResult, error),
) error {
	cleanHandler := strings.TrimSpace(handler)
	if cleanHandler == "" {
		return NewInvalidParamsError("tool handler is required", nil)
	}
	inputSchema, err := normalizeSchema(options.InputSchema, "input_schema", true)
	if err != nil {
		return err
	}
	outputSchema, err := normalizeSchema(options.OutputSchema, "output_schema", false)
	if err != nil {
		return err
	}
	toolID := options.ID
	if toolID == "" {
		toolID, err = canonicalExtensionToolID(e.definition.Name, cleanHandler)
		if err != nil {
			return err
		}
	}
	if err := toolID.Validate(); err != nil {
		return err
	}
	inputDigest, err := SchemaDigest(inputSchema)
	if err != nil {
		return err
	}
	outputDigest := ""
	if len(outputSchema) > 0 {
		outputDigest, err = SchemaDigest(outputSchema)
		if err != nil {
			return err
		}
	}
	readOnly, risk := normalizedToolAccess(options)
	descriptor := ExtensionToolRuntimeDescriptor{
		Approval:            cloneSDKApproval(options.Approval),
		Profile:             strings.TrimSpace(options.Profile),
		ID:                  toolID,
		Handler:             cleanHandler,
		Description:         strings.TrimSpace(options.Description),
		FriendlyVerb:        strings.TrimSpace(options.FriendlyVerb),
		Preview:             strings.TrimSpace(options.Preview),
		InputSchema:         cloneRawMessage(inputSchema),
		OutputSchema:        cloneRawMessage(outputSchema),
		ResultComponent:     strings.TrimSpace(options.ResultComponent),
		InputSchemaDigest:   inputDigest,
		OutputSchemaDigest:  outputDigest,
		ReadOnly:            readOnly,
		Risk:                risk,
		RequiresInteraction: options.RequiresInteraction,
		Capabilities:        normalizeStrings(options.Capabilities),
		Command:             cloneSDKCommandSpec(options.Command),
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.initialized {
		return NewInvalidParamsError("extension registration is closed after initialize", nil)
	}
	if err := e.ensureToolRegistrationAvailableLocked(cleanHandler, toolID); err != nil {
		return err
	}
	e.toolHandlers[cleanHandler] = registeredTool{
		descriptor:           descriptor,
		handler:              fn,
		sensitiveInputFields: normalizeStrings(options.SensitiveInputFields),
	}
	e.definition.Capabilities.Provides = normalizeStrings(
		append(e.definition.Capabilities.Provides, CapabilityToolProvider),
	)
	e.transport.Handle(ExtensionServiceMethodProvideTools, e.dispatch)
	e.transport.Handle(ExtensionServiceMethodToolsCall, e.dispatch)
	return nil
}

func normalizedToolAccess(options ToolOptions) (bool, RiskClass) {
	if options.Approval != nil && options.Approval.Payment {
		options.ReadOnly = false
		if options.Risk == RiskRead {
			options.Risk = RiskMutating
		}
	}
	if options.Risk != "" {
		return options.ReadOnly, options.Risk
	}
	if options.ReadOnly {
		return true, RiskRead
	}
	return false, RiskMutating
}

func (e *Extension) ensureToolRegistrationAvailableLocked(handler string, toolID ToolID) error {
	if _, ok := e.toolHandlers[handler]; ok {
		return NewInvalidParamsError("tool handler already registered", map[string]any{extensionHandlerKey: handler})
	}
	for existingHandler, existingTool := range e.toolHandlers {
		if existingTool.descriptor.ID == toolID {
			return NewInvalidParamsError("tool id already registered", map[string]any{
				extensionToolIDKey:  toolID,
				"existing_handler":  existingHandler,
				extensionHandlerKey: handler,
			})
		}
	}
	if _, ok := e.handlers[ExtensionServiceMethodProvideTools]; ok {
		return NewInvalidParamsError("provide_tools is reserved by Tool", nil)
	}
	if _, ok := e.handlers[ExtensionServiceMethodToolsCall]; ok {
		return NewInvalidParamsError("tools/call is reserved by Tool", nil)
	}
	return nil
}

func (e *Extension) bindBuiltins() {
	e.transport.Handle(initializeMethod, e.dispatch)
	e.transport.Handle(healthCheckMethod, e.dispatch)
	e.transport.Handle(shutdownMethod, e.dispatch)
}
