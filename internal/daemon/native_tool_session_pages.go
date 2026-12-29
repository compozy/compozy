package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	// nativeSessionEventsDefaultLimit bounds one session event page when the caller omits limit.
	nativeSessionEventsDefaultLimit = 50
	// nativeSessionHistoryDefaultLimit bounds one turn history page when the caller omits limit.
	nativeSessionHistoryDefaultLimit = 10

	nativeToolsPageKey        = "page"
	nativeToolsEventsPageKey  = "events_page"
	nativeToolsHistoryPageKey = "history_page"
)

// nativeSessionPage reports whether a bounded session read left more rows and how to continue.
type nativeSessionPage struct {
	PartialTurn        *nativeHistoryCursor `json:"partial_turn,omitempty"`
	Limit              int                  `json:"limit"`
	HasMore            bool                 `json:"has_more"`
	NextAfterSequence  int64                `json:"next_after_sequence,omitzero"`
	NextBeforeSequence int64                `json:"next_before_sequence,omitzero"`
}

type nativeSessionPageReader interface {
	Events(ctx context.Context, id string, query store.EventQuery) ([]store.SessionEvent, error)
	History(ctx context.Context, id string, query store.EventQuery) ([]store.TurnHistory, error)
}

type nativeSessionHistoryReader interface {
	nativeSessionPageReader
	TranscriptPage(context.Context, string, transcript.PageQuery) (transcript.Page, error)
}

func withNativeSessionLimit(query store.EventQuery, defaultLimit int) store.EventQuery {
	if query.Limit <= 0 {
		query.Limit = defaultLimit
	}
	return query
}

// nativeSessionPageProbe reads one extra row so has_more is exact instead of inferred from a full page.
func nativeSessionPageProbe(query store.EventQuery) store.EventQuery {
	if query.Limit < math.MaxInt {
		query.Limit++
	}
	return query
}

// readNativeSessionEventPage returns one event page: ascending after the cursor when after_sequence
// is set, otherwise the newest events before before_sequence (or the end of the log).
func readNativeSessionEventPage(
	ctx context.Context,
	reader nativeSessionPageReader,
	sessionID string,
	query store.EventQuery,
) ([]store.SessionEvent, nativeSessionPage, error) {
	events, err := reader.Events(ctx, sessionID, nativeSessionPageProbe(query))
	if err != nil {
		return nil, nativeSessionPage{}, err
	}
	page := nativeSessionPage{Limit: query.Limit}
	if len(events) <= query.Limit {
		return events, page, nil
	}
	page.HasMore = true
	if query.AfterSequence > 0 || query.Forward {
		events = events[:query.Limit]
		page.NextAfterSequence = events[len(events)-1].Sequence
		return events, page, nil
	}
	events = events[len(events)-query.Limit:]
	page.NextBeforeSequence = events[0].Sequence
	return events, page, nil
}

type nativeHistoryCursor struct {
	TurnID        string `json:"turn_id"`
	AfterSequence int64  `json:"after_sequence"`
}

type nativeHistoryTurn struct {
	TurnID string                         `json:"turn_id"`
	Events []contract.SessionEventPayload `json:"events"`
}

type nativeTurnStart struct {
	id       string
	sequence int64
}

// Select turns by their first matching sequence, including when later events interleave.
// Reserve half the result budget for the envelope, metadata and transport encoding.
func readNativeSessionHistoryPage(
	ctx context.Context, reader nativeSessionHistoryReader, info *session.Info, maxBytes int64, query store.EventQuery,
) ([]nativeHistoryTurn, nativeSessionPage, error) {
	remaining := int64(96 << 10)
	if maxBytes > 0 {
		remaining = min(remaining, maxBytes/2)
	}
	forward := query.AfterSequence > 0 || query.Forward
	starts, page, err := readNativeTurnStarts(ctx, reader, info.ID, query, forward)
	if err != nil {
		return nil, nativeSessionPage{}, err
	}
	if !forward {
		slices.Reverse(starts)
	}
	turns := make([]nativeHistoryTurn, 0, len(starts))
	for _, start := range starts {
		turnQuery := query
		turnQuery.Forward, turnQuery.AfterSequence, turnQuery.BeforeSequence = true, 0, 0
		turnQuery.TurnID, turnQuery.Limit = start.id, nativeSessionEventsDefaultLimit
		turn, partial, err := readNativeSessionTurnEvents(ctx, reader, info, turnQuery, &remaining)
		if err != nil {
			return nil, nativeSessionPage{}, err
		}
		if partial != nil {
			// A turn that fits on a fresh page must stay whole. Split only the first one.
			if len(turns) == 0 {
				turns = append(turns, turn)
				page.PartialTurn = partial
			}
			page.HasMore = page.HasMore || len(turns) < len(starts)
			break
		}
		turns = append(turns, turn)
	}
	if page.HasMore && len(turns) > 0 {
		cursor := starts[len(turns)-1].sequence
		if forward {
			page.NextAfterSequence = cursor
		} else {
			page.NextBeforeSequence = cursor
		}
	}
	if !forward {
		slices.Reverse(turns)
	}
	return turns, page, nil
}

