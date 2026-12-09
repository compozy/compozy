package globaldb

import (
	"container/list"
	"sync"
)

const (
	executionResultCacheMaxEntries = 512
	executionResultCacheMaxBytes   = 32 << 20
)

type executionResultCacheKey struct {
	executionID string
	sourceKind  string
	sourceRef   string
	rawBytes    int64
	status      string
	endedAt     string
}

type preparedExecutionResult struct {
	empty       bool
	corrupt     bool
	wasRedacted bool
	totalBytes  int64
	publicBytes []byte
}

type executionResultCacheEntry struct {
	key   executionResultCacheKey
	value preparedExecutionResult
}

// executionResultCache memoizes one-time validation, structural claim-token redaction, and
// sanitized public bytes for immutable execution results so multi-page downloads slice in
// O(page size) per page without re-materializing SQLite BLOBs.
type executionResultCache struct {
	mu          sync.Mutex
	maxEntries  int
	maxBytes    int64
	cachedBytes int64
	order       *list.List
	items       map[executionResultCacheKey]*list.Element
}

func newExecutionResultCache() *executionResultCache {
	return &executionResultCache{
		maxEntries: executionResultCacheMaxEntries,
		maxBytes:   executionResultCacheMaxBytes,
		order:      list.New(),
		items:      make(map[executionResultCacheKey]*list.Element),
	}
}

func (c *executionResultCache) get(key executionResultCacheKey) (preparedExecutionResult, bool) {
	if c == nil {
		return preparedExecutionResult{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.items[key]
	if !ok {
		return preparedExecutionResult{}, false
	}
	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(*executionResultCacheEntry)
	if !ok || entry == nil {
		return preparedExecutionResult{}, false
	}
	return entry.value, true
}

func (c *executionResultCache) put(key executionResultCacheKey, value preparedExecutionResult) {
	if c == nil {
		return
	}
	entryBytes := int64(len(value.publicBytes))
	if entryBytes > c.maxBytes {
		if value.wasRedacted {
			return
		}
		// Clean oversized payload: memoize validation metadata only and fall back to direct slicing.
		value.publicBytes = nil
		entryBytes = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, exists := c.items[key]; exists {
		if prev, ok := elem.Value.(*executionResultCacheEntry); ok {
			c.cachedBytes -= int64(len(prev.value.publicBytes))
			prev.value = value
			c.cachedBytes += entryBytes
		}
		c.order.MoveToFront(elem)
		c.evictLocked()
		return
	}
	elem := c.order.PushFront(&executionResultCacheEntry{key: key, value: value})
	c.items[key] = elem
	c.cachedBytes += entryBytes
	c.evictLocked()
}

func (c *executionResultCache) evictLocked() {
	for c.order.Len() > c.maxEntries || c.cachedBytes > c.maxBytes {
		tail := c.order.Back()
		if tail == nil {
			break
		}
		c.order.Remove(tail)
		if entry, ok := tail.Value.(*executionResultCacheEntry); ok {
			delete(c.items, entry.key)
			c.cachedBytes -= int64(len(entry.value.publicBytes))
		}
	}
}
