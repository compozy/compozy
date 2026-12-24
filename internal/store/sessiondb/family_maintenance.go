package sessiondb

import (
	"context"
	"errors"
	"sync"
)

// ErrSessionDBInUse reports that maintenance gave way to other work on the same session database.
var ErrSessionDBInUse = errors.New("store: session database is in use")

// retainSessionDBFamily counts one open database, which keeps maintenance away until release.
func retainSessionDBFamily(path string) (release func(), err error) {
	key, err := normalizeSessionDBFamilyLeasePath(path)
	if err != nil {
		return nil, err
	}
	sessionDBFamilyLeaseRegistry.Lock()
	defer sessionDBFamilyLeaseRegistry.Unlock()
	entry := useSessionDBFamilyLocked(key)
	entry.handles++
	return sync.OnceFunc(func() {
		sessionDBFamilyLeaseRegistry.Lock()
		defer sessionDBFamilyLeaseRegistry.Unlock()
		entry.handles--
		dropUnusedSessionDBFamilyLocked(key, entry)
	}), nil
}

// acquireMaintenanceLease takes the lease of a family that nothing in this process uses. It never
// waits. The next use of the family cancels the returned context with ErrSessionDBInUse, and
// then waits only until the lease is released.
func acquireMaintenanceLease(ctx context.Context, path string) (*FamilyLease, context.Context, error) {
	key, err := normalizeSessionDBFamilyLeasePath(path)
	if err != nil {
		return nil, nil, err
	}
	sessionDBFamilyLeaseRegistry.Lock()
	defer sessionDBFamilyLeaseRegistry.Unlock()
	if sessionDBFamilyLeaseRegistry.entries[key] != nil {
		return nil, nil, ErrSessionDBInUse
	}
	held, cancel := context.WithCancelCause(ctx)
	entry := &sessionDBFamilyLeaseEntry{
		token: make(chan struct{}, 1), refs: 1, preempt: func() { cancel(ErrSessionDBInUse) },
	}
	sessionDBFamilyLeaseRegistry.entries[key] = entry
	lease := newFamilyLease(key, entry)
	release := lease.release
	lease.release = func() {
		release()
		cancel(nil)
	}
	return lease, held, nil
}
