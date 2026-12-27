package browser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

func (m *Manager) Close(ctx context.Context, a Actor, id string) error {
	_, err := m.CloseLife(ctx, a, id, 0)
	return err
}

type closeTarget struct {
	tab                                *liveTab
	view                               TabSnapshot
	ready, opening, private, unloading bool
}

func (m *Manager) closeTargetLocked(ctx context.Context, a Actor, id string) (closeTarget, error) {
	if m.closed || m.removing[a.WorkspaceID] != "" {
		return closeTarget{}, missingTab()
	}
	var target closeTarget
	t := m.tabs[id]
	d, saved := m.dormant[id]
	switch {
	case t != nil && t.same(a):
		target.tab, target.ready, target.opening, target.private = t, t.ready, t.opening, t.profile.Ephemeral
		if t.opening {
			if saved && d.listed(a) {
				target.view = d.snapshot(id, m.isLocalOperator(ctx, a))
			} else {
				target.view = openingCloseView(t)
			}
		} else {
			target.view = t.viewLocked(ctx, a)
		}
	case saved && d.listed(a):
		target.view = d.snapshot(id, m.isLocalOperator(ctx, a))
		target.private = d.request.Ephemeral
	default:
		return target, nil
	}
	target.view.WorkspaceID = a.WorkspaceID
	if a.Kind == ActorApp && !ownsOrigin(a, target.view.Origin) {
		return closeTarget{}, missingTab()
	}
	if t != nil && !target.opening && !canCloseTab(a, target.view.Control.Owner) {
		return closeTarget{}, denied()
	}
	return target, nil
}

// The driver writes the selected runtime and its reason during attach.
// Read only the requested runtime and the fields protected by the page lock.
func openingCloseView(t *liveTab) TabSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := &t.info
	return TabSnapshot{
		TabID: t.id, Life: v.Life, Origin: v.Origin, BrowserProfile: t.profile.BrowserProfile,
		Runtime: t.requestedRuntime, URL: v.URL, Viewport: v.Viewport, Zoom: v.Zoom, ColorScheme: v.ColorScheme,
		HomeSessionID: v.HomeSessionID, Group: v.Group, Position: v.Position, Pinned: v.Pinned,
		Muted: v.Muted, OpenerTabID: v.OpenerTabID, VaultTainted: v.VaultTainted,
	}
}

type closeMode uint8

const (
	closeSingle closeMode = iota
	closeBatch
	closeWindow
)

// Wait for any pin that is still saving. The next pin needs Manager.mu to read
// the page, so we can release placements before the desktop receives a request.
func (m *Manager) lockClose(ctx context.Context, a Actor, windowClose bool) error {
	if windowClose {
		if err := m.placements.LockContext(ctx); err != nil {
			return err
		}
		defer m.placements.Unlock()
	}
	return m.lockIndexed(ctx, a)
}

// Explicit close also closes dependent popups. A window must close each child
// on its own merits before the shared driver can leave with its opener.
func (m *Manager) canCloseWithWindowLocked(v *TabSnapshot) bool {
	if t := m.tabs[v.TabID]; t != nil && len(m.popupChildrenLocked(t)) != 0 {
		return false
	}
	return v.HomeSessionID == "" && v.Group.Key == operatorGroup &&
		(v.Origin == nil || v.Origin.CreatorKind == ActorHuman) &&
		!v.Pinned && !v.MonitorPinned && v.Control.LoginReqID == "" &&
		!strings.HasPrefix(v.Control.Owner, "agent:") &&
		len(v.Use.Acting) == 0 && len(v.Use.Waiting) == 0 &&
		(v.Viewer == nil || v.Viewer.CanClose)
}

func (m *Manager) CloseLife(ctx context.Context, a Actor, id string, life int64) (CloseResult, error) {
	return m.closeLife(ctx, a, id, life, nil, closeSingle)
}

func (m *Manager) closeLife(
	ctx context.Context, a Actor, id string, life int64, home *string, mode closeMode,
) (CloseResult, error) {
	out := CloseResult{TabID: id}
	if id == "" || life < 0 {
		return out, invalidAction()
	}
	if err := m.authorize(ctx, a); err != nil {
		return out, err
	}
	if err := m.lockClose(ctx, a, mode == closeWindow); err != nil {
		return out, err
	}
	target, err := m.closeTargetLocked(ctx, a, id)
	if err != nil {
		m.mu.Unlock()
		return out, err
	}
	if target.view.TabID == "" {
		return m.missingCloseLocked(ctx, a, id, mode)
	}
	if life != 0 && life != max(1, target.view.Life) {
		m.mu.Unlock()
		out.Tab = &target.view
		return out, nil
	}
	if home != nil && target.view.HomeSessionID != *home {
		m.mu.Unlock()
		return out, invalidAction()
	}
	if mode == closeWindow && (target.view.PendingDialog != nil || !m.canCloseWithWindowLocked(&target.view)) {
		m.mu.Unlock()
		out.Tab = &target.view
		return out, nil
	}
	if mode != closeBatch {
		if guest := target.interactiveGuest(a); guest != nil {
			return m.requestCloseLocked(ctx, a, &target, guest, mode == closeWindow)
		}
		// Older desktop guests cannot ask about unsaved changes.
		if mode == closeWindow && target.ready && target.view.Runtime == RuntimeDesktop {
			m.mu.Unlock()
			out.Tab = &target.view
			return out, nil
		}
	}
	reason := CloseByAgent
	if a.Kind == ActorHuman {
		reason = CloseByUser
	}
	return m.commitCloseLocked(ctx, a, &target, reason, mode == closeWindow)
}

