package browser

type navigationState struct {
	id                     uint64
	url, title             string
	loading, back, forward bool
	failure                *TabLoadError
}

// Send only a change notice. Each viewer reads its own authorized snapshot.
func (t *liveTab) notifyNavigation() {
	if t.hub == nil {
		return
	}
	t.mu.Lock()
	next := navigationState{
		id: t.info.NavigationID, url: t.info.URL, title: t.info.Title,
		loading: t.info.Loading, back: t.info.CanGoBack, forward: t.info.CanGoForward,
		failure: t.info.LoadError,
	}
	changed := next != t.nav.published
	t.nav.published = next
	t.mu.Unlock()
	if changed {
		t.broadcastMedia(map[string]string{fieldType: "navigation"})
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
