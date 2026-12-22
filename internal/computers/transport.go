package computers

import (
	"context"
	"crypto"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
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
)

// tunnel adds the controller's transport policy to a shared remoteclient tunnel.
type tunnel struct {
	*remoteclient.Tunnel
	transport     *http.Transport
	moveTransport *http.Transport
	// patient serves the few routes whose reply waits on slow work; see WaitsForWork.
	patient *http.Transport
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
	transport, patient := tunnelTransports(shared.DialContext, headerTimeout, patientHeaderTimeout)
	// Move peers have a controller-owned deadline that includes the target setup allowance.
	moveTransport := transport.Clone()
	moveTransport.ResponseHeaderTimeout = 0
	return &tunnel{Tunnel: shared, transport: transport, moveTransport: moveTransport, patient: patient}, nil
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
	if _, bounded := req.Context().Deadline(); bounded && movePeerCanWaitForHeaders(req) {
		return t.moveTransport
	}
	if WaitsForWork(req.Method, req.URL.Path) {
		return t.patient
	}
	return t.transport
}

func (t *tunnel) close() {
	t.Close()
	t.transport.CloseIdleConnections()
	t.moveTransport.CloseIdleConnections()
	t.patient.CloseIdleConnections()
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
		return routeDrop{
			err: remoteclient.ResponseFailure(
				response,
			),
			cause: "health_check_http_" + strconv.Itoa(response.StatusCode),
		}
	}
	return routeDrop{}
}
