package acp

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
)

var (
	ErrIngestSaturated = errors.New("acp: prompt ingestion capacity exhausted")
	ErrIngestClosed    = errors.New("acp: prompt ingestion is closed")
)

const (
	defaultIngestCapacity = 1024
	defaultIngestMaxBytes = 8 << 20
	maxIngestTextBytes    = 4096
)

// IngestStats describes accepted pre-append work, including coalesced chunks.
type IngestStats struct {
	Depth     int    `json:"depth"`
	Bytes     int    `json:"bytes"`
	Coalesced uint64 `json:"coalesced"`
}

// IngestGate accepts bounded, lossless work without waiting for its consumer.
// Close retains accepted events for Next, then returns the closing error.
type IngestGate struct {
	mu        sync.Mutex
	queue     []*ingestEntry
	head      int
	depth     int
	bytes     int
	maxBytes  int
	coalesced uint64
	closed    bool
	reason    error
	// terminal is a reserved slot for the event that ends the turn. It is
	// delivered only after every event already admitted to the ring, and it is
	// not rejected when the bounded ring is full while the gate is open, so
	// saturation alone cannot replace the intended Done/terminal-error with a
	// transport failure. If an earlier event already failed and closed the
	// gate, terminal admission is rejected and the stored failure still wins.
	terminal *ingestEntry
	changed  chan struct{}
	done     chan struct{}
}

type ingestEntry struct {
	event  AgentEvent
	text   strings.Builder
	rawKey string
	bytes  int
}

func NewIngestGate(capacity, maxBytes int) *IngestGate {
	if capacity <= 0 {
		capacity = defaultIngestCapacity
	}
	if maxBytes <= 0 {
		maxBytes = defaultIngestMaxBytes
	}
	return &IngestGate{
		queue:    make([]*ingestEntry, capacity),
		maxBytes: maxBytes,
		changed:  make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
}

func (g *IngestGate) Admit(event AgentEvent) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrIngestClosed
	}
	key, mergeable := ingestTextKey(event)
	if g.depth > 0 && mergeable {
		tail := g.queue[(g.head+g.depth-1)%len(g.queue)]
		if tail.text.Len()+len(event.Text) <= maxIngestTextBytes &&
			tail.rawKey == key && equivalentIngestText(tail.event, event) {
			if len(event.Text) > g.maxBytes-g.bytes {
				return ErrIngestSaturated
			}
			tail.text.WriteString(event.Text)
			tail.bytes += len(event.Text)
			g.bytes += len(event.Text)
			g.coalesced++
			return nil
		}
	}
	cost := ingestEventBytes(event)
	if g.depth == len(g.queue) || cost > g.maxBytes-g.bytes {
		return ErrIngestSaturated
	}
	entry := &ingestEntry{event: event, rawKey: key, bytes: cost}
	entry.text.WriteString(event.Text)
	g.queue[(g.head+g.depth)%len(g.queue)] = entry
	g.depth++
	g.bytes += cost
	g.signal()
	return nil
}

// AdmitTerminal reserves the turn-ending event in a slot outside the bounded
// ring. It is always accepted while the gate is open, even when normal
// admission is saturated, and Next returns it after the ring drains so it
// remains the last delivered event. Terminal events are not coalesced or
// bounded by the aggregate byte budget. A repeated terminal admission keeps
// the latest event, which is the authoritative end of the turn.
func (g *IngestGate) AdmitTerminal(event AgentEvent) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrIngestClosed
	}
	entry := &ingestEntry{event: event, bytes: ingestEventBytes(event)}
	entry.text.WriteString(event.Text)
	g.terminal = entry
	g.signal()
	return nil
}

// isTerminalIngestEvent reports whether an event ends the turn and therefore
// must keep its terminal position. Done is always terminal; an Error is
// terminal only when it carries a classified Failure (a bare build/diagnostic
// error that does not end the stream stays on the normal bounded path).
func isTerminalIngestEvent(event AgentEvent) bool {
	return event.Type == EventTypeDone || (event.Type == EventTypeError && event.Failure != nil)
}

// Next drains accepted work in order. Its wait is exclusively consumer-owned.
func (g *IngestGate) Next(ctx context.Context) (AgentEvent, error) {
	for {
		g.mu.Lock()
		if g.depth > 0 {
			entry := g.queue[g.head]
			g.queue[g.head] = nil
			g.head = (g.head + 1) % len(g.queue)
			g.depth--
			g.bytes -= entry.bytes
			g.mu.Unlock()
			return materializeIngestText(entry)
		}
		if g.terminal != nil {
			entry := g.terminal
			g.terminal = nil
			g.mu.Unlock()
			return materializeIngestText(entry)
		}
		closed, reason := g.closed, g.reason
		g.mu.Unlock()
		if closed {
			if reason == nil {
				reason = io.EOF
			}
			return AgentEvent{}, reason
		}
		select {
		case <-ctx.Done():
			return AgentEvent{}, ctx.Err()
		case <-g.changed:
		case <-g.done:
		}
	}
}

func (g *IngestGate) Close(reason error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.closed, g.reason = true, reason
	close(g.done)
}

func (g *IngestGate) Stats() IngestStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return IngestStats{Depth: g.depth, Bytes: g.bytes, Coalesced: g.coalesced}
}

func (g *IngestGate) signal() {
	select {
	case g.changed <- struct{}{}:
	default:
	}
}
