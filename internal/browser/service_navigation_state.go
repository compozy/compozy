package browser

import (
	"context"
	"log/slog"
)

type tabSave uint8

const (
	saveNewTab tabSave = iota
	saveOpeningTab
	saveNavigation
	saveTitle
	saveDisplay
)

// A same-document navigation can keep the navigation ID and even the URL.
type pageVersion struct {
	navigation, visit uint64
}

func (t *liveTab) pageVersionLocked() pageVersion {
	return pageVersion{navigation: t.info.NavigationID, visit: t.nav.visitGeneration}
}

func (nav *tabNavigation) trackVisit(pending bool) {
	nav.visitGeneration++
	nav.pendingVisit = pending
}

func (m *Manager) persist(ctx context.Context, t *liveTab, reason tabSave) error {
	return m.persistPage(ctx, t, reason, nil)
}

// Serialize snapshots and writes without blocking page events on the database.
func (m *Manager) persistPage(ctx context.Context, t *liveTab, reason tabSave, expected *pageVersion) error {
	if t.profile.Ephemeral {
		return nil
	}
	if err := t.nav.save.LockContext(ctx); err != nil {
		return err
	}
	defer t.nav.save.Unlock()
	// A late event from a retired driver must not overwrite a replacement.
	m.mu.Lock()
	current := m.tabs[t.id] == t
	m.mu.Unlock()
	if !current {
		return nil
	}

	t.mu.Lock()
	version := t.pageVersionLocked()
	if t.nav.history.crossing || expected != nil && *expected != version {
		t.mu.Unlock()
		return nil
	}
	info, failed := t.restoreStateLocked()
	position := t.positionLocked()
	unchanged := t.nav.titleSynced && info.URL == t.nav.savedURL && info.Title == t.nav.savedTitle
	if reason == saveTitle {
		if t.nav.pendingVisit {
			reason = saveNavigation
		} else if unchanged {
			t.mu.Unlock()
			return nil
		}
	}
	writeReason := t.writeReasonLocked(reason, info.Loading)
	t.mu.Unlock()

	if err := m.writeTab(ctx, t, &info, failed, writeReason, position); err != nil {
		return err
	}
	if reason != saveNewTab {
		m.mu.Lock()
		if m.tabs[t.id] == t && t.ready {
			m.publishCatalog(catalogUpsert(t.owner, t.id, t.info.HomeSessionID))
		}
		m.mu.Unlock()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pageVersionLocked() == version {
		t.nav.savedURL, t.nav.savedTitle = info.URL, info.Title
		t.markSavedLocked(reason, unchanged, position != nil)
	}
	return nil
}

// Save the requested address now. Only the committed document counts as a visit.
func (t *liveTab) writeReasonLocked(reason tabSave, loading bool) tabSave {
	if reason == saveNewTab && loading && t.awaitingFirstCommitLocked() {
		return saveOpeningTab
	}
	return reason
}

func (t *liveTab) markSavedLocked(reason tabSave, unchanged, positioned bool) {
	t.nav.titleSynced = reason != saveDisplay || unchanged
	if reason == saveNewTab && !positioned && t.nav.openingID != 0 {
		t.nav.titleSynced = false
	}
	if reason == saveNavigation || reason == saveNewTab {
		t.nav.pendingVisit = false
	}
}

type navigationState struct {
	document               uint64
	id                     uint64
	url, title             string
	loading, back, forward bool
	waiting                *ServerWait
	failure                *TabLoadError
}

// Send only a change notice. Each viewer reads its own authorized snapshot.
func (t *liveTab) notifyNavigation() {
	t.mu.Lock()
	t.attachCertificateLocked()
	t.updateServerWaitLocked()
	next := navigationState{
		waiting:  t.info.WaitingForServer,
		document: t.nav.document, id: t.info.NavigationID, url: t.info.URL, title: t.info.Title,
		loading: t.info.Loading, back: t.canGoBackLocked(), forward: t.info.CanGoForward,
		failure: t.info.LoadError,
	}
	committed := next.document != t.nav.published.document
	// Before the first frame event, a static page can report its URL only through metadata.
	// A title or history update must not invalidate a committed frame.
	refreshStill := next.document == 0 && next.url != "" && !next.loading &&
		(next.url != t.nav.published.url || t.nav.published.loading)
	changed := next != t.nav.published
	loadChanged := next.loading != t.nav.published.loading || next.waiting != t.nav.published.waiting
	t.nav.published = next
	t.mu.Unlock()
	// A load can start and finish without a new title or URL. The catalog
	// merges short loads while the stream reports both transitions.
	if loadChanged {
		t.publishActivity(false)
	}
	if changed && t.hub != nil {
		if committed {
			t.announceDocument(next.document)
			return
		}
		for _, v := range t.hub.Viewers() {
			if refreshStill {
				v.window.DiscardFrames()
			}
			if err := v.window.Control([]byte(`{"type":"page_info"}`)); err != nil {
				slog.Debug("Cannot send the browser page notice.", fieldTabID, t.id)
			}
		}
	}
}

// Read the page and its failed destination in the same navigation generation.
func (t *liveTab) snapshotForViewer(localOperator bool) TabSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	view := t.snapshotLocked()
	if view.LoadError == nil {
		return view
	}
	retry := t.values.Scrub(t.nav.retryURL)
	if localOperator && !view.VaultTainted && view.Control.LoginReqID == "" && view.LoadError.URL != "" {
		failure := *view.LoadError
		failure.RetryURL = retry
		view.LoadError = &failure
	} else if view.URL == retry {
		view.URL = view.LoadError.URL
	}
	return view
}

func (t *liveTab) blockDocumentLocked(raw string) {
	t.nav.retryURL = t.values.Scrub(raw)
	t.info.LoadError = &TabLoadError{Code: loadBlocked, URL: journalLocation(raw, t.values)}
	t.info.Loading = false
	t.settleLocked(t.nav.loader, true)
}

func (t *liveTab) checkNavigation(ctx context.Context, cfg *ServiceConfig, req NavigationRequest) error {
	return t.decideNavigation(ctx, cfg, t.describeNavigation(req))
}

// describeNavigation adds the tab, the actor and the current address of the page to a request.
func (t *liveTab) describeNavigation(req NavigationRequest) NavigationRequest {
	// The desktop relay can request a guard before the tab has a controller.
	ready := true
	if m := t.manager; m != nil {
		m.mu.Lock()
		ready = t.ready
		m.mu.Unlock()
	}
	req.TabID = t.id
	req.Actor = t.owner
	if ready {
		req.Actor = t.navigationActor(t.owner)
	}
	t.mu.Lock()
	req.HomeSessionID = t.info.HomeSessionID
	if ready {
		req.FromURL = t.info.URL
		// A retry can run on a free tab. Redirects belong to the same caller.
		if n := t.pendingNavigationLocked(); req.TopLevel && n != nil {
			req.Actor = n.actor
		}
	}
	t.mu.Unlock()
	return req
}

func (t *liveTab) decideNavigation(ctx context.Context, cfg *ServiceConfig, req NavigationRequest) error {
	if err := cfg.Guard.Check(ctx, req, cfg.Hooks); err != nil || cfg.PreNavigate == nil {
		return err
	}
	t.mu.Lock()
	tainted := t.info.VaultTainted
	t.mu.Unlock()
	return cfg.PreNavigate(ctx, req, tainted)
}
