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
	c := v.hub.control
	c.mu.Lock()
	if old, ok := c.page.views[v]; ok && old.id != msg.Client {
		c.mu.Unlock()
		return denied()
	}
	if c.page.views == nil {
		c.page.views = make(map[*Viewer]clientView)
	}
	c.page.views[v] = clientView{id: msg.Client, visible: *msg.Visible, focused: msg.Focused && *msg.Visible}
	owns := v.mode == AttachOperate && c.owns(v.actor)
	if owns && c.page.client == v.actor.ID {
		c.page.client = msg.Client
	}
	departed := owns && c.page.client == msg.Client && !*msg.Visible
	if departed {
		c.page.departed = true
	}
	c.mu.Unlock()
	if departed {
		return c.expireHuman(ctx, 0)
	}
	return ctx.Err()
}

func (v *Viewer) forgetScreen() bool {
	c := v.hub.control
	c.mu.Lock()
	defer c.mu.Unlock()
	view, ok := c.page.views[v]
	delete(c.page.views, v)
	if v.mode != AttachOperate || !c.owns(v.actor) || ok && view.id != c.page.client {
		return false
	}
	c.page.departed = true
	return true
}
