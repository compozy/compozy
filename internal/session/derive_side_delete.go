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

// committedSideDelete is the result of a side family that left the catalog.
type committedSideDelete struct {
	ids    []string
	staged []stagedSessionDelete
	// failedID names the first member whose folder is not committed.
	failedID   string
	cleanupErr error
}

// commitOwnedSideDelete commits the family under lifecycleMu. The windows and the folders go after the
// lock, so a slow layout cannot stop the start of other sessions.
func (m *Manager) commitOwnedSideDelete(
	ctx context.Context,
	repo store.OwnedSideChainStore,
	chain store.OwnedSideChain,
	members []*Info,
	opts sessionDeleteOptions,
) error {
	// The family cascade erases the members' subagent rows, so a member's completed
	// results are exported to the audit ledger first, under the member's own
	// finalization lock. A failed export leaves the family intact: a result is never
	// lost silently.
	unlock, err := m.exportSideFamilyResults(ctx, members)
	if err != nil {
		return err
	}
	defer unlock()
	committed, err := m.commitSideFamilyRows(ctx, repo, chain, members, opts)
	if err != nil {
		return err
	}
	return m.finishOwnedSideDelete(committed, opts)
}

// exportSideFamilyResults exports every member's subagent results and holds each
// member's finalization lock until the family cascade commits. The locks are taken
// before the cascade, so a child result committed in between is exported rather
// than erased by the cascade.
func (m *Manager) exportSideFamilyResults(ctx context.Context, members []*Info) (func(), error) {
	unlocks := make([]func(), 0, len(members))
	release := func() {
		for _, unlock := range slices.Backward(unlocks) {
			unlock()
		}
	}
	for _, member := range members {
		if member == nil {
			continue
		}
		unlock, err := m.exportSubagentsUnderLock(ctx, member.ID, member)
		if err != nil {
			release()
			return nil, err
		}
		unlocks = append(unlocks, unlock)
	}
	return release, nil
}

func (m *Manager) commitSideFamilyRows(
	ctx context.Context,
	repo store.OwnedSideChainStore,
	chain store.OwnedSideChain,
	members []*Info,
	opts sessionDeleteOptions,
) (result *committedSideDelete, err error) {
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return nil, err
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
		return nil, err
	}
	for _, member := range members {
		failedID = member.ID
		dir := filepath.Join(m.homePaths.SessionsDir, member.ID)
		if _, statErr := os.Lstat(dir); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		entry, stageErr := m.stageSessionDirectoryDeleteWithoutAttachments(ctx, member.ID, member)
		if stageErr != nil {
			return nil, stageErr
		}
		staged = append(staged, entry)
	}
	failedID, err = m.stageSideDeleteAttachments(ctx, chain.WorkspaceID, staged)
	if err != nil {
		return nil, err
	}
	failedID = chain.OwnerID
	if err := repo.DeleteOwnedSideChainTx(ctx, chain, opts.archived != nil); err != nil {
		return nil, fmt.Errorf("session: delete side chain: %w", err)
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
	result = &committedSideDelete{ids: ids, staged: staged}
	m.commitSideFamilyFolders(members, result)
	return result, nil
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

func (m *Manager) commitSideFamilyFolders(members []*Info, result *committedSideDelete) {
	m.publishDeletedSideMembers(members, result.staged)
	ctx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	for i := range result.staged {
		entry := &result.staged[i]
		entry.windowReconciliationPending = m.deletedSessions != nil
		err := errors.Join(
			m.commitStagedSessionDelete(ctx, entry),
			releaseAttachmentDeleteCapabilities(entry.attachments),
		)
		if err != nil && result.cleanupErr == nil {
			result.failedID = entry.info.ID
		}
		result.cleanupErr = errors.Join(result.cleanupErr, err)
	}
}

// finishOwnedSideDelete finishes the windows of all members with one pass.
func (m *Manager) finishOwnedSideDelete(committed *committedSideDelete, opts sessionDeleteOptions) error {
	folders := make(map[string]*deletedSession, len(committed.staged))
	for i := range committed.staged {
		folders[committed.staged[i].info.ID] = deletedSessionFromStage(&committed.staged[i])
	}
	deletions := make([]*deletedSession, 0, len(committed.ids))
	for _, id := range committed.ids {
		deletion, ok := folders[id]
		if !ok {
			deletion = &deletedSession{id: id, phase: deletedSessionSweep}
		}
		deletions = append(deletions, deletion)
	}
	failedID, err := m.finishSessionDeletes(opts.archived == nil, deletions...)
	cleanupErr := errors.Join(committed.cleanupErr, err)
	if cleanupErr == nil {
		return nil
	}
	if committed.cleanupErr != nil {
		failedID = committed.failedID
	}
	m.logger.Warn("session: deferred side chain cleanup", "session_id", committed.ids[0], "error", cleanupErr)
	if opts.sideFamily == nil {
		return nil
	}
	return &SideDeletePartialError{
		Phase: "post_commit_cleanup", DeletedIDs: committed.ids, FailedID: failedID, Cause: cleanupErr,
	}
}

func (m *Manager) publishDeletedSideMembers(members []*Info, staged []stagedSessionDelete) {
	byID := make(map[string]*stagedSessionDelete, len(staged))
	for i := range staged {
		byID[staged[i].info.ID] = &staged[i]
	}
	ctx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	for _, member := range members {
		m.replyWatchSessionDeleted(ctx, member.ID)
		entry, present := byID[member.ID]
		if !present {
			entry = &stagedSessionDelete{info: member}
		}
		m.publishCommittedSessionDelete(ctx, entry)
	}
}
