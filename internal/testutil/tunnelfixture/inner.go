package tunnelfixture

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	proofOrigin  = "https://" + remoteproto.TunnelHost
	maxMintBody  = 64 << 10
	innerTimeout = 5 * time.Second
)

func (f *Fixture) serveTunnel(w http.ResponseWriter, req *http.Request) {
	f.record(Event{Kind: EventUpgrade, Method: req.Method, Path: req.URL.Path})
	socket, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.sockets[socket] = struct{}{}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.sockets, socket)
		f.mu.Unlock()
		if err := socket.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close a fixture tunnel", "error", err)
		}
	}()
	secure := tls.Server(websocket.NetConn(req.Context(), socket, websocket.MessageBinary), &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{f.served},
	})
	options := yamux.DefaultConfig()
	options.LogOutput = io.Discard
	mux, err := yamux.Server(secure, options)
	if err != nil {
		return
	}
	defer mux.Close()
	server := &http.Server{ReadHeaderTimeout: innerTimeout, Handler: http.HandlerFunc(f.serveInner)}
	server.SetKeepAlivesEnabled(false)
	defer server.Close()
	if err := server.Serve(mux); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Debug("Fixture tunnel stopped", "error", err)
	}
}

func (f *Fixture) serveInner(w http.ResponseWriter, req *http.Request) {
	f.record(Event{
		Kind: EventInner, Method: req.Method, Path: req.URL.Path, LastEventID: req.Header.Get("Last-Event-ID"),
	})
	switch {
	case req.URL.Path == remoteproto.SessionPath && req.Method == http.MethodPost:
		f.mint(w, req)
	case req.URL.Path == remoteproto.SessionPath && req.Method == http.MethodGet:
		if f.authenticate(w, req) {
			w.WriteHeader(http.StatusNoContent)
		}
	case strings.HasPrefix(req.URL.Path, "/api/"):
		if f.authenticate(w, req) {
			f.opts.App.ServeHTTP(w, req)
		}
	default:
		writeFailure(w, http.StatusNotFound, "route_not_remote", "This route is not available remotely.")
	}
}

func (f *Fixture) mint(w http.ResponseWriter, req *http.Request) {
	var in remoteproto.MintRequest
	if err := json.UnmarshalRead(io.LimitReader(req.Body, maxMintBody), &in); err != nil {
		writeFailure(w, http.StatusBadRequest, "invalid_remote_request", "The mint request is invalid.")
		return
	}
	now := f.opts.Now()
	target := proofOrigin + remoteproto.SessionPath
	jkt, err := remoteproto.BrowserDPoPKey(in.DPoP, http.MethodPost, target, now)
	if err != nil {
		writeFailure(w, http.StatusUnauthorized, "dpop_invalid", "The proof of possession was rejected.")
		return
	}
	binding := remoteproto.DPoPBinding{Method: http.MethodPost, URL: target, JKT: jkt}
	if _, err := f.verifier.VerifyDPoP(in.DPoP, binding, now); err != nil {
		writeFailure(w, http.StatusUnauthorized, err.Error(), "The proof of possession was rejected.")
		return
	}
	f.mu.Lock()
	unused, known := f.grants[in.Grant]
	static := f.opts.StaticGrant != "" && in.Grant == f.opts.StaticGrant
	switch {
	case static:
	case known && unused:
		f.grants[in.Grant] = false
	case known:
		f.mu.Unlock()
		writeFailure(w, http.StatusForbidden, "grant_replayed", "The grant has already been used.")
		return
	default:
		f.mu.Unlock()
		writeFailure(w, http.StatusForbidden, "grant_invalid", "The remote grant was rejected.")
		return
	}
	secret := "fixture-credential-" + rand.Text()
	expiresAt := now.Add(f.opts.CredentialTTL)
	f.credentials[secret] = &credential{jkt: jkt, expiresAt: expiresAt}
	f.mints++
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.MarshalWrite(w, remoteproto.MintResponse{
		SessionID: "rs_" + rand.Text(), Credential: secret, ExpiresAt: expiresAt.Unix(),
		Scopes: []remoteproto.Scope{remoteproto.ScopeSessions},
	}); err != nil {
		slog.Debug("Could not write a fixture mint", "error", err)
	}
}

// authenticate checks the CompozyRemote credential and its tunnel DPoP proof like the remote host.
func (f *Fixture) authenticate(w http.ResponseWriter, req *http.Request) bool {
	secret, ok := strings.CutPrefix(req.Header.Get("Authorization"), "CompozyRemote ")
	f.mu.Lock()
	current := f.credentials[secret]
	var state credential
	if current != nil {
		state = *current
	}
	f.mu.Unlock()
	now := f.opts.Now()
	switch {
	case !ok || current == nil:
		writeFailure(w, http.StatusUnauthorized, "remote_session_invalid", "A valid remote session is required.")
		return false
	case state.expired || !now.Before(state.expiresAt):
		writeFailure(w, http.StatusUnauthorized, "remote_session_expired", "The remote session expired.")
		return false
	}
	_, err := f.verifier.VerifyDPoP(req.Header.Get("DPoP"), remoteproto.DPoPBinding{
		Method: req.Method, URL: proofOrigin + req.URL.EscapedPath(), JKT: state.jkt,
		Credential: secret, Audience: f.ComputerID,
	}, now)
	if err != nil {
		writeFailure(w, http.StatusUnauthorized, "dpop_invalid", "The proof of possession was rejected.")
		return false
	}
	return true
}
