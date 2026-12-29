package tools

import (
	"crypto/sha256"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

const (
	indexCacheCapacity         = 16
	evaluatorCacheCapacity     = 64
	policyCacheCapacity        = 64
	weakSnapshotTableCapacity  = 256
	hostedCachePlanCapacity    = 32
	hostedCacheVariantsPerPlan = 8
	hostedWeakTableCapacity    = 256
)

type nativeBaseIndex struct {
	nativeOnly     bool
	allNativeFirst bool
	entries        []registryEntry
	staticIndex    *registryIndex
}

func buildNativeBaseIndex(providers []Provider) nativeBaseIndex {
	base := nativeBaseIndex{
		nativeOnly:     true,
		allNativeFirst: true,
	}
	seenNonNative := false
	totalNative := 0
	for _, provider := range providers {
		if native, ok := provider.(*NativeProvider); ok {
			totalNative += len(native.ids)
			if seenNonNative {
				base.allNativeFirst = false
			}
		} else {
			base.nativeOnly = false
			seenNonNative = true
		}
	}
	if totalNative == 0 && !base.nativeOnly {
		return base
	}
	entries := make([]registryEntry, 0, totalNative)
	byID := make(map[ToolID]int, totalNative)
	for providerIndex, provider := range providers {
		native, ok := provider.(*NativeProvider)
		if !ok {
			continue
		}
		for _, id := range native.ids {
			descriptor := native.tools[id].Descriptor
			if existingIdx, exists := byID[descriptor.ID]; exists {
				reason := conflictReason(&entries[existingIdx].descriptor, &descriptor)
				entries[existingIdx].conflicts = appendReason(entries[existingIdx].conflicts, reason)
				continue
			}
			byID[descriptor.ID] = len(entries)
			entries = append(entries, registryEntry{
				descriptor:    descriptor,
				provider:      provider,
				providerIndex: providerIndex,
			})
		}
	}
	slices.SortFunc(entries, func(a, b registryEntry) int {
		return strings.Compare(a.descriptor.ID.String(), b.descriptor.ID.String())
	})
	base.entries = entries
	if base.nativeOnly {
		idx := &registryIndex{
			version:   1,
			entries:   make([]*registryEntry, len(entries)),
			byID:      make(map[ToolID]*registryEntry, len(entries)),
			cachedIDs: make([]ToolID, len(entries)),
		}
		for i := range entries {
			entry := &entries[i]
			idx.entries[i] = entry
			idx.byID[entry.descriptor.ID] = entry
			idx.cachedIDs[i] = entry.descriptor.ID
		}
		base.staticIndex = idx
	}
	return base
}

type descriptorSliceKey struct {
	providerIndex int
	ptr           *Descriptor
	length        int
}

type indexCacheScopeKey struct {
	profileID    string
	workspaceID  string
	overrideHash [sha256.Size]byte
}

// cacheUse orders the entries of a bounded cache by their last read or store.
type cacheUse struct{ last atomic.Uint64 }

func (u *cacheUse) touch(clock *atomic.Uint64) { u.last.Store(clock.Add(1)) }

func (u *cacheUse) lastUse() uint64 { return u.last.Load() }

// evictOldest removes the least recently used entry. A cache that empties itself when it is full
// builds every entry again as soon as the live set is one entry larger than the limit.
func evictOldest[K comparable, V interface{ lastUse() uint64 }](entries map[K]V) {
	var oldest K
	last := uint64(math.MaxUint64)
	for key, entry := range entries {
		if used := entry.lastUse(); used < last {
			oldest, last = key, used
		}
	}
	delete(entries, oldest)
}

type indexCacheEntry struct {
	cacheUse
	slices   []descriptorSliceKey
	retained [][]Descriptor
	index    *registryIndex
}

type registryIndexCache struct {
	mu      sync.RWMutex
	clock   atomic.Uint64
	entries map[indexCacheScopeKey]*indexCacheEntry
}

func (c *registryIndexCache) lookup(key indexCacheScopeKey, slices []descriptorSliceKey) *registryIndex {
	c.mu.RLock()
	entry := c.entries[key]
	if entry == nil || !descriptorSliceKeysEqual(entry.slices, slices) {
		c.mu.RUnlock()
		return nil
	}
	entry.touch(&c.clock)
	idx := entry.index
	c.mu.RUnlock()
	return idx
}

func (c *registryIndexCache) store(
	key indexCacheScopeKey,
	sliceKeys []descriptorSliceKey,
	retained [][]Descriptor,
	index *registryIndex,
) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[indexCacheScopeKey]*indexCacheEntry, indexCacheCapacity)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= indexCacheCapacity {
		evictOldest(c.entries)
	}
	entry := &indexCacheEntry{
		slices:   slices.Clone(sliceKeys),
		retained: slices.Clone(retained),
		index:    index,
	}
	entry.touch(&c.clock)
	c.entries[key] = entry
}

