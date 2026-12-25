package remotehost

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthFailureLimiter(t *testing.T) {
	t.Parallel()

	// Invariant: successful app authentication does not reset failures; owner: remote host limiter.
	t.Run("Should preserve failures while completing successful attempts", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
		limiter := NewAuthFailureLimiter(2, time.Minute, func() time.Time { return now })
		for range 3 {
			if !limiter.Allow("http://app.test", false) {
				t.Fatal("successful attempts exhausted the failure budget")
			}
			limiter.Complete("http://app.test")
		}
		limiter.Failure("http://app.test", false)
		if !limiter.Allow("http://app.test", false) {
			t.Fatal("second attempt was rejected before the failure limit")
		}
		limiter.Complete("http://app.test")
		limiter.Failure("http://app.test", false)
		if limiter.Allow("http://app.test", false) {
			t.Fatal("successful authentication erased a failure in the current window")
		}
		now = now.Add(time.Minute)
		if !limiter.Allow("http://app.test", false) {
			t.Fatal("expired failure window remained blocked")
		}
	})

	t.Run("Should use the system clock when no clock is supplied", func(t *testing.T) {
		t.Parallel()
		limiter := NewAuthFailureLimiter(1, time.Minute, nil)
		limiter.Failure("198.51.100.7", false)
		if limiter.Allow("198.51.100.7", false) {
			t.Fatal("Allow(remote over limit with default clock) = true")
		}
	})

	t.Run("Should rate-limit each remote source while exempting local access (UT-045)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
		limiter := NewAuthFailureLimiter(2, time.Minute, func() time.Time { return now })
		limiter.Failure("198.51.100.8", false)
		limiter.Failure("198.51.100.8", false)
		if limiter.Allow("198.51.100.8", false) {
			t.Fatal("Allow(remote over limit) = true")
		}
		if !limiter.Allow("198.51.100.9", false) || !limiter.Allow("198.51.100.8", true) {
			t.Fatal("independent remote source or local exemption was denied")
		}
		now = now.Add(2 * time.Minute)
		if !limiter.Allow("198.51.100.8", false) {
			t.Fatal("Allow(remote after window) = false")
		}
	})

	t.Run("Should bound tracked remote sources under distributed probing", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
		limiter := NewAuthFailureLimiter(2, time.Minute, func() time.Time { return now })
		for index := range maxTrackedAuthSources {
			limiter.Failure(fmt.Sprintf("source-%d", index), false)
		}
		if limiter.Allow("one-more-source", false) {
			t.Fatal("Allow(new source at tracking capacity) = true")
		}
		if len(limiter.failures) != maxTrackedAuthSources {
			t.Fatalf("tracked sources = %d, want bounded %d", len(limiter.failures), maxTrackedAuthSources)
		}
		now = now.Add(2 * time.Minute)
		if !limiter.Allow("one-more-source", false) {
			t.Fatal("Allow(new source after expiry pruning) = false")
		}
	})

	t.Run("Should reserve the per-source budget across concurrent attempts", func(t *testing.T) {
		t.Parallel()
		const maximum = 2
		limiter := NewAuthFailureLimiter(maximum, time.Minute, nil)
		start := make(chan struct{})
		var allowed atomic.Int64
		var workers sync.WaitGroup
		for range 32 {
			workers.Go(func() {
				<-start
				if limiter.Allow("198.51.100.10", false) {
					allowed.Add(1)
				}
			})
		}
		close(start)
		workers.Wait()
		if got := allowed.Load(); got != maximum {
			t.Fatalf("concurrently allowed attempts = %d, want %d", got, maximum)
		}
	})

	t.Run("Should count only failures when a source can hold parallel attempts", func(t *testing.T) {
		t.Parallel()
		const source = "http://app.test"
		limiter := NewParallelAuthFailureLimiter(2, 4, time.Minute, nil)
		for attempt := range 4 {
			if !limiter.Allow(source, false) {
				t.Fatalf("parallel attempt %d was refused without a failure", attempt+1)
			}
		}
		if limiter.Allow(source, false) {
			t.Fatal("Allow(source over the parallel limit) = true")
		}
		limiter.Complete(source)
		limiter.Failure(source, false)
		limiter.Failure(source, false)
		if limiter.Allow(source, false) {
			t.Fatal("Allow(source over the failure limit) = true")
		}
	})

	t.Run("Should apply live authentication limits without replacing the limiter", func(t *testing.T) {
		t.Parallel()
		limiter := NewAuthFailureLimiter(2, time.Minute, nil)
		if err := limiter.Reconfigure(1, 2*time.Minute); err != nil {
			t.Fatalf("Reconfigure() error = %v", err)
		}
		if !limiter.Allow("198.51.100.11", false) {
			t.Fatal("Allow(first request after reconfigure) = false")
		}
		if limiter.Allow("198.51.100.11", false) {
			t.Fatal("Allow(second request after reconfigure) = true, want live limit")
		}
	})
}

