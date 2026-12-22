package browser

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

type windowOpen struct {
	cause   *pageCause
	address string
	result  chan string
}

func (w windowOpen) actor() Actor {
	if w.cause == nil {
		return Actor{}
	}
	return w.cause.actor
}

func (t *liveTab) popupWindow(event pageEvent) windowOpen {
	t.mu.Lock()
	open := t.media.windowOpen
	t.media.windowOpen = nil
	t.mu.Unlock()
	if open == nil {
		open = &windowOpen{cause: t.control.effect(effectPage, nil)}
	}
	if open.address == "" {
		open.address = event.TargetInfo.URL
	}
	return *open
}

func (t *liveTab) resolvePopup(p *popupPage, id string) {
	p.resolved.Do(func() {
		if result := p.window.result; result != nil {
			result <- id
		}
		t.popupNotice(p.window.cause, p.window.address, id)
	})
}

// A target with no opener access can still carry a POST. Fetch pauses the
// original request before the network sees it. Never replay its body as a GET.
func (t *liveTab) probePopup(p *popupPage) {
	ready := p.probe
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
		defer cancel()
		if err := p.Call(ctx, "", 0, "Runtime.runIfWaitingForDebugger", nil, nil); err == nil {
			select {
			case <-ready:
				return
			case <-ctx.Done():
			}
		}
		if p.decided.CompareAndSwap(false, true) {
			t.resolvePopup(p, "")
			_ = t.discardPopup(p)
		}
	})
}

func (t *liveTab) discardPopup(p *popupPage) error {
	clean, cancel := context.WithTimeout(context.WithoutCancel(t.media.life), 3*time.Second)
	defer cancel()
	if err := p.Close(clean); err != nil {
		slog.WarnContext(clean, "Cannot close the browser target.", fieldTabID, t.id)
		return err
	}
	return nil
}

func (t *liveTab) popupRequestPaused(p *popupPage, e CDPEvent) bool {
	if !p.decided.CompareAndSwap(false, true) {
		return true
	}
	close(p.probe)
	p.probe = nil
	var event pageEvent
	if err := json.Unmarshal(e.Params, &event); err != nil || event.ResourceType != resourceDocument {
		t.resolvePopup(p, "")
		t.workers.Go(func() { _ = t.discardPopup(p) })
		return true
	}
	if event.Request.Method != http.MethodGet {
		t.startDependent(p, true)
		if p.tab != nil {
			p.send(e)
		}
		return true
	}
	t.workers.Go(func() {
		if err := t.discardPopup(p); err != nil {
			t.resolvePopup(p, "")
			return
		}
		ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
		defer cancel()
		tab, err := t.openIndependent(ctx, p.window.cause, event.Request.URL)
		if err != nil {
			t.resolvePopup(p, "")
			return
		}
		t.resolvePopup(p, tab.TabID)
	})
	return true
}
