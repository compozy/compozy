package headless

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver"
)

const (
	targetPage          = "page"
	targetAttachedEvent = "Target.attachedToTarget"
	targetDetachedEvent = "Target.detachedFromTarget"
)

type Driver struct {
	identity                map[string]any
	pages                   map[string]bool
	control                 *cdp.Session
	proc                    *process
	target, root, contextID string
	release                 func() error
	cancel                  context.CancelFunc
	eventsDone              chan struct{}
	once                    sync.Once
	closeErr                error
	input                   sync.RWMutex
	mu                      sync.Mutex
	sessions                map[string]string
	subscribers             map[chan cdp.Event]struct{}
	documents               map[string]document
	closed                  bool
	droppedTelemetry        uint64
	eventCapacity           int
}

type attachment struct {
	Waiting bool   `json:"waitingForDebugger"`
	Session string `json:"sessionId"`
	Target  struct {
		ID     string `json:"targetId"`
		Opener string `json:"openerId"`
		Type   string `json:"type"`
	} `json:"targetInfo"`
}

func openDriver(ctx context.Context, p *process, ephemeral bool) (_ *Driver, err error) {
	boot, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	d := &Driver{
		proc: p, cancel: cancel, eventsDone: make(chan struct{}),
		subscribers: make(map[chan cdp.Event]struct{}), documents: make(map[string]document),
	}
	defer func() {
		if err != nil {
			cancel()
			if d.sessions != nil {
				<-d.eventsDone
			}
			err = errors.Join(err, d.dispose(ctx))
		}
	}()
	params := map[string]any{"url": "about:blank"}
	if ephemeral {
		var created struct {
			ID string `json:"browserContextId"`
		}
		if err := p.client.Call(
			boot,
			"",
			0,
			"Target.createBrowserContext",
			map[string]bool{"disposeOnDetach": true},
			&created,
		); err != nil {
			return nil, err
		}
		if created.ID == "" {
			return nil, errors.New("missing Chromium browser context")
		}
		d.contextID = created.ID
		params["browserContextId"] = d.contextID
	}
	d.target, d.root, err = p.createPage(boot, params)
	if err != nil {
		return nil, err
	}
	if err := d.configureIdentity(boot); err != nil {
		return nil, err
	}
	// The process observer has already matched the paused page. Subscribe
	// only when the driver can drain the pipe.
	events, err := p.client.SubscribeEvents(life)
	if err != nil {
		return nil, err
	}
	d.control = p.client.NewSession(d.root)
	d.sessions = map[string]string{d.root: d.target}
	go d.forward(life, events)
	if err := d.control.SetAutoAttach(boot, d.root); err != nil {
		return nil, err
	}
	if err := d.Call(boot, "", 0, "Page.enable", nil, nil); err != nil {
		return nil, err
	}
	if err := d.Call(boot, "", 0, resumeDebugger, nil, nil); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Driver) forward(ctx context.Context, events <-chan cdp.Event) {
	defer close(d.eventsDone)
	defer d.control.EndTarget()
	defer d.cancel()
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.closed = true
		for ch := range d.subscribers {
			close(ch)
		}
		clear(d.subscribers)
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok || !d.route(e) {
				return
			}
		}
	}
}

func (d *Driver) route(e cdp.Event) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, owned := d.sessions[e.SessionID]
	if e.Method == targetAttachedEvent || e.Method == targetDetachedEvent {
		var a attachment
		if err := json.Unmarshal(e.Params, &a); err != nil {
			return false
		}
		if e.SessionID == "" {
			if e.Method == targetAttachedEvent {
				owned = hasOpener(d.sessions, a.Target.Opener)
			} else {
				_, owned = d.sessions[a.Session]
			}
		}
		if !owned {
			return true
		}
		if e.Method == targetAttachedEvent {
			d.sessions[a.Session] = a.Target.ID
			if a.Target.Type == targetPage || a.Target.Type == "iframe" {
				if d.pages == nil {
					d.pages = make(map[string]bool)
				}
				d.pages[a.Session] = true
			}
		} else {
			if a.Session == d.root {
				return false
			}
			delete(d.sessions, a.Session)
			delete(d.pages, a.Session)
		}
	}
	if !owned {
		return true
	}
	if e.SessionID == d.root {
		e.SessionID = ""
	}
	if e.Method == "Page.frameNavigated" {
		var msg struct {
			Frame frame `json:"frame"`
		}
		if err := json.Unmarshal(e.Params, &msg); err != nil {
			return false
		}
		d.record(msg.Frame)
	}
	return d.publishLocked(e)
}

func (d *Driver) publishLocked(e cdp.Event) bool {
	for ch := range d.subscribers {
		if driver.DiscardTelemetry(e.Method, len(ch), cap(ch)) {
			d.droppedTelemetry++
			driver.LogTelemetryDrop("headless", d.droppedTelemetry)
			continue
		}
		select {
		case ch <- e:
		default:
			return false
		}
	}
	return true
}

