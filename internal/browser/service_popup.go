package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

const popupTimeout = 10 * time.Second

// A popup retains Chromium's original target and opener. Its root is a flattened child session.
type popupPage struct {
	window   windowOpen
	probe    chan struct{}
	decided  atomic.Bool
	resolved sync.Once

	PageDriver
	opener      *liveTab
	tab         *liveTab
	sid, target string
	mu          sync.Mutex
	closed      bool
	waiting     bool
	subs        map[chan CDPEvent]string
	epoch       uint64
}

func (p *popupPage) session(sid string, epoch uint64) (string, uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || epoch != 0 && epoch < p.epoch {
		return "", 0, controlLost()
	}
	if sid == "" {
		sid = p.sid
	}
	if epoch != 0 {
		epoch = p.opener.control.Observe().Epoch
	}
	return sid, epoch, nil
}

func (p *popupPage) Call(ctx context.Context, sid string, epoch uint64, method string, params, result any) error {
	sid, epoch, err := p.session(sid, epoch)
	if err != nil {
		return err
	}
	return p.PageDriver.Call(ctx, sid, epoch, method, params, result)
}

func (p *popupPage) FillFocusedIfMatched(
	ctx context.Context, sid string, epoch uint64, binding FocusedReceiverBinding, text string,
) error {
	sid, epoch, err := p.session(sid, epoch)
	if err != nil {
		return err
	}
	return p.PageDriver.FillFocusedIfMatched(ctx, sid, epoch, binding, text)
}

// Drain the shared connection without advancing the opener's independent ownership epoch.
func (p *popupPage) FenceTakeover(ctx context.Context, epoch uint64) error {
	p.mu.Lock()
	p.epoch = epoch
	closed := p.closed
	p.mu.Unlock()
	// A fence after detach would interrupt the opener's title read.
	if closed {
		return nil
	}
	return p.PageDriver.FenceTakeover(ctx, p.opener.control.Observe().Epoch)
}

func (p *popupPage) NotifyPointer(ctx context.Context, e PointerEvent) error {
	return (&headlessPage{viewers: p.tab.hub.Viewers}).NotifyPointer(ctx, e)
}

func (p *popupPage) SetAgentTurnActive(ctx context.Context, active bool) error {
	return (&headlessPage{viewers: p.tab.hub.Viewers}).SetAgentTurnActive(ctx, active)
}

func (p *popupPage) SubscribeEvents(ctx context.Context) (<-chan CDPEvent, error) {
	return p.subscribe(ctx, "")
}

func (p *popupPage) subscribe(ctx context.Context, method string) (<-chan CDPEvent, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, os.ErrClosed
	}
	ch := make(chan CDPEvent, 256)
	p.subs[ch] = method
	context.AfterFunc(ctx, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if _, ok := p.subs[ch]; ok {
			delete(p.subs, ch)
			close(ch)
		}
	})
	return ch, nil
}

