package remotehost

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	// A computer signs in as soon as it connects, so these limits leave space for many devices that connect together.
	maxWaitingTunnels       = 256
	maxWaitingSourceTunnels = 16
	// tunnelSignInLimit covers a slow phone, which connects first and then waits up to 45 seconds for its grant and
	// 20 seconds for the mint.
	tunnelSignInLimit       = 70 * time.Second
	maxTunnelAuthFailures   = 60
	tunnelAuthFailureWindow = time.Minute

	connectingIPHeader = "CF-Connecting-IP"
)

// tunnelGuard limits what the callers of one listener can use before they sign in.
type tunnelGuard struct {
	failures *AuthFailureLimiter

	mu      sync.Mutex
	waiting int
	sources map[string]int
}

func newTunnelGuard(now func() time.Time) *tunnelGuard {
	return &tunnelGuard{
		failures: NewAuthFailureLimiter(maxTunnelAuthFailures, tunnelAuthFailureWindow, now),
		sources:  make(map[string]int),
	}
}

// admit gives a place to a new tunnel. It returns nil when too many tunnels wait for a sign-in. The source is empty
// when the listener cannot see the caller, and such a tunnel counts only against the total.
func (g *tunnelGuard) admit(source string) *tunnelLifetime {
	if g.failures.Blocked(source) {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.waiting >= maxWaitingTunnels || (source != "" && g.sources[source] >= maxWaitingSourceTunnels) {
		return nil
	}
	g.waiting++
	if source != "" {
		g.sources[source]++
	}
	return &tunnelLifetime{source: source, guard: g, leave: sync.OnceFunc(func() { g.leave(source) })}
}

func (g *tunnelGuard) leave(source string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waiting--
	if source == "" {
		return
	}
	g.sources[source]--
	if g.sources[source] <= 0 {
		delete(g.sources, source)
	}
}

// tunnelLifetime is the sign-in state of one tunnel. The tunnel keeps a place of its guard until it signs in or ends.
type tunnelLifetime struct {
	source   string
	guard    *tunnelGuard
	leave    func()
	signedIn atomic.Bool
}

func tunnelFromContext(ctx context.Context) *tunnelLifetime {
	tunnel, ok := ctx.Value(tunnelLifetimeKey{}).(*tunnelLifetime)
	if !ok {
		return nil
	}
	return tunnel
}

// refusal stops the sign-in attempts of a source that failed too often. A tunnel that signed in is exempt.
func (t *tunnelLifetime) refusal() error {
	if t != nil && !t.signedIn.Load() && t.guard.failures.Blocked(t.source) {
		return ErrTunnelLimit
	}
	return nil
}

// record applies the result of a mint or of an authentication to the limits of the tunnel.
func (t *tunnelLifetime) record(err error) {
	switch {
	case t == nil || t.signedIn.Load():
	case err == nil:
		t.signedIn.Store(true)
		t.leave()
		t.guard.failures.Success(t.source)
	case invalidSignIn(err):
		t.guard.failures.Failure(t.source, t.source == "")
	}
}

// invalidSignIn reports credentials that no device of the account sends. An expired session, a pending approval or a
// plan limit is not one of them.
func invalidSignIn(err error) bool {
	return slices.ContainsFunc([]error{
		ErrSessionInvalid, ErrRouteMismatch, ErrGrantReplay, errInvalidMint,
		remoteproto.ErrDPoPInvalid, remoteproto.ErrDPoPReplayed, remoteproto.ErrGrantInvalid,
		remoteproto.ErrGrantBindingMissing, remoteproto.ErrGrantSignatureInvalid,
	}, func(target error) bool { return errors.Is(err, target) })
}

// tunnelSource names the network source of a tunnel. A loopback peer is an SSH forward or a local proxy, which hides
// the caller, so its source is empty. The connector of the hosted route adds the address of the caller.
func tunnelSource(kind Listener, req *http.Request) string {
	if kind == ListenerHosted {
		address, err := netip.ParseAddr(req.Header.Get(connectingIPHeader))
		if err != nil {
			return ""
		}
		if address = address.Unmap(); address.Is4() {
			return address.String()
		}
		// One IPv6 customer can use every address of a /64 network.
		network, err := address.Prefix(64)
		if err != nil {
			return ""
		}
		return network.String()
	}
	peer, err := netip.ParseAddrPort(req.RemoteAddr)
	if err != nil || peer.Addr().Unmap().IsLoopback() {
		return ""
	}
	return peer.Addr().Unmap().String()
}
