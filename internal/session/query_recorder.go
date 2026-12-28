package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

type recorderOpenTarget struct {
	active EventRecorder
	stored *storedRecorderTarget
}

type storedRecorderTarget struct {
	owner  store.SessionDBOwner
	dbPath string
}

func (m *Manager) openQueryRecorder(ctx context.Context, id string) (EventReadCloser, func() error, error) {
	reader, closeReader, err := m.openQueryRecorderOnce(ctx, id)
	if !errors.Is(err, store.ErrSchemaBehind) || ctx.Err() != nil {
		return reader, closeReader, err
	}
	if err := m.UpgradeSessionDatabase(ctx, id); err != nil {
		return nil, nil, err
	}
	// Resolve the target again. The session could have become live during the upgrade.
	return m.openQueryRecorderOnce(ctx, id)
}

func (m *Manager) openQueryRecorderOnce(ctx context.Context, id string) (EventReadCloser, func() error, error) {
	return m.openQueryRecorderWith(ctx, id, m.openQueryStore)
}

func (m *Manager) openQueryRecorderWith(
	ctx context.Context, id string, open QueryStoreOpener,
) (EventReadCloser, func() error, error) {
	if open == nil {
		return nil, nil, errors.New("session: query recorder opener is required")
	}
	for attempt := range 2 {
		target, err := m.resolveRecorderOpenTarget(ctx, id, true)
		if err != nil {
			return nil, nil, err
		}
		if target.active != nil {
			return target.active, func() error { return nil }, nil
		}
		if target.stored == nil {
			return nil, nil, errors.New("session: resolved query recorder target is empty")
		}
		reader, err := open(ctx, target.stored.owner, target.stored.dbPath)
		if err == nil {
			return reader, m.eventStoreCleanup(reader), nil
		}
		if attempt == 0 && errors.Is(err, sessiondb.ErrReadOnlyPoolQuiescing) {
			if waitErr := m.waitForConversationFinalization(ctx, target.stored.owner.SessionID); waitErr != nil {
				return nil, nil, waitErr
			}
			continue
		}
		return nil, nil, normalizeRecorderOpenError(target.stored.owner.SessionID, err)
	}
	return nil, nil, errors.New("session: query recorder retry exhausted")
}

// openStoredQuery preserves the owner's original lookup for derive snapshots and usage windows.
func (m *Manager) openStoredQuery(
	ctx context.Context,
	owner store.SessionDBOwner,
	path string,
) (EventReadCloser, error) {
	reader, err := m.openQueryStore(ctx, owner, path)
	if !errors.Is(err, store.ErrSchemaBehind) || ctx.Err() != nil {
		return reader, err
	}
	if err := m.UpgradeSessionDatabase(ctx, owner.SessionID); err != nil {
		return nil, err
	}
	return m.openQueryStore(ctx, owner, path)
}

// BorrowEventWindowReader lends the handle that already serves a session: the recorder of a live
// session, or the pooled reader of a stored one. It returns false when it has no handle to lend, so
// the caller opens its own. The reader is valid until release.
func (m *Manager) BorrowEventWindowReader(
	ctx context.Context, owner store.SessionDBOwner,
) (reader store.EventWindowReader, release func() error, ok bool) {
	if active, live := m.Get(owner.SessionID); live {
		active.mu.RLock()
		recorder, workspaceID := active.recorder, active.WorkspaceID
		active.mu.RUnlock()
		reader, ok = recorder.(store.EventWindowReader)
		return reader, func() error { return nil }, ok && workspaceID == owner.WorkspaceID
	}
	if m.openQueryStore == nil {
		return nil, nil, false
	}
	path := store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, owner.SessionID))
	stored, err := m.openStoredQuery(ctx, owner, path)
	if err != nil {
		m.logger.DebugContext(
			ctx,
			"session: no pooled event window reader",
			"session_id",
			owner.SessionID,
			"error",
			err,
		)
		return nil, nil, false
	}
	release = m.eventStoreCleanup(stored)
	if reader, ok = stored.(store.EventWindowReader); ok {
		return reader, release, true
	}
	if closeErr := release(); closeErr != nil {
		m.logger.WarnContext(ctx, "session: close event store", "session_id", owner.SessionID, "error", closeErr)
	}
	return nil, nil, false
}

// UpgradeSessionDatabase serializes first access and background maintenance per session.
// Increase daemon.bootSessionCheckVersion when the checks here change.
// Older schemas, stale rewind baselines, and projection repairs
// that outlast the reader's open bound open a writer. Unknown, ahead, corrupt, or foreign
// databases retain their refusal unchanged.
func (m *Manager) UpgradeSessionDatabase(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if ctx == nil {
		return errors.New("session: upgrade context is required")
	}
	return m.databaseUpgrades.run(ctx, id, m.upgradeSessionDatabase)
}

