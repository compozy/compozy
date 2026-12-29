package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

var ErrSessionMoveInProgress = errors.New("session move in progress")

// ErrSessionMoved identifies the sealed copy and its next location.
type ErrSessionMoved struct {
	MoveID   string
	Computer string
}

func (e *ErrSessionMoved) Error() string {
	return fmt.Sprintf("This session moved to %s.", e.Computer)
}

type moveOperation uint8

const (
	moveWrite moveOperation = iota
	moveFork
	moveDelete
	moveHumanPrompt
	moveRestart
	moveQueuedTurn
	moveMonitorWake
	moveStop
	moveMetadata
	moveWriter
)

const sessionMovedCode = "session_moved"

const moveAdmissionPrefix = "\x00session-move\x00"

func promptMoveOperation(caller PromptCaller) moveOperation {
	if humanPromptCaller(caller) && !caller.AppIngress {
		return moveHumanPrompt
	}
	return moveWrite
}

func (m *Manager) moveReader() store.SessionMoveReader {
	if m == nil {
		return nil
	}
	if reader, ok := m.sessionCatalog.(store.SessionMoveReader); ok {
		return reader
	}
	if reader, ok := m.creationStore.(store.SessionMoveReader); ok {
		return reader
	}
	return nil
}

func (m *Manager) sessionMove(ctx context.Context, id string) (store.SessionMove, error) {
	if reader := m.moveReader(); reader != nil {
		move, _, err := reader.LatestSessionMove(ctx, strings.TrimSpace(id))
		return move, err
	}
	return store.SessionMove{}, nil
}

type moveAdmissionContextKey struct{}
type moveHumanPromptContextKey struct{}

type moveAdmissionLease struct {
	sessionID string
	parent    *moveAdmissionLease
	active    atomic.Bool
}

// lockMoveAdmission holds the move admission of one session exclusively for a move transition.
func (m *Manager) lockMoveAdmission(ctx context.Context, id string, immediate bool) (context.Context, func(), error) {
	return m.admitMove(ctx, id, true, immediate)
}

// admitMove holds the move admission of one session. Session operations share it. Move
// transitions take it exclusively. A context that already holds a conversation operation only
// probes the gate, so the gate never waits inside the conversation lock order.
func (m *Manager) admitMove(
	ctx context.Context,
	id string,
	exclusive bool,
	immediate bool,
) (context.Context, func(), error) {
	id = strings.TrimSpace(id)
	parent, ok := ctx.Value(moveAdmissionContextKey{}).(*moveAdmissionLease)
	if !ok {
		parent = nil
	}
	for lease := parent; lease != nil; lease = lease.parent {
		if lease.sessionID == id && lease.active.Load() {
			return ctx, func() {}, nil
		}
	}
	if owners, held := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners); held &&
		len(owners) != 0 {
		immediate = true
	}
	unlock, err := m.acquireMoveAdmission(ctx, moveAdmissionPrefix+id, exclusive, immediate)
	if err != nil {
		return ctx, nil, err
	}
	lease := &moveAdmissionLease{sessionID: id, parent: parent}
	lease.active.Store(true)
	return context.WithValue(ctx, moveAdmissionContextKey{}, lease), func() {
		lease.active.Store(false)
		unlock()
	}, nil
}

func (m *Manager) guardMove(ctx context.Context, id string, operation moveOperation) (context.Context, func(), error) {
	if m.moveReader() == nil || ctx == nil {
		return ctx, func() {}, nil
	}
	move, err := m.sessionMove(ctx, id)
	if err != nil {
		return ctx, nil, err
	}
	if err := checkMoveOperation(&move, operation); err != nil {
		return ctx, nil, err
	}
	ctx, unlock, err := m.admitMove(ctx, id, false, operation == moveQueuedTurn)
	if err != nil {
		return ctx, nil, err
	}
	move, err = m.sessionMove(ctx, id)
	if err == nil {
		err = checkMoveOperation(&move, operation)
	}
	if err != nil {
		unlock()
		return ctx, nil, err
	}
	if operation != moveMetadata && operation != moveStop {
		unlock, err = m.guardAncestorMove(ctx, id, unlock)
		if err != nil {
			return ctx, nil, err
		}
	}
	if operation == moveHumanPrompt {
		ctx = context.WithValue(ctx, moveHumanPromptContextKey{}, strings.TrimSpace(id))
	}
	return ctx, unlock, nil
}

