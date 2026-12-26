package desktoprelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver"
)

const MaxFrameBytes = 64 << 20

// CapabilityCookieEncryption says that the desktop app encrypts its cookie store on disk.
// It is a fact about the app build, not a relay message.
const CapabilityCookieEncryption = "cookie-encryption"

// Envelope types used in more than one relay path.
const (
	CapabilityInputLease       = "input_lease"
	CapabilityPageDialogs      = "page_dialogs"
	CapabilityPagePosition     = "page_position"
	RestorePageRequest         = "restore_page"
	CapabilityCertificateTrust = "certificate_trust"
	CertificateError           = "certificate_error"
	CertificateTrustRequest    = "certificate_trust_req"
	CertificateTrustResponse   = "certificate_trust_res"
	CapabilityHTTPAuth         = "http_auth"
	CapabilityHookWorkspaces   = "hook_workspaces"

	InputLeaseRequest  = "input_lease_req"
	InputLeaseResponse = "input_lease_res"
	InputLeaseEnd      = "input_lease_end"
	InputLeaseLost     = "input_lease_lost"
	HTTPAuthRequest    = "http_auth_req"
	HTTPAuthResponse   = "http_auth_res"
	HTTPAuthEnd        = "http_auth_end"

	envelopeRelease      = "release"
	envelopeCDPEvent     = "cdp_event"
	envelopeFenceDrained = "fence_drained"
	envelopeCDPReply     = "cdp_reply"
	envelopeHumanInput   = "human_input"
)

var ErrOversize = errors.New("desktop CDP message exceeds 64 MiB")
var ErrStaleGuest = errors.New("the desktop guest is no longer active")

type Activity struct {
	GestureID  string `json:"gesture_id,omitempty"`
	Cause      string `json:"cause,omitempty"`
	Foreground bool   `json:"foreground,omitempty"`
	Document   string `json:"document,omitempty"`
	Typed      *bool  `json:"typed,omitempty"`
	Count      *int   `json:"count,omitempty"`
	Audible    *bool  `json:"audible,omitempty"`
	Muted      *bool  `json:"muted,omitempty"`
}

type Envelope struct {
	ChallengeID string                `json:"challenge_id,omitempty"`
	Origin      string                `json:"origin,omitempty"`
	ErrorCode   string                `json:"error_code,omitempty"`
	Fingerprint string                `json:"fingerprint,omitempty"`
	Subject     string                `json:"subject,omitempty"`
	Issuer      string                `json:"issuer,omitempty"`
	ExpiresAt   string                `json:"expires_at,omitempty"`
	Restores    bool                  `json:"restores,omitempty"`
	Position    *browser.PagePosition `json:"position,omitempty"`
	*Activity
	LeaseTimeoutMS  int64                           `json:"timeout_ms,omitempty"`
	HookWorkspaces  []string                        `json:"hook_workspaces,omitzero"`
	Realm           string                          `json:"realm,omitempty"`
	Proxy           bool                            `json:"proxy,omitempty"`
	Accept          *bool                           `json:"accept,omitempty"`
	Username        string                          `json:"username,omitempty"`
	Password        string                          `json:"password,omitempty"`
	Reason          string                          `json:"reason,omitempty"`
	Human           bool                            `json:"human,omitempty"`
	Width           int                             `json:"width,omitempty"`
	Height          int                             `json:"height,omitempty"`
	Code            int                             `json:"code,omitempty"`
	Type            string                          `json:"type"`
	TabID           string                          `json:"tab_id,omitempty"`
	WorkspaceID     string                          `json:"workspace_id,omitempty"`
	Partition       string                          `json:"partition,omitempty"`
	DriverGen       uint64                          `json:"driver_gen,omitempty"`
	GuestWCID       int64                           `json:"guest_wc_id,omitempty"`
	ProductWCID     int64                           `json:"product_wc_id,omitempty"`
	AttachNonce     string                          `json:"attach_nonce,omitempty"`
	RequestID       string                          `json:"request_id,omitempty"`
	SessionID       string                          `json:"cdp_session_id,omitempty"`
	Method          string                          `json:"method,omitempty"`
	Params          json.RawMessage                 `json:"params,omitempty"`
	Result          json.RawMessage                 `json:"result,omitempty"`
	Error           json.RawMessage                 `json:"error,omitempty"`
	ExpectedEpoch   uint64                          `json:"expected_epoch,omitempty"`
	Epoch           uint64                          `json:"epoch,omitempty"`
	DesktopInputSeq uint64                          `json:"desktop_input_seq,omitempty"`
	Open            *bool                           `json:"open,omitempty"`
	Active          *bool                           `json:"active,omitempty"`
	URL             string                          `json:"url,omitempty"`
	ResourceType    string                          `json:"resource_type,omitempty"`
	TopLevel        bool                            `json:"top_level,omitempty"`
	IsRedirect      bool                            `json:"is_redirect,omitempty"`
	PolicyVersion   uint64                          `json:"policy_version,omitempty"`
	Required        *bool                           `json:"has_required_pre_navigate_hook,omitempty"`
	TimeoutMS       int64                           `json:"chain_timeout_ms,omitempty"`
	Allow           *bool                           `json:"allow,omitempty"`
	OK              *bool                           `json:"ok,omitempty"`
	PurgeID         string                          `json:"purge_id,omitempty"`
	Purges          []Purge                         `json:"purges,omitempty"`
	Binding         *browser.FocusedReceiverBinding `json:"binding,omitempty"`
	ChromeFiles     *ChromeFiles                    `json:"chrome_files,omitempty"`
}

