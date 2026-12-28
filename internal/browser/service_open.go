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

type tabMatch struct {
	page       *liveTab
	sleepingID string
	saved      *dormantTab
}

func (m *Manager) reserveLocked(t *liveTab, reuse, restore bool) (*tabMatch, error) {
	if reason := m.pendingLoopOpens[t.id].reason; reason != "" {
		return nil, closedTabError(reason)
	}
	if m.closed || m.removing[t.owner.WorkspaceID] != "" {
		return nil, denied()
	}
	if existing := m.tabs[t.id]; existing != nil {
		if existing == t && t.slotDeferred {
			// A background request resolved to headless. It now needs an awake slot.
			if err := m.capacityLocked(t.owner); err != nil {
				return nil, err
			}
			t.slotDeferred = false
			return nil, nil
		}
		return reserveExisting(existing, t, restore)
	}
	if restore && !m.canRestoreLocked(t) {
		return nil, missingTab()
	}
	if reuse && !restore {
		if match := m.reuseLocked(t); match != nil {
			return match, nil
		}
	}
	if !t.slotDeferred {
		if err := m.capacityLocked(t.owner); err != nil {
			return nil, err
		}
	}
	if restore {
		// Eviction releases Manager.mu. A placement update can commit to the
		// dormant page before this reservation becomes visible to UpdateTab.
		p := m.dormant[t.id].request.placement
		t.mu.Lock()
		t.info.Pinned, t.info.Muted = p.pinned, p.muted
		if p.home == t.info.HomeSessionID && p.group.Key == t.info.Group.Key && p.position > 0 {
			t.info.Position = p.position
		}
		t.mu.Unlock()
	}
	m.tabs[t.id] = t
	return nil, nil
}

