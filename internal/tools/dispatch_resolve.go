package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (r *RuntimeRegistry) resolveDispatchTarget(
	ctx context.Context,
	scope Scope,
	req CallRequest,
) (dispatchTarget, error) {
	id := req.ToolID
	entry, index, universe, err := r.resolveDispatchEntry(ctx, scope, id)
	if err != nil {
		return dispatchTarget{}, err
	}
	if entry == nil {
		return dispatchTarget{}, NewToolError(
			ErrorCodeNotFound,
			id,
			fmt.Sprintf("tool %q not found", id),
			ErrToolNotFound,
			ReasonToolUnknown,
		)
	}
	if req.ExpectedExtension != "" &&
		(entry.descriptor.Source.Kind != SourceExtension || entry.descriptor.Source.Owner != req.ExpectedExtension ||
			entry.descriptor.Backend.Kind != BackendExtensionHost ||
			entry.descriptor.Backend.ExtensionID != req.ExpectedExtension) {
		return dispatchTarget{}, NewToolError(
			ErrorCodeDenied, id, "tool ownership changed", ErrToolDenied, ReasonPolicyDenied,
		)
	}
	var evaluator PolicyEvaluator
	if index != nil {
		evaluator, err = r.evaluatorForIndex(ctx, scope, index)
	} else {
		evaluator, err = r.evaluatorFor(ctx, scope, universe)
	}
	if err != nil {
		return dispatchTarget{}, err
	}
	handle, availability := r.resolveHandleForDispatch(ctx, scope, entry)
	effective, isEffective := evaluator.(*EffectivePolicyEvaluator)
	var decision EffectiveToolDecision
	if isEffective && effective != nil {
		decision, err = effective.evaluateCallContext(ctx, scope, entry.descriptor, req.Input)
	} else {
		decision, err = evaluateIndexedDescriptor(ctx, scope, evaluator, entry.descriptor)
	}
	if err != nil {
		return dispatchTarget{}, err
	}
	decision = applyAvailabilityDecision(decision, availability)
	cloned := cloneDescriptor(entry.descriptor)
	view := ToolView{
		Descriptor:   cloned,
		Availability: availability,
		Decision:     decision,
	}
	target := dispatchTarget{
		descriptor: cloned,
		handle:     handle,
		view:       view,
		evaluator:  effective,
	}
	if !decision.Callable || isNilInterface(handle) {
		return target, nil
	}
	if err := ensureHandleMatchesDescriptor(entry.descriptor, handle); err != nil {
		return target, err
	}
	return target, nil
}

// resolveDispatchEntry finds one tool and all conflicts without indexing unrelated providers
// when no toolsets require expanding the full universe.
func (r *RuntimeRegistry) resolveDispatchEntry(
	ctx context.Context,
	scope Scope,
	id ToolID,
) (*registryEntry, *registryIndex, []ToolID, error) {
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(inputs.AllowToolsets) > 0 || len(inputs.Agent.Toolsets) > 0 {
		index, err := r.buildIndex(ctx, scope)
		if err != nil {
			return nil, nil, nil, err
		}
		ids := index.ids()
		return index.byID[id], index, ids, nil
	}
	isMCPTool := strings.HasPrefix(string(id), mcpNamespace+"__")
	var mcpOwner string
	if isMCPTool {
		if owner, ownerErr := MCPToolOwner(id); ownerErr == nil {
			mcpOwner = owner
		}
	}
	var entry *registryEntry
	record := func(descriptor Descriptor, provider Provider, providerIndex int) {
		if entry != nil {
			reason := conflictReason(&entry.descriptor, &descriptor)
			entry.conflicts = appendReason(entry.conflicts, reason)
			return
		}
		entry = &registryEntry{descriptor: descriptor, provider: provider, providerIndex: providerIndex}
	}
	for providerIndex, provider := range r.providers {
		if err := r.resolveDispatchFromProvider(
			ctx, scope, id, isMCPTool, mcpOwner, inputs.MCPReadOnlyTools, provider, providerIndex, record,
		); err != nil {
			return nil, nil, nil, err
		}
	}
	if entry == nil {
		return nil, nil, nil, nil
	}
	return entry, nil, []ToolID{id}, nil
}

func (r *RuntimeRegistry) useCachedMCPForDispatch(id ToolID) bool {
	if strings.HasPrefix(string(id), mcpNamespace+"__") {
		return false
	}
	switch id {
	case ToolIDToolList, ToolIDToolSearch, ToolIDToolInfo:
		return false
	}
	for _, provider := range r.providers {
		if mcp, ok := provider.(*MCPProvider); ok && mcp.catalog != nil {
			return true
		}
	}
	return false
}

func (r *RuntimeRegistry) resolveDispatchFromProvider(
	ctx context.Context,
	scope Scope,
	id ToolID,
	isMCPTool bool,
	mcpOwner string,
	readOnlyOverrides map[string]bool,
	provider Provider,
	providerIndex int,
	record func(Descriptor, Provider, int),
) error {
	switch typed := provider.(type) {
	case *NativeProvider:
		if item, ok := typed.tools[id]; ok {
			record(item.Descriptor, provider, providerIndex)
		}
		return nil
	case *MCPProvider:
		if !isMCPTool {
			return nil
		}
		return resolveDispatchFromMCPProvider(
			ctx, scope, id, mcpOwner, readOnlyOverrides, typed, providerIndex, record,
		)
	default:
		descriptors, _, listErr := r.listProvider(ctx, provider, providerIndex, scope)
		if listErr != nil {
			if abortsAggregateListing(ctx) {
				return listErr
			}
			logIsolatedListingFailure(ctx, "provider", sourceKey(provider.ID()), listErr)
			return nil
		}
		for i := range descriptors {
			if descriptors[i].ID != id {
				continue
			}
			descriptor := descriptors[i]
			applyMCPReadAuthority(&descriptor, readOnlyOverrides)
			record(descriptor, provider, providerIndex)
		}
		return nil
	}
}

