package worktree

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"golang.org/x/sync/semaphore"
)

type repositoryLock struct {
	token   chan struct{}
	refs    int
	waiters int
	queued  map[string]struct{}
}

type RepositoryLocks struct {
	mu         sync.Mutex
	entries    map[string]*repositoryLock
	maxWaiters int
}

func NewRepositoryLocks(maxWaiters int) *RepositoryLocks {
	if maxWaiters < 0 {
		maxWaiters = 0
	}
	return &RepositoryLocks{entries: make(map[string]*repositoryLock), maxWaiters: maxWaiters}
}

func (l *RepositoryLocks) Acquire(ctx context.Context, commonDir string) (func(), error) {
	key, err := canonicalLockKey(commonDir)
	if err != nil {
		return nil, err
	}
	entry, waiting, err := l.reserve(key)
	if err != nil {
		return nil, err
	}
	if waiting {
		select {
		case <-ctx.Done():
			l.abandon(key, entry)
			return nil, fmt.Errorf("worktree: wait for repository mutation lock: %w", ctx.Err())
		case <-entry.token:
			l.entered(entry)
		}
	}
	return sync.OnceFunc(func() {
		entry.token <- struct{}{}
		l.release(key, entry)
	}), nil
}

// waitForCheckout requires the caller to hold the canonical repository lock.
// Keep its reference until the caller finishes, including cancellation cleanup.
// Neither resource is held while waiting for the other.
func (l *RepositoryLocks) waitForCheckout(ctx context.Context, commonDir, key string, slots *semaphore.Weighted) error {
	l.mu.Lock()
	entry := l.entries[commonDir]
	l.mu.Unlock()
	if entry == nil {
		return ErrOperationInProgress
	}
	// Only the current token holder reads and writes queued.
	if entry.queued == nil {
		entry.queued = make(map[string]struct{})
	}
	entry.queued[key] = struct{}{}
	defer delete(entry.queued, key)
	for {
		entry.token <- struct{}{}
		err := slots.Acquire(ctx, 1)
		if err == nil {
			select {
			case <-entry.token:
				return nil
			default:
				slots.Release(1)
			}
		}
		// Resume the existing mutation even when new waiters cannot enter.
		<-entry.token
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if slots.TryAcquire(1) {
			return nil
		}
	}
}

// checkoutQueued distinguishes a suspended creation from an interrupted one.
// The caller holds the repository token.
func (l *RepositoryLocks) checkoutQueued(commonDir string, item Worktree) bool {
	l.mu.Lock()
	entry := l.entries[commonDir]
	l.mu.Unlock()
	if entry == nil {
		return false
	}
	_, queued := entry.queued[createOperationKey(item.WorkspaceID, item.ID)]
	return queued
}

func (l *RepositoryLocks) reserve(key string) (*repositoryLock, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.entries[key]
	if entry == nil {
		entry = &repositoryLock{token: make(chan struct{}, 1)}
		entry.token <- struct{}{}
		l.entries[key] = entry
	}
	entry.refs++
	select {
	case <-entry.token:
		return entry, false, nil
	default:
		if entry.waiters >= l.maxWaiters {
			entry.refs--
			return nil, false, ErrOperationInProgress
		}
		entry.waiters++
		return entry, true, nil
	}
}

func (l *RepositoryLocks) entered(entry *repositoryLock) {
	l.mu.Lock()
	entry.waiters--
	l.mu.Unlock()
}

func (l *RepositoryLocks) abandon(key string, entry *repositoryLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry.waiters--
	entry.refs--
	l.prune(key, entry)
}

func (l *RepositoryLocks) release(key string, entry *repositoryLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry.refs--
	l.prune(key, entry)
}

func (l *RepositoryLocks) prune(key string, entry *repositoryLock) {
	if entry.refs == 0 && entry.waiters == 0 {
		delete(l.entries, key)
	}
}

func canonicalLockKey(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("worktree: resolve repository lock path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("worktree: canonicalize repository lock path: %w", err)
	}
	return filepath.Clean(resolved), nil
}
