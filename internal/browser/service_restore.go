package browser

import (
	"context"
	"time"
)

type tabScope struct{ profile, workspace string }

type tabIndex struct {
	active int
	done   chan struct{}
}

// Do not expose a partial workspace index while the saved layout is loading.
func (m *Manager) beginIndex(a Actor) func() {
	key := tabScope{a.ProfileID, a.WorkspaceID}
	m.mu.Lock()
	index := m.indexing[key]
	if index == nil {
		index = &tabIndex{done: make(chan struct{})}
		m.indexing[key] = index
	}
	index.active++
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		index.active--
		if index.active == 0 {
			delete(m.indexing, key)
			close(index.done)
		}
	}
}

// lockIndexed returns with Manager.mu held on success. The layout reader needs
// that lock in RestorableTabs, so release it before waiting for the index.
func (m *Manager) lockIndexed(ctx context.Context, a Actor) error {
	for {
		m.mu.Lock()
		index := m.indexing[tabScope{a.ProfileID, a.WorkspaceID}]
		if index == nil {
			return nil
		}
		m.mu.Unlock()
		select {
		case <-index.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// lockPage returns with Manager.mu held. A page that is unloading still
// belongs to its old incarnation until the driver has stopped.
func (m *Manager) lockPage(ctx context.Context, a Actor, id string) error {
	for {
		if err := m.lockIndexed(ctx, a); err != nil {
			return err
		}
		t := m.tabs[id]
		if t == nil || !t.same(a) {
			return nil
		}
		u := m.unloads[t.pageKey()]
		if u == nil {
			return nil
		}
		m.mu.Unlock()
		select {
		case <-u.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type tabRestore struct {
	cancel context.CancelFunc
	from   uint64
	done   chan struct{}
	err    error
}

// Register the worker before releasing the reservation lock. Each caller can
// leave independently. Only close, shutdown or the deadline stops the wake.
func (m *Manager) startRestoreLocked(ctx context.Context, t *liveTab, r OpenRequest) {
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	wake := t.restore
	wake.cancel = cancel
	m.cleanup.Go(func() {
		defer cancel()
		defer close(wake.done)
		_, wake.err = m.openReserved(work, t, r)
	})
}

func (r *tabRestore) wait(ctx context.Context) error {
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) existingView(ctx context.Context, a Actor, t *liveTab) (TabSnapshot, error) {
	if t.restore != nil {
		if err := t.restore.wait(ctx); err != nil {
			return TabSnapshot{}, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tabs[t.id] != t || !t.ready {
		return TabSnapshot{}, m.missingLocked(a, t.id)
	}
	return t.viewLocked(ctx, a), nil
}

// A saved window can reconnect before its detail GET starts or while it opens the page.
func (m *Manager) restoreForViewer(ctx context.Context, a Actor, b AttachBinding) error {
	if err := m.lockPage(ctx, a, b.TabID); err != nil {
		return err
	}
	t := m.tabs[b.TabID]
	d, saved := m.dormant[b.TabID]
	m.mu.Unlock()
	if t != nil {
		if t.same(a) && t.restore != nil {
			if err := t.restore.wait(ctx); err != nil {
				return err
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.tabs[b.TabID] != t || !t.ready {
				return missingTab()
			}
			return nil
		}
		return nil
	}
	if !saved || !d.listed(a) || (!d.request.Reveal && (d.request.fromPage == 0 || d.relayLost)) ||
		!m.isLocalOperator(ctx, a) ||
		b.ProfileID != a.ProfileID || b.WorkspaceID != a.WorkspaceID || b.Mode != AttachOperate && b.Mode != AttachRead {
		return nil
	}
	a.LoopRunID = d.loopRunID
	_, err := m.open(ctx, a, b.TabID, d.request, true)
	return err
}

// The hub lock covers the transition from an unclaimed ticket to an attached viewer.
func (h *StreamHub) hasPendingTicket(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tickets.mu.Lock()
	defer h.tickets.mu.Unlock()
	for _, ticket := range h.tickets.tickets {
		b := ticket.Binding
		if ticket.incarnation == h.incarnation && b.TabID == h.tabID && b.ProfileID == h.profileID &&
			b.WorkspaceID == h.workspaceID &&
			now.Before(ticket.ExpiresAt) {
			return true
		}
	}
	return false
}

// A candidate for a runtime switch can receive events before the lease
// transfer. Reject callbacks from any previous guest after that transfer.
func (m *Manager) currentPage(t *liveTab) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.tabs[t.id]
	if m.closed || current == nil || current.closing || m.stoppingLocked(t) {
		return false
	}
	return current == t ||
		current.incarnation == t.switchSource && current.attaching != nil && current.attachingPage == t.incarnation
}

func (t *liveTab) newHub() *StreamHub {
	// A new page of the same tab must never issue a previous snapshot ref.
	t.control.refs.next = &t.manager.nextRef
	h := NewStreamHub(t.owner.ProfileID, t.owner.WorkspaceID, t.id, t.manager.tickets, t.control)
	h.incarnation = t.incarnation
	return h
}
