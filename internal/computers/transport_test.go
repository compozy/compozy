package computers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	"github.com/jonboulle/clockwork"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

func TestTunnelTransport(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a different private root before an application request", func(t *testing.T) {
		t.Parallel()
		// UT-037. Safety Invariants 1 and 2.
		clock := clockwork.NewFakeClock()
		pin, pair := tunnelCertificates(t, clock.Now())
		otherPin, _ := tunnelCertificates(t, clock.Now())
		host := serveProbeTunnel(t, remoteproto.Descriptor{
			ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
		}, pair, clock, false, func() bool { return true })
		link, err := dialTunnel(
			t.Context(),
			probeURL(t, host.URL),
			routeClient(remoteproto.RouteDirect),
			probeComputer,
			otherPin,
			clock.Now,
		)
		if link != nil || !errors.Is(err, ErrPinMismatch) {
			t.Fatalf("wrong root handshake = %v, want %v", err, ErrPinMismatch)
		}
	})
	t.Run("Should classify the health check deadline as an offline timeout", func(t *testing.T) {
		t.Parallel()
		clock := clockwork.NewFakeClock()
		host := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
			select {
			case <-req.Context().Done():
			case <-t.Context().Done():
			}
		}))
		t.Cleanup(host.Close)
		address := host.Listener.Addr().String()
		dialer := &net.Dialer{Timeout: healthInterval}
		transport := &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, network, address)
			},
		}
		t.Cleanup(transport.CloseIdleConnections)
		link := &connection{
			tunnel:     &tunnel{transport: transport},
			descriptor: remoteproto.Descriptor{ComputerID: probeComputer},
		}
		link.auth.Store(&connectionAuth{
			key: newRoutingAccount(t).key, credential: "fixture-credential", expiresAt: clock.Now().Add(time.Hour),
		})
		drop := link.check(t.Context(), clock.Now())
		if drop.cause != "health_check_timeout" || !errors.Is(drop.err, ErrOffline) {
			t.Fatalf("health check drop = (%q, %v), want an offline timeout", drop.cause, drop.err)
		}
	})
	t.Run("Should keep the computer online when a request fails on a live tunnel", func(t *testing.T) {
		t.Parallel()
		registry, _ := connectBridgeProbe(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			switch req.URL.Path {
			case "/api/dropped":
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Errorf("hijack the bridged stream: %v", err)
					return
				}
				if err := conn.Close(); err != nil {
					t.Errorf("close the bridged stream: %v", err)
				}
			case "/api/stalled":
				select {
				case <-req.Context().Done():
				case <-t.Context().Done():
				}
			}
		}))
		for _, tc := range []struct {
			path     string
			deadline time.Duration
			want     *Failure
		}{
			{path: "/api/dropped", deadline: 30 * time.Second, want: ErrRequestFailed},
			{path: "/api/stalled", deadline: 200 * time.Millisecond, want: ErrResponseTimeout},
		} {
			ctx, cancel := context.WithTimeout(t.Context(), tc.deadline)
			response, err := registry.RoundTrip(
				ctx, probeComputer, httptest.NewRequestWithContext(ctx, http.MethodGet, tc.path, nil),
			)
			cancel()
			if response != nil {
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("RoundTrip(%s) error = %v, want %s", tc.path, err, tc.want.Code)
			}
			if err.Error() == tc.want.Error() {
				t.Fatalf("RoundTrip(%s) error = %v, want the transport cause after the code", tc.path, err)
			}
		}
		view, err := registry.Get(t.Context(), probeComputer)
		if err != nil || view.Status != Connected {
			t.Fatalf("computer after failed requests = (%v, %v), want connected", view.Status, err)
		}
	})
	t.Run("Should report the computer offline when its tunnel closes during a request", func(t *testing.T) {
		t.Parallel()
		arrived := make(chan struct{})
		registry, link := connectBridgeProbe(t, http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
			close(arrived)
			select {
			case <-req.Context().Done():
			case <-t.Context().Done():
			}
		}))
		closerDone := make(chan struct{})
		go func() {
			defer close(closerDone)
			select {
			case <-arrived:
				link.close()
			case <-t.Context().Done():
			}
		}()
		t.Cleanup(func() { <-closerDone })
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/stalled", nil)
		response, err := registry.RoundTrip(t.Context(), probeComputer, request)
		if response != nil {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Error(closeErr)
			}
		}
		if !errors.Is(err, ErrOffline) {
			t.Fatalf("RoundTrip() error = %v, want %s", err, ErrOffline.Code)
		}
	})
	t.Run("Should remove local credentials and sign a fresh bound request", func(t *testing.T) {
		t.Parallel()
		// UT-038. Safety Invariants 11, 13 and 18.
		clock := clockwork.NewFakeClock()
		account := newRoutingAccount(t)
		auth := &connectionAuth{
			key:        account.key,
			credential: "fixture-credential",
			expiresAt:  clock.Now().Add(time.Hour),
		}
		c := &connection{descriptor: remoteproto.Descriptor{ComputerID: probeComputer}}
		c.auth.Store(auth)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/sessions", nil)
		headers := []string{
			"Cookie", "Authorization", "DPoP", claimHeader,
			agentidentity.HeaderSessionID, agentidentity.HeaderAgent,
			"X-Compozy-Client-Token", "X-Compozy-Client-Workspace",
			"X-Compozy-Gateway-Session", "X-Compozy-Gateway-Device",
		}
		for _, header := range headers {
			req.Header.Set(header, "local-value")
		}
		r := &Registry{clock: clock}
		withTrailer := req.Clone(t.Context())
		withTrailer.Header.Del(claimHeader)
		withTrailer.Trailer = http.Header{claimHeader: nil}
		for _, input := range []*http.Request{req, withTrailer} {
			response, err := r.RoundTrip(t.Context(), probeComputer, input)
			if response != nil {
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Error(closeErr)
				}
			}
			if response != nil || !errors.Is(err, ErrClaimToken) {
				t.Fatalf("claim token request returned response %v and error %v", response != nil, err)
			}
		}
		req.Header.Del(claimHeader)
		out, err := c.bridgeRequest(t.Context(), req, r)
		if err != nil {
			t.Fatal(err)
		}
		if out.Host != remoteproto.TunnelHost || out.Header.Get("Authorization") != "CompozyRemote fixture-credential" {
			t.Fatalf("incorrect tunnel target or authorization header")
		}
		for _, header := range headers {
			if out.Header.Get(header) == "local-value" {
				t.Fatalf("local header survived the bridge: %s", header)
			}
		}
		jwk, err := remoteproto.NewPublicJWK(account.key.Public())
		if err != nil {
			t.Fatal(err)
		}
		jkt, err := jwk.Thumbprint()
		if err != nil {
			t.Fatal(err)
		}
		binding := remoteproto.DPoPBinding{
			Method: http.MethodGet, URL: tunnelProofOrigin + "/api/sessions", JKT: jkt, Credential: auth.credential,
			Audience: probeComputer,
		}
		if _, err := remoteproto.NewDPoPVerifier().
			VerifyDPoP(out.Header.Get("DPoP"), binding, clock.Now()); err != nil {
			t.Fatalf("invalid bridge DPoP: %v", err)
		}
	})
}

