package computers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/computers/sshsetup"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

const probeComputer remoteproto.ComputerID = "cmp_routetest"
const probeAccount = "acc_routetest"

func TestRouteSelection(t *testing.T) {
	t.Parallel()
	t.Run("Should retry credential renewal and keep the same tunnel", func(t *testing.T) {
		t.Parallel()
		// RC-04. The controller renews before expiry and keeps using the active route during a transient failure.
		clock := clockwork.NewFakeClockAt(time.Unix(1_795_000_000, 0))
		pin, pair := tunnelCertificates(t, clock.Now())
		host := serveProbeTunnel(t, remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}, pair, clock, false, func() bool { return true })
		rows := []store.Computer{
			{
				ID:         probeComputer,
				AccountID:  probeAccount,
				Enabled:    true,
				TLSRootSHA: pin,
				Routes: []store.ComputerRoute{
					{ID: "direct", Kind: remoteproto.RouteDirect, Address: probeURL(t, host.URL).Host},
				},
			},
		}
		cloud := &routingCloud{}
		registry := New(t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), cloud, WithClock(clock))
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		scope, err := registry.current()
		if err != nil {
			t.Fatal(err)
		}
		link, err := scope.connection(t.Context(), probeComputer)
		if err != nil {
			t.Fatal(err)
		}
		initial := link.auth.Load()
		waitForRenewalTimer := func() {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := clock.BlockUntilContext(ctx, 4); err != nil {
				t.Fatal(err)
			}
		}
		waitForRenewalTimer()
		cloud.unavailable.Store(true)
		clock.Advance(55 * time.Minute)
		testutil.Eventually(t, "controller attempts renewal", 3*time.Second, func() bool {
			return cloud.grants.Load() == 2
		})
		if current, err := scope.connection(t.Context(), probeComputer); err != nil || current != link {
			t.Fatalf("transient renewal failure removed the live tunnel: %v", err)
		}
		waitForRenewalTimer()
		cloud.unavailable.Store(false)
		clock.Advance(5 * time.Second)
		testutil.Eventually(t, "controller installs the renewed credential", 3*time.Second, func() bool {
			return link.auth.Load().expiresAt.After(initial.expiresAt)
		})
		if current, err := scope.connection(
			t.Context(),
			probeComputer,
		); err != nil || current != link ||
			cloud.grants.Load() != 3 {
			t.Fatalf("renewal changed the tunnel or requested extra grants: %v, grants=%d", err, cloud.grants.Load())
		}
	})
	t.Run("Should prefer direct before faster SSH and hosted routes", func(t *testing.T) {
		t.Parallel()
		// UT-032. Safety Invariants 2 and 15. Completion order cannot select the route.
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		descriptor := remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}
		delayed := func(delay time.Duration) func() bool {
			return func() bool { <-time.After(delay); return true }
		}
		direct := serveProbeTunnel(t, descriptor, pair, clock, false, delayed(300*time.Millisecond))
		ssh := serveProbeTunnel(t, descriptor, pair, clock, false, delayed(50*time.Millisecond))
		hosted := serveProbeTunnel(t, descriptor, pair, clock, true, delayed(20*time.Millisecond))
		sshAddress := probeURL(t, ssh.URL).Host
		cloud := &routingCloud{}
		routes := []store.ComputerRoute{
			{ID: "hosted", Kind: remoteproto.RouteCloud, Address: probeURL(t, hosted.URL).Host},
			{ID: "ssh", Kind: remoteproto.RouteSSH},
			{ID: "direct", Kind: remoteproto.RouteDirect, Address: probeURL(t, direct.URL).Host},
		}
		rows := []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin, Routes: routes,
		}}
		registry := New(t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), cloud, WithClock(clock),
			WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return sshAddress, nil }),
			func(r *Registry) { r.routeHTTP = testRouteHTTP(hosted.Client()) })
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		if cloud.grants.Load() != 1 {
			t.Fatalf("selected route requested %d grants, want 1", cloud.grants.Load())
		}
	})
	t.Run("Should switch from hosted to direct on the better route tick", func(t *testing.T) {
		t.Parallel()
		// UT-033. Safety Invariants 1 and 2.
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		descriptor := remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}
		var directUp atomic.Bool
		direct := serveProbeTunnel(t, descriptor, pair, clock, false, directUp.Load)
		arrived, release := make(chan struct{}), make(chan struct{})
		hosted := serveProbeTunnelApp(t, descriptor, pair, clock, true, func() bool { return true }, probeApp{
			api: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				close(arrived)
				select {
				case <-release:
					w.WriteHeader(http.StatusNoContent)
				case <-req.Context().Done():
				}
			}),
		})
		directURL := probeURL(t, direct.URL)
		hostedURL := probeURL(t, hosted.URL)
		rows := []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{
				{ID: "direct", Kind: remoteproto.RouteDirect, Address: directURL.Host},
				{ID: "hosted", Kind: remoteproto.RouteCloud, Address: hostedURL.Host},
			},
		}}
		testAccount := newRoutingAccount(t)
		var log bytes.Buffer
		registry := New(t.Context(), &routingStore{computers: rows}, testAccount, &routingCloud{}, WithClock(clock),
			WithLogger(slog.New(slog.NewTextHandler(&log, nil))),
			func(r *Registry) { r.routeHTTP = testRouteHTTP(hosted.Client()) })
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteCloud)
		answered := make(chan error, 1)
		go func() {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/slow", nil)
			response, err := registry.RoundTrip(t.Context(), probeComputer, request)
			if err == nil {
				err = response.Body.Close()
			}
			answered <- err
		}()
		<-arrived
		directUp.Store(true)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		if err := clock.BlockUntilContext(ctx, 3); err != nil {
			t.Fatal(err)
		}
		clock.Advance(betterRouteInterval)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		close(release)
		if err := <-answered; err != nil {
			t.Fatalf("request that was open during the route switch = %v", err)
		}
		registry.Close()
		if !bytes.Contains(log.Bytes(), []byte("from=cloud to=direct reason=better_route")) {
			t.Fatalf("route switch event missing: %s", log.Bytes())
		}
	})
	t.Run("Should hold a route back after two drops within ten minutes", func(t *testing.T) {
		t.Parallel()
		// UT-034. A held route cannot enter descriptor preflight.
		clock := clockwork.NewFakeClock()
		route := store.ComputerRoute{ID: "direct", Kind: remoteproto.RouteDirect, Address: "127.0.0.1:1"}
		h := routeHealth{}.dropped(clock.Now(), defaultRouteRecoveryDelay)
		clock.Advance(dropWindow - time.Second)
		h = h.dropped(clock.Now(), defaultRouteRecoveryDelay)
		clock.Advance(holdBack - time.Second)
		s := supervisor{scope: &registryScope{registry: &Registry{clock: clock}}, ctx: t.Context(),
			health: map[string]routeHealth{route.ID: h}}
		probes := s.probe([]store.ComputerRoute{route}, false)
		if !h.heldUntil.Equal(clock.Now().Add(time.Second)) || probes[0].problem.err != nil {
			t.Fatalf("hold-back did not skip preflight: %v", probes)
		}
	})
	for _, test := range []struct {
		name          string
		hosted        bool
		hostedReady   bool
		recoveryDelay time.Duration
		want          remoteproto.RouteKind
	}{
		{"Should recover the only SSH route after two drops", false, false, 0, remoteproto.RouteSSH},
		{"Should recover SSH when the hosted route is unavailable", true, false, 3 * time.Second, remoteproto.RouteSSH},
		{"Should fail over to the hosted route after two SSH drops", true, true, 0, remoteproto.RouteCloud},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			clock := clockwork.NewFakeClock()
			pin, pair := tunnelCertificates(t, clock.Now())
			descriptor := remoteproto.Descriptor{
				ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
			}
			ssh := serveProbeTunnel(t, descriptor, pair, clock, false, func() bool { return true })
			address := probeURL(t, ssh.URL).Host
			routes := []store.ComputerRoute{{ID: "ssh", Kind: remoteproto.RouteSSH}}
			var hostedClient *http.Client
			if test.hosted {
				hosted := serveProbeTunnel(t, descriptor, pair, clock, true, func() bool { return test.hostedReady })
				hostedClient = hosted.Client()
				routes = append(routes, store.ComputerRoute{
					ID: "cloud", Kind: remoteproto.RouteCloud, Address: probeURL(t, hosted.URL).Host,
				})
			}
			rows := []store.Computer{{
				ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin, Routes: routes,
			}}
			var log bytes.Buffer
			cloud := &routingCloud{}
			registry := New(t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), cloud,
				WithClock(clock), WithLogger(slog.New(slog.NewTextHandler(&log, nil))),
				WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return address, nil }),
				WithRouteHTTP(testRouteHTTP(hostedClient)), withRouteRecoveryDelay(test.recoveryDelay),
			)
			t.Cleanup(registry.Close)
			waitUnitRoute(t, registry, remoteproto.RouteSSH)
			scope, err := registry.current()
			if err != nil {
				t.Fatal(err)
			}
			link, err := scope.connection(t.Context(), probeComputer)
			if err != nil {
				t.Fatal(err)
			}
			for drop, want := range []remoteproto.RouteKind{remoteproto.RouteSSH, test.want} {
				previous := link
				previous.Close()
				if drop == 1 && want == remoteproto.RouteSSH {
					testutil.Eventually(t, "computer offline after the second drop", 5*time.Second, func() bool {
						view, err := registry.Get(t.Context(), probeComputer)
						return err == nil && view.Status == Offline
					})
					ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
					// Wait for the supervisor retry timer and the registry refresh ticker.
					err := clock.BlockUntilContext(ctx, 2)
					cancel()
					if err != nil {
						t.Fatal(err)
					}
					if grants := cloud.grants.Load(); grants != 2 {
						t.Fatalf("grants before the retry delay = %d, want 2", grants)
					}
					clock.Advance(cmp.Or(test.recoveryDelay, 5*time.Second))
				}
				testutil.Eventually(t, "fresh connection over "+string(want), 5*time.Second, func() bool {
					current, err := scope.connection(t.Context(), probeComputer)
					if err != nil || current == previous || current.route.Kind != want {
						return false
					}
					link = current
					return true
				})
			}
			registry.Close()
			if bytes.Count(log.Bytes(), []byte("route_kind=ssh cause=mux_closed")) != 2 ||
				bytes.Contains(log.Bytes(), []byte(address)) {
				t.Fatalf("want two route drop causes without the address, got %s", log.Bytes())
			}
		})
	}
	t.Run("Should refuse a descriptor for a different computer before a grant", func(t *testing.T) {
		t.Parallel()
		// UT-035. Safety Invariant 2.
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		server := serveProbeTunnel(t, remoteproto.Descriptor{
			ComputerID: "cmp_other", TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}, pair, clock, false, func() bool { return true })
		route := store.ComputerRoute{ID: "wrong", Kind: remoteproto.RouteDirect, Address: probeURL(t, server.URL).Host}
		cloud := &routingCloud{}
		s := supervisor{
			scope:    &registryScope{registry: &Registry{clock: clock, cloud: cloud, routeHTTP: routeClient}},
			ctx:      t.Context(),
			computer: store.Computer{ID: probeComputer, TLSRootSHA: pin},
			errors:   make(map[string]string),
		}
		link, problem := s.connect(s.probe([]store.ComputerRoute{route}, false))
		if link != nil || !errors.Is(problem.err, ErrIdentityMismatch) || cloud.grants.Load() != 0 {
			t.Fatalf("wrong descriptor admitted: error = %v, grants = %d", problem.err, cloud.grants.Load())
		}
	})
	t.Run("Should report a connected SSH host with lingering off (UT-047)", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		host := serveProbeTunnel(t, remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}, pair, clock, false, func() bool { return true })
		route := store.ComputerRoute{ID: "ssh", Kind: remoteproto.RouteSSH, SSH: &store.ComputerSSHTarget{
			Alias: "devbox", User: "pedro", ServiceWarning: "linger_off",
		}}
		rows := []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{route},
		}}
		address := probeURL(t, host.URL).Host
		registry := New(
			t.Context(),
			&routingStore{computers: rows},
			newRoutingAccount(t),
			&routingCloud{},
			WithClock(clock),
			WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return address, nil }),
		)
		t.Cleanup(registry.Close)
		testutil.Eventually(t, "SSH connected with a lingering diagnosis", 5*time.Second, func() bool {
			view, err := registry.Get(t.Context(), probeComputer)
			return err == nil && view.RouteInUse != nil && view.Status == NeedsAttention && view.Diagnosis != nil &&
				view.Diagnosis.Code == "linger_off" && strings.Contains(view.Diagnosis.Message, "sudo loginctl enable-linger pedro")
		})
	})
	t.Run("Should show an offline password computer and end the wait of its setup", func(t *testing.T) {
		t.Parallel()
		pin, _ := tunnelCertificates(t, time.Now())
		rows := []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{{ID: "ssh", Kind: remoteproto.RouteSSH, SSH: &store.ComputerSSHTarget{
				Alias: "devbox", User: "pedro",
			}}},
		}}
		refused := &sshsetup.Failure{
			HTTPStatus: http.StatusServiceUnavailable, Code: sshsetup.CodeAuthFailed, Message: "add a key",
		}
		registry := New(
			t.Context(),
			&routingStore{computers: rows},
			newRoutingAccount(t),
			&routingCloud{},
			WithClock(clockwork.NewFakeClock()),
			WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return "", refused }),
		)
		t.Cleanup(registry.Close)
		ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
		defer cancel()
		err := registry.WaitForSSHComputer(ctx, probeAccount, probeComputer)
		failure, ok := errors.AsType[*sshsetup.Failure](err)
		if !ok || failure.Code != refused.Code || failure.Message != refused.Message {
			t.Fatalf("wait for the SSH route = %v, want %v", err, refused)
		}
		view, err := registry.Get(t.Context(), probeComputer)
		if err != nil || view.Status != Offline || view.Diagnosis == nil || view.Diagnosis.Code != refused.Code {
			t.Fatalf("computer = %#v, %v, want an offline computer that names the SSH authentication", view, err)
		}
	})
}

