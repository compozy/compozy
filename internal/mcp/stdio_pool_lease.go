package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

const (
	minStdioDiscoveryResponseBudget = 3 * time.Second
	// stdioPingTimeout limits the check that separates a slow tool from a server that stopped.
	stdioPingTimeout = 3 * time.Second
)

var (
	errStdioResponseDeadline = errors.New("mcp: stdio server response deadline exceeded")
	errStdioCallSlotsBusy    = errors.New("mcp: every call slot of the stdio server is in use")
)

type stdioExchangeOutcome uint8

const (
	stdioExchangeUnobserved stdioExchangeOutcome = iota
	stdioExchangeSucceeded
	stdioExchangeTimedOut
)

type stdioLease struct {
	pool    *StdioSessionPool
	session *stdioSession
	// call reports a lease that holds one of the call slots of the child.
	call bool
	once sync.Once
}

// acquire returns a live session for spec, launching it at most once for concurrent callers.
// The launch runs on the pool lifetime, so a caller deadline never aborts a slow first start.
// A tool call waits at most callWait for a call slot. Discovery passes zero and takes no slot,
// because tool calls can hold every slot for a long time.
func (p *StdioSessionPool) acquire(
	ctx context.Context, spec mcpStdioSpec, callWait time.Duration,
) (*stdioLease, error) {
	session, err := p.sessionFor(spec)
	if err != nil {
		return nil, err
	}
	select {
	case <-session.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if session.err != nil {
		return nil, session.err
	}
	lease := &stdioLease{pool: p, session: session, call: callWait > 0}
	if lease.call {
		if err := session.takeCallSlot(ctx, callWait); err != nil {
			return nil, err
		}
	}
	p.mu.Lock()
	if session.retiring || session.terminated {
		p.mu.Unlock()
		lease.returnCallSlot()
		return nil, stdioUnavailableError("mcp stdio server session ended; retry the request", nil)
	}
	session.inFlight++
	session.lastUsed = p.cfg.now()
	p.mu.Unlock()
	return lease, nil
}

func (s *stdioSession) takeCallSlot(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return mcpTimeoutError("", fmt.Sprintf(
			"MCP server %q is busy: all %d call slots were in use for %s. The tool call did not start. "+
				"Try again later, or raise [mcp.stdio].max_concurrent_calls.",
			s.slot.target.ServerName, cap(s.sem), wait,
		), fmt.Errorf("%w: %w", toolspkg.ErrToolTimedOut, errStdioCallSlotsBusy))
	}
}

func (l *stdioLease) returnCallSlot() {
	if l.call {
		<-l.session.sem
	}
}

func (l *stdioLease) release(outcome stdioExchangeOutcome) {
	if l == nil {
		return
	}
	l.once.Do(func() {
		if outcome == stdioExchangeTimedOut && !l.call && len(l.session.sem) > 0 {
			// A server that works on a tool call can be too busy to list its tools.
			outcome = stdioExchangeUnobserved
		}
		l.pool.releaseSession(l.session, outcome)
		l.returnCallSlot()
	})
}

// exchangeContext starts the stdio response timer only after preparation and pool admission.
func exchangeContext(
	ctx context.Context, client *managedMCPClient, responseBudget time.Duration,
) (context.Context, context.CancelFunc) {
	if client.ping == nil || ctx.Err() != nil || responseBudget < minStdioDiscoveryResponseBudget {
		return ctx, func() {}
	}
	return context.WithTimeoutCause(ctx, responseBudget, errStdioResponseDeadline)
}

func (c *managedMCPClient) observeExchange(ctx context.Context, err error) {
	if c.ping == nil {
		return
	}
	switch {
	case err == nil:
		c.exchange = stdioExchangeSucceeded
	case errors.Is(err, context.DeadlineExceeded) && context.Cause(ctx) == errStdioResponseDeadline:
		c.exchange = stdioExchangeTimedOut
	}
}

// observeToolExchange separates a slow tool from a stdio child that stopped. Only a child that also
// does not answer a ping counts as unresponsive. The result reports a child that answered the ping.
func observeToolExchange(ctx context.Context, client *managedMCPClient, err error) bool {
	client.observeExchange(ctx, err)
	if client.ping == nil || err == nil {
		return false
	}
	if _, expired := errors.AsType[*toolCallLimitError](context.Cause(ctx)); !expired {
		return false
	}
	probe, cancel := context.WithTimeout(context.WithoutCancel(ctx), stdioPingTimeout)
	defer cancel()
	pingErr := client.ping(probe)
	if _, answered := errors.AsType[*jsonrpc.Error](pingErr); pingErr == nil || answered {
		client.exchange = stdioExchangeSucceeded
		return true
	}
	client.exchange = stdioExchangeTimedOut
	return false
}
