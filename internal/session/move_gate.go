package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/compozy/compozy/internal/store"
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
)

const moveAdmissionPrefix = "\x00session-move\x00"

func (m *Manager) moveReader() store.SessionMoveReader {
	if m == nil {
		return nil
	}
	if reader, ok := m.sessionCatalog.(store.SessionMoveReader); ok {
		return reader
	}
	reader, _ := m.creationStore.(store.SessionMoveReader)
	return reader
}

func (m *Manager) sessionMove(ctx context.Context, id string) (store.SessionMove, error) {
	if reader := m.moveReader(); reader != nil {
		move, _, err := reader.LatestSessionMove(ctx, strings.TrimSpace(id))
		return move, err
	}
	return store.SessionMove{}, nil
}

type moveAdmissionContextKey struct{}

type moveAdmissionLease struct {
	sessionID string
	parent    *moveAdmissionLease
	active    atomic.Bool
}

func (m *Manager) lockMoveAdmission(ctx context.Context, id string, immediate bool) (context.Context, func(), error) {
	id = strings.TrimSpace(id)
	parent, _ := ctx.Value(moveAdmissionContextKey{}).(*moveAdmissionLease)
	for lease := parent; lease != nil; lease = lease.parent {
		if lease.sessionID == id && lease.active.Load() {
			return ctx, func() {}, nil
		}
	}
	_, unlock, err := m.acquireConversationOperation(ctx, moveAdmissionPrefix+id, immediate)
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
	ctx, unlock, err := m.lockMoveAdmission(ctx, id, operation == moveQueuedTurn)
	if err != nil {
		return ctx, nil, err
	}
	move, err := m.sessionMove(ctx, id)
	if err == nil {
		err = checkMoveOperation(&move, operation)
	}
	if err != nil {
		unlock()
		return ctx, nil, err
	}
	return ctx, unlock, nil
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
			return &ErrSessionMoved{MoveID: move.MoveID, Computer: cmp.Or(move.TargetComputerName, move.TargetComputerID)}
		}
	case store.MovePending:
		switch operation {
		case moveHumanPrompt, moveMonitorWake, moveQueuedTurn, moveRestart, moveStop:
			return nil
		default:
			return moveInProgress(move)
		}
	case store.MoveFreezing, store.MoveExporting:
		return moveInProgress(move)
	case store.MoveAborted:
		if operation == moveMonitorWake && move.RuntimeResume == "pending" {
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
	if _, ok := errors.AsType[*ErrSessionMoved](err); ok {
		return "session_moved"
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
