package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/store"
)

// A side tip owns its delegates and daemon helpers. Other descendants retain their provenance.
func independentDeleteDescendants(rows []store.SessionInfo) []store.SessionInfo {
	sideFamily := make(map[string]bool)
	independent := rows[:0]
	for i := range rows {
		row := &rows[i]
		if isSideLineage(row.Lineage) || sideFamily[sessionTreeParent(row)] {
			sideFamily[row.ID] = true
			continue
		}
		independent = append(independent, *row)
	}
	return independent
}

// Adoption preserves the promoted session's ownership of its replaced side chats.
func (m *Manager) ownsSideChain(ctx context.Context, owner *Info) (bool, error) {
	if isSideLineage(owner.Lineage) {
		return true, nil
	}
	if owner.Lineage != nil && owner.Lineage.Kind != store.LineageKindRoot &&
		owner.Lineage.Kind != store.LineageKindProvenance {
		return false, nil
	}
	prev, err := m.sessionReplacementSource(ctx, owner.ID)
	if err != nil || prev == "" {
		return false, err
	}
	info, err := m.durableSessionInfoForLifecycleTransition(ctx, prev)
	if err != nil {
		return false, err
	}
	return isSideLineage(info.Lineage), nil
}

func (m *Manager) deleteOwnedSideChain(ctx context.Context, owner *Info, opts sessionDeleteOptions) (bool, error) {
	repo, ok := m.sessionCatalog.(store.OwnedSideChainStore)
	if !ok {
		return false, nil
	}
	ownsChain, err := m.ownsSideChain(ctx, owner)
	if err != nil || !ownsChain {
		return err != nil, err
	}
	chain, err := repo.OwnedSideChain(ctx, owner.WorkspaceID, owner.ID)
	if err != nil {
		return true, err
	}
	if chain.ProfileID != owner.ProfileID ||
		(isSideLineage(owner.Lineage) && chain.ParentID != owner.Lineage.ParentSessionID) {
		return true, ErrSessionNotFound
	}
	if opts.sideFamily != nil && !opts.sideFamily.Equal(chain) {
		return true, ErrSideFamilyChanged
	}
	ids := chain.MemberIDs()[1:]
	if !isSideLineage(owner.Lineage) && len(ids) == 0 {
		return false, nil
	}
	ctx, release, err := m.lockConversationOperations(ctx, deleteTreeLockKeys(ids, nil))
	if err != nil {
		return true, err
	}
	defer release()
	current, err := repo.OwnedSideChain(ctx, owner.WorkspaceID, owner.ID)
	if err != nil {
		return true, err
	}
	if !chain.Equal(current) {
		return true, ErrDeriveSourceBusy
	}
	members, accepted, err := m.prepareSideDeleteMembers(ctx, owner, ids)
	if err == nil {
		err = m.commitOwnedSideDelete(ctx, repo, chain, members, opts)
	}
	return true, deleteStopError(accepted, err)
}

func (m *Manager) prepareSideDeleteMembers(ctx context.Context, owner *Info, ids []string) ([]*Info, bool, error) {
	members := []*Info{owner}
	var accepted bool
	for _, id := range ids {
		if err := m.refuseOpenProfileMove(ctx, id); err != nil {
			return nil, accepted, err
		}
		info, memberAccepted, err := m.prepareSessionDelete(ctx, id)
		accepted = accepted || memberAccepted
		if err != nil {
			return nil, accepted, err
		}
		if err := m.reconcileBudgetSessionBeforeDeletion(ctx, id); err != nil {
			return nil, accepted, err
		}
		members = append(members, info)
	}
	return members, accepted, nil
}

func (m *Manager) commitOwnedSideDelete(
	ctx context.Context,
	repo store.OwnedSideChainStore,
	chain store.OwnedSideChain,
	members []*Info,
	opts sessionDeleteOptions,
) (err error) {
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return err
	}
	defer m.lifecycleMu.Unlock()
	staged := make([]stagedSessionDelete, 0, len(members))
	ids := make([]string, 0, len(members))
	var lease attachments.ScopeLeaseGuard
	committed := false
	failedID := chain.OwnerID
	defer func() {
		if !committed {
			rollbackErr := m.rollbackStagedSessionDeletes(ctx, staged)
			phase := "rolled_back"
			if rollbackErr != nil {
				phase = "rollback_failed"
				err = errors.Join(err, rollbackErr)
			}
			if opts.sideFamily != nil && (rollbackErr != nil || !errors.Is(err, ErrSideFamilyChanged)) {
				err = &SideDeletePartialError{
					Phase:      phase,
					DeletedIDs: []string{},
					FailedID:   failedID,
					Cause:      err,
				}
			}
		}
		if lease != nil {
			lease.Release()
		}
	}()
	for _, member := range members {
		ids = append(ids, member.ID)
	}
	// Retention reads metadata under the same lease. Keep the pins valid during rollback.
	lease, err = m.acquireSideDeleteLease(ctx, chain.WorkspaceID, ids)
	if err != nil {
		return err
	}
	for _, member := range members {
		failedID = member.ID
		dir := filepath.Join(m.homePaths.SessionsDir, member.ID)
		if _, statErr := os.Lstat(dir); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		entry, stageErr := m.stageSessionDirectoryDeleteWithoutAttachments(ctx, member.ID, member)
		if stageErr != nil {
			return stageErr
		}
		staged = append(staged, entry)
	}
	failedID, err = m.stageSideDeleteAttachments(ctx, chain.WorkspaceID, staged)
	if err != nil {
		return err
	}
	failedID = chain.OwnerID
	if err := repo.DeleteOwnedSideChainTx(ctx, chain, opts.archived != nil); err != nil {
		return fmt.Errorf("session: delete side chain: %w", err)
	}
	committed = true
	if lease != nil {
		lease.MarkDeleted()
		lease.Release()
		lease = nil
	}
	if opts.onSideCommit != nil {
		opts.onSideCommit(ids)
	}
	return m.finishOwnedSideDelete(members, ids, staged, opts.sideFamily != nil)
}