// Invariant: a caller that never signs in cannot take the places of the computers of the account.
// Owning layer: remotehost tunnel guard.
func TestTunnelGuard(t *testing.T) {
	t.Parallel()

	const source = "198.51.100.20"
	fill := func(t *testing.T, guard *tunnelGuard, from string, count int) []*tunnelLifetime {
		t.Helper()
		tunnels := make([]*tunnelLifetime, 0, count)
		for index := range count {
			tunnel := guard.admit(from)
			if tunnel == nil {
				t.Fatalf("tunnel %d of %d was refused", index+1, count)
			}
			tunnels = append(tunnels, tunnel)
		}
		return tunnels
	}

	t.Run("Should bound the waiting tunnels of one source and free a place at sign-in", func(t *testing.T) {
		t.Parallel()
		guard := newTunnelGuard(nil)
		tunnels := fill(t, guard, source, maxWaitingSourceTunnels)
		if guard.admit(source) != nil {
			t.Fatal("one source took more places than its limit")
		}
		if guard.admit("198.51.100.21") == nil {
			t.Fatal("one source blocked another source")
		}
		tunnels[0].record(nil)
		if guard.admit(source) == nil {
			t.Fatal("a signed-in tunnel kept its waiting place")
		}
		tunnels[0].leave()
		if guard.admit(source) != nil {
			t.Fatal("the end of a signed-in tunnel freed a second place")
		}
	})

	t.Run("Should bound the waiting tunnels of callers without a visible source", func(t *testing.T) {
		t.Parallel()
		guard := newTunnelGuard(nil)
		tunnels := fill(t, guard, "", maxWaitingTunnels)
		if guard.admit("") != nil {
			t.Fatal("the listener accepted more waiting tunnels than its limit")
		}
		handler := listenerHandler{
			kind: ListenerDirect, guard: guard, logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		reply := httptest.NewRecorder()
		handler.serveTunnel(reply, httptest.NewRequestWithContext(t.Context(), http.MethodGet, TunnelPath, http.NoBody))
		if reply.Code != http.StatusTooManyRequests {
			t.Fatalf("status at the limit = %d, want %d", reply.Code, http.StatusTooManyRequests)
		}
		tunnels[0].leave()
		if guard.admit("") == nil {
			t.Fatal("a closed tunnel kept its waiting place")
		}
	})

	t.Run("Should stop a source that sends invalid credentials and keep its open computers", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		guard := newTunnelGuard(func() time.Time { return now })
		tunnels := fill(t, guard, source, 2)
		signedIn, invalid := tunnels[0], tunnels[1]
		signedIn.record(nil)
		for range maxTunnelAuthFailures {
			invalid.record(ErrEntitlement)
			signedIn.record(ErrSessionInvalid)
		}
		if err := invalid.refusal(); err != nil {
			t.Fatalf("refusal after a plan limit = %v, want none", err)
		}
		for range maxTunnelAuthFailures {
			invalid.record(ErrSessionInvalid)
		}
		if err := invalid.refusal(); !errors.Is(err, ErrTunnelLimit) {
			t.Fatalf("refusal after invalid credentials = %v, want %v", err, ErrTunnelLimit)
		}
		if guard.admit(source) != nil {
			t.Fatal("the source opened another tunnel after its failures")
		}
		if err := signedIn.refusal(); err != nil {
			t.Fatalf("refusal of a signed-in tunnel = %v, want none", err)
		}
		now = now.Add(tunnelAuthFailureWindow)
		if guard.admit(source) == nil {
			t.Fatal("the source stayed blocked after the window")
		}
	})

	for _, tc := range []struct {
		name, peer, header, want string
		kind                     Listener
	}{
		{"Should count a direct caller by its address", "198.51.100.22:4100", "203.0.113.9", "198.51.100.22", ListenerDirect},
		{"Should not name a loopback caller", "127.0.0.1:4100", "", "", ListenerTunnel},
		{"Should read the caller of the hosted route", "127.0.0.1:4100", "203.0.113.9", "203.0.113.9", ListenerHosted},
		{"Should join one IPv6 network", "127.0.0.1:4100", "2001:db8:1:2:3::4", "2001:db8:1:2::/64", ListenerHosted},
		{"Should accept a hosted caller without an address", "127.0.0.1:4100", "", "", ListenerHosted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, TunnelPath, http.NoBody)
			req.RemoteAddr = tc.peer
			if tc.header != "" {
				req.Header.Set(connectingIPHeader, tc.header)
			}
			if got := tunnelSource(tc.kind, req); got != tc.want {
				t.Fatalf("source = %q, want %q", got, tc.want)
			}
		})
	}
}
