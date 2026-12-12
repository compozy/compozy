package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ErrDeleteStopAccepted marks a delete failure after its stop request was accepted.
// Callers may retain cleanup only when this marker accompanies a canceled wait.
var ErrDeleteStopAccepted = errors.New("session: delete stop accepted")

type sessionDeleteOptions struct {
	archived      *store.ArchivedSessionDelete
	beforeDelete  func(context.Context, *Info) error
	deleteCatalog func(context.Context, string) error
}

// Delete removes one session from active runtime state and persisted history.
func (m *Manager) Delete(ctx context.Context, id string) error {
	return m.deleteSession(ctx, id, sessionDeleteOptions{})
}

// DeleteArchived removes one session only while it is archived and owned by the
// expected profile and workspace: it is refused before anything stops, and the
// catalog row goes only if the deleting transaction still finds it archived, so
// a session restored meanwhile is never deleted.
func (m *Manager) DeleteArchived(ctx context.Context, target store.ArchivedSessionDelete) error {
	return m.deleteSession(ctx, target.SessionID, sessionDeleteOptions{archived: &target})
}

func (m *Manager) deleteSession(ctx context.Context, id string, opts sessionDeleteOptions) (err error) {
	if m == nil {
		return errors.New("session: manager is required")
	}
	if ctx == nil {
		return errors.New("session: delete context is required")
	}

	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return fmt.Errorf("session: normalize delete id %q: %w", id, err)
	}
	defer func() {
		if err != nil {
			m.logger.Error("session: deletion failed", "session_id", target, "error", err)
		}
	}()
	ctx, releaseMove, err := m.guardMove(ctx, target, moveDelete)
	if err != nil {
		return err
	}
	defer releaseMove()
	ctx, unlock, err := m.lockSessionDelete(ctx, target)
	if err != nil {
		return err
	}
	finishSubagent := func(bool) {}
	defer func() {
		unlock()
		if finishSubagent != nil {
			finishSubagent(err == nil)
		}
	}()
	if err := m.refuseReplacedSession(ctx, target, true); err != nil {
		return err
	}
	if err := m.guardInstanceMain(ctx, target); err != nil {
		return err
	}
	if opts.archived != nil {
		if err := m.requireArchivedDelete(ctx, target, *opts.archived); err != nil {
			return err
		}
	}
	if handled, finish, deleteErr := m.deleteMissingSession(ctx, target, opts); handled {
		finishSubagent = finish
		return deleteErr
	}
	if opts.archived != nil {
		if err := m.requireArchivedDelete(ctx, target, *opts.archived); err != nil {
			return err
		}
	}

	// Stop settlement and its subagent/Goal callbacks can acquire lifecycleMu.
	// Keep them outside the global staging lock. The conversation operation
	// prevents resume, another deletion, or workspace removal from racing us.
	info, err := m.prepareSessionDelete(ctx, target)
	if err != nil {
		return err
	}

	finishSubagent, err = m.prepareSubagentSessionDelete(ctx, target)
	if err != nil {
		return err
	}
	// Source admission must succeed before any side history is removed.
	// Side deletes acquire their own lifecycle locks before source staging does.
	if err := m.reconcileBudgetSessionBeforeDeletion(ctx, target); err != nil {
		return err
	}
	if err := m.cleanSessionBeforeDelete(ctx, target, info, opts.beforeDelete); err != nil {
		return err
	}

	return m.deletePreparedSession(ctx, target, info, opts)
}

func (m *Manager) cleanSessionBeforeDelete(
	ctx context.Context, target string, info *Info, beforeDelete func(context.Context, *Info) error,
) error {
	if beforeDelete != nil {
		if err := beforeDelete(ctx, info); err != nil {
			return err
		}
	}
	return m.deleteSideSessions(ctx, target)
}