func (r *Relay) send(ctx context.Context, e *Envelope) error {
	line, err := json.Marshal(e) //nolint:gosec // G117: Only the desktop relay socket receives the sign-in answer.
	if err != nil {
		return err
	}
	if len(line) > MaxFrameBytes {
		return ErrOversize
	}
	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return lost()
	}
	if err = r.transport.Send(ctx, append(line, '\n')); err != nil {
		return errors.Join(err, r.disconnect())
	}
	return nil
}

func (r *Relay) supports(name string) bool { return slices.Contains(r.callbacks.Capabilities, name) }

func (r *Relay) SetPolicy(ctx context.Context, p Policy) error {
	r.mu.Lock()
	if p.Version <= r.policy.Version || r.closed {
		r.mu.Unlock()
		return denied()
	}
	p.Hooks = slices.Clone(p.Hooks)
	if r.supports(CapabilityHookWorkspaces) {
		p.HookWorkspaces = slices.Clone(p.HookWorkspaces)
	} else {
		p.HookWorkspaces = nil
	}
	r.policy = p
	r.mu.Unlock()
	required := false
	for _, h := range p.Hooks {
		required = required || h.Required
	}
	return r.send(
		ctx,
		&Envelope{
			Type:           "nav_guard_policy",
			HookWorkspaces: p.HookWorkspaces,
			PolicyVersion:  p.Version,
			Required:       &required,
			TimeoutMS:      browser.HookChainDeadline(p.Hooks).Milliseconds(),
		},
	)
}

// Handle consumes one NDJSON line. The socket reader must also enforce
// MaxFrameBytes before allocating a complete frame.
func (r *Relay) Handle(ctx context.Context, line []byte) error {
	line = bytes.TrimSuffix(line, []byte{'\n'})
	if len(line) > MaxFrameBytes {
		return errors.Join(ErrOversize, r.Close())
	}
	var e Envelope
	if bytes.ContainsRune(line, '\n') || json.Unmarshal(line, &e) != nil {
		return reject(browser.ErrorCodeInvalidRequest)
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return lost()
	}
	r.mu.Unlock()
	switch e.Type {
	case "cookie_checkpoint_req":
		return r.checkpoint(ctx, e.RequestID)
	case "authorize_tab_req":
		response, err := r.authorize(&e)
		if err != nil {
			return err
		}
		return r.send(ctx, &response)
	case "attached":
		if err := r.attach(&e); err != nil {
			return err
		}
		if r.callbacks.Notify != nil {
			e.AttachNonce = ""
			r.callbacks.Notify(&e)
		}
		return nil
	case "purge_ack":
		return r.ack(ctx, &e)
	case ChromeFilesResponse:
		return r.receiveChromeFiles(&e)
	case CertificateError, CertificateTrustResponse, InputLeaseResponse,
		InputLeaseLost,
		HTTPAuthRequest, HTTPAuthEnd,
		"nav_guard_req",
		envelopeHumanInput,
		"detached",
		envelopeCDPReply,
		envelopeCDPEvent,
		"devtools",
		envelopeFenceDrained,
		"shown",
		"load_failed",
		"viewer_size",
		"input_activity",
		"dependent_window",
		"audible",
		"gesture",
		"page_open":
		return r.handleGuest(ctx, &e)
	default:
		return reject(browser.ErrorCodeInvalidRequest)
	}
}

