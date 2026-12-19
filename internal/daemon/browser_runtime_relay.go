package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
)

type browserDesktop struct {
	mu       sync.Mutex
	hub      desktoprelay.Hub
	sessions map[string]*browserRelaySession
	closed   bool
}

var _ browser.DesktopRuntime = (*browserDesktop)(nil)

type browserRelaySession struct {
	cfg        browser.DesktopConnection
	policyMu   sync.Mutex
	policy     desktoprelay.Policy
	revision   int64
	relay      *desktoprelay.Relay
	socket     *browserRelaySocket
	mu         sync.Mutex
	tabs       map[string]*browserRelayBinding
	generation uint64
	notices    chan desktoprelay.Envelope
}

type browserRelayBinding struct {
	tab        browser.DesktopTab
	generation uint64
	attached   chan struct{}
}

type browserRelaySocket struct {
	conn      io.ReadWriteCloser
	write     sync.Mutex
	closeOnce sync.Once
	err       error
	done      chan struct{}
}

var _ desktoprelay.Transport = (*browserRelaySocket)(nil)

func (s *browserRelaySocket) Close() error {
	s.closeOnce.Do(func() {
		close(s.done)
		s.err = s.conn.Close()
	})
	return s.err
}

func (s *browserRelaySocket) stop() {
	if err := s.Close(); err != nil {
		slog.Warn("Cannot close the desktop relay.")
	}
}

func (s *browserRelaySocket) Send(ctx context.Context, line []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s.write.Lock()
	defer s.write.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, s.stop)
	defer stop()
	n, err := s.conn.Write(line)
	if err == nil && n != len(line) {
		return io.ErrShortWrite
	}
	return err
}

func (d *browserDesktop) Connected(profile, client string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.sessions[profile]
	if d.closed || s == nil || client != "" && s.cfg.ClientID != client {
		return false
	}
	select {
	case <-s.socket.done:
		return false
	default:
		return true
	}
}

func relayUnavailable() error {
	return &browser.Error{
		Code:    browser.ErrorCodeDesktopUnavailable,
		Message: "Connect the desktop to use this runtime.",
	}
}

func relayPurges(profile string, rows []browser.PartitionPurge) []desktoprelay.Purge {
	var out []desktoprelay.Purge
	for _, p := range rows {
		if p.ProfileID == profile {
			out = append(out, desktoprelay.Purge{ID: p.ID, Partition: p.Partition, Status: "pending"})
		}
	}
	return out
}

func (d *browserDesktop) Purge(ctx context.Context, rows []browser.PartitionPurge) error {
	d.mu.Lock()
	sessions := slices.Collect(maps.Values(d.sessions))
	d.mu.Unlock()
	var err error
	for _, s := range sessions {
		if pending := relayPurges(s.cfg.ProfileID, rows); len(pending) > 0 {
			err = errors.Join(err, s.relay.PendingPurges(ctx, pending))
		}
	}
	return err
}

func (d *browserDesktop) RefreshPolicy(ctx context.Context) error {
	d.mu.Lock()
	sessions := slices.Collect(maps.Values(d.sessions))
	d.mu.Unlock()
	var result error
	for _, s := range sessions {
		result = errors.Join(result, s.refreshPolicy(ctx))
	}
	return result
}

// A relay has one offline policy. Use the strictest rule across its active workspaces.
func (s *browserRelaySession) currentPolicy() (int64, []browser.NavigationHook) {
	if s.cfg.Policy == nil {
		return 0, s.cfg.Hooks
	}
	s.mu.Lock()
	workspaces := make(map[string]struct{}, len(s.tabs))
	for _, b := range s.tabs {
		workspaces[b.tab.WorkspaceID] = struct{}{}
	}
	s.mu.Unlock()
	if len(workspaces) == 0 {
		workspaces[""] = struct{}{}
	}
	var revision int64
	var combined browser.NavigationHook
	for ws := range workspaces {
		version, hook := s.cfg.Policy(s.cfg.ProfileID, ws)
		revision = max(revision, version)
		combined.Required = combined.Required || hook.Required
		combined.Timeout = max(combined.Timeout, hook.Timeout)
	}
	return revision, []browser.NavigationHook{combined}
}