func (m *Manager) deletePreparedSession(
	ctx context.Context, target string, info *Info, opts sessionDeleteOptions,
) error {
	unlockSubagents, err := m.lockSubagentFinalization(ctx, target)
	if err != nil {
		return fmt.Errorf("session: await subagent finalization lock for %q: %w", target, err)
	}
	defer unlockSubagents()
	if err := m.lifecycleMu.LockContext(ctx); err != nil {
		return fmt.Errorf("session: await delete lifecycle lock: %w", err)
	}
	defer m.lifecycleMu.Unlock()

	predecessor, err := m.sessionReplacementSource(ctx, target)
	if err != nil {
		return err
	}
	staged, err := m.stageSessionDirectoryDelete(ctx, target, info)
	if err != nil {
		return err
	}
	// Subagent results live only in the parent's cascade-owned rows. The delete
	// holds the parent finalization lock from before this snapshot through the
	// catalog transaction, so no result can land in between and be erased.
	if err := m.exportSubagentResultsBeforeDelete(ctx, info); err != nil {
		rollbackErr := m.rollbackStagedSessionDeletes(ctx, []stagedSessionDelete{staged})
		return errors.Join(err, rollbackErr)
	}

	staged.replacementSourceID = predecessor
	if m.sessionCatalog != nil {
		if err := m.deleteSessionCatalogRow(ctx, target, opts); err != nil {
			deleteErr := fmt.Errorf("session: delete catalog state for %q: %w", target, err)
			if rollbackErr := m.rollbackStagedSessionDeletes(ctx, []stagedSessionDelete{staged}); rollbackErr != nil {
				return errors.Join(deleteErr, rollbackErr)
			}
			return deleteErr
		}
	}
	m.restoreReplacementAfterDelete(ctx, &staged)
	m.replyWatchSessionDeleted(ctx, target)
	m.reconcileStagedSessionDeleteWindows(ctx, &staged)
	if cleanupErr := m.commitStagedSessionDeletes(ctx, []stagedSessionDelete{staged}); cleanupErr != nil {
		// The catalog deletion is already committed. The tombstone is deliberately
		// retained and retried during the next manager construction, while the
		// logical deletion remains successful and cannot lose partially restored
		// audit history.
		m.logger.Warn(
			"session: deferred deletion tombstone cleanup",
			"session_id", target,
			"error", cleanupErr,
		)
	}
	if staged.windowReconciliationPending {
		m.scheduleDeletedSessionWindowRetry(deletedSessionWindowRetryPath(staged))
	}
	return nil
}

func (m *Manager) reconcileBudgetSessionBeforeDeletion(ctx context.Context, target string) error {
	if ready, ok := m.notifier.(interface {
		ReconcileBudgetSessionBeforeDeletion(context.Context, string) error
	}); ok {
		if err := ready.ReconcileBudgetSessionBeforeDeletion(ctx, target); err != nil {
			return fmt.Errorf("session: budget ledger is not safe to delete: %w", err)
		}
	}
	return nil
}

func (m *Manager) deleteMissingSession(
	ctx context.Context, target string, opts sessionDeleteOptions,
) (bool, func(bool), error) {
	finishSubagent := func(bool) {}
	if m.sessionCatalog == nil {
		return false, finishSubagent, nil
	}
	if _, active := m.Get(target); active || m.isPending(target) || m.hasPendingStopSettlement(target) {
		return false, finishSubagent, nil
	}
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	if _, err := os.Lstat(metaPath); !errors.Is(err, os.ErrNotExist) {
		return false, finishSubagent, nil
	}
	info, err := m.durableSessionInfoForLifecycleTransition(ctx, target)
	if err != nil {
		return true, finishSubagent, err
	}
	if !deletableMissingSessionState(info.State) {
		return true, finishSubagent, fmt.Errorf(
			"%w: cannot delete missing session %s before process exit",
			ErrStopVerificationFailed,
			target,
		)
	}
	if opts.archived != nil {
		if err := validateArchivedDelete(info, *opts.archived); err != nil {
			return true, finishSubagent, err
		}
	}
	// The metadata and ledger may both have disappeared. This catalog-only
	// delete must still refuse to erase a budgeted, unreconciled session;
	// otherwise the next restart could silently clear the recovery pause.
	if err := m.reconcileBudgetSessionBeforeDeletion(ctx, target); err != nil {
		return true, finishSubagent, err
	}
	stopInfo := *info
	stopInfo.StopCause = CauseUserRequested
	if err := m.removeSessionGoals(ctx, &stopInfo); err != nil {
		return true, finishSubagent, fmt.Errorf("session: cancel Goals before delete: %w", err)
	}
	finishSubagent, err = m.prepareSubagentSessionDelete(ctx, target)
	if err != nil {
		return true, finishSubagent, err
	}
	// Missing history still requires a stopped, eligible source before the cascade.
	// Keep the cascade outside lifecycleMu, as in the live-history path.
	if err := m.cleanSessionBeforeDelete(ctx, target, info, opts.beforeDelete); err != nil {
		return true, finishSubagent, err
	}
	if _, err := os.Lstat(store.SessionDBFile(filepath.Join(m.homePaths.SessionsDir, target))); err == nil {
		return true, finishSubagent, m.deletePreparedSession(ctx, target, info, opts)
	} else if !errors.Is(err, os.ErrNotExist) {
		return true, finishSubagent, err
	}
	if err := m.deleteCatalogOnlySession(ctx, target, info, opts); err != nil {
		return true, finishSubagent, err
	}
	return true, finishSubagent, nil
}