type sessionDatabaseUpgrades struct {
	active sync.Map // session ID to *sessionDatabaseUpgrade
}

type sessionDatabaseUpgrade struct {
	done     chan struct{}
	err      error
	canceled bool
}

// Keep the owner's lifetime tied to its caller. A waiter can leave independently.
// If the owner loses its context, the next live caller checks the database again.
func (g *sessionDatabaseUpgrades) run(
	ctx context.Context, id string, upgrade func(context.Context, string) error,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidate := &sessionDatabaseUpgrade{done: make(chan struct{})}
		value, joined := g.active.LoadOrStore(id, candidate)
		if !joined {
			return g.runOwner(ctx, id, candidate, upgrade)
		}
		owner, ok := value.(*sessionDatabaseUpgrade)
		if !ok {
			return errors.New("session: invalid database upgrade owner")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-owner.done:
			if !owner.canceled {
				return owner.err
			}
		}
	}
}

func (g *sessionDatabaseUpgrades) runOwner(
	ctx context.Context, id string, candidate *sessionDatabaseUpgrade, upgrade func(context.Context, string) error,
) error {
	defer close(candidate.done)
	defer g.active.Delete(id)
	candidate.err = upgrade(ctx, id)
	candidate.canceled = candidate.err != nil && ctx.Err() != nil
	return candidate.err
}

func (m *Manager) upgradeSessionDatabase(ctx context.Context, id string) error {
	// Recheck under the flight. A concurrent reader can already have finished the migration.
	reader, cleanup, err := m.openQueryRecorderOnce(ctx, id)
	if err == nil {
		stateReader, ok := reader.(store.ConversationRewindReader)
		stale := false
		var readErr error
		if ok {
			state, found, stateErr := stateReader.ConversationRewindState(ctx)
			readErr = stateErr
			stale = found && state.BaselineStale
		}
		var orphaned bool
		if componentReader, ok := reader.(componentClaimReader); ok && m.componentLifetimeID != "" && readErr == nil {
			orphaned, readErr = componentReader.HasOrphanedComponentBlocks(ctx, m.componentLifetimeID)
		}
		if closeErr := cleanup(); readErr != nil || closeErr != nil {
			return errors.Join(readErr, closeErr)
		}
		if !stale && !orphaned {
			return nil
		}
	}
	if errors.Is(err, ErrSessionNotFound) {
		meta, metaErr := m.readMetaWithContext(ctx, id)
		if metaErr == nil &&
			meta.RuntimeStatus == store.SessionRuntimeUnbound &&
			meta.RuntimeTransition == store.SessionRuntimeTransitionNone &&
			meta.ACPSessionID == nil {
			dbPath := store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, meta.ID))
			if _, statErr := os.Stat(dbPath); errors.Is(statErr, os.ErrNotExist) {
				// Accepted sessions have metadata before their first runtime binds an event database.
				return nil
			}
		}
	}
	if !writerCanUpgrade(ctx, err) {
		return err
	}
	recorder, cleanup, err := m.openMutationRecorder(ctx, id)
	if err != nil {
		return err
	}
	_, _, refreshErr := refreshStaleConversationRewindBaseline(ctx, recorder)
	return errors.Join(refreshErr, cleanup())
}

func (m *Manager) openMutationRecorder(ctx context.Context, id string) (EventRecorder, func() error, error) {
	target, err := m.resolveRecorderOpenTarget(ctx, id, false)
	if err != nil {
		return nil, nil, err
	}
	return m.openResolvedMutationRecorder(ctx, target)
}

func (m *Manager) openResolvedMutationRecorder(
	ctx context.Context, target recorderOpenTarget,
) (EventRecorder, func() error, error) {
	if target.active != nil {
		return target.active, func() error { return nil }, nil
	}
	if m.openStore == nil {
		return nil, nil, errors.New("session: mutable recorder opener is required")
	}
	if target.stored == nil {
		return nil, nil, errors.New("session: resolved mutable recorder target is empty")
	}
	recorder, err := m.openStore(ctx, target.stored.owner, target.stored.dbPath)
	if err != nil {
		return nil, nil, normalizeRecorderOpenError(target.stored.owner.SessionID, err)
	}
	return recorder, m.eventStoreCleanup(recorder), nil
}