func descriptorSliceKeysEqual(a, b []descriptorSliceKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type evaluatorCacheKey struct {
	indexVersion uint64
	policyKey    [sha256.Size]byte
}

type evaluatorCacheEntry struct {
	evaluator *EffectivePolicyEvaluator
	dropped   []string
}

type recentEntry[T any] struct {
	cacheUse
	value T
}

type registryEvaluatorCache struct {
	mu      sync.RWMutex
	clock   atomic.Uint64
	entries map[evaluatorCacheKey]*recentEntry[evaluatorCacheEntry]
}

func (c *registryEvaluatorCache) lookup(key evaluatorCacheKey) (evaluatorCacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[key]
	if entry == nil {
		return evaluatorCacheEntry{}, false
	}
	entry.touch(&c.clock)
	return entry.value, true
}

func (c *registryEvaluatorCache) store(key evaluatorCacheKey, entry evaluatorCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[evaluatorCacheKey]*recentEntry[evaluatorCacheEntry], evaluatorCacheCapacity)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= evaluatorCacheCapacity {
		evictOldest(c.entries)
	}
	recent := &recentEntry[evaluatorCacheEntry]{value: entry}
	recent.touch(&c.clock)
	c.entries[key] = recent
}

type policyCacheKey struct {
	indexVersion uint64
	policyKey    [sha256.Size]byte
}

type policyCacheEntry struct {
	snapshotID uint64
	views      []ToolView
}

type registryPolicyCache struct {
	mu      sync.RWMutex
	clock   atomic.Uint64
	entries map[policyCacheKey]*recentEntry[policyCacheEntry]
}

func (c *registryPolicyCache) lookup(key policyCacheKey) (policyCacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[key]
	if entry == nil {
		return policyCacheEntry{}, false
	}
	entry.touch(&c.clock)
	return entry.value, true
}

func (c *registryPolicyCache) store(key policyCacheKey, views []ToolView) uint64 {
	snapshotID := nextPolicySnapshotID.Add(1)
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[policyCacheKey]*recentEntry[policyCacheEntry], policyCacheCapacity)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= policyCacheCapacity {
		evictOldest(c.entries)
	}
	recent := &recentEntry[policyCacheEntry]{value: policyCacheEntry{snapshotID: snapshotID, views: views}}
	recent.touch(&c.clock)
	c.entries[key] = recent
	c.mu.Unlock()
	registerPolicySnapshot(views, snapshotID)
	return snapshotID
}

type weakToolViewKey struct {
	ptr    weak.Pointer[ToolView]
	length int
}

var (
	nextPolicySnapshotID atomic.Uint64
	policySnapshotsMu    sync.RWMutex
	policySnapshots      = make(map[weakToolViewKey]uint64, weakSnapshotTableCapacity)
)

func registerPolicySnapshot(views []ToolView, snapshotID uint64) {
	if len(views) == 0 || snapshotID == 0 {
		return
	}
	key := weakToolViewKey{ptr: weak.Make(&views[0]), length: len(views)}
	policySnapshotsMu.Lock()
	defer policySnapshotsMu.Unlock()
	if len(policySnapshots) >= weakSnapshotTableCapacity {
		for existing := range policySnapshots {
			if existing.ptr.Value() == nil {
				delete(policySnapshots, existing)
			}
		}
		if len(policySnapshots) >= weakSnapshotTableCapacity {
			clear(policySnapshots)
		}
	}
	policySnapshots[key] = snapshotID
}

// PolicyProjectionSnapshotID reports the immutable cache snapshot ID for views produced by
// RuntimeRegistry.PolicyProjection. Custom or uncached slices return (0, false).
func PolicyProjectionSnapshotID(views []ToolView) (uint64, bool) {
	if len(views) == 0 {
		return 0, false
	}
	key := weakToolViewKey{ptr: weak.Make(&views[0]), length: len(views)}
	policySnapshotsMu.RLock()
	id, ok := policySnapshots[key]
	policySnapshotsMu.RUnlock()
	return id, ok
}