// deleteCatalogOnlySession removes the row of a session whose directory is already gone.
func (m *Manager) deleteCatalogOnlySession(
	ctx context.Context, target string, info *Info, opts sessionDeleteOptions,
) error {
	unlockSubagents, err := m.lockSubagentFinalization(ctx, target)
	if err != nil {
		return fmt.Errorf("session: await subagent finalization lock for %q: %w", target, err)
	}
	defer unlockSubagents()
	if err := m.exportSubagentResultsBeforeDelete(ctx, info); err != nil {
		return err
	}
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
	if err := m.reconcileDeletedSessionWindows(
		context.WithoutCancel(ctx),
		info.ProfileID,
		info.WorkspaceID,
		target,
	); err != nil {
		m.logger.Warn("session: reconcile deleted missing session windows", "session_id", target, "error", err)
	}
	return nil
}

// deletableMissingSessionState reports a residual row that can be removed without a directory.
// A stopped session may have lost only its metadata; an orphaned row has no directory at all.
func deletableMissingSessionState(state State) bool {
	return state == StateStopped || state == StateOrphaned
}

// requireArchivedDelete refuses an archived-only delete of a session that was
// restored, moved, or never matched the expected owner.
func (m *Manager) requireArchivedDelete(
	ctx context.Context,
	target string,
	archived store.ArchivedSessionDelete,
) error {
	var info *Info
	var err error
	if m.sessionCatalog != nil {
		info, err = m.durableSessionInfoForLifecycleTransition(ctx, target)
	} else {
		info, err = m.Status(ctx, target)
	}
	if err != nil {
		return err
	}
	return validateArchivedDelete(info, archived)
}

func validateArchivedDelete(info *Info, archived store.ArchivedSessionDelete) error {
	if info.ArchivedAt == nil ||
		strings.TrimSpace(info.ProfileID) != strings.TrimSpace(archived.ProfileID) ||
		strings.TrimSpace(info.WorkspaceID) != strings.TrimSpace(archived.WorkspaceID) {
		return fmt.Errorf("session: delete %q: %w", info.ID, store.ErrSessionNotArchived)
	}
	return nil
}

func (m *Manager) deleteSessionCatalogRow(
	ctx context.Context,
	target string,
	opts sessionDeleteOptions,
) error {
	if opts.deleteCatalog != nil {
		return opts.deleteCatalog(ctx, target)
	}
	if opts.archived == nil {
		return m.sessionCatalog.DeleteSession(ctx, target)
	}
	cleanupStore, ok := m.sessionCatalog.(store.SessionHistoryCleanupStore)
	if !ok {
		return ErrSessionArchiveUnavailable
	}
	guarded := *opts.archived
	guarded.SessionID = target
	return cleanupStore.DeleteArchivedSession(ctx, guarded)
}

// lockSubagentFinalization takes the per-parent lock that commits a child's
// settled result. A delete holds it across the export snapshot and the catalog
// cascade, so a result cannot be committed between them and then erased by the
// session_subagents cascade. Acquire it before lifecycleMu: finalization takes
// this lock and then reads runtime state, which locks lifecycleMu.
//
// The acquisition honors the caller's cancellation: a delete that gives up
// waits never exports and never deletes.
func (m *Manager) lockSubagentFinalization(ctx context.Context, parent string) (func(), error) {
	service, ok := m.subagentService().(*subagentService)
	if !ok || service == nil {
		return func() {}, nil
	}
	return service.lockContext(ctx, parent)
}

// Deletion takes profile-move locks before conversation locks, as profile moves do.
func (m *Manager) lockSessionDelete(ctx context.Context, target string) (context.Context, func(), error) {
	ctx, unlock, err := m.lockConversationOperations(ctx, []string{profileMoveLockPrefix + target, target})
	if err != nil {
		return nil, nil, err
	}
	if err := m.refuseOpenProfileMove(ctx, target); err != nil {
		unlock()
		return nil, nil, err
	}
	return ctx, unlock, nil
}

