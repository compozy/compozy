package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session/contextusage"
	"github.com/compozy/compozy/internal/store"
)

type ContextEvents struct {
	WorkTime    contextusage.WorkTime
	Usage       []UsageEventEnvelope
	Deliveries  []DeliveryEventEnvelope
	Compactions []CompactionEnvelope
	Settled     SettledTurn
	ClearedBy   *contextusage.ClearedBy
}

// ContextEvents derives context history and its boundaries from one ledger snapshot. A stored session
// reads its complete history. A live session, which clients read again after each usage event, reads only
// the events that are newer than its previous read.
func (m *Manager) ContextEvents(ctx context.Context, id string) (snapshot ContextEvents, err error) {
	target := strings.TrimSpace(id)
	for attempt := range 2 {
		opened, cleanup, openErr := m.openQueryRecorder(ctx, target)
		if openErr != nil {
			return ContextEvents{}, openErr
		}
		var reader store.EventReader = opened
		history := newContextHistory()
		if session, ok := m.Get(target); ok {
			if recorder, live := session.liveContextHistory(); recorder != nil {
				reader, history = recorder, live
			}
		}

		snapshot, err = history.read(ctx, reader)
		cleanupErr := cleanup()
		if err == nil {
			if cleanupErr != nil {
				return ContextEvents{}, cleanupErr
			}
			return snapshot, nil
		}
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		if errors.Is(err, store.ErrClosed) && attempt == 0 {
			if _, waitErr := m.waitForSessionFinalization(ctx, target); waitErr != nil {
				return ContextEvents{}, fmt.Errorf(
					"session: wait for finalization for %q after closed recorder: %w", target, waitErr,
				)
			}
			continue
		}
		return ContextEvents{}, fmt.Errorf("session: query context events for %q: %w", target, err)
	}
	return ContextEvents{}, fmt.Errorf("session: query context events for %q: %w", target, err)
}

// contextEventsFromHistory takes the boundary rows and the decoded events of the same history. The result
// cannot grow into the memory of the history.
func contextEventsFromHistory(
	boundaries []store.SessionEvent,
	usage []UsageEventEnvelope,
	deliveries []DeliveryEventEnvelope,
) (ContextEvents, error) {
	result := ContextEvents{
		WorkTime: sessionWorkTime(boundaries, deliveries),
		Usage:    slices.Clip(usage), Deliveries: slices.Clip(deliveries),
	}
	hasCompaction := false
	for _, row := range boundaries {
		if row.Type == acp.EventTypeDone {
			result.Settled = SettledTurn{TurnID: row.TurnID, Sequence: row.Sequence}
		}
		hasCompaction = hasCompaction || row.Type == acp.EventTypeCompaction
	}
	if !hasCompaction {
		return result, nil
	}
	var err error
	if result.Compactions, err = compactionMarkersFromRows(boundaries, usage); err != nil {
		return ContextEvents{}, err
	}
	if result.ClearedBy, err = compactionClearBoundaryFromRows(boundaries); err != nil {
		return ContextEvents{}, err
	}
	return result, nil
}