func TestLinkHealth(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		second bool
		limit  int32
	}{
		{"Should keep the only route and its streams until three checks in a row fail", false, 3},
		{"Should leave a silent route after two checks when the computer has another route", true, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			clock := clockwork.NewFakeClock()
			pin, pair := tunnelCertificates(t, clock.Now())
			descriptor := remoteproto.Descriptor{
				ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
			}
			var checks, silent atomic.Int32
			release := make(chan struct{})
			direct := serveProbeTunnelApp(t, descriptor, pair, clock, false, func() bool { return true }, probeApp{
				api: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					select {
					case <-release:
						w.WriteHeader(http.StatusNoContent)
					case <-req.Context().Done():
					}
				}),
				health: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					defer checks.Add(1)
					if silent.Add(-1) >= 0 {
						dropProbeStream(t, w)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				}),
			})
			routes := []store.ComputerRoute{
				{ID: "direct", Kind: remoteproto.RouteDirect, Address: probeURL(t, direct.URL).Host},
			}
			if test.second {
				routes = append(routes, store.ComputerRoute{ID: "ssh", Kind: remoteproto.RouteSSH})
			}
			rows := []store.Computer{{
				ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin, Routes: routes,
			}}
			var log bytes.Buffer
			registry := New(t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), &routingCloud{},
				WithClock(clock), WithLogger(slog.New(slog.NewTextHandler(&log, nil))),
				WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return "", ErrOffline }))
			t.Cleanup(registry.Close)
			waitUnitRoute(t, registry, remoteproto.RouteDirect)
			scope, err := registry.current()
			if err != nil {
				t.Fatal(err)
			}
			link, err := scope.connection(t.Context(), probeComputer)
			if err != nil {
				t.Fatal(err)
			}
			answered := make(chan error, 1)
			go func() {
				request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/slow", nil)
				response, err := registry.RoundTrip(t.Context(), probeComputer, request)
				if err == nil {
					err = response.Body.Close()
				}
				answered <- err
			}()
			check := func(count int32) {
				t.Helper()
				for range count {
					ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
					err := clock.BlockUntilContext(ctx, 4)
					cancel()
					if err != nil {
						t.Fatal(err)
					}
					before := checks.Load()
					clock.Advance(healthInterval)
					testutil.Eventually(t, "one health check", 5*time.Second, func() bool {
						return checks.Load() > before
					})
				}
			}
			silent.Store(test.limit - 1)
			check(test.limit)
			close(release)
			if err := <-answered; err != nil || link.IsClosed() {
				t.Fatalf("request on the busy link = %v, link closed = %t", err, link.IsClosed())
			}
			silent.Store(test.limit)
			check(test.limit)
			testutil.Eventually(t, "a new link after the route drop", 5*time.Second, func() bool {
				current, err := scope.connection(t.Context(), probeComputer)
				return err == nil && current != link
			})
			registry.Close()
			want := fmt.Sprintf("cause=health_check_transport_failed misses=%d ", test.limit)
			if bytes.Count(log.Bytes(), []byte("computers.route_drop")) != 1 ||
				!bytes.Contains(log.Bytes(), []byte(want)) {
				t.Fatalf("want one route drop with %q, got %s", want, log.Bytes())
			}
		})
	}
}