func (m *Manager) lockDeleteTree(
	ctx context.Context, treeStore store.SessionTreeStore, workspaceID, rootID string,
) (context.Context, func(), map[string]string, error) {
	ids, err := sessionTreeLockIDs(ctx, treeStore, workspaceID, rootID)
	if err != nil {
		return nil, nil, nil, err
	}
	replacements, err := m.sessionReplacements(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	predecessors := make(map[string]string, len(replacements))
	for source, successor := range replacements {
		predecessors[successor] = source
	}
	ctx, unlock, err := m.lockConversationOperations(ctx, deleteTreeLockKeys(ids, predecessors))
	return ctx, unlock, predecessors, err
}

// A successor's removal can make a predecessor an ordinary child again during this delete.
func deleteTreeLockKeys(ids []string, predecessors map[string]string) []string {
	keys := make([]string, 0, len(ids)*2)
	seen := make(map[string]bool)
	for i, member := range ids {
		for id := member; id != "" && !seen[id]; id = predecessors[id] {
			keys = append(keys, profileMoveLockPrefix+id, id)
			seen[id] = true
			if i == 0 {
				break // A root's predecessors stay outside the deleted tree.
			}
		}
	}
	return keys
}

// prepareSessionDelete settles execution and owned Goals without holding lifecycleMu.
func (m *Manager) prepareSessionDelete(ctx context.Context, target string) (*Info, error) {
	// Restore durable stop settlement before deciding whether deletion can proceed.
	if _, active := m.Get(target); !active {
		if _, err := m.reconcileInactiveSession(ctx, target); err != nil {
			return nil, err
		}
	}
	info, err := m.Status(ctx, target)
	if err != nil {
		return nil, err
	}
	if m.isPending(target) {
		return nil, fmt.Errorf("session: stage %q: %w", target, workspacepkg.ErrWorkspaceHasActiveSessions)
	}
	_, active := m.Get(target)
	if active || m.hasPendingStopSettlement(target) {
		if err := stopSessionBeforeDelete(ctx, target, m.stopWithDeleteReceipt); err != nil {
			return nil, fmt.Errorf("session: stop %q before delete: %w", target, err)
		}
		info, err = m.Status(ctx, target)
		if err != nil {
			return nil, fmt.Errorf("session: read %q after stop for delete: %w", target, err)
		}
	}
	if m.hasPendingStopSettlement(target) {
		return nil, fmt.Errorf("%w: recovered stop for %s has pending persistence", ErrRecoveryPersistence, target)
	}
	if info.State == StateStopping {
		return nil, fmt.Errorf("%w: cannot delete %s before process exit", ErrStopVerificationFailed, target)
	}
	// A staging rollback restores stopped history, never the process or its
	// canceled Goal. Also settle Goals left live by older versions for a stopped session.
	stopInfo := *info
	stopInfo.StopCause = CauseUserRequested
	if err := m.removeSessionGoals(ctx, &stopInfo); err != nil {
		return nil, fmt.Errorf("session: cancel Goals before delete: %w", err)
	}
	return info, nil
}

func (m *Manager) quiesceSessionQueries(
	ctx context.Context,
	owner store.SessionDBOwner,
	sessionDir string,
) (func(), error) {
	if m.queryStoreRuntime == nil {
		return func() {}, nil
	}
	timeout := m.queryQuiesceTimeout
	if timeout <= 0 {
		timeout = defaultLifecycleTimeout
	}
	// Keep staging and rollback on the caller's original lifetime.
	quiesceCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return m.queryStoreRuntime.Quiesce(quiesceCtx, owner, store.SessionDBFile(sessionDir))
}

func stopSessionBeforeDelete(
	ctx context.Context,
	target string,
	stop func(context.Context, string, StopCause, string) error,
) error {
	err := stop(ctx, target, CauseUserRequested, "session deleted")
	if err == nil || errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	return err
}

func (m *Manager) stopWithDeleteReceipt(ctx context.Context, id string, cause StopCause, detail string) error {
	accepted, err := m.stopWithCauseReceipt(ctx, id, cause, detail)
	if accepted && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return errors.Join(ErrDeleteStopAccepted, err)
	}
	return err
}
