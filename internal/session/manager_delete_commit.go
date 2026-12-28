package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

type deleteCommitPhase uint8

const (
	deleteCommitStaged deleteCommitPhase = iota
	deleteCommitLogical
	deleteCommitCleaned
)

// exportSubagentsUnderLock holds the parent finalization lock across the export
// snapshot and the catalog cascade, so a child result committed by a concurrent
// finalizer cannot be erased between them. The lock is taken before lifecycleMu,
// matching the finalizer's lock order.
func (m *Manager) exportSubagentsUnderLock(ctx context.Context, target string, info *Info) (func(), error) {
	unlock, err := m.lockSubagentFinalization(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := m.exportSubagentResultsBeforeDelete(ctx, info); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// deletePreparedSession commits the deletion under lifecycleMu. The windows and the folder go after the
// lock, so a slow layout cannot stop the start of other sessions.
func (m *Manager) deletePreparedSession(
	ctx context.Context, target string, info *Info, opts sessionDeleteOptions,
) error {
	unlock, err := m.exportSubagentsUnderLock(ctx, target, info)
	if err != nil {
		return err
	}
	defer unlock()
	staged, err := m.commitPreparedSessionDelete(ctx, target, info, opts)
	if err != nil {
		return err
	}
	if staged.windowReconciliationPending {
		m.finishSessionDelete(opts.archived == nil, deletedSessionFromStage(staged))
	}
	return nil
}

func (m *Manager) commitPreparedSessionDelete(
	ctx context.Context, target string, info *Info, opts sessionDeleteOptions,
) (*stagedSessionDelete, error) {
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return nil, fmt.Errorf("session: await delete lifecycle lock: %w", err)
	}
	defer m.lifecycleMu.Unlock()

	predecessor, err := m.sessionReplacementSource(ctx, target)
	if err != nil {
		return nil, err
	}
	staged, err := m.stageSessionDirectoryDelete(ctx, target, info)
	if err != nil {
		return nil, err
	}

	staged.replacementSourceID = predecessor
	if m.sessionCatalog != nil {
		if err := m.deleteSessionCatalogRow(ctx, target, opts); err != nil {
			deleteErr := fmt.Errorf("session: delete catalog state for %q: %w", target, err)
			if rollbackErr := m.rollbackStagedSessionDeletes(ctx, []stagedSessionDelete{staged}); rollbackErr != nil {
				return nil, errors.Join(deleteErr, rollbackErr)
			}
			return nil, deleteErr
		}
	}
	m.restoreReplacementAfterDelete(ctx, &staged)
	m.replyWatchSessionDeleted(ctx, target)
	staged.windowReconciliationPending = m.deletedSessions != nil
	if cleanupErr := errors.Join(
		m.commitStagedSessionDelete(ctx, &staged),
		releaseAttachmentDeleteCapabilities(staged.attachments),
	); cleanupErr != nil {
		// The catalog deletion is already committed. The tombstone is retained and
		// retried by the deletion worker or during the next manager construction,
		// while the logical deletion remains successful and cannot lose partially
		// restored audit history.
		m.logger.Warn(
			"session: deferred deletion tombstone cleanup",
			"session_id", target,
			"error", cleanupErr,
		)
	}
	return &staged, nil
}

func (m *Manager) deleteCatalogOnlySession(
	ctx context.Context,
	target string,
	info *Info,
	opts sessionDeleteOptions,
) error {
	unlock, err := m.exportSubagentsUnderLock(ctx, target, info)
	if err != nil {
		return err
	}
	defer unlock()
	if err := m.commitCatalogOnlyDelete(ctx, target, info, opts); err != nil {
		return err
	}
	m.finishSessionDelete(opts.archived == nil, &deletedSession{id: target, phase: deletedSessionSweep})
	return nil
}

func (m *Manager) commitCatalogOnlyDelete(
	ctx context.Context,
	target string,
	info *Info,
	opts sessionDeleteOptions,
) error {
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return fmt.Errorf("session: await delete lifecycle lock: %w", err)
	}
	defer m.lifecycleMu.Unlock()
	predecessor, err := m.sessionReplacementSource(ctx, target)
	if err != nil {
		return err
	}
	if err := m.deleteSessionCatalogRow(ctx, target, opts); err != nil {
		return err
	}
	m.replyWatchSessionDeleted(ctx, target)
	m.publishCommittedSessionDelete(ctx, &stagedSessionDelete{info: info, replacementSourceID: predecessor})
	return nil
}

func (m *Manager) commitStagedSessionDeletes(ctx context.Context, staged []stagedSessionDelete) error {
	var cleanupErr error
	for i := range staged {
		cleanupErr = errors.Join(cleanupErr, m.commitStagedSessionDelete(ctx, &staged[i]))
	}
	return cleanupErr
}