func TestReconnectPace(t *testing.T) {
	t.Parallel()
	t.Run("Should slow down the probes of an offline computer after thirty seconds", func(t *testing.T) {
		t.Parallel()
		offline := newOfflineProbe(t)
		for range 600 {
			offline.advance(t, time.Second)
		}
		offline.advance(t, 0)
		attempts := offline.probes()
		short := slices.IndexFunc(attempts, func(at time.Duration) bool { return at >= reconnectBurst })
		last := attempts[len(attempts)-1] - attempts[len(attempts)-2]
		if short != 30 || last < reconnectMaxDelay/2 || last > reconnectMaxDelay+time.Second {
			t.Fatalf("attempts in the first 30 s = %d, last delay = %s", short, last)
		}
	})
	for _, test := range []struct {
		name string
		wake func(*testing.T, *offlineProbe)
	}{
		{"Should probe an offline computer at once for a bridge request", func(t *testing.T, offline *offlineProbe) {
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/sessions", nil)
			response, err := offline.registry.RoundTrip(t.Context(), probeComputer, request)
			if response != nil {
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
			}
			if !errors.Is(err, ErrOffline) {
				t.Fatalf("RoundTrip() error = %v, want %v", err, ErrOffline)
			}
		}},
		{"Should probe a computer at once when the account shows it online", func(t *testing.T, offline *offlineProbe) {
			scope, err := offline.registry.current()
			if err != nil {
				t.Fatal(err)
			}
			offline.cloud.answer(remoteproto.AccountComputer{
				ID: probeComputer, AccountID: probeAccount, Online: true, Endpoints: []string{offline.address},
			})
			scope.refreshRoutes()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			offline := newOfflineProbe(t)
			for range 10 {
				offline.advance(t, reconnectMaxDelay)
			}
			// The next regular probe is now at least 30 seconds away.
			offline.advance(t, 2*time.Second)
			before := len(offline.probes())
			test.wake(t, offline)
			testutil.Eventually(t, "an early probe", 5*time.Second, func() bool {
				return len(offline.probes()) == before+1
			})
		})
	}
	t.Run("Should leave a rate-limited route alone for the time that it asked for", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		var hits atomic.Int32
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		t.Cleanup(relay.Close)
		route := store.ComputerRoute{ID: "relay", Kind: remoteproto.RouteDirect, Address: probeURL(t, relay.URL).Host}
		s := supervisor{
			scope:    &registryScope{registry: &Registry{clock: clock, routeHTTP: routeClient}},
			ctx:      t.Context(),
			computer: store.Computer{ID: probeComputer},
			health:   make(map[string]routeHealth),
			errors:   make(map[string]string),
		}
		for _, step := range []struct {
			after time.Duration
			want  int32
		}{{0, 1}, {119 * time.Second, 1}, {time.Second, 2}} {
			clock.Advance(step.after)
			link, problem := s.connect(s.probe([]store.ComputerRoute{route}, false))
			if link != nil || !errors.Is(problem.err, ErrOffline) || hits.Load() != step.want {
				t.Fatalf("probe after %s = %v, requests = %d, want %d", step.after, problem.err, hits.Load(), step.want)
			}
		}
	})
}