func resolveDispatchFromMCPProvider(
	ctx context.Context,
	scope Scope,
	id ToolID,
	mcpOwner string,
	readOnlyOverrides map[string]bool,
	provider *MCPProvider,
	providerIndex int,
	record func(Descriptor, Provider, int),
) error {
	descriptors, allValid, err := provider.findProjectionDescriptors(ctx, scope, id, mcpOwner)
	if err != nil {
		if abortsAggregateListing(ctx) {
			return err
		}
		logIsolatedListingFailure(ctx, "provider", sourceKey(provider.ID()), err)
		return nil
	}
	for i := range descriptors {
		descriptor := descriptors[i]
		if !allValid {
			if err := descriptor.Validate(); err != nil {
				logIsolatedListingFailure(ctx, "descriptor", descriptor.ID.String(),
					indexValidationError(descriptor.ID, err))
				continue
			}
		}
		applyMCPReadAuthority(&descriptor, readOnlyOverrides)
		record(descriptor, provider, providerIndex)
	}
	return nil
}

func (r *RuntimeRegistry) ensureDispatchTargetCallable(
	ctx context.Context,
	target *dispatchTarget,
	req CallRequest,
	started time.Time,
) error {
	if !target.view.Decision.Callable {
		return r.failDispatch(ctx, target, req, started, denialErrorForView(&target.view), ToolCallDenied)
	}
	if isNilInterface(target.handle) {
		return r.failDispatch(ctx, target, req, started, NewToolError(
			ErrorCodeUnavailable,
			target.descriptor.ID,
			fmt.Sprintf("tool %q is unavailable", target.descriptor.ID),
			ErrToolUnavailable,
			ReasonBackendNotExecutable,
		), ToolCallDenied)
	}
	return nil
}

func (r *RuntimeRegistry) resolveHandleForDispatch(
	ctx context.Context,
	scope Scope,
	entry *registryEntry,
) (Handle, Availability) {
	if len(entry.conflicts) > 0 {
		return nil, Availability{
			Registered:  true,
			Enabled:     true,
			Conflicted:  true,
			ReasonCodes: append([]ReasonCode(nil), entry.conflicts...),
		}
	}
	if mcpProvider, ok := entry.provider.(*MCPProvider); ok {
		handle := mcpProvider.handleForDescriptor(scope, entry.descriptor)
		return finalizeHandleAvailability(ctx, scope, handle)
	}
	handle, ok, err := entry.provider.Resolve(ctx, scope, entry.descriptor.ID)
	if err != nil {
		LogBackendFailure(ctx, entry.descriptor.ID, "tool_registry_resolve", err)
		return nil, Availability{
			Registered:  true,
			Enabled:     true,
			ReasonCodes: []ReasonCode{ReasonBackendUnhealthy},
		}
	}
	if !ok || isNilInterface(handle) {
		return nil, Availability{
			Registered:  true,
			Enabled:     true,
			ReasonCodes: []ReasonCode{ReasonBackendNotExecutable},
		}
	}
	return finalizeHandleAvailability(ctx, scope, handle)
}

func finalizeHandleAvailability(ctx context.Context, scope Scope, handle Handle) (Handle, Availability) {
	availability := handle.Availability(ctx, scope)
	availability.Registered = true
	if err := availability.Validate(); err != nil {
		reason, found := ReasonOf(err)
		if !found {
			reason = ReasonBackendUnhealthy
		}
		return handle, Availability{
			Registered:  true,
			Enabled:     availability.Enabled,
			Available:   availability.Available,
			Authorized:  availability.Authorized,
			Executable:  false,
			Conflicted:  availability.Conflicted,
			ReasonCodes: appendReason(availability.ReasonCodes, reason),
		}
	}
	return handle, availability
}

func ensureHandleMatchesDescriptor(descriptor Descriptor, handle Handle) error {
	switch typed := handle.(type) {
	case *nativeHandle:
		if typed != nil && typed.descriptor.ID == descriptor.ID &&
			typed.descriptor.Backend.Kind == descriptor.Backend.Kind {
			return nil
		}
	case *mcpHandle:
		if typed != nil && typed.descriptor.ID == descriptor.ID &&
			typed.descriptor.Backend.Kind == descriptor.Backend.Kind {
			return nil
		}
	}
	if err := ValidateHandle(handle); err != nil {
		return NewToolError(
			ErrorCodeUnavailable,
			descriptor.ID,
			fmt.Sprintf("tool %q handle rejected", descriptor.ID),
			fmt.Errorf("%w: %w", ErrToolUnavailable, err),
			ReasonRuntimeDescriptorMismatch,
		)
	}
	handleDescriptor := handle.Descriptor()
	if handleDescriptor.ID != descriptor.ID || handleDescriptor.Backend.Kind != descriptor.Backend.Kind {
		return NewToolError(
			ErrorCodeUnavailable,
			descriptor.ID,
			fmt.Sprintf("tool %q handle descriptor mismatch", descriptor.ID),
			ErrToolUnavailable,
			ReasonRuntimeDescriptorMismatch,
		)
	}
	return nil
}
