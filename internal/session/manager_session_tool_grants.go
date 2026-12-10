package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

var ErrSessionToolGrantsUnavailable = errors.New("session tool grants are unavailable")

func (m *Manager) ListSessionToolGrants(
	ctx context.Context, sessionID string, activeOnly bool,
) ([]store.SessionToolGrant, error) {
	repo, ok := m.sessionCatalog.(store.SessionToolGrantStore)
	if !ok {
		return nil, ErrSessionToolGrantsUnavailable
	}
	return repo.ListSessionToolGrants(ctx, sessionID, activeOnly)
}

func (m *Manager) RevokeSessionToolGrant(
	ctx context.Context, sessionID, id string,
) (store.SessionToolGrantRevocation, error) {
	repo, ok := m.sessionCatalog.(store.SessionToolGrantStore)
	if !ok {
		return store.SessionToolGrantRevocation{}, ErrSessionToolGrantsUnavailable
	}
	result, err := repo.RevokeSessionToolGrant(ctx, sessionID, id)
	if err == nil {
		m.invalidateSessionToolGrants()
	}
	return result, err
}

func (m *Manager) invalidateSessionToolGrants() {
	if authority, ok := m.commandService.(promptToolGrantAuthority); ok {
		authority.InvalidateSessionToolGrants()
	}
}