func TestRouteRefresh(t *testing.T) {
	t.Parallel()
	t.Run("Should close the active link only when the account removes its route", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		host := serveProbeTunnel(t, remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}, pair, clock, false, func() bool { return true })
		active, other := probeURL(t, host.URL).Host, "127.0.0.1:1"
		storage := &directoryStore{computers: []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{{ID: "direct", Kind: remoteproto.RouteDirect, Address: active}},
		}}}
		cloud := &directoryCloud{}
		registry := New(t.Context(), storage, newRoutingAccount(t), cloud, WithClock(clock))
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		scope, err := registry.current()
		if err != nil {
			t.Fatal(err)
		}
		link, err := scope.connection(t.Context(), probeComputer)
		if err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct {
			endpoints []string
			writes    int32
			closed    bool
		}{
			{endpoints: []string{active, other}, writes: 1},
			{endpoints: []string{active, other}, writes: 1},
			{endpoints: []string{other}, writes: 2, closed: true},
		} {
			cloud.answer(remoteproto.AccountComputer{
				ID: probeComputer, AccountID: probeAccount, Online: true, Endpoints: step.endpoints,
			})
			scope.refreshRoutes()
			view, err := registry.Get(t.Context(), probeComputer)
			if err != nil {
				t.Fatal(err)
			}
			if len(view.Routes) != len(step.endpoints) || storage.learned.Load() != step.writes ||
				link.IsClosed() != step.closed {
				t.Fatalf("after %v: %d routes, %d route writes, active link closed = %t",
					step.endpoints, len(view.Routes), storage.learned.Load(), link.IsClosed())
			}
		}
	})
	t.Run("Should keep the active link when the account removes a better route during its dial", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		descriptor := remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}
		var checks, before, probes atomic.Int32
		active := serveProbeTunnelApp(t, descriptor, pair, clock, false, func() bool { return true }, probeApp{
			health: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				checks.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}),
		})
		cloud := &directoryCloud{}
		var current atomic.Pointer[registryScope]
		removed := make(chan struct{})
		better := serveProbeTunnel(t, descriptor, pair, clock, false, func() bool {
			switch probes.Add(1) {
			case 1:
				return false
			case 2:
				// The supervisor waits for this answer, so no health check runs now.
				cloud.answer(remoteproto.AccountComputer{
					ID: probeComputer, AccountID: probeAccount, Online: true,
					Endpoints: []string{active.Listener.Addr().String()},
				})
				current.Load().refreshRoutes()
				before.Store(checks.Load())
				close(removed)
			}
			return true
		})
		storage := &directoryStore{computers: []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{
				{ID: "better", Kind: remoteproto.RouteDirect, Address: better.Listener.Addr().String()},
				{ID: "active", Kind: remoteproto.RouteDirect, Address: active.Listener.Addr().String(), Position: 1},
			},
		}}}
		registry := New(t.Context(), storage, newRoutingAccount(t), cloud, WithClock(clock))
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		scope, err := registry.current()
		if err != nil {
			t.Fatal(err)
		}
		current.Store(scope)
		link, err := scope.connection(t.Context(), probeComputer)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
		defer cancel()
		if err := clock.BlockUntilContext(ctx, 4); err != nil {
			t.Fatal(err)
		}
		clock.Advance(betterRouteInterval)
		select {
		case <-removed:
		case <-ctx.Done():
			t.Fatal("the supervisor did not try the better route")
		}
		clock.Advance(healthInterval)
		testutil.Eventually(t, "a health check after the dial", 5*time.Second, func() bool {
			return link.IsClosed() || checks.Load() > before.Load()
		})
		if now, err := scope.connection(t.Context(), probeComputer); err != nil || now != link || link.IsClosed() {
			t.Fatalf("active link closed = %t, connection error = %v, want the same link", link.IsClosed(), err)
		}
	})
}

