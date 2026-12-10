package session

import (
	"context"
	"errors"
)

var errAdmittedSpawnsPending = errors.New("session: admitted spawn or worker recovery is pending")

func (m *Manager) lockSpawnAdmission(ctx context.Context) (func(), error) {
	owners, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners)
	if ok && len(owners) > 0 {
		return nil, ErrPromptInProgress
	}
	if err := m.spawnMu.LockContext(ctx); err != nil {
		return nil, err
	}
	return m.spawnMu.Unlock, nil
}

func (m *Manager) checkAdmittedSpawns(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !m.spawnMu.TryLock() {
		return errAdmittedSpawnsPending
	}
	m.spawnMu.Unlock()
	return ctx.Err()
}

func (m *Manager) waitForAdmittedSpawnsContext(ctx context.Context) error {
	unlock, err := m.lockSpawnAdmission(ctx)
	if err != nil {
		return err
	}
	unlock()
	return ctx.Err()
}
