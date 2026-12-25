package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// stdioStableUptime is how long a child must live before its exit stops escalating backoff.
	stdioStableUptime    = time.Minute
	maxStdioReapInterval = 30 * time.Second
	minStdioReapInterval = 10 * time.Millisecond
	// minStdioSlotRetention keeps an unused target's negotiated protocol (for cache-first discovery),
	// backoff history, and last stderr well past the idle close of its child.
	minStdioSlotRetention    = time.Hour
	stdioSlotRetentionFactor = 6
)

// run owns one child from launch to the release of its home.
func (p *StdioSessionPool) run(session *stdioSession, spec mcpStdioSpec) {
	defer p.childEnded(session, spec)
	launch, err := newMCPStdioProcess(p.processCtx, spec, p.layout, session.stderr)
	if err != nil {
		p.finishConnect(session, nil, err)
		return
	}
	connectCtx, cancel := context.WithTimeout(p.connectCtx, p.cfg.ConnectTimeout)
	client, err := connectMCPClientWithCatalogChanges(
		connectCtx, &mcpsdk.CommandTransport{Command: launch.command},
		func(context.Context, *mcpsdk.ToolListChangedRequest) {
			p.mu.Lock()
			if session.slot.current == session {
				p.advanceCatalogRevision(session.slot)
			}
			p.mu.Unlock()
		},
		session.progress.receive,
	)
	startTimedOut := errors.Is(connectCtx.Err(), context.DeadlineExceeded)
	cancel()
	if err != nil {
		if startTimedOut {
			err = stdioStartTimeoutError(spec.target.ServerName, p.cfg.ConnectTimeout)
		}
		// The SDK closes a session whose handshake fails; kill covers a child it never reached.
		if launch.command.Process != nil {
			if killErr := launch.command.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
				err = errors.Join(err, fmt.Errorf("mcp: kill stdio server after failed connect: %w", killErr))
			}
		}
		if cleanupErr := launch.cleanup(); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("mcp: clean up stdio home: %w", cleanupErr))
		}
		p.finishConnect(session, nil, err)
		return
	}
	p.finishConnect(session, client, nil)
	waitErr := client.Wait()
	closeErr := client.Close()
	cleanupErr := launch.cleanup()
	p.finishSession(session, errors.Join(waitErr, closeErr), cleanupErr)
}

func stdioStartTimeoutError(server string, limit time.Duration) error {
	return mcpTimeoutError("", fmt.Sprintf(
		"MCP server %q did not finish its start in %s. "+
			"If the server needs more time, raise [mcp.stdio].connect_timeout.", server, limit,
	), toolspkg.ErrToolTimedOut)
}

func (p *StdioSessionPool) finishConnect(session *stdioSession, client *mcpsdk.ClientSession, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := session.slot
	if err != nil {
		session.err = withStdioStderr(err, session.stderr)
		session.terminated = true
		if slot.current == session {
			slot.current = nil
		}
		slot.lastStderr = session.stderr
		if !session.retiring {
			p.recordFailureLocked(slot, session.digest, session.err)
		}
		close(session.ready)
		return
	}
	session.session = client
	session.catalogPush = supportsToolListChanges(client)
	session.lastUsed = p.cfg.now()
	slot.protocolDigest = session.digest
	slot.protocol = negotiatedProtocolVersion(client)
	close(session.ready)
	if session.retiring && session.inFlight == 0 {
		p.closeSessionLocked(session)
	}
}

