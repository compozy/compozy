package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// RemoteSessionPool keeps one MCP session for each pair of a remote server and a CompozyOS session, so the
// server keeps its state between two tool calls. A server that gives no session id is not pooled.
type RemoteSessionPool struct {
	idle   time.Duration
	logger *slog.Logger

	mu     sync.Mutex
	slots  map[remoteSessionKey]*remoteSessionSlot
	closed bool
	wg     sync.WaitGroup
}

type remoteSessionKey struct{ target, session string }

// remoteSessionSlot holds the MCP session of one key. The mutex of the pool guards every field except opening.
type remoteSessionSlot struct {
	key remoteSessionKey
	// opening admits one caller, because two MCP sessions for one key would split the state of the server.
	opening chan struct{}
	done    chan struct{}
	// users counts the calls that wait for the session or use it. The idle timer runs without users.
	users     int
	idleSince time.Time
	timer     *time.Timer
	current   *remoteSession
	// stateless is the binding for which the server gave no session id.
	stateless string
	closed    bool
}

type remoteSession struct {
	auth     *remoteAuthorization
	client   *mcpsdk.ClientSession
	progress *toolProgressRouter
	// binding identifies the definition and the credentials with which the session was opened.
	binding string
	calls   int
	retired bool
	end     chan struct{}
}

// remoteSessionLease describes the use of a pooled session by one call.
type remoteSessionLease struct {
	// reused reports a session that an earlier call opened.
	reused bool
	// lost marks a session that cannot serve another call.
	lost bool
}

type remoteCallExchangeKey struct{}

// remoteCallExchange records what happened to the HTTP request of one tool call.
type remoteCallExchange struct {
	sent    atomic.Bool
	refusal atomic.Int64
}

// remoteCallExchangeFrom returns nil when the request does not carry a tool call.
func remoteCallExchangeFrom(request *http.Request) *remoteCallExchange {
	exchange, ok := request.Context().Value(remoteCallExchangeKey{}).(*remoteCallExchange)
	if !ok || request.Method != http.MethodPost {
		return nil
	}
	return exchange
}

func (x *remoteCallExchange) observeRequest() {
	if x != nil {
		x.sent.Store(true)
	}
}

func (x *remoteCallExchange) observeResponse(status int) {
	if x != nil && status >= http.StatusBadRequest {
		x.refusal.Store(int64(status))
	}
}

// observeRemoteSession takes a pooled session that cannot serve another call out of use. It reports whether
// the call can go out again in a new session. That is safe when the server does not know the session of an
// earlier call any more, or when that session failed before the request went out. The tool did not run in
// both cases. Some servers refuse an unknown session with 400 in place of the 404 of the specification.
func (c *managedMCPClient) observeRemoteSession(ctx context.Context, exchange *remoteCallExchange, err error) bool {
	if c.pooled == nil || err == nil {
		return false
	}
	// The SDK also uses this type for a request that failed without damage to the session.
	_, usable := errors.AsType[*jsonrpc.Error](err)
	refusal := exchange.refusal.Load()
	unknown := refusal == http.StatusNotFound || refusal == http.StatusBadRequest
	ended := ctx.Err() != nil
	c.pooled.lost = unknown || (!usable && !ended)
	return c.pooled.reused && !ended && (unknown || (!usable && !exchange.sent.Load()))
}