func (p *popupPage) send(e CDPEvent) {
	if e.SessionID == p.sid {
		e.SessionID = ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch, method := range p.subs {
		if method != "" && (e.SessionID != "" || e.Method != method) {
			continue
		}
		select {
		case ch <- e:
		default:
			delete(p.subs, ch)
			close(ch)
		}
	}
}

func (p *popupPage) Close(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	if p.waiting {
		// Register before runIfWaiting can observe closed and exit. That
		// worker or the attaching event worker still holds the group open.
		p.opener.workers.Go(func() {
			err := headless.ClosePausedPage(context.WithoutCancel(ctx), p.targetDriver(), p.sid, p.closeTarget)
			if err != nil && !errors.Is(err, os.ErrClosed) {
				slog.WarnContext(
					ctx,
					"Cannot close the rejected browser popup.",
					fieldTabID,
					p.opener.id,
					"cause",
					diagnostics.FailureReason(err),
				)
				p.opener.failEventWorker(p.opener.media.life, pageFailure(err))
			}
		})
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	err := p.closeTarget(ctx)
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

func (p *popupPage) targetDriver() PageDriver {
	driver := p.PageDriver
	if parent, ok := driver.(*popupPage); ok {
		driver = parent.PageDriver
	}
	return driver
}

func (p *popupPage) closeTarget(ctx context.Context) error {
	driver := p.targetDriver()
	if page, ok := driver.(*headlessPage); ok {
		return page.ClosePopup(ctx, p.sid, p.target)
	}
	return headless.ClosePageTarget(ctx, driver, p.target)
}

func (p *popupPage) runIfWaiting(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return os.ErrClosed
	}
	// Fetch can deliver the first request before Chromium replies to resume.
	// The probe already owns the release when that request triggers a close.
	p.waiting = false
	p.mu.Unlock()
	return p.PageDriver.Call(ctx, p.sid, 0, "Runtime.runIfWaitingForDebugger", nil, nil)
}

// Only the opener's event worker changes the routing table. Never deliver child events to the opener.
func (t *liveTab) routePopup(e CDPEvent) bool {
	if len(t.popups) == 0 {
		return false
	}
	page := t.popups[e.SessionID]
	if e.Method == cdpTargetDetachedFromTarget || e.Method == targetAttached {
		var event pageEvent
		if json.Unmarshal(e.Params, &event) != nil {
			return false
		}
		if e.Method == cdpTargetDetachedFromTarget {
			child := t.popups[event.SessionID]
			if child != nil && child.sid == event.SessionID {
				t.detachPopup(child)
				return true
			}
			if child != nil {
				page = child
			}
			delete(t.popups, event.SessionID)
		} else {
			if page == nil {
				page = t.popupOpener(event.TargetInfo.OpenerID)
			}
			if page != nil {
				t.popups[event.SessionID] = page
			}
		}
	}
	if page == nil {
		return false
	}
	if page.probe != nil && e.Method == cdpFetchRequestPaused && e.SessionID == page.sid {
		return t.popupRequestPaused(page, e)
	}
	page.send(e)
	return true
}

func (t *liveTab) popupOpener(target string) *popupPage {
	if target != "" {
		for _, page := range t.popups {
			if page.target == target {
				return page
			}
		}
	}
	return nil
}

func (t *liveTab) detachPopup(child *popupPage) {
	if child.probe != nil && child.decided.CompareAndSwap(false, true) {
		close(child.probe)
		t.resolvePopup(child, "")
	}
	for sid, page := range t.popups {
		if page == child {
			delete(t.popups, sid)
		}
	}
	child.mu.Lock()
	child.closed = true
	child.mu.Unlock()
	if child.tab != nil {
		child.tab.retirePopup(CloseByPage)
	}
}

func (t *liveTab) retirePopup(reason CloseReason) {
	t.retirePopupAt(reason, "")
}

// Chromium emits windowOpen before target attachment. Only a registered child has a usable tab ID.
func (t *liveTab) expectPopup(raw json.RawMessage) {
	var event struct{ URL string }
	if json.Unmarshal(raw, &event) != nil {
		return
	}
	open := &windowOpen{address: event.URL, result: make(chan string, 1), cause: t.control.effect(effectPage, nil)}
	// Chromium can reject a window without attaching a target. A request
	// without a gesture already has a final decision if it has an address.
	open.reported = open.cause == nil && open.address != ""
	t.mu.Lock()
	open.document = t.media.document
	t.popupResult = open.result
	t.media.windowOpen = open
	t.mu.Unlock()
	if open.reported {
		t.popupNotice(*open, "")
		open.result <- ""
	}
}

func (t *liveTab) pendingPopup() chan string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.popupResult
}

func actionPopupID(ctx context.Context, result <-chan string) string {
	wait, cancel := context.WithTimeout(ctx, popupTimeout)
	defer cancel()
	select {
	case id := <-result:
		return id
	case <-wait.Done():
		return ""
	}
}

func (t *liveTab) attachPopup(ctx context.Context, event pageEvent) error {
	p := &popupPage{
		PageDriver: t.driver, opener: t, sid: event.SessionID, target: event.TargetInfo.TargetID,
		subs: make(map[chan CDPEvent]string), waiting: event.WaitingForDebugger,
	}
	if t.popups == nil {
		t.popups = make(map[string]*popupPage)
	}
	t.popups[p.sid] = p
	p.window = t.popupWindow(event)
	if p.window.cause == nil {
		t.resolvePopup(p, "")
		return p.Close(ctx)
	}
	if !event.TargetInfo.CanAccessOpener && p.window.address != blankURL {
		p.probe = make(chan struct{})
	}
	if err := t.guard(ctx, p.sid, targetPage); err != nil {
		p.probe = nil
		t.resolvePopup(p, "")
		return p.Close(ctx)
	}
	return nil
}

func (t *liveTab) startPopup(sid string) {
	p := t.popups[sid]
	if p == nil {
		return
	}
	if p.probe != nil {
		t.probePopup(p)
		return
	}
	t.startDependent(p, false)
}

func (t *liveTab) startDependent(p *popupPage, resumed bool) {
	ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
	defer cancel()
	_, nested := t.driver.(*popupPage)
	hidden := p.window.actor().Kind == ActorAgent && !t.control.onScreen()
	if nested || hidden || t.registerPopup(ctx, p) != nil {
		t.resolvePopup(p, "")
		p.tab = nil
		clean, stop := context.WithTimeout(context.WithoutCancel(ctx), popupTimeout)
		defer stop()
		if closeErr := p.Close(clean); closeErr != nil {
			slog.WarnContext(
				ctx,
				"Cannot close the rejected popup.",
				fieldTabID,
				t.id,
				"cause",
				diagnostics.FailureReason(closeErr),
			)
		}
		return
	}
	t.resolvePopup(p, p.tab.id)
	// Resuming Chromium may wait for Fetch. The opener must keep forwarding the paused request.
	t.workers.Go(func() {
		boot, stop := context.WithTimeout(t.media.life, popupTimeout)
		defer stop()
		if err := p.resume(boot, resumed); err != nil && t.media.life.Err() == nil && !p.stopped() {
			p.tab.failPopup(t.media.life, t.id, err)
		}
	})
}

func (p *popupPage) stopped() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed || p.tab.driverStopped()
}

