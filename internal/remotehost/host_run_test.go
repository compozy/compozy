package remotehost

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/ingress"
	"github.com/compozy/compozy/internal/remoteproto"
)

// Invariant: idle expiry ticks skip serial/ingress locking when no live remote requests exist
// and the active lease has not expired, while still expiring live requests and expired leases promptly.
// Owning layer: remotehost hostRun background ticker.
func TestHostRunTickExpiryIdleGating(t *testing.T) {
	t.Parallel()

	t.Run("Should skip Expire and syncIngress when idle with valid lease", func(t *testing.T) {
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