func (s *browserRelaySession) refreshPolicy(ctx context.Context) error {
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	select {
	case <-s.socket.done:
		return nil
	default:
	}
	revision, hooks := s.currentPolicy()
	if revision == s.revision && slices.Equal(hooks, s.policy.Hooks) {
		return nil
	}
	next := desktoprelay.Policy{Version: s.policy.Version + 1, Hooks: hooks}
	if err := s.relay.SetPolicy(ctx, next); err != nil {
		return err
	}
	s.policy = next
	s.revision = revision
	return nil
}

func (d *browserDesktop) Close() error {
	d.mu.Lock()
	d.closed = true
	sessions := slices.Collect(maps.Values(d.sessions))
	d.mu.Unlock()
	var err error
	for _, s := range sessions {
		err = errors.Join(err, s.relay.Close())
	}
	return err
}

func (d *browserDesktop) connect(ctx context.Context, s *browserRelaySession) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return relayUnavailable()
	}
	cfg := s.cfg
	pending, err := cfg.Pending(ctx)
	if err != nil {
		return err
	}
	cb := desktoprelay.Callbacks{
		Notify: s.notify,
		Guard:  s.guard,
		Ack: func(ctx context.Context, p desktoprelay.Purge) error {
			return cfg.Acknowledge(ctx, p.ID, true)
		},
	}
	s.revision, s.policy.Hooks = s.currentPolicy()
	s.policy.Version = 1
	s.relay, err = d.hub.Connect(
		ctx,
		cfg.ProfileID,
		cfg.ClientID,
		cfg.Replace,
		s.socket,
		cb,
		s.policy,
		relayPurges(cfg.ProfileID, pending),
	)
	if err != nil {
		return err
	}
	d.sessions[cfg.ProfileID] = s
	return nil
}

func (d *browserDesktop) Serve(
	ctx context.Context,
	cfg browser.DesktopConnection,
	conn io.ReadWriteCloser,
) (err error) {
	socket := &browserRelaySocket{conn: conn, done: make(chan struct{})}
	defer func() { err = errors.Join(err, socket.Close()) }()
	stop := context.AfterFunc(ctx, socket.stop)
	defer stop()
	s := &browserRelaySession{
		cfg:     cfg,
		socket:  socket,
		tabs:    make(map[string]*browserRelayBinding),
		notices: make(chan desktoprelay.Envelope, 128),
	}
	if err := d.connect(ctx, s); err != nil {
		return err
	}
	worker, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { s.handleNotices(worker) })
	defer func() {
		cancel()
		err = errors.Join(err, s.relay.Close())
		d.mu.Lock()
		if d.sessions[cfg.ProfileID] == s {
			delete(d.sessions, cfg.ProfileID)
		}
		closed := d.closed
		d.mu.Unlock()
		workers.Wait()
		if !closed {
			s.detach(ctx)
		}
	}()
	reader := bufio.NewScanner(conn)
	reader.Buffer(make([]byte, 64<<10), desktoprelay.MaxFrameBytes+1)
	for reader.Scan() {
		line := reader.Bytes()
		var frame struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &frame); err != nil {
			return err
		}
		if frame.Type == "nav_guard_req" {
			if err := s.refreshPolicy(ctx); err != nil {
				return err
			}
		}
		if err := s.relay.Handle(ctx, line); err != nil {
			if errors.Is(err, desktoprelay.ErrStaleGuest) ||
				frame.Type == "cdp_reply" && errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
				continue
			}
			return err
		}
	}
	return reader.Err()
}

func (s *browserRelaySession) binding(id string, generation uint64) *browserRelayBinding {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.tabs[id]
	if b == nil || generation != b.generation {
		return nil
	}
	return b
}

func (s *browserRelaySession) guard(ctx context.Context, e desktoprelay.Envelope) error {
	b := s.binding(e.TabID, e.DriverGen)
	if b == nil {
		return relayUnavailable()
	}
	return b.tab.Guard(ctx, e.URL, e.ResourceType, e.TopLevel)
}

func (s *browserRelaySession) notify(e desktoprelay.Envelope) {
	switch e.Type {
	case "attached":
		if b := s.binding(e.TabID, e.DriverGen); b != nil {
			close(b.attached)
		}
	case "human_input", "devtools", "detached":
		select {
		case s.notices <- e:
		default:
			s.socket.stop()
		}
	}
}

