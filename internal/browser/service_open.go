package browser

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

type pendingLoopOpen struct {
	runID  string
	reason CloseReason
}

func (m *Manager) reserveLocked(t *liveTab, reuse, restore bool) (*liveTab, error) {
	if reason := m.pendingLoopOpens[t.id].reason; reason != "" {
		return nil, closedTabError(reason)
	}
	if m.closed || m.removing[t.owner.WorkspaceID] != "" {
		return nil, denied()
	}
	if existing := m.tabs[t.id]; existing != nil {
		return reserveExisting(existing, t, restore)
	}
	if restore && !m.canRestoreLocked(t) {
		return nil, missingTab()
	}
	var best *liveTab
	bestRank := 3
	for _, old := range m.tabs {
		if !old.same(t.owner) {
			continue
		}
		if reuse && m.unloads[old.pageKey()] == nil && old.canReuse(t) {
			view := old.snapshotForRestore()
			rank := reuseRank(t.owner, t.info.HomeSessionID, &view)
			if rank < bestRank || rank == bestRank && old.id < best.id {
				best, bestRank = old, rank
			}
		}
	}
	if best != nil {
		return best, nil
	}
	if err := m.capacityLocked(t.owner); err != nil {
		return nil, err
	}
	m.tabs[t.id] = t
	return nil, nil
}

// A restore can join an existing tab with the same owner. The caller holds Manager.mu.
func reserveExisting(existing, t *liveTab, restore bool) (*liveTab, error) {
	if !restore || !existing.same(t.owner) || existing.info.Life != t.info.Life {
		return nil, denied()
	}
	if existing.ready || existing.opening && existing.restore != nil && t.restore != nil &&
		existing.restore.from == t.restore.from {
		return existing, nil
	}
	return nil, failure(ErrorCodeProfileRuntimeConflict, "The tab restore is in progress. Try again.")
}

func (m *Manager) canRestoreLocked(t *liveTab) bool {
	d, ok := m.dormant[t.id]
	if !ok || d.closing {
		return false
	}
	if t.opening && t.restore != nil && t.restore.from != d.request.fromPage {
		return false
	}
	return max(1, d.request.placement.life) == t.info.Life && d.workspace == t.owner.WorkspaceID &&
		d.profile == t.owner.ProfileID
}

func (t *liveTab) canReuse(candidate *liveTab) bool {
	if !t.ready || t.profile != candidate.profile {
		return false
	}
	current := t.snapshotForRestore()
	requested := candidate.info.Runtime
	if requested != "" && requested != RuntimeAuto && requested != current.Runtime {
		return false
	}
	if current.URL != candidate.info.URL {
		return false
	}
	return current.Control.Owner == Unclaimed || current.Control.Owner == candidate.owner.OwnerKey()
}

func (m *Manager) Open(ctx context.Context, a Actor, r OpenRequest) (TabSnapshot, error) {
	return m.open(ctx, a, "brw_"+strings.ToLower(rand.Text()), r, false)
}

func (m *Manager) prepareAndReserve(
	ctx context.Context, a Actor, id string, r *OpenRequest, wake *tabRestore,
) (tab, existing *liveTab, err error) {
	restore := wake != nil
	// Fresh opens have no dormant row to invalidate during authorization and URL checks.
	if !restore && a.LoopRunID != "" {
		m.mu.Lock()
		m.pendingLoopOpens[id] = pendingLoopOpen{runID: a.LoopRunID}
		m.mu.Unlock()
		defer func() {
			m.mu.Lock()
			delete(m.pendingLoopOpens, id)
			m.mu.Unlock()
		}()
	}
	if err := m.prepareOpen(ctx, a, r); err != nil {
		return nil, nil, err
	}
	tab = m.newLiveTab(a, id, *r)
	tab.restore = wake
	existing, err = m.reserve(ctx, tab, r.ReuseExisting, restore)
	return tab, existing, err
}

func (m *Manager) open(
	ctx context.Context,
	a Actor,
	id string,
	r OpenRequest,
	restore bool,
) (_ TabSnapshot, err error) {
	started := time.Now()
	var wake *tabRestore
	if restore {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		wake = &tabRestore{from: r.fromPage, done: make(chan struct{}), cancel: cancel}
	}
	t, existing, err := m.prepareAndReserve(ctx, a, id, &r, wake)
	if err != nil {
		return TabSnapshot{}, err
	}
	if existing != nil {
		view, err := m.existingView(ctx, a, existing)
		if err != nil {
			return TabSnapshot{}, err
		}
		return m.labelTab(ctx, a, &view), nil
	}
	defer func() {
		if err != nil && t.opening {
			err = m.discardOpening(ctx, t, err)
		}
		if t.restore != nil {
			t.restore.err = err
			close(t.restore.done)
		}
	}()
	if err := m.startReservedTab(ctx, t, r, restore); err != nil {
		return TabSnapshot{}, err
	}
	save := saveNewTab
	if restore {
		save = saveDisplay
	}
	if err := m.savePending(ctx, t, save); err != nil {
		return TabSnapshot{}, err
	}
	if !m.canPublishLocked(t) {
		m.mu.Unlock()
		if !restore && !t.profile.Ephemeral {
			clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			return TabSnapshot{}, errors.Join(denied(), m.closePending(clean, t))
		}
		return TabSnapshot{}, missingTab()
	}
	delete(m.dormant, id)
	t.attaching = nil
	t.opening = false
	if t.loopClose != "" {
		closed := closedTabError(t.loopClose)
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return TabSnapshot{}, errors.Join(closed, m.closeTabLocked(clean, t, t.loopClose))
	}
	t.ready = true
	t.activity = time.Now()
	view := t.viewLocked(ctx, a)
	m.mu.Unlock()
	view = m.labelTab(ctx, a, &view)
	m.opened(ctx, a, &view, r.Reveal, restore)
	if restore {
		slog.InfoContext(ctx, "browser.tab.woke", fieldTabID, id, "duration_ms", time.Since(started).Milliseconds())
	}
	return view, nil
}

