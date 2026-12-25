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
