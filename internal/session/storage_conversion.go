package session

import (
	"context"

	"github.com/compozy/compozy/internal/store/sessiondb"
)

// StoredContentConversion prepares the storage conversion of a stopped session. It returns
// sessiondb.ErrSessionDBInUse for a session that has a live recorder.
func (m *Manager) StoredContentConversion(ctx context.Context, id string) (*sessiondb.ContentConversion, error) {
	if _, live := m.Get(id); live {
		return nil, sessiondb.ErrSessionDBInUse
	}
	target, err := m.resolveRecorderOpenTarget(ctx, id, false)
	if err != nil {
		return nil, err
	}
	if target.stored == nil {
		return nil, sessiondb.ErrSessionDBInUse
	}
	return sessiondb.NewContentConversion(target.stored.owner, target.stored.dbPath)
}
