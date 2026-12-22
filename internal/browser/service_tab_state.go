package browser

import (
	"context"
	"errors"
	"slices"
	"time"
)

type closedTab struct {
	id, profile, workspace string
	reason                 CloseReason
	expires                time.Time
}

// The manager lock protects the bounded history. Never retain a URL, title or actor ID.
func (m *Manager) rememberCloseLocked(a Actor, id string, reason CloseReason) {
	if reason == "" {
		return
	}
	const capacity = 256
	now := time.Now()
	for len(m.recentlyClosed) > 0 && (len(m.recentlyClosed) >= capacity || !now.Before(m.recentlyClosed[0].expires)) {
		m.recentlyClosed = m.recentlyClosed[1:]
	}
	m.recentlyClosed = append(m.recentlyClosed, closedTab{
		id: id, profile: a.ProfileID, workspace: a.WorkspaceID, reason: reason, expires: now.Add(10 * time.Minute),
	})
}

func closedTabError(reason CloseReason) error {
	return &Error{Code: ErrorCodeTabNotFound, Message: "The browser tab is closed.", Reason: reason}
}

func (m *Manager) wasClosed(a Actor, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeReasonLocked(a, id) != ""
}

func (m *Manager) closeReasonLocked(a Actor, id string) CloseReason {
	for _, entry := range slices.Backward(m.recentlyClosed) {
		if entry.id == id && entry.workspace == a.WorkspaceID && entry.profile == a.ProfileID &&
			time.Now().Before(entry.expires) {
			return entry.reason
		}
	}
	return ""
}

func (m *Manager) missingLocked(a Actor, id string) error {
	if reason := m.closeReasonLocked(a, id); reason != "" {
		return closedTabError(reason)
	}
	return missingTab()
}

func canCloseTab(a Actor, owner string) bool {
	return a.Kind == ActorHuman || owner == Unclaimed || owner == a.OwnerKey()
}

func (m *Manager) isLocalOperator(ctx context.Context, a Actor) bool {
	remote := m.cfg.Runtime.Remote
	return a.Kind == ActorHuman && a.IsOperator && (remote == nil || !remote(ctx))
}

// Call with Manager.mu held. Viewer permissions must never enter the shared snapshot.
func (t *liveTab) viewLocked(ctx context.Context, a Actor) TabSnapshot {
	out := t.snapshotForViewer(t.ready && t.manager.isLocalOperator(ctx, a))
	if out.Origin != nil {
		origin := *out.Origin
		out.Origin = &origin
	}
	out.Use = t.useLocked()
	out.LastActivityAt = t.activity
	out.MonitorPinned = t.watches.pinned()
	out.State = tabReady
	out.Viewer = &TabViewer{}
	if !t.ready {
		out.State = "switching"
		if t.closing {
			out.State = "closing"
		}
		out.Control.Draining = true
		return out
	}
	c := t.control
	c.mu.Lock()
	defer c.mu.Unlock()
	out.Control = c.state
	driving := c.owns(a)
	canDrive := !c.state.Draining && !c.state.DevTools && !c.state.Annotating &&
		(driving || c.state.Owner == Unclaimed || a.Kind == ActorHuman && c.owner.Kind == ActorAgent)
	out.Viewer = &TabViewer{
		Driving: driving, CanDrive: canDrive && (a.Kind == ActorHuman || a.Kind == ActorAgent),
		CanClose: canCloseTab(a, c.state.Owner),
	}
	return out
}

func (m *Manager) Get(ctx context.Context, a Actor, id string) (TabSnapshot, error) {
	if err := m.authorize(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	remote := m.cfg.Runtime.Remote != nil && m.cfg.Runtime.Remote(ctx)
	if err := m.lockIndexed(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	if m.closed || m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return TabSnapshot{}, missingTab()
	}
	if t := m.tabs[id]; t != nil && t.same(a) {
		if !t.ready && t.attaching != nil && a.Kind == ActorHuman && a.IsOperator && !remote {
			view := *t.attaching
			view.State = "attaching"
			if !t.opening {
				view.State = "switching"
			}
			view.Viewer = &TabViewer{}
			m.mu.Unlock()
			return view, nil
		}
		if t.opening && t.restore != nil {
			m.mu.Unlock()
			view, err := m.existingView(ctx, a, t)
			if err != nil {
				return TabSnapshot{}, err
			}
			return m.labelTab(ctx, a, &view), nil
		}
		if !t.opening {
			view := t.viewLocked(ctx, a)
			m.mu.Unlock()
			return m.labelTab(ctx, a, &view), nil
		}
	}
	dormant, found := m.dormant[id]
	if !found || dormant.workspace != a.WorkspaceID || dormant.profile != a.ProfileID {
		err := m.missingLocked(a, id)
		m.mu.Unlock()
		return TabSnapshot{}, err
	}
	m.mu.Unlock()
	a.LoopRunID = dormant.loopRunID
	return m.open(ctx, a, id, dormant.request, true)
}

func (m *Manager) Close(ctx context.Context, a Actor, id string) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	reason := CloseByAgent
	if a.Kind == ActorHuman {
		reason = CloseByUser
	}
	m.mu.Lock()
	if m.closed || m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return missingTab()
	}
	t := m.tabs[id]
	if d, ok := m.dormant[id]; ok && t == nil && d.listed(a) {
		d.closing = true
		m.dormant[id] = d
		m.mu.Unlock()
		return m.closeDormant(ctx, a, id, d, reason)
	}
	if t == nil || !t.same(a) || t.opening || t.closing {
		err := m.missingLocked(a, id)
		m.mu.Unlock()
		return err
	}
	if !t.ready {
		m.mu.Unlock()
		return failure(
			ErrorCodeProfileRuntimeConflict,
			"Wait until the browser tab is ready. Then close the tab.",
		)
	}
	// Reserve the same tab that passed the permission check. A switch can
	// replace the driver under the same ID as soon as Manager.mu is released.
	if !canCloseTab(a, t.control.Observe().Owner) {
		m.mu.Unlock()
		return denied()
	}
	return m.closeTabAsLocked(ctx, t, a, reason)
}

