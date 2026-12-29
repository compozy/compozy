package tools

import (
	"context"
	"crypto/sha256"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

type hostedPolicyKey struct {
	indexVersion         uint64
	policyKey            [sha256.Size]byte
	includeNative        bool
	noComputerForwarding bool
}

type hostedNativeGroup struct {
	group    *NativeAvailabilityGroup
	sampleID ToolID
}

type hostedMCPGroup struct {
	source        SourceRef
	sample        Descriptor
	provider      *MCPProvider
	providerIndex int
}

type hostedAvailVariant struct {
	availHash [sha256.Size]byte
	entry     *hostedCacheEntry
}

type hostedPolicyPlan struct {
	cacheUse
	candidates       []sessionProjectionEntry
	usedMCPSources   []hostedMCPGroup
	usedNativeGroups []hostedNativeGroup
	// others keeps, in candidate order, entries whose provider reports availability per tool.
	others []sessionProjectionEntry

	mu       sync.RWMutex
	variants []hostedAvailVariant
}

type hostedCacheEntry struct {
	views []ToolView

	metaOnce       sync.Once
	catalog        AdvertisedCatalog
	callableCounts map[string]int

	digestOnce     sync.Once
	viewsDigest    string
	viewsDigestErr error
}

func (e *hostedCacheEntry) advertisedMeta() (AdvertisedCatalog, map[string]int) {
	e.metaOnce.Do(func() {
		e.catalog = NewAdvertisedCatalog(e.views)
		counts := make(map[string]int)
		for i := range e.views {
			view := &e.views[i]
			if source := view.Descriptor.Source; source.Kind == SourceMCP && view.Availability.Executable {
				counts[source.RawServerName]++
			}
		}
		e.callableCounts = counts
	})
	return e.catalog, e.callableCounts
}

func (e *hostedCacheEntry) digest() (string, error) {
	e.digestOnce.Do(func() {
		e.viewsDigest, e.viewsDigestErr = DigestToolViews(e.views)
	})
	return e.viewsDigest, e.viewsDigestErr
}

func (p *hostedPolicyPlan) lookupVariant(availHash [sha256.Size]byte) *hostedCacheEntry {
	p.mu.RLock()
	for i := range p.variants {
		if p.variants[i].availHash == availHash {
			entry := p.variants[i].entry
			p.mu.RUnlock()
			return entry
		}
	}
	p.mu.RUnlock()
	return nil
}

func (p *hostedPolicyPlan) storeVariant(availHash [sha256.Size]byte, entry *hostedCacheEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.variants {
		if p.variants[i].availHash == availHash {
			p.variants[i].entry = entry
			return
		}
	}
	if len(p.variants) >= hostedCacheVariantsPerPlan {
		p.variants = slices.Delete(p.variants, 0, 1)
	}
	p.variants = append(p.variants, hostedAvailVariant{availHash: availHash, entry: entry})
}

// hostedPlanAvailability holds one read's availability, aligned with the plan's provider lists.
type hostedPlanAvailability struct {
	native []Availability
	mcp    []Availability
	others []Availability
}

func (p *hostedPolicyPlan) resolveAvailabilities(
	ctx context.Context,
	r *RuntimeRegistry,
	scope Scope,
) ([sha256.Size]byte, hostedPlanAvailability) {
	others := p.resolveOtherAvailabilities(ctx, r, scope)
	cachedAvailability := readAvailabilityLookup(ctx, r, scope)
	build, recordBuild := ctx.Value(nativeProjectionBuildKey{}).(*nativeProjectionBuild)
	var nativeValues []Availability
	if len(p.usedNativeGroups) > 0 {
		nativeValues = make([]Availability, len(p.usedNativeGroups))
	}
	var mcpValues []Availability
	if len(p.usedMCPSources) > 0 {
		mcpValues = make([]Availability, len(p.usedMCPSources))
	}
	h := newStreamHasher()
	for i, item := range p.usedNativeGroups {
		var avail Availability
		if foundAvail, ok := cachedAvailability(item.sampleID); ok {
			avail = foundAvail
		} else {
			raw := item.group.Check(ctx, scope)
			if recordBuild {
				build.record(item.group, scope, raw)
			}
			avail = validateProjectionAvailability(raw)
		}
		nativeValues[i] = avail
		h.writeAvailability(avail)
	}
	for i := range p.usedMCPSources {
		src := &p.usedMCPSources[i]
		var avail Availability
		if foundAvail, ok := cachedAvailability(src.sample.ID); ok {
			avail = foundAvail
			mcpValues[i] = avail
			h.writeAvailability(avail)
			continue
		}
		if pinned, found := src.provider.pinnedProjectionInputs(ctx, scope); found {
			var known bool
			avail, known = pinned.availability[src.source]
			if !known {
				avail = Unavailable(ReasonBackendNotExecutable)
			}
		} else {
			handle := &mcpHandle{
				descriptor:  src.sample,
				exec:        src.provider.exec,
				auth:        src.provider.auth,
				scope:       scope,
				reliability: src.provider.reliability,
				provider:    src.provider,
			}
			avail = handle.Availability(ctx, scope)
		}
		avail = validateProjectionAvailability(avail)
		mcpValues[i] = avail
		h.writeAvailability(avail)
	}
	for i := range others {
		h.writeAvailability(others[i])
	}
	return h.sum(), hostedPlanAvailability{native: nativeValues, mcp: mcpValues, others: others}
}

// readAvailabilityLookup reads the request memo under its lock because sibling projections extend it.
func readAvailabilityLookup(
	ctx context.Context, r *RuntimeRegistry, scope Scope,
) func(ToolID) (Availability, bool) {
	cache, cached := ctx.Value(policyResolutionKey{}).(*policyResolutionCache)
	if !cached {
		return func(ToolID) (Availability, bool) { return Availability{}, false }
	}
	key := policyResolutionScope{registry: r, scope: scope}
	return func(id ToolID) (Availability, bool) {
		cache.availabilityMu.Lock()
		defer cache.availabilityMu.Unlock()
		availability, found := cache.availabilities[key][id]
		return availability, found
	}
}

func (p *hostedPolicyPlan) resolveOtherAvailabilities(
	ctx context.Context,
	r *RuntimeRegistry,
	scope Scope,
) []Availability {
	if len(p.others) == 0 {
		return nil
	}
	batched := r.projectionAvailabilities(ctx, scope, p.others)
	values := make([]Availability, len(p.others))
	for i := range p.others {
		entry := p.others[i].entry
		availability, found := batched[entry.descriptor.ID]
		if !found {
			availability = r.availabilityFor(ctx, scope, entry)
		}
		values[i] = availability
	}
	return values
}

func (p *hostedPolicyPlan) buildViews(
	ctx context.Context,
	values hostedPlanAvailability,
) []ToolView {
	var nativeByGroup map[*NativeAvailabilityGroup]Availability
	if len(p.usedNativeGroups) > 0 {
		nativeByGroup = make(map[*NativeAvailabilityGroup]Availability, len(p.usedNativeGroups))
		for i, item := range p.usedNativeGroups {
			nativeByGroup[item.group] = values.native[i]
		}
	}
	var mcpBySource map[string]Availability
	if len(p.usedMCPSources) > 0 {
		mcpBySource = make(map[string]Availability, len(p.usedMCPSources))
		for i := range p.usedMCPSources {
			mcpBySource[sourceKey(p.usedMCPSources[i].source)] = values.mcp[i]
		}
	}
	staticAvailable := validateProjectionAvailability(Available())
	views := make([]ToolView, 0, len(p.candidates))
	nextOther := 0
	for i := range p.candidates {
		candidate := &p.candidates[i]
		entry := candidate.entry
		switch provider := entry.provider.(type) {
		case *NativeProvider:
			availability := staticAvailable
			if tool := provider.tools[entry.descriptor.ID]; tool != nil && tool.Availability != nil {
				availability = nativeByGroup[tool.Availability]
			}
			views = appendCallableProjectionView(ctx, views, entry, candidate.decision, availability)
		case *MCPProvider:
			source := entry.descriptor.Source
			source.RawToolName = ""
			availability, ok := mcpBySource[sourceKey(source)]
			if !ok {
				availability = validateProjectionAvailability(Unavailable(ReasonBackendNotExecutable))
			}
			if !advertisedEntitlement(availability) {
				continue
			}
			views = append(views, ToolView{
				Descriptor:   projectionDescriptor(ctx, entry.descriptor),
				Availability: availability,
				Decision:     candidate.decision,
			})
		default:
			availability := values.others[nextOther]
			nextOther++
			if !isExternalDescriptor(&entry.descriptor) {
				views = appendCallableProjectionView(ctx, views, entry, candidate.decision, availability)
				continue
			}
			if !advertisedEntitlement(availability) {
				continue
			}
			views = append(views, ToolView{
				Descriptor:   projectionDescriptor(ctx, entry.descriptor),
				Availability: availability,
				Decision:     candidate.decision,
			})
		}
	}
	return views
}

type registryHostedCache struct {
	mu    sync.RWMutex
	clock atomic.Uint64
	plans map[hostedPolicyKey]*hostedPolicyPlan
}

func (c *registryHostedCache) lookupPlan(key hostedPolicyKey) *hostedPolicyPlan {
	c.mu.RLock()
	plan := c.plans[key]
	if plan != nil {
		plan.touch(&c.clock)
	}
	c.mu.RUnlock()
	return plan
}

func (c *registryHostedCache) storePlan(key hostedPolicyKey, plan *hostedPolicyPlan) *hostedPolicyPlan {
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.plans[key]; ok {
		return existing
	}
	if c.plans == nil {
		c.plans = make(map[hostedPolicyKey]*hostedPolicyPlan, hostedCachePlanCapacity)
	}
	if len(c.plans) >= hostedCachePlanCapacity {
		evictOldest(c.plans)
	}
	plan.touch(&c.clock)
	c.plans[key] = plan
	return plan
}

var (
	hostedEntriesMu sync.RWMutex
	hostedEntries   = make(map[weakToolViewKey]weak.Pointer[hostedCacheEntry], hostedWeakTableCapacity)
)

func registerHostedCacheEntry(entry *hostedCacheEntry) {
	if entry == nil || len(entry.views) == 0 {
		return
	}
	key := weakToolViewKey{ptr: weak.Make(&entry.views[0]), length: len(entry.views)}
	hostedEntriesMu.Lock()
	defer hostedEntriesMu.Unlock()
	if len(hostedEntries) >= hostedWeakTableCapacity {
		for existing, value := range hostedEntries {
			if existing.ptr.Value() == nil || value.Value() == nil {
				delete(hostedEntries, existing)
			}
		}
		if len(hostedEntries) >= hostedWeakTableCapacity {
			clear(hostedEntries)
		}
	}
	hostedEntries[key] = weak.Make(entry)
}

func lookupHostedCacheEntry(views []ToolView) *hostedCacheEntry {
	if len(views) == 0 {
		return nil
	}
	key := weakToolViewKey{ptr: weak.Make(&views[0]), length: len(views)}
	hostedEntriesMu.RLock()
	wp, ok := hostedEntries[key]
	hostedEntriesMu.RUnlock()
	if !ok {
		return nil
	}
	return wp.Value()
}

// CachedHostedProjectionMetadata returns cached AdvertisedCatalog and view digest for an immutable
// projection slice produced by RuntimeRegistry.HostedSessionProjection or AdvertisedSessionProjection.
func CachedHostedProjectionMetadata(views []ToolView) (AdvertisedCatalog, string, bool) {
	entry := lookupHostedCacheEntry(views)
	if entry == nil {
		return AdvertisedCatalog{}, "", false
	}
	catalog, _ := entry.advertisedMeta()
	digest, err := entry.digest()
	if err != nil {
		return AdvertisedCatalog{}, "", false
	}
	return cloneAdvertisedCatalog(catalog), digest, true
}

func cloneAdvertisedCatalog(src AdvertisedCatalog) AdvertisedCatalog {
	return AdvertisedCatalog{
		Digest:        src.Digest,
		Servers:       maps.Clone(src.Servers),
		ServerDigests: maps.Clone(src.ServerDigests),
		NativeDigest:  src.NativeDigest,
		NativeTools:   src.NativeTools,
	}
}

func buildHostedPolicyPlan(candidates []sessionProjectionEntry) *hostedPolicyPlan {
	plan := &hostedPolicyPlan{candidates: candidates}
	seenMCP := make(map[string]struct{})
	seenNative := make(map[*NativeAvailabilityGroup]struct{})
	for i := range candidates {
		entry := candidates[i].entry
		switch provider := entry.provider.(type) {
		case *NativeProvider:
			if tool := provider.tools[entry.descriptor.ID]; tool != nil && tool.Availability != nil {
				if _, ok := seenNative[tool.Availability]; !ok {
					seenNative[tool.Availability] = struct{}{}
					plan.usedNativeGroups = append(plan.usedNativeGroups, hostedNativeGroup{
						group:    tool.Availability,
						sampleID: entry.descriptor.ID,
					})
				}
			}
		case *MCPProvider:
			source := entry.descriptor.Source
			source.RawToolName = ""
			key := sourceKey(source)
			if _, ok := seenMCP[key]; !ok {
				seenMCP[key] = struct{}{}
				plan.usedMCPSources = append(plan.usedMCPSources, hostedMCPGroup{
					source:        source,
					sample:        entry.descriptor,
					provider:      provider,
					providerIndex: entry.providerIndex,
				})
			}
		default:
			plan.others = append(plan.others, candidates[i])
		}
	}
	slices.SortFunc(plan.usedMCPSources, func(a, b hostedMCPGroup) int {
		return strings.Compare(sourceKey(a.source), sourceKey(b.source))
	})
	return plan
}
