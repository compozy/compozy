package browser

import "context"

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

// Keep the retry address out of shared snapshots and journal entries.
func (t *liveTab) addLocalRetry(ctx context.Context, view *TabSnapshot) {
	remote := t.manager.cfg.Runtime.Remote
	if view.VaultTainted || view.Control.LoginReqID != "" || remote != nil && remote(ctx) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.LoadError != view.LoadError || view.LoadError.URL == "" {
		return
	}
	failure := *view.LoadError
	failure.RetryURL = t.values.Scrub(t.nav.retryURL)
	view.LoadError = &failure
}
