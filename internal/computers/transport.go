package computers

import (
	"context"
	"crypto"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const (
	tunnelHTTPOrigin  = remoteclient.TunnelHTTPOrigin
	tunnelProofOrigin = remoteclient.TunnelProofOrigin
	healthInterval    = 2 * time.Second
	headerTimeout     = remoteclient.DefaultHeaderTimeout
	// patientHeaderTimeout covers the longest accepted transcription plus upload and reply time.
	// It also covers a prompt that starts the agent runtime before the remote daemon answers.
	patientHeaderTimeout = config.MaxSessionVoiceTimeout + 15*time.Second
	tunnelTimeout        = remoteclient.DefaultDialTimeout
	policyCloseDrain     = 1500 * time.Millisecond
	maxTunnelResponse    = 64 << 10
	// firstStreamWindow is the number of bytes that a stream can send before the computer reads any of them.
	firstStreamWindow = 256 << 10
)

// tunnel adds the controller's transport policy to a shared remoteclient tunnel.
type tunnel struct {
	*remoteclient.Tunnel
	// received counts the bytes that prove a live computer, so a busy link is not mistaken for a dead one.
	received      atomic.Int64
	transport     *http.Transport
	moveTransport *http.Transport
	// patient serves the few routes whose reply waits on slow work; see WaitsForWork.
	patient *http.Transport
	wait    *http.Transport
	// health serves only the checks, so they never wait for a stream that bridged requests hold.
	health *http.Transport
}

// receivedConn adds the bytes that one stream exchanged with the computer to its tunnel.
type receivedConn struct {
	net.Conn
	received *atomic.Int64
	sent     atomic.Int64
}

func (c *receivedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.received.Add(int64(n))
	return n, err
}

// Write counts an upload only after its first window. The stream can send more bytes only when the computer
// reads the earlier ones, and a dead link accepts at most one window.
func (c *receivedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if c.sent.Add(int64(n)) > firstStreamWindow {
		c.received.Add(int64(n))
	}
	return n, err
}

type connection struct {
	reach reachCache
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

// routeClients shares one cloud client, so a probe, its tunnel, and the next probe reuse one TLS connection.
// The connections close when ctx ends.
func routeClients(ctx context.Context) func(remoteproto.RouteKind) *http.Client {
	cloud := routeClient(remoteproto.RouteCloud)
	context.AfterFunc(ctx, cloud.CloseIdleConnections)
	return func(kind remoteproto.RouteKind) *http.Client {
		if kind == remoteproto.RouteCloud {
			return cloud
		}
		return routeClient(kind)
	}
}

func routeClient(kind remoteproto.RouteKind) *http.Client {
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: probeTimeout}).DialContext,
		TLSHandshakeTimeout:   probeTimeout,
		ResponseHeaderTimeout: probeTimeout,
		DisableKeepAlives:     true,
	}
	if kind == remoteproto.RouteCloud {
		transport.Proxy = http.ProxyFromEnvironment
		// The idle time covers the longest reconnect delay.
		transport.DisableKeepAlives, transport.IdleConnTimeout = false, 90*time.Second
	}
	return &http.Client{Transport: transport, CheckRedirect: noRedirects}
}

func fetchDescriptor(
	ctx context.Context, origin *url.URL, client *http.Client,
) (remoteproto.Descriptor, error) {
	return remoteclient.FetchDescriptor(ctx, origin, client)
}

// dialTunnel opens the shared tunnel and adds the controller transports.
// ctx bounds the tunnel life; the remoteclient dial timeout bounds the handshake.
func dialTunnel(
	ctx context.Context, origin *url.URL, client *http.Client,
	computer remoteproto.ComputerID, pin string, now func() time.Time,
) (*tunnel, error) {
	dialer := remoteclient.Dialer{HTTP: client, Now: now, DialTimeout: tunnelTimeout, HeaderTimeout: headerTimeout}
	shared, err := dialer.DialTunnel(ctx, origin, computer, pin)
	if err != nil {
		return nil, err
	}
	t := &tunnel{Tunnel: shared}
	t.transport, t.patient = tunnelTransports(t.dialReceived, headerTimeout, patientHeaderTimeout)
	// Move peers have a controller-owned deadline that includes the target setup allowance.
	t.moveTransport = t.transport.Clone()
	t.moveTransport.ResponseHeaderTimeout = 0
	// Session waits can last 30 minutes. They still honor an earlier caller deadline.
	t.wait = t.transport.Clone()
	t.wait.ResponseHeaderTimeout = 30*time.Minute + 15*time.Second
	t.health = t.transport.Clone()
	return t, nil
}

func (t *tunnel) dialReceived(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := t.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	return &receivedConn{Conn: conn, received: &t.received}, nil
}

// tunnelTransports returns the bridge transport and a twin that waits longer for response headers.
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

// transportFor picks the transport whose response-header wait fits the request.
func (t *tunnel) transportFor(req *http.Request) *http.Transport {
	create := req.Method == http.MethodPost && req.URL.Path == "/api/sessions"
	if _, bounded := req.Context().Deadline(); bounded && (movePeerCanWaitForHeaders(req) || create) {
		return t.moveTransport
	}
	if WaitsForWork(req.Method, req.URL.Path) {
		if strings.HasSuffix(req.URL.Path, "/wait") && req.Method == http.MethodPost {
			return t.wait
		}
		return t.patient
	}
	return t.transport
}

func (t *tunnel) close() {
	t.Close()
	t.transport.CloseIdleConnections()
	t.moveTransport.CloseIdleConnections()
	t.patient.CloseIdleConnections()
	t.wait.CloseIdleConnections()
	t.health.CloseIdleConnections()
}

func (c *connection) drainPolicyClose(ctx context.Context, failure error) {
	switch describe(failure).Code {
	case CodeLeaseExpired, CodePlanRequired, CodeSessionExpired, CodeDeviceRevoked:
	default:
		return
	}
	if c.NumStreams() == 0 {
		return
	}
	// The host sends policy close frames on separate streams from the health response.
	timer := time.NewTimer(policyCloseDrain)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-c.CloseChan():
	case <-timer.C:
	}
}

func (c *connection) authenticate(req *http.Request, now time.Time) error {
	auth := c.auth.Load()
	if !now.Before(auth.expiresAt) {
		return ErrSessionExpired
	}
	return remoteclient.Authorize(req, c.descriptor.ComputerID, auth.credential, auth.key, now)
}

func (c *connection) check(ctx context.Context, now time.Time) (drop routeDrop) {
	started := time.Now()
	defer func() { drop.took = time.Since(started) }()
	ctx, cancel := context.WithTimeout(ctx, healthInterval)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tunnelHTTPOrigin+remoteproto.SessionPath, http.NoBody)
	if err != nil {
		return routeDrop{err: err, cause: "health_check_request_failed"}
	}
	if err := c.authenticate(req, now); err != nil {
		return routeDrop{err: err, cause: "health_check_authentication_failed"}
	}
	received := c.received.Load()
	response, err := c.health.RoundTrip(req)
	if err != nil {
		if c.received.Load() > received {
			// A large transfer delays the answer, but its progress proves that the link works.
			return routeDrop{}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return routeDrop{err: ErrOffline, cause: "health_check_timeout", missed: true}
		}
		return routeDrop{err: ErrOffline, cause: "health_check_transport_failed", missed: true}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return routeDrop{
			err: remoteclient.ResponseFailure(
				response,
			),
			cause: "health_check_http_" + strconv.Itoa(response.StatusCode),
		}
	}
	return routeDrop{}
}
