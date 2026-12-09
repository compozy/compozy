package globaldb

import (
	"container/list"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

const (
	executionResultCacheMaxEntries = 512
	executionResultCacheMaxBytes   = 32 << 20
	executionResultCacheMaxSpills  = 16
)

type executionResultCacheKey struct {
	executionID string
	sourceKind  string
	sourceRef   string
	rawBytes    int64
	status      string
	endedAt     string
}

// executionResultSpill backs one oversized validated/redacted public execution result
// in a private 0600 temp file so subsequent pages serve in O(page size) via ReadAt
// without retaining >32 MiB in memory or re-reading/re-redacting SQLite BLOBs.
type executionResultSpill struct {
	file *os.File
	path string
	size int64
	refs atomic.Int64
}

func newExecutionResultSpill(data []byte) (*executionResultSpill, error) {
	file, err := os.CreateTemp("", "compozy-exec-result-*.bin")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	if err := file.Chmod(0o600); err != nil {
		// #nosec G703 -- path was created by os.CreateTemp immediately above.
		return nil, errors.Join(err, file.Close(), os.Remove(path))
	}
	if _, err := file.Write(data); err != nil {
		// #nosec G703 -- path was created by os.CreateTemp immediately above.
		return nil, errors.Join(err, file.Close(), os.Remove(path))
	}
	spill := &executionResultSpill{
		file: file,
		path: path,
		size: int64(len(data)),
	}
	spill.refs.Store(1)
	return spill, nil
}

var _ io.ReaderAt = (*executionResultSpill)(nil)

func (s *executionResultSpill) ReadAt(p []byte, off int64) (int, error) {
	return s.file.ReadAt(p, off)
}

func (s *executionResultSpill) retain() {
	if s != nil {
		s.refs.Add(1)
	}
}

func (s *executionResultSpill) release() error {
	if s == nil {
		return nil
	}
	if s.refs.Add(-1) != 0 {
		return nil
	}
	closeErr := s.file.Close()
	// #nosec G703 -- path was created by os.CreateTemp inside newExecutionResultSpill.
	removeErr := os.Remove(s.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}

type preparedExecutionResult struct {
	empty       bool
	corrupt     bool
	wasRedacted bool
	totalBytes  int64
	publicBytes []byte
	spill       *executionResultSpill
}

type executionResultCacheEntry struct {
	key   executionResultCacheKey
	value preparedExecutionResult
}

// executionResultCache memoizes one-time validation, structural claim-token redaction, and
// sanitized public bytes (in memory up to 32 MiB, or spilled once to a private 0600 temp file
// above 32 MiB) so multi-page downloads slice in O(page size) per page without re-materializing
// SQLite BLOBs.
type executionResultCache struct {
	mu          sync.Mutex
	closed      bool
	maxEntries  int
	maxBytes    int64
	maxSpills   int
	cachedBytes int64
	spillCount  int
	order       *list.List
	items       map[executionResultCacheKey]*list.Element
}

func newExecutionResultCache() *executionResultCache {
	return &executionResultCache{
		maxEntries: executionResultCacheMaxEntries,
		maxBytes:   executionResultCacheMaxBytes,
		maxSpills:  executionResultCacheMaxSpills,
		order:      list.New(),
		items:      make(map[executionResultCacheKey]*list.Element),
	}
}

func (c *executionResultCache) get(key executionResultCacheKey) (preparedExecutionResult, func() error, bool) {
	if c == nil {
		return preparedExecutionResult{}, nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return preparedExecutionResult{}, nil, false
	}
	elem, ok := c.items[key]
	if !ok {
		return preparedExecutionResult{}, nil, false
	}
	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(*executionResultCacheEntry)
	if !ok || entry == nil {
		return preparedExecutionResult{}, nil, false
	}
	val := entry.value
	if val.spill != nil {
		val.spill.retain()
		return val, val.spill.release, true
	}
	return val, nil, true
}

func (c *executionResultCache) put(key executionResultCacheKey, value preparedExecutionResult) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return value.spill.release()
	}
	maxBytes := c.maxBytes
	c.mu.Unlock()

	entryBytes := int64(len(value.publicBytes))
	if entryBytes > maxBytes {
		spill, err := newExecutionResultSpill(value.publicBytes)
		if err != nil {
			if value.wasRedacted {
				return err
			}
			// Clean oversized payload when temp spill is unavailable: memoize metadata only.
			value.publicBytes = nil
			entryBytes = 0
		} else {
			value.spill = spill
			value.publicBytes = nil
			entryBytes = 0
		}
	}

	var toRelease []*executionResultSpill
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return value.spill.release()
	}
	if elem, exists := c.items[key]; exists {
		if prev, ok := elem.Value.(*executionResultCacheEntry); ok {
			c.cachedBytes -= int64(len(prev.value.publicBytes))
			if prev.value.spill != nil {
				c.spillCount--
				toRelease = append(toRelease, prev.value.spill)
			}
			prev.value = value
			c.cachedBytes += entryBytes
			if value.spill != nil {
				c.spillCount++
			}
		}
		c.order.MoveToFront(elem)
		toRelease = append(toRelease, c.evictLocked()...)
		c.mu.Unlock()
		return releaseSpills(toRelease)
	}
	elem := c.order.PushFront(&executionResultCacheEntry{key: key, value: value})
	c.items[key] = elem
	c.cachedBytes += entryBytes
	if value.spill != nil {
		c.spillCount++
	}
	toRelease = append(toRelease, c.evictLocked()...)
	c.mu.Unlock()
	return releaseSpills(toRelease)
}

func (c *executionResultCache) evictLocked() []*executionResultSpill {
	var toRelease []*executionResultSpill
	for c.order.Len() > c.maxEntries || c.cachedBytes > c.maxBytes || c.spillCount > c.maxSpills {
		tail := c.order.Back()
		if tail == nil {
			break
		}
		c.order.Remove(tail)
		if entry, ok := tail.Value.(*executionResultCacheEntry); ok {
			delete(c.items, entry.key)
			c.cachedBytes -= int64(len(entry.value.publicBytes))
			if entry.value.spill != nil {
				c.spillCount--
				toRelease = append(toRelease, entry.value.spill)
			}
		}
	}
	return toRelease
}

func (c *executionResultCache) close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	var toRelease []*executionResultSpill
	for elem := c.order.Front(); elem != nil; elem = elem.Next() {
		if entry, ok := elem.Value.(*executionResultCacheEntry); ok && entry.value.spill != nil {
			toRelease = append(toRelease, entry.value.spill)
		}
	}
	c.order.Init()
	clear(c.items)
	c.cachedBytes = 0
	c.spillCount = 0
	c.mu.Unlock()
	return releaseSpills(toRelease)
}

func releaseSpills(spills []*executionResultSpill) error {
	var errs []error
	for _, spill := range spills {
		if err := spill.release(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
