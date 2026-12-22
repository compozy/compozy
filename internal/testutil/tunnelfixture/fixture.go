// Package tunnelfixture serves a computer's controller tunnel for transport tests.
//
// The fixture serves the public descriptor, accepts the WebSocket upgrade, runs inner TLS with a
// generated private root, runs a yamux server, mints remote credentials, and verifies every inner
// request with the remoteproto DPoP verifier that the remote host uses. It records the outer
// descriptor fetch, the WebSocket upgrade, and every inner HTTP request, so tests can prove that
// no inner byte arrives before the pin check passes.
package tunnelfixture

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Event kinds that the fixture records.
const (
	EventDescriptor = "descriptor"
	EventUpgrade    = "upgrade"
	EventInner      = "inner"
)

// Event is one recorded arrival at the fixture.
type Event struct {
	Kind        string
	Method      string
	Path        string
	LastEventID string
}

// Options configures a fixture. The zero value serves DefaultApp with real time.
type Options struct {
	ComputerID remoteproto.ComputerID
	// Now is the fixture clock for DPoP and credential expiry. Nil uses time.Now.
	Now func() time.Time
	// App serves authenticated /api/ requests. Nil uses DefaultApp.
	App http.Handler
	// StaticGrant, when set, is a grant that mint accepts any number of times.
	StaticGrant string
	// CredentialTTL is the lifetime of minted credentials. Zero uses one hour.
	CredentialTTL time.Duration
	// ServeOtherRoot makes inner TLS present a chain under a root different from Pin,
	// while the descriptor still advertises Pin.
	ServeOtherRoot bool
}

// Fixture is the state of one served computer.
type Fixture struct {
	ComputerID remoteproto.ComputerID
	// Pin is the root SHA-256 that the descriptor advertises.
	Pin string

	opts     Options
	served   tls.Certificate
	verifier *remoteproto.DPoPVerifier
	mux      *http.ServeMux

	mu          sync.Mutex
	events      []Event
	grants      map[string]bool
	grantSeq    int
	credentials map[string]*credential
	sockets     map[*websocket.Conn]struct{}
	mints       int
}

type credential struct {
	jkt       string
	expiresAt time.Time
	expired   bool
}

// New builds a fixture. Serve its Handler on any listener.
func New(opts Options) (*Fixture, error) {
	if opts.ComputerID == "" {
		opts.ComputerID = "cmp_fixture"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.App == nil {
		opts.App = DefaultApp()
	}
	if opts.CredentialTTL <= 0 {
		opts.CredentialTTL = time.Hour
	}
	pin, pair, err := certificates(opts.Now())
	if err != nil {
		return nil, err
	}
	served := pair
	if opts.ServeOtherRoot {
		if _, served, err = certificates(opts.Now()); err != nil {
			return nil, err
		}
	}
	f := &Fixture{
		ComputerID: opts.ComputerID, Pin: pin, opts: opts, served: served,
		verifier: remoteproto.NewDPoPVerifier(), mux: http.NewServeMux(),
		grants: map[string]bool{}, credentials: map[string]*credential{}, sockets: map[*websocket.Conn]struct{}{},
	}
	f.mux.HandleFunc("GET "+remoteproto.DescriptorPath, f.serveDescriptor)
	f.mux.HandleFunc("GET "+remoteproto.TunnelPath, f.serveTunnel)
	return f, nil
}

// Handler serves the outer descriptor and tunnel routes.
func (f *Fixture) Handler() http.Handler { return f.mux }

// Grant issues a single-use grant.
func (f *Fixture) Grant() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grantSeq++
	grant := "fixture-grant-" + strconv.Itoa(f.grantSeq)
	f.grants[grant] = true
	return grant
}

// Mints returns the number of successful mints.
func (f *Fixture) Mints() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mints
}

// ExpireCredentials makes every minted credential answer remote_session_expired.
func (f *Fixture) ExpireCredentials() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.credentials {
		c.expired = true
	}
}

// DropTunnels closes every open tunnel WebSocket.
func (f *Fixture) DropTunnels() {
	f.mu.Lock()
	sockets := make([]*websocket.Conn, 0, len(f.sockets))
	for socket := range f.sockets {
		sockets = append(sockets, socket)
	}
	f.mu.Unlock()
	for _, socket := range sockets {
		if err := socket.CloseNow(); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Debug("Could not close a fixture tunnel", "error", err)
		}
	}
}

// Events returns a copy of the recorded arrivals.
func (f *Fixture) Events() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

// CountEvents returns the number of recorded arrivals of kind.
func (f *Fixture) CountEvents(kind string) int {
	count := 0
	for _, event := range f.Events() {
		if event.Kind == kind {
			count++
		}
	}
	return count
}

func (f *Fixture) record(event Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}

// descriptorLabel fills the descriptor fields that no test reads.
const descriptorLabel = "fixture"

func (f *Fixture) serveDescriptor(w http.ResponseWriter, _ *http.Request) {
	f.record(Event{Kind: EventDescriptor, Method: http.MethodGet, Path: remoteproto.DescriptorPath})
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, remoteproto.Descriptor{
		ComputerID: f.ComputerID, Name: descriptorLabel, Version: descriptorLabel, Platform: descriptorLabel,
		Protocol: remoteproto.CurrentProtocol, TLSRootSHA256: f.Pin,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func writeFailure(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.MarshalWrite(w, map[string]string{"code": code, "error": message}); err != nil {
		slog.Debug("Could not write a fixture failure", "error", err)
	}
}

// certificates returns a root pin and a leaf chain [leaf, root] for the tunnel host name.
func certificates(now time.Time) (string, tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", tls.Certificate{}, err
	}
	root := &x509.Certificate{
		SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour),
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, root, root, &key.PublicKey, key)
	if err != nil {
		return "", tls.Certificate{}, fmt.Errorf("create fixture root: %w", err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{remoteproto.TunnelHost},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		NotBefore: root.NotBefore, NotAfter: root.NotAfter,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, key)
	if err != nil {
		return "", tls.Certificate{}, fmt.Errorf("create fixture leaf: %w", err)
	}
	hash := sha256.Sum256(rootDER)
	return hex.EncodeToString(hash[:]), tls.Certificate{Certificate: [][]byte{leafDER, rootDER}, PrivateKey: key}, nil
}
