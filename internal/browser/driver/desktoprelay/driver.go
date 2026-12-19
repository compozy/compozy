package desktoprelay

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
)

type reply struct {
	frame Envelope
	err   error
}
type request struct {
	mutation bool
	done     chan reply
}
type drain struct {
	done  chan struct{}
	timer *time.Timer
	err   error
}

// All mutable fields belong to relay.mu. The transport runs outside this lock.
type Driver struct {
	relay                            *Relay
	binding                          TabBinding
	guest                            int64
	generation, epoch, inputSeq, seq uint64
	detached, devtools               bool
	fence                            *drain
	requests                         map[string]*request
	events                           map[chan browser.CDPEvent]func() bool
}

var _ browser.PageDriver = (*Driver)(nil)

func newDriver(r *Relay, b TabBinding, guest int64) *Driver {
	return &Driver{
		relay:      r,
		binding:    b,
		guest:      guest,
		generation: b.DriverGen,
		epoch:      1,
		requests:   make(map[string]*request),
		events:     make(map[chan browser.CDPEvent]func() bool),
	}
}

func (d *Driver) Runtime() browser.RuntimeKind { return browser.RuntimeDesktop }
func (d *Driver) DriverGeneration() uint64 {
	d.relay.mu.Lock()
	defer d.relay.mu.Unlock()
	return d.generation
}

func (d *Driver) abortLocked(err error, mutationsOnly bool) {
	for id, p := range d.requests {
		if mutationsOnly && !p.mutation {
			continue
		}
		delete(d.requests, id)
		p.done <- reply{err: err}
	}
}
func (d *Driver) finishFenceLocked(err error) {
	f := d.fence
	if f == nil {
		return
	}
	f.timer.Stop()
	f.err = err
	close(f.done)
	d.fence = nil
}
func (d *Driver) invalidateLocked() {
	if d.detached {
		return
	}
	d.detached = true
	d.generation++
	delete(d.relay.drivers, d.binding.TabID)
	d.abortLocked(lost(), false)
	d.finishFenceLocked(lost())
	for ch, stop := range d.events {
		stop()
		close(ch)
		delete(d.events, ch)
	}
}

func (d *Driver) FenceTakeover(ctx context.Context, epoch uint64) error {
	ctx, cancel := context.WithTimeout(ctx, browser.DrainTimeout)
	defer cancel()
	r := d.relay
	r.mu.Lock()
	if d.detached || epoch < d.epoch || d.fence != nil && epoch != d.epoch {
		r.mu.Unlock()
		return lost()
	}
	start := epoch > d.epoch
	if start {
		d.startFenceLocked(epoch)
	}
	f := d.fence
	r.mu.Unlock()
	if f == nil {
		return nil
	}
	if start {
		if err := d.send(ctx, Envelope{Type: "fence_drain", Epoch: epoch}); err != nil {
			r.mu.Lock()
			d.invalidateLocked()
			r.mu.Unlock()
			return errors.Join(lost(), err)
		}
	}
	select {
	case <-f.done:
		return f.err
	case <-ctx.Done():
		r.mu.Lock()
		d.invalidateLocked()
		r.mu.Unlock()
		return lost()
	}
}

func (d *Driver) send(ctx context.Context, e Envelope) error {
	d.relay.mu.Lock()
	detached := d.detached
	d.relay.mu.Unlock()
	if detached && e.Type != "release" {
		return lost()
	}
	e.TabID = d.binding.TabID
	e.DriverGen = d.binding.DriverGen
	return d.relay.send(ctx, e)
}

func (d *Driver) Call(ctx context.Context, session string, epoch uint64, method string, params, result any) error {
	return d.call(
		ctx,
		Envelope{Type: "cdp_call", Method: method, SessionID: session, ExpectedEpoch: epoch},
		params,
		result,
	)
}

// liveTab.read uses zero for daemon-owned page observations. Give them the
// current fence so the guest never has to accept an unfenced evaluation.
func (d *Driver) bindReadLocked(e *Envelope, params any) {
	if e.Method != "Runtime.evaluate" || e.ExpectedEpoch != 0 {
		return
	}
	read, ok := params.(map[string]any)
	if ok && read["silent"] == true && read["returnByValue"] == true {
		e.ExpectedEpoch = d.epoch
	}
}

func (d *Driver) call(ctx context.Context, e Envelope, params, result any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if len(raw) > MaxFrameBytes {
		return ErrOversize
	}
	e.Params = raw
	mutation := e.ExpectedEpoch > 0 || strings.HasPrefix(e.Method, "Input.") || e.Method == "Runtime.evaluate" ||
		strings.HasPrefix(e.Method, "Page.navigate") || e.Method == "DOM.setFileInputFiles"
	r := d.relay
	r.mu.Lock()
	d.bindReadLocked(&e, params)
	if d.detached || mutation && (e.ExpectedEpoch < d.epoch || d.fence != nil) {
		r.mu.Unlock()
		return lost()
	}
	if d.devtools {
		r.mu.Unlock()
		return reject(browser.ErrorCodeDevToolsOpen)
	}
	d.seq++
	e.RequestID = d.binding.TabID + "-" + strconv.FormatUint(d.generation, 10) + "-" + strconv.FormatUint(d.seq, 10)
	p := &request{mutation: mutation, done: make(chan reply, 1)}
	d.requests[e.RequestID] = p
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(d.requests, e.RequestID); r.mu.Unlock() }()
	if err := d.send(ctx, e); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case resp := <-p.done:
		if resp.err != nil {
			return resp.err
		}
		if len(resp.frame.Error) > 0 && string(resp.frame.Error) != "null" {
			return errors.New("desktop CDP call failed")
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(resp.frame.Result, result)
	}
}