func (m *Manager) commitStagedSessionDelete(ctx context.Context, entry *stagedSessionDelete) error {
	if entry == nil || entry.phase == deleteCommitCleaned {
		return nil
	}
	if entry.phase != deleteCommitStaged && entry.phase != deleteCommitLogical {
		return fmt.Errorf("session: invalid deletion phase %d", entry.phase)
	}

	var commitErr error
	if entry.phase == deleteCommitStaged {
		m.removeFromSearch(ctx, entry.owner.SessionID)
		if err := m.ensureSessionDeleteCapabilities(ctx, entry, entry.stagedPath); err != nil {
			m.markSearchPending(ctx, entry.owner.SessionID)
			return err
		}
		if err := verifyStagedSessionDelete(ctx, *entry); err != nil {
			m.markSearchPending(ctx, entry.owner.SessionID)
			return errors.Join(err, releaseSessionDeleteCapabilities(entry))
		}
		result, moveErr := entry.capabilities.database.MoveParentDirectory(
			ctx, entry.owner, entry.capabilities.directory, entry.capabilities.parentDirectory, entry.committedPath,
		)
		if result.Committed() {
			entry.phase = deleteCommitLogical
		}
		commitErr = errors.Join(moveErr, result.PostCommitErr, releaseSessionDeleteCapabilities(entry))
		if !result.Committed() {
			m.markSearchPending(ctx, entry.owner.SessionID)
			return commitErr
		}
	}

	commitErr = errors.Join(commitErr, m.protectPendingCheckout(ctx, entry.owner.SessionID))
	m.publishCommittedSessionDelete(ctx, entry)
	attachmentErr := m.commitStagedAttachmentDelete(ctx, entry.attachments)
	commitErr = errors.Join(commitErr, attachmentErr)
	if attachmentErr != nil || entry.windowReconciliationPending {
		// The deletion worker removes the folder after the windows of the session.
		return commitErr
	}
	if err := m.ensureSessionDeleteCapabilities(ctx, entry, entry.committedPath); err != nil {
		return errors.Join(commitErr, err)
	}
	verifyErr := entry.capabilities.database.VerifyOwnerAt(
		ctx,
		entry.owner,
		store.SessionDBFile(entry.committedPath),
	)
	if verifyErr != nil {
		return errors.Join(commitErr, verifyErr, releaseSessionDeleteCapabilities(entry))
	}
	removeErr := m.removeStagedSessionDelete(*entry, entry.committedPath)
	if removeErr == nil {
		entry.phase = deleteCommitCleaned
	}
	return errors.Join(commitErr, removeErr, releaseSessionDeleteCapabilities(entry))
}

func (m *Manager) ensureSessionDeleteCapabilities(
	ctx context.Context,
	entry *stagedSessionDelete,
	boundPath string,
) error {
	if entry.capabilities != nil && entry.capabilities.valid() {
		return nil
	}
	capabilities, err := m.acquireSessionDeleteCapabilitiesAt(
		ctx,
		entry.owner,
		entry.originalPath,
		boundPath,
	)
	if err != nil {
		return fmt.Errorf("session: reacquire deletion tombstone %q: %w", boundPath, err)
	}
	entry.capabilities = capabilities
	return nil
}

func releaseSessionDeleteCapabilities(entry *stagedSessionDelete) error {
	if entry == nil || entry.capabilities == nil {
		return nil
	}
	err := entry.capabilities.Release()
	entry.capabilities = nil
	return err
}

func (m *Manager) publishCommittedSessionDelete(ctx context.Context, entry *stagedSessionDelete) {
	if entry == nil || entry.logicalRemovalPublished || entry.info == nil {
		return
	}
	// A session without a directory comes here without the removal of the staged commit.
	m.removeFromSearch(ctx, entry.info.ID)
	m.forgetCheckpoints(ctx, entry.info.ID, entry.checkpointRefs)
	m.publishWaitSessionGone(entry.info)
	m.remove(entry.info.ID)
	m.forgetInventoryMetadata(entry.info.ID)
	m.settledStatus.forget(entry.info.ID)
	m.forgetSessionRateState(entry.info.ID)
	m.mu.Lock()
	delete(m.stopRuns, entry.info.ID)
	delete(m.turnStopRuns, entry.info.ID)
	m.mu.Unlock()
	m.restoreReplacementAfterDelete(ctx, entry)
	event := sessionCatalogEventFromInfo(CatalogEventDeleted, entry.info)
	event.DeletedSession = entry.info
	m.publishSessionCatalogEvent(event)
	entry.logicalRemovalPublished = true
}

// forgetSessionRateState drops the hook, notification and warning limits of a deleted session.
func (m *Manager) forgetSessionRateState(sessionID string) {
	m.sessionHealthHookMu.Lock()
	delete(m.sessionHealthHookLast, sessionID)
	m.sessionHealthHookMu.Unlock()
	m.notifyMu.Lock()
	delete(m.notifyLastBySession, sessionID)
	m.notifyMu.Unlock()
	m.missingAncestorWarned.Delete(sessionID)
}

func (m *Manager) restoreReplacementAfterDelete(ctx context.Context, entry *stagedSessionDelete) {
	if predecessor := entry.replacementSourceID; predecessor != "" {
		if source, ok := m.Get(predecessor); ok {
			source.mu.Lock()
			if source.replacedBySessionID == entry.info.ID {
				source.replacedBySessionID = ""
			}
			source.mu.Unlock()
		}
		m.publishWorkspaceLayoutChanged(entry.info.ProfileID)
		m.publishReplacementSources(ctx, entry.info, predecessor)
	}
	entry.replacementSourceID = ""
}
