package mobilebridge

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/remoteclient"
)

const (
	mintTimeout = 20 * time.Second
	// grantTimeout bounds one native Grant call, which includes a cloud token refresh.
	grantTimeout = 45 * time.Second
	// renewLead re-mints a credential that expires within this window before the next call.
	renewLead = 30 * time.Second
)

// computer is one registered route with its tunnel and credential.
type computer struct {
	target remoteclient.Target
	tunnel atomic.Pointer[remoteclient.Tunnel]

	// Client.mu guards reads, writes, and calls. Each span bounds the dial, the mint, and the request of
	// its calls. Both end when the client forgets or replaces the computer.
	reads  span // requests that change nothing, and streams; ends on Suspend
	writes span // every other request; ends when the drain after Suspend expires
	calls  int  // app calls in progress; a stream does not count

	// connect is a one-slot semaphore for dial and mint. It guards credential, expiresAt, and fault.
	connect    chan struct{}
	credential string
	expiresAt  time.Time
	fault      *Error
	faults     atomic.Uint64
}

// span is a context that the client can end and start again.
type span struct {
	ctx context.Context
	end context.CancelFunc
}

func newSpan(life context.Context) span {
	ctx, end := context.WithCancel(life)
	return span{ctx: ctx, end: end}
}

// renew ends the work of the span and starts a new one. The caller holds Client.mu.
func (s *span) renew(life context.Context) {
	s.end()
	*s = newSpan(life)
}

// scope is the state of one call: the computer and the context that Suspend or Forget ends.
type scope struct {
	id      string
	current *computer
	ctx     context.Context
	gen     uint64
}

// lease is one snapshot of a ready tunnel and credential.
type lease struct {
	scope

	tunnel     *remoteclient.Tunnel
	credential string
	signer     *signerAdapter
}

func newComputer(life context.Context, target remoteclient.Target) *computer {
	return &computer{
		target: target, reads: newSpan(life), writes: newSpan(life), connect: make(chan struct{}, 1),
	}
}

// cancel ends every call. The caller holds Client.mu.
func (m *computer) cancel() {
	m.reads.end()
	m.writes.end()
}

func (m *computer) closeTunnel() {
	if tunnel := m.tunnel.Swap(nil); tunnel != nil {
		tunnel.Close()
	}
}

// fail records err for the calls that already wait on connect. The caller holds connect.
func (m *computer) fail(err *Error) *Error {
	m.fault = err
	m.faults.Add(1)
	return err
}

// enter starts one call from the app and returns its scope. The caller must call leave. The client can be
// suspended: a tap on a notification reads its session before the app is active.
func (c *Client) enter(computerID string, write bool) (scope, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.computers[computerID]
	if current == nil {
		return scope{}, errNotConnected()
	}
	if c.calls == 0 {
		c.idle = make(chan struct{})
	}
	c.calls++
	current.calls++
	work := current.reads
	if write {
		work = current.writes
	}
	return scope{id: computerID, current: current, ctx: work.ctx, gen: c.gen}, nil
}

// leave ends a call that enter started. The last call of a computer closes the tunnel in the background.
func (c *Client) leave(s scope) {
	c.mu.Lock()
	c.calls--
	s.current.calls--
	if c.calls == 0 {
		close(c.idle)
	}
	var tunnel *remoteclient.Tunnel
	if c.suspended && s.current.calls == 0 {
		tunnel = s.current.tunnel.Swap(nil)
	}
	c.mu.Unlock()
	if tunnel != nil {
		tunnel.Close()
	}
}

// attach returns the scope for one attempt of a stream. It refuses while the client is suspended.
func (c *Client) attach(computerID string) (scope, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.computers[computerID]
	switch {
	case current == nil:
		return scope{}, errNotConnected()
	case c.suspended:
		return scope{}, errSuspended()
	default:
		return scope{id: computerID, current: current, ctx: current.reads.ctx, gen: c.gen}, nil
	}
}

// interrupted returns why the scope ended, or nil while it is live.
func (c *Client) interrupted(s scope) *Error {
	if s.ctx.Err() == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.gen != s.gen:
		return errForgotten()
	case c.computers[s.id] != s.current:
		return failure(CodeRequestFailed, "The computer address changed during the call.")
	default:
		return errSuspended()
	}
}