// A restore can join an existing tab with the same owner. The caller holds Manager.mu.
func reserveExisting(existing, t *liveTab, restore bool) (*tabMatch, error) {
	if !restore || !existing.same(t.owner) || existing.info.Life != t.info.Life {
		return nil, denied()
	}
	if existing.ready || existing.opening && existing.restore != nil && t.restore != nil &&
		existing.restore.from == t.restore.from {
		return &tabMatch{page: existing}, nil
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

func (m *Manager) reuseLocked(t *liveTab) *tabMatch {
	var best tabMatch
	bestRank := 3
	// The list is in ID order. A ready page wins a tie only within its rank.
	for _, id := range m.listedTabsLocked(t.owner, nil) {
		current := m.tabs[id]
		if current != nil && current.ready {
			if m.unloads[current.pageKey()] != nil || current.profile != t.profile {
				continue
			}
			v := current.snapshotForRestore()
			if !t.canReuse(v.URL, v.Runtime) || v.Control.Owner != Unclaimed && v.Control.Owner != t.owner.OwnerKey() {
				continue
			}
			rank := reuseRank(t.owner, t.info.HomeSessionID, v.HomeSessionID, v.Origin)
			if rank < bestRank || rank == bestRank && best.page == nil {
				best, bestRank = tabMatch{page: current}, rank
			}
			continue
		}
		r := m.dormant[id].request
		if r.BrowserProfile != t.profile.BrowserProfile || !t.canReuse(r.URL, r.Runtime) {
			continue
		}
		rank := reuseRank(t.owner, t.info.HomeSessionID, r.placement.home, &r.origin)
		if rank < bestRank {
			best, bestRank = tabMatch{sleepingID: id}, rank
		}
	}
	if best.sleepingID != "" {
		saved := m.dormant[best.sleepingID]
		best.saved = &saved
	} else if best.page == nil {
		return nil
	}
	return &best
}

func (t *liveTab) canReuse(url string, runtime RuntimeKind) bool {
	requested := t.info.Runtime
	if t.owner.Kind != ActorHuman && runtime == RuntimeDesktop {
		return false
	}
	return url == t.info.URL && (requested == "" || requested == RuntimeAuto || requested == runtime)
}

func newTabID() string { return "brw_" + strings.ToLower(rand.Text()) }

func (m *Manager) Open(ctx context.Context, a Actor, r OpenRequest) (TabSnapshot, error) {
	return m.openNew(ctx, a, newTabID(), r)
}

func (m *Manager) openNew(ctx context.Context, a Actor, id string, r OpenRequest) (TabSnapshot, error) {
	if r.OpenerTabID == nil {
		return m.open(ctx, a, id, r, false)
	}
	if err := m.authorize(ctx, a); err != nil {
		return TabSnapshot{}, err
	}
	home, err := m.currentHome(ctx, actorScope(a), openAnchor(a, r.SessionID), "", false, a.LoopRunID != "")
	if errors.Is(err, ErrSessionUnknown) || home.Archived {
		return TabSnapshot{}, missingTab()
	}
	if err != nil {
		return TabSnapshot{}, err
	}
	source := *r.OpenerTabID
	if err := m.lockPage(ctx, a, source); err != nil {
		return TabSnapshot{}, err
	}
	// Check the Browser before beginPageCall can wake a sleeping source.
	view, ok := m.placementViewLocked(ctx, a, source)
	m.mu.Unlock()
	if !ok || view.HomeSessionID != home.ID {
		return TabSnapshot{}, missingTab()
	}
	profile, err := ValidateProfile("", r.BrowserProfile, r.Ephemeral)
	if err != nil {
		return TabSnapshot{}, err
	}
	if (r.BrowserProfile != "" || r.Ephemeral) && profile != view.BrowserProfile {
		return TabSnapshot{}, missingTab()
	}
	release, err := m.beginPageCall(ctx, a, source)
	if err != nil {
		return TabSnapshot{}, err
	}
	defer release()
	m.mu.Lock()
	opener := m.tabs[source]
	m.mu.Unlock()
	if opener == nil || !opener.same(a) {
		return TabSnapshot{}, missingTab()
	}
	return m.openFromOpenerWithID(ctx, a, opener, id, r, &view)
}

func openAnchor(a Actor, session *string) string {
	if a.Kind == ActorAgent {
		return a.ID
	}
	if a.Kind == ActorHuman && session != nil {
		return *session
	}
	return ""
}

func (m *Manager) prepareAndReserve(
	ctx context.Context, a Actor, id string, r *OpenRequest, restore bool,
) (tab *liveTab, existing *tabMatch, err error) {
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
	if err := m.prepareOpen(ctx, a, r, restore); err != nil {
		return nil, nil, err
	}
	tab = m.newLiveTab(a, id, *r)
	tab.slotDeferred = !restore && a.Kind == ActorHuman && r.Background
	if restore {
		tab.restore = &tabRestore{from: r.fromPage, done: make(chan struct{})}
	}
	existing, err = m.reserve(ctx, tab, r)
	return tab, existing, err
}

func (m *Manager) open(
	ctx context.Context,
	a Actor,
	id string,
	r OpenRequest,
	restore bool,
) (TabSnapshot, error) {
	t, existing, err := m.prepareAndReserve(ctx, a, id, &r, restore)
	if err != nil {
		return TabSnapshot{}, err
	}
	if existing == nil && !restore {
		return m.openReserved(ctx, t, r)
	}
	var view TabSnapshot
	if existing != nil && existing.saved != nil {
		view, err = m.wakeTab(ctx, a, existing.sleepingID, existing.saved)
	} else {
		if existing != nil {
			t = existing.page
		}
		view, err = m.existingView(ctx, a, t)
		if err == nil {
			view = m.labelTab(ctx, a, &view)
		}
	}
	if err == nil && !restore && r.Reveal {
		m.revealOpen(ctx, a, &view)
	}
	return view, err
}

func (m *Manager) openReserved(ctx context.Context, t *liveTab, r OpenRequest) (_ TabSnapshot, err error) {
	started := time.Now()
	a, id, restore := t.owner, t.id, t.restore != nil
	defer func() {
		if err != nil && t.opening {
			err = m.discardOpening(ctx, t, err)
		}
	}()
	startErr := m.startReservedTab(ctx, t, r, restore)
	dormant := errors.Is(startErr, errOpenDormant)
	if dormant {
		// Save the opener's login state with the first row, as for an awake tab.
		if err := m.openLogin(ctx, t, false, t.info.OpenerTabID); err != nil {
			return TabSnapshot{}, err
		}
		defer m.dropLogin(t)
	} else if startErr != nil {
		return TabSnapshot{}, startErr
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
	if dormant {
		saved := t.sleepingTab()
		delete(m.tabs, id)
		m.dormant[id] = saved
		m.mu.Unlock()
		view := saved.snapshot(id, m.isLocalOperator(ctx, a))
		view = m.labelTab(ctx, a, &view)
		m.opened(ctx, a, &view, false, false)
		return view, nil
	}
	t.ready = true
	// A commit can race the first database write. A refresh before publication
	// cannot persist that visit or its history position.
	t.mu.Lock()
	if !t.profile.Ephemeral && t.nav.openingID != 0 && t.nav.committedID == t.nav.openingID &&
		(t.nav.pendingVisit || !t.nav.titleSynced) {
		t.queueMetadata()
	}
	t.mu.Unlock()
	t.activity = time.Now()
	view := t.viewLocked(ctx, a)
	m.mu.Unlock()
	if !restore {
		view = m.labelTab(ctx, a, &view)
	}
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

func (m *Manager) prepareOpen(ctx context.Context, a Actor, r *OpenRequest, restore bool) error {
	if err := m.authorize(ctx, a); err != nil {
		return err
	}

	switch r.Readiness {
	case "", "load", readinessNone, readinessDOM, readinessIdle:
	default:
		return invalidAction()
	}
	if r.URL == "" {
		r.URL = blankURL
	}
	if err := m.cfg.Guard.CheckURL(ctx, r.URL, true); err != nil {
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
	media := m.cfg.Media
	media.DefaultViewport = cfg.DefaultViewport
	var err error
	r.Viewport, err = media.initialViewport(r.Viewport)
	if err != nil {
		return err
	}
	if !validSize(r.Viewport) {
		return invalidAction()
	}
	return m.selectOpenProfile(ctx, a, r, cfg.DefaultRuntime, restore)
}

// restoreMute returns false only when the driver rejected a saved mute.
func (t *liveTab) restoreMute(ctx context.Context) bool {
	if driver, ok := t.driver.(muteDriver); ok && t.info.Muted {
		if err := driver.SetMuted(ctx, true); err != nil {
			slog.WarnContext(ctx, "Cannot restore browser audio.", fieldTabID, t.id, "error", err)
			t.mu.Lock()
			t.info.Muted = false
			t.mu.Unlock()
			return false
		}
	}
	return true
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
	t.restoreMute(ctx)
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
	return t.openDocument(ctx, r)
}

func (m *Manager) newLiveTab(a Actor, id string, r OpenRequest) *liveTab {
	origin := r.origin
	if origin.CreatorKind == "" {
		origin = creatorOf(a)
	}
	p := r.placement
	if p.opener == "" && p.life == 0 {
		p.anchor = openAnchor(a, r.SessionID)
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
		requests:         make(map[string]pendingRequest),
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
	if r.desktopFailure == nil {
		t.nav.history.restore(r.position)
	}
	p.apply(&t.info)
	return t
}

func (m *Manager) discardOpening(ctx context.Context, t *liveTab, err error) error {
	var change CatalogEvent
	m.mu.Lock()
	delete(m.pending, t.pageKey())
	if m.tabs[t.id] == t {
		delete(m.tabs, t.id)
		// A window can still show the attaching view after the driver fails.
		// A failed wake leaves the saved tab in its current Browser.
		if t.restore == nil {
			change = catalogUpsert(t.owner, t.id, t.info.HomeSessionID)
			change.Kind = catalogRemoved
		} else if m.canRestoreLocked(t) {
			change = catalogUpsert(t.owner, t.id, m.dormant[t.id].request.placement.home)
		}
	} else if t.restore != nil {
		err = m.missingLocked(t.owner, t.id)
	}
	m.mu.Unlock()
	if change.Kind != "" {
		m.publishCatalogNow(change)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeSwitchCleanupTimeout)
	defer cancel()
	m.dropLogin(t)
	childErr := m.retireMatching(ctx, func(child *liveTab) bool {
		p, ok := child.driver.(*popupPage)
		return ok && p.opener == t
	}, CloseCrashed)
	return errors.Join(driverError(err), childErr, t.stop(ctx))
}
