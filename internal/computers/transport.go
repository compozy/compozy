package computers

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	tunnelHTTPOrigin  = routeHTTPScheme + "://" + remoteproto.TunnelHost
	tunnelProofOrigin = "https://" + remoteproto.TunnelHost
	healthInterval    = 2 * time.Second
	headerTimeout     = 6 * time.Second
	// patientHeaderTimeout covers the longest transcription the remote daemon accepts, plus time
	// to read the upload and forward the reply.
	patientHeaderTimeout = config.MaxSessionVoiceTimeout + 15*time.Second
	tunnelTimeout        = 2500 * time.Millisecond
	tunnelIOTimeout      = 3 * time.Second
	policyCloseDrain     = 1500 * time.Millisecond
	maxTunnelResponse    = 64 << 10
)

type tunnel struct {
	mux           *yamux.Session
	socket        *websocket.Conn
	transport     *http.Transport
	moveTransport *http.Transport
	// patient serves the few routes whose reply waits on slow work; see WaitsForWork.
	patient *http.Transport
	once    sync.Once
}

type connection struct {
	*tunnel
	route      store.ComputerRoute
	descriptor remoteproto.Descriptor
	auth       atomic.Pointer[connectionAuth]
}

type connectionAuth struct {
	key        crypto.Signer
	credential string
	expiresAt  time.Time
	scopes     []remoteproto.Scope
}

func noRedirects(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func routeClient(kind remoteproto.RouteKind) *http.Client {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: probeTimeout}).DialContext,
		TLSHandshakeTimeout:   probeTimeout,
		ResponseHeaderTimeout: probeTimeout,
		DisableKeepAlives:     true,
	}
	if kind == remoteproto.RouteCloud {
		transport.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{Transport: transport, CheckRedirect: noRedirects}
}

func fetchDescriptor(
	ctx context.Context, origin *url.URL, client *http.Client,
) (remoteproto.Descriptor, error) {
	descriptor, err := remoteproto.FetchDescriptor(ctx, origin, client)
	switch {
	case errors.Is(err, remoteproto.ErrDescriptorPlanRequired):
		return remoteproto.Descriptor{}, ErrPlanRequired
	case errors.Is(err, remoteproto.ErrDescriptorTLS):
		return remoteproto.Descriptor{}, ErrHostedTLS
	case err != nil:
		return remoteproto.Descriptor{}, ErrOffline
	default:
		return descriptor, nil
	}
}

func dialTunnel(
	ctx context.Context, origin *url.URL, client *http.Client, pin string, now time.Time,
) (*tunnel, error) {
	dial, cancel := context.WithTimeout(ctx, tunnelTimeout)
	defer cancel()
	target := origin.JoinPath(remoteproto.TunnelPath)
	socket, response, err := websocket.Dial(dial, target.String(), &websocket.DialOptions{
		HTTPClient: client, CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		if response != nil && response.Body != nil {
			planRequired := planRequiredResponse(response)
			if closeErr := response.Body.Close(); closeErr != nil {
				slog.DebugContext(ctx, "Could not close remote tunnel refusal", "error", closeErr)
			}
			if planRequired {
				return nil, ErrPlanRequired
			}
		}
		return nil, ErrOffline
	}
	transport := websocket.NetConn(ctx, socket, websocket.MessageBinary)
	// #nosec G402 -- the replacement verifier requires the pinned private root and server name.
	inner := tls.Client(transport, &tls.Config{
		MinVersion: tls.VersionTLS13, InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error { return verifyTunnelRoot(state, pin, now) },
	})
	if err := inner.HandshakeContext(dial); err != nil {
		return nil, errors.Join(err, socket.CloseNow())
	}
	return multiplexTunnel(inner, socket)
}

func planRequiredResponse(response *http.Response) bool {
	if response.StatusCode != http.StatusPaymentRequired {
		return false
	}
	var failure struct {
		Code string `json:"code"`
	}
	return json.UnmarshalRead(io.LimitReader(response.Body, maxTunnelResponse), &failure) == nil &&
		failure.Code == CodePlanRequired
}

func verifyTunnelRoot(state tls.ConnectionState, pin string, now time.Time) error {
	if len(state.PeerCertificates) != 2 {
		return ErrPinMismatch
	}
	root := state.PeerCertificates[1]
	hash := sha256.Sum256(root.Raw)
	if !root.IsCA || hex.EncodeToString(hash[:]) != pin {
		return ErrPinMismatch
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{
		Roots: roots, DNSName: remoteproto.TunnelHost, CurrentTime: now,
	})
	if err != nil {
		return ErrPinMismatch
	}
	return nil
}

func multiplexTunnel(inner net.Conn, socket *websocket.Conn) (*tunnel, error) {
	options := yamux.DefaultConfig()
	options.LogOutput = io.Discard
	options.KeepAliveInterval = tunnelIOTimeout
	options.ConnectionWriteTimeout = tunnelIOTimeout
	options.StreamOpenTimeout = tunnelIOTimeout
	options.StreamCloseTimeout = tunnelIOTimeout
	mux, err := yamux.Client(inner, options)
	if err != nil {
		return nil, errors.Join(err, socket.CloseNow())
	}
	transport, patient := tunnelTransports(func(ctx context.Context, _, _ string) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return mux.Open()
	}, headerTimeout, patientHeaderTimeout)
	// Move peers have a controller-owned deadline that includes the target setup allowance.
	moveTransport := transport.Clone()
	moveTransport.ResponseHeaderTimeout = 0
	return &tunnel{
		mux: mux, socket: socket, transport: transport, moveTransport: moveTransport, patient: patient,
	}, nil
}