func (p *StdioSessionPool) finishSession(session *stdioSession, exitErr error, cleanupErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := session.slot
	session.terminated = true
	if slot.current == session {
		slot.current = nil
		if session.catalogPush {
			p.advanceCatalogRevision(slot)
		}
	}
	slot.lastStderr = session.stderr
	if cleanupErr != nil {
		p.loggerFor(slot).Warn("mcp: remove stdio server home", "error", redactMCPDiagnosticString(cleanupErr.Error()))
	}
	if session.retiring {
		return
	}
	if p.cfg.now().Sub(session.startedAt) >= stdioStableUptime {
		slot.failures = 0
	}
	cause := errors.New("mcp stdio server exited unexpectedly")
	if exitErr != nil {
		cause = fmt.Errorf("mcp stdio server exited unexpectedly: %w", exitErr)
	}
	p.recordFailureLocked(slot, session.digest, withStdioStderr(cause, session.stderr))
}

func (p *StdioSessionPool) recordFailureLocked(slot *stdioSlot, digest string, err error) {
	slot.failures++
	slot.failedDigest = digest
	delay := p.cfg.backoffInitial << min(slot.failures-1, 16)
	if delay <= 0 || delay > p.cfg.backoffMax {
		delay = p.cfg.backoffMax
	}
	slot.retryAt = p.cfg.now().Add(delay)
	slot.lastErr = redactMCPDiagnosticString(err.Error())
	p.loggerFor(slot).Warn(
		"mcp: stdio server failed; backing off",
		"failures", slot.failures,
		"retry_in", delay.String(),
		"error", slot.lastErr,
	)
}

// withStdioStderr annotates a launch failure with the child's redacted stderr tail.
func withStdioStderr(err error, stderr *stdioStderrRing) error {
	tail := stderr.Tail()
	if tail == "" {
		return err
	}
	return fmt.Errorf("%w; stderr: %s", err, tail)
}

// advanceCatalogRevision is called with the pool locked; deleting a slot never reuses its revision.
func (p *StdioSessionPool) advanceCatalogRevision(slot *stdioSlot) {
	p.catalogSequence++
	slot.catalogRevision = p.catalogSequence
}

func (p *StdioSessionPool) catalogRevision(spec mcpStdioSpec) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if slot := p.slots[spec.slot]; slot != nil {
		return slot.catalogRevision
	}
	return 0
}

// retainCatalog keeps notification-capable children alive while a consented reader needs them.
func (p *StdioSessionPool) retainCatalog(active map[stdioCatalogBinding]struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for binding := range p.catalogSlots {
		if _, retained := active[binding]; retained {
			continue
		}
		if slot := p.slots[binding.slot]; slot != nil && slot.current != nil &&
			slot.current.catalogPush && slot.current.digest == binding.digest {
			p.retireLocked(slot.current)
		}
	}
	p.catalogSlots = active
}

type stdioCatalogBinding struct{ slot, digest string }

func (p *StdioSessionPool) catalogSubscribed(spec mcpStdioSpec) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := p.slots[spec.slot]
	_, retained := p.catalogSlots[stdioCatalogBinding{spec.slot, spec.digest}]
	return retained && slot != nil && slot.current != nil &&
		slot.current.digest == spec.digest && slot.current.catalogPush
}

func (p *StdioSessionPool) reapIdle() {
	interval := min(max(p.cfg.IdleTimeout/4, minStdioReapInterval), maxStdioReapInterval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopReaper:
			return
		case <-ticker.C:
			p.reapIdleOnce()
		}
	}
}

func (p *StdioSessionPool) reapIdleOnce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	now := p.cfg.now()
	retention := max(stdioSlotRetentionFactor*p.cfg.IdleTimeout, minStdioSlotRetention)
	for key, slot := range p.slots {
		current := slot.current
		if current != nil && current.session != nil && current.inFlight == 0 &&
			now.Sub(current.lastUsed) >= p.cfg.IdleTimeout {
			_, retained := p.catalogSlots[stdioCatalogBinding{key, current.digest}]
			if !retained || !current.catalogPush {
				p.retireLocked(current)
			}
		}
		if slot.current == nil && slot.children == 0 && !now.Before(slot.retryAt) &&
			now.Sub(slot.lastSeen) >= retention {
			slot.releaseSecretProtection()
			delete(p.slots, key)
		}
	}
}
