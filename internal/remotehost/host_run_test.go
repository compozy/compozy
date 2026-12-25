package remotehost

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/remoteproto"
)

// Invariant: idle expiry ticks skip serial/ingress locking when no live remote requests exist
// and the active lease has not expired, while still expiring live requests and expired leases promptly.
// Owning layer: remotehost hostRun background ticker.
func TestHostRunTickExpiryIdleGating(t *testing.T) {
	t.Parallel()

	t.Run("Should skip expiry and ingress when idle with a valid lease", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		var syncCalls atomic.Int64
		sessions := &Sessions{
			now:  func() time.Time { return now },
			live: make(map[*liveRequest]struct{}),
			admission: admissionState{
				lease: remoteproto.EntitlementLease{Sequence: 1, ValidUntil: now.Add(time.Hour).Unix()},
			},
		}
		run := &hostRun{
			ctx:      t.Context(),
			sessions: sessions,
			syncEndpoint: func(context.Context, ingress.RemoteEndpoint) error {
				syncCalls.Add(1)
				return nil
			},
		}
		host := &Host{opts: HostOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}

		// Lock serial to prove idle tickExpiry does not attempt to acquire serial.
		sessions.serial.Lock()
		defer sessions.serial.Unlock()

		host.tickExpiry(run)
		if got := syncCalls.Load(); got != 0 {
			t.Fatalf("idle syncIngress calls = %d, want 0", got)
		}
	})

	t.Run("Should close a stream at lease expiry while a session read holds the serial lock", func(t *testing.T) {
		t.Parallel()

		sessions, storage, now, snapshot := newValidateCommitFixture(t)
		member := snapshot.Devices[1]
		ctx, release := beginValidateRequest(
			t, sessions, storage, now, member.DeviceID, member.JKTs[0], remoteproto.ScopeTerminal,
		)
		defer release()
		principal, _ := PrincipalFromContext(ctx)
		var code int
		OnStreamClose(ctx, func(status int, _ string) { code = status })
		run := &hostRun{ctx: t.Context(), sessions: sessions}
		host := &Host{opts: HostOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
		host.tickExpiry(run)
		if ctx.Err() != nil || code != 0 {
			t.Fatalf("stream closed before lease expiry with code %d", code)
		}

		sessions.now = func() time.Time { return now.Add(remoteproto.LeaseTTL) }
		sessions.serial.Lock()
		done := make(chan struct{})
		go func() {
			defer close(done)
			host.tickExpiry(run)
		}()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
			t.Error("stream remained open while the session read held the serial lock")
		}
		sessions.serial.Unlock()
		<-done

		if code != 4402 || !errors.Is(context.Cause(ctx), ErrEntitlement) {
			t.Fatalf("stream close = (%d, %v), want (4402, ErrEntitlement)", code, context.Cause(ctx))
		}
		session, err := storage.RemoteSession(t.Context(), principal.session.CredentialHash)
		if err != nil || !session.Revoked {
			t.Fatalf("stored session revoked = %t, error = %v, want (true, nil)", session.Revoked, err)
		}
	})

	t.Run("Should detect pending work when live requests exist or lease expires", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		sessions := &Sessions{
			now:  func() time.Time { return now },
			live: make(map[*liveRequest]struct{}),
			admission: admissionState{
				lease: remoteproto.EntitlementLease{Sequence: 1, ValidUntil: now.Add(time.Minute).Unix()},
			},
		}
		run := &hostRun{ctx: t.Context(), sessions: sessions}

		hasLive, leaseExpired := run.expiryWorkPending()
		if hasLive || leaseExpired {
			t.Fatalf("idle expiryWorkPending = (%t, %t), want (false, false)", hasLive, leaseExpired)
		}

		req := &liveRequest{}
		sessions.live[req] = struct{}{}
		hasLive, leaseExpired = run.expiryWorkPending()
		if !hasLive || leaseExpired {
			t.Fatalf("live expiryWorkPending = (%t, %t), want (true, false)", hasLive, leaseExpired)
		}
		delete(sessions.live, req)

		now = now.Add(2 * time.Minute)
		hasLive, leaseExpired = run.expiryWorkPending()
		if hasLive || !leaseExpired {
			t.Fatalf("expired lease expiryWorkPending = (%t, %t), want (false, true)", hasLive, leaseExpired)
		}
	})
}

