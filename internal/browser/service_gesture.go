package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/url"
	"runtime"
	"slices"
	"time"
)

const gestureLifetime = 5 * time.Second

// Chromium uses the host OS to choose the modifier that opens a link.
// A streamed page can receive a click from a different OS.
func (t *liveTab) clickModifiers(modifiers int) int {
	const ctrl, meta = 2, 4
	if modifiers != ctrl && modifiers != meta {
		return modifiers
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.Runtime != RuntimeHeadless {
		return modifiers
	}
	if runtime.GOOS == hostDarwin {
		return meta
	}
	return ctrl
}

type pageEffect uint8

const (
	effectPage pageEffect = 1 << iota
	effectCopy
	effectDownload
	effectShortcut
)

// The control mutex protects the two causes. Replacing the document discards both.
type documentGestures struct {
	operator, agent *pageCause
	agentActed      bool
}

type pageCause struct {
	actor      Actor
	viewer     *Viewer
	client, id string
	foreground bool
	at         time.Time
	used       pageEffect
}

func (g *pageCause) recent(now time.Time) bool {
	return g != nil && !now.Before(g.at) && now.Sub(g.at) < gestureLifetime
}

func (c *SessionControl) agentAction(a Actor, epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.state.Epoch != epoch || !c.owns(a) {
		return
	}
	c.page.gestures.agent = &pageCause{actor: a, at: time.Now()}
	c.page.gestures.agentActed = true
}

func (c *SessionControl) operatorAction(a Actor, epoch uint64, modifiers int) {
	if a.Kind != ActorHuman {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Epoch != epoch || !c.owns(a) || c.state.Draining {
		return
	}
	for v, view := range c.page.views {
		if view.id == c.page.client && view.focused &&
			(view.desktop || v.mode == AttachOperate && c.owns(v.actor)) {
			c.operatorGestureLocked(v, rand.Text(), modifiers&(2|4) == 0)
			return
		}
	}
}

func (c *SessionControl) streamGesture(v *Viewer, epoch uint64, kind string, msg *streamInput) *pageCause {
	click := kind == inputMouse && msg.Action == cdpMousePressed
	key := kind == fieldKey && (msg.Action == cdpKeyDown || msg.Action == cdpRawKeyDown)
	if !click && !key {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Epoch != epoch || c.state.Draining || !c.owns(v.actor) {
		return nil
	}
	g := c.operatorGestureLocked(v, rand.Text(), msg.Button != "middle" && msg.Modifiers&(2|4) == 0)
	if !c.page.views[v].focused {
		return nil
	}
	return g
}

func (c *SessionControl) operatorGestureLocked(v *Viewer, id string, foreground bool) *pageCause {
	view := c.page.views[v]
	if !view.visible || !view.desktop && v.mode != AttachOperate || v.actor.Kind != ActorHuman || id == "" {
		return nil
	}
	g := &c.page.gestures
	if g.operator != nil && g.operator.id == id {
		return nil
	}
	g.operator = &pageCause{actor: v.actor, viewer: v, client: view.id, id: id, foreground: foreground, at: time.Now()}
	return g.operator
}

func (c *SessionControl) desktopGesture(e DesktopActivity) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.ClientID != c.page.desktopClient || e.Document != c.page.document || c.closed {
		return denied()
	}
	for v, view := range c.page.views {
		if view.id == e.ClientID && view.visible && view.desktop {
			c.operatorGestureLocked(v, e.GestureID, e.Foreground)
			return nil
		}
	}
	return denied()
}

// The most recent agent cause takes precedence for its full lifetime. A
// repeated effect cannot spend a concurrent operator gesture as a fallback.
func (c *SessionControl) effect(effect pageEffect, relay *DesktopActivity) *pageCause {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.effectLocked(effect, relay)
}

func (c *SessionControl) backgroundLink() *pageCause {
	c.mu.Lock()
	defer c.mu.Unlock()
	g := &c.page.gestures
	if g.agent.recent(time.Now()) || g.operator == nil || g.operator.foreground {
		return nil
	}
	return c.effectLocked(effectPage, nil)
}

func (c *SessionControl) effectLocked(effect pageEffect, relay *DesktopActivity) *pageCause {
	g := &c.page.gestures
	if c.closed || effect == effectDownload && g.agentActed {
		return nil
	}
	now := time.Now()
	cause := g.agent
	if !cause.recent(now) {
		cause = g.operator
		if !cause.recent(now) {
			return nil
		}
		view := c.page.views[cause.viewer]
		if view.id != cause.client || !view.visible ||
			(effect == effectCopy || effect == effectShortcut) && !view.focused {
			return nil
		}
		if relay != nil &&
			(relay.ClientID != cause.client || relay.GestureID != cause.id || relay.Cause != operatorGroup) {
			return nil
		}
	}
	if cause.used&effect != 0 {
		return nil
	}
	cause.used |= effect
	result := *cause
	if relay != nil && result.actor.Kind == ActorHuman {
		result.foreground = relay.Foreground
	}
	return &result
}

func (m *Manager) OpenFromPage(
	ctx context.Context,
	a Actor,
	id string,
	incarnation uint64,
	r OpenRequest,
) (TabSnapshot, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return TabSnapshot{}, err
	}
	if t.incarnation != incarnation {
		return TabSnapshot{}, missingTab()
	}
	cause := t.control.effect(effectPage, nil)
	if cause == nil || cause.actor.OwnerKey() != a.OwnerKey() {
		return TabSnapshot{}, denied()
	}
	return t.openIndependent(ctx, cause, r.URL)
}

func (t *liveTab) openIndependent(ctx context.Context, cause *pageCause, address string) (TabSnapshot, error) {
	view := t.snapshot()
	if cause == nil || view.VaultTainted || t.values.Scrub(address) != address {
		return TabSnapshot{}, denied()
	}
	r := OpenRequest{URL: address, Runtime: view.Runtime, Viewport: view.Viewport, Background: !cause.foreground}
	return t.manager.openFromOpener(ctx, cause.actor, t, r)
}

func (t *liveTab) safePageAddress(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.User == nil && t.values.Scrub(address) == address &&
		(address == blankURL || u.Host != "" && (u.Scheme == schemeHTTPS || u.Scheme == schemeHTTP))
}

const maxBlockedPopups = 20

// The caller holds t.mu. Check again on replay because the profile can learn
// a secret after Chromium reports the address.
func (t *liveTab) popupEventLocked(address, id string) map[string]any {
	if t.info.VaultTainted || t.loginPinned() || !t.safePageAddress(address) {
		return nil
	}
	event := map[string]any{fieldType: "popup", "opener_tab_id": t.id, fieldURL: address, "blocked": id == ""}
	if id != "" {
		event[fieldTabID] = id
	}
	return event
}

func (t *liveTab) popupNotice(open windowOpen, id string) {
	t.mu.Lock()
	if id == "" && open.document != t.media.document {
		t.mu.Unlock()
		return
	}
	event := t.popupEventLocked(open.address, id)
	if event == nil {
		t.mu.Unlock()
		return
	}
	if id == "" && open.address != blankURL && len(t.media.blockedPopups) < maxBlockedPopups &&
		!slices.Contains(t.media.blockedPopups, open.address) {
		t.media.blockedPopups = append(t.media.blockedPopups, open.address)
	}
	t.mu.Unlock()
	if cause := open.cause; cause != nil && cause.actor.Kind == ActorHuman {
		event["client_id"] = cause.client
		event["foreground"] = cause.foreground && id != ""
	}
	t.broadcastMedia(event)
}

func (t *liveTab) replayPopupsLocked(viewer *Viewer) error {
	for _, address := range t.media.blockedPopups {
		event := t.popupEventLocked(address, "")
		if event == nil {
			continue
		}
		raw, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if err := viewer.window.Control(raw); err != nil {
			return err
		}
	}
	return nil
}

func (t *liveTab) sendCopy(text string, overflow bool) {
	cause := t.control.effect(effectCopy, nil)
	if cause == nil || cause.actor.Kind != ActorHuman {
		return
	}
	if overflow {
		stream := &Stream{window: cause.viewer.window}
		if err := stream.copyTooLarge(); err != nil {
			slog.Debug("Cannot send the clipboard limit.", fieldTabID, t.id)
		}
		return
	}
	data, err := json.Marshal(
		map[string]string{
			fieldType:    clipboardEvent,
			fieldText:    text,
			"gesture_id": cause.id,
			"client_id":  cause.client,
		},
	)
	if err == nil {
		if err = cause.viewer.window.Control(data); err != nil {
			slog.Debug("Cannot send the browser selection.", fieldTabID, t.id)
		}
	}
}

func (t *liveTab) desktopOpen(e DesktopActivity) error {
	t.mu.Lock()
	document := t.media.document
	t.mu.Unlock()
	c := t.control
	c.mu.Lock()
	current := c.page.desktopClient == e.ClientID && (e.Document == "" || e.Document == c.page.document)
	if !current || e.StartOpen == nil {
		c.mu.Unlock()
		return denied()
	}
	cause := c.effectLocked(effectPage, &e)
	c.mu.Unlock()
	open := windowOpen{document: document, address: e.URL, cause: cause}
	if cause == nil || !e.StartOpen(func(ctx context.Context) error {
		work, cancel := context.WithTimeout(ctx, desktopAttachTimeout+popupTimeout)
		defer cancel()
		tab, err := t.openIndependent(work, cause, e.URL)
		t.popupNotice(open, tab.TabID)
		return err
	}) {
		t.popupNotice(open, "")
	}
	return nil
}
