package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrControlLost = errors.New("browser_control_lost")

var ErrDisplayInterrupted = errors.New("browser display update interrupted by a JavaScript dialog")

var ErrInputInterrupted = errors.New("browser input opened a dialog")

var ErrDialogPending = errors.New("a JavaScript dialog is open")

func blocksOnDialog(method string) bool {
	return method != "Page.handleJavaScriptDialog" && !displayMetrics(method)
}

// A script can continue after its alert. Suspend its fence entry only while
// the dialog is open. Inputs and display metrics have their own cancellation rules.
func (c *Client) dialogChangedLocked(sid string, open bool) {
	if c.dialogs[sid] == open {
		return
	}
	if open {
		if c.dialogs == nil {
			c.dialogs = make(map[string]bool)
		}
		c.dialogs[sid] = true
	} else {
		delete(c.dialogs, sid)
	}
	for _, r := range c.pending {
		if r.session != sid || !r.mutation || !blocksOnDialog(r.method) || strings.HasPrefix(r.method, "Input.") {
			continue
		}
		if open {
			r.dialogPaused = true
			r.scope.finishMutation()
		} else if r.dialogPaused {
			r.dialogPaused = false
			r.scope.startMutation()
		}
	}
}

type inputDialog struct {
	deferRelease func(method string, params map[string]any) bool
}

func (*inputDialog) Error() string { return ErrInputInterrupted.Error() }
func (*inputDialog) Unwrap() error { return ErrInputInterrupted }

// InterruptInput identifies the dialog that stopped this input. During takeover,
// the page can accept releases for that dialog without waiting for Chromium.
func InterruptInput(deferRelease func(method string, params map[string]any) bool) error {
	return &inputDialog{deferRelease: deferRelease}
}

type displayDialog struct {
	afterClose func(func()) func() bool
	replay     func(touch bool)
}

func (*displayDialog) Error() string { return ErrDisplayInterrupted.Error() }
func (*displayDialog) Unwrap() error { return ErrDisplayInterrupted }

// InterruptDisplay is the cancellation cause for an open JavaScript dialog.
// Only the interrupted page can request a replay, and only while it lives.
func InterruptDisplay(life context.Context, replay func(touch bool)) error {
	return &displayDialog{
		afterClose: func(f func()) func() bool { return context.AfterFunc(life, f) },
		replay:     replay,
	}
}

// Ordinary cancellation keeps the mutation in its takeover fence. An input
// that opened a dialog already reached the page. Its reply can wait for the answer.
func (c *Client) cancelRequest(r *request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[r.id] != r {
		return
	}
	if !r.mutation {
		delete(c.pending, r.id)
		return
	}
	cause := context.Cause(r.ctx)
	if dialog, ok := errors.AsType[*inputDialog](cause); ok && strings.HasPrefix(r.method, "Input.") {
		for key, p := range r.scope.held {
			if key.session == r.session {
				p.dialog = dialog
				r.scope.held[key] = p
			}
		}
		delete(c.pending, r.id)
		r.scope.complete(r, &response{})
		return
	}
	dialog, ok := errors.AsType[*displayDialog](cause)
	if !ok || !displayMetrics(r.method) {
		return
	}
	r.scope.complete(r, &response{})
	id, touch := r.id, r.method == "Emulation.setTouchEmulationEnabled"
	// Retain only the session and notification, never the command or its caller.
	late := &request{session: r.session, lateMetrics: func() { dialog.replay(touch) }}
	c.pending[id] = late
	late.stopLate = dialog.afterClose(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.pending, id)
	})
}

func displayMetrics(method string) bool {
	switch method {
	case "Emulation.setDeviceMetricsOverride",
		"Emulation.clearDeviceMetricsOverride",
		"Emulation.setTouchEmulationEnabled":
		return true
	default:
		return false
	}
}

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
	dialog     *inputDialog
	Type       string  `json:"type"`
	Key        string  `json:"key,omitempty"`
	Code       string  `json:"code,omitempty"`
	WindowsKey int     `json:"windowsVirtualKeyCode,omitempty"`
	Button     string  `json:"button,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
}

func (p release) afterDialog(method string) bool {
	if p.dialog == nil || p.dialog.deferRelease == nil {
		return false
	}
	params := map[string]any{"type": p.Type}
	if p.Type == "keyUp" {
		params["key"], params["code"], params["windowsVirtualKeyCode"] = p.Key, p.Code, p.WindowsKey
	} else {
		params["button"], params["x"], params["y"] = p.Button, p.X, p.Y
	}
	return p.dialog.deferRelease(method, params)
}

func isMutation(method string) bool {
	switch method {
	case "Runtime.evaluate", "Runtime.callFunctionOn",
		"DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.setFileInputFiles",
		"Page.navigate", "Page.navigateToHistoryEntry", "Page.reload",
		"Page.handleJavaScriptDialog", "Page.setWebLifecycleState",
		"Emulation.setEmulatedMedia":
		return true
	default:
		return displayMetrics(method) || strings.HasPrefix(method, "Input.")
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

func (s *Session) startMutation() {
	if s.active == 0 {
		s.drain = make(chan struct{})
	}
	s.active++
}

func (s *Session) submit(r *request) {
	s.startMutation()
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
	s.finishMutation()
}

func (s *Session) finishMutation() {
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
		if p.afterDialog(key.kind) {
			continue
		}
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
		if r.scope == s && r.mutation && !r.dialogPaused {
			sessions[r.session] = struct{}{}
			r.reply <- response{err: ErrControlLost}
			delete(c.pending, id)
		}
	}
	return sessions
}
