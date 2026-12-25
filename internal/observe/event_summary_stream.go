package observe

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	// Readers follow the ledger with a poll of one second or more, so this delay adds at most one poll.
	heldTextDelay = time.Second
	// Each usage event repeats the totals of its turn, so a long turn needs only some of them.
	heldUsageDelay          = 10 * time.Second
	heldSummaryWriteTimeout = 5 * time.Second
)

// eventSummaryStreams folds the live stream of each session into a few event summaries. One summary costs a
// durable commit and its index entries, and an agent sends one fragment for each few characters.
type eventSummaryStreams struct {
	mu       sync.Mutex
	sessions map[string]*eventSummaryStream
	closed   bool
}

type eventSummaryStream struct {
	// users counts the current callers. Guarded by eventSummaryStreams.mu.
	users int

	// mu stays locked during a write, so that the ledger keeps the order of the events.
	mu        sync.Mutex
	text      *heldEventSummary
	usage     *heldEventSummary
	toolCalls map[toolCallKey]toolCallProgress
	// closed ends the hold, because nothing may wait for a timer after the session or the daemon stops.
	closed bool
}

// heldEventSummary waits for more of its stream until another event or its timer stores it.
type heldEventSummary struct {
	key   eventStreamKey
	row   store.EventSummary
	text  string
	runes int
	timer *time.Timer
}

// eventStreamKey separates the turns, the subagents, and the owners that one summary must not mix.
type eventStreamKey struct {
	eventType        string
	turnID           string
	parentToolCallID string
	snapshot         observedSession
	correlation      store.EventCorrelation
	leaseUntil       time.Time
}

type toolCallKey struct {
	turnID string
	callID string
}

type toolCallProgress struct {
	status string
	title  string
}

func newEventStreamKey(snapshot observedSession, event acp.AgentEvent, row store.EventSummary) eventStreamKey {
	key := eventStreamKey{
		eventType:        row.Type,
		turnID:           strings.TrimSpace(event.TurnID),
		parentToolCallID: event.ParentToolCallID(),
		snapshot:         snapshot,
		correlation:      row.EventCorrelation,
	}
	// Two equal leases have different pointers, so the key compares the time.
	if lease := key.correlation.LeaseUntil; lease != nil {
		key.leaseUntil = *lease
		key.correlation.LeaseUntil = nil
	}
	return key
}

func (s *eventSummaryStreams) acquire(sessionID string) *eventSummaryStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream, ok := s.sessions[sessionID]
	if !ok {
		if s.sessions == nil {
			s.sessions = make(map[string]*eventSummaryStream)
		}
		stream = &eventSummaryStream{closed: s.closed}
		s.sessions[sessionID] = stream
	}
	stream.users++
	return stream
}

// release forgets a stream without callers and without state. The last caller can read the state here, because
// each earlier caller released the stream under the same lock.
func (s *eventSummaryStreams) release(sessionID string, stream *eventSummaryStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream.users--
	if stream.users == 0 && stream.text == nil && stream.usage == nil && len(stream.toolCalls) == 0 {
		delete(s.sessions, sessionID)
	}
}

// shutdown returns the sessions with a live stream. A stream that starts later holds nothing.
func (s *eventSummaryStreams) shutdown() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return slices.Collect(maps.Keys(s.sessions))
}

// takeText returns the joined text, or nothing when the fragments hold only white space.
func (s *eventSummaryStream) takeText() []store.EventSummary {
	held := s.text
	if held == nil {
		return nil
	}
	s.text = nil
	held.timer.Stop()
	held.row.Summary = truncateSummary(held.text)
	if held.row.Summary == "" {
		return nil
	}
	return []store.EventSummary{held.row}
}

func (s *eventSummaryStream) takeUsage(rows []store.EventSummary) []store.EventSummary {
	held := s.usage
	if held == nil {
		return rows
	}
	s.usage = nil
	held.timer.Stop()
	return append(rows, held.row)
}

// repeatsToolCall reports an update that changes neither the status nor the title of a stored tool call. A tool
// sends such an update for each part of its input and its output.
func (s *eventSummaryStream) repeatsToolCall(key toolCallKey, event acp.AgentEvent) bool {
	stored, ok := s.toolCalls[key]
	return ok && stored == stored.with(event)
}

func (s *eventSummaryStream) rememberToolCall(key toolCallKey, event acp.AgentEvent) {
	if key.callID == "" {
		return
	}
	if s.toolCalls == nil {
		s.toolCalls = make(map[toolCallKey]toolCallProgress)
	}
	s.toolCalls[key] = s.toolCalls[key].with(event)
}

func (p toolCallProgress) with(event acp.AgentEvent) toolCallProgress {
	if status := strings.TrimSpace(event.ToolStatus()); status != "" {
		p.status = status
	}
	if title := strings.TrimSpace(event.Title); title != "" {
		p.title = title
	}
	return p
}

