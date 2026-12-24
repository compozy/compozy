package desktoprelay

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/cdp"
)

type reply struct {
	frame Envelope
	err   error
}
type request struct {
	certificate   bool
	navigationURL string
	mutation      bool
	done          chan reply
}
type drain struct {
	done chan struct{}
	err  error
}

// All mutable fields belong to relay.mu. The transport runs outside this lock.
type Driver struct {
	lease                            *inputLease
	pageClose                        chan<- struct{}
	pageClosed                       bool
	auth, documentLoader             string
	relay                            *Relay
	binding                          TabBinding
	guest                            int64
	generation, epoch, inputSeq, seq uint64
	detached, agentActive            bool
	devtools                         chan struct{}
	droppedTelemetry                 uint64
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

// ProcessDone signals the end of the relay connection shared by this guest and its siblings.
func (d *Driver) ProcessDone() <-chan struct{} { return d.relay.done }

func (d *Driver) DriverGeneration() uint64 {
	d.relay.mu.Lock()
	defer d.relay.mu.Unlock()
	return d.generation
}

func (d *Driver) abortLocked(err error, mutationsOnly bool) {
	d.loseLeaseLocked(err)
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
	f.err = err
	close(f.done)
	d.fence = nil
}
func (d *Driver) invalidateLocked() {
	if d.detached {
		return
	}
	d.detached = true
	d.endDevToolsLocked()
	d.generation++
	delete(d.relay.drivers, d.binding.key())
	d.abortLocked(lost(), false)
	d.finishFenceLocked(lost())
	for ch, stop := range d.events {
		stop()
		close(ch)
		delete(d.events, ch)
	}
}

func (d *Driver) FenceTakeover(ctx context.Context, epoch uint64) error {
	return d.FenceWriter(ctx, epoch, "")
}

// FenceWriter sends the new owner with the drain so the guest can lock
// physical input before it acknowledges the epoch.
func (d *Driver) FenceWriter(ctx context.Context, epoch uint64, writer browser.ActorKind) error {
	ctx, cancel := context.WithTimeout(ctx, browser.DrainTimeout)
	defer cancel()
	agent := writer == browser.ActorAgent
	r := d.relay
	r.mu.Lock()
	if d.detached || d.pageClosed || epoch < d.epoch || d.fence != nil && epoch != d.epoch {
		r.mu.Unlock()
		return lost()
	}
	start := epoch > d.epoch
	if start {
		d.agentActive = agent
		d.startFenceLocked(epoch)
	}
	f := d.fence
	r.mu.Unlock()
	if f == nil {
		return nil
	}
	if start {
		frame := Envelope{Type: "fence_drain", Epoch: epoch, Active: &agent, Human: writer == browser.ActorHuman}
		if err := d.send(ctx, &frame); err != nil {
			// A transport failure disconnects the relay. A concurrent page close
			// still needs the binding until Close sends release to the shell.
			return errors.Join(lost(), err)
		}
	}
	select {
	case <-f.done:
		return f.err
	case <-ctx.Done():
		// Keep the mutation barrier until the matching acknowledgement arrives.
		// A slow command cannot authorize another writer or destroy the page.
		return lost()
	}
}

// RestorePage starts the saved GET after cookie import and event subscription.
func (d *Driver) RestorePage(ctx context.Context, position *browser.PagePosition) error {
	if !d.relay.supports(CapabilityPagePosition) || position == nil {
		return denied()
	}
	return d.send(ctx, &Envelope{Type: RestorePageRequest, Position: position})
}

func (d *Driver) PrepareUnload(ctx context.Context, id string) error {
	return d.send(ctx, &Envelope{Type: "prepare_unload", RequestID: id})
}

func (d *Driver) SetMuted(ctx context.Context, muted bool) error {
	return d.send(ctx, &Envelope{Type: "set_muted", Activity: &Activity{Muted: &muted}})
}

func (d *Driver) send(ctx context.Context, frame *Envelope) error {
	e := *frame
	d.relay.mu.Lock()
	detached := d.detached || d.pageClosed
	d.relay.mu.Unlock()
	if detached && e.Type != envelopeRelease {
		return lost()
	}
	e.TabID = d.binding.TabID
	e.DriverGen = d.binding.DriverGen
	return d.relay.send(ctx, &e)
}

func (d *Driver) Call(ctx context.Context, session string, epoch uint64, method string, params, result any) error {
	if method == "Fetch.continueWithAuth" {
		return d.answerAuth(ctx, epoch, params)
	}
	return d.call(
		ctx,
		&Envelope{Type: "cdp_call", Method: method, SessionID: session, ExpectedEpoch: epoch},
		params,
		result,
	)
}

func (d *Driver) call(ctx context.Context, frame *Envelope, params, result any) error {
	e := *frame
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
	if e.Type != CertificateTrustRequest {
		e.Params = raw
	}
	mutation := e.isMutation()
	destination, err := e.navigationDestination()
	if err != nil {
		return err
	}
	r := d.relay
	r.mu.Lock()
	if d.detached || d.pageClosed || mutation && (e.ExpectedEpoch < d.epoch || d.fence != nil) {
		r.mu.Unlock()
		return lost()
	}
	if d.devtools != nil {
		r.mu.Unlock()
		return reject(browser.ErrorCodeDevToolsOpen)
	}
	d.seq++
	e.RequestID = d.binding.TabID + "-" + strconv.FormatUint(d.generation, 10) + "-" + strconv.FormatUint(d.seq, 10)
	p := &request{
		certificate:   e.Type == CertificateTrustRequest,
		navigationURL: destination,
		mutation:      mutation,
		done:          make(chan reply, 1),
	}
	d.requests[e.RequestID] = p
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(d.requests, e.RequestID); r.mu.Unlock() }()
	if err := d.send(ctx, &e); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case resp := <-p.done:
		if e.Type == CertificateTrustRequest {
			if resp.err != nil {
				return resp.err
			}
			if resp.frame.OK == nil || !*resp.frame.OK {
				return reject(browser.ErrorCodeControlLost)
			}
			return nil
		}
		return resp.decode(e.Method, result)
	}
}

