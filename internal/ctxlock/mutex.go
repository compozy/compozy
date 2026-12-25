// Package ctxlock provides a mutual exclusion lock whose wait ends with the context of the caller.
package ctxlock

import (
	"context"
	"sync"
)

// Mutex is a mutual exclusion lock with cancellable acquisition. The zero value is unlocked.
// A Mutex must not be copied after first use.
type Mutex struct {
	once  sync.Once
	token chan struct{}
}

func (m *Mutex) init() {
	m.once.Do(func() {
		m.token = make(chan struct{}, 1)
		m.token <- struct{}{}
	})
}

// Lock waits for the lock without a limit.
func (m *Mutex) Lock() {
	m.init()
	<-m.token
}

// TryLock takes the lock only when it is free.
func (m *Mutex) TryLock() bool {
	m.init()
	select {
	case <-m.token:
		return true
	default:
		return false
	}
}

// LockContext waits for the lock until ctx ends. A failed wait leaves the lock unchanged.
func (m *Mutex) LockContext(ctx context.Context) error {
	m.init()
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.token:
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	}
}

// Unlock releases the lock. It panics when the lock is not held.
func (m *Mutex) Unlock() {
	m.init()
	select {
	case m.token <- struct{}{}:
	default:
		panic("ctxlock: unlock of unlocked mutex")
	}
}
