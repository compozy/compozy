// Package historycache shares completed transcript entries across viewers.
package historycache

import (
	"container/list"
	"context"
	"errors"
	"sync"

	"github.com/compozy/compozy/internal/transcript"
)

const maxBytes = 64 << 20

var errInvalidated = errors.New("historycache: the transcript changed during the read")

type Key struct {
	SessionID       string
	Epoch           int64
	Generation      int64
	EntryID         string
	UpdatedSequence int64
	Details         transcript.DetailMode
}

// Cache has a 64 MiB budget. Its zero value is ready for use.
type Cache struct {
	mu       sync.Mutex
	entries  map[Key]*item
	lru      list.List
	bytes    int64
	revision uint64
}

type item struct {
	key     Key
	ready   chan struct{}
	element *list.Element
	entry   transcript.Entry
	err     error
	bytes   int64
}

// Read binds one page query to the history that the manager opened.
type Read struct {
	Cache     *Cache
	SessionID string
	Epoch     int64
	Revision  uint64
}

var _ transcript.HistoryReader = Read{}

func (r Read) ReadEntry(ctx context.Context, generation int64, id string, sequence int64, details transcript.DetailMode,
	load func(context.Context) (transcript.Entry, error),
) (transcript.Entry, error) {
	key := Key{
		SessionID:       r.SessionID,
		Epoch:           r.Epoch,
		Generation:      generation,
		EntryID:         id,
		UpdatedSequence: sequence,
		Details:         details,
	}
	return r.Cache.entry(ctx, key, load, &r.Revision)
}

func (c *Cache) Entry(
	ctx context.Context,
	key Key,
	load func(context.Context) (transcript.Entry, error),
) (transcript.Entry, error) {
	return c.entry(ctx, key, load, nil)
}

func (c *Cache) entry(
	ctx context.Context,
	key Key,
	load func(context.Context) (transcript.Entry, error),
	revision *uint64,
) (transcript.Entry, error) {
	if err := ctx.Err(); err != nil {
		return transcript.Entry{}, err
	}
	c.mu.Lock()
	if revision != nil && *revision != c.revision {
		c.mu.Unlock()
		return transcript.Entry{}, errInvalidated
	}
	it := c.entries[key]
	if it == nil {
		if c.entries == nil {
			c.entries = make(map[Key]*item)
		}
		it = &item{key: key, ready: make(chan struct{})}
		c.entries[key] = it
		c.mu.Unlock()
		if revision != nil {
			// The page owns the transaction. Finish the shared decode before the owner can close it.
			c.load(context.WithoutCancel(ctx), it, load)
		} else {
			go c.load(context.WithoutCancel(ctx), it, load)
		}
	} else {
		if it.element != nil {
			c.lru.MoveToFront(it.element)
		}
		c.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		return transcript.Entry{}, ctx.Err()
	case <-it.ready:
		if err := ctx.Err(); err != nil {
			return transcript.Entry{}, err
		}
		if it.err != nil {
			return transcript.Entry{}, it.err
		}
		return cloneEntry(it.entry), nil
	}
}

func (c *Cache) load(ctx context.Context, it *item, load func(context.Context) (transcript.Entry, error)) {
	entry, err := load(ctx)
	var size int64
	if err == nil {
		size = entryBytes(it.key, entry)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries[it.key] != it {
		return
	}
	it.entry, it.err = entry, err
	if err != nil || entry.PartsPatch != nil || !c.makeRoom(size) {
		delete(c.entries, it.key)
	} else {
		it.bytes = size
		it.element = c.lru.PushFront(it)
		c.bytes += size
	}
	close(it.ready)
}

func (c *Cache) makeRoom(size int64) bool {
	if size > maxBytes {
		return false
	}
	for c.bytes+size > maxBytes {
		last := c.lru.Back()
		if last == nil {
			return false
		}
		oldest, ok := last.Value.(*item)
		if !ok {
			return false
		}
		c.remove(oldest)
	}
	return true
}

func (c *Cache) remove(it *item) {
	delete(c.entries, it.key)
	if it.element == nil {
		it.err = errInvalidated
		close(it.ready)
		return
	}
	c.bytes -= it.bytes
	c.lru.Remove(it.element)
}

func (c *Cache) Forget(sessionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision++
	for key, it := range c.entries {
		if key.SessionID == sessionID {
			c.remove(it)
		}
	}
}

func (c *Cache) Revision() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revision
}

func (c *Cache) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}