// The reader must continue to process CDP replies while the daemon saves the cookies.
func (r *Relay) checkpoint(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.checkpointing || !r.supports("cookie_checkpoint") ||
		r.callbacks.Checkpoint == nil || id == "" || len(id) > 128 {
		return denied()
	}
	r.checkpointing = true
	r.workers.Go(func() {
		work, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		ok := r.callbacks.Checkpoint(work) == nil
		r.mu.Lock()
		r.checkpointing = false
		r.mu.Unlock()
		reply := &Envelope{Type: "cookie_checkpoint_res", RequestID: id, OK: &ok}
		if err := r.send(ctx, reply); err != nil {
			slog.WarnContext(ctx, "Cannot confirm the browser checkpoint.", "cause", diagnostics.FailureReason(err))
		}
	})
	return nil
}

func (r *Relay) guestLocked(e *Envelope) (*Driver, error) {
	// Compact input and drain messages carry an epoch instead of a generation.
	if e.TabID == "" || e.DriverGen == 0 && e.Type != envelopeHumanInput && e.Type != envelopeFenceDrained {
		return nil, denied()
	}
	d := r.drivers[pageKey{e.TabID, r.lastGen[e.TabID]}]
	if d == nil || e.DriverGen != 0 && e.DriverGen != d.generation {
		return nil, ErrStaleGuest
	}
	if e.GuestWCID != 0 && d.guest != e.GuestWCID {
		return nil, denied()
	}
	return d, nil
}

func (r *Relay) handleGuest(ctx context.Context, frame *Envelope) error {
	e := *frame
	r.mu.Lock()
	d, err := r.guestLocked(&e)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	e.DriverGen = d.generation
	switch e.Type {
	case InputLeaseResponse, InputLeaseLost:
		defer r.mu.Unlock()
		if !r.supports(CapabilityInputLease) {
			return denied()
		}
		return d.leaseReplyLocked(&e)
	case HTTPAuthRequest:
		return d.receiveAuthLocked(ctx, &e)
	case envelopeCDPEvent, HTTPAuthEnd:
		return d.receiveEventLocked(ctx, &e)
	case "nav_guard_req":
		queued := r.enqueueGuardLocked(ctx, &e)
		r.mu.Unlock()
		if !queued {
			r.answerGuard(ctx, &e, false)
		}
		return nil
	case envelopeHumanInput:
		err = d.admitHumanInputLocked(&e)
		r.mu.Unlock()
		if err == nil && r.callbacks.Notify != nil {
			r.callbacks.Notify(&e)
		}
		return err
	}
	err = d.handleLocked(&e)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if r.callbacks.Notify != nil && e.Type != envelopeCDPReply &&
		e.Type != CertificateTrustResponse {
		r.callbacks.Notify(&e)
	}
	return nil
}

func (d *Driver) admitHumanInputLocked(e *Envelope) error {
	// A late physical press must not advance the agent's epoch or cancel its commands.
	if d.agentActive {
		return ErrStaleGuest
	}
	if e.DesktopInputSeq <= d.inputSeq || e.Epoch < d.epoch || e.Epoch > d.epoch+1 {
		return denied()
	}
	d.inputSeq = e.DesktopInputSeq
	if d.fence != nil {
		return ErrStaleGuest
	}
	// The cached writer can lag an agent claim. Only SessionControl can
	// accept this request and start the fence through FenceTakeover.
	e.Epoch = d.epoch + 1
	return nil
}