// offlineProbe is a registry whose only computer refuses every descriptor probe.
type offlineProbe struct {
	registry *Registry
	clock    *clockwork.FakeClock
	cloud    *directoryCloud
	address  string

	mu       sync.Mutex
	attempts []time.Duration
}

func newOfflineProbe(t *testing.T) *offlineProbe {
	t.Helper()
	offline := &offlineProbe{clock: clockwork.NewFakeClock(), cloud: &directoryCloud{}}
	started := offline.clock.Now()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		offline.mu.Lock()
		offline.attempts = append(offline.attempts, offline.clock.Since(started))
		offline.mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(host.Close)
	offline.address = probeURL(t, host.URL).Host
	rows := []store.Computer{{
		ID: probeComputer, AccountID: probeAccount, Enabled: true,
		Routes: []store.ComputerRoute{{ID: "direct", Kind: remoteproto.RouteDirect, Address: offline.address}},
	}}
	offline.registry = New(t.Context(), &directoryStore{computers: rows},
		newRoutingAccount(t), offline.cloud, WithClock(offline.clock))
	t.Cleanup(offline.registry.Close)
	return offline
}

// advance moves the clock when the supervisor retry timer and the registry refresh ticker wait.
func (o *offlineProbe) advance(t *testing.T, delay time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 5*time.Second))
	defer cancel()
	if err := o.clock.BlockUntilContext(ctx, 2); err != nil {
		t.Fatal(err)
	}
	o.clock.Advance(delay)
}