func tunnelCertificates(t *testing.T, now time.Time) (string, tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := &x509.Certificate{
		SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{remoteproto.TunnelHost},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		NotBefore: root.NotBefore, NotAfter: root.NotAfter,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(rootDER)
	return hex.EncodeToString(hash[:]), tls.Certificate{Certificate: [][]byte{leafDER, rootDER}, PrivateKey: key}
}

func serveProbeTunnel(
	t *testing.T, descriptor remoteproto.Descriptor, certificate tls.Certificate,
	clock clockwork.Clock, outerTLS bool, available func() bool,
) *httptest.Server {
	t.Helper()
	return serveProbeTunnelApp(t, descriptor, certificate, clock, outerTLS, available, nil)
}

// serveProbeTunnelApp serves the probe tunnel and, when app is set, routes /api/ requests to it.
func serveProbeTunnelApp(
	t *testing.T, descriptor remoteproto.Descriptor, certificate tls.Certificate,
	clock clockwork.Clock, outerTLS bool, available func() bool, app http.Handler,
) *httptest.Server {
	t.Helper()
	router := http.NewServeMux()
	router.HandleFunc(remoteproto.DescriptorPath, func(w http.ResponseWriter, _ *http.Request) {
		if !available() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err := json.MarshalWrite(w, descriptor); err != nil {
			t.Errorf("write descriptor: %v", err)
		}
	})
	router.HandleFunc(remoteproto.TunnelPath, func(w http.ResponseWriter, req *http.Request) {
		socket, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		secure := tls.Server(websocket.NetConn(req.Context(), socket, websocket.MessageBinary), &tls.Config{
			MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{certificate},
		})
		options := yamux.DefaultConfig()
		options.LogOutput = io.Discard
		mux, err := yamux.Server(secure, options)
		if err != nil {
			return
		}
		defer mux.Close()
		server := &http.Server{
			ReadHeaderTimeout: time.Second,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if app != nil && strings.HasPrefix(req.URL.Path, "/api/") {
					app.ServeHTTP(w, req)
					return
				}
				if req.Method == http.MethodGet {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.WriteHeader(http.StatusCreated)
				if err := json.MarshalWrite(w, remoteproto.MintResponse{
					SessionID:  "rs_fixture",
					Credential: "fixture-credential",
					ExpiresAt:  clock.Now().Add(time.Hour).Unix(),
				}); err != nil {
					t.Errorf("write fake mint: %v", err)
				}
			}),
		}
		server.SetKeepAlivesEnabled(false)
		defer server.Close()
		_ = server.Serve(mux)
	})
	server := httptest.NewUnstartedServer(router)
	if outerTLS {
		server.StartTLS()
	} else {
		server.Start()
	}
	t.Cleanup(server.Close)
	return server
}

