package browser

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

const (
	sleepManual   = "manual"
	sleepIdle     = "idle"
	sleepFinished = "finished"
	sleepLimit    = "limit"
)

type pageUnload struct {
	tab              *liveTab
	done             chan struct{}
	stopping, failed bool
	processDone      <-chan struct{}
}

// A caller joins at most one restore for each sleeping incarnation. Pin
// the live page until the dispatch, including its journal write, returns.
func (m *Manager) beginPageCall(ctx context.Context, a Actor, id string) (func(), error) {
	if err := m.authorize(ctx, a); err != nil {
		return nil, err
	}
	for {
		if err := m.lockPage(ctx, a, id); err != nil {
			return nil, err
		}
		t := m.tabs[id]
		if t != nil && t.same(a) && t.ready {
			t.calls++
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				t.calls--
				m.mu.Unlock()
			}, nil
		}
		if t != nil && t.same(a) && t.opening && t.restore != nil {
			m.mu.Unlock()
			if err := t.restore.wait(ctx); err != nil {
				return nil, err
			}
			continue
		}
		saved := t == nil && m.dormant[id].listed(a)
		m.mu.Unlock()
		if !saved {
			return func() {}, nil
		}
		if _, err := m.Get(ctx, a, id); err != nil {
			return nil, err
		}
	}
}

func (m *Manager) Sleep(ctx context.Context, a Actor, id string) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[id]
	if t == nil || !t.same(a) {
		if m.dormant[id].listed(a) {
			return nil
		}
		return m.missingLocked(a, id)
	}
	now := time.Now()
	if t.profile.Ephemeral || !m.canSleepLocked(t, now) {
		return nil
	}
	if _, dependent := t.driver.(*popupPage); dependent {
		return nil
	}
	return m.unloadLocked(ctx, t, sleepManual, now)
}

// The stored close owns the row. A pending unload still owns cleanup and
// the final cookie checkpoint, even if the close removes the tab first.
func (m *Manager) cancelPageWorkLocked(t *liveTab, target *closeTarget) {
	if t.restore != nil {
		t.restore.cancel()
	}
	if m.unloads[t.pageKey()] != nil {
		target.unloading = true
	}
}

func (m *Manager) stoppingLocked(t *liveTab) bool {
	u := m.unloads[t.pageKey()]
	return u != nil && u.stopping
}

func (m *Manager) canSleepLocked(t *liveTab, now time.Time) bool {
	return m.unloads[t.pageKey()] == nil && !m.sleepBlockedLocked(t, now)
}

func (m *Manager) sleepBlockedLocked(t *liveTab, now time.Time) bool {
	if m.closed || !t.ready || t.closing || m.removing[t.owner.WorkspaceID] != "" ||
		t.calls != 0 || t.watches.pinned() || t.loopClose != "" {
		return true
	}
	for _, use := range t.agents {
		if use.calls != 0 || use.waits != 0 {
			return true
		}
	}
	if len(m.popupChildrenLocked(t)) > 0 {
		return true
	}
	return t.mediaBusy() || t.hub.hasPendingTicket(now) || t.control.busyForSleep()
}

func (t *liveTab) mediaBusy() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.media.closeRequest != nil || t.info.Audible || t.info.PendingDialog != nil ||
		len(t.info.PendingFileChoosers) > 0 ||
		t.media.chooser != nil || t.media.transfers != nil || t.media.authRequest != "" || t.media.answering != nil
}

func (c *SessionControl) busyForSleep() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sleepHeldLocked() || c.state.Owner != Unclaimed || c.state.Draining || c.state.LoginReqID != "" ||
		c.state.Annotating || c.state.DevTools || len(c.queue) > 0
}

// The caller holds Manager.mu on entry and on return. Keep the old page
// listed until the driver stops. A close may remove it at any point.
func (m *Manager) unloadLocked(ctx context.Context, t *liveTab, cause string, now time.Time) error {
	u := &pageUnload{tab: t, done: make(chan struct{})}
	m.unloads[t.pageKey()] = u
	m.cleanup.Add(1)
	defer m.cleanup.Done()
	defer close(u.done)
	m.mu.Unlock()
	release, err := m.prepareSleep(ctx, t)
	m.mu.Lock()
	if release != nil {
		defer release()
	}
	// If a close started during the save, its commit decides whether the
	// page must stop. A failed close restores the previous ready state.
	if index := m.indexing[tabScope{t.owner.ProfileID, t.owner.WorkspaceID}]; index != nil && t.closing {
		m.mu.Unlock()
		<-index.done
		m.mu.Lock()
	}
	current := m.tabs[t.id] == t
	canceled := cause != sleepLimit && cause != sleepManual && t.due(now, m.liveConfig()) != cause
	if current && (err != nil || ctx.Err() != nil || canceled || m.sleepBlockedLocked(t, now)) {
		delete(m.unloads, t.pageKey())
		if errors.Is(err, errPageInUse) {
			return ctx.Err()
		}
		return errors.Join(err, ctx.Err())
	}
	u.stopping = true
	m.mu.Unlock()
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeSwitchCleanupTimeout)
	m.tickets.InvalidateTab(t.owner.ProfileID, t.owner.WorkspaceID, t.pageKey())
	if current {
		m.dropLogin(t)
	} else {
		err = errors.Join(err, m.closeLogin(stop, t, true))
	}
	stopErr := t.stop(stop)
	cancel()
	m.mu.Lock()
	if t.driverCloseErr == nil {
		delete(m.unloads, t.pageKey())
	} else {
		u.failed = true
		u.processDone = t.failedCloseProcess()
	}
	if m.tabs[t.id] == t {
		saved := t.sleepingTab()
		delete(m.tabs, t.id)
		m.dormant[t.id] = saved
		m.publishCatalog(catalogUpsert(t.owner, t.id, saved.request.placement.home))
		slog.InfoContext(ctx, "browser.tab.slept", fieldTabID, t.id, "cause", cause)
	}
	return errors.Join(err, stopErr)
}

func (m *Manager) prepareSleep(ctx context.Context, t *liveTab) (func(), error) {
	if err := t.prepareUnload(ctx); err != nil {
		return nil, err
	}
	release, err := m.holdLastCheckpoint(ctx, t)
	if err != nil {
		return nil, err
	}
	t.saveScroll(ctx)
	return release, m.persist(ctx, t, saveDisplay)
}

func (t *liveTab) sleepingTab() dormantTab {
	view, failed := t.restoreState()
	return dormantTab{
		activity: t.activity, workspace: t.owner.WorkspaceID, profile: t.owner.ProfileID,
		loopRunID: t.owner.LoopRunID, title: t.values.Scrub(view.Title), tainted: view.VaultTainted,
		publicURL: dormantPublicURL(view.URL, failed),
		request: OpenRequest{
			position: t.savedPosition(),
			origin:   *view.Origin, placement: placementOf(t.anchor, &view), fromPage: t.incarnation,
			BrowserProfile: view.BrowserProfile, URL: view.URL, Runtime: t.requestedRuntime,
			Ephemeral: t.profile.Ephemeral,
			Viewport:  view.Viewport, zoom: view.Zoom, colorScheme: view.ColorScheme,
		},
	}
}
