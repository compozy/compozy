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
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/compozy/compozy/internal/cloudclient"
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
	logger := slog.New(slog.DiscardHandler)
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
		failed := set.refresh(t.Context(), logger, desired, now, handler)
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
		if failed := set.refresh(t.Context(), logger, desired, now, handler); len(failed) != 0 {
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
		if failed := set.refresh(t.Context(), logger, desired, now, handler); len(failed) != 0 {
			t.Fatalf("failed addresses = %v", failed)
		}
		bound := set.addresses(ListenerDirect)[0]
		set.refresh(t.Context(), logger, nil, now, handler)
		if got := set.addresses(ListenerDirect); len(got) != 0 {
			t.Fatalf("addresses without a network = %v, want none", got)
		}
		if !accepts(t, bound) {
			t.Fatal("the listener closed as soon as its address went away")
		}
		set.refresh(t.Context(), logger, desired, now.Add(time.Minute), handler)
		if got := set.addresses(ListenerDirect); !slices.Equal(got, []string{bound}) {
			t.Fatalf("addresses after the network returned = %v, want %s", got, bound)
		}
		lost := now.Add(time.Hour)
		set.refresh(t.Context(), logger, nil, lost, handler)
		set.refresh(t.Context(), logger, nil, lost.Add(absentAddressRetention), handler)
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

	t.Run("Should skip local virtual networks while retaining LAN and VPN interfaces", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{
			"docker0", "veth024", "br-968c3", "virbr0", "bridge100", "vmnet8",
			"vEthernet (WSL)", "vEthernet (WSL (Hyper-V firewall))", "vEthernet (Default Switch)",
			"vEthernet (nat)", "vEthernet (NAT)", "vEthernet (DockerNAT)",
		} {
			if directInterface(net.Interface{Name: name, Flags: net.FlagUp}) {
				t.Errorf("direct discovery included %q", name)
			}
		}
		for _, name := range []string{"en0", "eth0", "wlan0", "utun8", "tailscale0", "wg0", "vEthernet (Office LAN)"} {
			if !directInterface(net.Interface{Name: name, Flags: net.FlagUp}) ||
				directInterface(net.Interface{Name: name}) {
				t.Errorf("direct discovery ignored link state for %q", name)
			}
		}
		host := &Host{}
		cfg := config.DefaultRemoteConfig()
		cfg.Direct.Enabled = true
		cfg.Direct.Addresses = []string{"172.17.0.1"}
		addrs, err := host.listenerAddresses(cfg)
		if err != nil || !slices.ContainsFunc(addrs, func(a listenAddress) bool {
			return a.kind == ListenerDirect && strings.HasPrefix(a.address, "172.17.0.1:")
		}) {
			t.Fatalf("configured addresses = %v, error = %v", addrs, err)
		}
	})

	t.Run("Should publish only changes and nothing after remote access is off", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		handler := func(Listener) http.Handler { return http.NotFoundHandler() }
		logger := slog.New(slog.DiscardHandler)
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
		run.listeners.refresh(t.Context(), logger, desired, now, handler)
		bound := run.listeners.addresses(ListenerDirect)
		publish(true)
		publish(false)
		run.listeners.refresh(t.Context(), logger, nil, now, handler)
		publish(true)
		if err := host.updateRemoteAccess(t.Context(), run, false, nil); err != nil {
			t.Fatal(err)
		}
		run.listeners.refresh(t.Context(), logger, desired, now, handler)
		publish(false)
		if len(cloud.published) != 2 || !slices.Equal(cloud.published[0], bound) || len(cloud.published[1]) != 0 {
			t.Fatalf("published addresses = %v, want %v and then none", cloud.published, bound)
		}
	})
}

// refusingCloud ends the first control link with one error and stops the link at its second attempt.
type refusingCloud struct {
	failure  func() error
	stop     context.CancelFunc
	attempts []time.Time
}

func (c *refusingCloud) Origin() string { return "https://cloud.example.test" }