func (o *offlineProbe) probes() []time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.attempts)
}

// directoryCloud answers the account list that a test sets.
type directoryCloud struct {
	routingCloud
	mu   sync.Mutex
	rows []remoteproto.AccountComputer
}

func (c *directoryCloud) answer(rows ...remoteproto.AccountComputer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = rows
}

func (c *directoryCloud) Computers(
	context.Context, cloudclient.Credentials,
) ([]remoteproto.AccountComputer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rows, nil
}

// directoryStore learns routes as the SQLite registry does: a known address keeps its ID.
type directoryStore struct {
	routingStore
	learned atomic.Int32
}

func (s *directoryStore) LearnComputerRoutes(
	_ context.Context, _ string, _ remoteproto.ComputerID, routes []store.ComputerRoute,
) ([]store.ComputerRoute, error) {
	s.learned.Add(1)
	result := slices.Clone(routes)
	for i := range result {
		for _, known := range s.computers[0].Routes {
			if known.Kind == result[i].Kind && known.Address == result[i].Address {
				result[i].ID = known.ID
			}
		}
	}
	return result, nil
}

func testRouteHTTP(hosted *http.Client) func(remoteproto.RouteKind) *http.Client {
	return func(kind remoteproto.RouteKind) *http.Client {
		if kind == remoteproto.RouteCloud {
			return hosted
		}
		return routeClient(kind)
	}
}

func TestComputerDiagnosis(t *testing.T) {
	t.Parallel()
	// UT-036. Safety Invariant 4.
	for _, test := range []struct {
		name string
		err  error
		want Status
	}{
		{"Should diagnose an expired entitlement as needing attention", &Failure{Code: CodeLeaseExpired}, NeedsAttention},
		{"Should show needs Pro when the entitlement explicitly requires a plan", ErrPlanRequired, NeedsPro},
		{"Should show incompatible when protocol ranges do not overlap (UT-051)", ErrIncompatible, Incompatible},
		{"Should show disabled when local use is switched off", ErrDisabled, Disabled},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			status, diagnostic := diagnose(activeFailure(test.err), time.Unix(1, 0))
			if status != test.want || diagnostic.Code != test.err.Error() {
				t.Fatalf("status and diagnosis = %s %v, want %s %s", status, diagnostic, test.want, test.err)
			}
		})
	}
	t.Run("Should find the shared wire version for overlapping peers (UT-051)", func(t *testing.T) {
		t.Parallel()
		controller := remoteproto.ProtocolRange{Min: 1, Max: 1}
		host := remoteproto.ProtocolRange{Min: 2, Max: 2}
		if _, ok := controller.Overlap(host); ok {
			t.Fatal("disjoint ranges admitted a shared protocol")
		}
		controller.Max, host.Max = 2, 3
		if shared, ok := controller.Overlap(host); !ok || shared != (remoteproto.ProtocolRange{Min: 2, Max: 2}) {
			t.Fatalf("negotiated range = %+v, compatible = %t", shared, ok)
		}
	})
}

func TestUpdateComputer(t *testing.T) {
	t.Parallel()
	t.Run("Should restart an enabled offline computer and keep the connected supervisor", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		descriptor := remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}
		host := serveProbeTunnel(t, descriptor, pair, clock, false, func() bool { return true })
		rows := []store.Computer{{
			ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
			Routes: []store.ComputerRoute{
				{ID: "direct", Kind: remoteproto.RouteDirect, Address: probeURL(t, host.URL).Host},
			},
		}}
		registry := New(t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), &routingCloud{},
			WithClock(clock))
		t.Cleanup(registry.Close)
		waitUnitRoute(t, registry, remoteproto.RouteDirect)

		scope, err := registry.current()
		if err != nil {
			t.Fatal(err)
		}
		scope.mu.Lock()
		entry := scope.entries[probeComputer]
		original := entry.run
		entry.view.Status = Offline
		scope.mu.Unlock()

		if _, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Enabled: new(true)}); err != nil {
			t.Fatal(err)
		}
		waitUnitRoute(t, registry, remoteproto.RouteDirect)
		scope.mu.Lock()
		restarted := entry.run
		scope.mu.Unlock()
		if restarted == nil || restarted == original || !errors.Is(original.ctx.Err(), context.Canceled) {
			t.Fatal("enabling the offline computer did not replace its supervisor")
		}
		if _, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Enabled: new(true)}); err != nil {
			t.Fatal(err)
		}
		scope.mu.Lock()
		current := entry.run
		scope.mu.Unlock()
		if current != restarted {
			t.Fatal("enabling the connected computer replaced its supervisor")
		}
	})
}

