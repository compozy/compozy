package cdp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

type inputKey struct{ session, kind, name string }
type release struct {
	dialog     *inputDialog
	deferred   uint64  // First release request ID, or zero while the input is still down.
	Type       string  `json:"type"`
	Key        string  `json:"key,omitempty"`
	Code       string  `json:"code,omitempty"`
	WindowsKey int     `json:"windowsVirtualKeyCode,omitempty"`
	Modifiers  int     `json:"modifiers,omitempty"`
	ClickCount int     `json:"clickCount,omitempty"`
	Buttons    int     `json:"buttons,omitempty"`
	Button     string  `json:"button,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
}

func (p release) afterDialog(method string) bool {
	if p.dialog == nil || p.dialog.deferRelease == nil {
		return false
	}
	params := map[string]any{"type": p.Type}
	if p.Type == keyUp {
		params["key"], params["code"], params["windowsVirtualKeyCode"] = p.Key, p.Code, p.WindowsKey
	} else {
		params["button"], params["x"], params["y"] = p.Button, p.X, p.Y
	}
	return p.dialog.deferRelease(method, params)
}

func (s *Session) recordInput(r *request, blocked bool) {
	if r.method != "Input.dispatchKeyEvent" && r.method != "Input.dispatchMouseEvent" {
		return
	}
	var msg struct {
		Params release `json:"params"`
	}
	if err := json.Unmarshal(r.frame[:len(r.frame)-1], &msg); err != nil {
		return
	}
	p := msg.Params
	key := inputKey{r.session, r.method, p.Button}
	if r.method == "Input.dispatchKeyEvent" {
		key.name = cmp.Or(p.Code, p.Key)
	}
	if blocked {
		// Only a press sent to this session needs a release. Keep the
		// first matching release in its original position.
		if held, ok := s.held[key]; ok && held.Type == p.Type && held.deferred == 0 {
			p.deferred = r.id
			s.held[key] = p
		}
		return
	}
	switch p.Type {
	case "keyDown", "rawKeyDown":
		p.Type = keyUp
	case "mousePressed":
		p.Type = "mouseReleased"
	case "mouseReleased", keyUp:
		r.inputRelease = true
		s.forgetHeldLocked(key)
		return
	default:
		return
	}
	s.held[key] = p
	s.client.holders[s] = struct{}{}
}

func (s *Session) forgetHeldLocked(key inputKey) {
	delete(s.held, key)
	if len(s.held) == 0 {
		delete(s.client.holders, s)
	}
}

func (c *Client) retireHeldLocked(sid string) {
	for scope := range c.holders {
		for key := range scope.held {
			if key.session == sid {
				scope.forgetHeldLocked(key)
			}
		}
	}
}

func (s *Session) releaseHeld(ctx context.Context, held map[inputKey]release) error {
	var failure error
	for key, p := range held {
		p.Modifiers, p.ClickCount, p.Buttons = 0, 0, 0
		// The callback takes the tab lock. Never call it under the client lock.
		if !p.afterDialog(key.kind) {
			r := &request{ctx: ctx, scope: s, session: key.session, method: key.kind, fenceRelease: &key}
			err := s.send(r, p, nil)
			switch {
			case errors.Is(err, ErrDialogPending):
				s.client.mu.Lock()
				current := s.held[key]
				s.client.mu.Unlock()
				if !current.afterDialog(key.kind) {
					// The wire event can precede the tab's cancellation callback.
					current.deferred = cmp.Or(current.deferred, r.id)
					current.Modifiers, current.ClickCount, current.Buttons = 0, 0, 0
					current.dialog = nil
					s.client.mu.Lock()
					if _, ok := s.held[key]; ok {
						s.held[key] = current
					}
					s.client.mu.Unlock()
					continue
				}
			case !errors.Is(err, ErrInputInterrupted):
				failure = errors.Join(failure, err)
			}
		}
		s.client.mu.Lock()
		s.forgetHeldLocked(key)
		s.client.mu.Unlock()
	}
	return failure
}

func (s *Session) releaseDeferred(ctx context.Context, sid string, epoch uint64) error {
	s.client.mu.Lock()
	due := maps.Clone(s.held)
	s.client.mu.Unlock()
	keys := slices.SortedFunc(maps.Keys(due), func(a, b inputKey) int {
		return cmp.Compare(due[a].deferred, due[b].deferred)
	})
	for _, key := range keys {
		p := due[key]
		if key.session != sid || p.deferred == 0 {
			continue
		}
		r := &request{ctx: ctx, scope: s, session: sid, epoch: epoch, method: key.kind, mutation: true}
		r.fenceRelease = &key
		if err := s.send(r, p, nil); errors.Is(err, ErrInputInterrupted) || errors.Is(err, ErrDialogPending) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return nil
}