func (p *popupPage) resume(ctx context.Context, resumed bool) error {
	t := p.tab
	generation := p.DriverGeneration()
	if !resumed {
		if err := p.runIfWaiting(ctx); err != nil {
			return err
		}
	}
	if err := t.enablePage(ctx, ""); err != nil {
		return err
	}
	// The child is already visible. A transfer on either tab can fence a
	// display command. Only repeat display work, never the release or binding.
	if err := t.until(ctx, func() (bool, error) {
		if p.stopped() {
			return false, os.ErrClosed
		}
		err := p.initializeDisplay(ctx)
		if err != nil && errors.Is(driverError(err), controlLost()) && p.DriverGeneration() == generation {
			return false, nil
		}
		return true, err
	}); err != nil {
		return err
	}
	t.queueMetadata()
	return nil
}

// A viewer can set the popup size and theme as soon as it becomes ready.
// Read both under the writer lock and keep any metrics already published.
func (p *popupPage) initializeDisplay(ctx context.Context) error {
	t := p.tab
	state := &t.media.viewport
	if err := state.lockUpdate(ctx); err != nil {
		return err
	}
	defer state.unlockUpdate()
	view := t.snapshot()
	if view.Control.Draining || p.opener.control.Observe().Draining {
		return controlLost()
	}
	if state.current == (Viewport{}) {
		box, err := normalizeViewport(view.Viewport)
		if err != nil {
			return err
		}
		if err := t.resizeMediaLocked(ctx, view.Control.Epoch, box); err != nil {
			if errors.Is(err, errInputOpenedDialog) {
				// A popup can run its own script before a viewer reports a size.
				state.box = box
				state.deferred.metrics = true
				state.deferred.theme = state.deferred.theme || view.ColorScheme != systemColorScheme
				return nil
			}
			return err
		}
	}
	if view.ColorScheme == systemColorScheme {
		return nil
	}
	err := t.applyTheme(ctx, view.Control.Epoch, view.ColorScheme)
	if errors.Is(err, errInputOpenedDialog) {
		state.deferred.theme = true
		return nil
	}
	return err
}

func (t *liveTab) registerPopup(ctx context.Context, p *popupPage) (err error) {
	m := t.manager
	view := t.snapshot()
	actor, request := m.popupRequest(t, p.window.actor(), OpenRequest{
		BrowserProfile: view.BrowserProfile, Runtime: RuntimeHeadless, URL: blankURL, Viewport: view.Viewport,
		zoom: view.Zoom, colorScheme: view.ColorScheme})
	child := m.newLiveTab(actor, "brw_"+strings.ToLower(rand.Text()), request)
	child.profileGeneration, child.createdAfter = t.profileGeneration, t.createdAfter
	if _, err := m.reserve(ctx, child, &request); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			m.mu.Lock()
			delete(m.pending, child.pageKey())
			if m.tabs[child.id] == child {
				delete(m.tabs, child.id)
			}
			m.mu.Unlock()
			m.dropLogin(child)
			err = errors.Join(err, child.stop(ctx))
		}
	}()
	if t.lease != nil {
		if _, err := t.lease.Acquire(child.pageKey(), RuntimeHeadless, false); err != nil {
			return err
		}
		child.lease = t.lease
	}
	p.tab = child
	child.driver = p
	child.control = NewSessionControl(p)
	child.hub = child.newHub()
	if err := m.openLogin(ctx, child, false, t.id); err != nil {
		return err
	}
	child.logs = NewLogBuffers(child.id, child.values)
	child.media.manager = m
	child.media.mainFrameID = p.target
	if err := child.startWorkers(ctx, &m.cfg); err != nil {
		return err
	}
	if err := m.savePending(ctx, child, saveNewTab); err != nil {
		return err
	}
	if m.closed || m.tabs[t.id] != t || (!t.ready && !t.opening) || m.removing[t.owner.WorkspaceID] != "" {
		m.mu.Unlock()
		if !child.profile.Ephemeral {
			return errors.Join(denied(), m.closePending(ctx, child))
		}
		return denied()
	}
	child.opening = false
	child.ready = true
	result := child.viewLocked(ctx, actor)
	m.mu.Unlock()
	m.opened(ctx, actor, &result, false, false)
	return nil
}
