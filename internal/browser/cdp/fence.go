package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const pageNavigate = "Page.navigate"

// ErrOpenPublished ends only the wait for the first page. The tab now
// observes the load through page events and can accept Stop or a takeover.
var ErrOpenPublished = errors.New("the browser tab owns the first navigation")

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
			(r.scope.fence != nil || r.ctx.Err() != nil) {
			r.scope.deferInputLocked(sid, nil)
			c.retireMutationLocked(r)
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

func (c *Client) retireMutationLocked(r *request) {
	delete(c.pending, r.id)
	if !r.dialogPaused {
		r.dialogPaused = true
		r.scope.finishMutation()
	}
	r.reply <- response{err: ErrControlLost}
}

// A document challenge proves that Chromium started the navigation. Its
// reply can wait for the operator, who first needs control to answer.
func (c *Client) navigationSignInLocked(e Event) {
	var challenge struct{ RequestID, ResourceType string }
	if json.Unmarshal(e.Params, &challenge) != nil || challenge.RequestID == "" ||
		challenge.ResourceType != "Document" {
		return
	}
	var navigation *request
	for _, r := range c.pending {
		if r.session == e.SessionID && r.method == pageNavigate && r.mutation &&
			(navigation == nil || r.id > navigation.id) {
			navigation = r
		}
	}
	if navigation == nil {
		return
	}
	navigation.waitingForSignIn = true
	if navigation.scope.fence != nil {
		c.retireMutationLocked(navigation)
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
	if r.method == pageNavigate && errors.Is(cause, ErrOpenPublished) {
		c.retireMutationLocked(r)
		return
	}
	if strings.HasPrefix(r.method, inputPrefix) {
		if dialog, ok := errors.AsType[*inputDialog](cause); ok {
			r.scope.deferInputLocked(r.session, dialog)
			c.retireMutationLocked(r)
		} else if c.dialogs[r.session] {
			c.retireMutationLocked(r)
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
	root                    string
	fencedEpoch, generation uint64
	invalid                 bool
	fence                   *pendingFence
	drain                   chan struct{}
	active                  int
	held                    map[inputKey]release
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

// Owner commands cross the epoch fence even when they can run during a dialog.
// The guard and background history reads use epoch zero.
func (r *request) fenced() bool {
	return r.mutation || r.epoch != 0 && (r.method == "Page.stopLoading" ||
		r.method == "Page.resetNavigationHistory" || r.method == "Page.getNavigationHistory")
}

func isMutation(method string) bool {
	switch method {
	case "Runtime.evaluate", "Runtime.callFunctionOn",
		"DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.setFileInputFiles",
		pageNavigate, "Page.navigateToHistoryEntry", "Page.reload",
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

// TakeoverDone lets a background reader watch the exact transfer that
// interrupted it. Other errors return a nil channel.
func TakeoverDone(err error) <-chan struct{} {
	if f, ok := errors.AsType[*pendingFence](err); ok {
		return f.done
	}
	return nil
}

// WaitForTakeover returns the interrupted driver's generation only after a successful takeover.
func WaitForTakeover(ctx context.Context, err error) (uint64, bool) {
	fence, ok := errors.AsType[*pendingFence](err)
	if !ok {
		return 0, false
	}
	select {
	case <-ctx.Done():
		return 0, false
	case <-fence.done:
		return fence.generation, fence.generation != 0 && ctx.Err() == nil
	}
}

func (r *request) rejection() error {
	s := r.scope
	if s.invalid {
		return ErrControlLost
	}
	if !r.fenced() {
		return nil
	}
	if r.epoch == 0 && s.fence != nil {
		return s.fence
	}
	if s.fence != nil || r.epoch > 0 && r.epoch < s.fencedEpoch {
		return ErrControlLost
	}
	return nil
}

func (s *Session) startMutation() {
	if s.active == 0 {
		s.drain = make(chan struct{})
	}
	s.active++
}

func (s *Session) complete(r *request, res *response) {
	if err := r.rejection(); err != nil && (res.err == nil || r.epoch != 0) {
		res.err = err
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
	if s.fence != nil {
		if newEpoch > s.fencedEpoch {
			s.fence.cancel()
		}
		c.mu.Unlock()
		return ErrControlLost
	}
	s.fencedEpoch = newEpoch
	work, stop := context.WithCancel(context.Background())
	f := &pendingFence{session: s, ctx: work, cancel: stop, done: make(chan struct{})}
	s.fence = f
	c.fences[f] = struct{}{}
	for _, r := range c.pending {
		if r.scope == s && r.waitingForSignIn {
			c.retireMutationLocked(r)
		}
	}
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
		case <-work.Done():
			failure = work.Err()
		}
	}
	return f.finishDrain(deadline, failure)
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
