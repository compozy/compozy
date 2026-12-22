package browser

import (
	"context"
	"encoding/json"
	"strings"
)

func (s *Stream) reportScreen(ctx context.Context, raw []byte) error {
	var msg struct {
		Client  string `json:"client_id"`
		Visible *bool  `json:"on_screen"`
		Focused bool   `json:"focused"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Visible == nil || len(msg.Client) > 256 || strings.TrimSpace(msg.Client) == "" {
		return invalidAction()
	}
	v := s.viewer
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed || v.actor.Kind != ActorHuman {
		return denied()
	}
	view := clientView{id: msg.Client, visible: *msg.Visible, focused: msg.Focused && *msg.Visible}
	c := v.hub.control
	leave, err := c.setScreen(v, view, s.remote)
	if err != nil {
		return err
	}
	if leave {
		return c.expireHuman(ctx, 0)
	}
	return ctx.Err()
}

// A native guest uses a paused read stream. A reported client ID alone
// cannot authorize that stream to act on behalf of the desktop operator.
func (c *SessionControl) setScreen(v *Viewer, view clientView, remote bool) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.page.views[v]; ok && old.id != view.id {
		return false, denied()
	}
	if view.id == c.page.desktopClient {
		if remote || !v.actor.IsOperator || c.page.tab == nil || !c.page.tab.same(v.actor) {
			return false, denied()
		}
		view.desktop = true
	}
	if c.page.views == nil {
		c.page.views = make(map[*Viewer]clientView)
	}
	c.page.views[v] = view
	if !view.focused && c.page.gestures.operator != nil && c.page.gestures.operator.viewer == v {
		c.cancelShortcutLocked()
	}
	if !view.visible && c.page.menu != nil && c.page.menu.viewer == v {
		c.page.menu = nil
	}
	if c.page.client == v.actor.ID && v.mode == AttachOperate && c.owns(v.actor) {
		c.page.client = view.id
	}
	return !view.visible && c.leaveScreenLocked(v, view), nil
}

func (c *SessionControl) onScreen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, view := range c.page.views {
		if view.visible {
			return true
		}
	}
	return false
}

func (c *SessionControl) leaveScreenLocked(v *Viewer, view clientView) bool {
	if c.owner.Kind != ActorHuman {
		return false
	}
	if view.desktop {
		if c.page.client != view.id {
			return false
		}
	} else if v.mode != AttachOperate || !c.owns(v.actor) ||
		c.page.client != view.id && c.page.client != v.actor.ID {
		return false
	}
	c.page.departed = true
	return true
}

func (v *Viewer) forgetScreen(replaced bool) bool {
	c := v.hub.control
	c.mu.Lock()
	defer c.mu.Unlock()
	view := c.page.views[v]
	delete(c.page.views, v)
	if c.page.menu != nil && c.page.menu.viewer == v {
		c.page.menu = nil
	}
	if replaced {
		if c.owns(v.actor) && c.page.client == view.id {
			c.page.client = v.actor.ID
		}
		return false
	}
	return c.leaveScreenLocked(v, view)
}