func TestRemoveSSHComputer(t *testing.T) {
	t.Parallel()
	t.Run("Should remove the computer when SSH uninstall fails (UT-050)", func(t *testing.T) {
		t.Parallel()
		route := store.ComputerRoute{ID: "ssh", Kind: remoteproto.RouteSSH, Address: "pedro@devbox:22"}
		rows := []store.Computer{{ID: probeComputer, AccountID: probeAccount, Routes: []store.ComputerRoute{route}}}
		storage := new(removalStore)
		storage.computers = rows
		var tried string
		registry := New(t.Context(), storage, newRoutingAccount(t), &routingCloud{},
			WithSSHUninstall(func(_ context.Context, route store.ComputerRoute) error {
				tried = route.Address
				return errors.New("host unreachable")
			}))
		t.Cleanup(registry.Close)
		uninstall, err := registry.Remove(t.Context(), probeComputer, RemoveOptions{Uninstall: true})
		if err != nil || uninstall != UninstallFailed || tried != route.Address || !storage.removed {
			t.Fatalf(
				"remove = %v, uninstall = %q, attempted = %q, removed = %t",
				err,
				uninstall,
				tried,
				storage.removed,
			)
		}
		if _, err := registry.Get(t.Context(), probeComputer); !errors.Is(err, ErrNotFound) {
			t.Fatalf("removed computer lookup = %v", err)
		}
	})
}

func TestRenameComputer(t *testing.T) {
	t.Parallel()
	newRenameRegistry := func(t *testing.T, cloud *renameCloud) (*Registry, *renameStore) {
		t.Helper()
		storage := new(renameStore)
		storage.computers = []store.Computer{{ID: probeComputer, AccountID: probeAccount, Name: "Old name"}}
		registry := New(t.Context(), storage, newRoutingAccount(t), cloud)
		t.Cleanup(registry.Close)
		return registry, storage
	}
	t.Run("Should rename at Cloud before storing the Cloud name and emitting a change", func(t *testing.T) {
		t.Parallel()
		cloud := &renameCloud{returned: "Studio Cloud"}
		registry, storage := newRenameRegistry(t, cloud)
		subscription, err := registry.Subscribe(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(subscription.Close)
		view, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Name: new("  Studio  ")})
		if err != nil {
			t.Fatal(err)
		}
		if cloud.requested != "Studio" || view.Name != "Studio Cloud" ||
			storage.patch.Name == nil || *storage.patch.Name != "Studio Cloud" {
			t.Fatalf("cloud request = %q, view = %q, stored = %v", cloud.requested, view.Name, storage.patch.Name)
		}
		timeout := time.After(3 * time.Second)
		for {
			select {
			case event := <-subscription.Events:
				if event.Event == "computer.changed" && event.Data.Computer != nil &&
					event.Data.Computer.Name == "Studio Cloud" {
					return
				}
			case <-timeout:
				t.Fatal("no computer.changed event carried the Cloud name")
			}
		}
	})
	t.Run("Should leave the local computer unchanged when Cloud rejects the rename", func(t *testing.T) {
		t.Parallel()
		cloud := &renameCloud{
			err: &cloudclient.Failure{Status: http.StatusServiceUnavailable, Code: "cloud_unavailable"},
		}
		registry, storage := newRenameRegistry(t, cloud)
		_, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Name: new("Studio")})
		if !errors.Is(err, ErrRenameUnavailable) {
			t.Fatalf("rename error = %v, want %v", err, ErrRenameUnavailable)
		}
		view, err := registry.Get(t.Context(), probeComputer)
		if err != nil || view.Name != "Old name" || storage.updates != 0 {
			t.Fatalf("view = %q, error = %v, store updates = %d", view.Name, err, storage.updates)
		}
	})
	t.Run("Should return a waiting rename when its context ends while another rename holds Cloud", func(t *testing.T) {
		t.Parallel()
		cloud := &renameCloud{returned: "Studio", entered: make(chan struct{}), release: make(chan struct{})}
		registry, _ := newRenameRegistry(t, cloud)
		first := make(chan error, 1)
		done := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(cloud.release) }) }
		t.Cleanup(func() {
			release()
			<-done
		})
		go func() {
			defer close(done)
			_, err := registry.Update(context.WithoutCancel(t.Context()), probeComputer,
				store.ComputerPatch{Name: new("Studio")})
			first <- err
		}()
		<-cloud.entered
		waiting, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := registry.Update(waiting, probeComputer, store.ComputerPatch{Name: new("Other")}); !errors.Is(
			err,
			context.Canceled,
		) {
			t.Fatalf("waiting rename error = %v, want %v", err, context.Canceled)
		}
		release()
		if err := <-first; err != nil {
			t.Fatalf("first rename error = %v", err)
		}
	})
	t.Run(
		"Should reject reserved, oversized, and control-character names before calling Cloud [UT-049]",
		func(t *testing.T) {
			t.Parallel()
			cloud := &renameCloud{}
			registry, _ := newRenameRegistry(t, cloud)
			for _, name := range []string{"local", " auto ", " ", strings.Repeat("a", 129), "bad\nname"} {
				_, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Name: new(name)})
				if failure, ok := errors.AsType[*Failure](err); !ok || failure.Code != "invalid_computer_request" {
					t.Fatalf("rename %q error = %v", name, err)
				}
			}
			if cloud.requested != "" {
				t.Fatalf("cloud received %q for an invalid name", cloud.requested)
			}
		},
	)
}

type renameStore struct {
	routingStore
	patch   store.ComputerPatch
	updates int
}

func (s *renameStore) UpdateComputer(
	_ context.Context,
	_ string,
	_ remoteproto.ComputerID,
	patch store.ComputerPatch,
) error {
	s.patch = patch
	s.updates++
	return nil
}

