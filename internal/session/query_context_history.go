package session

import (
	"context"
	"slices"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/session/contextusage"
	"github.com/compozy/compozy/internal/store"
)

// contextHistory keeps the decoded context events of one recorder, so that each read of a live session
// decodes only the events that are newer than the previous read. The ledger only appends while a recorder
// is open, and a clear or a rewind binds another recorder, which starts an empty history.
type contextHistory struct {
	mu           sync.Mutex
	last         int64
	usage        []UsageEventEnvelope
	deliveries   []DeliveryEventEnvelope
	turnEnds     []store.SessionEvent
	workTime     contextusage.WorkTime
	settled      SettledTurn
	pendingFired []store.SessionEvent
	compactions  compactionProjection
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
	last, ends, settled := h.last, h.turnEnds, h.settled
	// A fired event has no visible marker until the first ACP observation.
	compactionRows := h.pendingFired
	for _, row := range rows {
		last = max(last, row.Sequence)
		switch row.Type {
		case acp.EventTypeDone, acp.EventTypeError, events.SessionTurnQuiesced:
			if row.Type == acp.EventTypeDone {
				settled = SettledTurn{TurnID: row.TurnID, Sequence: row.Sequence}
			}
			row.Content = ""
			ends = append(ends, row)
		case acp.EventTypeCompaction, events.SessionCompactionFired:
			compactionRows = append(compactionRows, row)
		}
	}
	// A usage update can change ContextAfter without changing any compaction marker.
	if len(compactionRows) != len(h.pendingFired) && (h.compactions.latest != nil ||
		slices.ContainsFunc(compactionRows, func(row store.SessionEvent) bool {
			return row.Type == acp.EventTypeCompaction
		})) {
		projection, err := h.compactions.extend(compactionRows, usage)
		if err != nil {
			return ContextEvents{}, err
		}
		h.compactions = projection
		compactionRows = nil
	} else {
		h.compactions.observe(usage[len(h.usage):])
	}
	if len(ends) != len(h.turnEnds) || len(deliveries) != len(h.deliveries) {
		h.workTime = sessionWorkTime(ends, deliveries)
	}
	h.last, h.usage, h.deliveries = last, usage, deliveries
	h.turnEnds, h.settled, h.pendingFired = ends, settled, compactionRows
	markers, clearedBy := h.compactions.snapshot()
	return ContextEvents{
		WorkTime: h.workTime, Settled: settled, Usage: slices.Clip(usage), Deliveries: slices.Clip(deliveries),
		Compactions: markers, ClearedBy: clearedBy,
	}, nil
}
