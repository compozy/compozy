// Package mobilebridge is the gomobile API of the CompozyOS phone app transport.
//
// It opens the controller tunnel to each computer through internal/remoteclient: an outer descriptor
// fetch and WebSocket upgrade, inner TLS pinned to the computer root, and yamux. It mints remote
// credentials with a cloud grant and a DPoP proof from the device key, and serves unary requests and
// SSE streams with Last-Event-ID resume. The exported API uses gomobile-compatible types only.
//
// Every error is an *Error whose message is "<code>: <message>".
package mobilebridge

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	dialTimeout   = 10 * time.Second
	headerTimeout = 2 * time.Minute
	// tunnelIOTimeout equals the yamux default that the remote host uses. The controller default is
	// too short for an image upload on a slow cellular uplink.
	tunnelIOTimeout = 10 * time.Second
	// drainLimit is the time that a write has to finish after Suspend. iOS gives an app about 30 s.
	drainLimit = 20 * time.Second
	// drainLinger keeps AwaitDrain for the call that the app makes with the last result, such as the
	// first prompt of a new session.
	drainLinger = time.Second
)

var pinPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// GrantSource is implemented in native code with the cloud token store.
// Grant calls POST /v1/computers/{id}/grants and returns the grant token.
// A failure returns an error whose message is "<cloud_code>: <message>".
type GrantSource interface {
	Grant(computerID string) (string, error)
}

// Client holds per-computer tunnels and credentials. It is safe for concurrent use.
type Client struct {
	signer      Signer
	grants      GrantSource
	dialer      remoteclient.Dialer
	now         func() time.Time
	drainLimit  time.Duration
	drainLinger time.Duration

	mu        sync.Mutex
	adapter   *signerAdapter
	gen       uint64 // changes on Forget
	suspended bool
	drain     *drain          // the time that writes have after Suspend, or nil
	calls     int             // app calls in progress on every computer
	idle      chan struct{}   // closed when calls becomes 0
	changed   chan struct{}   // closed and replaced when suspended changes
	life      context.Context // ends on Forget; parent of every computer and stream context
	end       context.CancelFunc
	computers map[string]*computer
	streams   map[*Stream]struct{}
}

// drain is one period after Suspend in which the writes in progress finish.
type drain struct {
	until time.Time // wall clock: the process clock stops while the system freezes the app
	timer *time.Timer
}

// NewClient wraps signer in a crypto.Signer adapter that converts r||s to ASN.1 DER,
// so remoteproto.BuildDPoP and BuildTunnelDPoP own htm, htu, aud, ath, iat, and jti.
func NewClient(signer Signer, grants GrantSource) *Client {
	life, end := context.WithCancel(context.Background())
	return &Client{
		signer: signer, grants: grants, now: time.Now,
		dialer: remoteclient.Dialer{
			HTTP: outerClient(), Now: time.Now,
			DialTimeout: dialTimeout, HeaderTimeout: headerTimeout, IOTimeout: tunnelIOTimeout,
		},
		drainLimit: drainLimit, drainLinger: drainLinger,
		changed: make(chan struct{}), life: life, end: end,
		computers: map[string]*computer{}, streams: map[*Stream]struct{}{},
	}
}

func outerClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: dialTimeout}).DialContext,
			TLSHandshakeTimeout:   dialTimeout,
			ResponseHeaderTimeout: dialTimeout,
			DisableKeepAlives:     true,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Connect registers the computer route and opens its tunnel and credential.
// origin is https://<name>.compozy.run. Plain http is accepted only for loopback and private
// addresses, which the CI fixture uses; the inner pinned TLS protects every request either way.
// rootPin is the computer's tls_root_sha256.
func (c *Client) Connect(computerID, origin, rootPin string) error {
	target, err := connectTarget(computerID, origin, rootPin)
	if err != nil {
		return err
	}
	c.mu.Lock()
	previous := c.computers[computerID]
	changed := previous == nil || previous.target != target
	if changed {
		c.computers[computerID] = newComputer(c.life, target)
	}
	if changed && previous != nil {
		previous.cancel()
	}
	c.mu.Unlock()
	if changed && previous != nil {
		previous.closeTunnel()
	}
	current, err := c.enter(computerID, false)
	if err != nil {
		return err
	}
	defer c.leave(current)
	_, err = c.ensure(current, "")
	return err
}

func connectTarget(computerID, origin, rootPin string) (remoteclient.Target, error) {
	if computerID == "" {
		return remoteclient.Target{}, failure(CodeInvalidRequest, "The computer ID is empty.")
	}
	if !pinPattern.MatchString(rootPin) {
		return remoteclient.Target{}, failure(CodeInvalidRequest, "The root pin is not a SHA-256 hex digest.")
	}
	parsed, err := remoteclient.ParseOrigin(origin)
	if err != nil || (parsed.Scheme != "https" && !localHost(parsed.Hostname())) {
		return remoteclient.Target{}, failure(CodeInvalidOrigin, "The computer address is not a valid origin.")
	}
	return remoteclient.Target{
		ComputerID: remoteproto.ComputerID(computerID), Origin: parsed.String(), RootPin: rootPin,
	}, nil
}

func localHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// Suspend stops the work of a visible app (app background). Credentials stay.
// A read in progress fails with code "suspended". Open streams wait for Resume and continue with their
// Last-Event-ID. A write in progress, such as a prompt or an approval, has drainLimit to finish. Then it
// also fails with "suspended". The tunnel of a computer closes after its last call.
// A new call while suspended opens a tunnel for itself only. It does not start the streams again.
func (c *Client) Suspend() {
	c.mu.Lock()
	c.setSuspendedLocked(true)
	if c.drain == nil {
		started := &drain{until: c.wallClock().Add(c.drainLimit)}
		started.timer = time.AfterFunc(c.drainLimit, func() { c.expire(started) })
		c.drain = started
	}
	tunnels := make([]*remoteclient.Tunnel, 0, len(c.computers))
	for _, current := range c.computers {
		current.reads.renew(c.life)
		if current.calls == 0 {
			// Detach the tunnel under the lock, so this Suspend never closes a tunnel that a later call opens.
			tunnels = append(tunnels, current.tunnel.Swap(nil))
		}
	}
	c.mu.Unlock()
	closeTunnels(tunnels)
}

// Resume leaves the suspended state (app foreground). Open streams reconnect, and a write that still runs
// continues without a limit.
func (c *Client) Resume() {
	c.mu.Lock()
	var tunnels []*remoteclient.Tunnel
	if c.drain != nil && !c.wallClock().Before(c.drain.until) {
		// The system froze the app before the timer ran, so the connections of the calls are dead.
		tunnels = c.expireLocked()
	}
	c.stopDrainLocked()
	c.setSuspendedLocked(false)
	c.mu.Unlock()
	closeTunnels(tunnels)
}

// AwaitDrain blocks after Suspend until the calls in progress are complete. iOS holds its background time
// for that long. It returns at the end of the drain, and at once when the client is not suspended.
func (c *Client) AwaitDrain() {
	for {
		c.mu.Lock()
		draining, calls, idle, changed := c.drain != nil, c.calls, c.idle, c.changed
		c.mu.Unlock()
		if !draining {
			return
		}
		if calls > 0 {
			select {
			case <-idle:
			case <-changed:
			}
			continue
		}
		linger := time.NewTimer(c.drainLinger)
		select {
		case <-linger.C:
		case <-changed:
			linger.Stop()
		}
		if !c.busy() {
			return
		}
	}
}

func (c *Client) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls > 0
}

// wallClock returns the time without the process clock, which stops while the system freezes the app.
func (c *Client) wallClock() time.Time { return c.now().Round(0) }

// expire ends the calls that outlive the drain. A drain that Resume or Forget stopped has no effect.
func (c *Client) expire(expired *drain) {
	c.mu.Lock()
	if c.drain != expired {
		c.mu.Unlock()
		return
	}
	tunnels := c.expireLocked()
	c.mu.Unlock()
	closeTunnels(tunnels)
}

// expireLocked ends every call and returns the tunnels that the caller closes without Client.mu.
func (c *Client) expireLocked() []*remoteclient.Tunnel {
	c.stopDrainLocked()
	tunnels := make([]*remoteclient.Tunnel, 0, len(c.computers))
	for _, current := range c.computers {
		current.reads.renew(c.life)
		current.writes.renew(c.life)
		tunnels = append(tunnels, current.tunnel.Swap(nil))
	}
	return tunnels
}

func (c *Client) stopDrainLocked() {
	if c.drain != nil {
		c.drain.timer.Stop()
		c.drain = nil
	}
}

// closeTunnels closes each tunnel. A nil entry is a computer without a tunnel.
func closeTunnels(tunnels []*remoteclient.Tunnel) {
	for _, tunnel := range tunnels {
		if tunnel != nil {
			tunnel.Close()
		}
	}
}

func (c *Client) setSuspendedLocked(suspended bool) {
	if c.suspended == suspended {
		return
	}
	c.suspended = suspended
	close(c.changed)
	c.changed = make(chan struct{})
}

// phase reports whether the client is suspended and returns a channel that closes when that changes.
func (c *Client) phase() (bool, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.suspended, c.changed
}

// waitResumed blocks while the client is suspended.
func (c *Client) waitResumed(ctx context.Context) error {
	for {
		suspended, changed := c.phase()
		if !suspended {
			return ctx.Err()
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Forget drops tunnels and credentials for every computer (sign-out, account switch) and closes
// every stream. Completions that started before Forget are discarded with code "forgotten".
func (c *Client) Forget() {
	c.mu.Lock()
	// Each stream reads its stop reason when life ends, so set the reasons first.
	for stream := range c.streams {
		stream.reason.CompareAndSwap(nil, errForgotten())
	}
	computers := c.computers
	c.gen++
	c.computers = map[string]*computer{}
	c.streams = map[*Stream]struct{}{}
	c.adapter = nil
	c.end()
	c.life, c.end = context.WithCancel(context.Background())
	c.stopDrainLocked()
	c.setSuspendedLocked(false)
	c.mu.Unlock()
	for _, current := range computers {
		current.closeTunnel()
	}
}

func (c *Client) forgotten(gen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen != gen
}
