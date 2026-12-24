// Package macsectest provides a Keychain backend for tests. It never calls macOS.
package macsectest

import (
	"bytes"
	"sync"

	"github.com/compozy/compozy/internal/macsec"
)

// Answer is the choice of the operator in the macOS prompt.
type Answer int

const (
	Deny Answer = iota
	Allow
	AlwaysAllow
)

type entry struct {
	secret  []byte
	granted bool
}

// Backend is an in-memory Keychain that counts prompts. Pass it to macsec.New.
type Backend struct {
	mu          sync.Mutex
	items       map[macsec.Item]*entry
	answer      func(macsec.Item) Answer
	trust       error
	locked      bool
	interaction bool
	prompts     int
	reads       int
}

var _ macsec.Backend = (*Backend)(nil)

// New returns an unlocked Keychain of a trusted process. Its prompts answer Deny.
func New() *Backend {
	return &Backend{
		items:  make(map[macsec.Item]*entry),
		answer: func(macsec.Item) Answer { return Deny },
		// macOS starts each process with the interaction on.
		interaction: true,
	}
}

// AddForeign stores an item of a different program. Its first read needs a prompt.
func (b *Backend) AddForeign(item macsec.Item, secret []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items[item] = &entry{secret: bytes.Clone(secret)}
}

// Remove drops an item, as a reset of the Keychain does.
func (b *Backend) Remove(item macsec.Item) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.items, item)
}

// Revoke removes the permanent access to an item.
func (b *Backend) Revoke(item macsec.Item) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if found, ok := b.items[item]; ok {
		found.granted = false
	}
}

// SetAnswer sets the prompt answer. The function can block to keep the prompt open.
func (b *Backend) SetAnswer(answer func(macsec.Item) Answer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answer = answer
}

func (b *Backend) SetLocked(locked bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.locked = locked
}

// SetTrust sets the result of VerifySelf.
func (b *Backend) SetTrust(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trust = err
}

// Prompts returns the number of prompts that the operator saw.
func (b *Backend) Prompts() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.prompts
}

// Reads returns the number of read calls, refused reads included.
func (b *Backend) Reads() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reads
}

func (b *Backend) SetInteraction(allowed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.interaction = allowed
	return nil
}

func (b *Backend) Read(item macsec.Item) ([]byte, error) {
	b.mu.Lock()
	b.reads++
	found, ok := b.items[item]
	switch {
	case !ok:
		b.mu.Unlock()
		return nil, macsec.ErrNotFound
	case b.locked:
		b.mu.Unlock()
		return nil, macsec.ErrLocked
	case found.granted:
		defer b.mu.Unlock()
		return bytes.Clone(found.secret), nil
	case !b.interaction:
		b.mu.Unlock()
		return nil, macsec.ErrInteractionRequired
	}
	b.prompts++
	answer := b.answer
	b.mu.Unlock()

	choice := answer(item)
	b.mu.Lock()
	defer b.mu.Unlock()
	if choice == Deny {
		return nil, macsec.ErrDenied
	}
	found.granted = choice == AlwaysAllow
	return bytes.Clone(found.secret), nil
}

func (b *Backend) Create(item macsec.Item, secret []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.locked {
		return macsec.ErrLocked
	}
	if _, ok := b.items[item]; ok {
		return macsec.ErrExists
	}
	b.items[item] = &entry{secret: bytes.Clone(secret), granted: true}
	return nil
}

func (b *Backend) Delete(item macsec.Item) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.items[item]; !ok {
		return macsec.ErrNotFound
	}
	if b.locked {
		return macsec.ErrLocked
	}
	delete(b.items, item)
	return nil
}

func (b *Backend) VerifySelf() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.trust
}