func (m *Manager) acquireSideDeleteLease(
	ctx context.Context, workspaceID string, ids []string,
) (attachments.ScopeLeaseGuard, error) {
	if m.attachmentScopeLease == nil {
		return nil, nil
	}
	batch, ok := m.attachmentScopeLease.(interface {
		AcquireScopeBatch(context.Context, string, []string) (attachments.ScopeLeaseGuard, error)
	})
	if !ok {
		return nil, errors.New("session: attachment store cannot reserve a side family")
	}
	return batch.AcquireScopeBatch(ctx, workspaceID, ids)
}

func (m *Manager) stageSideDeleteAttachments(
	ctx context.Context,
	workspaceID string,
	staged []stagedSessionDelete,
) (string, error) {
	parent := filepath.Join(m.homePaths.SessionAttachmentsDir, attachments.ScopeDir(workspaceID))
	for i := range staged {
		e := &staged[i]
		if err := ctx.Err(); err != nil {
			return e.info.ID, err
		}
		var err error
		e.attachments, err = m.stageAttachmentDirectoryDelete(
			parent,
			e.info.ID,
			filepath.Base(e.stagedPath),
			filepath.Base(e.committedPath),
		)
		if err != nil {
			return e.info.ID, err
		}
		if e.attachments != nil {
			e.attachments.workspaceID = workspaceID
			e.attachments.sessionID = e.info.ID
		}
	}
	return "", nil
}

// Tree deletion already records independent roots, including a directly deleted side.
func mergeDeletedFamilies(deleted, families []string) []string {
	if len(families) == 0 {
		return deleted
	}
	seen := make(map[string]bool, len(deleted))
	for _, id := range deleted {
		seen[id] = true
	}
	var extra []string
	for _, id := range families {
		if !seen[id] {
			extra = append(extra, id)
			seen[id] = true
		}
	}
	return append(extra, deleted...)
}

func (m *Manager) finishOwnedSideDelete(
	members []*Info, ids []string, staged []stagedSessionDelete, reportPartial bool,
) error {
	failedID, cleanupErr := m.publishDeletedSideMembers(members, staged)
	cleanup, cancel := m.lifecycleCleanupContext()
	defer cancel()
	for i := range staged {
		entry := &staged[i]
		memberErr := errors.Join(
			m.commitStagedSessionDelete(cleanup, entry),
			releaseAttachmentDeleteCapabilities(entry.attachments),
		)
		if memberErr != nil && cleanupErr == nil {
			failedID = entry.info.ID
		}
		cleanupErr = errors.Join(cleanupErr, memberErr)
		if entry.windowReconciliationPending {
			m.scheduleDeletedSessionWindowRetry(deletedSessionWindowRetryPath(*entry))
		}
	}
	if cleanupErr != nil {
		m.logger.Warn("session: deferred side chain cleanup", "session_id", ids[0], "error", cleanupErr)
		if reportPartial {
			return &SideDeletePartialError{
				Phase: "post_commit_cleanup", DeletedIDs: ids, FailedID: failedID, Cause: cleanupErr,
			}
		}
	}
	return nil
}

func (m *Manager) publishDeletedSideMembers(members []*Info, staged []stagedSessionDelete) (string, error) {
	byID := make(map[string]*stagedSessionDelete, len(staged))
	for i := range staged {
		byID[staged[i].info.ID] = &staged[i]
	}
	ctx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	var failedID string
	var failures error
	for _, member := range members {
		m.replyWatchSessionDeleted(ctx, member.ID)
		entry, present := byID[member.ID]
		if !present {
			entry = &stagedSessionDelete{info: member}
		}
		m.publishCommittedSessionDelete(ctx, entry)
		if err := m.reconcileDeletedMemberWindows(ctx, entry); err != nil {
			if failures == nil {
				failedID = member.ID
			}
			failures = errors.Join(failures, err)
			if !present {
				// No tombstone repeats this cleanup after a restart.
				m.scheduleWindowRetry(member.ID, deletedSessionWindowRetryMaxDelay, func(ctx context.Context) error {
					return m.reconcileDeletedSessionWindows(ctx, member.ProfileID, member.WorkspaceID, member.ID)
				})
			}
		}
	}
	return failedID, failures
}
