package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

var errConversationOperationReentrant = errors.New("session: conversation operation cannot acquire its own lock")

const deriveConversationLockWait = 500 * time.Millisecond

func (m *Manager) lockDeriveConversation(ctx context.Context, sessionID string) (func(), error) {
	lockCtx, cancel := context.WithTimeoutCause(ctx, deriveConversationLockWait, ErrDeriveSourceBusy)
	defer cancel()
	_, release, err := m.lockConversationOperation(lockCtx, sessionID)
	if lockCtx.Err() != nil {
		if release != nil {
			release()
		}
		return nil, context.Cause(lockCtx)
	}
	return release, err
}

type conversationOperationOwners map[string]struct{}

type conversationOperationLock struct {
	token chan struct{}
	refs  int
}

func (m *Manager) lockConversationOperation(
	ctx context.Context,
	sessionID string,
) (context.Context, func(), error) {
	target := strings.TrimSpace(sessionID)
	if owners, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners); ok {
		for owned := range owners {
			if target < owned {
				// A newly discovered member can join immediately, but cannot invert a lock wait.
				return m.tryLockConversationOperation(ctx, target)
			}
		}
	}
	return m.acquireConversationOperation(ctx, target, false)
}

// The manager acquires spawnMu before conversation locks, then laterOpMu and lifecycleMu when needed.
// Conversation keys, including profile move keys, follow lexical order. A lower key may only be probed.
// Release conversationOperationMu before waiting for a key. Keep m.mu, laterMu and the start/resume
// registry mutexes inside these gates. Release those mutexes before waiting for any gate.
// A family can probe spawnMu without waiting. If busy, release the family before waiting and retry.
func (m *Manager) lockConversationOperations(ctx context.Context, ids []string) (context.Context, func(), error) {
	ordered := slices.Clone(ids)
	slices.Sort(ordered)
	unlocks := make([]func(), 0, len(ordered))
	release := func() {
		for _, unlock := range slices.Backward(unlocks) {
			unlock()
		}
	}
	for _, id := range slices.Compact(ordered) {
		if ownsConversationOperation(ctx, id) {
			continue
		}
		lockedCtx, unlock, err := m.lockConversationOperation(ctx, id)
		if err != nil {
			release()
			return nil, nil, err
		}
		ctx = lockedCtx
		unlocks = append(unlocks, unlock)
	}
	return ctx, release, nil
}

func (m *Manager) tryLockConversationOperation(ctx context.Context, sessionID string) (context.Context, func(), error) {
	return m.acquireConversationOperation(ctx, sessionID, true)
}

func (m *Manager) acquireConversationOperation(
	ctx context.Context,
	sessionID string,
	immediate bool,
) (context.Context, func(), error) {
	target := strings.TrimSpace(sessionID)
	if owners, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners); ok {
		if _, owned := owners[target]; owned {
			return nil, nil, fmt.Errorf("%w: %s", errConversationOperationReentrant, target)
		}
	}
	m.conversationOperationMu.Lock()
	if m.conversationOperationLocks == nil {
		m.conversationOperationLocks = make(map[string]*conversationOperationLock)
	}
	lock := m.conversationOperationLocks[target]
	if lock == nil {
		lock = &conversationOperationLock{token: make(chan struct{}, 1)}
		lock.token <- struct{}{}
		m.conversationOperationLocks[target] = lock
	}
	lock.refs++
	m.conversationOperationMu.Unlock()

	if immediate {
		select {
		case <-lock.token:
		default:
			m.releaseConversationOperationRef(target, lock)
			return nil, nil, ErrPromptInProgress
		}
	} else {
		select {
		case <-lock.token:
		case <-ctx.Done():
			m.releaseConversationOperationRef(target, lock)
			return nil, nil, fmt.Errorf("session: wait for conversation operation %q: %w", target, ctx.Err())
		}
	}
	owners := addConversationOperationOwner(ctx, target)
	operationCtx := context.WithValue(ctx, conversationOperationOwnersContextKey{}, owners)
	return operationCtx, func() {
		lock.token <- struct{}{}
		m.releaseConversationOperationRef(target, lock)
	}, nil
}

type conversationOperationOwnersContextKey struct{}

func ownsConversationOperation(ctx context.Context, target string) bool {
	if ctx == nil {
		return false
	}
	owners, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners)
	if !ok {
		return false
	}
	_, owned := owners[strings.TrimSpace(target)]
	return owned
}

func addConversationOperationOwner(ctx context.Context, target string) conversationOperationOwners {
	owners := make(conversationOperationOwners)
	if current, ok := ctx.Value(conversationOperationOwnersContextKey{}).(conversationOperationOwners); ok {
		for sessionID := range current {
			owners[sessionID] = struct{}{}
		}
	}
	owners[target] = struct{}{}
	return owners
}

func (m *Manager) releaseConversationOperationRef(target string, lock *conversationOperationLock) {
	m.conversationOperationMu.Lock()
	lock.refs--
	if lock.refs == 0 && m.conversationOperationLocks[target] == lock {
		delete(m.conversationOperationLocks, target)
	}
	m.conversationOperationMu.Unlock()
}
