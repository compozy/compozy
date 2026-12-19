package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrControlLost = errors.New("browser_control_lost")

// The client mutex orders admission, replies and takeover within each page.
type Session struct {
	client                  *Client
	fencedEpoch, generation uint64
	fencing, invalid        bool
	drain                   chan struct{}
	active                  int
	held                    map[inputKey]release
}

type inputKey struct{ session, kind, name string }
type release struct {
	Type       string  `json:"type"`
	Key        string  `json:"key,omitempty"`
	Code       string  `json:"code,omitempty"`
	WindowsKey int     `json:"windowsVirtualKeyCode,omitempty"`
	Button     string  `json:"button,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
}

func isMutation(method string) bool {
	switch method {
	case "Runtime.evaluate", "Runtime.callFunctionOn",
		"DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.setFileInputFiles",
		"Page.navigate", "Page.navigateToHistoryEntry", "Page.reload",
		"Page.handleJavaScriptDialog", "Page.setWebLifecycleState",
		"Emulation.setDeviceMetricsOverride", "Emulation.setEmulatedMedia":
		return true
	default:
		return strings.HasPrefix(method, "Input.")
	}
}

func (s *Session) DriverGeneration() uint64 {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.client.err != nil && !s.invalid {
		return s.generation + 1
	}
	return s.generation
}

func (s *Session) reject(epoch uint64) bool { return s.fencing || epoch > 0 && epoch < s.fencedEpoch }

func (s *Session) submit(r *request) {
	if s.active == 0 {
		s.drain = make(chan struct{})
	}
	s.active++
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
		key.name = p.Code
		if key.name == "" {
			key.name = p.Key
		}
	}
	switch p.Type {
	case "keyDown", "rawKeyDown":
		p.Type = "keyUp"
		s.held[key] = p
	case "mousePressed":
		p.Type = "mouseReleased"
		s.held[key] = p
	case "mouseReleased", "keyUp":
		delete(s.held, key)
	}
}

func (s *Session) complete(r *request, res *response) {
	if s.invalid || s.reject(r.epoch) {
		res.err = ErrControlLost
	}
	s.active--
	if s.active == 0 {
		close(s.drain)
	}
}

func (s *Session) FenceTakeover(ctx context.Context, newEpoch uint64) error {
	c := s.client
	c.mu.Lock()
	if s.invalid || newEpoch < s.fencedEpoch {
		c.mu.Unlock()
		return ErrControlLost
	}
	s.fencedEpoch = newEpoch
	if s.fencing {
		c.mu.Unlock()
		return ErrControlLost
	}
	s.fencing = true
	var drain chan struct{}
	if s.active > 0 {
		drain = s.drain
	}
	c.mu.Unlock()

	deadline, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	var failure error
	if drain != nil {
		select {
		case <-drain:
		case <-deadline.Done():
			failure = deadline.Err()
		case <-c.done:
			failure = c.err
		}
	}
	if failure != nil {
		// A canceled request must not suppress emergency cleanup.
		rescue, stop := context.WithTimeout(context.WithoutCancel(ctx), 100*time.Millisecond)
		defer stop()
		deadline = rescue
		for session := range s.interrupt() {
			failure = errors.Join(failure, s.call(deadline, session, 0, "Runtime.terminateExecution", nil, nil, false))
		}
	}
	for key, p := range s.held {
		failure = errors.Join(failure, s.call(deadline, key.session, 0, key.kind, p, nil, false))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(s.held)
	s.fencing = false
	if failure != nil || c.err != nil {
		s.invalid = true
		s.generation++
		return errors.Join(ErrControlLost, failure, c.err)
	}
	return nil
}

func (s *Session) interrupt() map[string]struct{} {
	c := s.client
	c.mu.Lock()
	defer c.mu.Unlock()
	sessions := make(map[string]struct{})
	for id, r := range c.pending {
		if r.scope == s && r.mutation {
			sessions[r.session] = struct{}{}
			r.reply <- response{err: ErrControlLost}
			delete(c.pending, id)
		}
	}
	return sessions
}
