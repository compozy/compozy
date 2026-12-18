package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/store"
)

// A side tip owns its delegated descendants. Other descendants retain their provenance.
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

func (m *Manager) deleteOwnedSideChain(ctx context.Context, owner *Info, opts sessionDeleteOptions) (bool, error) {
	repo, ok := m.sessionCatalog.(store.OwnedSideChainStore)
	if !ok {
		return false, nil
	}
	if !isSideLineage(owner.Lineage) {
		if owner.Lineage != nil && owner.Lineage.Kind != store.LineageKindRoot {
			return false, nil
		}
		prev, err := m.sessionReplacementSource(ctx, owner.ID)
		if err != nil || prev == "" {
			return err != nil, err
		}
		meta, err := m.durableSessionInfoForLifecycleTransition(ctx, prev)
		if err != nil {
			return true, err
		}
		if !isSideLineage(meta.Lineage) {
			return false, nil
		}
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
	if !isSideLineage(owner.Lineage) && len(chain.Predecessors) == 0 && len(chain.Subagents) == 0 {
		return false, nil
	}
	ids := slices.Concat(chain.Predecessors, chain.Subagents)
	keys := make([]string, 0, 2*len(ids))
	for _, id := range ids {
		keys = append(keys, profileMoveLockPrefix+id, id)
	}
	ctx, release, err := m.lockConversationOperations(ctx, keys)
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
	members := []*Info{owner}
	for _, id := range ids {
		if err := m.refuseOpenProfileMove(ctx, id); err != nil {
			return true, err
		}
		info, err := m.prepareSessionDelete(ctx, id)
		if err != nil {
			return true, err
		}
		if err := m.reconcileBudgetSessionBeforeDeletion(ctx, id); err != nil {
			return true, err
		}
		members = append(members, info)
	}
	return true, m.commitOwnedSideDelete(ctx, repo, chain, members, opts)
}

func (m *Manager) commitOwnedSideDelete(
	ctx context.Context,
	repo store.OwnedSideChainStore,
	chain store.OwnedSideChain,
	members []*Info,
	opts sessionDeleteOptions,
) (err error) {
	if err = m.lifecycleMu.LockContext(ctx); err != nil {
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
			err = errors.Join(err, m.rollbackStagedSessionDeletes(ctx, staged))
			if opts.sideFamily != nil && !errors.Is(err, ErrSideFamilyChanged) {
				err = &SideDeletePartialError{
					Phase:      "rolled_back",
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
	if m.attachmentScopeLease != nil {
		batch, ok := m.attachmentScopeLease.(interface {
			AcquireScopeBatch(context.Context, string, []string) (attachments.ScopeLeaseGuard, error)
		})
		if !ok {
			return errors.New("session: attachment store cannot reserve a side family")
		}
		lease, err = batch.AcquireScopeBatch(ctx, chain.WorkspaceID, ids)
		if err != nil {
			return err
		}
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
	parent := filepath.Join(m.homePaths.SessionAttachmentsDir, attachments.ScopeDir(chain.WorkspaceID))
	for i := range staged {
		e := &staged[i]
		failedID = e.info.ID
		e.attachments, err = m.stageAttachmentDirectoryDelete(
			parent,
			e.info.ID,
			filepath.Base(e.stagedPath),
			filepath.Base(e.committedPath),
		)
		if err != nil {
			return err
		}
		if e.attachments != nil {
			e.attachments.workspaceID = chain.WorkspaceID
			e.attachments.sessionID = e.info.ID
		}
	}
	failedID = chain.OwnerID
	if err = repo.DeleteOwnedSideChainTx(ctx, chain, opts.archived != nil); err != nil {
		return fmt.Errorf("session: delete side chain: %w", err)
	}
	committed = true
	if lease != nil {
		lease.MarkDeleted()
		lease.Release()
		lease = nil
	}
	cleanup, cancel := m.lifecycleCleanupContext()
	defer cancel()
	for _, id := range ids {
		m.replyWatchSessionDeleted(cleanup, id)
	}
	for i := range staged {
		m.reconcileStagedSessionDeleteWindows(cleanup, &staged[i])
	}
	var cleanupErr error
	for i := range staged {
		memberErr := errors.Join(
			m.commitStagedSessionDelete(cleanup, &staged[i]),
			releaseAttachmentDeleteCapabilities(staged[i].attachments),
		)
		if memberErr != nil && cleanupErr == nil {
			failedID = staged[i].info.ID
		}
		cleanupErr = errors.Join(cleanupErr, memberErr)
	}
	if cleanupErr != nil {
		m.logger.Warn("session: deferred side chain cleanup", "session_id", chain.OwnerID, "error", cleanupErr)
	}
	for _, entry := range staged {
		if entry.windowReconciliationPending {
			m.scheduleDeletedSessionWindowRetry(deletedSessionWindowRetryPath(entry))
		}
	}
	if cleanupErr != nil && opts.sideFamily != nil {
		return &SideDeletePartialError{
			Phase:      "post_commit_cleanup",
			DeletedIDs: ids,
			FailedID:   failedID,
			Cause:      cleanupErr,
		}
	}
	return nil
}
