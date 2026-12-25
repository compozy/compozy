package store

import (
	"context"
	"slices"
)

const (
	// DefaultEventSummaryLimit bounds an event summary read that names no limit.
	DefaultEventSummaryLimit = 200
	// MaxEventSummaryLimit bounds the rows of one event summary page.
	MaxEventSummaryLimit = 1000
)

// EventSummaryPage is one bounded read of the event ledger. A truncated page sets the cursor of
// its read direction: the newest rows continue with older ones, and a forward read with newer ones.
type EventSummaryPage struct {
	Events             []EventSummary
	Truncated          bool
	NextBeforeSequence int64
	NextAfterSequence  int64
}

// PageLimit returns the bound of one event summary page. A query without a limit reads the default page.
func (q EventSummaryQuery) PageLimit() int {
	if q.Limit <= 0 {
		return DefaultEventSummaryLimit
	}
	return min(q.Limit, MaxEventSummaryLimit)
}

// ReadsForward reports whether the query reads the ledger from its cursor to newer rows.
func (q EventSummaryQuery) ReadsForward() bool {
	return q.Forward || q.AfterSequence > 0
}

// ReadEventSummaryPage reads one page through list. It asks for one row more than the page holds,
// because that row proves that the page is not the complete result.
func ReadEventSummaryPage(
	ctx context.Context,
	query EventSummaryQuery,
	list func(context.Context, EventSummaryQuery) ([]EventSummary, error),
) (EventSummaryPage, error) {
	if err := requirePositiveLimit(query.Limit, "event summary limit"); err != nil {
		return EventSummaryPage{}, err
	}
	limit := query.PageLimit()
	query.Limit = limit + 1
	events, err := list(ctx, query)
	if err != nil {
		return EventSummaryPage{}, err
	}
	if len(events) <= limit {
		return EventSummaryPage{Events: events}, nil
	}
	if query.ReadsForward() {
		events = events[:limit]
		return EventSummaryPage{Events: events, Truncated: true, NextAfterSequence: events[limit-1].Sequence}, nil
	}
	// A recent page is in event-time order, so its lowest sequence can be at any position.
	oldest := oldestEventSummary(events)
	events = slices.Delete(events, oldest, oldest+1)
	return EventSummaryPage{
		Events: events, Truncated: true, NextBeforeSequence: events[oldestEventSummary(events)].Sequence,
	}, nil
}

func oldestEventSummary(events []EventSummary) int {
	oldest := 0
	for index := range events {
		if events[index].Sequence < events[oldest].Sequence {
			oldest = index
		}
	}
	return oldest
}
