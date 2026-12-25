package browser

import "context"

type pageHistory struct {
	CurrentIndex int
	Entries      []struct {
		ID         int
		URL, Title string
	}
}

type historyTarget struct {
	id        int
	url       string
	saved     *PagePosition
	dismissed bool
	loader    string
	reloadGET bool
}

// Back can dismiss a blocked link even when the source is the first entry.
// Keep that action separate from the saved history of the tab.
func (t *liveTab) canGoBackLocked() bool {
	if t.info.CanGoBack {
		return true
	}
	h := &t.nav.history
	return t.info.LoadError != nil && t.info.LoadError.Code == loadBlocked &&
		t.info.URL != "" && t.info.URL != blankURL && t.info.URL != t.nav.retryURL &&
		h.restoring == nil && h.live.current(t.info.URL)
}

func (t *liveTab) historyEntry(
	ctx context.Context,
	epoch uint64,
	direction string,
	guard NavGuard,
) (historyTarget, error) {
	t.mu.Lock()
	if p := t.recoveredHistoryLocked(direction); p != nil {
		t.mu.Unlock()
		return historyTarget{saved: p}, guard.CheckURL(ctx, p.Entries[p.Index].URL, true)
	}
	failure := t.info.LoadError
	blocked := direction == "back" && failure != nil && failure.Code == loadBlocked
	t.mu.Unlock()
	if blocked {
		// The guard can report the error before Chromium commits its error page.
		if err := t.callPage(ctx, "", epoch, "Page.stopLoading", nil, nil); err != nil {
			return historyTarget{}, err
		}
	}
	var h pageHistory
	if err := t.callPage(ctx, "", epoch, getHistory, nil, &h); err != nil {
		return historyTarget{}, err
	}
	if blocked && t.dismissBlockedLink(ctx, failure, &h) {
		t.notifyNavigation()
		return historyTarget{dismissed: true}, nil
	}
	t.mu.Lock()
	t.skipInitialBlankLocked(&h)
	t.mu.Unlock()
	delta := -1
	if direction == directionForward {
		delta = 1
	}
	index := h.CurrentIndex + delta
	if index >= 0 && index < len(h.Entries) {
		return historyTarget{
			id:  h.Entries[index].ID,
			url: h.Entries[index].URL,
		}, guard.CheckURL(
			ctx,
			h.Entries[index].URL,
			true,
		)
	}
	t.mu.Lock()
	t.applyHistoryLocked(&h)
	p := t.nav.history.full()
	t.mu.Unlock()
	p.Index += delta
	if p.Index < 0 || p.Index >= len(p.Entries) {
		return historyTarget{}, invalidAction()
	}
	p.ScrollX, p.ScrollY = 0, 0
	return historyTarget{saved: &p}, guard.CheckURL(ctx, p.Entries[p.Index].URL, true)
}

// If Chromium kept the source entry, Back only dismisses the error.
// The error page commit changes the visit but retains the same blocked request.
func (t *liveTab) dismissBlockedLink(ctx context.Context, failure *TabLoadError, h *pageHistory) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ctx.Err() != nil || t.info.LoadError != failure || h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return false
	}
	current := h.Entries[h.CurrentIndex]
	if t.values.Scrub(current.URL) != t.info.URL ||
		(t.nav.history.live.current(t.info.URL) && t.nav.history.lastID != 0 && t.nav.history.lastID != current.ID) {
		return false
	}
	t.info.LoadError = nil
	t.info.Loading = false
	t.nav.retryURL = ""
	t.nav.documentRequest = ""
	t.nav.awaitingStart = false
	if n := attemptFor(ctx); n != nil && n == t.nav.attempt {
		n.revision = t.info.NavigationID
		t.settleLocked("", true)
	}
	return true
}

