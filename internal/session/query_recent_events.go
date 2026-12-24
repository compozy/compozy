package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

const (
	// recentEventWindow is the number of newest sequences that the first read covers.
	recentEventWindow = 256
	// recentEventWindowGrowth keeps the number of reads small when the match is old or absent.
	recentEventWindowGrowth = 8
)

// EventTailReader reads the metadata and the content of one session ledger.
type EventTailReader interface {
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
	EventMetadata(context.Context, string, store.EventQuery) ([]store.EventMetadata, error)
}

// VisitRecentEvents passes the events of the given types to visit, from the newest to the oldest,
// until visit returns true. It bounds each read by sequence, so the content of older events stays unread.
func VisitRecentEvents(
	ctx context.Context, reader EventTailReader, id string, types []string,
	visit func(store.SessionEvent) (bool, error),
) error {
	latest, err := reader.EventMetadata(ctx, id, store.EventQuery{Limit: 1})
	if err != nil {
		return fmt.Errorf("session: read the newest event of %q: %w", id, err)
	}
	if len(latest) == 0 {
		return nil
	}
	window := int64(recentEventWindow)
	for before := latest[0].Sequence + 1; before > 1; window *= recentEventWindowGrowth {
		after := max(0, before-1-window)
		rows, err := reader.Events(ctx, id, store.EventQuery{
			Types: types, Forward: true, AfterSequence: after, BeforeSequence: before,
		})
		if err != nil {
			return fmt.Errorf("session: read recent events of %q after %d: %w", id, after, err)
		}
		for _, row := range slices.Backward(rows) {
			done, err := visit(row)
			if err != nil || done {
				return err
			}
		}
		before = after + 1
	}
	return nil
}