// remoteSessionBinding identifies the definition and the credentials of an MCP session. A change of one of
// them opens a new session.
func remoteSessionBinding(resolved *ResolvedServer) string {
	hash := sha256.New()
	write := func(value string) {
		_, _ = fmt.Fprintf(hash, "%d:%s", len(value), value)
	}
	write(strings.TrimSpace(resolved.Server.URL))
	write(strings.TrimSpace(resolved.Server.CatalogEntry))
	write(strconv.FormatUint(resolved.credentialEpoch.Generation(), 10))
	write(strconv.FormatBool(resolved.Server.Auth.Enabled()))
	write(strconv.FormatBool(resolved.requireResourceMetadata))
	for _, name := range slices.Sorted(maps.Keys(resolved.requestHeaders)) {
		write(name)
		for _, value := range resolved.requestHeaders[name] {
			write(value)
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// NewRemoteSessionPool constructs a pool that closes a session after idle without a tool call.
func NewRemoteSessionPool(idle time.Duration, logger *slog.Logger) *RemoteSessionPool {
	if idle <= 0 {
		idle = DefaultStdioIdleTimeout
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &RemoteSessionPool{idle: idle, logger: logger, slots: make(map[remoteSessionKey]*remoteSessionSlot)}
}

// acquire returns the MCP session of key and opens it when necessary. The caller closes the client, which
// returns a pooled session to the pool.
func (p *RemoteSessionPool) acquire(
	ctx context.Context,
	key remoteSessionKey,
	binding string,
	auth *remoteAuthorization,
	open func() (*managedMCPClient, error),
) (*managedMCPClient, error) {
	slot := p.enter(key)
	if slot == nil {
		return nil, errors.New("mcp: remote session pool closed")
	}
	client, stateless := p.lease(slot, binding, auth)
	if client == nil && !stateless {
		select {
		case slot.opening <- struct{}{}:
		case <-slot.done:
			p.leave(slot)
			return nil, mcpauth.ErrTokenMutationStale
		case <-ctx.Done():
			p.leave(slot)
			return nil, context.Cause(ctx)
		}
		client, stateless = p.lease(slot, binding, auth)
		if client == nil && !stateless {
			var err error
			if client, err = open(); err == nil {
				unlock, current := auth.epoch.LockCurrent()
				if current {
					client = p.adopt(slot, binding, client, auth)
					unlock()
				} else {
					err = errors.Join(mcpauth.ErrTokenMutationStale, closeMCPClient(client))
					client = nil
				}
			}
			<-slot.opening
			if err != nil || client.pooled == nil {
				p.leave(slot)
			}
			return client, err
		}
		<-slot.opening
	}
	if client != nil {
		return client, nil
	}
	p.leave(slot)
	return open()
}

// enter registers a user of the slot. It returns nil after Close.
func (p *RemoteSessionPool) enter(key remoteSessionKey) *remoteSessionSlot {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	slot := p.slots[key]
	if slot == nil {
		slot = &remoteSessionSlot{key: key, opening: make(chan struct{}, 1), done: make(chan struct{})}
		p.slots[key] = slot
	}
	if slot.timer != nil {
		slot.timer.Stop()
		slot.timer = nil
	}
	slot.users++
	return slot
}

func (p *RemoteSessionPool) leave(slot *remoteSessionSlot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.leaveLocked(slot)
}

func (p *RemoteSessionPool) leaveLocked(slot *remoteSessionSlot) {
	slot.users--
	if slot.users > 0 {
		return
	}
	if slot.closed {
		p.retireLocked(slot)
		return
	}
	slot.idleSince = time.Now()
	slot.timer = time.AfterFunc(p.idle, func() { p.expire(slot) })
}

// expire closes a slot that had no user for the idle limit. A timer that fired late does nothing.
func (p *RemoteSessionPool) expire(slot *remoteSessionSlot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slot.users == 0 && !slot.closed && time.Since(slot.idleSince) >= p.idle {
		p.removeLocked(slot)
	}
}

// lease returns the open session when it has the same binding. It also reports a server without sessions.
func (p *RemoteSessionPool) lease(
	slot *remoteSessionSlot,
	binding string,
	auth *remoteAuthorization,
) (*managedMCPClient, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slot.current == nil || slot.current.binding != binding {
		return nil, slot.stateless == binding
	}
	value := auth.current.Load()
	slot.current.auth.update(value.header, value.revision)
	return p.leaseLocked(slot, true), false
}

func (p *RemoteSessionPool) leaseLocked(slot *remoteSessionSlot, reused bool) *managedMCPClient {
	session := slot.current
	session.calls++
	lease := &remoteSessionLease{reused: reused}
	return &managedMCPClient{
		session: session.client, progress: session.progress, pooled: lease,
		release: func(stdioExchangeOutcome) { p.release(slot, session, lease.lost) },
	}
}

// adopt keeps a new session for the next calls. It replaces a session of an earlier definition or sign-in.
func (p *RemoteSessionPool) adopt(
	slot *remoteSessionSlot, binding string, opened *managedMCPClient, auth *remoteAuthorization,
) *managedMCPClient {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.retireLocked(slot)
	if opened.session.ID() == "" {
		slot.stateless = binding
		return opened
	}
	if p.closed || slot.closed {
		return opened
	}
	session := &remoteSession{
		client: opened.session, progress: opened.progress, binding: binding, end: make(chan struct{}), auth: auth,
	}
	slot.current, slot.stateless = session, ""
	p.wg.Go(func() {
		<-session.end
		if err := session.client.Close(); err != nil {
			p.logger.Debug("mcp: close remote session", "error", redactMCPDiagnosticString(err.Error()))
		}
	})
	return p.leaseLocked(slot, false)
}

func (p *RemoteSessionPool) release(slot *remoteSessionSlot, session *remoteSession, lost bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	session.calls--
	if lost && slot.current == session {
		p.retireLocked(slot)
	} else if session.retired && session.calls == 0 {
		close(session.end)
	}
	p.leaveLocked(slot)
}

// retireLocked takes the session out of the slot. The session closes after its last call.
func (p *RemoteSessionPool) retireLocked(slot *remoteSessionSlot) {
	session := slot.current
	if session == nil {
		return
	}
	slot.current, session.retired = nil, true
	if session.calls == 0 {
		close(session.end)
	}
}

func (p *RemoteSessionPool) removeLocked(slot *remoteSessionSlot) {
	delete(p.slots, slot.key)
	slot.closed = true
	close(slot.done)
	if slot.timer != nil {
		slot.timer.Stop()
	}
	p.retireLocked(slot)
}

// CloseSession closes the MCP sessions of a CompozyOS session that stopped.
func (p *RemoteSessionPool) CloseSession(sessionID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, slot := range p.slots {
		if key.session == sessionID {
			p.removeLocked(slot)
		}
	}
}

// Close closes every session after its last call and waits for that until ctx ends.
func (p *RemoteSessionPool) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	p.closed = true
	for _, slot := range p.slots {
		p.removeLocked(slot)
	}
	p.mu.Unlock()
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("mcp: close remote session pool: %w", ctx.Err())
	}
}
