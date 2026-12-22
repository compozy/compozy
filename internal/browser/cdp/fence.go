package cdp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

var ErrControlLost = errors.New("browser_control_lost")

var ErrDisplayInterrupted = errors.New("browser display update interrupted by a JavaScript dialog")

var ErrInputInterrupted = errors.New("browser input opened a dialog")

var ErrDialogPending = errors.New("a JavaScript dialog is open")

const (
	answerDialog = "Page.handleJavaScriptDialog"
	inputPrefix  = "Input."
	keyUp        = "keyUp"
)

func blocksOnDialog(method string) bool {
	return method != answerDialog && !displayMetrics(method)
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
		c.interruptInputsLocked(sid)
	} else {
		delete(c.dialogs, sid)
	}
	for _, r := range c.pending {
		if r.session != sid || !r.mutation || !blocksOnDialog(r.method) || strings.HasPrefix(r.method, inputPrefix) {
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

func (c *Client) interruptInputsLocked(sid string) {
	// An ordinary takeover can cancel the caller before the tab sees the alert.
	// First identify any interrupted presses, independent of map order.
	for _, r := range c.pending {
		if r.session == sid && r.mutation && r.fenceRelease == nil && strings.HasPrefix(r.method, inputPrefix) &&
			(r.scope.fencing || r.ctx.Err() != nil) {
			r.scope.deferInputLocked(sid, nil)
			c.retireInputLocked(r)
		}
	}
	for id, r := range c.pending {
		if r.session == sid && r.fenceRelease != nil {
			// The release itself opened the dialog. Never send it twice.
			delete(c.pending, id)
			if r.mutation {
				r.scope.finishMutation()
			}
			r.reply <- response{err: ErrInputInterrupted}
		}
	}
}

func (c *Client) retireInputLocked(r *request) {
	delete(c.pending, r.id)
	r.dialogPaused = true
	r.scope.finishMutation()
	r.reply <- response{err: ErrControlLost}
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
	if strings.HasPrefix(r.method, inputPrefix) {
		if dialog, ok := errors.AsType[*inputDialog](cause); ok {
			r.scope.deferInputLocked(r.session, dialog)
			c.retireInputLocked(r)
		} else if c.dialogs[r.session] {
			c.retireInputLocked(r)
		}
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

func (s *Session) deferInputLocked(sid string, dialog *inputDialog) {
	for key, p := range s.held {
		if key.session == sid {
			p.dialog = dialog
			s.held[key] = p
		}
	}
	// The press opened the dialog while the fence was sending its release.
	// Chromium can acknowledge this release without delivering it to the page.
	for id, r := range s.client.pending {
		if r.scope == s && r.session == sid && r.fenceRelease != nil && !r.mutation {
			delete(s.client.pending, id)
			r.reply <- response{err: ErrDialogPending}
		}
	}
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

func isMutation(method string) bool {
	switch method {
	case "Runtime.evaluate", "Runtime.callFunctionOn",
		"DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.setFileInputFiles",
		"Page.navigate", "Page.navigateToHistoryEntry", "Page.reload",
		answerDialog, "Page.setWebLifecycleState",
		"Emulation.setEmulatedMedia":
		return true
	default:
		return displayMetrics(method) || strings.HasPrefix(method, inputPrefix)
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
	failure = s.finishDrain(deadline, failure)
	c.mu.Lock()
	defer c.mu.Unlock()
	s.fencing = false
	if failure != nil || c.err != nil {
		clear(s.held)
		delete(c.holders, s)
		s.invalid = true
		s.generation++
		return errors.Join(ErrControlLost, failure, c.err)
	}
	return nil
}

func (s *Session) finishDrain(ctx context.Context, failure error) error {
	c := s.client
	c.mu.Lock()
	held := maps.Clone(s.held)
	// Only a new cancellation can now change the release decision at admission.
	for key, p := range held {
		if p.dialog != nil {
			p.dialog = nil
			s.held[key] = p
		}
	}
	var stalled []*request
	if errors.Is(failure, context.DeadlineExceeded) && len(held) != 0 {
		for _, r := range c.pending {
			if r.scope == s && r.mutation && !r.dialogPaused {
				stalled = append(stalled, r)
			}
		}
	}
	c.mu.Unlock()
	if failure == nil {
		return s.releaseHeld(ctx, held)
	}
	// Keep the press registered while the emergency release can still meet
	// its dialog. Reserve part of the cleanup deadline for a real renderer hang.
	rescue, stop := context.WithTimeout(context.WithoutCancel(ctx), 100*time.Millisecond)
	defer stop()
	if len(stalled) != 0 {
		release, cancel := context.WithTimeout(rescue, 50*time.Millisecond)
		err := s.releaseHeld(release, held)
		cancel()
		if err == nil && s.stoppedForDialog(stalled) {
			return nil
		}
		failure = errors.Join(failure, err)
		held = nil
	}
	for session := range s.interrupt() {
		failure = errors.Join(failure, s.call(rescue, session, 0, "Runtime.terminateExecution", nil, nil, false))
	}
	return errors.Join(failure, s.releaseHeld(rescue, held))
}

// A late reply alone cannot recover a timeout. Each outstanding operation
// must have stopped for a dialog during the emergency release.
func (s *Session) stoppedForDialog(stalled []*request) bool {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	for _, r := range stalled {
		if !r.dialogPaused {
			return false
		}
	}
	return len(stalled) != 0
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
		if err := s.send(r, p, nil); errors.Is(err, ErrInputInterrupted) {
			return nil
		} else if err != nil {
			return err
		}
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