func (m *Manager) canPublishLocked(t *liveTab) bool {
	return m.tabs[t.id] == t && !m.closed && !t.driverStopped() && m.removing[t.owner.WorkspaceID] == "" &&
		(t.restore == nil || m.canRestoreLocked(t))
}

func (m *Manager) prepareOpen(ctx context.Context, a Actor, r *OpenRequest) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}

	if r.URL == "" {
		r.URL = blankURL
	}
	if err := m.cfg.Guard.CheckURL(ctx, r.URL, true); err != nil {
		return err
	}
	var err error
	r.BrowserProfile, err = ValidateProfile("", r.BrowserProfile, r.Ephemeral)
	if err != nil {
		return err
	}
	cfg := m.liveConfig()
	if r.zoom == 0 {
		r.zoom = cfg.DefaultZoom
		if r.zoom == 0 {
			r.zoom = 1
		}
	}
	r.colorScheme = cmp.Or(r.colorScheme, cfg.DefaultAppearance, systemColorScheme)
	if r.Runtime == "" {
		r.Runtime = cfg.DefaultRuntime
	}
	media := m.cfg.Media
	media.DefaultViewport = cfg.DefaultViewport
	r.Viewport, err = media.initialViewport(r.Viewport)
	if err != nil {
		return err
	}
	if !validSize(r.Viewport) {
		return invalidAction()
	}
	return nil
}

func (m *Manager) startReservedTab(ctx context.Context, t *liveTab, r OpenRequest, restore bool) error {
	if err := m.openRuntime(ctx, t, r); err != nil {
		return err
	}
	if restore && t.info.RuntimeReason == runtimeRequested {
		t.info.RuntimeReason = ""
	}
	t.control = NewSessionControl(t.driver)

	t.hub = t.newHub()
	opener := t.info.OpenerTabID
	if restore {
		opener = ""
	}
	if driver, ok := t.driver.(muteDriver); ok && t.info.Muted {
		if err := driver.SetMuted(ctx, true); err != nil {
			slog.WarnContext(ctx, "Cannot restore browser audio.", fieldTabID, t.id, "error", err)
		}
	}
	if err := m.openLogin(ctx, t, restore, opener); err != nil {
		return err
	}
	t.logs = NewLogBuffers(t.id, t.values)
	t.media.manager = m
	if err := t.start(ctx, &m.cfg); err != nil {
		return err
	}
	if err := t.initializeDisplay(ctx, r.Viewport, r.colorScheme); err != nil {
		return err
	}
	if r.URL != blankURL {
		if _, err := t.navigate(ctx, 1, NavigateRequest{URL: r.URL}, m.cfg.Guard); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) newLiveTab(a Actor, id string, r OpenRequest) *liveTab {
	origin := r.origin
	if origin.CreatorKind == "" {
		origin = creatorOf(a)
	}
	p := r.placement
	if p.opener == "" && p.life == 0 {
		if a.Kind == ActorAgent {
			p.anchor = a.ID
		}
		if a.Kind == ActorHuman && r.SessionID != nil {
			p.anchor = *r.SessionID
		}
	}
	t := &liveTab{
		anchor: p.anchor, homeKnown: p.life != 0 || p.opener != "",
		incarnation:      m.nextPage.Add(1),
		requestedRuntime: cmp.Or(r.Runtime, RuntimeAuto),
		opening:          true,
		manager:          m,
		id:               id,
		owner:            a,
		activity:         time.Now(),
		frames:           map[string]string{"": ""},
		requests:         make(map[string]LogEntry),
		profile: headless.Profile{
			ProfileID:      a.ProfileID,
			WorkspaceID:    a.WorkspaceID,
			BrowserProfile: r.BrowserProfile,
			Ephemeral:      r.BrowserProfile == profileIncognito,
		},
		info: TabSnapshot{
			TabID:               id,
			Origin:              &origin,
			BrowserProfile:      r.BrowserProfile,
			Runtime:             r.Runtime,
			URL:                 r.URL,
			Viewport:            r.Viewport,
			Zoom:                r.zoom,
			ColorScheme:         r.colorScheme,
			PendingFileChoosers: []FileChooser{},
		},
	}
	p.apply(&t.info)
	return t
}

func (m *Manager) discardOpening(ctx context.Context, t *liveTab, err error) error {
	m.mu.Lock()
	delete(m.pending, t.pageKey())
	if m.tabs[t.id] == t {
		delete(m.tabs, t.id)
	} else if t.restore != nil {
		err = m.missingLocked(t.owner, t.id)
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeSwitchCleanupTimeout)
	defer cancel()
	m.dropLogin(t)
	childErr := m.retireMatching(ctx, func(child *liveTab) bool {
		p, ok := child.driver.(*popupPage)
		return ok && p.opener == t
	}, CloseCrashed)
	return errors.Join(driverError(err), childErr, t.stop(ctx))
}
