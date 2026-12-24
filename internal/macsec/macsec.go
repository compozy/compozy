// Package macsec calls the macOS Security framework inside the current process.
// All Keychain calls use one lock, and only ReadInteractive can open a macOS prompt.
package macsec

import (
	"context"
	"errors"
	"sync"
)

// Errors of a Backend and of System. Match them with errors.Is.
var (
	ErrUnsupported         = errors.New("macsec: this system has no supported macOS keychain")
	ErrNotFound            = errors.New("macsec: the keychain item does not exist")
	ErrExists              = errors.New("macsec: the keychain item already exists")
	ErrDenied              = errors.New("macsec: the operator did not allow the keychain access")
	ErrInteractionRequired = errors.New("macsec: macOS must ask the operator before this access")
	ErrLocked              = errors.New("macsec: the keychain is locked or not available")
	ErrBusy                = errors.New("macsec: a macOS prompt is open")
	ErrUntrusted           = errors.New("macsec: this process does not have the CompozyOS signature")
)

// Item identifies one generic password.
type Item struct {
	Service string
	Account string
}

// Keychain reads and changes generic passwords. The caller clears each returned secret.
type Keychain interface {
	// ReadSilent never opens a prompt. It returns ErrInteractionRequired if macOS must ask,
	// ErrLocked for a locked keychain, and ErrBusy while a prompt is open.
	ReadSilent(ctx context.Context, item Item) ([]byte, error)
	// ReadInteractive opens at most one prompt. A locked keychain returns ErrLocked with no prompt.
	// macOS cannot cancel a prompt: after ctx ends, the lock stays in use until the operator answers.
	ReadInteractive(ctx context.Context, item Item) ([]byte, error)
	// Create stores a new item that only this signed program can read silently. It never opens a prompt.
	// After an early return for ctx, the item can exist.
	Create(ctx context.Context, item Item, secret []byte) error
	// Delete removes an item. It never opens a prompt.
	Delete(ctx context.Context, item Item) error
}

// SelfVerifier checks the signature of the current process.
type SelfVerifier interface {
	// VerifySelf returns ErrUntrusted if the process does not satisfy the CompozyOS requirement.
	VerifySelf(ctx context.Context) error
}

// Backend is the operating system boundary. System calls its Keychain methods one at a time.
type Backend interface {
	SetInteraction(allowed bool) error
	Read(item Item) ([]byte, error)
	Create(item Item, secret []byte) error
	Delete(item Item) error
	VerifySelf() error
}

// System serializes a Backend and owns the interaction setting of the process.
type System struct {
	backend Backend
	token   chan struct{}

	mu     sync.Mutex
	prompt chan struct{} // closed while a prompt can be open

	verifyMu sync.Mutex
	verified bool
	trust    error
}

var (
	_ Keychain     = (*System)(nil)
	_ SelfVerifier = (*System)(nil)
)

// Default returns the only System of the process for the real Keychain.
var Default = sync.OnceValue(func() *System { return New(newBackend()) })

// New returns a System with its own lock. Production code uses Default.
func New(backend Backend) *System {
	return &System{backend: backend, token: make(chan struct{}, 1), prompt: make(chan struct{})}
}

// DisablePrompts turns the interaction off for the process. The daemon calls it at its start.
func (s *System) DisablePrompts(ctx context.Context) error {
	_, err := s.run(ctx, false, func() ([]byte, error) { return nil, nil })
	return err
}

func (s *System) ReadSilent(ctx context.Context, item Item) ([]byte, error) {
	return s.run(ctx, false, func() ([]byte, error) { return s.backend.Read(item) })
}

func (s *System) ReadInteractive(ctx context.Context, item Item) ([]byte, error) {
	return s.run(ctx, true, func() ([]byte, error) { return s.backend.Read(item) })
}

func (s *System) Create(ctx context.Context, item Item, secret []byte) error {
	owned := append([]byte(nil), secret...)
	_, err := s.run(ctx, false, func() ([]byte, error) {
		defer clear(owned)
		return nil, s.backend.Create(item, owned)
	})
	return err
}

func (s *System) Delete(ctx context.Context, item Item) error {
	_, err := s.run(ctx, false, func() ([]byte, error) { return nil, s.backend.Delete(item) })
	return err
}

// VerifySelf keeps a definite answer, because the signature of a running process cannot change.
func (s *System) VerifySelf(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.verifyMu.Lock()
	defer s.verifyMu.Unlock()
	if s.verified {
		return s.trust
	}
	err := s.backend.VerifySelf()
	if err == nil || errors.Is(err, ErrUntrusted) || errors.Is(err, ErrUnsupported) {
		s.verified, s.trust = true, err
	}
	return err
}

// run gives a done context an early return. The goroutine keeps the lock until macOS answers.
func (s *System) run(ctx context.Context, interactive bool, call func() ([]byte, error)) ([]byte, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	type result struct {
		secret []byte
		err    error
	}
	done := make(chan result)
	if interactive {
		s.openPrompt()
	}
	go func() {
		secret, err := s.execute(interactive, call)
		if interactive {
			s.closePrompt()
		}
		<-s.token
		select {
		case done <- result{secret, err}:
		case <-ctx.Done():
			clear(secret)
		}
	}()
	select {
	case r := <-done:
		return r.secret, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *System) execute(interactive bool, call func() ([]byte, error)) ([]byte, error) {
	if err := s.backend.SetInteraction(interactive); err != nil {
		return nil, err
	}
	secret, err := call()
	if interactive {
		err = errors.Join(err, s.backend.SetInteraction(false))
	}
	if err != nil {
		clear(secret)
		return nil, err
	}
	return secret, nil
}

func (s *System) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case s.token <- struct{}{}:
		return nil
	default:
	}
	select {
	case s.token <- struct{}{}:
		return nil
	case <-s.promptOpened():
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *System) promptOpened() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prompt
}

func (s *System) openPrompt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.prompt)
}

func (s *System) closePrompt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prompt = make(chan struct{})
}
