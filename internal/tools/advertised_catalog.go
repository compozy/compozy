package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
)

// AdvertisedCatalog records entitlement independently of transient backend health.
// NativeDigest fingerprints the callable native views of the same projection so a
// provider rebind notices a builtin tool entering or leaving the projection. It is
// internal: only the activation decision reads it, so it never reaches the wire.
type AdvertisedCatalog struct {
	Digest        string            `json:"digest"`
	Servers       map[string]int    `json:"servers"`
	ServerDigests map[string]string `json:"-"`
	NativeDigest  string            `json:"-"`
	// NativeTools holds the sorted identities behind NativeDigest. Copies share it, so it is read-only.
	NativeTools []string `json:"-"`
}

// SessionMCPCatalog holds the advertised revision and tool counts for each MCP server.
type SessionMCPCatalog struct {
	Advertised     AdvertisedCatalog
	ToolCounts     map[string]int
	CallableCounts map[string]int
}

// SessionMCPCatalog counts discovered and callable tools from one scoped registry read.
func (r *RuntimeRegistry) SessionMCPCatalog(ctx context.Context, scope Scope) (SessionMCPCatalog, error) {
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndex(ctx, scope)
	if err != nil {
		return SessionMCPCatalog{}, err
	}
	// The advertised projection reuses this index and evaluates entitlement and availability.
	views, err := r.AdvertisedSessionProjection(WithImmutableProjection(ctx), scope)
	if err != nil {
		return SessionMCPCatalog{}, err
	}
	toolCounts := make(map[string]int, len(index.mcpToolCounts))
	if index.mcpToolCounts != nil {
		maps.Copy(toolCounts, index.mcpToolCounts)
	} else {
		for _, entry := range index.entries {
			if source := entry.descriptor.Source; source.Kind == SourceMCP {
				toolCounts[source.RawServerName]++
			}
		}
	}
	if entry := lookupHostedCacheEntry(views); entry != nil {
		advertised, callableCounts := entry.advertisedMeta()
		callable := make(map[string]int, len(callableCounts))
		maps.Copy(callable, callableCounts)
		return SessionMCPCatalog{
			Advertised:     cloneAdvertisedCatalog(advertised),
			ToolCounts:     toolCounts,
			CallableCounts: callable,
		}, nil
	}
	catalog := SessionMCPCatalog{
		Advertised:     NewAdvertisedCatalog(views),
		ToolCounts:     toolCounts,
		CallableCounts: make(map[string]int),
	}
	for i := range views {
		view := &views[i]
		if source := view.Descriptor.Source; source.Kind == SourceMCP && view.Availability.Executable {
			catalog.CallableCounts[source.RawServerName]++
		}
	}
	return catalog, nil
}

// AdvertisedCatalogDigest hashes external source identity, tool names and input schemas only.
func AdvertisedCatalogDigest(views []ToolView) string {
	atoms := make([]string, 0, len(views))
	for i := range views {
		if d := &views[i].Descriptor; isExternalDescriptor(d) {
			atoms = append(atoms, advertisedToolIdentity(d))
		}
	}
	return digestAdvertisedTools(atoms)
}

func advertisedToolIdentity(d *Descriptor) string {
	var b strings.Builder
	b.Grow(
		len(d.Source.Kind) + len(d.Source.Owner) + len(d.Source.RawServerName) + len(d.Source.Scope) +
			len(d.Source.ProfileID) + len(d.Source.WorkspaceID) + len(d.Source.ResourceID) +
			len(d.ID) + len(d.InputSchemaDigest) + 8,
	)
	b.WriteString(string(d.Source.Kind))
	b.WriteByte(0)
	b.WriteString(d.Source.Owner)
	b.WriteByte(0)
	b.WriteString(d.Source.RawServerName)
	b.WriteByte(0)
	b.WriteString(d.Source.Scope)
	b.WriteByte(0)
	b.WriteString(d.Source.ProfileID)
	b.WriteByte(0)
	b.WriteString(d.Source.WorkspaceID)
	b.WriteByte(0)
	b.WriteString(d.Source.ResourceID)
	b.WriteByte(0)
	b.WriteString(string(d.ID))
	b.WriteByte(0)
	b.WriteString(d.InputSchemaDigest)
	return b.String()
}