// Keep the desktop command error if Chromium does not activate the page in time.
type inactiveGuest struct{}

func (inactiveGuest) Error() string {
	return "desktop CDP call failed"
}

func (inactiveGuest) Unwrap() error {
	return cdp.ErrInactivePage
}

func (resp *reply) decode(method string, result any) error {
	if resp.err != nil {
		return resp.err
	}
	if string(resp.frame.Error) == `"browser_page_inactive"` {
		return inactiveGuest{}
	}
	if len(resp.frame.Error) > 0 && string(resp.frame.Error) != "null" {
		return errors.New("desktop CDP call failed")
	}
	if method == "Page.navigate" {
		var nav struct {
			LoaderID  string `json:"loaderId"`
			ErrorText string `json:"errorText"`
		}
		if err := json.Unmarshal(resp.frame.Result, &nav); err != nil {
			return err
		}
		if nav.ErrorText != "" {
			return &browser.DesktopNavigationError{LoaderID: nav.LoaderID, Code: nav.ErrorText}
		}
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(resp.frame.Result, result)
}

func (d *Driver) TrustCertificate(ctx context.Context, id string, key browser.TrustedCertificate) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	frame := Envelope{
		Type:        CertificateTrustRequest,
		ChallengeID: id,
		Origin:      key.Origin,
		Fingerprint: key.Fingerprint,
		ErrorCode:   key.ErrorCode,
	}
	if err := d.call(ctx, &frame, nil, nil); err != nil {
		if errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) && d.connected() {
			return err
		}
		unavailable := browser.DesktopUnavailable("certificate_trust_interrupted")
		unavailable.EffectMayHaveCommitted = new(true)
		return unavailable
	}
	return nil
}
func (d *Driver) connected() bool {
	d.relay.mu.Lock()
	defer d.relay.mu.Unlock()
	return !d.detached && !d.relay.closed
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
	return d.call(ctx, &e, map[string]string{"text": plaintext}, nil)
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
	return d.send(ctx, &Envelope{Type: "pointer", Params: raw})
}
func (d *Driver) SetAgentTurnActive(ctx context.Context, active bool) error {
	return d.SetWriter(ctx, active, false)
}
func (d *Driver) RejectInput(ctx context.Context, seq uint64) error {
	return d.send(ctx, &Envelope{Type: "human_input_rejected", DesktopInputSeq: seq})
}
func (d *Driver) ReloadTaintedGuest(ctx context.Context) error {
	return d.send(ctx, &Envelope{Type: "reload_tainted_guest"})
}
func (d *Driver) SetWriter(ctx context.Context, agent, human bool) error {
	d.relay.mu.Lock()
	d.agentActive = agent
	d.relay.mu.Unlock()
	return d.send(ctx, &Envelope{Type: "turn", Active: &agent, Human: human})
}
func (d *Driver) Close(ctx context.Context) error {
	d.relay.mu.Lock()
	if d.detached {
		d.relay.mu.Unlock()
		return nil
	}
	d.invalidateLocked()
	d.relay.mu.Unlock()
	// The shell still owns the stage after the guest closes itself.
	return d.send(ctx, &Envelope{Type: envelopeRelease})
}

func (e *Envelope) isMutation() bool {
	return e.ExpectedEpoch > 0 || strings.HasPrefix(e.Method, "Input.") || e.Method == "Runtime.evaluate" ||
		strings.HasPrefix(e.Method, "Page.navigate") || e.Method == "DOM.setFileInputFiles"
}

func (e *Envelope) navigationDestination() (string, error) {
	if e.Method != "Page.navigate" || e.SessionID != "" {
		return "", nil
	}
	var navigation struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(e.Params, &navigation); err != nil {
		return "", err
	}
	return navigation.URL, nil
}
