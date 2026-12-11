package sessiondb

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

const historyEventChunkSize = 256

type eventQueryFunc func(context.Context, store.EventQuery) ([]store.SessionEvent, error)

func queryTurnHistory(
	ctx context.Context,
	query store.EventQuery,
	queryEvents eventQueryFunc,
) ([]store.TurnHistory, error) {
	if queryEvents == nil {
		return nil, errors.New("store: history event query function is required")
	}
	if query.Limit <= 0 {
		return queryAllTurnHistory(ctx, query, queryEvents)
	}
	return queryBoundedTurnHistory(ctx, query, queryEvents)
}

func queryAllTurnHistory(
	ctx context.Context,
	query store.EventQuery,
	queryEvents eventQueryFunc,
) ([]store.TurnHistory, error) {
	queryForEvents := query
	queryForEvents.Limit = 0
	queryForEvents.AfterSequence = 0
	events, err := queryEvents(ctx, queryForEvents)
	if err != nil {
		return nil, err
	}
	var history turnHistoryChunks
	history.add(events, query.AfterSequence)
	return history.turns(), nil
}

func queryBoundedTurnHistory(
	ctx context.Context,
	query store.EventQuery,
	queryEvents eventQueryFunc,
) ([]store.TurnHistory, error) {
	queryForEvents := query
	queryForEvents.Limit = historyChunkLimit(query.Limit)
	// Chunks walk backward from the newest event; the caller's after cursor filters whole turns.
	queryForEvents.AfterSequence = 0
	queryForEvents.Forward = false
	upperBound := query.BeforeSequence
	var history turnHistoryChunks
	for {
		queryForEvents.BeforeSequence = upperBound
		chunk, err := queryEvents(ctx, queryForEvents)
		if err != nil {
			return nil, err
		}
		history.add(chunk, query.AfterSequence)
		if history.eligible > query.Limit || len(chunk) < queryForEvents.Limit {
			return limitTurnHistory(history.turns(), query.Limit), nil
		}
		upperBound = chunk[0].Sequence
	}
}

// Keep newest chunks first. A turn can span many chunks or be interleaved
// with others, so count eligible turns incrementally and group only once.
type turnHistoryChunks struct {
	chunks   [][]store.SessionEvent
	byID     map[string]historyTurn
	eligible int
}

type historyTurn struct {
	count    int
	excluded bool
	position int // one-based position assigned during chronological replay
}

func (h *turnHistoryChunks) add(events []store.SessionEvent, after int64) {
	if h.byID == nil {
		h.byID = make(map[string]historyTurn)
	}
	h.chunks = append(h.chunks, events)
	for i := range events {
		event := &events[i]
		turn := h.byID[event.TurnID]
		if turn.excluded {
			continue
		}
		if turn.count == 0 {
			h.eligible++
		}
		if after > 0 && event.Sequence <= after {
			turn.excluded = true
			h.eligible--
		}
		turn.count++
		h.byID[event.TurnID] = turn
	}
}

func (h *turnHistoryChunks) turns() []store.TurnHistory {
	turns := make([]store.TurnHistory, 0, h.eligible)
	for _, chunk := range slices.Backward(h.chunks) {
		for i := range chunk {
			event := &chunk[i]
			turn := h.byID[event.TurnID]
			if turn.excluded {
				continue
			}
			if turn.position == 0 {
				turns = append(turns, store.TurnHistory{
					TurnID: event.TurnID,
					Events: make([]store.SessionEvent, 0, turn.count),
				})
				turn.position = len(turns)
				h.byID[event.TurnID] = turn
			}
			group := &turns[turn.position-1]
			group.Events = append(group.Events, *event)
		}
	}
	return turns
}

func limitTurnHistory(turns []store.TurnHistory, limit int) []store.TurnHistory {
	if limit <= 0 || len(turns) <= limit {
		return turns
	}
	return slices.Clone(turns[len(turns)-limit:])
}

func historyChunkLimit(turnLimit int) int {
	chunkLimit := turnLimit * 8
	if chunkLimit < historyEventChunkSize {
		return historyEventChunkSize
	}
	return chunkLimit
}
