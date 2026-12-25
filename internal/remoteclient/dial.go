// Package remoteclient opens the controller tunnel to a computer's hosted or direct route.
//
// The tunnel is a WebSocket upgrade at remoteproto.TunnelPath, an inner TLS 1.3 session pinned to
// the computer's private root, and a yamux client session on top. The desktop controller
// (internal/computers) and the phone bridge (sdk/mobilebridge) share this code.
//
// Import rule: this package imports only internal/remoteproto, the WebSocket library, yamux, and the
// standard library.
package remoteclient

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	// TunnelHTTPOrigin is the origin of inner HTTP requests on the tunnel.
	TunnelHTTPOrigin = "http://" + remoteproto.TunnelHost
	// TunnelProofOrigin is the origin that DPoP proofs for inner requests bind.
	TunnelProofOrigin = "https://" + remoteproto.TunnelHost
	// DefaultDialTimeout bounds the descriptor fetch, the WebSocket upgrade, and the inner handshake.
	DefaultDialTimeout = 2500 * time.Millisecond
	// DefaultHeaderTimeout bounds the wait for response headers on the default tunnel transport.
	DefaultHeaderTimeout = 6 * time.Second
	// DefaultIOTimeout bounds one multiplexer write, keepalive reply, stream open, and stream close.
	DefaultIOTimeout  = 3 * time.Second
	keepAliveInterval = 3 * time.Second
	maxTunnelResponse = 64 << 10
)

// Target names one computer and the route origin the client dials.
type Target struct {
	ComputerID remoteproto.ComputerID
	Origin     string // https://<name>.compozy.run
	RootPin    string // tls_root_sha256 from the cloud computer record
}

// Dialer opens tunnels. The zero value uses http.DefaultClient semantics with redirects refused,
// time.Now, DefaultDialTimeout, DefaultHeaderTimeout, and DefaultIOTimeout.
type Dialer struct {
	// HTTP sends the outer descriptor fetch and the WebSocket upgrade. It must refuse redirects.
	HTTP *http.Client
	Now  func() time.Time
	// DialTimeout bounds each outer step and the inner handshake. Zero uses DefaultDialTimeout.
	DialTimeout time.Duration
	// HeaderTimeout bounds response headers on the default tunnel transport. Zero uses DefaultHeaderTimeout.
	HeaderTimeout time.Duration
	// IOTimeout closes the tunnel when a multiplexer write or a keepalive reply takes longer.
	// Zero uses DefaultIOTimeout.
	IOTimeout time.Duration
}

func noRedirects(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func (d Dialer) client() *http.Client {
	if d.HTTP != nil {
		return d.HTTP
	}
	return &http.Client{CheckRedirect: noRedirects}
}

func (d Dialer) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Dialer) dialTimeout() time.Duration {
	if d.DialTimeout > 0 {
		return d.DialTimeout
	}
	return DefaultDialTimeout
}

func (d Dialer) headerTimeout() time.Duration {
	if d.HeaderTimeout > 0 {
		return d.HeaderTimeout
	}
	return DefaultHeaderTimeout
}

func (d Dialer) ioTimeout() time.Duration {
	if d.IOTimeout > 0 {
		return d.IOTimeout
	}
	return DefaultIOTimeout
}

// Dial fetches the descriptor (outer HTTPS), checks the computer identity, pin, and protocol,
// upgrades to WebSocket at TunnelPath, runs TLS pinned to RootPin inside it, and returns a yamux
// client session. No inner HTTP byte is written before the pin check passes.
//
// ctx bounds the life of the returned tunnel: when ctx ends, the tunnel closes. DialTimeout bounds
// each dial step.
func (d Dialer) Dial(ctx context.Context, t Target) (*Tunnel, error) {
	origin, err := ParseOrigin(t.Origin)
	if err != nil {
		return nil, err
	}
	fetch, cancel := context.WithTimeout(ctx, d.dialTimeout())
	descriptor, err := FetchDescriptor(fetch, origin, d.client())
	cancel()
	if err != nil {
		return nil, err
	}
	if err := CheckDescriptor(descriptor, t.ComputerID, t.RootPin); err != nil {
		return nil, err
	}
	tunnel, err := d.DialTunnel(ctx, origin, t.ComputerID, t.RootPin)
	if err != nil {
		return nil, err
	}
	tunnel.descriptor = descriptor
	return tunnel, nil
}