// The position of the tool ID in the parts that advertisedToolIdentity joins.
const advertisedToolIDPart = 7

// NativeToolChanges names the native tools that make two NativeTools lists different.
func NativeToolChanges(before, after []string) (added, removed, changed []string) {
	byID := func(identities []string) map[string]string {
		tools := make(map[string]string, len(identities))
		for _, identity := range identities {
			if parts := strings.Split(identity, "\x00"); len(parts) > advertisedToolIDPart {
				tools[parts[advertisedToolIDPart]] = identity
			}
		}
		return tools
	}
	previous, current := byID(before), byID(after)
	for id, identity := range current {
		if old, found := previous[id]; !found {
			added = append(added, id)
		} else if old != identity {
			changed = append(changed, id)
		}
	}
	for id := range previous {
		if _, found := current[id]; !found {
			removed = append(removed, id)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	slices.Sort(changed)
	return added, removed, changed
}

func digestAdvertisedTools(atoms []string) string {
	slices.Sort(atoms)
	hasher := sha256.New()
	var buf [256]byte
	newline := []byte{'\n'}
	for i, atom := range atoms {
		if i > 0 {
			_, _ = hasher.Write(newline)
		}
		for atom != "" {
			n := copy(buf[:], atom)
			_, _ = hasher.Write(buf[:n])
			atom = atom[n:]
		}
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return hex.EncodeToString(sum[:])
}

// NewAdvertisedCatalog captures the digest and per-source tool counts of one advertised revision.
func NewAdvertisedCatalog(views []ToolView) AdvertisedCatalog {
	catalog := AdvertisedCatalog{
		Servers:       make(map[string]int),
		ServerDigests: make(map[string]string),
	}
	atoms := make([]string, 0, len(views))
	nativeAtoms := make([]string, 0, len(views))
	servers := make(map[string][]string)
	for i := range views {
		d := &views[i].Descriptor
		atom := advertisedToolIdentity(d)
		if !isExternalDescriptor(d) {
			nativeAtoms = append(nativeAtoms, atom)
			continue
		}
		name := d.Source.RawServerName
		if name == "" {
			name = d.Source.Owner
		}
		atoms = append(atoms, atom)
		servers[name] = append(servers[name], atom)
	}
	catalog.Digest = digestAdvertisedTools(atoms)
	catalog.NativeDigest = digestAdvertisedTools(nativeAtoms)
	catalog.NativeTools = nativeAtoms
	for name, entries := range servers {
		catalog.Servers[name] = len(entries)
		if len(entries) == len(atoms) {
			catalog.ServerDigests[name] = catalog.Digest
		} else {
			catalog.ServerDigests[name] = digestAdvertisedTools(entries)
		}
	}
	return catalog
}

// AdvertisedSessionProjection keeps policy and auth withdrawals, while ignoring health-only failures.
func (r *RuntimeRegistry) AdvertisedSessionProjection(ctx context.Context, scope Scope) ([]ToolView, error) {
	return r.advertisedProjection(ctx, scope, false)
}

// HostedSessionProjection reads callable native tools and entitled external tools from the same index.
func (r *RuntimeRegistry) HostedSessionProjection(ctx context.Context, scope Scope) ([]ToolView, error) {
	return r.advertisedProjection(ctx, scope, true)
}

func (r *RuntimeRegistry) advertisedProjection(
	ctx context.Context,
	scope Scope,
	includeNative bool,
) ([]ToolView, error) {
	ctx = r.ReadContext(ctx)
	index, err := r.buildIndex(ctx, scope)
	if err != nil {
		return nil, err
	}
	planKey, cacheable, err := r.hostedCachePlanKey(ctx, scope, index, includeNative)
	if err != nil {
		return nil, err
	}
	if cacheable {
		if plan := r.hostedCache.lookupPlan(planKey); plan != nil {
			return r.resolveHostedPlanViews(ctx, scope, plan), nil
		}
	}
	evaluator, err := r.evaluatorForIndex(ctx, scope, index)
	if err != nil {
		return nil, err
	}
	candidates, err := collectAdvertisedCandidates(ctx, scope, index, evaluator, includeNative)
	if err != nil {
		return nil, err
	}
	if cacheable {
		plan := r.hostedCache.storePlan(planKey, buildHostedPolicyPlan(candidates))
		return r.resolveHostedPlanViews(ctx, scope, plan), nil
	}
	return r.buildAdvertisedViewsUncached(ctx, scope, candidates), nil
}

func (r *RuntimeRegistry) hostedCachePlanKey(
	ctx context.Context,
	scope Scope,
	index *registryIndex,
	includeNative bool,
) (hostedPolicyKey, bool, error) {
	immutable, ok := ctx.Value(immutableProjectionKey{}).(bool)
	if !ok || !immutable || !r.usePolicyInput || index.degraded || index.version == 0 {
		return hostedPolicyKey{}, false, nil
	}
	inputs, err := r.policyInputsReadOnly(ctx, scope)
	if err != nil {
		return hostedPolicyKey{}, false, err
	}
	if inputs.CheckIn != nil {
		return hostedPolicyKey{}, false, nil
	}
	return hostedPolicyKey{
		indexVersion:         index.version,
		policyKey:            hashPolicyInputs(inputs),
		includeNative:        includeNative,
		noComputerForwarding: includeNative && computerForwardingDisabled(ctx),
	}, true, nil
}

func (r *RuntimeRegistry) resolveHostedPlanViews(
	ctx context.Context,
	scope Scope,
	plan *hostedPolicyPlan,
) []ToolView {
	availHash, values := plan.resolveAvailabilities(ctx, r, scope)
	if cached := plan.lookupVariant(availHash); cached != nil {
		return cached.views
	}
	views := plan.buildViews(ctx, values)
	entry := &hostedCacheEntry{views: views}
	plan.storeVariant(availHash, entry)
	registerHostedCacheEntry(entry)
	return views
}

func collectAdvertisedCandidates(
	ctx context.Context,
	scope Scope,
	index *registryIndex,
	evaluator PolicyEvaluator,
	includeNative bool,
) ([]sessionProjectionEntry, error) {
	candidates := make([]sessionProjectionEntry, 0, len(index.entries))
	for _, entry := range index.entries {
		if len(entry.conflicts) > 0 || (!includeNative && !isExternalDescriptor(&entry.descriptor)) {
			continue
		}
		decision, err := evaluateIndexedDescriptor(ctx, scope, evaluator, entry.descriptor)
		if err != nil {
			return nil, err
		}
		if decision.VisibleToSession && decision.Callable {
			candidates = append(candidates, sessionProjectionEntry{entry: entry, decision: decision})
		}
	}
	return candidates, nil
}

func (r *RuntimeRegistry) buildAdvertisedViewsUncached(
	ctx context.Context,
	scope Scope,
	candidates []sessionProjectionEntry,
) []ToolView {
	batched := r.projectionAvailabilities(ctx, scope, candidates)
	views := make([]ToolView, 0, len(candidates))
	for _, candidate := range candidates {
		entry := candidate.entry
		availability, found := batched[entry.descriptor.ID]
		if !found {
			availability = r.availabilityFor(ctx, scope, entry)
		}
		if !isExternalDescriptor(&entry.descriptor) {
			views = appendCallableProjectionView(ctx, views, entry, candidate.decision, availability)
			continue
		}
		if !advertisedEntitlement(availability) {
			continue
		}
		views = append(views, ToolView{
			Descriptor:   projectionDescriptor(ctx, entry.descriptor),
			Availability: availability, Decision: candidate.decision,
		})
	}
	return views
}

func advertisedEntitlement(a Availability) bool {
	if a.Conflicted || !a.Enabled {
		return false
	}
	if a.Executable {
		return true
	}
	if len(a.ReasonCodes) == 0 {
		return false
	}
	for _, reason := range a.ReasonCodes {
		switch reason {
		case ReasonBackendUnhealthy, ReasonBackendDead, ReasonBackendNotExecutable,
			ReasonExtensionInactive, ReasonRuntimeDescriptorMissing:
		default:
			return false
		}
	}
	return true
}