func readNativeTurnStarts(
	ctx context.Context, reader nativeSessionPageReader, sessionID string, query store.EventQuery, forward bool,
) ([]nativeTurnStart, nativeSessionPage, error) {
	if forward {
		return readNativeSessionHistoryForwardPage(ctx, reader, sessionID, query)
	}
	return readNativeSessionHistoryBackwardPage(ctx, reader, sessionID, query)
}

func readNativeSessionHistoryBackwardPage(
	ctx context.Context,
	reader nativeSessionPageReader,
	sessionID string,
	query store.EventQuery,
) ([]nativeTurnStart, nativeSessionPage, error) {
	turns := make([]nativeTurnStart, 0)
	seen := make(map[string]bool)
	scan := query
	scan.Limit = nativeSessionEventsDefaultLimit
	for {
		chunk, err := reader.Events(ctx, sessionID, scan)
		if err != nil {
			return nil, nativeSessionPage{}, err
		}
		for _, event := range chunk {
			if seen[event.TurnID] {
				continue
			}
			seen[event.TurnID] = true
			firstQuery := query
			firstQuery.Forward, firstQuery.BeforeSequence = true, 0
			firstQuery.TurnID, firstQuery.Limit = event.TurnID, 1
			first, err := reader.Events(ctx, sessionID, firstQuery)
			if err != nil {
				return nil, nativeSessionPage{}, err
			}
			if len(first) != 0 {
				turns = append(turns, nativeTurnStart{id: event.TurnID, sequence: first[0].Sequence})
			}
		}
		slices.SortFunc(turns, func(left, right nativeTurnStart) int {
			return cmp.Compare(left.sequence, right.sequence)
		})
		if len(chunk) < scan.Limit || (len(turns) > query.Limit &&
			chunk[0].Sequence <= turns[len(turns)-query.Limit].sequence) {
			break
		}
		scan.BeforeSequence = chunk[0].Sequence
	}
	page := nativeSessionPage{Limit: query.Limit}
	if len(turns) > query.Limit {
		turns = turns[len(turns)-query.Limit:]
		page.HasMore = true
	}
	return turns, page, nil
}

// Forward history is ordered by turn start, even when events from different turns interleave.
func readNativeSessionHistoryForwardPage(
	ctx context.Context,
	reader nativeSessionPageReader,
	sessionID string,
	query store.EventQuery,
) ([]nativeTurnStart, nativeSessionPage, error) {
	page := nativeSessionPage{Limit: query.Limit}
	turns := make([]nativeTurnStart, 0)
	seen := make(map[string]bool)
	scan := query
	scan.Forward = true
	scan.Limit = nativeSessionEventsDefaultLimit
	for {
		events, err := reader.Events(ctx, sessionID, scan)
		if err != nil {
			return nil, nativeSessionPage{}, err
		}
		for _, event := range events {
			if seen[event.TurnID] {
				continue
			}
			seen[event.TurnID] = true
			firstQuery := scan
			firstQuery.TurnID, firstQuery.AfterSequence, firstQuery.Limit = event.TurnID, 0, 1
			first, err := reader.Events(ctx, sessionID, firstQuery)
			if err != nil {
				return nil, nativeSessionPage{}, err
			}
			if len(first) == 0 || first[0].Sequence <= query.AfterSequence {
				continue
			}
			if len(turns) == query.Limit {
				page.HasMore = true
				return turns, page, nil
			}
			turns = append(turns, nativeTurnStart{id: event.TurnID, sequence: first[0].Sequence})
		}
		if len(events) < scan.Limit {
			return turns, page, nil
		}
		scan.AfterSequence = events[len(events)-1].Sequence
	}
}

func readNativeSessionTurnEvents(
	ctx context.Context,
	reader nativeSessionHistoryReader,
	info *session.Info,
	query store.EventQuery,
	remaining *int64,
) (nativeHistoryTurn, *nativeHistoryCursor, error) {
	turn := nativeHistoryTurn{TurnID: query.TurnID, Events: []contract.SessionEventPayload{}}
	header, err := json.Marshal(turn)
	if err != nil {
		return turn, nil, fmt.Errorf("encode history turn: %w", err)
	}
	*remaining -= int64(len(header) + 1)
	for {
		chunk, err := reader.Events(ctx, info.ID, query)
		if err != nil {
			return turn, nil, err
		}
		for _, event := range core.EnrichDisplayEventPage(ctx, reader, info.ID, chunk) {
			payload := core.SessionEventPayloadFromEvent(core.EventWithVisibleResolver(ctx, event), info)
			raw, err := json.Marshal(payload)
			if err != nil {
				return turn, nil, fmt.Errorf("encode history event: %w", err)
			}
			*remaining -= int64(len(raw) + 1)
			if *remaining < 0 {
				return turn, &nativeHistoryCursor{TurnID: query.TurnID, AfterSequence: query.AfterSequence}, nil
			}
			turn.Events = append(turn.Events, payload)
			query.AfterSequence = event.Sequence
		}
		if len(chunk) < query.Limit {
			return turn, nil, nil
		}
	}
}

func (n *daemonNativeTools) sessionEventsPayload(
	ctx context.Context,
	info *session.Info,
	events []store.SessionEvent,
) []any {
	payload := make([]any, 0, len(events))
	for _, event := range core.EnrichDisplayEventPage(ctx, n.deps.Sessions, info.ID, events) {
		payload = append(payload, core.SessionEventPayloadFromEvent(core.EventWithVisibleResolver(ctx, event), info))
	}
	return payload
}
