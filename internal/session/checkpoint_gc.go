package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

// Reconcile disk writes before a pending receipt can start a provider.
func (m *Manager) RecoverCheckpointRewinds(ctx context.Context) error {
	if m.checkpoints == nil {
		return nil
	}
	var failures []error
	if err := m.reconcileCheckoutWriters(ctx); err != nil {
		failures = append(failures, err)
	}
	if repo := m.checkpoints.recovery; repo != nil {
		if err := m.retryRecoveryPins(ctx); err != nil {
			failures = append(failures, err)
		}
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
	owners, endSweep := m.checkpoints.beginRefSweep()
	if owners == nil {
		return nil
	}
	defer endSweep()
	cfg := m.checkpoints.settings.Load()
	before := m.now().UTC().Add(-cfg.Retention)
	err := m.visitCheckpointSessions(ctx, func(ctx context.Context, id string) (retErr error) {
		if active, ok := m.Get(id); ok && active.CurrentTurnID() != "" {
			owners.KeepSession(id)
			return nil
		}
		var refs []store.SessionCheckpoint
		err := m.readCheckpoints(ctx, id, func(reader store.CheckpointReader) error {
			var readErr error
			refs, readErr = reader.CheckpointRefs(ctx)
			return readErr
		})
		if err != nil {
			owners.KeepSession(id)
			if errors.Is(err, store.ErrSchemaBehind) {
				return nil
			}
			return err
		}
		if len(refs) == 0 {
			return nil
		}
		for _, row := range refs {
			owners.Keep(row.CheckoutRoot, row.BaselineRef)
			owners.Keep(row.CheckoutRoot, row.AfterRef)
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
	// Include journal owners even after the source checkpoint or session is gone.
	if err == nil {
		err = m.keepRecoveryBaselines(ctx, owners)
	}
	if err == nil {
		err = m.checkpoints.shadow.ReconcileRefs(ctx, owners)
	}
	// Never prune Git objects after an incomplete owner or journal scan.
	if err == nil {
		err = m.checkpoints.shadow.Prune(ctx, cfg.Retention)
	}
	return errors.Join(err, m.reconcileCheckoutWriters(ctx), m.retryRecoveryPins(ctx))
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

// The safety ref already pins PreRestoreTreeOID. Compensation also reads the
// original baseline to verify each path before it restores the earlier contents.
func (m *Manager) keepRecoveryBaselines(ctx context.Context, owners *sessioncheckpoint.RefOwners) error {
	if m.checkpoints.recovery == nil {
		return nil
	}
	pending, err := m.checkpoints.recovery.PendingCheckoutRecoveries(ctx)
	if err != nil {
		return err
	}
	for _, row := range pending {
		owners.KeepRecoveryBaseline(row.CheckoutRoot, row.SessionID, row.BaselineTreeOID)
	}
	return nil
}

func (m *Manager) releaseCheckpointRefs(ctx context.Context, id string, rows []store.SessionCheckpoint) error {
	if len(rows) == 0 {
		return nil
	}
	// Read under the session operation lock. A restore may have started after GC began.
	var owners sessioncheckpoint.RefOwners
	if err := m.keepRecoveryBaselines(ctx, &owners); err != nil {
		return err
	}
	pins := make(map[string][]string)
	for _, row := range rows {
		if row.CheckoutRoot == "" {
			continue
		}
		if row.BaselineRef == sessioncheckpoint.BaselineRef(id, row.MessageID) &&
			!owners.NeedsBaseline(row.CheckoutRoot, id, row.BaselineTreeOID) {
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

func (m *Manager) releaseRecoveryPin(ctx context.Context, row *store.CheckoutRecovery) (bool, error) {
	if row.SafetyRef != sessioncheckpoint.RecoveryRef(row.SessionID, row.IdempotencyKey) {
		return false, ErrRewindRecoveryIncomplete
	}
	removed, err := m.checkpoints.shadow.UnpinRecoveryRef(ctx, row.CheckoutRoot, row.SafetyRef, row.PreRestoreTreeOID)
	if err != nil {
		return false, err
	}
	released := *row
	released.ReleasePending = false
	if err := m.persistRecovery(ctx, &released); err != nil {
		return removed, err
	}
	*row = released
	return removed, nil
}

func (m *Manager) retryRecoveryPins(ctx context.Context) error {
	repo := m.checkpoints.recovery
	if repo == nil {
		return nil
	}
	rows, err := repo.PendingCheckoutRefReleases(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, row := range rows {
		if err := m.retryRecoveryPin(ctx, row); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (m *Manager) retryRecoveryPin(ctx context.Context, previous store.CheckoutRecovery) error {
	// A rolled-back key can already be in use by a new attempt.
	admission, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	release, err := m.checkpoints.reservations.ReserveExclusive(admission, previous.CheckoutRoot)
	cancel()
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	row, found, err := m.checkpoints.recovery.CheckoutRecovery(ctx, previous.IdempotencyKey)
	if err != nil || !found || !row.ReleasePending || row.CheckoutRoot != previous.CheckoutRoot ||
		(row.Phase != checkoutRecoveryCommitted && row.Phase != checkoutRecoveryRolledBack) {
		return err
	}
	_, err = m.releaseRecoveryPin(ctx, &row)
	return err
}

// A pin can precede its database row. Protect the entire session from the
// start of capture until the writer and after-snapshot have both settled.
func (c *checkpointServices) trackCapture(id string) func() {
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	if c.capturing == nil {
		c.capturing = make(map[string]int)
	}
	c.capturing[id]++
	if c.sweep != nil {
		c.sweep.KeepSession(id)
	}
	return func() {
		c.captureMu.Lock()
		defer c.captureMu.Unlock()
		c.capturing[id]--
		if c.capturing[id] == 0 {
			delete(c.capturing, id)
		}
	}
}

func (c *checkpointServices) beginRefSweep() (*sessioncheckpoint.RefOwners, func()) {
	c.captureMu.Lock()
	defer c.captureMu.Unlock()
	if c.sweep != nil {
		return nil, nil
	}
	c.sweep = &sessioncheckpoint.RefOwners{}
	for id := range c.capturing {
		c.sweep.KeepSession(id)
	}
	return c.sweep, func() {
		c.captureMu.Lock()
		defer c.captureMu.Unlock()
		c.sweep = nil
	}
}