func (t *liveTab) systemActor() Actor {
	return Actor{Kind: ActorSystem, ID: daemonID, WorkspaceID: t.owner.WorkspaceID, ProfileID: t.owner.ProfileID}
}

func (m *Manager) closeTab(ctx context.Context, t *liveTab, reason CloseReason) error {
	return m.closeTabAs(ctx, t, t.systemActor(), reason)
}

func (m *Manager) closeTabAs(ctx context.Context, t *liveTab, a Actor, reason CloseReason) error {
	m.mu.Lock()
	if m.tabs[t.id] != t || !t.ready {
		m.mu.Unlock()
		return missingTab()
	}
	return m.closeTabAsLocked(ctx, t, a, reason)
}

func (m *Manager) closeTabLocked(ctx context.Context, t *liveTab, reason CloseReason) error {
	return m.closeTabAsLocked(ctx, t, t.systemActor(), reason)
}

// Roll back a failed close only if the tab can still serve its owner.
func (m *Manager) afterCheckpointFailure(t *liveTab, reason CloseReason) CloseReason {
	switch reason {
	case CloseLoopCanceled, CloseLoopEnded, CloseCrashed, CloseByPage, CloseBlocked:
		return reason
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.loopClose != "" {
		return t.loopClose
	}
	t.ready = true
	t.closing = false
	return ""
}

func (m *Manager) popupChildrenLocked(t *liveTab) []*liveTab {
	var children []*liveTab
	for _, candidate := range m.tabs {
		if candidate.ready {
			if p, ok := candidate.driver.(*popupPage); ok && p.opener == t {
				children = append(children, candidate)
			}
		}
	}
	return children
}

func (m *Manager) closeChildren(ctx context.Context, children []*liveTab, a Actor, reason CloseReason) (error, error) {
	var childErr, recordErr error
	for _, child := range children {
		err := m.closeTabAs(ctx, child, a, reason)
		switch {
		case errors.Is(err, errCloseUnrecorded):
			recordErr = errCloseUnrecorded
		case !errors.Is(err, missingTab()):
			childErr = errors.Join(childErr, err)
		}
	}
	return childErr, recordErr
}

// The caller owns the current tab. closeTabAsLocked releases Manager.mu.
func (m *Manager) closeTabAsLocked(ctx context.Context, t *liveTab, a Actor, reason CloseReason) error {
	t.ready = false
	t.closing = true
	children := m.popupChildrenLocked(t)
	removing := reason == "" && m.removing[t.owner.WorkspaceID] != ""
	m.mu.Unlock()
	var checkpointErr error
	if reason == CloseProfileCleared {
		// Never export old cookies into a generation that replaced this tab.
		checkpointErr = m.markClosed(ctx, t.owner, t.id)
	} else if reason != "" && !t.profile.Ephemeral {
		started := time.Now()
		release, err := m.prepareTabClose(ctx, t)
		switch {
		case err != nil:
			t.recordFailedClose(ctx, a, reason, started, err)
			reason = m.afterCheckpointFailure(t, reason)
			if reason == "" {
				return err
			}
			checkpointErr = err
			if reason == CloseLoopCanceled || reason == CloseLoopEnded {
				// The export can exhaust the cleanup deadline. Keep the last saved cookies.
				a = t.systemActor()
				save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				checkpointErr = errors.Join(err, m.markClosed(save, t.owner, t.id))
				cancel()
			}
		case len(children) > 0:
			// Each child needs the same profile gate to close.
			release()
		default:
			defer release()
		}
	}
	childErr, recordErr := m.closeChildren(ctx, children, a, reason)
	if removing {
		// Children share this lease. Check it after they release their own reservations.
		release, err := m.holdLastCheckpoint(ctx, t)
		if err != nil {
			if m.afterCheckpointFailure(t, reason) == "" {
				return errors.Join(err, childErr, recordErr)
			}
			checkpointErr = err
		} else {
			defer release()
		}
	}
	m.mu.Lock()
	delete(m.tabs, t.id)
	m.rememberCloseLocked(t.owner, t.id, reason)
	m.mu.Unlock()
	t.observe("browser_closed", "", 0)
	if reason != "" && !t.profile.Ephemeral && m.cfg.Journal != nil {
		a.LoopRunID = t.owner.LoopRunID
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		view := t.snapshot()
		if err := m.recordClose(save, a, &view, t.values, reason); err != nil {
			recordErr = err
		}
		cancel()
	}
	if err := errors.Join(childErr, checkpointErr, m.closeLogin(ctx, t, reason != ""), t.stop(ctx)); err != nil {
		return err
	}
	return recordErr
}

func (m *Manager) retireMatching(ctx context.Context, match func(*liveTab) bool, reason CloseReason) error {
	m.mu.Lock()
	var tabs []*liveTab
	for _, t := range m.tabs {
		if t.ready && match(t) {
			tabs = append(tabs, t)
		}
	}
	m.mu.Unlock()
	var err error
	for _, t := range tabs {
		// Closing an opener also retires its children from this batch.
		// A viewer can attach while an earlier tab closes.
		m.mu.Lock()
		if m.tabs[t.id] != t || !t.ready || reason == CloseIdle && !match(t) {
			m.mu.Unlock()
			continue
		}
		if closeErr := m.closeTabLocked(ctx, t, reason); !errors.Is(closeErr, missingTab()) {
			err = errors.Join(err, closeErr)
		}
	}
	return err
}