// ParseOrigin accepts an http or https origin with a host and no user information.
func ParseOrigin(raw string) (*url.URL, error) {
	origin, err := url.Parse(raw)
	if err != nil || origin.Host == "" || origin.User != nil ||
		(origin.Scheme != "https" && origin.Scheme != "http") {
		return nil, ErrOffline
	}
	origin.Path, origin.RawPath, origin.RawQuery, origin.Fragment = "", "", "", ""
	return origin, nil
}

// FetchDescriptor reads the public descriptor and maps its failures to typed failures.
func FetchDescriptor(ctx context.Context, origin *url.URL, client *http.Client) (remoteproto.Descriptor, error) {
	descriptor, err := remoteproto.FetchDescriptor(ctx, origin, client)
	switch {
	case errors.Is(err, remoteproto.ErrDescriptorPlanRequired):
		return remoteproto.Descriptor{}, ErrPlanRequired
	case errors.Is(err, remoteproto.ErrDescriptorTLS):
		return remoteproto.Descriptor{}, ErrHostedTLS
	case err != nil:
		if refusal, ok := errors.AsType[*remoteproto.DescriptorRefusal](err); ok {
			return remoteproto.Descriptor{}, fmt.Errorf("%w: %w", ErrOffline, refusal)
		}
		return remoteproto.Descriptor{}, ErrOffline
	default:
		return descriptor, nil
	}
}

// CheckDescriptor verifies that the descriptor names the expected computer, pin, and a shared protocol.
func CheckDescriptor(descriptor remoteproto.Descriptor, computer remoteproto.ComputerID, pin string) error {
	switch {
	case descriptor.ComputerID != computer:
		return ErrIdentityMismatch
	case descriptor.TLSRootSHA256 == "" || descriptor.TLSRootSHA256 != pin:
		return ErrPinMismatch
	}
	if _, ok := remoteproto.CurrentProtocol.Overlap(descriptor.Protocol); !ok {
		return ErrIncompatible
	}
	return nil
}

// DialTunnel upgrades to WebSocket at TunnelPath and runs the pinned inner TLS handshake.
// It returns ErrPinMismatch when the served root is not the pinned root, ErrPlanRequired when the
// route refuses the upgrade for the plan, and ErrOffline for every other failure.
// ctx bounds the life of the returned tunnel.
func (d Dialer) DialTunnel(
	ctx context.Context, origin *url.URL, computer remoteproto.ComputerID, pin string,
) (*Tunnel, error) {
	dial, cancel := context.WithTimeout(ctx, d.dialTimeout())
	defer cancel()
	target := origin.JoinPath(remoteproto.TunnelPath)
	socket, response, err := websocket.Dial(dial, target.String(), &websocket.DialOptions{
		HTTPClient: d.client(), CompressionMode: websocket.CompressionDisabled,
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
	now := d.now()
	// #nosec G402 -- the replacement verifier requires the pinned private root and server name.
	inner := tls.Client(transport, &tls.Config{
		MinVersion: tls.VersionTLS13, InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error { return verifyTunnelRoot(state, pin, now) },
	})
	if err := inner.HandshakeContext(dial); err != nil {
		if closeErr := socket.CloseNow(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			slog.DebugContext(ctx, "Could not close the refused remote tunnel", "error", closeErr)
		}
		if errors.Is(err, ErrPinMismatch) {
			return nil, ErrPinMismatch
		}
		return nil, ErrOffline
	}
	return d.multiplex(inner, socket, computer)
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

func (d Dialer) multiplex(inner net.Conn, socket *websocket.Conn, computer remoteproto.ComputerID) (*Tunnel, error) {
	options := yamux.DefaultConfig()
	options.LogOutput = io.Discard
	options.KeepAliveInterval = keepAliveInterval
	options.ConnectionWriteTimeout = d.ioTimeout()
	options.StreamOpenTimeout = d.ioTimeout()
	options.StreamCloseTimeout = d.ioTimeout()
	mux, err := yamux.Client(inner, options)
	if err != nil {
		return nil, errors.Join(err, socket.CloseNow())
	}
	t := &Tunnel{
		mux: mux, socket: socket, now: d.now, computer: computer,
		descriptor: remoteproto.Descriptor{ComputerID: computer},
	}
	t.transport = &http.Transport{
		// The transport asks for gzip and decodes it, so only the bytes in the tunnel are compressed.
		DialContext: t.DialContext, DisableKeepAlives: true,
		ResponseHeaderTimeout: d.headerTimeout(),
		MaxConnsPerHost:       128, MaxResponseHeaderBytes: maxTunnelResponse,
	}
	return t, nil
}