func (d *Driver) EventOrder() uint64 { return d.proc.client.EventOrder() }

func (d *Driver) SubscribeEvents(ctx context.Context) (<-chan cdp.Event, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, os.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan cdp.Event, driver.EventCapacity(d.eventCapacity))
	d.subscribers[ch] = struct{}{}
	context.AfterFunc(ctx, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if _, ok := d.subscribers[ch]; ok {
			delete(d.subscribers, ch)
			close(ch)
		}
	})
	return ch, nil
}

func (d *Driver) session(id string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id == "" {
		id = d.root
	}
	if d.closed {
		return "", os.ErrClosed
	}
	if _, ok := d.sessions[id]; !ok {
		return "", cdp.ErrTargetDetached
	}
	return id, nil
}

func (d *Driver) Call(ctx context.Context, id string, epoch uint64, method string, params, result any) error {
	if changesFocus(method) {
		d.input.RLock()
		defer d.input.RUnlock()
	}
	session, err := d.session(id)
	if err != nil {
		return err
	}
	// A popup can send its first request before the resume reply arrives.
	if method == resumeDebugger && d.pageSession(session) {
		if session != d.root {
			return d.control.ResumeWithUserAgent(ctx, session, d.identity)
		}
		if err := d.control.Call(ctx, session, 0, overrideUserAgent, d.identity, nil); err != nil {
			return err
		}
	}
	return d.control.Call(ctx, session, epoch, method, params, result)
}

// NavigationAborted identifies the request Chromium stopped before committing a document.
type NavigationAborted struct{ LoaderID string }

func (*NavigationAborted) Error() string { return "Chromium canceled the navigation" }

// NavigationError keeps the CDP failure separate from the message shown to the user.
type NavigationError struct {
	LoaderID string
	Code     string
}

var _ error = (*NavigationError)(nil)

func (*NavigationError) Error() string { return "could not navigate to the requested URL in Chromium" }

func (d *Driver) Navigate(ctx context.Context, id string, epoch uint64, url string) error {
	var nav struct {
		LoaderID string `json:"loaderId"`
		Error    string `json:"errorText"`
	}
	if err := d.Call(ctx, id, epoch, "Page.navigate", map[string]string{"url": url}, &nav); err != nil {
		return err
	}
	if nav.Error == "net::ERR_ABORTED" {
		return &NavigationAborted{LoaderID: nav.LoaderID}
	}
	if nav.Error != "" {
		return &NavigationError{LoaderID: nav.LoaderID, Code: nav.Error}
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	err := d.Call(probe, id, epoch, "Runtime.evaluate", map[string]string{"expression": "void 0"}, nil)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		terminate, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		return errors.Join(err, d.Call(terminate, id, 0, "Runtime.terminateExecution", nil, nil))
	}
	return err
}

// ClosePopup uses the browser connection. The popup session can disappear
// before Chromium sends the reply to Target.closeTarget.
func (d *Driver) ClosePopup(ctx context.Context, sid, target string) error {
	d.mu.Lock()
	owned := !d.closed && sid != d.root && target != "" && target != d.target && d.sessions[sid] == target
	d.mu.Unlock()
	if !owned {
		return os.ErrClosed
	}
	if err := d.proc.closeTarget(ctx, target); err != nil {
		// A session detach alone does not mean that the target has closed.
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed && d.sessions[sid] == target {
		// Keep routing events until detach, but do not dispose of this target twice.
		d.sessions[sid] = ""
	}
	return nil
}

func (d *Driver) dispose(ctx context.Context) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	// Chromium closes all targets in a private context together.
	if d.contextID != "" {
		return d.proc.client.Call(
			cleanup,
			"",
			0,
			"Target.disposeBrowserContext",
			map[string]string{"browserContextId": d.contextID},
			nil,
		)
	}
	var result error
	for _, target := range d.sessions {
		if target != "" && target != d.target {
			result = errors.Join(result, d.proc.closeTarget(cleanup, target))
		}
	}
	if d.target != "" {
		result = errors.Join(result, d.proc.closeTarget(cleanup, d.target))
	}
	return result
}

// ProcessDone reports Chromium exit after a failed target close.
func (d *Driver) ProcessDone() <-chan struct{} { return d.proc.exited }

func (d *Driver) Close(ctx context.Context) error {
	d.once.Do(func() {
		d.cancel()
		<-d.eventsDone
		d.closeErr = errors.Join(d.dispose(ctx), d.release())
	})
	return d.closeErr
}

func (d *Driver) DriverGeneration() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	generation := d.control.DriverGeneration()
	if d.closed && generation == 1 {
		return generation + 1
	}
	return generation
}

func (d *Driver) FenceTakeover(ctx context.Context, newEpoch uint64) error {
	return d.control.FenceTakeover(ctx, newEpoch)
}