func (c *refusingCloud) OpenComputerControl(context.Context, remoteproto.ComputerID) (*websocket.Conn, error) {
	c.attempts = append(c.attempts, time.Now())
	if len(c.attempts) > 1 {
		c.stop()
	}
	return nil, c.failure()
}

// Invariant: control links that end at the same moment return at different moments, and none returns before the time
// that the cloud gave. Owning layer: remotehost control link.
func TestControlLinkReconnectSpread(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		failure func() error
		floor   time.Duration
		spread  time.Duration
	}{
		{
			name:    "Should spread the links that a closing replica ended",
			failure: func() error { return errControlGoingAway },
			floor:   controlRetryBase, spread: 500 * time.Millisecond,
		},
		{
			name: "Should spread the links after the time that the cloud gave",
			failure: func() error {
				return &cloudclient.Failure{
					Status: http.StatusServiceUnavailable, Code: "temporarily_unavailable",
					RetryAt: time.Now().Add(5 * time.Second),
				}
			},
			floor: 5*time.Second + controlRetryBase, spread: 100 * time.Millisecond,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var waits []time.Duration
				for range 50 {
					ctx, cancel := context.WithCancel(t.Context())
					cloud := &refusingCloud{failure: tc.failure, stop: cancel}
					link := &controlLink{
						cloud:    cloud,
						id:       "cmp_one",
						logger:   slog.New(slog.DiscardHandler),
						sessions: &Sessions{now: time.Now},
					}
					link.run(ctx)
					cancel()
					waits = append(waits, cloud.attempts[1].Sub(cloud.attempts[0]))
				}
				first, last := slices.Min(waits), slices.Max(waits)
				if first < tc.floor {
					t.Errorf("first link returned after %s, want at least %s", first, tc.floor)
				}
				if last-first < tc.spread {
					t.Errorf("links returned within %s, want them spread over more than %s", last-first, tc.spread)
				}
			})
		})
	}
}

type readyConnector struct{}

func (readyConnector) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
}

// Invariant: a connected hosted route asks the cloud again only after the refresh interval, and one minute after a
// failure. Owning layer: remotehost hosted route.
func TestHostedRouteRefresh(t *testing.T) {
	t.Parallel()

	t.Run("Should ask after 10 to 15 minutes and repeat a failed refresh after one minute", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			credentials := remoteproto.HostedTunnel{
				Hostname: "one.example.test", ConnectorToken: "tunnel-credential",
				Mode: remoteproto.HostedTunnelEntitlementOnly,
			}
			stopped := make(chan error, 1)
			asked := []time.Time{time.Now()}
			route := &hostedRun{
				logger: slog.New(slog.DiscardHandler), now: time.Now, onChange: func(context.Context) {},
				fetch: func(context.Context) (remoteproto.HostedTunnel, error) {
					asked = append(asked, time.Now())
					switch len(asked) {
					case 2:
						return remoteproto.HostedTunnel{}, &cloudclient.Failure{Status: http.StatusServiceUnavailable}
					case 4:
						stopped <- nil
					}
					return credentials, nil
				},
			}
			route.view.Store(new(hostedView{status: hostedStatus(hostedStateStarting, RemoteDiagnosis{})}))
			ready, _, _ := route.observeProcess(t.Context(), &http.Client{Transport: readyConnector{}},
				&cloudflaredProcess{
					done: stopped, readyURL: "http://127.0.0.1/ready", diagnostics: &cloudflaredDiagnostics{},
				}, credentials)
			if !ready || len(asked) != 4 {
				t.Fatalf("route ready = %t after %d refreshes, want a ready route and 3", ready, len(asked)-1)
			}
			for i, limits := range [][2]time.Duration{
				{10 * time.Minute, 15 * time.Minute}, {time.Minute, time.Minute}, {10 * time.Minute, 15 * time.Minute},
			} {
				if wait := asked[i+1].Sub(asked[i]); wait < limits[0] || wait > limits[1] {
					t.Errorf("refresh %d came after %s, want %s to %s", i+1, wait, limits[0], limits[1])
				}
			}
		})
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
