package browser

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/monitor"
)

type closedTab struct {
	id, profile, workspace string
	reason                 CloseReason
	cause                  string
	expires                time.Time
}

var errPageCallClosed = errors.New("browser page closed during a call")

// Manager.mu protects each incarnation's calls. A reopen can erase the
// history entry before a canceled driver call returns.
type pageCalls struct {
	closed CloseReason
	active map[<-chan struct{}]context.CancelCauseFunc
}

func (t *liveTab) closeCallsLocked(reason CloseReason) {
	if t == nil || reason == "" || reason == CloseCrashed || reason == CloseRuntimeSwitch {
		return
	}
	t.pageCalls.closed = reason
	for _, cancel := range t.pageCalls.active {
		cancel(errPageCallClosed)
	}
}

// The first cancellation wins. Keep the caller's deadline and cancellation
// independent of the driver's cleanup and the journal write.
func (m *Manager) pageCallContext(ctx context.Context, t *liveTab) (context.Context, func() error) {
	work, cancel := context.WithCancelCause(ctx)
	m.mu.Lock()
	calls := &t.pageCalls
	if calls.closed != "" {
		cancel(errPageCallClosed)
	} else {
		if calls.active == nil {
			calls.active = make(map[<-chan struct{}]context.CancelCauseFunc)
		}
		calls.active[work.Done()] = cancel
	}
	m.mu.Unlock()
	return work, func() error {
		m.mu.Lock()
		delete(calls.active, work.Done())
		reason := calls.closed
		m.mu.Unlock()
		cancel(nil)
		if errors.Is(context.Cause(work), errPageCallClosed) {
			return closedTabError(reason)
		}
		return nil
	}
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

func closedTabError(reason CloseReason) *Error {
	if reason == CloseByUser {
		return &Error{
			Code:    ErrorCodeTabNotFound,
			Reason:  reason,
			Message: "The operator closed this tab. Do not open it again unless the task needs it.",
		}
	}
	return &Error{Code: ErrorCodeTabNotFound, Message: "The browser tab is closed.", Reason: reason}
}

func (m *Manager) wasClosed(a Actor, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeReasonLocked(a, id) != ""
}

func (m *Manager) closeReasonLocked(a Actor, id string) CloseReason {
	return m.closedLocked(a, id).reason
}

func (m *Manager) closedLocked(a Actor, id string) closedTab {
	for _, entry := range slices.Backward(m.recentlyClosed) {
		if entry.id == id && entry.workspace == a.WorkspaceID && entry.profile == a.ProfileID &&
			time.Now().Before(entry.expires) {
			return entry
		}
	}
	return closedTab{}
}

func (m *Manager) missingLocked(a Actor, id string) error {
	entry := m.closedLocked(a, id)
	if entry.reason == "" {
		return missingTab()
	}
	err := closedTabError(entry.reason)
	err.Cause = entry.cause
	return err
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
	localOperator := m.isLocalOperator(ctx, a)
	if err := m.lockPage(ctx, a, id); err != nil {
		return TabSnapshot{}, err
	}
	if m.closed || m.removing[a.WorkspaceID] != "" {
		m.mu.Unlock()
		return TabSnapshot{}, missingTab()
	}
	if t := m.tabs[id]; t != nil && t.same(a) {
		if !t.ready && t.attaching != nil && localOperator {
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
			if view.Runtime == RuntimeHeadless {
				view.Stream = t.hub.stats(time.Now())
			}
			return m.labelTab(ctx, a, &view), nil
		}
	}
	dormant, found := m.dormant[id]
	if !found || !dormant.listed(a) {
		err := m.missingLocked(a, id)
		m.mu.Unlock()
		return TabSnapshot{}, err
	}
	m.mu.Unlock()
	return m.wakeTab(ctx, a, id, &dormant)
}

func (m *Manager) wakeTab(ctx context.Context, a Actor, id string, d *dormantTab) (TabSnapshot, error) {
	a.LoopRunID = d.loopRunID
	return m.open(ctx, a, id, d.request, true)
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

func (m *Manager) checkpointForClose(
	ctx context.Context, t *liveTab, reason CloseReason, removing bool,
) (rolledBack bool, err error) {
	// A removed workspace has no position to restore. Its shared cookies still need a checkpoint.
	if removing || t.profile.Ephemeral || reason != "" && reason != CloseByUser {
		return false, nil
	}
	if reason == "" {
		t.saveScroll(ctx)
	} else {
		t.refreshHistory(ctx, t.snapshot().NavigationID)
	}
	err = m.persist(ctx, t, saveDisplay)
	if errors.Is(err, sql.ErrNoRows) {
		// Another writer already retired this life. Never recreate it on shutdown.
		return false, nil
	}
	return err != nil && reason != "" && m.afterCheckpointFailure(t, reason) == "", err
}

// The caller owns the current tab. closeTabAsLocked releases Manager.mu.
func (m *Manager) closeTabAsLocked(ctx context.Context, t *liveTab, a Actor, reason CloseReason) error {
	t.ready = false
	t.closing = true
	children := m.popupChildrenLocked(t)
	removing := reason == "" && m.removing[t.owner.WorkspaceID] != ""
	m.mu.Unlock()
	rolledBack, checkpointErr := m.checkpointForClose(ctx, t, reason, removing)
	if rolledBack {
		return checkpointErr
	}
	if reason != "" && !t.profile.Ephemeral {
		started := time.Now()
		err := m.closeStoredLife(ctx, t.owner, t.id, t.snapshot().Life, reason)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.recordFailedClose(ctx, a, reason, started, err)
			reason = m.afterCheckpointFailure(t, reason)
			if reason == "" {
				return err
			}
			checkpointErr = err
		} else if reason != CloseProfileCleared {
			release, err := m.holdLastCheckpoint(ctx, t)
			switch {
			case err != nil:
				checkpointErr = err
			case len(children) > 0:
				release()
			default:
				defer release()
			}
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
	if m.tabs[t.id] == t {
		delete(m.tabs, t.id)
	}
	m.rememberCloseLocked(t.owner, t.id, reason)
	if reason == CloseCrashed {
		m.recentlyClosed[len(m.recentlyClosed)-1].cause = t.closeCause
	}
	t.closeCallsLocked(reason)
	m.mu.Unlock()
	t.watches.send(monitor.BrowserEvent{Condition: monitor.ReasonBrowserClosed, CloseReason: string(reason)})
	view := t.snapshot()
	if reason != "" {
		m.notifyClosed(ctx, a, &view, reason)
	}
	if err := m.journalClose(ctx, t, a, &view, reason); err != nil {
		recordErr = err
	}
	if err := errors.Join(childErr, checkpointErr, m.closeLogin(ctx, t, reason != ""), t.stop(ctx)); err != nil {
		return err
	}
	return recordErr
}

func (m *Manager) journalClose(
	ctx context.Context, t *liveTab, a Actor, view *TabSnapshot, reason CloseReason,
) error {
	if reason == "" || t.profile.Ephemeral || m.cfg.Journal == nil {
		return nil
	}
	a.LoopRunID = t.owner.LoopRunID
	m.mu.Lock()
	cause := t.closeCause
	m.mu.Unlock()
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return m.recordCloseCause(save, a, view, t.values, reason, cause)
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