func (m *Manager) resolveRecorderOpenTarget(
	ctx context.Context,
	id string,
	allowReadOnlyFallback bool,
) (recorderOpenTarget, error) {
	if ctx == nil {
		return recorderOpenTarget{}, errors.New("session: query context is required")
	}

	target := strings.TrimSpace(id)
	if target == "" {
		return recorderOpenTarget{}, errors.New("session: session id is required")
	}
	if err := m.waitForConversationBarrier(ctx, target, !allowReadOnlyFallback); err != nil {
		return recorderOpenTarget{}, err
	}

	waited, err := m.waitForSessionFinalization(ctx, target)
	if err != nil {
		return recorderOpenTarget{}, fmt.Errorf("session: wait for finalization for %q: %w", target, err)
	}

	if session, ok := m.Get(target); ok {
		activeTarget, useStored, activeErr := m.resolveActiveRecorderTarget(
			ctx, target, session, waited, allowReadOnlyFallback,
		)
		if activeErr != nil || !useStored {
			return activeTarget, activeErr
		}
	}

	meta, err := m.readInventoryMetadata(target)
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return recorderOpenTarget{}, err
		}
		return recorderOpenTarget{}, fmt.Errorf("session: read metadata for %q: %w", target, err)
	}

	dbPath := store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, meta.ID))
	owner, err := m.resolveStoredSessionOwner(ctx, &meta)
	if err != nil {
		return recorderOpenTarget{}, fmt.Errorf("session: resolve catalog owner for %q: %w", target, err)
	}
	if err := m.recoverOwnedSessionDBClear(ctx, owner, dbPath); err != nil {
		return recorderOpenTarget{}, fmt.Errorf("session: recover clear state for %q: %w", target, err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return recorderOpenTarget{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return recorderOpenTarget{}, fmt.Errorf("session: stat events database for %q: %w", target, err)
	}
	return recorderOpenTarget{
		stored: &storedRecorderTarget{
			owner:  owner,
			dbPath: dbPath,
		},
	}, nil
}

func (m *Manager) resolveActiveRecorderTarget(
	ctx context.Context,
	target string,
	session *Session,
	waited bool,
	allowReadOnlyFallback bool,
) (recorderOpenTarget, bool, error) {
	recorder := session.recorderHandle()
	if recorder == nil {
		session.mu.RLock()
		starting := session.State == StateStarting
		session.mu.RUnlock()
		if starting {
			if err := waitForSessionStartRecorder(ctx, m.sessionStartRun(target)); err != nil {
				return recorderOpenTarget{}, false, fmt.Errorf("session: wait for recorder for %q: %w", target, err)
			}
			recorder = session.recorderHandle()
		}
	}
	if recorder != nil {
		return recorderOpenTarget{active: recorder}, false, nil
	}
	if waited {
		return recorderOpenTarget{}, true, nil
	}
	if recorder := session.recorderHandle(); recorder != nil {
		return recorderOpenTarget{active: recorder}, false, nil
	}
	if !allowReadOnlyFallback {
		return recorderOpenTarget{}, false, fmt.Errorf("session: recorder is not available for %q", target)
	}
	m.logger.DebugContext(
		ctx,
		"session: active recorder unavailable; falling back to stored events",
		"session_id",
		target,
	)
	return recorderOpenTarget{}, true, nil
}

// writerCanUpgrade reports whether the writer can repair what the reader open returned. An older
// schema qualifies. So does a read-only open bound that expired while the caller's context is still
// live: the reader repairs an older transcript projection in place, and a large history can need
// more time than that bound. The writer then runs the same migration under the caller's context,
// so a retained history cannot fail every boot on the reader's deadline.
func writerCanUpgrade(ctx context.Context, err error) bool {
	return err == nil ||
		errors.Is(err, store.ErrSchemaBehind) ||
		(errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil)
}

func normalizeRecorderOpenError(sessionID string, err error) error {
	if errors.Is(err, sessiondb.ErrReadOnlyPoolQuiescing) {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, sessionID)
	}
	return fmt.Errorf("session: open events database for %q: %w", sessionID, err)
}

func (m *Manager) eventStoreCleanup(store store.EventCloser) func() error {
	return func() error {
		closeCtx, cancel := m.lifecycleCleanupContext()
		defer cancel()
		return store.Close(closeCtx)
	}
}

func (m *Manager) waitForSessionFinalization(ctx context.Context, id string) (bool, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return false, nil
	}

	m.mu.RLock()
	finalization, ok := m.finalizing[target]
	m.mu.RUnlock()
	if !ok || finalization == nil {
		return false, nil
	}

	select {
	case <-finalization.done:
		return true, nil
	case <-ctx.Done():
		return true, ctx.Err()
	}
}
