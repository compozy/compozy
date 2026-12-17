package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

// Reconcile disk writes before a pending receipt can start a provider.
func (m *Manager) RecoverCheckpointRewinds(ctx context.Context) error {
	if m.checkpoints == nil {
		return nil
	}
	var failures []error
	if repo := m.checkpoints.recovery; repo != nil {
		rows, err := repo.PendingCheckoutRecoveries(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.Phase == checkoutRecoveryIncomplete {
				continue
			}
			if err := m.reconcileCheckout(ctx, row); err != nil {
				failures = append(failures, err)
			}
		}
	}
	err := m.visitCheckpointSessions(ctx, func(ctx context.Context, id string) error {
		_, err := m.reconcilePendingRewind(ctx, id)
		return err
	})
	return errors.Join(err, errors.Join(failures...))
}

func (m *Manager) visitCheckpointSessions(ctx context.Context, fn func(context.Context, string) error) error {
	dirs, err := os.ReadDir(m.homePaths.SessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures []error
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !dir.IsDir() {
			continue
		}
		id, err := normalizeStoredSessionID(dir.Name())
		if err != nil || id != dir.Name() {
			continue
		}
		if _, err := os.Stat(
			store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, id)),
		); errors.Is(
			err,
			os.ErrNotExist,
		) {
			continue
		}
		if err := m.visitCheckpointSession(ctx, id, fn); err != nil && !errors.Is(err, ErrSessionNotFound) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (m *Manager) visitCheckpointSession(ctx context.Context, id string, fn func(context.Context, string) error) error {
	ctx, release, err := m.guardMove(ctx, id, moveWrite)
	if err != nil {
		return err
	}
	defer release()
	ctx, unlock, err := m.lockConversationOperation(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	return fn(ctx, id)
}

// CheckpointGC removes only the pins that a committed prune released. A safety pin
// belongs to the global recovery journal and survives session removal.
func (m *Manager) CheckpointGC(ctx context.Context) error {
	if m.checkpoints == nil {
		return nil
	}
	cfg := m.checkpoints.settings.Load()
	before := m.now().UTC().Add(-cfg.Retention)
	err := m.visitCheckpointSessions(ctx, func(ctx context.Context, id string) (retErr error) {
		if active, ok := m.Get(id); ok && active.CurrentTurnID() != "" {
			return nil
		}
		refs, err := m.checkpointRefs(ctx, id)
		if err != nil || len(refs) == 0 {
			return err
		}
		recorder, closeStore, err := m.openMutationRecorder(ctx, id)
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, closeStore()) }()
		repo, ok := recorder.(store.CheckpointRepository)
		if !ok {
			return errTranscriptProjectionUnavailable
		}
		released, err := repo.PruneCheckpoints(ctx, before, cfg.MaxCheckpointsPerSession)
		if err != nil {
			return err
		}
		return m.releaseCheckpointRefs(ctx, id, released)
	})
	return errors.Join(err, m.checkpoints.shadow.Prune(ctx, cfg.Retention))
}

func (m *Manager) checkpointRefs(ctx context.Context, id string) (refs []store.SessionCheckpoint, retErr error) {
	if m.checkpoints == nil {
		return nil, nil
	}
	reader, cleanup, err := m.openQueryRecorder(ctx, id)
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSchemaBehind) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	repo, ok := reader.(store.CheckpointReader)
	if !ok {
		return nil, nil
	}
	return repo.CheckpointRefs(ctx)
}

func (m *Manager) releaseCheckpointRefs(ctx context.Context, id string, rows []store.SessionCheckpoint) error {
	pins := make(map[string][]string)
	for _, row := range rows {
		if row.CheckoutRoot == "" {
			continue
		}
		if row.BaselineRef == sessioncheckpoint.BaselineRef(id, row.MessageID) {
			pins[row.CheckoutRoot] = append(pins[row.CheckoutRoot], row.BaselineRef)
		}
		if row.AfterRef == sessioncheckpoint.AfterRef(id, row.MessageID) {
			pins[row.CheckoutRoot] = append(pins[row.CheckoutRoot], row.AfterRef)
		}
	}
	var failures []error
	for root, refs := range pins {
		if err := m.checkpoints.shadow.UnpinRefs(ctx, root, refs); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (m *Manager) forgetCheckpoints(ctx context.Context, id string, rows []store.SessionCheckpoint) {
	if len(rows) == 0 {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := m.releaseCheckpointRefs(cleanup, id, rows); err != nil {
		m.logger.WarnContext(ctx, "session.checkpoint.release_failed", "session_id", id)
	}
}

// A clear or delete removes the receipt that distinguishes a committed cut
// from an interrupted write. Keep its safety ref for operator inspection.
func (m *Manager) protectPendingCheckout(ctx context.Context, id string) error {
	if m.checkpoints == nil || m.checkpoints.recovery == nil {
		return nil
	}
	rows, err := m.checkpoints.recovery.PendingCheckoutRecoveries(ctx)
	if err != nil {
		return ErrRewindRecoveryIncomplete
	}
	for _, row := range rows {
		if row.SessionID == id && row.Phase != checkoutRecoveryIncomplete {
			if err := m.markRecoveryIncomplete(ctx, &row); err != nil {
				return err
			}
		}
	}
	return nil
}
