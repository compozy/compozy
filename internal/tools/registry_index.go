package tools

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
)

type registryIndex struct {
	version       uint64
	entries       []*registryEntry
	byID          map[ToolID]*registryEntry
	cachedIDs     []ToolID
	mcpToolCounts map[string]int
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

type providerIndexSlice struct {
	provider        Provider
	providerIndex   int
	descriptors     []Descriptor
	needsValidation bool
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
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	if err != nil {
		return nil, err
	}
	if include == nil && r.nativeBase.nativeOnly && r.nativeBase.staticIndex != nil {
		r.descriptorMetadata.rememberIndex(scope.WorkspaceID, r.nativeBase.staticIndex)
		return r.nativeBase.staticIndex, nil
	}
	if include != nil {
		return r.buildFilteredIndex(ctx, scope, inputs, include)
	}
	return r.buildFullIndex(ctx, scope, inputs)
}

func (r *RuntimeRegistry) buildFullIndex(
	ctx context.Context,
	scope Scope,
	inputs PolicyInputs,
) (*registryIndex, error) {
	providerSlices := make([]providerIndexSlice, 0, len(r.providers))
	sliceKeys := make([]descriptorSliceKey, 0, len(r.providers))
	retained := make([][]Descriptor, 0, len(r.providers))
	degraded := false
	allImmutable := true
	anyAgentReadOnlyOverride := false
	totalDynamic := 0

	for providerIndex, provider := range r.providers {
		if _, ok := provider.(*NativeProvider); ok {
			continue
		}
		if mcp, ok := provider.(*MCPProvider); ok {
			mcpSlices, err := r.listMCPProviderSlices(ctx, mcp, providerIndex, scope)
			if err != nil {
				if abortsAggregateListing(ctx) {
					return nil, err
				}
				logIsolatedListingFailure(ctx, "provider", sourceKey(provider.ID()), err)
				degraded = true
				continue
			}
			degraded = degraded || !mcpSlices.complete
			anyAgentReadOnlyOverride = anyAgentReadOnlyOverride || mcpSlices.hasAgentReadOnlyOverride
			if !mcpSlices.allValid {
				allImmutable = false
			}
			for _, part := range mcpSlices.slices {
				if len(part) == 0 {
					continue
				}
				providerSlices = append(providerSlices, providerIndexSlice{
					provider:        provider,
					providerIndex:   providerIndex,
					descriptors:     part,
					needsValidation: !mcpSlices.allValid,
				})
				sliceKeys = append(sliceKeys, descriptorSliceKey{
					providerIndex: providerIndex,
					ptr:           &part[0],
					length:        len(part),
				})
				retained = append(retained, part)
				totalDynamic += len(part)
			}
			continue
		}
		descriptors, complete, err := r.listProvider(ctx, provider, providerIndex, scope)
		if err != nil {
			if abortsAggregateListing(ctx) {
				return nil, err
			}
			logIsolatedListingFailure(ctx, "provider", sourceKey(provider.ID()), err)
			degraded = true
			continue
		}
		degraded = degraded || !complete
		if len(descriptors) == 0 {
			continue
		}
		providerSlices = append(providerSlices, providerIndexSlice{
			provider:      provider,
			providerIndex: providerIndex,
			descriptors:   descriptors,
		})
		if complete {
			sliceKeys = append(sliceKeys, descriptorSliceKey{
				providerIndex: providerIndex,
				ptr:           &descriptors[0],
				length:        len(descriptors),
			})
			retained = append(retained, descriptors)
		} else {
			allImmutable = false
		}
		totalDynamic += len(descriptors)
	}

	var cacheKey indexCacheScopeKey
	canCache := !degraded && allImmutable
	if canCache {
		var overrideHash [sha256.Size]byte
		if anyAgentReadOnlyOverride && len(inputs.MCPReadOnlyTools) > 0 {
			overrideHash = hashMCPReadOnlyOverrides(inputs.MCPReadOnlyTools)
		}
		cacheKey = indexCacheScopeKey{
			profileID:    scope.ProfileID,
			workspaceID:  scope.WorkspaceID,
			overrideHash: overrideHash,
		}
		if cached := r.indexCache.lookup(cacheKey, sliceKeys); cached != nil {
			r.descriptorMetadata.rememberIndex(scope.WorkspaceID, cached)
			return cached, nil
		}
	}

	totalEstimated := len(r.nativeBase.entries) + totalDynamic
	arena := make([]registryEntry, 0, totalEstimated)
	index := &registryIndex{
		entries:  make([]*registryEntry, 0, totalEstimated),
		byID:     make(map[ToolID]*registryEntry, totalEstimated),
		degraded: degraded,
	}

	if r.nativeBase.allNativeFirst {
		for i := range r.nativeBase.entries {
			arena = append(arena, r.nativeBase.entries[i])
			entry := &arena[len(arena)-1]
			if len(entry.conflicts) > 0 {
				entry.conflicts = slices.Clone(entry.conflicts)
			}
			index.byID[entry.descriptor.ID] = entry
			index.entries = append(index.entries, entry)
		}
		for i := range providerSlices {
			r.appendProviderSlice(ctx, index, &arena, &providerSlices[i], inputs.MCPReadOnlyTools)
		}
	} else {
		dynByProvider := make(map[int][]int, len(providerSlices))
		for i := range providerSlices {
			pIdx := providerSlices[i].providerIndex
			dynByProvider[pIdx] = append(dynByProvider[pIdx], i)
		}
		for providerIndex, provider := range r.providers {
			if native, ok := provider.(*NativeProvider); ok {
				for _, id := range native.ids {
					index.addArena(&arena, native.tools[id].Descriptor, provider, providerIndex)
				}
				continue
			}
			for _, sliceIdx := range dynByProvider[providerIndex] {
				r.appendProviderSlice(ctx, index, &arena, &providerSlices[sliceIdx], inputs.MCPReadOnlyTools)
			}
		}
	}

	index.finalize(r)
	if canCache && !index.degraded {
		r.indexCache.store(cacheKey, sliceKeys, retained, index)
	}
	r.descriptorMetadata.rememberIndex(scope.WorkspaceID, index)
	return index, nil
}

func (r *RuntimeRegistry) appendProviderSlice(
	ctx context.Context,
	index *registryIndex,
	arena *[]registryEntry,
	slice *providerIndexSlice,
	readOnlyOverrides map[string]bool,
) {
	for i := range slice.descriptors {
		descriptor := slice.descriptors[i]
		if slice.needsValidation {
			if err := descriptor.Validate(); err != nil {
				logIsolatedListingFailure(ctx, "descriptor", descriptor.ID.String(),
					indexValidationError(descriptor.ID, err))
				index.degraded = true
				continue
			}
		}
		applyMCPReadAuthority(&descriptor, readOnlyOverrides)
		index.addArena(arena, descriptor, slice.provider, slice.providerIndex)
	}
}

func (r *RuntimeRegistry) buildFilteredIndex(
	ctx context.Context,
	scope Scope,
	inputs PolicyInputs,
	include func(Provider) bool,
) (*registryIndex, error) {
	estimated := 0
	for _, provider := range r.providers {
		if !include(provider) {
			continue
		}
		if native, ok := provider.(*NativeProvider); ok {
			estimated += len(native.ids)
		}
	}
	arena := make([]registryEntry, 0, estimated)
	index := &registryIndex{
		entries: make([]*registryEntry, 0, estimated),
		byID:    make(map[ToolID]*registryEntry, estimated),
	}
	for providerIndex, provider := range r.providers {
		if !include(provider) {
			continue
		}
		if native, ok := provider.(*NativeProvider); ok {
			for _, id := range native.ids {
				index.addArena(&arena, native.tools[id].Descriptor, provider, providerIndex)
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
		index.degraded = index.degraded || !complete
		for descriptorIndex := range descriptors {
			descriptor := descriptors[descriptorIndex]
			applyMCPReadAuthority(&descriptor, inputs.MCPReadOnlyTools)
			index.addArena(&arena, descriptor, provider, providerIndex)
		}
	}
	index.finalize(nil)
	return index, nil
}

func (i *registryIndex) finalize(r *RuntimeRegistry) {
	slices.SortFunc(i.entries, func(a *registryEntry, b *registryEntry) int {
		return strings.Compare(a.descriptor.ID.String(), b.descriptor.ID.String())
	})
	i.cachedIDs = make([]ToolID, len(i.entries))
	var mcpCounts map[string]int
	for idx, entry := range i.entries {
		i.cachedIDs[idx] = entry.descriptor.ID
		if source := entry.descriptor.Source; source.Kind == SourceMCP {
			if mcpCounts == nil {
				mcpCounts = make(map[string]int)
			}
			mcpCounts[source.RawServerName]++
		}
	}
	i.mcpToolCounts = mcpCounts
	if r != nil && !i.degraded {
		i.version = r.nextIndexVersion.Add(1)
	}
}

// addArena retains the first descriptor for each ID and records conflicts from subsequent providers.
func (i *registryIndex) addArena(
	arena *[]registryEntry,
	descriptor Descriptor,
	provider Provider,
	providerIndex int,
) {
	if existing, ok := i.byID[descriptor.ID]; ok {
		reason := conflictReason(&existing.descriptor, &descriptor)
		existing.conflicts = appendReason(existing.conflicts, reason)
		return
	}
	var entry *registryEntry
	if arena != nil && len(*arena) < cap(*arena) {
		*arena = append(*arena, registryEntry{
			descriptor:    descriptor,
			provider:      provider,
			providerIndex: providerIndex,
		})
		entry = &(*arena)[len(*arena)-1]
	} else {
		entry = &registryEntry{descriptor: descriptor, provider: provider, providerIndex: providerIndex}
	}
	i.byID[descriptor.ID] = entry
	i.entries = append(i.entries, entry)
}

func (r *RuntimeRegistry) toolsetView(toolset Toolset, universe []ToolID) ToolsetView {
	expanded, err := r.toolsets.expandNormalized(toolset.ID, universe)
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
	if i.cachedIDs != nil {
		return i.cachedIDs
	}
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
