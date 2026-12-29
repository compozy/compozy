package onepassword

import (
	"context"
	"sync"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/vault"
)

var _ credential.Connections = (*Manager)(nil)

type Client interface {
	credential.Source
	Pin() (credential.Source, func(), error)
	Close()
}

type OpenClient func(context.Context, credential.Secret) (Client, error)

type cachedClient struct {
	revision string
	client   Client
}

// Manager serializes a committed revision with the publication of its client.
// No SDK operation holds the lock or a database transaction.
type Manager struct {
	db      *globaldb.GlobalDB
	vault   *vault.Service
	open    OpenClient
	mu      sync.Mutex
	clients map[string]cachedClient
}

func NewManager(db *globaldb.GlobalDB, secrets *vault.Service, open OpenClient) *Manager {
	if open == nil {
		open = func(ctx context.Context, token credential.Secret) (Client, error) { return New(ctx, token) }
	}
	return &Manager{db: db, vault: secrets, open: open, clients: make(map[string]cachedClient)}
}

func (m *Manager) drop(profile string) {
	if old, ok := m.clients[profile]; ok {
		old.client.Close()
		delete(m.clients, profile)
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for profile := range m.clients {
		m.drop(profile)
	}
	m.clients = nil
}

func (m *Manager) Acquire(ctx context.Context, profile, revision string) (credential.Source, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if revision == "" {
		return nil, nil, credential.ErrSourceMissing
	}
	if m.mu.TryLock() {
		if m.clients == nil {
			m.mu.Unlock()
			return nil, nil, credential.ErrSourceUnavailable
		}
		if cached, ok := m.clients[profile]; ok && cached.revision == revision {
			defer m.mu.Unlock()
			return cached.client.Pin()
		}
		m.mu.Unlock()
	}
	// The Vault key provider and SDK initialization can block outside context-aware I/O.
	// Return the lease promptly on shutdown and release any late pin.
	type result struct {
		source  credential.Source
		release func()
		err     error
	}
	done := make(chan result)
	go func() {
		source, release, err := m.load(ctx, profile, revision)
		select {
		case done <- result{source, release, err}:
		case <-ctx.Done():
			if release != nil {
				release()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case r := <-done:
		return r.source, r.release, r.err
	}
}

func (m *Manager) load(ctx context.Context, profile, revision string) (credential.Source, func(), error) {
	row, _, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return nil, nil, credential.ErrSourceUnavailable
	}
	if row.SourceID != revision {
		return nil, nil, credential.ErrSourceChanged
	}
	token, err := m.vault.ResolveCredentialToken(ctx, profile)
	if err != nil {
		return nil, nil, credential.ErrSourceUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	client, err := m.open(ctx, credential.NewSecret(token))
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		client.Close()
		return nil, nil, err
	}
	row, _, err = m.db.CredentialSource(ctx, profile)
	if err != nil || m.clients == nil {
		client.Close()
		return nil, nil, credential.ErrSourceUnavailable
	}
	if row.SourceID != revision {
		client.Close()
		return nil, nil, credential.ErrSourceChanged
	}
	if cached, ok := m.clients[profile]; ok && cached.revision == revision {
		client.Close()
		return cached.client.Pin()
	}
	m.drop(profile)
	m.clients[profile] = cachedClient{revision, client}
	return client.Pin()
}

func (m *Manager) current(ctx context.Context, profile string) (credential.Source, func(), error) {
	row, _, err := m.db.CredentialSource(ctx, profile)
	if err != nil {
		return nil, nil, credential.ErrSourceUnavailable
	}
	return m.Acquire(ctx, profile, row.SourceID)
}

func (m *Manager) Items(ctx context.Context, profile string) ([]credential.Item, error) {
	source, release, err := m.current(ctx, profile)
	if err != nil {
		return nil, err
	}
	defer release()
	return source.Items(ctx)
}

func (m *Manager) Fields(ctx context.Context, profile string, ref credential.Ref) ([]credential.Field, error) {
	source, release, err := m.current(ctx, profile)
	if err != nil {
		return nil, err
	}
	defer release()
	catalog, ok := source.(interface {
		Fields(context.Context, credential.Ref) ([]credential.Field, error)
	})
	if !ok {
		return nil, credential.ErrSourceUnavailable
	}
	return catalog.Fields(ctx, ref)
}
