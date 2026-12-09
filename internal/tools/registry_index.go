package tools

import (
	"context"
	"slices"
	"strings"
	"sync"
)

type registryIndex struct {
	entries []*registryEntry
	byID    map[ToolID]*registryEntry
	// degraded marks an index built from a failed or partial provider listing; callers must not
	// memoize it.
	degraded bool
}

type registryEntry struct {
	descriptor    Descriptor
	provider      Provider
	providerIndex int
	conflicts     []ReasonCode
}

func (r *RuntimeRegistry) buildIndex(ctx context.Context, scope Scope) (*registryIndex, error) {
	return r.buildIndexMatching(ctx, scope, nil)
}

// buildIndexMatching reuses native descriptors, validates fresh dynamic listings, and preserves conflicts.
func (r *RuntimeRegistry) buildIndexMatching(
	ctx context.Context,
	scope Scope,
	include func(Provider) bool,
) (*registryIndex, error) {
	if cache, ok := ctx.Value(policyResolutionKey{}).(*policyResolutionCache); ok && include == nil {
		key := policyResolutionScope{registry: r, scope: scope}
		cache.indexMu.Lock()
		defer cache.indexMu.Unlock()
		if index := cache.indexes[key]; index != nil {
			return index, nil
		}
		index, err := r.buildUncachedIndex(ctx, scope, include)
		if err == nil {
			if cache.indexes == nil {
				cache.indexes = make(map[policyResolutionScope]*registryIndex)
			}
			cache.indexes[key] = index
		}
		return index, err
	}
	return r.buildUncachedIndex(ctx, scope, include)
}

func (r *RuntimeRegistry) buildUncachedIndex(
	ctx context.Context,
	scope Scope,
	include func(Provider) bool,
) (*registryIndex, error) {
	inputs, err := r.policyInputsFor(ctx, scope)
	if err != nil {
		return nil, err
	}
	estimated := 0
	for _, provider := range r.providers {
		if include != nil && !include(provider) {
			continue
		}
		if native, ok := provider.(*NativeProvider); ok {
			estimated += len(native.ids)
		}
	}
	index := &registryIndex{
		entries: make([]*registryEntry, 0, estimated),
		byID:    make(map[ToolID]*registryEntry, estimated),
	}
	for providerIndex, provider := range r.providers {
		if include != nil && !include(provider) {
			continue
		}
		if native, ok := provider.(*NativeProvider); ok {
			// Native descriptors are validated and privately cloned at construction.
			for _, id := range native.ids {
				index.add(native.tools[id].Descriptor, provider, providerIndex)
			}
			continue
		}
		descriptors, complete, err := r.listProvider(ctx, provider, providerIndex, scope)
		if err != nil {
			if abortsAggregateListing(ctx) {
				return nil, err
			}
			logIsolatedListingFailure(ctx, "provider", sourceKey(provider.ID()), err)
			index.degraded = true
			continue
		}
		// A partial listing (failed MCP source, dropped descriptor) must not be memoized either.
		index.degraded = index.degraded || !complete
		for descriptorIndex := range descriptors {
			descriptor := descriptors[descriptorIndex]
			applyMCPReadAuthority(&descriptor, inputs.MCPReadOnlyTools)
			index.add(descriptor, provider, providerIndex)
		}
	}
	slices.SortFunc(index.entries, func(a *registryEntry, b *registryEntry) int {
		return strings.Compare(a.descriptor.ID.String(), b.descriptor.ID.String())
	})
	if include == nil {
		r.descriptorMetadata.remember(scope.WorkspaceID, index.entries)
	}
	return index, nil
}

// add retains the first descriptor for each ID and records conflicts from subsequent providers.
func (i *registryIndex) add(descriptor Descriptor, provider Provider, providerIndex int) {
	if existing, ok := i.byID[descriptor.ID]; ok {
		reason := conflictReason(&existing.descriptor, &descriptor)
		existing.conflicts = appendReason(existing.conflicts, reason)
		return
	}
	entry := &registryEntry{descriptor: descriptor, provider: provider, providerIndex: providerIndex}
	i.byID[descriptor.ID] = entry
	i.entries = append(i.entries, entry)
}

func (r *RuntimeRegistry) evaluatorFor(ctx context.Context, scope Scope, ids []ToolID) (PolicyEvaluator, error) {
	if r.usePolicyInput {
		inputs, err := r.policyInputsFor(ctx, scope)
		if err != nil {
			return nil, err
		}
		var dropped []string
		inputs, dropped = dropRetiredPolicyInputs(inputs, r.toolsets, ids)
		WarnRetiredToolReferences(retiredPolicyOwner(scope), dropped)
		return newEffectivePolicyEvaluatorWithNormalizedUniverse(inputs, r.toolsets, ids)
	}
	if r.evaluator != nil {
		return r.evaluator, nil
	}
	return newEffectivePolicyEvaluatorWithNormalizedUniverse(DefaultPolicyInputs(), ToolsetCatalog{}, ids)
}

func retiredPolicyOwner(scope Scope) string {
	switch {
	case strings.TrimSpace(scope.SessionID) != "":
		return "session:" + strings.TrimSpace(scope.SessionID)
	case strings.TrimSpace(scope.AgentName) != "":
		return "agent:" + strings.TrimSpace(scope.AgentName)
	case strings.TrimSpace(scope.WorkspaceID) != "":
		return "workspace:" + strings.TrimSpace(scope.WorkspaceID)
	default:
		return "policy:global"
	}
}