// tunnelTransports returns the bridge transport and its patient twin. Both open streams on the
// same multiplexer; the twin only waits longer for response headers.
func tunnelTransports(
	dial func(ctx context.Context, network, address string) (net.Conn, error), wait, patientWait time.Duration,
) (*http.Transport, *http.Transport) {
	transport := &http.Transport{
		DialContext: dial, DisableKeepAlives: true, DisableCompression: true,
		ResponseHeaderTimeout: wait,
		MaxConnsPerHost:       128, MaxResponseHeaderBytes: maxTunnelResponse,
	}
	patient := transport.Clone()
	patient.ResponseHeaderTimeout = patientWait
	return transport, patient
}

// transportFor picks the transport whose header wait fits the request: move peers under a
// controller deadline wait without a bound, slow work such as transcription waits longer, and
// everything else keeps the short bound.
func (t *tunnel) transportFor(req *http.Request) *http.Transport {
	if _, bounded := req.Context().Deadline(); bounded && movePeerCanWaitForHeaders(req) {
		return t.moveTransport
	}
	if WaitsForWork(req.Method, req.URL.Path) {
		return t.patient
	}
	return t.transport
}

func (t *tunnel) close() {
	t.once.Do(func() {
		if err := t.socket.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close the remote tunnel WebSocket", "error", err)
		}
		if err := t.mux.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close the remote tunnel multiplexer", "error", err)
		}
		t.transport.CloseIdleConnections()
		t.moveTransport.CloseIdleConnections()
		t.patient.CloseIdleConnections()
	})
}

func (c *connection) drainPolicyClose(ctx context.Context, failure error) {
	switch describe(failure).Code {
	case CodeLeaseExpired, CodePlanRequired, CodeSessionExpired, CodeDeviceRevoked:
	default:
		return
	}
	if c.mux.NumStreams() == 0 {
		return
	}
	// The host sends policy close frames on separate streams from the health response.
	timer := time.NewTimer(policyCloseDrain)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-c.mux.CloseChan():
	case <-timer.C:
	}
}

func (t *tunnel) mint(
	ctx context.Context, grant string, key crypto.Signer, now time.Time,
) (remoteproto.MintResponse, error) {
	proof, err := remoteproto.BuildDPoP(key, http.MethodPost, tunnelProofOrigin+remoteproto.SessionPath, "", now)
	if err != nil {
		return remoteproto.MintResponse{}, err
	}
	body, err := json.Marshal(remoteproto.MintRequest{Grant: grant, DPoP: proof})
	if err != nil {
		return remoteproto.MintResponse{}, err
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, tunnelHTTPOrigin+remoteproto.SessionPath, bytes.NewReader(body),
	)
	if err != nil {
		return remoteproto.MintResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := t.transport.RoundTrip(request)
	if err != nil {
		return remoteproto.MintResponse{}, ErrOffline
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		return remoteproto.MintResponse{}, remoteFailure(response)
	}
	var session remoteproto.MintResponse
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxTunnelResponse), &session); err != nil ||
		session.Credential == "" || session.ExpiresAt <= now.Unix() {
		return remoteproto.MintResponse{}, ErrOffline
	}
	return session, nil
}

func remoteFailure(response *http.Response) error {
	var failure struct {
		Code    string            `json:"code"`
		Message string            `json:"error"`
		Details map[string]string `json:"details"`
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxTunnelResponse), &failure); err != nil {
		return ErrOffline
	}
	return &Failure{
		Status: response.StatusCode, Code: cmp.Or(failure.Code, ErrOffline.Code),
		Message: cmp.Or(failure.Message, ErrOffline.Message), Details: failure.Details,
	}
}

func (c *connection) authenticate(req *http.Request, now time.Time) error {
	auth := c.auth.Load()
	if !now.Before(auth.expiresAt) {
		return ErrSessionExpired
	}
	proof, err := remoteproto.BuildTunnelDPoP(
		auth.key, c.descriptor.ComputerID, req.Method, req.URL.EscapedPath(), auth.credential, now,
	)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "CompozyRemote "+auth.credential)
	req.Header.Set("DPoP", proof)
	return nil
}

func (c *connection) check(ctx context.Context, now time.Time) routeDrop {
	ctx, cancel := context.WithTimeout(ctx, healthInterval)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tunnelHTTPOrigin+remoteproto.SessionPath, http.NoBody)
	if err != nil {
		return routeDrop{err: err, cause: "health_check_request_failed"}
	}
	if err := c.authenticate(req, now); err != nil {
		return routeDrop{err: err, cause: "health_check_authentication_failed"}
	}
	response, err := c.transport.RoundTrip(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return routeDrop{err: ErrOffline, cause: "health_check_timeout"}
		}
		return routeDrop{err: ErrOffline, cause: "health_check_transport_failed"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return routeDrop{err: remoteFailure(response), cause: "health_check_http_" + strconv.Itoa(response.StatusCode)}
	}
	return routeDrop{}
}
