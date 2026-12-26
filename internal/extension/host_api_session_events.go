package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/transcript"
)

// Preserve the pre-v0.8.21 read shape until clients can send an explicit limit and offset.
func (h *HostAPIHandler) sessionEventPage(
	ctx context.Context,
	id string,
	query store.EventQuery,
) ([]hostAPISessionEvent, error) {
	if query.Limit < 0 {
		return nil, invalidParamsRPCError(errors.New("limit must be non-negative"))
	}
	remaining := query.Limit
	if remaining == 0 {
		query.Forward = true
	}
	tail := !query.Forward && query.AfterSequence == 0
	result := make([]hostAPISessionEvent, 0)
	budget := subprocess.DefaultMaxMessageBytes
	for {
		query.Limit = hostEventPageSize
		if remaining != 0 {
			query.Limit = min(remaining, query.Limit)
		}
		events, err := h.sessions.Events(ctx, id, query)
		if err != nil {
			return nil, err
		}
		if tail {
			slices.Reverse(events)
		}
		for _, event := range events {
			content := transcript.DisplayEventContent(event)
			if len(content) > budget {
				return nil, sessionEventLimitError()
			}
			item := hostAPISessionEvent{
				Sequence: event.Sequence, TurnID: event.TurnID, Type: event.Type,
				Timestamp: event.Timestamp, Data: decodeJSONValue(content),
			}
			encoded, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			budget -= len(encoded) + 1
			if budget <= 0 {
				return nil, sessionEventLimitError()
			}
			result = append(result, item)
		}
		if len(events) < query.Limit || remaining == len(events) {
			break
		}
		if remaining > 0 {
			remaining -= len(events)
		}
		if err := advanceHostEventCursor(&query, tail, events[len(events)-1].Sequence); err != nil {
			return nil, err
		}
	}
	if tail {
		slices.Reverse(result)
	}
	if remaining == 0 && len(result) > hostEventPageSize {
		slog.WarnContext(ctx, "Set limit and offset for sessions/events. The default limit changes to 200 in v0.8.21.",
			"extension", hostAPIExtensionNameFromContext(ctx), "session_id", id)
	}
	return result, nil
}

func sessionEventLimitError() error {
	return invalidParamsRPCError(errors.New(
		"session events exceed the message limit. Request smaller pages with limit and offset",
	))
}

func advanceHostEventCursor(query *store.EventQuery, tail bool, cursor int64) error {
	if tail {
		if cursor <= 0 || query.BeforeSequence != 0 && cursor >= query.BeforeSequence {
			return errors.New("session event cursor did not advance")
		}
		query.BeforeSequence = cursor
		return nil
	}
	if cursor <= query.AfterSequence {
		return errors.New("session event cursor did not advance")
	}
	query.AfterSequence = cursor
	return nil
}