func (t *liveTab) navigateHistory(ctx context.Context, epoch uint64, target historyTarget) error {
	if target.saved == nil {
		t.mu.Lock()
		if n := attemptFor(ctx); n != nil {
			n.historyURL = target.url
		}
		t.mu.Unlock()
		return t.callPage(ctx, "", epoch, "Page.navigateToHistoryEntry", map[string]int{"entryId": target.id}, nil)
	}
	t.mu.Lock()
	t.nav.history.crossing = true
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.nav.history.crossing = false
		t.mu.Unlock()
		t.queueMetadata()
	}()
	p := target.saved
	if err := t.navigateURL(ctx, epoch, p.Entries[p.Index].URL); err != nil {
		return err
	}
	n := attemptFor(ctx)
	t.mu.Lock()
	if n == nil || !n.committed || t.info.NavigationID != n.revision || t.info.LoadError != nil {
		t.mu.Unlock()
		return nil
	}
	version := t.pageVersionLocked()
	previousID := t.nav.history.lastID
	t.mu.Unlock()

	// Blink sends frameNavigated before the browser updates its controller.
	// An earlier reset would keep the page we left as a live Back entry.
	var entryID int
	if err := t.until(ctx, func() (bool, error) {
		var h pageHistory
		if err := t.callPage(ctx, "", epoch, getHistory, nil, &h); err != nil {
			return false, err
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if version != t.pageVersionLocked() || t.nav.attempt != n {
			return false, errReplacedNavigation
		}
		if h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
			return false, nil
		}
		entry := h.Entries[h.CurrentIndex]
		entryID = entry.ID
		// A redirect or a fragment can change the URL. A reload can retain the entry ID.
		return previousID != 0 && entry.ID != previousID || t.values.Scrub(entry.URL) == t.info.URL, nil
	}); err != nil {
		return err
	}
	if err := t.callPage(ctx, "", epoch, "Page.resetNavigationHistory", nil, nil); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if version == t.pageVersionLocked() {
		p.Entries[p.Index] = HistoryEntry{URL: t.info.URL, Title: t.info.Title}
		t.nav.history.restore(p)
		t.nav.history.restoring = nil
		t.nav.history.lastID = entryID
		t.info.CanGoBack = p.Index > 0
		t.info.CanGoForward = p.Index < len(p.Entries)-1
	}
	return nil
}

func (t *liveTab) refreshHistory(ctx context.Context, id uint64) {
	var h pageHistory
	t.mu.Lock()
	// A reply from before the reset can arrive after crossing becomes false.
	if t.nav.history.crossing {
		t.mu.Unlock()
		return
	}
	version := t.pageVersionLocked()
	t.mu.Unlock()
	if err := t.callPage(ctx, "", 0, getHistory, nil, &h); err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID == id && version == t.pageVersionLocked() {
		t.applyHistoryLocked(&h)
	}
}

// A dependent popup starts on about:blank even when the opener requested a URL.
func (t *liveTab) initHistory() {
	t.mu.Lock()
	defer t.mu.Unlock()
	address := t.info.URL
	if popup, ok := t.driver.(*popupPage); ok {
		address = popup.window.address
	}
	t.nav.history.pendingBlank = t.info.Runtime == RuntimeHeadless && address != "" && address != blankURL
}

// Remember the entry ID so a later visit to about:blank remains in the history.
func (t *liveTab) skipInitialBlankLocked(h *pageHistory) {
	if h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return
	}
	history := &t.nav.history
	first := h.Entries[0]
	if first.URL != blankURL {
		history.pendingBlank = false
		return
	}
	if history.initialBlank == nil {
		restore := history.restoring != nil && !history.restoring.current(blankURL) && !t.hasNativePosition()
		if !history.pendingBlank && !restore {
			return
		}
		if h.CurrentIndex > 0 {
			history.initialBlank = &first.ID
			history.pendingBlank = false
		}
	} else if *history.initialBlank != first.ID {
		return
	}
	h.Entries = h.Entries[1:]
	h.CurrentIndex--
}

func (t *liveTab) applyHistoryLocked(h *pageHistory) {
	history := &t.nav.history
	if history.crossing {
		return
	}
	t.skipInitialBlankLocked(h)
	if h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return
	}
	current := h.Entries[h.CurrentIndex]
	if current.URL != "" && t.values.Scrub(current.URL) != t.info.URL {
		return
	}
	if history.restoring != nil && t.hasNativePosition() {
		history.before, history.after = nil, nil
	}
	// A new branch in the live range also replaces the saved forward range.
	if history.lastID != 0 && current.ID != history.lastID {
		known := false
		for _, e := range h.Entries {
			if e.ID == history.lastID {
				known = true
				break
			}
		}
		if !known || h.CurrentIndex == len(h.Entries)-1 && h.CurrentIndex >= len(history.live.Entries) {
			history.after = nil
		}
	}
	live := PagePosition{Index: h.CurrentIndex, Entries: make([]HistoryEntry, len(h.Entries))}
	if history.live.current(t.info.URL) {
		live.ScrollX, live.ScrollY = history.live.ScrollX, history.live.ScrollY
	}
	for i, e := range h.Entries {
		live.Entries[i] = HistoryEntry{URL: t.values.Scrub(e.URL), Title: t.values.Scrub(e.Title)}
	}
	history.lastID = current.ID
	history.live = live
	history.restoring = nil
	t.info.CanGoBack = h.CurrentIndex > 0 || len(history.before) > 0
	t.info.CanGoForward = h.CurrentIndex < len(h.Entries)-1 || len(history.after) > 0
}