type renameCloud struct {
	routingCloud
	returned  string
	requested string
	err       error
	// entered and release, when set, hold the Cloud call open until the test releases it.
	entered chan struct{}
	release chan struct{}
}

func (c *renameCloud) RenameComputer(
	_ context.Context, _ cloudclient.Credentials, id remoteproto.ComputerID, name string,
) (remoteproto.AccountComputer, error) {
	if c.entered != nil {
		close(c.entered)
		<-c.release
	}
	c.requested = name
	if c.err != nil {
		return remoteproto.AccountComputer{}, c.err
	}
	return remoteproto.AccountComputer{ID: id, Name: c.returned}, nil
}

type removalStore struct {
	routingStore
	removed bool
}

func (s *removalStore) RemoveComputer(_ context.Context, owner string, id remoteproto.ComputerID) error {
	s.removed = owner == probeAccount && id == probeComputer
	return nil
}

func waitUnitRoute(t *testing.T, registry *Registry, kind remoteproto.RouteKind) {
	t.Helper()
	testutil.Eventually(t, "controller route "+string(kind), 5*time.Second, func() bool {
		view, err := registry.Get(t.Context(), probeComputer)
		return err == nil && view.Status == Connected && view.RouteInUse != nil && view.RouteInUse.Kind == kind
	})
}

type routingStore struct {
	store.ComputerStore
	computers []store.Computer
}

func (s *routingStore) ControllerComputers(context.Context, string) ([]store.Computer, error) {
	return s.computers, nil
}
func (*routingStore) UpdateComputer(context.Context, string, remoteproto.ComputerID, store.ComputerPatch) error {
	return nil
}

func (*routingStore) RecordComputerConnection(context.Context, string, remoteproto.Descriptor, time.Time) error {
	return nil
}

type routingCloud struct {
	Cloud
	grants      atomic.Int32
	unavailable atomic.Bool
}

func (*routingCloud) Computers(context.Context, cloudclient.Credentials) ([]remoteproto.AccountComputer, error) {
	return nil, nil
}

func (c *routingCloud) ComputerGrant(
	context.Context, cloudclient.Credentials, remoteproto.ComputerID, remoteproto.RouteKind,
) (string, error) {
	c.grants.Add(1)
	if c.unavailable.Load() {
		return "", &cloudclient.Failure{Status: http.StatusServiceUnavailable, Code: "cloud_unavailable"}
	}
	return "fixture-grant", nil
}

type routingAccount struct {
	lifetime context.Context
	key      *ecdsa.PrivateKey
}

func newRoutingAccount(t *testing.T) routingAccount {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return routingAccount{lifetime: t.Context(), key: key}
}

func (a routingAccount) IdentityLifetime() (context.Context, account.Installation) {
	return a.lifetime, account.Installation{State: account.SignedIn, AccountID: probeAccount}
}

func (a routingAccount) UseDevice(ctx context.Context, run func(context.Context, cloudclient.Credentials) error) error {
	return run(ctx, cloudclient.Credentials{Key: a.key})
}

func probeURL(t *testing.T, value string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

type registrationStore struct{ routingStore }

func (*registrationStore) AddComputer(context.Context, store.Computer) error { return nil }
func (*registrationStore) AddComputerRoute(context.Context, string, remoteproto.ComputerID, store.ComputerRoute) error {
	return nil
}

func TestNewComputerPreference(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		ssh  bool
	}{
		{"Should add an account computer at Manual only (UT-013)", false},
		{"Should add an SSH computer at Manual only (UT-013)", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cloud := &directoryCloud{}
			cloud.answer(remoteproto.AccountComputer{ID: probeComputer, AccountID: probeAccount, Name: "worker"})
			registry := New(
				t.Context(),
				&registrationStore{},
				newRoutingAccount(t),
				cloud,
				WithSSHForward(func(context.Context, store.ComputerRoute) (string, error) { return "", ErrOffline }),
			)
			t.Cleanup(registry.Close)
			route := store.ComputerRoute{
				Kind:    remoteproto.RouteSSH,
				Address: "worker:22",
				SSH:     &store.ComputerSSHTarget{Port: 22, User: "operator"},
			}
			if tt.ssh {
				if err := registry.RegisterSSHComputer(
					t.Context(),
					probeAccount,
					"worker",
					probeComputer,
					route,
				); err != nil {
					t.Fatal(err)
				}
			} else if _, err := registry.AddFromAccount(t.Context(), probeComputer); err != nil {
				t.Fatal(err)
			}
			view, err := registry.Get(t.Context(), probeComputer)
			if err != nil || view.Weight != 0 || registry.LocalSettings().LocalLoadBalancingWeight != 50 {
				t.Fatal(view, err)
			}
			if _, err := registry.Update(t.Context(), probeComputer, store.ComputerPatch{Weight: new(25)}); err != nil {
				t.Fatal(err)
			}
			if err := registry.RegisterSSHComputer(t.Context(), probeAccount, "", probeComputer, route); err != nil {
				t.Fatal(err)
			}
			if view, err = registry.Get(t.Context(), probeComputer); err != nil || view.Weight != 25 {
				t.Fatal(view, err)
			}
		})
	}
}