// adopt stores a new tunnel while the scope is live, so Suspend and Forget always see it.
func (c *Client) adopt(s scope, tunnel *remoteclient.Tunnel) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.current.tunnel.Store(tunnel)
	return true
}

// signerFor returns the signer adapter of the generation. It calls native code without Client.mu,
// and a call that started before Forget never caches the old public key.
func (c *Client) signerFor(gen uint64) (*signerAdapter, error) {
	c.mu.Lock()
	cached := c.adapter
	c.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	adapter, err := newSignerAdapter(c.signer)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen == gen && c.adapter == nil {
		c.adapter = adapter
	}
	return adapter, nil
}

// ensure returns a ready tunnel and credential. It re-mints when the credential is missing, equals
// staleCredential, or expires within renewLead.
func (c *Client) ensure(s scope, staleCredential string) (lease, error) {
	signer, err := c.signerFor(s.gen)
	if err != nil {
		return lease{}, err
	}
	current := s.current
	faults := current.faults.Load()
	select {
	case current.connect <- struct{}{}:
		defer func() { <-current.connect }()
	case <-s.ctx.Done():
	}
	if stopped := c.interrupted(s); stopped != nil {
		return lease{}, stopped
	}
	if current.fault != nil && current.faults.Load() != faults {
		// The attempt that this call waited for failed. A second dial would only add its timeout.
		return lease{}, current.fault
	}
	tunnel, failed := c.connect(s, staleCredential, signer)
	if stopped := c.interrupted(s); stopped != nil {
		return lease{}, stopped
	}
	if failed != nil {
		return lease{}, current.fail(failed)
	}
	current.fault = nil
	return lease{scope: s, tunnel: tunnel, credential: current.credential, signer: signer}, nil
}

// connect dials and mints as needed. The caller holds s.current.connect.
func (c *Client) connect(s scope, staleCredential string, signer *signerAdapter) (*remoteclient.Tunnel, *Error) {
	current := s.current
	tunnel := current.tunnel.Load()
	if tunnel.IsClosed() {
		current.closeTunnel()
		dialed, failed := c.dial(s)
		if failed != nil {
			return nil, failed
		}
		tunnel = dialed
	}
	if current.credential != "" && current.credential != staleCredential &&
		c.now().Add(renewLead).Before(current.expiresAt) {
		return tunnel, nil
	}
	grant, failed := c.grant(s.ctx, s.id)
	if failed != nil {
		return nil, failed
	}
	ctx, cancel := context.WithTimeout(s.ctx, mintTimeout)
	defer cancel()
	session, err := tunnel.Mint(ctx, grant, signer)
	if err != nil {
		return nil, classify(err)
	}
	current.credential, current.expiresAt = session.Credential, time.Unix(session.ExpiresAt, 0)
	return tunnel, nil
}

// dial opens the tunnel of the computer. The scope bounds the dial and not the tunnel, because a write can
// use the tunnel that a read opened. The client closes the tunnel that it adopts.
func (c *Client) dial(s scope) (*remoteclient.Tunnel, *Error) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(s.ctx))
	release := context.AfterFunc(s.ctx, cancel)
	tunnel, err := c.dialer.Dial(ctx, s.current.target)
	release()
	if err != nil {
		cancel()
		return nil, classify(err)
	}
	if !c.adopt(s, tunnel) {
		cancel()
		tunnel.Close()
		return nil, errSuspended()
	}
	return tunnel, nil
}

// grant asks native code for a grant. Native code cannot be canceled, so the call runs on its own
// goroutine and grant stops the wait when ctx ends.
func (c *Client) grant(ctx context.Context, computerID string) (string, *Error) {
	if c.grants == nil {
		return "", failure(CodeGrantUnavailable, "The grant source is missing.")
	}
	type answer struct {
		token string
		err   error
	}
	ctx, cancel := context.WithTimeout(ctx, grantTimeout)
	defer cancel()
	done := make(chan answer, 1)
	go func() {
		token, err := c.grants.Grant(computerID)
		done <- answer{token, err}
	}()
	select {
	case got := <-done:
		switch {
		case got.err != nil:
			return "", grantFailure(got.err)
		case got.token == "":
			return "", failure(CodeGrantUnavailable, "The cloud returned an empty grant.")
		default:
			return got.token, nil
		}
	case <-ctx.Done():
		return "", failure(CodeGrantUnavailable, "The cloud did not return a grant in time.")
	}
}