func (r *RuntimeRegistry) policyInputsFor(ctx context.Context, scope Scope) (PolicyInputs, error) {
	if cache, ok := ctx.Value(policyResolutionKey{}).(*policyResolutionCache); ok {
		key := policyResolutionScope{registry: r, scope: scope}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if value, ok := cache.values[key]; ok {
			return clonePolicyInputs(value.inputs), value.err
		}
		inputs, err := r.resolvePolicyInputs(ctx, scope)
		cache.values[key] = policyResolution{inputs, err}
		return inputs, err
	}
	return r.resolvePolicyInputs(ctx, scope)
}

func (r *RuntimeRegistry) resolvePolicyInputs(ctx context.Context, scope Scope) (PolicyInputs, error) {
	resolver := r.policyResolver
	if resolver == nil {
		resolver = NewStaticPolicyInputResolver(r.policyInputs)
	}
	inputs, err := resolver.Resolve(ctx, scope)
	return clonePolicyInputs(inputs), err
}

func (r *RuntimeRegistry) toolsetView(toolset Toolset, universe []ToolID) ToolsetView {
	expanded, err := r.toolsets.Expand(toolset.ID, universe)
	if err != nil {
		reason, ok := ReasonOf(err)
		if !ok {
			reason = ReasonToolUnknown
		}
		return ToolsetView{
			Toolset:     cloneToolset(toolset),
			ReasonCodes: []ReasonCode{reason},
		}
	}
	return ToolsetView{
		Toolset:       cloneToolset(toolset),
		ExpandedTools: expanded,
	}
}

func (i *registryIndex) ids() []ToolID {
	ids := make([]ToolID, 0, len(i.entries))
	for _, entry := range i.entries {
		ids = append(ids, entry.descriptor.ID)
	}
	return ids
}

func indexValidationError(id ToolID, err error) error {
	reason, ok := ReasonOf(err)
	if !ok {
		reason = ReasonPolicyDenied
	}
	code := ErrorCodeDenied
	if reason == ReasonIDTooLong || reason == ReasonConflictedID || reason == ReasonConflictedSanitizedName {
		code = ErrorCodeConflict
	}
	return NewToolError(code, id, "tool descriptor rejected during indexing", err, reason)
}

func conflictReason(existing *Descriptor, candidate *Descriptor) ReasonCode {
	if isExternalDescriptor(existing) && isExternalDescriptor(candidate) &&
		externalRawKey(existing) != externalRawKey(candidate) {
		return ReasonConflictedSanitizedName
	}
	return ReasonConflictedID
}

func isExternalDescriptor(d *Descriptor) bool {
	return d != nil && (d.Source.Kind == SourceMCP || d.Source.Kind == SourceExtension)
}

func externalRawKey(d *Descriptor) string {
	if d == nil {
		return ""
	}
	return string(d.Source.Kind) + "\x00" + d.Source.Owner + "\x00" +
		d.Source.RawServerName + "\x00" + d.Source.RawToolName
}

func sourceKey(source SourceRef) string {
	return string(source.Kind) + "\x00" + source.Owner + "\x00" +
		source.RawServerName + "\x00" + source.RawToolName + "\x00" + source.Scope + "\x00" +
		source.ProfileID + "\x00" + source.WorkspaceID + "\x00" + source.ResourceID + "\x00" + source.ResourceVersion
}

type policyResolutionKey struct{}
type policyResolution struct {
	inputs PolicyInputs
	err    error
}
type policyResolutionCache struct {
	externalMu     sync.Mutex
	externalStamps map[projectionListingKey]string
	mu             sync.Mutex
	values         map[policyResolutionScope]policyResolution
	indexMu        sync.Mutex
	indexes        map[policyResolutionScope]*registryIndex
	availabilityMu sync.Mutex
	availabilities map[policyResolutionScope]map[ToolID]Availability
	visibilityMu   sync.Mutex
	visibilities   map[policyResolutionScope]string
}

// ReadContext shares policy and indexes only for one logical read; mutations require a new context.
func (r *RuntimeRegistry) ReadContext(ctx context.Context) context.Context {
	return r.readContext(ctx, false)
}

// FreshReadContext starts a new read without inheriting any policy, index, or listing memo.
func (r *RuntimeRegistry) FreshReadContext(ctx context.Context) context.Context {
	return r.readContext(WithProjectionListings(ctx, NewProjectionListings()), true)
}

func (r *RuntimeRegistry) readContext(ctx context.Context, fresh bool) context.Context {
	if fresh || ctx.Value(policyResolutionKey{}) == nil {
		ctx = context.WithValue(ctx, policyResolutionKey{}, &policyResolutionCache{
			values: make(map[policyResolutionScope]policyResolution),
		})
	}
	if resolver, ok := r.policyResolver.(interface {
		PolicyReadContext(context.Context, bool) context.Context
	}); ok {
		ctx = resolver.PolicyReadContext(ctx, fresh)
	}
	return ctx
}

type policyResolutionScope struct {
	registry *RuntimeRegistry
	scope    Scope
}
