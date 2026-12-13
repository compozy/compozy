package swarm

import (
	"context"
	"fmt"
	"sync"
)

type swarmLocks struct {
	mu      sync.Mutex
	entries map[string]*swarmLock
}

type swarmLock struct {
	gate  chan struct{}
	users int
}

func (l *swarmLocks) reference(key string) (*swarmLock, func()) {
	l.mu.Lock()
	entry := l.entries[key]
	if entry == nil {
		if l.entries == nil {
			l.entries = make(map[string]*swarmLock)
		}
		entry = &swarmLock{gate: make(chan struct{}, 1)}
		l.entries[key] = entry
	}
	entry.users++
	l.mu.Unlock()
	return entry, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.entries, key)
		}
	}
}

func (l *swarmLocks) lock(ctx context.Context, key string) (func(), error) {
	entry, drop := l.reference(key)
	select {
	case entry.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-entry.gate
			drop()
			return nil, fmt.Errorf("acquire Swarm lock %q: %w", key, err)
		}
		return func() { <-entry.gate; drop() }, nil
	case <-ctx.Done():
		drop()
		return nil, fmt.Errorf("acquire Swarm lock %q: %w", key, ctx.Err())
	}
}

func (l *swarmLocks) tryLock(key string) (func(), bool) {
	entry, drop := l.reference(key)
	select {
	case entry.gate <- struct{}{}:
		return func() { <-entry.gate; drop() }, true
	default:
		drop()
		return nil, false
	}
}
