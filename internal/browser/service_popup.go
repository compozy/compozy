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
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

const popupTimeout = 10 * time.Second

// A popup retains Chromium's original target and opener. Its root is a flattened child session.
type popupPage struct {
	PageDriver
	opener      *liveTab
	tab         *liveTab
	sid, target string
	mu          sync.Mutex
	closed      bool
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
	p.mu.Unlock()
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

func (p *popupPage) SubscribeScreencast(ctx context.Context) (<-chan CDPEvent, error) {
	return p.subscribe(ctx, headless.ScreencastFrameEvent)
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
	p.mu.Unlock()
	err := p.PageDriver.Call(ctx, "", 0, "Target.closeTarget", map[string]string{"targetId": p.target}, nil)
	if err != nil {
		err = p.PageDriver.Call(ctx, p.sid, 0, "Page.close", nil, nil)
	}
	if page, ok := p.PageDriver.(*headlessPage); ok && err == nil {
		page.PopupClosed(p.target)
	}
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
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
	m := t.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed && m.tabs[t.id] == t && t.ready {
		m.cleanup.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), popupTimeout)
			defer cancel()
			if err := m.closeTab(ctx, t, reason); err != nil && !errors.Is(err, missingTab()) {
				slog.WarnContext(ctx, "Cannot close the popup.", fieldTabID, t.id)
			}
		})
	}
}

// Chromium emits windowOpen before target attachment. Only a registered child has a usable tab ID.
func (t *liveTab) expectPopup() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.popupResult = make(chan string, 1)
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
		subs: make(map[chan CDPEvent]string),
	}
	if t.popups == nil {
		t.popups = make(map[string]*popupPage)
	}
	t.popups[p.sid] = p
	if result := t.pendingPopup(); result != nil {
		defer func() {
			var id string
			if p.tab != nil {
				id = p.tab.id
			}
			select {
			case result <- id:
			default:
			}
		}()
	}
	if _, nested := t.driver.(*popupPage); nested {
		return p.Close(ctx)
	}
	if err := t.guard(ctx, p.sid, targetPage); err != nil {
		return p.Close(ctx)
	}
	return nil
}

func (t *liveTab) startPopup(sid string) {
	p := t.popups[sid]
	if p == nil {
		return
	}
	ctx, cancel := context.WithTimeout(t.media.life, popupTimeout)
	defer cancel()
	if err := t.registerPopup(ctx, p); err != nil {
		p.tab = nil
		clean, stop := context.WithTimeout(context.WithoutCancel(ctx), popupTimeout)
		defer stop()
		if closeErr := p.Close(clean); closeErr != nil {
			slog.WarnContext(ctx, "Cannot close the rejected popup.", fieldTabID, t.id)
		}
		return
	}
	// Resuming Chromium may wait for Fetch. The opener must keep forwarding the paused request.
	t.workers.Go(func() {
		boot, stop := context.WithTimeout(t.media.life, popupTimeout)
		defer stop()
		if err := p.resume(boot); err != nil {
			p.tab.retirePopup(CloseCrashed)
		}
	})
}

func (p *popupPage) resume(ctx context.Context) error {
	t := p.tab
	if err := p.Call(ctx, "", 0, "Runtime.runIfWaitingForDebugger", nil, nil); err != nil {
		return err
	}
	if err := t.enablePage(ctx, ""); err != nil {
		return err
	}
	view := t.snapshot()
	if err := t.initializeDisplay(ctx, view.Viewport, view.ColorScheme); err != nil {
		return err
	}
	p.opener.broadcastMedia(map[string]string{
		fieldType: "popup", fieldTabID: t.id, "opener_tab_id": p.opener.id, fieldURL: view.URL,
	})
	t.queueMetadata()
	return nil
}

func (t *liveTab) registerPopup(ctx context.Context, p *popupPage) (err error) {
	m := t.manager
	view := t.snapshot()
	origin := TabOrigin{CreatorKind: t.owner.Kind, Background: t.owner.Kind == ActorAgent}
	if view.Origin != nil {
		origin = *view.Origin
	}
	child := m.newLiveTab(t.owner, "brw_"+strings.ToLower(rand.Text()), OpenRequest{
		BrowserProfile: view.BrowserProfile, Runtime: RuntimeHeadless, URL: blankURL, Viewport: view.Viewport,
		zoom: view.Zoom, colorScheme: view.ColorScheme, origin: origin,
	})
	child.info.OpenerTabID = t.id
	child.profileGeneration, child.createdAfter = t.profileGeneration, t.createdAfter
	if _, err := m.reserve(child, false, false); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			m.mu.Lock()
			delete(m.tabs, child.id)
			m.mu.Unlock()
			m.dropLogin(child)
			err = errors.Join(err, child.stop(ctx))
		}
	}()
	if t.lease != nil {
		if _, err := t.lease.Acquire(child.id, RuntimeHeadless, false); err != nil {
			return err
		}
		child.lease = t.lease
	}
	p.tab = child
	child.driver = p
	child.control = NewSessionControl(p)
	child.hub = NewStreamHub(t.owner.ProfileID, t.owner.WorkspaceID, child.id, m.tickets, child.control)
	if err := m.openLogin(ctx, child, false, t.id); err != nil {
		return err
	}
	child.logs = NewLogBuffers(child.id, child.values)
	child.media.manager = m
	child.media.mainFrameID = p.target
	if err := child.startWorkers(ctx, &m.cfg); err != nil {
		return err
	}
	if err := m.persist(ctx, child, saveNewTab); err != nil {
		return err
	}
	m.mu.Lock()
	if m.closed || m.tabs[t.id] != t || (!t.ready && !t.opening) || m.removing[t.owner.WorkspaceID] != "" {
		m.mu.Unlock()
		if !child.profile.Ephemeral {
			return errors.Join(denied(), m.markClosed(ctx, child.owner, child.id))
		}
		return denied()
	}
	child.opening = false
	child.ready = true
	m.mu.Unlock()
	return nil
}
