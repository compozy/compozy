package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

type windowOpen struct {
	reported bool
	document uint64
	cause    *pageCause
	address  string
	result   chan string
}

func (w windowOpen) actor() Actor {
	if w.cause == nil {
		return Actor{}
	}
	return w.cause.actor
}

func (t *liveTab) handleWindowRequest(e CDPEvent) {
	t.mu.Lock()
	_, frame := t.frames[e.SessionID]
	headless := t.info.Runtime == RuntimeHeadless
	t.mu.Unlock()
	if !headless || e.SessionID != "" && !frame {
		return
	}
	if e.Method == "Page.windowOpen" {
		t.expectPopup(e.Params)
		return
	}
	t.openModifiedLink(e.Params)
}

// Chromium emits windowOpen before target attachment. Only a registered child has a usable tab ID.
func (t *liveTab) expectPopup(raw json.RawMessage) {
	var event struct{ URL string }
	if json.Unmarshal(raw, &event) != nil {
		return
	}
	open := &windowOpen{address: event.URL, result: make(chan string, 1), cause: t.control.effect(effectPage, nil)}
	// Chromium can reject a window without attaching a target. A request
	// without a gesture already has a final decision if it has an address.
	open.reported = open.cause == nil && open.address != ""
	t.mu.Lock()
	open.document = t.media.document
	t.popupResult = open.result
	t.media.windowOpen = open
	t.mu.Unlock()
	if open.reported {
		t.popupNotice(*open, "")
		open.result <- ""
	}
}

func (t *liveTab) pendingPopup() chan string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.popupResult
}

func actionPopupID(ctx context.Context, result <-chan string) string {
	wait, cancel := context.WithTimeout(ctx, popupTimeout)
	defer cancel()
	select {
	case id := <-result:
		return id
	case <-wait.Done():
		return ""
	}
}

// A modified anchor click navigates from the source frame. Headless Chromium
// can create a separate target without an opener or a Page.windowOpen event.
func (t *liveTab) openModifiedLink(raw json.RawMessage) {
	var event struct{ Reason, Disposition, URL string }
	if json.Unmarshal(raw, &event) != nil || event.Reason != "anchorClick" ||
		(event.Disposition != "newTab" && event.Disposition != "newWindow") || !t.safePageAddress(event.URL) {
		return
	}
	cause := t.control.backgroundLink()
	if cause == nil {
		return
	}
	t.mu.Lock()
	open := windowOpen{document: t.media.document, cause: cause, address: event.URL, result: make(chan string, 1)}
	t.popupResult = open.result
	t.mu.Unlock()
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
		defer cancel()
		tab, err := t.openIndependent(ctx, cause, open.address)
		id := tab.TabID
		if err != nil {
			id = ""
		}
		open.result <- id
		t.popupNotice(open, id)
	})
}

func (t *liveTab) popupWindow(event pageEvent) windowOpen {
	t.mu.Lock()
	open, document := t.media.windowOpen, t.media.document
	t.media.windowOpen = nil
	t.mu.Unlock()
	if open == nil {
		open = &windowOpen{document: document, cause: t.control.effect(effectPage, nil)}
	}
	if open.address == "" {
		open.address = event.TargetInfo.URL
	}
	return *open
}

func (t *liveTab) resolvePopup(p *popupPage, id string) {
	p.resolved.Do(func() {
		if p.window.reported {
			return
		}
		if result := p.window.result; result != nil {
			result <- id
		}
		t.popupNotice(p.window, id)
	})
}

// A target with no opener access can still carry a POST. Fetch pauses the
// original request before the network sees it. Never replay its body as a GET.
func (t *liveTab) probePopup(p *popupPage) {
	ready := p.probe
	t.workers.Go(func() {
		ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
		defer cancel()
		if err := p.runIfWaiting(ctx); err == nil {
			select {
			case <-ready:
				return
			case <-ctx.Done():
			}
		}
		if p.decided.CompareAndSwap(false, true) {
			t.resolvePopup(p, "")
			t.discardPopup(p)
		}
	})
}

func (t *liveTab) discardPopup(p *popupPage) bool {
	clean, cancel := context.WithTimeout(context.WithoutCancel(t.media.life), 3*time.Second)
	defer cancel()
	if err := p.Close(clean); err != nil {
		slog.WarnContext(
			clean,
			"Cannot close the browser target.",
			fieldTabID,
			t.id,
			"cause",
			diagnostics.FailureReason(err),
		)
		return false
	}
	return true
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
		t.workers.Go(func() { t.discardPopup(p) })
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
		if !t.discardPopup(p) {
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

func (t *liveTab) retirePopupAt(reason CloseReason, address string) {
	m := t.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.tabs[t.id] != t || !t.ready {
		return
	}
	var opener *liveTab
	var open windowOpen
	if reason == CloseBlocked {
		opener, open = t.blockedPopupLocked(address)
	}
	m.cleanup.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), popupTimeout)
		defer cancel()
		err := m.closeTab(ctx, t, reason)
		// Only the request that closed this page can notify its opener.
		if errors.Is(err, missingTab()) {
			return
		}
		if opener != nil {
			opener.popupNotice(open, "")
		}
		if err != nil {
			slog.WarnContext(ctx, "Cannot close the popup.", fieldTabID, t.id, "cause", diagnostics.FailureReason(err))
		}
	})
}

// Manager.mu protects the page lookup. The opener checks its own privacy and
// document again when the notice arrives, even if the close took a long time.
func (t *liveTab) blockedPopupLocked(address string) (*liveTab, windowOpen) {
	t.mu.Lock()
	opener := t.manager.tabs[t.info.OpenerTabID]
	hidden := t.info.VaultTainted || t.loginPinned() || !t.safePageAddress(address)
	t.mu.Unlock()
	if hidden || opener == nil || !opener.ready || !opener.same(t.owner) || opener.profile != t.profile {
		return nil, windowOpen{}
	}
	open := windowOpen{address: address}
	if p, ok := t.driver.(*popupPage); ok {
		if p.opener != opener || p.window.reported {
			return nil, windowOpen{}
		}
		open.document = p.window.document
	} else {
		opener.mu.Lock()
		open.document = opener.media.document
		opener.mu.Unlock()
	}
	return opener, open
}