// recordEventSummary stores the summary of one event, or holds it while its stream can still extend it.
func (o *Observer) recordEventSummary(
	ctx context.Context,
	snapshot observedSession,
	event acp.AgentEvent,
	row store.EventSummary,
) error {
	stream := o.eventSummaries.acquire(row.SessionID)
	defer o.eventSummaries.release(row.SessionID, stream)
	stream.mu.Lock()
	defer stream.mu.Unlock()

	call := toolCallKey{turnID: strings.TrimSpace(event.TurnID), callID: strings.TrimSpace(event.ToolCallID)}
	switch row.Type {
	case acp.EventTypeAgentMessage, acp.EventTypeThought:
		runes := utf8.RuneCountInString(event.Text)
		if !stream.closed && runes > 0 && runes <= maxSummaryRunes {
			return o.holdText(ctx, stream, newEventStreamKey(snapshot, event, row), row, event.Text, runes)
		}
	case acp.EventTypeUsage:
		if !stream.closed {
			return o.holdUsage(ctx, stream, newEventStreamKey(snapshot, event, row), row)
		}
	case acp.EventTypeToolCall:
		if stream.repeatsToolCall(call, event) {
			return nil
		}
	}

	rows := stream.takeText()
	switch row.Type {
	case acp.EventTypeToolResult:
		delete(stream.toolCalls, call)
	case acp.EventTypeDone, acp.EventTypeError:
		rows = stream.takeUsage(rows)
		clear(stream.toolCalls)
	}
	var err error
	if len(rows) > 0 {
		err = o.writeHeldEventSummaries(ctx, append(rows, row))
	}
	if len(rows) == 0 || err != nil {
		// A failed batch stores nothing, and a held row must not cost the ledger the current event.
		err = errors.Join(err, o.registry.WriteEventSummary(ctx, row))
	}
	if err != nil {
		return err
	}
	if row.Type == acp.EventTypeToolCall {
		stream.rememberToolCall(call, event)
	}
	return nil
}

// holdText joins the fragments of one text. A summary that cannot hold the next fragment is complete, so the
// ledger keeps the full text in the order of the stream.
func (o *Observer) holdText(
	ctx context.Context,
	stream *eventSummaryStream,
	key eventStreamKey,
	row store.EventSummary,
	text string,
	runes int,
) error {
	var complete []store.EventSummary
	if held := stream.text; held == nil || held.key != key || held.runes+runes > maxSummaryRunes {
		complete = stream.takeText()
		stream.text = o.holdEventSummary(key, row, heldTextDelay)
	}
	stream.text.text += text
	stream.text.runes += runes
	stream.text.row.Timestamp = row.Timestamp
	return o.writeHeldEventSummaries(ctx, complete)
}

func (o *Observer) holdUsage(
	ctx context.Context,
	stream *eventSummaryStream,
	key eventStreamKey,
	row store.EventSummary,
) error {
	var complete []store.EventSummary
	if held := stream.usage; held == nil || held.key != key {
		complete = stream.takeUsage(nil)
		stream.usage = o.holdEventSummary(key, row, heldUsageDelay)
	}
	stream.usage.row = row
	return o.writeHeldEventSummaries(ctx, complete)
}

func (o *Observer) holdEventSummary(key eventStreamKey, row store.EventSummary, delay time.Duration) *heldEventSummary {
	held := &heldEventSummary{key: key, row: row}
	sessionID := row.SessionID
	held.timer = time.AfterFunc(delay, func() { o.writeExpiredEventSummary(sessionID, held) })
	return held
}

func (o *Observer) writeExpiredEventSummary(sessionID string, held *heldEventSummary) {
	stream := o.eventSummaries.acquire(sessionID)
	defer o.eventSummaries.release(sessionID, stream)
	stream.mu.Lock()
	defer stream.mu.Unlock()

	// Another event can store the summary between the end of the timer and this lock.
	var rows []store.EventSummary
	switch held {
	case stream.text:
		rows = stream.takeText()
	case stream.usage:
		rows = stream.takeUsage(nil)
	}
	o.logHeldEventSummaryFailure(sessionID, o.writeHeldEventSummaries(context.Background(), rows))
}

// writeHeldEventSummaries stores summaries of earlier events, so the end of the current request cannot drop them.
func (o *Observer) writeHeldEventSummaries(ctx context.Context, rows []store.EventSummary) error {
	if len(rows) == 0 {
		return nil
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), heldSummaryWriteTimeout)
	defer cancel()
	if err := o.registry.WriteEventSummaries(writeCtx, rows); err != nil {
		return fmt.Errorf("observe: write %d event summaries: %w", len(rows), err)
	}
	return nil
}

func (o *Observer) logHeldEventSummaryFailure(sessionID string, err error) {
	if err != nil {
		o.logger.Warn("observe: write held event summaries failed", "session_id", sessionID, "error", err)
	}
}

// settleEventSummaries stores what the stream of one session still holds.
func (o *Observer) settleEventSummaries(ctx context.Context, sessionID string) error {
	stream := o.eventSummaries.acquire(sessionID)
	defer o.eventSummaries.release(sessionID, stream)
	stream.mu.Lock()
	defer stream.mu.Unlock()
	stream.closed = true
	clear(stream.toolCalls)
	return o.writeHeldEventSummaries(ctx, stream.takeUsage(stream.takeText()))
}

// ShutdownEventSummaries stores the summaries that wait for more of a live stream. Each later event is stored at
// once, so the owner can close the database after its last session stops.
func (o *Observer) ShutdownEventSummaries(ctx context.Context) error {
	var errs []error
	for _, sessionID := range o.eventSummaries.shutdown() {
		errs = append(errs, o.settleEventSummaries(ctx, sessionID))
	}
	return errors.Join(errs...)
}
