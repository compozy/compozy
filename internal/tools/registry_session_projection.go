package tools

import (
	"context"
	"slices"
)

// DeferredDiscoveryProvider marks providers whose discovery may require external I/O.
type DeferredDiscoveryProvider interface {
	Provider
	DeferInitialDiscovery() bool
}

// BootstrapSessionProjection returns all callable tools from providers that do not defer discovery.
func (r *RuntimeRegistry) BootstrapSessionProjection(ctx context.Context, scope Scope) ([]ToolView, error) {
	include := includeInitialProvider
	if IsHostedCatalogRead(ctx) {
		include = func(provider Provider) bool {
			if p, ok := provider.(*MCPProvider); ok && p.catalog != nil {
				return true
			}
			return includeInitialProvider(provider)
		}
	}
	views, err := r.sessionProjection(ctx, scope, include, nil)
	if err != nil {
		return nil, err
	}
	required, err := r.bootstrapRequiresDeferredDiscovery(ctx, scope, views)
	if err != nil {
		return nil, err
	}
	if !required {
		return views, nil
	}
	return r.sessionProjection(ctx, scope, nil, nil)
}

// BootstrapSessionCall dispatches through the complete registry to enforce policy and conflict checks.
func (r *RuntimeRegistry) BootstrapSessionCall(
	ctx context.Context,
	scope Scope,
	req CallRequest,
) (ToolResult, error) {
	return r.Call(ctx, scope, req)
}

func includeInitialProvider(provider Provider) bool {
	deferred, ok := provider.(DeferredDiscoveryProvider)
	return !ok || !deferred.DeferInitialDiscovery()
}

func (r *RuntimeRegistry) bootstrapRequiresDeferredDiscovery(
	ctx context.Context,
	scope Scope,
	views []ToolView,
) (bool, error) {
	if !r.usePolicyInput {
		return false, nil
	}
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	if err != nil {
		return false, err
	}
	projected := make([]ToolID, 0, len(views))
	for i := range views {
		projected = append(projected, views[i].Descriptor.ID)
	}
	for _, pattern := range inputs.Agent.Tools {
		if !patternMatchesAnyTool(pattern, projected) {
			return true, nil
		}
	}
	if inputs.Session.Enforced {
		if len(inputs.Session.MCPServers) > 0 {
			return true, nil
		}
		for _, requiredID := range inputs.Session.Tools {
			if !containsToolID(projected, requiredID) {
				return true, nil
			}
		}
	}
	return false, nil
}

func patternMatchesAnyTool(pattern ToolPattern, ids []ToolID) bool {
	return slices.ContainsFunc(ids, pattern.Match)
}

func containsToolID(ids []ToolID, target ToolID) bool {
	return slices.Contains(ids, target)
}

func (r *RuntimeRegistry) sessionProjection(
	ctx context.Context,
	scope Scope,
	includeProvider func(Provider) bool,
	includeEntry func(*registryEntry) bool,
) ([]ToolView, error) {
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndexMatching(ctx, scope, includeProvider)
	if err != nil {
		return nil, err
	}
	entries := index.entries
	if includeEntry != nil {
		entries = make([]*registryEntry, 0, len(index.entries))
		for _, entry := range index.entries {
			if includeEntry(entry) {
				entries = append(entries, entry)
			}
		}
	}
	var evaluator PolicyEvaluator
	if includeEntry == nil {
		evaluator, err = r.evaluatorForIndex(ctx, scope, index)
	} else {
		ids := make([]ToolID, 0, len(entries))
		for _, entry := range entries {
			ids = append(ids, entry.descriptor.ID)
		}
		evaluator, err = r.evaluatorFor(ctx, scope, ids)
	}
	if err != nil {
		return nil, err
	}
	batching := slices.ContainsFunc(entries, func(entry *registryEntry) bool {
		_, ok := entry.provider.(ProjectionAvailabilityProvider)
		return ok && len(entry.conflicts) == 0
	})
	capacity := projectionCapacity(evaluator, entries)
	var allowed []sessionProjectionEntry
	var views []ToolView
	if batching {
		allowed = make([]sessionProjectionEntry, 0, capacity)
	} else {
		views = make([]ToolView, 0, capacity)
	}
	for _, entry := range entries {
		decision, err := evaluateIndexedDescriptor(ctx, scope, evaluator, entry.descriptor)
		if err != nil {
			return nil, err
		}
		if !decision.VisibleToSession || !decision.Callable {
			continue
		}
		if batching {
			allowed = append(allowed, sessionProjectionEntry{entry: entry, decision: decision})
			continue
		}
		views = appendCallableProjectionView(ctx, views, entry, decision, r.availabilityFor(ctx, scope, entry))
	}
	if !batching {
		return views, nil
	}
	batched := r.projectionAvailabilities(ctx, scope, allowed)
	views = make([]ToolView, 0, len(allowed))
	for _, candidate := range allowed {
		entry := candidate.entry
		availability, found := batched[entry.descriptor.ID]
		if !found || len(entry.conflicts) > 0 {
			availability = r.availabilityFor(ctx, scope, entry)
		}
		views = appendCallableProjectionView(ctx, views, entry, candidate.decision, availability)
	}
	return views, nil
}

// Tool views contain the full descriptor. A restricted session should not
// retain room for every native tool in the registry. MCP and extensions can
// inherit grants separately. This only sizes storage, never filters a view.
func projectionCapacity(evaluator PolicyEvaluator, entries []*registryEntry) int {
	policy, ok := evaluator.(*EffectivePolicyEvaluator)
	if !ok || !policy.inputs.Session.Enforced || len(policy.sessionAllowed) >= len(entries) {
		return len(entries)
	}
	n := len(policy.sessionAllowed)
	for _, entry := range entries {
		if isExternalDescriptor(&entry.descriptor) {
			n++
		}
	}
	return min(n, len(entries))
}

func appendCallableProjectionView(
	ctx context.Context,
	views []ToolView,
	entry *registryEntry,
	decision EffectiveToolDecision,
	availability Availability,
) []ToolView {
	decision = applyAvailabilityDecision(decision, availability)
	if !decision.VisibleToSession || !decision.Callable {
		return views
	}
	return append(views, ToolView{
		Descriptor: projectionDescriptor(ctx, entry.descriptor), Availability: availability, Decision: decision,
	})
}
