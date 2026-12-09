package globaldb

import (
	"container/list"
	"sync"
)

const (
	executionResultCacheMaxEntries       = 512
	executionResultCacheMaxRedactedBytes = 32 << 20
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
	empty         bool
	corrupt       bool
	totalBytes    int64
	redactedBytes []byte
}

type executionResultCacheEntry struct {
	key   executionResultCacheKey
	value preparedExecutionResult
}

// executionResultCache memoizes one-time validation and structural claim-token redaction for
// immutable execution results so multi-page downloads slice in O(page size) per page.
type executionResultCache struct {
	mu            sync.Mutex
	maxEntries    int
	maxBytes      int64
	redactedBytes int64
	order         *list.List
	items         map[executionResultCacheKey]*list.Element
}

func newExecutionResultCache() *executionResultCache {
	return &executionResultCache{
		maxEntries: executionResultCacheMaxEntries,
		maxBytes:   executionResultCacheMaxRedactedBytes,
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
	entryBytes := int64(len(value.redactedBytes))
	if entryBytes > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, exists := c.items[key]; exists {
		if prev, ok := elem.Value.(*executionResultCacheEntry); ok {
			c.redactedBytes -= int64(len(prev.value.redactedBytes))
			prev.value = value
			c.redactedBytes += entryBytes
		}
		c.order.MoveToFront(elem)
		c.evictLocked()
		return
	}
	elem := c.order.PushFront(&executionResultCacheEntry{key: key, value: value})
	c.items[key] = elem
	c.redactedBytes += entryBytes
	c.evictLocked()
}

func (c *executionResultCache) evictLocked() {
	for c.order.Len() > c.maxEntries || c.redactedBytes > c.maxBytes {
		tail := c.order.Back()
		if tail == nil {
			break
		}
		c.order.Remove(tail)
		if entry, ok := tail.Value.(*executionResultCacheEntry); ok {
			delete(c.items, entry.key)
			c.redactedBytes -= int64(len(entry.value.redactedBytes))
		}
	}
}
