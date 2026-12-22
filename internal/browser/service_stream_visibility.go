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
	defer c.mu.Unlock()
	if old, ok := c.page.views[v]; ok && old.id != msg.Client {
		return denied()
	}
	if c.page.views == nil {
		c.page.views = make(map[*Viewer]clientView)
	}
	c.page.views[v] = clientView{id: msg.Client, visible: *msg.Visible, focused: msg.Focused && *msg.Visible}
	return ctx.Err()
}

func (v *Viewer) forgetScreen() {
	c := v.hub.control
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.page.views, v)
}
