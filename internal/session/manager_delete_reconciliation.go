package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

// errDeletedSessionWindowReconciliationPending reports a final deletion whose folder waits until no
// layout names the session.
var errDeletedSessionWindowReconciliationPending = errors.New(
	"session: deleted-session window reconciliation is pending",
)

// installDeletedSessionWorker creates the worker that finishes committed deletions. Without a window
// reconciler there is no worker, and each deletion removes its folder inline.
func (m *Manager) installDeletedSessionWorker(ctx context.Context) {
	if m.sessionWindowReconciler == nil {
		return
	}
	worker := newDeletedSessionWorker(ctx, m.logger)
	worker.sweep = func(ctx context.Context, sessionIDs []string) error {
		if err := m.sessionWindowReconciler.ReconcileDeletedSessions(ctx, sessionIDs); err != nil {
			return fmt.Errorf("session: remove the windows of deleted sessions: %w", err)
		}
		return nil
	}
	worker.finishFiles = m.finishDeletedSessionFiles
	worker.eraseFiles = m.eraseDeletedSessionFiles
	m.deletedSessions = worker
}

// StartDeletedSessionCleanup starts the work on committed deletions that still have windows or files.
// The daemon calls it when its window layouts are ready.
func (m *Manager) StartDeletedSessionCleanup() {
	if m == nil {
		return
	}
	m.deletedSessions.start()
}

// finishSessionDeletes gives committed deletions to the worker. The deletions are already final, so an
// error only reports that the worker continues in the background. A caller that does not wait gets no
// error.
func (m *Manager) finishSessionDeletes(wait bool, deletions ...*deletedSession) (string, error) {
	if m.deletedSessions == nil {
		return "", nil
	}
	if !wait {
		m.deletedSessions.enqueue(deletions...)
		return "", nil
	}
	return m.deletedSessions.finish(deletions...)
}

func (m *Manager) finishSessionDelete(wait bool, deletion *deletedSession) {
	if id, err := m.finishSessionDeletes(wait, deletion); err != nil {
		m.logger.Debug("session: deletion cleanup is not finished", "session_id", id, "error", err)
	}
}

func (m *Manager) finishDeletedSessionFiles(ctx context.Context, path string, windowsClean bool) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	name := filepath.Base(path)
	if fileutil.IsBoundRemovalName(name) {
		return fileutil.FinishBoundRemoval(filepath.Dir(path), name)
	}
	return m.cleanupSessionDeleteTombstoneWithContext(ctx, path, name, windowsClean)
}

func (m *Manager) eraseDeletedSessionFiles(ctx context.Context, path string) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return m.eraseSessionDeleteTombstone(ctx, path, filepath.Base(path))
}

// deletedSessionFromStage describes the committed deletion of entry for the worker. A folder that kept
// its staged name goes through the decision between restore and removal again.
func deletedSessionFromStage(entry *stagedSessionDelete) *deletedSession {
	deletion := &deletedSession{id: entry.owner.SessionID, path: entry.committedPath, phase: deletedSessionSweep}
	if entry.phase == deleteCommitStaged {
		deletion.path = entry.stagedPath
		deletion.phase = deletedSessionResolve
	}
	return deletion
}

// recoverInterruptedRemovals finishes the folder removals that a previous daemon left in parent.
func (m *Manager) recoverInterruptedRemovals(parent string, names []string) {
	for _, name := range names {
		if !fileutil.IsBoundRemovalName(name) {
			continue
		}
		path := filepath.Join(parent, name)
		if m.deletedSessions != nil {
			m.deletedSessions.enqueue(&deletedSession{path: path, phase: deletedSessionRemove})
			continue
		}
		if err := fileutil.FinishBoundRemoval(parent, name); err != nil {
			m.logger.Warn("session: interrupted folder removal is retained", "path", path, "error", err)
		}
	}
}
