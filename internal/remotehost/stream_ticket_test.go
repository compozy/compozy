package remotehost

import (
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

func TestStreamTickets(t *testing.T) {
	t.Parallel()

	t.Run("Should accept only the transcript component live stream [UT-053]", func(t *testing.T) {
		t.Parallel()
		const live = "/api/sessions/s1/components/cb_1/live"
		const path = live + "/vs_1/stream"
		for _, accepted := range []string{path, "/api/browsers/catalog-stream", "/api/cmd-palette/view-sessions/vs_1/stream", "/api/workspaces/ws/browsers/brw_a/stream", "/api/workspaces/@user/browsers/brw_a/stream"} {
			if !validBrowserStreamPath(accepted) {
				t.Errorf("rejected stream path %q", accepted)
			}
		}
		for _, rejected := range []string{
			"/api/browser/desktop-relay", "/api/browser/desktop-relay/stream", live, live + "/vs_1", live + "/vs_1/events", path + "/extra", live + "/../vs_1/stream",
		} {
			if validBrowserStreamPath(rejected) {
				t.Errorf("accepted non-stream path %q", rejected)
			}
		}
	})

	t.Run("Should require a freshly minted ticket for reconnect (UT-048)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
		tickets, err := NewStreamTicketStore(
			DefaultStreamTicketLimit,
			DefaultStreamTicketTTL,
			func() time.Time { return now },
			rand.Reader,
		)
		if err != nil {
			t.Fatal(err)
		}
		const deviceID, epoch = "dev_browser", 3
		cached, err := tickets.Mint(deviceID, epoch)
		if err != nil {
			t.Fatalf("Mint(cached) error = %v", err)
		}
		// UT-047: tickets expire after 30 seconds and can only be consumed once.
		if !cached.ExpiresAt.Equal(now.Add(30 * time.Second)) {
			t.Fatalf("ticket expiry = %s", cached.ExpiresAt)
		}
		claim, err := tickets.Consume(cached.Ticket)
		if err != nil || claim.DeviceID != deviceID || claim.Epoch != epoch {
			t.Fatalf("Consume(cached first) = (%#v, %v), want %s at epoch %d", claim, err, deviceID, epoch)
		}
		if _, err := tickets.Consume(cached.Ticket); !errors.Is(err, ErrStreamTicketInvalid) {
			t.Fatalf("Consume(cached reconnect) error = %v", err)
		}
		fresh, err := tickets.Mint(deviceID, epoch)
		if err != nil {
			t.Fatalf("Mint(fresh) error = %v", err)
		}
		if _, err := tickets.Consume(fresh.Ticket); err != nil {
			t.Fatalf("Consume(fresh) error = %v", err)
		}
	})

	t.Run("Should report ticket capacity without masking it as invalid authentication", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
		tickets, err := NewStreamTicketStore(1, DefaultStreamTicketTTL, func() time.Time { return now }, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		const deviceID, epoch = "dev_browser", 3
		if _, err := tickets.Mint(deviceID, epoch); err != nil {
			t.Fatalf("Mint(first) error = %v", err)
		}
		if _, err := tickets.Mint(deviceID, epoch); !errors.Is(err, ErrStreamTicketLimit) {
			t.Fatalf("Mint(over capacity) error = %v, want ErrStreamTicketLimit", err)
		}
	})
}
