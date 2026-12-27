// Package desktoprelay multiplexes browser tabs over an authenticated desktop connection.
package desktoprelay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver"
)

// Transport serializes complete NDJSON lines, honors write deadlines and unblocks
// outstanding writes on Close. The caller authenticates the local socket first.
type Transport interface {
	Send(ctx context.Context, line []byte) error
	Close() error
}

type Hub struct {
	// Set before Connect. Zero selects the default for each option.
	EventCapacity    int
	PurgeRetryDelay  time.Duration
	PurgeSendTimeout time.Duration
	mu               sync.Mutex
	profiles         map[string]*Relay
	app              appReport
}

// appReport describes the desktop app that connected last. It outlives the connection.
type appReport struct {
	known           bool
	encryptsCookies bool
}

type TabBinding struct {
	TabID, Partition string
	ProductWCID      int64
	DriverGen        uint64
}

type pageKey struct {
	tab string
	gen uint64
}

func (b TabBinding) key() pageKey { return pageKey{b.TabID, b.DriverGen} }

type authorization struct {
	restores bool
	binding  TabBinding
	nonce    string
	expires  time.Time
}

type Purge struct {
	ID        string `json:"purge_id"`
	Partition string `json:"partition"`
	Status    string `json:"-"`
}

type Policy struct {
	HookWorkspaces []string
	Version        uint64
	Hooks          []browser.NavigationHook
}

// Callbacks must treat incoming envelopes as read-only and copy them before retention.
// Notify enqueues human input and visibility notifications. It must not wait
// for a driver reply on the relay's reader. Ack persists a successful purge.
type Callbacks struct {
	Checkpoint   func(context.Context) error
	Capabilities []string
	Workspace    func(string, uint64) string
	Preflight    func(context.Context, *Envelope) error
	Notify       func(*Envelope)
	Guard        func(context.Context, *Envelope) error
	Ack          func(context.Context, Purge) error
}

type Relay struct {
	checkpointing           bool
	guards                  *guardQueue
	mu                      sync.Mutex
	hub                     *Hub
	profile, client         string
	transport               Transport
	callbacks               Callbacks
	closed                  bool
	done                    chan struct{}
	policy                  Policy
	purges                  map[string]Purge
	purgeMu                 sync.Mutex
	completed               map[string]struct{}
	retries                 map[string]context.CancelFunc
	workers                 sync.WaitGroup
	eventCapacity           int
	retryDelay, sendTimeout time.Duration
	bindings                map[pageKey]authorization
	drivers                 map[pageKey]*Driver
	lastGen                 map[string]uint64
	chromeReads             map[string]chan<- *ChromeFiles
}

func reject(code browser.ErrorCode) *browser.Error {
	return &browser.Error{Code: code, Message: "The desktop relay rejected the request."}
}
func denied() error { return reject(browser.ErrorCodePermissionDenied) }
func lost() error   { return reject(browser.ErrorCodeControlLost) }

func (h *Hub) Connect(
	ctx context.Context,
	profile, client string,
	replace bool,
	t Transport,
	cb Callbacks,
	policy Policy,
	purges []Purge,
) (*Relay, error) {
	if profile == "" || client == "" || t == nil || policy.Version == 0 {
		return nil, denied()
	}
	h.mu.Lock()
	if h.profiles == nil {
		h.profiles = make(map[string]*Relay)
	}
	old := h.profiles[profile]
	if old != nil && (!replace || old.client != client) {
		h.mu.Unlock()
		return nil, reject(browser.ErrorCodeRelayAlreadyConnected)
	}
	r := &Relay{
		hub:       h,
		profile:   profile,
		client:    client,
		transport: t,
		done:      make(chan struct{}),
		callbacks: cb,
		purges: make(
			map[string]Purge,
		),
		retries:       make(map[string]context.CancelFunc),
		completed:     make(map[string]struct{}),
		eventCapacity: driver.EventCapacity(h.EventCapacity),
		retryDelay:    h.PurgeRetryDelay,
		sendTimeout:   h.PurgeSendTimeout,
		bindings:      make(map[pageKey]authorization),
		drivers:       make(map[pageKey]*Driver),
		lastGen:       make(map[string]uint64),
	}
	if r.retryDelay <= 0 {
		r.retryDelay = time.Second
	}
	if r.sendTimeout <= 0 {
		r.sendTimeout = 5 * time.Second
	}
	closeOld := old != nil && old.invalidate()
	h.profiles[profile] = r
	h.mu.Unlock()
	if closeOld {
		err := old.closeTransport()
		old.workers.Wait()
		if err != nil {
			return nil, errors.Join(err, r.Close())
		}
	}
	if err := r.SetPolicy(ctx, policy); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	if err := r.PendingPurges(ctx, purges); err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

// RestoreApp sets the answer that an earlier daemon run stored. It never replaces a live report.
func (h *Hub) RestoreApp(encrypted bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.app.known {
		h.app = appReport{known: true, encryptsCookies: encrypted}
	}
}

// ReportApp records the capabilities of the desktop app that connected last. Call it after Connect
// succeeds. An older app declares none, and that replaces the report of a newer one. The caller
// stores the answer when changed is true.
func (h *Hub) ReportApp(capabilities []string) (encrypted, changed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := appReport{known: true, encryptsCookies: slices.Contains(capabilities, CapabilityCookieEncryption)}
	changed = next != h.app
	h.app = next
	return next.encryptsCookies, changed
}

// CookieEncryption says if the desktop app that connected last encrypts its cookie store. The answer
// stays after the app closes. known is false until the first app connects to this CompozyOS home.
func (h *Hub) CookieEncryption() (encrypted, known bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.app.encryptsCookies, h.app.known
}

func (r *Relay) invalidate() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.closed = true
	if r.guards != nil {
		r.guards.cancel()
	}
	for _, d := range r.drivers {
		d.invalidateLocked()
	}
	for _, cancel := range r.retries {
		cancel()
	}
	clear(r.retries)
	clear(r.bindings)
	return true
}

