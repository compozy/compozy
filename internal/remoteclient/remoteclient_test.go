package remoteclient_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/tunnelfixture"
)

func TestDialer(t *testing.T) {
	t.Parallel()

	t.Run("Should fail on a different served root before any inner request", func(t *testing.T) {
		t.Parallel()
		// UT-030. Safety Invariant 5: no inner HTTP byte before the pin check passes.
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{ServeOtherRoot: true})
		tunnel, err := remoteclient.Dialer{}.Dial(t.Context(), remoteclient.Target{
			ComputerID: fixture.ComputerID, Origin: fixture.URL, RootPin: fixture.Pin,
		})
		if tunnel != nil || !errors.Is(err, remoteclient.ErrPinMismatch) {
			t.Fatalf("Dial() = (%v, %v), want %v", tunnel, err, remoteclient.ErrPinMismatch)
		}
		if got := fixture.CountEvents(tunnelfixture.EventDescriptor); got != 1 {
			t.Fatalf("descriptor fetches = %d, want 1", got)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 1 {
			t.Fatalf("WebSocket upgrades = %d, want 1", got)
		}
		if got := fixture.CountEvents(tunnelfixture.EventInner); got != 0 {
			t.Fatalf("inner requests = %d, want 0: %+v", got, fixture.Events())
		}
	})

	t.Run("Should refuse a descriptor pin that differs from the target before the upgrade", func(t *testing.T) {
		t.Parallel()
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{})
		other := "0000000000000000000000000000000000000000000000000000000000000000"
		_, err := remoteclient.Dialer{}.Dial(t.Context(), remoteclient.Target{
			ComputerID: fixture.ComputerID, Origin: fixture.URL, RootPin: other,
		})
		if !errors.Is(err, remoteclient.ErrPinMismatch) {
			t.Fatalf("Dial() error = %v, want %v", err, remoteclient.ErrPinMismatch)
		}
		if got := fixture.CountEvents(tunnelfixture.EventUpgrade); got != 0 {
			t.Fatalf("WebSocket upgrades = %d, want 0", got)
		}
	})

	t.Run("Should mint and send an authenticated request on the pinned tunnel", func(t *testing.T) {
		t.Parallel()
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{})
		tunnel, err := remoteclient.Dialer{}.Dial(t.Context(), remoteclient.Target{
			ComputerID: fixture.ComputerID, Origin: fixture.URL, RootPin: fixture.Pin,
		})
		if err != nil {
			t.Fatalf("Dial() error = %v", err)
		}
		t.Cleanup(tunnel.Close)
		if got := tunnel.Descriptor().ComputerID; got != fixture.ComputerID {
			t.Fatalf("Descriptor().ComputerID = %q, want %q", got, fixture.ComputerID)
		}
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		session, err := tunnel.Mint(t.Context(), fixture.Grant(), key)
		if err != nil {
			t.Fatalf("Mint() error = %v", err)
		}
		if len(session.Scopes) != 1 || session.Scopes[0] != remoteproto.ScopeSessions {
			t.Fatalf("Mint() scopes = %v, want [%s]", session.Scopes, remoteproto.ScopeSessions)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/sessions", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		response, err := tunnel.Do(t.Context(), req, session.Credential, key)
		if err != nil {
			t.Fatalf("Do() error = %v", err)
		}
		body, err := io.ReadAll(response.Body)
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close response: %v", closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK || string(body) != `{"sessions":[]}` {
			t.Fatalf("Do() = %d %s, want 200 with an empty session list", response.StatusCode, body)
		}
	})

	t.Run("Should return the remote failure code when the grant is refused", func(t *testing.T) {
		t.Parallel()
		fixture := tunnelfixture.Serve(t, tunnelfixture.Options{})
		tunnel, err := remoteclient.Dialer{}.Dial(t.Context(), remoteclient.Target{
			ComputerID: fixture.ComputerID, Origin: fixture.URL, RootPin: fixture.Pin,
		})
		if err != nil {
			t.Fatalf("Dial() error = %v", err)
		}
		t.Cleanup(tunnel.Close)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tunnel.Mint(t.Context(), "unknown-grant", key)
		failure, ok := errors.AsType[*remoteclient.Failure](err)
		if !ok || failure.Status != http.StatusForbidden || failure.Code != "grant_invalid" {
			t.Fatalf("Mint() error = %v, want 403 grant_invalid", err)
		}
	})
}
