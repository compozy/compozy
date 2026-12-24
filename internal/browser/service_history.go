package browser

import "context"

func (t *liveTab) historyEntry(ctx context.Context, epoch uint64, direction string, guard NavGuard) (int, error) {
	var h pageHistory
	if err := t.driver.Call(ctx, "", epoch, getHistory, nil, &h); err != nil {
		return 0, err
	}
	index := h.CurrentIndex - 1
	if direction == directionForward {
		index += 2
	}
	if index < 0 || index >= len(h.Entries) {
		return 0, invalidAction()
	}
	if err := guard.CheckURL(ctx, h.Entries[index].URL, true); err != nil {
		return 0, err
	}
	return h.Entries[index].ID, nil
}

func (t *liveTab) refreshHistory(ctx context.Context, id uint64) {
	var h pageHistory
	if err := t.driver.Call(ctx, "", 0, getHistory, nil, &h); err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID != id {
		return
	}
	t.info.CanGoBack = h.CurrentIndex > 0 && h.CurrentIndex < len(h.Entries)
	t.info.CanGoForward = h.CurrentIndex >= 0 && h.CurrentIndex+1 < len(h.Entries)
}

type pageHistory struct {
	CurrentIndex int
	Entries      []struct {
		ID  int
		URL string
	}
}
