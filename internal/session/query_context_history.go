package session

import (
	"context"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

// contextHistory keeps the decoded context events of one recorder, so that each read of a live session
// decodes only the events that are newer than the previous read. The ledger only appends while a recorder
// is open, and a clear or a rewind binds another recorder, which starts an empty history.
type contextHistory struct {
	mu         sync.Mutex
	last       int64
	usage      []UsageEventEnvelope
	deliveries []DeliveryEventEnvelope
	// boundaries holds the rows that end a turn, without their content, and the compaction rows.
	boundaries []store.SessionEvent
}

func newContextHistory() *contextHistory {
	return &contextHistory{usage: make([]UsageEventEnvelope, 0), deliveries: make([]DeliveryEventEnvelope, 0)}
}

// liveContextHistory returns the live recorder with the history that belongs to it, or no recorder.
func (s *Session) liveContextHistory() (EventRecorder, *contextHistory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recorder == nil {
		return nil, nil
	}
	if s.contextHistory == nil {
		s.contextHistory = newContextHistory()
	}
	return s.recorder, s.contextHistory
}

// read adds the events that the ledger recorded after the previous read.
func (h *contextHistory) read(ctx context.Context, reader store.EventReader) (ContextEvents, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := reader.Query(ctx, store.EventQuery{AfterSequence: h.last, Types: []string{
		acp.EventTypeUsage, acp.EventTypeDone, acp.EventTypePromptDelivery,
		acp.EventTypeError, events.SessionTurnQuiesced,
		events.SessionCompactionFired, acp.EventTypeCompaction,
	}})
	if err != nil {
		return ContextEvents{}, err
	}
	return h.extend(rows)
}

// extend changes the history only after it decoded all rows. The result shares its slices with the
// history, which never writes below their length.
func (h *contextHistory) extend(rows []store.SessionEvent) (ContextEvents, error) {
	usage, err := appendUsageEventsFromRows(h.usage, rows)
	if err != nil {
		return ContextEvents{}, err
	}
	for i := len(h.usage); i < len(usage); i++ {
		// No context reader uses the provider metadata, which can be large.
		usage[i].Usage.Meta = nil
	}
	deliveries, err := appendDeliveryEventsFromRows(h.deliveries, rows)
	if err != nil {
		return ContextEvents{}, err
	}
	last, boundaries := h.last, h.boundaries
	for _, row := range rows {
		last = max(last, row.Sequence)
		switch row.Type {
		case acp.EventTypeDone, acp.EventTypeError, events.SessionTurnQuiesced:
			row.Content = ""
			boundaries = append(boundaries, row)
		case acp.EventTypeCompaction, events.SessionCompactionFired:
			boundaries = append(boundaries, row)
		}
	}
	result, err := contextEventsFromHistory(boundaries, usage, deliveries)
	if err != nil {
		return ContextEvents{}, err
	}
	h.last, h.usage, h.deliveries, h.boundaries = last, usage, deliveries, boundaries
	return result, nil
}
