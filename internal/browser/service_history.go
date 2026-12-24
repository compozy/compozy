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
	id    int
	url   string
	saved *PagePosition
}

func (t *liveTab) historyEntry(
	ctx context.Context,
	epoch uint64,
	direction string,
	guard NavGuard,
) (historyTarget, error) {
	var h pageHistory
	if err := t.driver.Call(ctx, "", epoch, getHistory, nil, &h); err != nil {
		return historyTarget{}, err
	}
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

func (t *liveTab) navigateHistory(ctx context.Context, epoch uint64, target historyTarget) error {
	if target.saved == nil {
		t.mu.Lock()
		if n := attemptFor(ctx); n != nil {
			n.historyURL = target.url
		}
		t.mu.Unlock()
		return t.driver.Call(ctx, "", epoch, "Page.navigateToHistoryEntry", map[string]int{"entryId": target.id}, nil)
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
	t.mu.Lock()
	n := attemptFor(ctx)
	ok := n != nil && n.committed && t.info.NavigationID == n.revision
	t.mu.Unlock()
	if !ok {
		return nil
	}
	if err := t.driver.Call(ctx, "", epoch, "Page.resetNavigationHistory", nil, nil); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID == n.revision {
		p.Entries[p.Index] = HistoryEntry{URL: t.info.URL, Title: t.info.Title}
		t.nav.history.restore(p)
		t.nav.history.restoring = nil
		t.info.CanGoBack = p.Index > 0
		t.info.CanGoForward = p.Index < len(p.Entries)-1
	}
	return nil
}

func (t *liveTab) refreshHistory(ctx context.Context, id uint64) {
	var h pageHistory
	t.mu.Lock()
	version := t.pageVersionLocked()
	t.mu.Unlock()
	if err := t.driver.Call(ctx, "", 0, getHistory, nil, &h); err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID == id && version == t.pageVersionLocked() {
		t.applyHistoryLocked(&h)
	}
}

func (t *liveTab) applyHistoryLocked(h *pageHistory) {
	history := &t.nav.history
	if history.crossing || h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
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