// connectBridgeProbe links probeComputer over a direct route whose remote daemon serves app.
func connectBridgeProbe(t *testing.T, app http.Handler) (*Registry, *connection) {
	t.Helper()
	clock := clockwork.NewFakeClockAt(time.Unix(1_795_000_000, 0))
	pin, pair := tunnelCertificates(t, clock.Now())
	host := serveProbeTunnelApp(t, remoteproto.Descriptor{
		ComputerID: probeComputer, TLSRootSHA256: pin, Protocol: remoteproto.CurrentProtocol,
	}, pair, clock, false, func() bool { return true }, app)
	rows := []store.Computer{{
		ID: probeComputer, AccountID: probeAccount, Enabled: true, TLSRootSHA: pin,
		Routes: []store.ComputerRoute{
			{ID: "direct", Kind: remoteproto.RouteDirect, Address: probeURL(t, host.URL).Host},
		},
	}}
	registry := New(
		t.Context(), &routingStore{computers: rows}, newRoutingAccount(t), &routingCloud{}, WithClock(clock),
	)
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
	return registry, link
}

func TestTunnelPatientTransport(t *testing.T) {
	t.Parallel()

	t.Run("Should outwait the longest transcription the remote daemon accepts", func(t *testing.T) {
		t.Parallel()
		if patientHeaderTimeout <= config.MaxSessionVoiceTimeout {
			t.Fatalf(
				"patientHeaderTimeout = %s, want more than %s",
				patientHeaderTimeout,
				config.MaxSessionVoiceTimeout,
			)
		}
	})

	t.Run("Should wait longer only for routes that answer after slow work", func(t *testing.T) {
		t.Parallel()
		released := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			// The reply waits like a transcription: no headers until the work is done.
			select {
			case <-released:
			case <-time.After(300 * time.Millisecond):
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(func() {
			close(released)
			server.Close()
		})
		dialer := &net.Dialer{}
		dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, server.Listener.Addr().String())
		}
		transport, patient := tunnelTransports(dial, 50*time.Millisecond, 5*time.Second)
		link := &tunnel{transport: transport, patient: patient}
		t.Cleanup(func() {
			transport.CloseIdleConnections()
			patient.CloseIdleConnections()
		})

		roundTrip := func(method, path string) (*http.Response, error) {
			request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, http.NoBody)
			if err != nil {
				t.Fatalf("NewRequest() error = %v", err)
			}
			return link.transportFor(request).RoundTrip(request)
		}
		for _, tc := range []struct {
			method, path string
			patient      bool
		}{
			{method: http.MethodPost, path: voiceTranscriptionPath, patient: true},
			{method: http.MethodPost, path: "/api/workspaces/ws_one/sessions/sess_one/prompt", patient: true},
			{method: http.MethodGet, path: "/api/voice"},
			{method: http.MethodPost, path: "/api/workspaces/ws_one/sessions/sess_one/prompt/cancel"},
		} {
			response, err := roundTrip(tc.method, tc.path)
			if response != nil {
				if closeErr := response.Body.Close(); closeErr != nil {
					t.Errorf("close %s response: %v", tc.path, closeErr)
				}
			}
			if tc.patient {
				if err != nil {
					t.Fatalf("%s %s error = %v, want the patient transport to wait", tc.method, tc.path, err)
				}
				continue
			}
			if timeout, ok := errors.AsType[net.Error](err); !ok || !timeout.Timeout() {
				t.Fatalf("%s %s error = %v, want the usual header timeout", tc.method, tc.path, err)
			}
		}
	})
}