func (d *Driver) SubscribeEvents(ctx context.Context) (<-chan browser.CDPEvent, error) {
	r := d.relay
	r.mu.Lock()
	defer r.mu.Unlock()
	if d.detached {
		return nil, lost()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	ch := make(chan browser.CDPEvent, 64)
	d.events[ch] = context.AfterFunc(ctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := d.events[ch]; ok {
			delete(d.events, ch)
			close(ch)
		}
	})
	return ch, nil
}

// The desktop endpoint must check the binding inside its input dispatch.
func (d *Driver) FillFocusedIfMatched(
	ctx context.Context,
	session string,
	epoch uint64,
	b browser.FocusedReceiverBinding,
	plaintext string,
) error {
	if b.BackendNodeID <= 0 || b.DocumentGen == 0 || b.Origin == "" {
		return reject(browser.ErrorCodeSecretOriginMismatch)
	}
	e := Envelope{Type: "cdp_call", Method: "Input.insertText", SessionID: session, ExpectedEpoch: epoch, Binding: &b}
	return d.call(ctx, e, map[string]string{"text": plaintext}, nil)
}

func (d *Driver) ExportCookies(ctx context.Context) ([]browser.Cookie, error) {
	var out struct {
		Cookies []struct {
			browser.Cookie
			Partition json.RawMessage `json:"partitionKey"`
			Opaque    bool            `json:"partitionKeyOpaque"`
		}
	}
	if err := d.Call(ctx, "", 0, "Network.getAllCookies", struct{}{}, &out); err != nil {
		return nil, err
	}
	cookies := make([]browser.Cookie, 0, len(out.Cookies))
	for _, item := range out.Cookies {
		if item.Opaque {
			return nil, errors.New("cannot export an opaque cookie partition")
		}
		c := item.Cookie
		if string(item.Partition) != "null" {
			c.PartitionKey = string(item.Partition)
		}
		cookies = append(cookies, c)
	}
	return cookies, nil
}

func (d *Driver) ImportCookies(ctx context.Context, cookies []browser.Cookie) (browser.CookieImportReport, error) {
	var report browser.CookieImportReport

	params := make([]map[string]any, 0, len(cookies))
	for _, c := range cookies {
		p := map[string]any{
			"name":     c.Name,
			"value":    c.Value,
			"domain":   c.Domain,
			"path":     c.Path,
			"secure":   c.Secure,
			"httpOnly": c.HTTPOnly,
		}
		if c.SameSite != "" {
			p["sameSite"] = c.SameSite
		}
		if c.Expires > 0 && !c.Session {
			p["expires"] = c.Expires
		}
		if c.PartitionKey != "" {
			var partition struct{ TopLevelSite string }
			if err := json.Unmarshal([]byte(c.PartitionKey), &partition); err != nil || partition.TopLevelSite == "" {
				return report, errors.New("invalid cookie partition")
			}
			p["partitionKey"] = json.RawMessage(c.PartitionKey)
		}
		params = append(params, p)
	}
	if err := d.Call(ctx, "", 0, "Network.clearBrowserCookies", struct{}{}, nil); err != nil {
		return report, err
	}
	if len(params) == 0 {
		return report, nil
	}
	if err := d.Call(ctx, "", 0, "Network.setCookies", map[string]any{"cookies": params}, nil); err != nil {
		return report, err
	}
	report.ImportedCount = len(params)
	return report, nil
}

func (d *Driver) NotifyPointer(ctx context.Context, event browser.PointerEvent) error {
	raw, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return d.send(ctx, Envelope{Type: "pointer", Params: raw})
}
func (d *Driver) SetAgentTurnActive(ctx context.Context, active bool) error {
	return d.send(ctx, Envelope{Type: "turn", Active: &active})
}
func (d *Driver) ReloadTaintedGuest(ctx context.Context) error {
	return d.send(ctx, Envelope{Type: "reload_tainted_guest"})
}
func (d *Driver) ViewerSize(ctx context.Context, width, height int) error {
	raw, err := json.Marshal(map[string]int{"width": width, "height": height})
	if err != nil {
		return err
	}
	return d.send(ctx, Envelope{Type: "viewer_size", Params: raw})
}
func (d *Driver) Close(ctx context.Context) error {
	d.relay.mu.Lock()
	if d.detached {
		d.relay.mu.Unlock()
		return nil
	}
	d.invalidateLocked()
	d.relay.mu.Unlock()
	return d.send(ctx, Envelope{Type: "release"})
}
