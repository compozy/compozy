package core

import (
	"context"
	"maps"
	"reflect"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
)

// SessionCreateRegistry shares Auto decisions and their results across a daemon's HTTP and UDS handlers.
type SessionCreateRegistry struct {
	placements     placementBindings
	sessionCreates sessionCreateReplays
}

// A repeat must contact the original computer even if the first reply never arrived.
type placementBinding struct {
	request       contract.CreateSessionRequest
	input         computers.PlacementRequest
	decision      computers.PlacementDecision
	reservationID string
	expires       time.Time
	busy          chan struct{}
}

type placementBindings struct {
	mu      sync.Mutex
	entries map[sessionCreateKey]*placementBinding
}

func (b *placementBindings) claim(
	ctx context.Context,
	key sessionCreateKey,
	req contract.CreateSessionRequest,
	now func() time.Time,
) (*placementBinding, func(), error) {
	if key.id == "" {
		return &placementBinding{}, func() {}, nil
	}
	for {
		b.mu.Lock()
		maps.DeleteFunc(
			b.entries,
			func(_ sessionCreateKey, e *placementBinding) bool { return e.busy == nil && !now().Before(e.expires) },
		)
		entry := b.entries[key]
		if entry == nil {
			entry = &placementBinding{request: req}
			if b.entries == nil {
				b.entries = make(map[sessionCreateKey]*placementBinding)
			}
			b.entries[key] = entry
		} else if !reflect.DeepEqual(entry.request, req) {
			b.mu.Unlock()
			return nil, nil, errSessionCreateKeyReused
		}
		if busy := entry.busy; busy != nil {
			b.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-busy:
				continue
			}
		}
		entry.busy = make(chan struct{})
		b.mu.Unlock()
		return entry, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if entry.decision.Chosen.ComputerID == "" {
				delete(b.entries, key)
			}
			entry.expires = now().Add(sessionCreateReplayTTL)
			close(entry.busy)
			entry.busy = nil
		}, nil
	}
}