func (d *Driver) startFenceLocked(epoch uint64) {
	d.epoch = epoch
	d.abortLocked(lost(), true)
	f := &drain{done: make(chan struct{})}
	d.fence = f
}

func (d *Driver) handleLocked(e *Envelope) error {
	switch e.Type {
	case "detached":
		d.detachPageLocked(e.Reason)
	case CertificateError:
		return e.checkCertificate()
	case envelopeCDPReply, CertificateTrustResponse:
		pending := d.requests[e.RequestID]
		if pending == nil || pending.certificate != (e.Type == CertificateTrustResponse) ||
			pending.certificate && e.OK == nil {
			return denied()
		}
		delete(d.requests, e.RequestID)
		pending.done <- reply{frame: *e}
	case "devtools":
		if e.Open == nil {
			return denied()
		}
		if *e.Open {
			if d.devtools == nil {
				d.devtools = make(chan struct{})
			}
			d.abortLocked(reject(browser.ErrorCodeDevToolsOpen), false)
		} else {
			d.endDevToolsLocked()
		}
	case envelopeFenceDrained:
		if d.fence == nil || d.epoch != e.Epoch {
			return ErrStaleGuest
		}
		d.finishFenceLocked(nil)
	case "load_failed":
		return d.failNavigationLocked(e)
	case "shown", "viewer_size":
	default:
		return e.checkActivity()
	}
	return nil
}

func (e *Envelope) checkCertificate() error {
	if e.RequestID == "" || len(e.RequestID) > 256 || len(e.URL) > 8192 || len(e.Fingerprint) != 95 ||
		len(e.Subject) > 4096 ||
		len(e.Issuer) > 4096 {
		return denied()
	}
	return nil
}

func (d *Driver) releaseOverflow(ctx context.Context) error {
	slog.WarnContext(ctx, "The desktop Browser event queue is full.", "capacity", d.relay.eventCapacity)
	return d.send(ctx, &Envelope{Type: envelopeRelease})
}

func (d *Driver) publishEventLocked(e *Envelope) error {
	for sub := range d.events {
		if driver.DiscardTelemetry(e.Method, len(sub), cap(sub)) {
			d.droppedTelemetry++
			driver.LogTelemetryDrop("desktop", d.droppedTelemetry)
			continue
		}
		select {
		case sub <- browser.CDPEvent{SessionID: e.SessionID, Method: e.Method, Params: e.Params}:
		default:
			d.invalidateLocked()
			return lost()
		}
	}
	return nil
}

func (e *Envelope) checkActivity() error {
	if e.Activity == nil || len(e.GestureID) > 256 || len(e.Document) > 512 {
		return denied()
	}
	switch e.Type {
	case "gesture":
		if e.GestureID == "" {
			return denied()
		}
	case "page_open":
		if e.URL == "" || len(e.URL) > 8192 || e.Cause != "agent" && e.Cause != "operator" && e.Cause != "unknown" {
			return denied()
		}
	case "input_activity":
		if e.Typed == nil || e.Epoch == 0 {
			return denied()
		}
	case "dependent_window":
		if e.Count == nil || *e.Count < 0 {
			return denied()
		}
	case "audible":
		if e.Audible == nil {
			return denied()
		}
	default:
		return reject(browser.ErrorCodeInvalidRequest)
	}
	return nil
}

func (d *Driver) failNavigationLocked(e *Envelope) error {
	if e.URL == "" || e.Code >= 0 || e.Code == -3 {
		return ErrStaleGuest
	}
	for id, p := range d.requests {
		if p.navigationURL == e.URL {
			delete(d.requests, id)
			p.done <- reply{err: browser.NewDesktopNavigationError(e.Code)}
		}
	}
	return nil
}