// A repeated manual close is idempotent. A window can only restore its own close.
func (m *Manager) missingCloseLocked(ctx context.Context, a Actor, id string, mode closeMode) (CloseResult, error) {
	recent := mode != closeWindow && m.closeReasonLocked(a, id) != ""
	m.mu.Unlock()
	out := CloseResult{TabID: id}
	if mode == closeWindow {
		return out, nil
	}
	if recent && a.Kind != ActorApp {
		out.Closed = true
		return out, nil
	}
	return m.closedResult(ctx, a, id)
}

func (m *Manager) closedResult(ctx context.Context, a Actor, id string) (CloseResult, error) {
	out := CloseResult{TabID: id}
	if m.cfg.Database == nil {
		return out, missingTab()
	}
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return out, err
	}
	row, err := db.GetBrowserTab(ctx, a.ProfileID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return out, missingTab()
	}
	if err != nil {
		return out, err
	}
	if !row.Closed || row.ShelvedAt.Valid ||
		a.Kind == ActorApp && (row.CreatorKind != string(a.Kind) || row.CreatorID != a.ID) {
		return out, missingTab()
	}
	out.Closed = true
	return out, nil
}

// A scoped index fence keeps a retry or reopen behind the commit without blocking other workspaces.
func (m *Manager) closeFenceLocked(a Actor) func() {
	key := tabScope{a.ProfileID, a.WorkspaceID}
	index := &tabIndex{active: 1, done: make(chan struct{})}
	m.indexing[key] = index
	return func() {
		index.active--
		if index.active == 0 {
			delete(m.indexing, key)
			close(index.done)
		}
	}
}

// The caller holds Manager.mu. Only the owner of a ready page transfers its driver to cleanup.
func (m *Manager) commitCloseLocked(
	ctx context.Context,
	a Actor,
	target *closeTarget,
	reason CloseReason,
	windowClose bool,
) (CloseResult, error) {
	id := target.view.TabID
	out := CloseResult{TabID: id}
	t := target.tab
	started := time.Now()
	if target.ready {
		t.ready, t.closing = false, true
	}
	release := m.closeFenceLocked(a)
	m.cleanup.Add(1)
	m.mu.Unlock()
	defer m.cleanup.Done()
	stored, applied, err := m.storeClose(ctx, a, target, reason)
	m.mu.Lock()
	release()
	if err != nil || !stored {
		if target.ready && m.tabs[id] == t {
			m.recoverCloseLocked(ctx, t)
		}
		if err == nil {
			current, readErr := m.closeTargetLocked(ctx, a, id)
			m.mu.Unlock()
			if readErr != nil {
				return out, readErr
			}
			if current.view.TabID == "" {
				if windowClose {
					return out, nil
				}
				return m.closedResult(ctx, a, id)
			}
			out.Tab = &current.view
			return out, nil
		}
		m.mu.Unlock()
		if target.ready {
			t.recordFailedClose(ctx, a, reason, started, err)
		}
		return out, err
	}
	var children []*liveTab
	if t != nil {
		if current := m.tabs[id]; current != nil && current.same(a) && (current != t || current.ready) {
			t = current
			target.ready, target.opening = t.ready, t.opening
		}
		m.cancelPageWorkLocked(t, target)
		delete(m.pending, t.pageKey())
		t.closing, t.ready = true, false
		children = m.popupChildrenLocked(t)
		if m.tabs[id] == t {
			delete(m.tabs, id)
		}
	}
	delete(m.dormant, id)
	m.rememberCloseLocked(a, id, reason)
	t.closeCallsLocked(reason)
	m.publishCatalog(CatalogEvent{Kind: catalogRemoved, ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID,
		TabID: id, HomeSessionID: target.view.HomeSessionID, Reason: reason})
	m.mu.Unlock()
	// Only the window that committed this close can restore the page.
	out.Closed = !windowClose || applied
	target.tab = t
	return out, m.finishClose(ctx, a, target, reason, children)
}

