package browser

import (
	"cmp"
	"context"
	"errors"
	"time"
)

type dormantTab struct {
	relayLost          bool
	idleEligible       bool
	activity           time.Time
	title              string
	publicURL          string
	tainted            bool
	closing            bool
	loopRunID          string
	profile, workspace string
	request            OpenRequest
}

func (d dormantTab) listed(a Actor) bool {
	return !d.closing && d.workspace == a.WorkspaceID && d.profile == a.ProfileID
}

func dormantPublicURL(address string, failed bool) string {
	if failed {
		return journalLocation(address, nil)
	}
	return address
}

func (d dormantTab) snapshot(id string, localOperator bool) TabSnapshot {
	r := d.request
	address := d.publicURL
	if d.tainted {
		address, d.title, r.placement.icon = "", "", ""
	} else if localOperator && address != "" {
		address = r.URL
	}
	v := TabSnapshot{
		TabID: id, State: "dormant", Origin: &r.origin, BrowserProfile: r.BrowserProfile,
		URL: address, Title: d.title, Viewport: r.Viewport, Zoom: r.zoom, ColorScheme: r.colorScheme,
		Runtime: cmp.Or(r.Runtime, RuntimeAuto), LastActivityAt: d.activity, VaultTainted: d.tainted,
		Control: ControlState{Owner: Unclaimed}, Viewer: &TabViewer{CanClose: true},
		PendingFileChoosers: []FileChooser{},
	}
	r.placement.apply(&v)
	return v
}

func (m *Manager) closeDormantRun(ctx context.Context, runID string, reason CloseReason) error {
	return m.retireDormant(ctx, reason, func(_ string, d dormantTab) bool { return d.loopRunID == runID })
}

func (m *Manager) sweepDormant(ctx context.Context, now time.Time, idle time.Duration) error {
	// A detached tab has no viewer to renew it. The saved activity survives restarts.
	if idle <= 0 {
		idle = 24 * time.Hour
	}
	return m.retireDormant(ctx, CloseIdle, func(id string, d dormantTab) bool {
		return m.tabs[id] == nil && d.idleEligible && !d.activity.IsZero() && now.Sub(d.activity) >= idle
	})
}

func (m *Manager) retireDormant(ctx context.Context, reason CloseReason, match func(string, dormantTab) bool) error {
	m.mu.Lock()
	pending := make(map[string]dormantTab)
	for id, tab := range m.dormant {
		if !tab.closing && match(id, tab) {
			tab.closing = true
			m.dormant[id] = tab
			pending[id] = tab
		}
	}
	m.mu.Unlock()
	var result error
	for id, tab := range pending {
		result = errors.Join(result, m.closeDormant(ctx, tab.systemActor(), id, tab, reason))
	}
	return result
}

func (d dormantTab) systemActor() Actor {
	return Actor{Kind: ActorSystem, ID: daemonID, WorkspaceID: d.workspace, ProfileID: d.profile}
}

// The caller reserves the row under Manager.mu. Never hold that lock across a database write.
func (m *Manager) closeDormant(ctx context.Context, a Actor, id string, tab dormantTab, reason CloseReason) error {
	var err error
	if !tab.request.Ephemeral {
		err = m.closeStoredLife(ctx, a, id, tab.request.placement.life, reason)
	}
	m.mu.Lock()
	if current, ok := m.dormant[id]; ok && current.closing {
		switch {
		case err == nil:
			delete(m.dormant, id)
			m.rememberCloseLocked(a, id, reason)
		case reason == CloseLoopCanceled || reason == CloseLoopEnded || reason == CloseProfileCleared:
			// Reconciliation retries a retired tab. It must not resume.
			delete(m.dormant, id)
		default:
			current.closing = false
			m.dormant[id] = current
		}
	}
	m.mu.Unlock()
	if err == nil && reason != "" {
		m.notifyClosed(ctx, a, tab.snapshot(id, false), reason)
	}
	if err != nil || tab.request.Ephemeral || m.cfg.Journal == nil {
		return err
	}
	a.LoopRunID = tab.loopRunID
	view := tab.snapshot(id, false)
	return m.recordClose(ctx, a, &view, nil, reason)
}
