package browser

import (
	"context"
	"log/slog"
)

type tabSave uint8

const (
	saveNewTab tabSave = iota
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
	t.mu.Unlock()

	if err := m.writeTab(ctx, t, &info, failed, reason, position); err != nil {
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
		t.nav.titleSynced = reason != saveDisplay || unchanged
		if reason == saveNavigation || reason == saveNewTab {
			t.nav.pendingVisit = false
		}
	}
	return nil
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
		loading: t.info.Loading, back: t.info.CanGoBack, forward: t.info.CanGoForward,
		failure: t.info.LoadError,
	}
	committed := next.document != t.nav.published.document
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
			t.broadcastMedia(map[string]string{fieldType: "navigation"})
			return
		}
		for _, v := range t.hub.Viewers() {
			if err := v.window.PageNotice(t.id, slog.Default()); err != nil {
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