func (r *Relay) Close() error {
	err := r.disconnect()
	r.workers.Wait()
	return err
}

// A failed send can run on a retry worker. Only the owner joins those workers.
func (r *Relay) disconnect() error {
	if !r.invalidate() {
		return nil
	}
	r.hub.mu.Lock()
	if r.hub.profiles[r.profile] == r {
		delete(r.hub.profiles, r.profile)
	}
	r.hub.mu.Unlock()
	return r.closeTransport()
}

// Only the caller that invalidated the relay closes its transport.
func (r *Relay) closeTransport() error {
	err := r.transport.Close()
	close(r.done)
	return err
}

// Register accepts only a daemon-owned binding. The desktop cannot choose
// another partition, product window or driver generation.
func (r *Relay) Register(b TabBinding, restores bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || b.TabID == "" || b.Partition == "" || b.ProductWCID <= 0 || b.DriverGen <= r.lastGen[b.TabID] ||
		r.drivers[b.key()] != nil {
		return denied()
	}
	r.bindings[b.key()] = authorization{binding: b, restores: restores && r.supports(CapabilityPagePosition)}
	r.lastGen[b.TabID] = b.DriverGen
	return nil
}

// Release revokes a pending nonce or a guest that attached as the caller canceled.
func (r *Relay) Release(ctx context.Context, b TabBinding) error {
	r.mu.Lock()
	if a, ok := r.bindings[b.key()]; ok && a.binding == b {
		delete(r.bindings, b.key())
	} else if d := r.drivers[b.key()]; d != nil && d.binding == b {
		d.invalidateLocked()
	} else {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	return r.send(ctx, &Envelope{Type: envelopeRelease, TabID: b.TabID, DriverGen: b.DriverGen})
}

func (r *Relay) retiredLocked(e *Envelope) bool {
	last := r.lastGen[e.TabID]
	if last == 0 {
		return false
	}
	if e.DriverGen != 0 && e.DriverGen != last {
		return e.DriverGen < last
	}
	_, pending := r.bindings[pageKey{e.TabID, r.lastGen[e.TabID]}]
	return !pending && r.drivers[pageKey{e.TabID, r.lastGen[e.TabID]}] == nil
}

func (r *Relay) blocked(partition string) bool {
	for _, p := range r.purges {
		if p.Partition == partition {
			return true
		}
	}
	return false
}

func (r *Relay) authorize(e *Envelope) (Envelope, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retiredLocked(e) {
		return Envelope{}, ErrStaleGuest
	}
	a, ok := r.bindings[pageKey{e.TabID, r.lastGen[e.TabID]}]
	b := a.binding
	if !ok || r.closed || r.blocked(b.Partition) || e.ProductWCID != b.ProductWCID ||
		(e.Partition != "" && e.Partition != b.Partition) || (e.DriverGen != 0 && e.DriverGen != b.DriverGen) {
		return Envelope{}, denied()
	}
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return Envelope{}, err
	}
	a.nonce = hex.EncodeToString(token[:])
	a.expires = time.Now().Add(30 * time.Second)
	r.bindings[b.key()] = a
	workspace := ""
	if r.supports(CapabilityHookWorkspaces) && r.callbacks.Workspace != nil {
		workspace = r.callbacks.Workspace(b.TabID, b.DriverGen)
	}
	return Envelope{
		WorkspaceID: workspace,
		Type:        "authorize_tab_res",
		Restores:    a.restores,
		RequestID:   e.RequestID,
		TabID:       b.TabID,
		Partition:   b.Partition,
		ProductWCID: b.ProductWCID,
		DriverGen:   b.DriverGen,
		AttachNonce: a.nonce,
	}, nil
}

