package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type componentClaimReader interface {
	HasOrphanedComponentBlocks(context.Context, string) (bool, error)
}

type componentRecorder interface {
	ComponentByDedupeKey(context.Context, string) (store.ComponentRecord, error)
	ClaimComponent(context.Context, store.ComponentRecord) (store.ComponentRecord, store.SessionEvent, error)
	FinalizeComponent(context.Context, store.ComponentRecord) (store.SessionEvent, error)
}

// WithComponentLifetimeID enables recovery of snapshots interrupted by a previous daemon.
func WithComponentLifetimeID(id string) Option {
	return func(m *Manager) {
		if id == "" {
			return
		}
		m.componentLifetimeID = id
		m.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			return sessiondb.OpenSessionDBWithComponentRecovery(ctx, owner, path, id)
		}
	}
}

func (m *Manager) ClaimComponent(
	ctx context.Context, sessionID string, record store.ComponentRecord,
) (claimed store.ComponentRecord, inserted bool, err error) {
	err = m.withComponentRecorder(ctx, sessionID, func(recorder componentRecorder) error {
		row, event, err := recorder.ClaimComponent(ctx, record)
		claimed, inserted = row, event.Sequence > 0
		if err == nil && inserted {
			m.publishSessionEventByID(ctx, sessionID, event)
		}
		return err
	})
	return claimed, inserted, err
}

func (m *Manager) ComponentByDedupeKey(
	ctx context.Context, sessionID, key string,
) (record store.ComponentRecord, err error) {
	err = m.withComponentRecorder(ctx, sessionID, func(recorder componentRecorder) error {
		var readErr error
		record, readErr = recorder.ComponentByDedupeKey(ctx, key)
		return readErr
	})
	return record, err
}

func (m *Manager) FinalizeComponent(ctx context.Context, sessionID string, record store.ComponentRecord) error {
	return m.withComponentRecorder(ctx, sessionID, func(recorder componentRecorder) error {
		event, err := recorder.FinalizeComponent(ctx, record)
		if err == nil {
			m.publishSessionEventByID(ctx, sessionID, event)
		}
		return err
	})
}

func (m *Manager) withComponentRecorder(
	ctx context.Context, sessionID string, write func(componentRecorder) error,
) error {
	for attempt := range 2 {
		recorder, cleanup, err := m.openMutationRecorder(ctx, sessionID)
		if err != nil {
			return err
		}
		components, ok := recorder.(componentRecorder)
		if !ok {
			return errors.Join(fmt.Errorf("session: recorder %T cannot store component blocks", recorder), cleanup())
		}
		err = write(components)
		result := errors.Join(err, cleanup())
		if attempt == 0 && errors.Is(err, store.ErrClosed) {
			continue
		}
		return result
	}
	return store.ErrClosed
}

func (m *Manager) ComponentBlock(ctx context.Context, sessionID, blockID string) (store.ComponentRecord, error) {
	reader, cleanup, err := m.openQueryRecorder(ctx, sessionID)
	if err != nil {
		return store.ComponentRecord{}, err
	}
	components, ok := reader.(interface {
		ComponentBlock(context.Context, string) (store.ComponentRecord, error)
	})
	if !ok {
		return store.ComponentRecord{}, errors.Join(
			errors.New("session: recorder cannot read component blocks"),
			cleanup(),
		)
	}
	record, err := components.ComponentBlock(ctx, blockID)
	return record, errors.Join(err, cleanup())
}
