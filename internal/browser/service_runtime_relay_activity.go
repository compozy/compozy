package browser

import (
	"context"
	"errors"
	"time"
)

type DesktopActivity struct {
	StartOpen                func(func(context.Context) error) bool
	Type, ClientID, Document string
	GestureID, Cause, URL    string
	Foreground               bool
	Epoch                    uint64
	Typed, Audible           bool
	Count                    int
}

type desktopInput interface {
	DesktopClient() string
	Supports(string) bool
	LastInput(context.Context) (DesktopActivity, error)
}

type clientView struct {
	id               string
	visible, focused bool
	desktop          bool
}

// A SessionControl lives for exactly one page incarnation. Its mutex protects these fields.
type pageActivity struct {
	menu          *contextMenu
	tab           *liveTab
	gestures      documentGestures
	views         map[*Viewer]clientView
	document      string
	typed         bool
	dependent     int
	desktopClient string
	legacy        bool
	lastInput     time.Time
	client        string
	departed      bool
}

func (c *SessionControl) bindPage(t *liveTab) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.page.tab = t
	if guest, ok := t.driver.(desktopInput); ok {
		c.page.desktopClient = guest.DesktopClient()
		c.page.legacy = !guest.Supports("input_activity")
	}
	if c.owner.Kind == ActorHuman {
		c.humanInputLocked(nil)
	}
}

func (c *SessionControl) documentChanged(loader string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.page.menu = nil
	c.cancelShortcutLocked()
	if loader != "" && loader == c.page.document {
		return false
	}
	c.page.document = loader
	c.page.typed = false
	c.page.gestures = documentGestures{}
	return true
}

// A child frame can navigate without changing the main document or control epoch.
func (c *SessionControl) invalidateFrameInput(e CDPEvent, p pageEvent) {
	switch e.Method {
	case cdpPageFrameNavigated, cdpPageNavigatedWithinDocument, cdpFrameDetached, cdpTargetDetachedFromTarget:
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelShortcutLocked()
	m := c.page.menu
	if m == nil {
		return
	}
	targetGone := p.SessionID != "" && p.SessionID == m.session
	mainVisit := e.Method == cdpPageNavigatedWithinDocument && e.SessionID == ""
	if len(m.actions) == 0 || p.Frame.ID == m.frame || p.FrameID == m.frame || targetGone || mainVisit {
		c.page.menu = nil
	}
}

func (c *SessionControl) sleepHeld() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sleepHeldLocked()
}

func (c *SessionControl) sleepHeldLocked() bool {
	if c.page.typed || c.page.dependent > 0 {
		return true
	}
	for _, v := range c.page.views {
		if v.visible {
			return true
		}
	}
	return false
}

func (t *liveTab) desktopActivity(ctx context.Context, e DesktopActivity) error {
	m := t.manager
	m.mu.Lock()
	if m.tabs[t.id] != t || !t.ready || m.closed || m.removing[t.owner.WorkspaceID] != "" {
		m.mu.Unlock()
		return missingTab()
	}
	m.mu.Unlock()
	switch e.Type {
	case "gesture":
		return t.control.desktopGesture(e)
	case "page_open":
		return t.desktopOpen(e)
	case "audible":
		t.mu.Lock()
		changed := t.info.Audible != e.Audible
		t.info.Audible = e.Audible
		t.mu.Unlock()
		if changed {
			t.publishActivity(false)
		}
	case "input_activity", dependentWindow:
		c := t.control
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.page.desktopClient != e.ClientID {
			return denied()
		}
		if e.Type == dependentWindow {
			c.page.dependent = e.Count
			return nil
		}
		if e.Document != c.page.document {
			return nil
		}
		c.page.typed = c.page.typed || e.Typed
		if c.state.Epoch == e.Epoch && c.owner.Kind == ActorHuman && !c.state.Draining && c.page.client == e.ClientID &&
			!c.page.departed {
			c.page.lastInput = time.Now()
		}
	default:
		return invalidAction()
	}
	return ctx.Err()
}

var errPageInUse = errors.New("the browser page is in use")

func (t *liveTab) prepareUnload(ctx context.Context) error {
	c := t.control
	if c.sleepHeld() {
		return errPageInUse
	}
	guest, ok := t.driver.(desktopInput)
	if !ok || !guest.Supports("input_activity") {
		return nil
	}
	work, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	e, err := guest.LastInput(work)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			c.page.typed = true
		}
		return err
	}
	if e.Document != c.page.document || e.ClientID != c.page.desktopClient {
		return errPageInUse
	}
	c.page.typed = c.page.typed || e.Typed
	if c.sleepHeldLocked() {
		return errPageInUse
	}
	return nil
}
