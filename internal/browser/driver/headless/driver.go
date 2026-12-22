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

const targetAttachedEvent = "Target.attachedToTarget"

type Driver struct {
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
	subscribers             map[chan cdp.Event]string
	documents               map[string]document
	closed                  bool
	droppedTelemetry        uint64
}

type attachment struct {
	Session string `json:"sessionId"`
	Target  struct {
		ID     string `json:"targetId"`
		Opener string `json:"openerId"`
	} `json:"targetInfo"`
}

func openDriver(ctx context.Context, p *process, ephemeral bool) (_ *Driver, err error) {
	boot, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	d := &Driver{
		control: p.client.NewSession(), proc: p, cancel: cancel, eventsDone: make(chan struct{}),
		subscribers: make(map[chan cdp.Event]string), documents: make(map[string]document),
	}
	defer func() {
		if err != nil {
			cancel()
			err = errors.Join(err, d.dispose(ctx))
		}
	}()
	events, err := p.client.SubscribeEvents(life)
	if err != nil {
		return nil, err
	}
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
	var target struct {
		ID string `json:"targetId"`
	}
	if err := p.client.Call(boot, "", 0, "Target.createTarget", params, &target); err != nil {
		return nil, err
	}
	d.target = target.ID
	if d.target == "" {
		return nil, errors.New("missing Chromium page target")
	}
	d.root, err = waitForPage(boot, events, d.target)
	if err != nil {
		return nil, err
	}
	d.sessions = map[string]string{d.root: d.target}
	if err := d.control.SetAutoAttach(boot, d.root); err != nil {
		return nil, err
	}
	if err := d.Call(boot, "", 0, "Page.enable", nil, nil); err != nil {
		return nil, err
	}
	if err := d.Call(boot, "", 0, "Runtime.runIfWaitingForDebugger", nil, nil); err != nil {
		return nil, err
	}
	go d.forward(life, events)
	return d, nil
}

func waitForPage(ctx context.Context, events <-chan cdp.Event, target string) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case e, ok := <-events:
			if !ok {
				return "", cdp.ErrDisconnected
			}
			if e.SessionID != "" || e.Method != targetAttachedEvent {
				continue
			}
			var a attachment
			if err := json.Unmarshal(e.Params, &a); err != nil {
				return "", err
			}
			if a.Target.ID == target && a.Session != "" {
				return a.Session, nil
			}
		}
	}
}

func (d *Driver) forward(ctx context.Context, events <-chan cdp.Event) {
	defer close(d.eventsDone)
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
	if e.Method == targetAttachedEvent || e.Method == "Target.detachedFromTarget" {
		var a attachment
		if err := json.Unmarshal(e.Params, &a); err != nil {
			return false
		}
		if e.SessionID == "" {
			if e.Method == targetAttachedEvent {
				for _, target := range d.sessions {
					if target != "" && target == a.Target.Opener {
						owned = true
						break
					}
				}
			} else {
				_, owned = d.sessions[a.Session]
			}
		}
		if !owned {
			return true
		}
		if e.Method == targetAttachedEvent {
			d.sessions[a.Session] = a.Target.ID
		} else {
			if a.Session == d.root {
				return false
			}
			delete(d.sessions, a.Session)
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
	for ch, method := range d.subscribers {
		if method != "" && (e.SessionID != "" || e.Method != method) {
			continue
		}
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

func (d *Driver) SubscribeEvents(ctx context.Context) (<-chan cdp.Event, error) {
	return d.subscribe(ctx, "")
}

// SubscribeScreencast keeps unrelated events out of the queue while Chromium acknowledges a frame.
func (d *Driver) SubscribeScreencast(ctx context.Context) (<-chan cdp.Event, error) {
	return d.subscribe(ctx, ScreencastFrameEvent)
}

func (d *Driver) subscribe(ctx context.Context, method string) (<-chan cdp.Event, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, os.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan cdp.Event, 256)
	d.subscribers[ch] = method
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
	if _, ok := d.sessions[id]; !ok || d.closed {
		return "", os.ErrClosed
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
	err := d.closeTarget(ctx, target)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.sessions[sid] != target {
		return os.ErrClosed
	}
	if err == nil {
		// Keep the session routable for the debugger release until detach.
		d.sessions[sid] = ""
	}
	return err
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
			result = errors.Join(result, d.closeTarget(cleanup, target))
		}
	}
	if d.target != "" {
		result = errors.Join(result, d.closeTarget(cleanup, d.target))
	}
	return result
}

func (d *Driver) closeTarget(ctx context.Context, target string) error {
	return d.proc.client.Call(ctx, "", 0, "Target.closeTarget", map[string]string{"targetId": target}, nil)
}

// ProcessDone reports the end of the Chromium connection after a failed target close.
func (d *Driver) ProcessDone() <-chan struct{} { return d.proc.client.Done() }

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