// A stopped descendant may still share the source checkout. Hold the root's
// admission through the child operation so freeze cannot race an earlier resume.
// Probe without waiting because the child already owns its own admission.
func (m *Manager) guardAncestorMove(ctx context.Context, id string, releaseChild func()) (func(), error) {
	root, err := m.moveReader().SessionMoveAncestor(ctx, strings.TrimSpace(id))
	if err != nil {
		releaseChild()
		return nil, err
	}
	if root == "" {
		return releaseChild, nil
	}
	releaseRoot, err := m.acquireMoveAdmission(ctx, moveAdmissionPrefix+root, false, true)
	if err != nil {
		releaseChild()
		// An exclusive probe can still refuse the move. Preserve the transient
		// admission error so queued input retries when no move was recorded.
		if errors.Is(err, ErrPromptInProgress) {
			if moveErr := m.checkAncestorMove(ctx, root); moveErr != nil {
				return nil, moveErr
			}
		}
		return nil, err
	}
	release := func() {
		releaseRoot()
		releaseChild()
	}
	if err := m.checkAncestorMove(ctx, root); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func (m *Manager) checkAncestorMove(ctx context.Context, root string) error {
	move, err := m.sessionMove(ctx, root)
	if err != nil || move.Role != store.MoveRoleSource {
		return err
	}
	switch move.Phase {
	case store.MovePending, store.MoveFreezing, store.MoveExporting, store.MoveCommitted:
		return ErrSessionMoveInProgress
	}
	return nil
}

func moveInProgress(move *store.SessionMove) error {
	computer := cmp.Or(move.TargetComputerName, move.TargetComputerID)
	if computer == "" {
		return ErrSessionMoveInProgress
	}
	return &sessionMoveInProgressError{computer: computer}
}

type sessionMoveInProgressError struct{ computer string }

func (e *sessionMoveInProgressError) Error() string {
	return "This session is moving to " + e.computer + "."
}
func (e *sessionMoveInProgressError) Unwrap() error { return ErrSessionMoveInProgress }

func checkMoveOperation(move *store.SessionMove, operation moveOperation) error {
	if preparedMoveTarget(move) {
		return moveInProgress(move)
	}
	if move.Role != store.MoveRoleSource || operation == moveMetadata {
		return nil
	}
	switch move.Phase {
	case store.MoveCommitted, store.MoveMoved:
		switch operation {
		case moveFork, moveDelete:
			return nil
		default:
			return &ErrSessionMoved{
				MoveID:   move.MoveID,
				Computer: cmp.Or(move.TargetComputerName, move.TargetComputerID),
			}
		}
	case store.MovePending:
		switch operation {
		case moveHumanPrompt, moveMonitorWake, moveQueuedTurn, moveRestart, moveStop, moveWriter:
			return nil
		default:
			return moveInProgress(move)
		}
	case store.MoveFreezing, store.MoveExporting:
		return moveInProgress(move)
	case store.MoveAborted:
		if operation == moveMonitorWake && move.RuntimeResume == store.MovePending {
			return moveInProgress(move)
		}
	}
	return nil
}

func preparedMoveTarget(move *store.SessionMove) bool {
	return move.Role == store.MoveRoleTarget && (move.Phase == store.MovePreparing || move.Phase == store.MovePrepared)
}

// GuardSessionMoveWrite serializes mutations owned outside the session manager
// with session move admission, then checks whether the session accepts writes.
func (m *Manager) GuardSessionMoveWrite(ctx context.Context, id string) (context.Context, func(), error) {
	return m.guardMove(ctx, id, moveWrite)
}

func (m *Manager) GuardMonitorMoveWake(ctx context.Context, id string) (context.Context, func(), error) {
	ctx, unlock, err := m.guardMove(ctx, id, moveMonitorWake)
	if moved, ok := errors.AsType[*ErrSessionMoved](err); ok {
		m.logger.Info("session: monitor wake dropped after move", "session_id", id, "move_id", moved.MoveID)
	}
	return ctx, unlock, err
}

// SetPendingMoveStop installs source abort handling before move admission is enabled.
func (m *Manager) SetPendingMoveStop(stop func(context.Context, store.SessionMove) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingMoveStop = stop
}

func (m *Manager) guardUserMoveStop(ctx context.Context, id string) (context.Context, func(), error) {
	if m.moveReader() == nil || ctx == nil {
		return ctx, func() {}, nil
	}
	ctx, unlock, err := m.guardMove(ctx, id, moveStop)
	if err != nil {
		return ctx, nil, err
	}
	if err := m.stopPendingMove(ctx, id); err != nil {
		unlock()
		return ctx, nil, err
	}
	return ctx, unlock, nil
}

func (m *Manager) stopPendingMove(ctx context.Context, id string) error {
	move, err := m.sessionMove(ctx, id)
	if err != nil || move.Role != store.MoveRoleSource || move.Phase != store.MovePending {
		return err
	}
	m.mu.RLock()
	stop := m.pendingMoveStop
	m.mu.RUnlock()
	if stop == nil {
		return ErrSessionMoveInProgress
	}
	return stop(ctx, move)
}

// MoveErrorCode is the public code shared by HTTP, UDS and native tools.
func MoveErrorCode(err error) string {
	if typed, ok := errors.AsType[*MoveError](err); ok {
		return typed.Code
	}
	for _, coded := range []error{ErrMoveConflict, ErrMoveNotFound, ErrMoveCommitted, ErrMoveAborted,
		ErrMoveSourceKeyUnavailable, ErrMoveSourceKeyInvalid, ErrMovePrepareInterrupted, remoteproto.ErrMoveDecisionInvalid} {
		if errors.Is(err, coded) {
			return coded.Error()
		}
	}
	if _, ok := errors.AsType[*ErrMoveWritersChanged](err); ok {
		return moveWritersChangedCode
	}
	if _, ok := errors.AsType[*ErrMoveWriterStopFailed](err); ok {
		return moveWriterStopFailedCode
	}
	if _, ok := errors.AsType[*worktree.ErrMoveBundleTooLarge](err); ok {
		return "move_bundle_too_large"
	}
	if _, ok := errors.AsType[*worktree.ErrMoveBranchDiverged](err); ok {
		return "move_branch_diverged"
	}
	if _, ok := errors.AsType[*worktree.ErrMoveNestedRepoDirty](err); ok {
		return "move_nested_repo_dirty"
	}
	if _, ok := errors.AsType[*worktree.ErrMoveOriginTransportUnsupported](err); ok {
		return "move_origin_transport_unsupported"
	}
	if _, ok := errors.AsType[*worktree.ErrMoveCloneFailed](err); ok {
		return "move_clone_failed"
	}
	for _, refusal := range []error{
		worktree.ErrMoveNotGit, worktree.ErrMoveNoOrigin, worktree.ErrMoveDetachedHead,
		worktree.ErrMoveOperationInProgress, worktree.ErrMoveShallowRepository,
		worktree.ErrMoveLFSUnpushed, worktree.ErrMoveCaptureUnstable,
		worktree.ErrMoveBundlePrerequisiteMissing, worktree.ErrMoveBranchRace,
	} {
		if errors.Is(err, refusal) {
			return refusal.Error()
		}
	}
	if _, ok := errors.AsType[*ErrSessionMoved](err); ok {
		return sessionMovedCode
	}
	if errors.Is(err, ErrSessionMoveInProgress) {
		return "session_move_in_progress"
	}
	return ""
}

type MoveWriteGuard interface {
	GuardSessionMoveWrite(context.Context, string) (context.Context, func(), error)
}

func GuardMoveWrite(ctx context.Context, manager any, id string) (context.Context, func(), error) {
	if guard, ok := manager.(MoveWriteGuard); ok {
		return guard.GuardSessionMoveWrite(ctx, id)
	}
	return ctx, func() {}, nil
}

const moveWriterPrefix = "\x00session-move-writer\x00"

func (m *Manager) lockMoveWriters(ctx context.Context, id string) (func(), error) {
	_, unlock, err := m.acquireConversationOperation(ctx, moveWriterPrefix+id, false)
	return unlock, err
}

func (m *Manager) GuardSessionMoveWriter(ctx context.Context, id string) (context.Context, func(), error) {
	if m.moveReader() == nil {
		return ctx, func() {}, nil
	}
	move, err := m.sessionMove(ctx, id)
	if err != nil {
		return ctx, nil, err
	}
	if err := checkMoveOperation(&move, moveWriter); err != nil {
		return ctx, nil, err
	}
	release, err := m.lockMoveWriters(ctx, id)
	if err != nil {
		return ctx, nil, err
	}
	move, err = m.sessionMove(ctx, id)
	if err == nil {
		err = checkMoveOperation(&move, moveWriter)
	}
	if err != nil {
		release()
		return ctx, nil, err
	}
	release, err = m.guardAncestorMove(ctx, id, release)
	return ctx, release, err
}

func GuardMoveWriter(ctx context.Context, manager any, id string) (context.Context, func(), error) {
	if writer, ok := manager.(interface {
		GuardSessionMoveWriter(context.Context, string) (context.Context, func(), error)
	}); ok {
		return writer.GuardSessionMoveWriter(ctx, id)
	}
	return ctx, func() {}, nil
}