// Invariant: each period of stale phone access writes one warning, and a computer with no phone
// writes none. Owning layer: remotehost hostRun background ticker.
func TestHostRunWarnsUnconfirmedAccess(t *testing.T) {
	t.Parallel()

	started := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	setup := func(kind remoteproto.DeviceKind) (*Host, *hostRun, *time.Time, *bytes.Buffer) {
		now := started
		var output bytes.Buffer
		run := &hostRun{startedAt: started, sessions: &Sessions{
			now: func() time.Time { return now },
			admission: admissionState{snapshot: remoteproto.SecuritySnapshot{
				Devices: []remoteproto.SnapshotDevice{{DeviceID: "dev_one", Kind: kind}},
			}},
		}}
		host := &Host{opts: HostOptions{Logger: slog.New(slog.NewTextHandler(&output, nil))}}
		return host, run, &now, &output
	}
	const message = "remotehost: mobile access unconfirmed"

	t.Run("Should warn once in each stale period", func(t *testing.T) {
		t.Parallel()
		host, run, now, output := setup(remoteproto.DeviceKindMobile)
		host.tickExpiry(run)
		if output.Len() != 0 {
			t.Fatalf("startup log = %q, want none inside the freshness window", output.String())
		}
		*now = started.Add(MobileFreshness + time.Second)
		host.tickExpiry(run)
		host.tickExpiry(run)
		if got := strings.Count(output.String(), message); got != 1 {
			t.Fatalf("warnings = %d, want 1; log=%s", got, output.String())
		}
		if !strings.Contains(output.String(), "snapshot_age=5m1s") {
			t.Fatalf("log = %q, want the confirmation age", output.String())
		}
		run.sessions.ConfirmAccess()
		host.tickExpiry(run)
		*now = now.Add(MobileFreshness + time.Second)
		host.tickExpiry(run)
		if got := strings.Count(output.String(), message); got != 2 {
			t.Fatalf("warnings after a second stale period = %d, want 2", got)
		}
	})

	t.Run("Should stay quiet without a phone", func(t *testing.T) {
		t.Parallel()
		host, run, now, output := setup(remoteproto.DeviceKindDesktop)
		*now = started.Add(time.Hour)
		host.tickExpiry(run)
		if output.Len() != 0 {
			t.Fatalf("log = %q, want none", output.String())
		}
	})
}

// Invariant: each address follows the network without an effect on the others.
// Owning layer: remotehost listener set.
func TestListenerSetRefresh(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	handler := func(Listener) http.Handler { return http.NotFoundHandler() }
	open := func(t *testing.T) *listenerSet {
		t.Helper()
		set := &listenerSet{entries: make(map[listenAddress]*listenerRun)}
		t.Cleanup(set.close)
		return set
	}
	accepts := func(t *testing.T, address string) bool {
		t.Helper()
		dialer := net.Dialer{Timeout: time.Second}
		socket, err := dialer.DialContext(t.Context(), "tcp", address)
		if err != nil {
			return false
		}
		if err := socket.Close(); err != nil {
			t.Error(err)
		}
		return true
	}

	t.Run("Should open the other addresses and try a used one again", func(t *testing.T) {
		t.Parallel()
		used, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = used.Close() })
		set := open(t)
		direct := listenAddress{ListenerDirect, used.Addr().String()}
		desired := []listenAddress{{ListenerTunnel, "127.0.0.1:0"}, direct}
		failed := set.refresh(t.Context(), desired, now, handler)
		if code := startDiagnosis(failed[direct]).Code; len(failed) != 1 || code != startPortInUse {
			t.Fatalf("failed addresses = %v with code %s, want only the used one", failed, code)
		}
		tunnel := set.addresses(ListenerTunnel)
		if len(tunnel) != 1 || len(set.addresses(ListenerDirect)) != 0 {
			t.Fatalf("addresses = %v and %v, want only the tunnel", tunnel, set.addresses(ListenerDirect))
		}
		if err := used.Close(); err != nil {
			t.Fatal(err)
		}
		if failed := set.refresh(t.Context(), desired, now, handler); len(failed) != 0 {
			t.Fatalf("failed addresses after the port is free = %v", failed)
		}
		if got := set.addresses(ListenerDirect); !slices.Equal(got, []string{direct.address}) {
			t.Fatalf("direct addresses = %v, want %s", got, direct.address)
		}
		if got := set.addresses(ListenerTunnel); !slices.Equal(got, tunnel) {
			t.Fatalf("tunnel address = %v, want the open listener %v", got, tunnel)
		}
	})

	t.Run("Should hide a lost address at once and close it only when it stays away", func(t *testing.T) {
		t.Parallel()
		set := open(t)
		desired := []listenAddress{{ListenerDirect, "127.0.0.1:0"}}
		if failed := set.refresh(t.Context(), desired, now, handler); len(failed) != 0 {
			t.Fatalf("failed addresses = %v", failed)
		}
		bound := set.addresses(ListenerDirect)[0]
		set.refresh(t.Context(), nil, now, handler)
		if got := set.addresses(ListenerDirect); len(got) != 0 {
			t.Fatalf("addresses without a network = %v, want none", got)
		}
		if !accepts(t, bound) {
			t.Fatal("the listener closed as soon as its address went away")
		}
		set.refresh(t.Context(), desired, now.Add(time.Minute), handler)
		if got := set.addresses(ListenerDirect); !slices.Equal(got, []string{bound}) {
			t.Fatalf("addresses after the network returned = %v, want %s", got, bound)
		}
		lost := now.Add(time.Hour)
		set.refresh(t.Context(), nil, lost, handler)
		set.refresh(t.Context(), nil, lost.Add(absentAddressRetention), handler)
		if accepts(t, bound) {
			t.Fatal("the listener of a lost address stayed open")
		}
	})
}

