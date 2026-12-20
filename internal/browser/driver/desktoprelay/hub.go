// Package desktoprelay multiplexes browser tabs over an authenticated desktop connection.
package desktoprelay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
)

// Transport serializes complete NDJSON lines, honors write deadlines and unblocks
// outstanding writes on Close. The caller authenticates the local socket first.
type Transport interface {
	Send(ctx context.Context, line []byte) error
	Close() error
}

type Hub struct {
	mu       sync.Mutex
	profiles map[string]*Relay
}

type TabBinding struct {
	TabID, Partition string
	ProductWCID      int64
	DriverGen        uint64
}

type authorization struct {
	binding TabBinding
	nonce   string
	expires time.Time
}

type Purge struct {
	ID        string `json:"purge_id"`
	Partition string `json:"partition"`
	Status    string `json:"-"`
}

type Policy struct {
	Version uint64
	Hooks   []browser.NavigationHook
}

// Notify enqueues human input and visibility notifications. It must not wait
// for a driver reply on the relay's reader. Ack persists a successful purge.
type Callbacks struct {
	Notify func(Envelope)
	Guard  func(context.Context, Envelope) error
	Ack    func(context.Context, Purge) error
}

type Relay struct {
	mu              sync.Mutex
	hub             *Hub
	profile, client string
	transport       Transport
	callbacks       Callbacks
	closed          bool
	policy          Policy
	purges          map[string]Purge
	retries         map[string]*time.Timer
	bindings        map[string]authorization
	drivers         map[string]*Driver
	lastGen         map[string]uint64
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
		callbacks: cb,
		purges: make(
			map[string]Purge,
		),
		retries:  make(map[string]*time.Timer),
		bindings: make(map[string]authorization),
		drivers:  make(map[string]*Driver),
		lastGen:  make(map[string]uint64),
	}
	if old != nil {
		old.invalidate()
	}
	h.profiles[profile] = r
	h.mu.Unlock()
	if old != nil {
		if err := old.transport.Close(); err != nil {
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

func (r *Relay) invalidate() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.closed = true
	for _, d := range r.drivers {
		d.invalidateLocked()
	}
	for _, timer := range r.retries {
		timer.Stop()
	}
	clear(r.retries)
	clear(r.bindings)
	return true
}

func (r *Relay) Close() error {
	if !r.invalidate() {
		return nil
	}
	r.hub.mu.Lock()
	if r.hub.profiles[r.profile] == r {
		delete(r.hub.profiles, r.profile)
	}
	r.hub.mu.Unlock()
	return r.transport.Close()
}

// Register accepts only a daemon-owned binding. The desktop cannot choose
// another partition, product window or driver generation.
func (r *Relay) Register(b TabBinding) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || b.TabID == "" || b.Partition == "" || b.ProductWCID <= 0 || b.DriverGen <= r.lastGen[b.TabID] ||
		r.drivers[b.TabID] != nil {
		return denied()
	}
	r.bindings[b.TabID] = authorization{binding: b}
	r.lastGen[b.TabID] = b.DriverGen
	return nil
}

// Release revokes a pending nonce or a guest that attached as the caller canceled.
func (r *Relay) Release(ctx context.Context, b TabBinding) error {
	r.mu.Lock()
	if a, ok := r.bindings[b.TabID]; ok && a.binding == b {
		delete(r.bindings, b.TabID)
	} else if d := r.drivers[b.TabID]; d != nil && d.binding == b {
		d.invalidateLocked()
	} else {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	return r.send(ctx, Envelope{Type: envelopeRelease, TabID: b.TabID, DriverGen: b.DriverGen})
}

func (r *Relay) retiredLocked(e Envelope) bool {
	last := r.lastGen[e.TabID]
	if last == 0 {
		return false
	}
	if e.DriverGen != 0 && e.DriverGen != last {
		return e.DriverGen < last
	}
	_, pending := r.bindings[e.TabID]
	return !pending && r.drivers[e.TabID] == nil
}

func (r *Relay) blocked(partition string) bool {
	for _, p := range r.purges {
		if p.Partition == partition {
			return true
		}
	}
	return false
}

func (r *Relay) authorize(e Envelope) (Envelope, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retiredLocked(e) {
		return Envelope{}, ErrStaleGuest
	}
	a, ok := r.bindings[e.TabID]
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
	r.bindings[b.TabID] = a
	return Envelope{
		Type:        "authorize_tab_res",
		RequestID:   e.RequestID,
		TabID:       b.TabID,
		Partition:   b.Partition,
		ProductWCID: b.ProductWCID,
		DriverGen:   b.DriverGen,
		AttachNonce: a.nonce,
	}, nil
}

func (r *Relay) attach(e Envelope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retiredLocked(e) {
		return ErrStaleGuest
	}
	a, ok := r.bindings[e.TabID]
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
	delete(r.bindings, e.TabID)
	r.drivers[e.TabID] = newDriver(r, b, e.GuestWCID)
	return nil
}

func (r *Relay) Driver(tab string) (*Driver, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.drivers[tab]
	if d == nil {
		return nil, reject(browser.ErrorCodeDesktopUnavailable)
	}
	return d, nil
}

func (r *Relay) PendingPurges(ctx context.Context, rows []Purge) error {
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
	return r.send(ctx, Envelope{Type: "pending_partition_purges", Purges: send})
}

func (r *Relay) ack(ctx context.Context, e Envelope) error {
	r.mu.Lock()
	p, ok := r.purges[e.PurgeID]
	if ok && !r.closed && e.OK != nil && !*e.OK && r.retries[p.ID] == nil {
		r.retries[p.ID] = time.AfterFunc(time.Second, func() {
			r.mu.Lock()
			delete(r.retries, p.ID)
			pending := !r.closed && r.purges[p.ID] == p
			r.mu.Unlock()
			if pending {
				retry, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := r.send(retry, Envelope{Type: "pending_partition_purges", Purges: []Purge{p}}); err != nil {
					_ = r.Close()
				}
			}
		})
	}
	r.mu.Unlock()
	if !ok || e.OK == nil || !*e.OK {
		return nil
	}
	if r.callbacks.Ack != nil {
		if err := r.callbacks.Ack(ctx, p); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if r.purges[p.ID] == p {
		if timer := r.retries[p.ID]; timer != nil {
			timer.Stop()
			delete(r.retries, p.ID)
		}
		delete(r.purges, p.ID)
	}
	r.mu.Unlock()
	return nil
}
