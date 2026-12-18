package browser

import (
	"context"
	"errors"
	"sync"
	"time"
)

type ProcessKey struct{ ProfileID, WorkspaceID, BrowserProfile string }

func (k ProcessKey) poolKey() ProcessKey {
	if k.BrowserProfile == profileIncognito {
		return ProcessKey{BrowserProfile: profileIncognito}
	}
	return k
}

type IdleTab struct {
	TabID                      string
	Process                    ProcessKey
	LastActivity               time.Time
	Autonomous, Pinned, Viewed bool
}

type BootTab struct {
	TabID, OwnerLoopRunID string
	Autonomous, Windowed  bool
}

// ReapBootRows runs before admitting new tabs. Dormant windows hold no process lease.
func ReapBootRows(
	ctx context.Context,
	rows []BootTab,
	liveRuns map[string]bool,
	markClosed func(context.Context, string) error,
) error {
	var errs []error
	for _, row := range rows {
		if ctx.Err() != nil {
			return errors.Join(append(errs, ctx.Err())...)
		}
		dead := row.OwnerLoopRunID != "" && !liveRuns[row.OwnerLoopRunID]
		if row.Autonomous && (!row.Windowed || dead) {
			if err := markClosed(ctx, row.TabID); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

type IdleCloser interface {
	CloseIdleTab(context.Context, string) error
	CloseIdleProcess(context.Context, ProcessKey) error
}

type processLease struct {
	refs      int
	idleSince time.Time
	closing   bool
}

type IdleReaper struct {
	mu                         sync.Mutex
	tabs                       map[string]IdleTab
	closing                    map[string]bool
	processes                  map[ProcessKey]*processLease
	tabTimeout, processTimeout time.Duration
	closer                     IdleCloser
}

// Zero timeouts disable the respective sweep.
func NewIdleReaper(tabTimeout, processTimeout time.Duration, closer IdleCloser) *IdleReaper {
	return &IdleReaper{
		tabs:           make(map[string]IdleTab),
		closing:        make(map[string]bool),
		processes:      make(map[ProcessKey]*processLease),
		tabTimeout:     tabTimeout,
		processTimeout: processTimeout,
		closer:         closer,
	}
}

// Track reserves the process before use. A tab keeps its lease across activity updates.
func (r *IdleReaper) Track(t IdleTab) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := t.Process.poolKey()
	if r.closing[t.TabID] {
		return failure(ErrorCodeTabNotFound, "The browser tab is closing.")
	}
	if old, ok := r.tabs[t.TabID]; ok {
		if old.Process != t.Process {
			return failure(ErrorCodeProfileImmutable, "The browser profile cannot change.")
		}
	} else {
		p := r.processes[key]
		if p == nil {
			p = &processLease{}
			r.processes[key] = p
		}
		if p.closing {
			return failure(ErrorCodeProcessLimitReached, "The browser process is closing. Retry the request.")
		}
		p.refs++
	}
	r.tabs[t.TabID] = t
	return nil
}

func (r *IdleReaper) Forget(tabID string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tab, ok := r.tabs[tabID]; ok {
		delete(r.tabs, tabID)
		p := r.processes[tab.Process.poolKey()]
		p.refs--
		if p.refs == 0 {
			p.idleSince = now
		}
	}
}

// Sweep claims each resource under lock. The closer runs outside the lock.
// Failed closes retain their lease and can be retried in the next sweep.
func (r *IdleReaper) Sweep(ctx context.Context, now time.Time) error {
	r.mu.Lock()
	ids := make([]string, 0, len(r.tabs))
	for id := range r.tabs {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(append(errs, ctx.Err())...)
		}
		if err := r.reapTab(ctx, id, now); err != nil {
			errs = append(errs, err)
		}
	}
	r.mu.Lock()
	keys := make([]ProcessKey, 0, len(r.processes))
	for key := range r.processes {
		keys = append(keys, key)
	}
	r.mu.Unlock()
	for _, key := range keys {
		if ctx.Err() != nil {
			return errors.Join(append(errs, ctx.Err())...)
		}
		if err := r.reapProcess(ctx, key, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *IdleReaper) reapTab(ctx context.Context, id string, now time.Time) error {
	r.mu.Lock()
	tab := r.tabs[id]
	if r.tabTimeout <= 0 || !tab.Autonomous || tab.Viewed || tab.Pinned || r.closing[id] ||
		now.Sub(tab.LastActivity) < r.tabTimeout {
		r.mu.Unlock()
		return nil
	}
	r.closing[id] = true
	r.mu.Unlock()
	err := r.closer.CloseIdleTab(ctx, id)
	if err == nil {
		r.Forget(id, now)
	}
	r.mu.Lock()
	delete(r.closing, id)
	r.mu.Unlock()
	return err
}

func (r *IdleReaper) reapProcess(ctx context.Context, key ProcessKey, now time.Time) error {
	r.mu.Lock()
	p := r.processes[key]
	if r.processTimeout <= 0 || p == nil || p.refs != 0 || p.closing || now.Sub(p.idleSince) < r.processTimeout {
		r.mu.Unlock()
		return nil
	}
	p.closing = true
	r.mu.Unlock()
	err := r.closer.CloseIdleProcess(ctx, key)
	r.mu.Lock()
	defer r.mu.Unlock()
	p.closing = false
	if err == nil {
		delete(r.processes, key)
	}
	return err
}