type addressCloud struct {
	HostCloud
	published [][]string
}

func (c *addressCloud) UpdateRemoteAccess(
	context.Context, remoteproto.ComputerID, ed25519.PrivateKey, bool, []string,
) error {
	return nil
}

func (c *addressCloud) PublishDirectAddresses(
	_ context.Context, _ remoteproto.ComputerID, _ ed25519.PrivateKey, addresses []string,
) error {
	c.published = append(c.published, addresses)
	return nil
}

// Invariant: the cloud receives each change of the direct addresses one time while remote access is on.
// Owning layer: remotehost address publisher.
func TestHostPublishesDirectAddresses(t *testing.T) {
	t.Parallel()

	t.Run("Should publish only changes and nothing after remote access is off", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		handler := func(Listener) http.Handler { return http.NotFoundHandler() }
		cloud := &addressCloud{}
		host := &Host{cloud: cloud}
		run := &hostRun{
			ctx: t.Context(), control: &controlLink{id: "cmp_one"},
			listeners: listenerSet{entries: make(map[listenAddress]*listenerRun)},
			published: publishedAddresses{wake: make(chan struct{}, 1)},
		}
		t.Cleanup(run.listeners.close)
		cfg := config.DefaultRemoteConfig()
		cfg.Direct.Enabled = true
		run.ingressConfig.Store(&cfg)
		publish := func(want bool) {
			t.Helper()
			changed, err := host.publishDirectAddresses(run)
			if err != nil || changed != want {
				t.Fatalf("publishDirectAddresses() = (%t, %v), want (%t, nil)", changed, err, want)
			}
		}
		desired := []listenAddress{{ListenerDirect, "127.0.0.1:0"}}
		run.listeners.refresh(t.Context(), desired, now, handler)
		bound := run.listeners.addresses(ListenerDirect)
		publish(true)
		publish(false)
		run.listeners.refresh(t.Context(), nil, now, handler)
		publish(true)
		if err := host.updateRemoteAccess(t.Context(), run, false, nil); err != nil {
			t.Fatal(err)
		}
		run.listeners.refresh(t.Context(), desired, now, handler)
		publish(false)
		if len(cloud.published) != 2 || !slices.Equal(cloud.published[0], bound) || len(cloud.published[1]) != 0 {
			t.Fatalf("published addresses = %v, want %v and then none", cloud.published, bound)
		}
	})
}

func BenchmarkHostRunTickExpiryIdle(b *testing.B) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	sessions := &Sessions{
		now:  func() time.Time { return now },
		live: make(map[*liveRequest]struct{}),
		admission: admissionState{
			lease: remoteproto.EntitlementLease{Sequence: 1, ValidUntil: now.Add(time.Hour).Unix()},
		},
	}
	run := &hostRun{
		ctx:      b.Context(),
		sessions: sessions,
		syncEndpoint: func(context.Context, ingress.RemoteEndpoint) error {
			return nil
		},
	}
	host := &Host{opts: HostOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	b.ReportAllocs()
	for b.Loop() {
		host.tickExpiry(run)
	}
}
