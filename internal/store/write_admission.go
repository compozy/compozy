package store

import (
	"container/list"
	"context"
	"database/sql"
	"fmt"
	"sync"
)

type writeAdmission struct {
	mu          sync.Mutex
	background  list.List
	busy        bool
	interactive list.List
	maintenance list.List
	users       int
}

var writeAdmissions = struct {
	sync.Mutex
	byDB map[*sql.DB]*writeAdmission
}{byDB: make(map[*sql.DB]*writeAdmission)}

// Waiting local writers must not reserve pooled connections: the active
// transaction's commit fence may need a separate read connection from that pool.
func registerWriteAdmission(db *sql.DB) (*writeAdmission, func()) {
	writeAdmissions.Lock()
	key := db
	admission := writeAdmissions.byDB[key]
	if admission == nil {
		for candidate, existing := range writeAdmissions.byDB {
			if sameWriteDatabase(candidate, db) {
				key, admission = candidate, existing
				break
			}
		}
	}
	if admission == nil {
		admission = &writeAdmission{}
		writeAdmissions.byDB[key] = admission
	}
	admission.users++
	writeAdmissions.Unlock()
	return admission, func() {
		writeAdmissions.Lock()
		defer writeAdmissions.Unlock()
		admission.users--
		if admission.users == 0 {
			delete(writeAdmissions.byDB, key)
		}
	}
}

// acquire waits for the local transaction owner without reserving a database
// connection or spending the retry budget for actual SQLite BUSY responses.
func (a *writeAdmission) acquire(ctx context.Context, background bool) (func(), error) {
	return a.acquirePriority(ctx, background, false)
}

func (a *writeAdmission) acquireMaintenance(ctx context.Context) (func(), error) {
	return a.acquirePriority(ctx, false, true)
}

func (a *writeAdmission) acquirePriority(ctx context.Context, background, maintenance bool) (func(), error) {
	a.mu.Lock()
	if err := ctx.Err(); err != nil {
		a.mu.Unlock()
		return nil, fmt.Errorf("store: wait for local sqlite writer admission: %w", err)
	}
	if !a.busy {
		a.busy = true
		a.mu.Unlock()
		return a.release, nil
	}
	queue := &a.interactive
	switch {
	case maintenance:
		queue = &a.maintenance
	case background:
		queue = &a.background
	}
	ready := make(chan struct{})
	waiter := queue.PushBack(ready)
	a.mu.Unlock()

	select {
	case <-ready:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		a.mu.Lock()
		select {
		case <-ready:
			// Cancellation raced with a grant. Pass the reserved slot to the next waiter.
			a.grantNext()
		default:
			queue.Remove(waiter)
		}
		a.mu.Unlock()
		return nil, fmt.Errorf("store: wait for local sqlite writer admission: %w", err)
	}
	return a.release, nil
}

func (a *writeAdmission) release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.grantNext()
}

// Reserve the writer before waking its owner so that a new arrival cannot take its place.
func (a *writeAdmission) grantNext() {
	for _, queue := range []*list.List{&a.maintenance, &a.interactive, &a.background} {
		if waiter := queue.Front(); waiter != nil {
			close(queue.Remove(waiter).(chan struct{}))
			return
		}
	}
	a.busy = false
}

func (a *writeAdmission) interactiveWaiting() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.interactive.Len() > 0 || a.maintenance.Len() > 0
}
