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
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/desktoprelay"
)

type browserDesktop struct {
	mu       sync.Mutex
	hub      desktoprelay.Hub
	sessions map[string]*browserRelaySession
	closed   bool
	// appConnected gets the cookie protection of each app that connects. It can be nil.
	appConnected func(ctx context.Context, encrypted bool)
}

var _ browser.DesktopRuntime = (*browserDesktop)(nil)

type browserRelaySession struct {
	cfg      browser.DesktopConnection
	policyMu sync.Mutex
	policy   desktoprelay.Policy
	revision int64
	relay    *desktoprelay.Relay
	socket   *browserRelaySocket
	mu       sync.Mutex
	tabs     map[relayPage]*browserRelayBinding
	notices  chan struct{}
	queued   []desktoprelay.Envelope
	opens    sync.WaitGroup
}

type relayPage struct {
	id         string
	generation uint64
}

type browserRelayBinding struct {
	pageOpens  []relayPageRequest // Guarded by browserRelaySession.mu, active request first.
	unloadMu   sync.Mutex
	unload     *unloadRequest
	tab        browser.DesktopTab
	generation uint64
	attached   chan struct{}
	writerMu   sync.Mutex
	writer     browser.ActorKind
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
		slog.Warn("Cannot close the desktop relay.", "cause", diagnostics.FailureReason(err))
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
	if d.closed || s == nil || client != "" && s.cfg.ClientID != client && s.cfg.OperatorID != client {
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
	return browser.DesktopUnavailable("not_connected")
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
func (s *browserRelaySession) currentPolicy() (int64, []browser.NavigationHook, []string) {
	s.mu.Lock()
	workspaces := make(map[string]struct{}, len(s.tabs))
	for _, b := range s.tabs {
		workspaces[b.tab.WorkspaceID] = struct{}{}
	}
	s.mu.Unlock()
	var matched []string
	if slices.Contains(s.cfg.Capabilities, desktoprelay.CapabilityHookWorkspaces) {
		matched = make([]string, 0, len(workspaces))
	}
	if s.cfg.Policy == nil {
		if matched != nil && len(s.cfg.Hooks) > 0 {
			matched = append(matched, slices.Sorted(maps.Keys(workspaces))...)
		}
		return 0, s.cfg.Hooks, matched
	}
	if len(workspaces) == 0 {
		workspaces[""] = struct{}{}
	}
	var revision int64
	var combined browser.NavigationHook
	for ws := range workspaces {
		version, hook := s.cfg.Policy(s.cfg.ProfileID, ws)
		revision = max(revision, version)
		if matched != nil && ws != "" && hook != (browser.NavigationHook{}) {
			matched = append(matched, ws)
		}
		combined.Required = combined.Required || hook.Required
		combined.Timeout = max(combined.Timeout, hook.Timeout)
	}
	slices.Sort(matched)
	return revision, []browser.NavigationHook{combined}, matched
}

func (s *browserRelaySession) refreshPolicy(ctx context.Context) error {
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	select {
	case <-s.socket.done:
		return nil
	default:
	}
	revision, hooks, matched := s.currentPolicy()
	if revision == s.revision && slices.Equal(hooks, s.policy.Hooks) && slices.Equal(matched, s.policy.HookWorkspaces) {
		return nil
	}
	next := desktoprelay.Policy{Version: s.policy.Version + 1, Hooks: hooks, HookWorkspaces: matched}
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
		Checkpoint:   cfg.Checkpoint,
		Capabilities: cfg.Capabilities,
		Workspace: func(id string, gen uint64) string {
			if b := s.binding(id, gen); b != nil {
				return b.tab.WorkspaceID
			}
			return ""
		},
		Preflight: s.preflight,
		Notify:    s.notify,
		Guard:     s.guard,
		Ack: func(ctx context.Context, p desktoprelay.Purge) error {
			return cfg.Acknowledge(ctx, p.ID, true)
		},
	}
	s.revision, s.policy.Hooks, s.policy.HookWorkspaces = s.currentPolicy()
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
	encrypted, _ := d.hub.ReportApp(cfg.Capabilities)
	if d.appConnected != nil {
		d.appConnected(ctx, encrypted)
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
		tabs:    make(map[relayPage]*browserRelayBinding),
		notices: make(chan struct{}, 1),
	}
	if err := d.connect(ctx, s); err != nil {
		return err
	}
	worker, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { s.handleNotices(worker) })
	if cfg.Restore != nil {
		workers.Go(func() { cfg.Restore(worker) })
	}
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
		if err := s.relay.Handle(ctx, line); err != nil {
			if errors.Is(err, desktoprelay.ErrStaleGuest) ||
				(frame.Type == "cdp_reply" || frame.Type == desktoprelay.CertificateTrustResponse) &&
					errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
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
	return s.tabs[relayPage{id, generation}]
}

func (s *browserRelaySession) preflight(ctx context.Context, e *desktoprelay.Envelope) error {
	req := browser.NavigationRequest{URL: e.URL, TopLevel: e.TopLevel}
	if err := s.cfg.Guard.Check(ctx, req, nil); err != nil {
		// A rejected destination never reaches the tab's navigation guard.
		if e.TopLevel && errors.Is(err, &browser.Error{Code: browser.ErrorCodeNavigationBlocked}) {
			if b := s.binding(e.TabID, e.DriverGen); b != nil && b.tab.OpeningBlocked != nil {
				b.tab.OpeningBlocked(e.URL)
			}
		}
		return err
	}
	return s.refreshPolicy(context.WithoutCancel(ctx))
}

func (s *browserRelaySession) guard(ctx context.Context, e *desktoprelay.Envelope) error {
	b := s.binding(e.TabID, e.DriverGen)
	if b == nil {
		return relayUnavailable()
	}
	return b.tab.Guard(ctx, e.URL, e.ResourceType, e.TopLevel)
}

func (s *browserRelaySession) notify(e *desktoprelay.Envelope) {
	switch e.Type {
	case "attached":
		if b := s.binding(e.TabID, e.DriverGen); b != nil {
			select {
			case b.attached <- struct{}{}:
			default:
			}
		}
	case relayInputActivity, relayDependentWindow, relayAudible, relayGesture, relayPageOpen:
		if slices.Contains(s.cfg.Capabilities, activityCapability(e.Type)) {
			s.queueNotice(e)
		}
	case desktoprelay.CertificateError:
		if slices.Contains(s.cfg.Capabilities, desktoprelay.CapabilityCertificateTrust) {
			s.queueNotice(e)
		}
	case "human_input", "devtools", "detached", relayViewerSize, "load_failed", "fence_drained":
		s.queueNotice(e)
	}
}

func (s *browserRelaySession) detach(parent context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
	defer cancel()
	s.mu.Lock()
	tabs := slices.Collect(maps.Values(s.tabs))
	s.mu.Unlock()
	for _, b := range tabs {
		if err := b.tab.Notify(ctx, "disconnected", false, 0, s.cfg.OperatorID); err != nil {
			slog.WarnContext(
				ctx,
				"Cannot restore the desktop tab.",
				"tab_id",
				b.tab.ID,
				"cause",
				diagnostics.FailureReason(err),
			)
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
	key := relayPage{tab.ID, tab.Incarnation}
	if key.generation == 0 || s.tabs[key] != nil {
		s.mu.Unlock()
		return nil, relayUnavailable()
	}
	b := &browserRelayBinding{tab: tab, generation: tab.Incarnation, attached: make(chan struct{}, 1)}
	s.tabs[key] = b
	s.mu.Unlock()
	driver, err := s.attach(ctx, b)
	if err != nil {
		s.forget(b)
		if detail, ok := errors.AsType[*browser.Error](
			err,
		); ok && detail.Code == browser.ErrorCodeDesktopUnavailable &&
			detail.Cause != "" {
			return nil, err
		}
		return nil, errors.Join(browser.DesktopUnavailable("attach_failed"), err)
	}
	p := &browserDesktopPage{Driver: driver, session: s, binding: b}
	p.epoch.Store(1)
	return p, nil
}

func (s *browserRelaySession) forget(b *browserRelayBinding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := relayPage{b.tab.ID, b.generation}
	if s.tabs[key] == b {
		delete(s.tabs, key)
	}
}

func (s *browserRelaySession) openTab(b *browserRelayBinding) desktoprelay.Envelope {
	return desktoprelay.Envelope{
		Type: "open_tab", TabID: b.tab.ID, WorkspaceID: b.tab.WorkspaceID,
		ProductWCID: s.cfg.ProductWCID, DriverGen: b.generation,
	}
}

func (s *browserRelaySession) attach(
	ctx context.Context,
	b *browserRelayBinding,
) (_ *desktoprelay.Driver, attachErr error) {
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
	if err := s.relay.Register(binding, b.tab.Restores); err != nil {
		return nil, err
	}
	defer func() {
		if attachErr != nil {
			s.forget(b)
			cleanup := errors.Join(s.relay.Release(transport, binding), s.refreshPolicy(transport))
			if cleanup != nil && errors.Is(attachErr, browser.ErrDesktopAttachTimeout) {
				// Save a dormant tab only after the relay retired its pending binding.
				attachErr = cleanup
			} else {
				attachErr = errors.Join(attachErr, cleanup)
			}
		}
	}()
	line, err := json.Marshal(s.openTab(b)) //nolint:gosec // G117: openTab sets only tab and workspace bindings.
	if err != nil {
		return nil, err
	}
	if err = s.socket.Send(transport, append(line, '\n')); err != nil {
		return nil, errors.Join(err, s.relay.Close())
	}
	select {
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), browser.ErrDesktopAttachTimeout) {
			return nil, browser.ErrDesktopAttachTimeout
		}
		return nil, ctx.Err()
	case <-s.socket.done:
		return nil, relayUnavailable()
	case <-b.attached:
		return s.relay.BoundDriver(binding)
	}
}