func (m *Manager) finishClose(
	ctx context.Context,
	a Actor,
	target *closeTarget,
	reason CloseReason,
	children []*liveTab,
) error {
	t, id := target.tab, target.view.TabID
	var err error
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.cfg.Runtime.CleanupTimeout)
	defer cancel()
	if t != nil {
		t.watches.send(monitor.BrowserEvent{Condition: monitor.ReasonBrowserClosed, CloseReason: string(reason)})
		if target.ready {
			m.tickets.InvalidateTab(a.ProfileID, a.WorkspaceID, t.pageKey())
			if err := m.closeLogin(clean, t, true); err != nil {
				slog.WarnContext(clean, "Cannot finish the browser sign-in.", fieldTabID, id, "error", err)
			}
		}
	}
	if childErr, journalErr := m.closeChildren(clean, children, a, reason); childErr != nil || journalErr != nil {
		slog.WarnContext(
			clean,
			"Cannot close a dependent page.",
			fieldTabID,
			id,
			"error",
			errors.Join(childErr, journalErr),
		)
	}
	if m.cfg.ObserveTab != nil {
		m.cfg.ObserveTab(clean, a, &target.view, reason)
	}
	var values *RedactedValues
	if t != nil && !target.opening {
		values = t.values
		a.LoopRunID = t.owner.LoopRunID
	}
	if !target.private && m.cfg.Journal != nil {
		err = m.recordClose(clean, a, &target.view, values, reason)
	}
	if target.ready {
		m.cleanupClosedTab(clean, t, target.unloading)
	}
	slog.InfoContext(clean, "browser.tab.closed", fieldTabID, id, "reason", reason)
	return err
}

func (m *Manager) storeClose(
	ctx context.Context, a Actor, target *closeTarget, reason CloseReason,
) (stored, applied bool, err error) {
	if target.private {
		return true, true, nil
	}
	if target.ready && target.tab != nil && !target.unloading {
		if err := m.flushHistory(ctx, target.tab); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, false, err
		}
	}
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return false, false, err
	}
	var row workspacedb.BrowserTab
	if target.opening && target.tab.restore == nil {
		tab, err := openingRow(target)
		if err != nil {
			return false, false, err
		}
		row, err = db.CloseOpeningBrowserTab(ctx, tab, string(reason))
		if err != nil {
			return false, false, err
		}
	} else {
		row, err = db.CloseBrowserTabLife(ctx, a.ProfileID, target.view.TabID, max(1, target.view.Life), string(reason))
		if target.ready && errors.Is(err, sql.ErrNoRows) {
			return true, false, nil
		}
		if err != nil {
			return false, false, err
		}
	}
	return row.Closed, row.CloseApplied, nil
}

func openingRow(target *closeTarget) (workspacedb.BrowserTab, error) {
	t, v := target.tab, &target.view
	viewport, err := json.Marshal(v.Viewport)
	if err != nil {
		return workspacedb.BrowserTab{}, err
	}
	row := workspacedb.BrowserTab{
		ID:             v.TabID,
		ProfileID:      t.owner.ProfileID,
		BrowserProfile: v.BrowserProfile,
		CreatorKind:    string(t.owner.Kind),
		CreatorID:      t.owner.ID,
		OwnerLoopRunID: t.owner.LoopRunID,
		Life: max(
			1,
			v.Life,
		),
		LastURL:               v.URL,
		Title:                 v.Title,
		RequestedRuntime:      string(v.Runtime),
		ViewportJSON:          string(viewport),
		Zoom:                  v.Zoom,
		ColorScheme:           v.ColorScheme,
		TaintedSecretRefsJSON: "[]",
		OpenerTabID:           v.OpenerTabID,
	}
	if o := v.Origin; o != nil {
		row.CreatorKind, row.CreatorID, row.OwnerSessionID, row.Background = string(
			o.CreatorKind,
		), o.CreatorID, o.SessionID, o.Background
	}
	row.Autonomous = t.owner.LoopRunID != ""
	row.VaultTainted = v.VaultTainted
	placementOf(t.anchor, v).store(&row)
	return row, nil
}

func (m *Manager) closeStoredLife(ctx context.Context, a Actor, id string, life int64, reason CloseReason) error {
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return err
	}
	row, err := db.CloseBrowserTabLife(ctx, a.ProfileID, id, max(1, life), string(reason))
	if err != nil {
		return err
	}
	if !row.Closed {
		return missingTab()
	}
	return nil
}

func (m *Manager) notifyClosed(ctx context.Context, a Actor, view *TabSnapshot, reason CloseReason) {
	m.publishCatalog(
		CatalogEvent{
			Kind:          catalogRemoved,
			ProfileID:     a.ProfileID,
			WorkspaceID:   a.WorkspaceID,
			TabID:         view.TabID,
			HomeSessionID: view.HomeSessionID,
			Reason:        reason,
		},
	)
	if m.cfg.ObserveTab != nil {
		m.cfg.ObserveTab(ctx, a, view, reason)
	}
}
