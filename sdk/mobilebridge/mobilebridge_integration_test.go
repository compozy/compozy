//go:build integration

package mobilebridge

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/testutil/tunnelfixture"
)

func TestBridgeTransportIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should block a route whose served root is not the pinned root", func(t *testing.T) {
		t.Parallel()
		// IT-020. US-009.EC-3, Safety Invariant 5.
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{ServeOtherRoot: true})
		grants := &fixtureGrants{fixture: fixture}
		client := NewClient(newFakeSigner(t), grants)
		t.Cleanup(client.Forget)
		err := client.Connect(string(fixture.ComputerID), fixture.URL, fixture.Pin)
		if errorCode(err) != "tls_pin_mismatch" {
			t.Fatalf("Connect() error = %v, want tls_pin_mismatch", err)
		}
		if got := fixture.CountEvents(tunnelfixture.EventInner); got != 0 {
			t.Fatalf("inner requests = %d, want 0: %+v", got, fixture.Events())
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 1 {
			t.Fatalf("WebSocket upgrades = %d, want 1", got)
		}
		if got := grants.calls.Load(); got != 0 {
			t.Fatalf("grant calls = %d, want 0 before a pinned tunnel exists", got)
		}
	})

	t.Run("Should resume a stream after the tunnel drops with no gap and no duplicate", func(t *testing.T) {
		t.Parallel()
		// IT-021. US-013.AC-2.
		const total = 20
		client, fixture, _ := connectFixture(t, tunnelfixture.Options{})
		sink := newRecordingSink()
		path := tunnelfixture.StreamPath + "?count=" + strconv.Itoa(total) + "&interval_ms=20"
		stream, err := client.Stream(string(fixture.ComputerID), path, "", sink)
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		t.Cleanup(stream.Close)
		first := sink.await(t, 5, 10*time.Second)
		fixture.DropTunnels()
		rest := sink.await(t, total-len(first), 20*time.Second)
		want := make([]string, 0, total)
		for seq := 1; seq <= total; seq++ {
			want = append(want, strconv.Itoa(seq))
		}
		if got := slices.Concat(first, rest); !slices.Equal(got, want) {
			t.Fatalf("collected = %v, want %v", got, want)
		}
		resumed := false
		for _, event := range fixture.Events() {
			if event.Kind == tunnelfixture.EventInner && event.Path == tunnelfixture.StreamPath &&
				event.LastEventID != "" {
				resumed = true
			}
		}
		if !resumed {
			t.Fatal("the stream reconnected without a Last-Event-ID header")
		}
	})
}