func (s *browserRelaySession) handleNotices(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-s.notices:
			b := s.binding(e.TabID, e.DriverGen)
			if b == nil {
				continue
			}
			open := e.Open != nil && *e.Open
			if err := b.tab.Notify(ctx, e.Type, open, e.Epoch, s.cfg.ClientID); err != nil {
				slog.WarnContext(ctx, "Cannot apply a desktop browser event.", "tab_id", e.TabID, "event", e.Type)
			}
		}
	}
}

func (s *browserRelaySession) detach(parent context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
	defer cancel()
	s.mu.Lock()
	tabs := slices.Collect(maps.Values(s.tabs))
	s.mu.Unlock()
	for _, b := range tabs {
		if err := b.tab.Notify(ctx, "disconnected", false, 0, s.cfg.ClientID); err != nil {
			slog.WarnContext(ctx, "Cannot restore the desktop tab.", "tab_id", b.tab.ID)
		}
	}
}

func (d *browserDesktop) Open(ctx context.Context, tab browser.DesktopTab) (browser.PageDriver, error) {
	d.mu.Lock()
	s := d.sessions[tab.ProfileID]
	closed := d.closed
	d.mu.Unlock()
	if closed || s == nil {
		return nil, relayUnavailable()
	}
	s.mu.Lock()
	if s.tabs[tab.ID] != nil {
		s.mu.Unlock()
		return nil, relayUnavailable()
	}
	s.generation++
	b := &browserRelayBinding{tab: tab, generation: s.generation, attached: make(chan struct{})}
	s.tabs[tab.ID] = b
	s.mu.Unlock()
	driver, err := s.attach(ctx, b)
	if err != nil {
		s.forget(b)
		return nil, err
	}
	p := &browserDesktopPage{Driver: driver, session: s, binding: b}
	p.epoch.Store(1)
	return p, nil
}

func (s *browserRelaySession) forget(b *browserRelayBinding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tabs[b.tab.ID] == b {
		delete(s.tabs, b.tab.ID)
	}
}

func (s *browserRelaySession) attach(ctx context.Context, b *browserRelayBinding) (*desktoprelay.Driver, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The socket bounds each write. A caller cancellation must not interrupt
	// a shared NDJSON frame or close the transport for other tabs.
	transport := context.WithoutCancel(ctx)
	if err := s.refreshPolicy(transport); err != nil {
		return nil, err
	}
	binding := desktoprelay.TabBinding{
		TabID:       b.tab.ID,
		Partition:   b.tab.Partition,
		ProductWCID: s.cfg.ProductWCID,
		DriverGen:   b.generation,
	}
	if err := s.relay.Register(binding); err != nil {
		return nil, err
	}
	line, err := json.Marshal(
		desktoprelay.Envelope{
			Type:        "open_tab",
			TabID:       b.tab.ID,
			WorkspaceID: b.tab.WorkspaceID,
			ProductWCID: s.cfg.ProductWCID,
			DriverGen:   b.generation,
		},
	)
	if err != nil {
		return nil, err
	}
	if err = s.socket.Send(transport, append(line, '\n')); err != nil {
		return nil, errors.Join(err, s.relay.Close())
	}
	select {
	case <-ctx.Done():
		s.forget(b)
		return nil, errors.Join(
			relayUnavailable(),
			ctx.Err(),
			s.relay.Release(transport, binding),
			s.refreshPolicy(transport),
		)
	case <-s.socket.done:
		return nil, relayUnavailable()
	case <-b.attached:
		return s.relay.Driver(b.tab.ID)
	}
}

type browserDesktopPage struct {
	*desktoprelay.Driver
	session *browserRelaySession
	binding *browserRelayBinding
	epoch   atomic.Uint64
}

var _ browser.PageDriver = (*browserDesktopPage)(nil)

func (p *browserDesktopPage) Close(ctx context.Context) error {
	p.session.forget(p.binding)
	return errors.Join(p.Driver.Close(ctx), p.session.refreshPolicy(ctx))
}

func (p *browserDesktopPage) FenceTakeover(ctx context.Context, epoch uint64) error {
	if err := p.Driver.FenceTakeover(ctx, epoch); err != nil {
		return err
	}
	p.epoch.Store(epoch)
	return nil
}

func (p *browserDesktopPage) Call(
	ctx context.Context,
	sid string,
	epoch uint64,
	method string,
	params, result any,
) error {
	if epoch == 0 && method == "Runtime.evaluate" {
		epoch = p.epoch.Load()
	}
	return p.Driver.Call(ctx, sid, epoch, method, params, result)
}
