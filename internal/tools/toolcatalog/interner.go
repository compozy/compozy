// Package toolcatalog shares immutable tool listings between sessions.
package toolcatalog

import (
	"errors"
	"runtime"
	"sync"
	"weak"
)

// Interner keeps a value alive only while a caller holds it.
type Interner[K comparable, V any] struct {
	mu      sync.Mutex
	entries map[K]weak.Pointer[V]
}

type registration[K comparable, V any] struct {
	key K
	ptr weak.Pointer[V]
}

func (i *Interner[K, V]) drop(dead registration[K, V]) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.entries[dead.key] == dead.ptr {
		delete(i.entries, dead.key)
	}
}

// Intern calls build once for a live key. The builder must not call this interner.
func (i *Interner[K, V]) Intern(key K, build func() (*V, error)) (*V, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if value := i.entries[key].Value(); value != nil {
		return value, nil
	}
	value, err := build()
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, errors.New("tool catalog: builder returned no value")
	}
	if i.entries == nil {
		i.entries = make(map[K]weak.Pointer[V])
	}
	ptr := weak.Make(value)
	i.entries[key] = ptr
	runtime.AddCleanup(value, i.drop, registration[K, V]{key, ptr})
	return value, nil
}