func (r *Relay) attach(e *Envelope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retiredLocked(e) {
		return ErrStaleGuest
	}
	a, ok := r.bindings[pageKey{e.TabID, r.lastGen[e.TabID]}]
	b := a.binding
	if r.closed || !ok || e.AttachNonce == "" || a.nonce != e.AttachNonce || !time.Now().Before(a.expires) ||
		e.DriverGen != b.DriverGen || e.GuestWCID <= 0 || r.blocked(b.Partition) ||
		(e.ProductWCID != 0 && e.ProductWCID != b.ProductWCID) || (e.Partition != "" && e.Partition != b.Partition) {
		return denied()
	}
	for _, d := range r.drivers {
		if d.guest == e.GuestWCID {
			return denied()
		}
	}
	delete(r.bindings, b.key())
	r.drivers[pageKey{e.TabID, r.lastGen[e.TabID]}] = newDriver(r, b, e.GuestWCID)
	return nil
}

func (r *Relay) BoundDriver(b TabBinding) (*Driver, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.drivers[b.key()]
	if d == nil || d.binding != b || r.lastGen[b.TabID] != b.DriverGen {
		return nil, ErrStaleGuest
	}
	return d, nil
}

func (r *Relay) Driver(tab string) (*Driver, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.drivers[pageKey{tab, r.lastGen[tab]}]
	if d == nil {
		return nil, reject(browser.ErrorCodeDesktopUnavailable)
	}
	return d, nil
}

func (r *Relay) PendingPurges(ctx context.Context, rows []Purge) error {
	r.purgeMu.Lock()
	defer r.purgeMu.Unlock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return lost()
	}
	var send []Purge
	for _, p := range rows {
		if p.Status != "pending" {
			continue
		}
		if _, done := r.completed[p.ID]; done {
			continue
		}
		if _, pending := r.purges[p.ID]; pending {
			continue
		}
		r.purges[p.ID] = p
		for id, a := range r.bindings {
			if a.binding.Partition == p.Partition {
				a.nonce = ""
				r.bindings[id] = a
			}
		}
		for _, d := range r.drivers {
			if d.binding.Partition == p.Partition {
				d.invalidateLocked()
			}
		}
		send = append(send, p)
	}
	r.mu.Unlock()
	if len(send) == 0 {
		return nil
	}
	return r.send(ctx, &Envelope{Type: "pending_partition_purges", Purges: send})
}

func (r *Relay) ack(ctx context.Context, e *Envelope) error {
	// Serialize durable acknowledgments with the final pending check and transport write.
	r.purgeMu.Lock()
	defer r.purgeMu.Unlock()
	r.mu.Lock()
	p, ok := r.purges[e.PurgeID]
	if !ok || r.closed || e.OK == nil {
		r.mu.Unlock()
		return nil
	}
	if !*e.OK {
		r.retryLocked(ctx, p)
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	if r.callbacks.Ack != nil {
		if err := r.callbacks.Ack(ctx, p); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if cancel := r.retries[p.ID]; cancel != nil {
		cancel()
		delete(r.retries, p.ID)
	}
	delete(r.purges, p.ID)
	r.completed[p.ID] = struct{}{}
	r.mu.Unlock()
	return nil
}

func (r *Relay) retryLocked(ctx context.Context, p Purge) {
	if r.retries[p.ID] != nil {
		return
	}
	// The relay owns this retry beyond the lifetime of the incoming frame.
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.retries[p.ID] = cancel
	r.workers.Go(func() {
		defer cancel()
		timer := time.NewTimer(r.retryDelay)
		defer timer.Stop()
		select {
		case <-lifetime.Done():
			return
		case <-timer.C:
		}
		r.purgeMu.Lock()
		defer r.purgeMu.Unlock()
		r.mu.Lock()
		pending := !r.closed && lifetime.Err() == nil && r.purges[p.ID] == p
		r.mu.Unlock()
		if !pending {
			return
		}
		sendCtx, stop := context.WithTimeout(lifetime, r.sendTimeout)
		defer stop()
		err := r.send(sendCtx, &Envelope{Type: "pending_partition_purges", Purges: []Purge{p}})
		r.mu.Lock()
		delete(r.retries, p.ID)
		r.mu.Unlock()
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.WarnContext(ctx, "Cannot retry the desktop partition purge.", "purge_id", p.ID, "error", err)
		}
	})
}
