package remoteclient

import (
	"bytes"
	"context"
	"crypto"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Tunnel is one open controller tunnel. Each inner HTTP request uses a new yamux stream.
type Tunnel struct {
	mux        *yamux.Session
	socket     *websocket.Conn
	transport  *http.Transport
	now        func() time.Time
	computer   remoteproto.ComputerID
	descriptor remoteproto.Descriptor
	once       sync.Once
}

// Descriptor returns the descriptor that Dial checked. DialTunnel leaves only ComputerID set.
func (t *Tunnel) Descriptor() remoteproto.Descriptor { return t.descriptor }

// DialContext opens a new yamux stream. It fits http.Transport.DialContext.
func (t *Tunnel) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.mux.Open()
}

// CloseChan is closed when the tunnel closes.
func (t *Tunnel) CloseChan() <-chan struct{} { return t.mux.CloseChan() }

// IsClosed reports whether the tunnel is closed. A nil tunnel counts as closed.
func (t *Tunnel) IsClosed() bool { return t == nil || t.mux == nil || t.mux.IsClosed() }

// NumStreams returns the number of open yamux streams.
func (t *Tunnel) NumStreams() int { return t.mux.NumStreams() }

// Close closes the WebSocket and the multiplexer. It is safe to call more than once.
func (t *Tunnel) Close() {
	t.once.Do(func() {
		if err := t.socket.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close the remote tunnel WebSocket", "error", err)
		}
		if err := t.mux.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close the remote tunnel multiplexer", "error", err)
		}
		t.transport.CloseIdleConnections()
	})
}

// Mint exchanges a cloud grant for a remote credential.
// The proof binds POST to TunnelProofOrigin+SessionPath with no credential hash, as released.
func (t *Tunnel) Mint(ctx context.Context, grant string, signer crypto.Signer) (remoteproto.MintResponse, error) {
	now := t.now()
	proof, err := remoteproto.BuildDPoP(signer, http.MethodPost, TunnelProofOrigin+remoteproto.SessionPath, "", now)
	if err != nil {
		return remoteproto.MintResponse{}, err
	}
	body, err := json.Marshal(remoteproto.MintRequest{Grant: grant, DPoP: proof})
	if err != nil {
		return remoteproto.MintResponse{}, err
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost, TunnelHTTPOrigin+remoteproto.SessionPath, bytes.NewReader(body),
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
		return remoteproto.MintResponse{}, ResponseFailure(response)
	}
	var session remoteproto.MintResponse
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxTunnelResponse), &session); err != nil ||
		session.Credential == "" || session.ExpiresAt <= now.Unix() {
		return remoteproto.MintResponse{}, ErrOffline
	}
	return session, nil
}

// Do sends one request on a new yamux stream with Authorization: CompozyRemote <credential> and a
// DPoP proof from remoteproto.BuildTunnelDPoP that hashes the credential into ath.
// Do rewrites the request target to the tunnel host. It returns transport errors unchanged.
func (t *Tunnel) Do(
	ctx context.Context, req *http.Request, credential string, signer crypto.Signer,
) (*http.Response, error) {
	out := req.Clone(ctx)
	out.RequestURI = ""
	out.URL.Scheme, out.URL.Host, out.Host = "http", remoteproto.TunnelHost, remoteproto.TunnelHost
	out.URL.User, out.URL.Opaque = nil, ""
	if err := Authorize(out, t.computer, credential, signer, t.now()); err != nil {
		return nil, err
	}
	return t.transport.RoundTrip(out)
}

// Authorize sets the CompozyRemote credential and a tunnel DPoP proof bound to computer.
func Authorize(
	req *http.Request, computer remoteproto.ComputerID, credential string, signer crypto.Signer, now time.Time,
) error {
	proof, err := remoteproto.BuildTunnelDPoP(signer, computer, req.Method, req.URL.EscapedPath(), credential, now)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "CompozyRemote "+credential)
	req.Header.Set("DPoP", proof)
	return nil
}
