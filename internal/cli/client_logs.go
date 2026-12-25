package cli

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

// ListLogs returns the complete result of a query. The daemon answers with bounded pages, so the
// client follows their cursors until no row is left or until it has the requested number of rows.
func (c *daemonClient) ListLogs(ctx context.Context, query LogsListQuery) ([]LogEventRecord, error) {
	// The first request keeps the limit of the caller. A daemon of an earlier release has no pages and
	// returns the complete result for it.
	values := logsListValues(query)
	forward := query.AfterSequence > 0
	var pages [][]LogEventRecord
	var cursor int64
	received := 0
	for {
		var page contract.LogsListResponse
		if err := c.doJSON(ctx, http.MethodGet, "/api/logs", values, nil, &page); err != nil {
			return nil, err
		}
		pages = append(pages, page.Events)
		received += len(page.Events)
		if !page.Truncated || (query.Last > 0 && received >= query.Last) {
			return joinLogPages(pages, forward), nil
		}
		next, err := nextLogsCursor(&page, forward, cursor)
		if err != nil {
			return nil, err
		}
		cursor = next
		setLogsCursor(values, forward, cursor, query.Last-received)
	}
}

// nextLogsCursor refuses a cursor that does not move, because the same page would then repeat forever.
func nextLogsCursor(page *contract.LogsListResponse, forward bool, previous int64) (int64, error) {
	next, moves := page.NextBeforeSeq, previous == 0 || page.NextBeforeSeq < previous
	if forward {
		next, moves = page.NextAfterSeq, page.NextAfterSeq > previous
	}
	if next <= 0 || !moves {
		return 0, cliErrorf("cli: the daemon returned an incomplete log page without a new cursor")
	}
	return next, nil
}

// setLogsCursor selects the next page. remaining is zero or less when the caller wants all rows.
func setLogsCursor(values url.Values, forward bool, cursor int64, remaining int) {
	key := "before_seq"
	if forward {
		key = "after_seq"
	}
	values.Set(key, strconv.FormatInt(cursor, 10))
	limit := store.MaxEventSummaryLimit
	if remaining > 0 {
		limit = min(limit, remaining)
	}
	values.Set("limit", strconv.Itoa(limit))
}

// joinLogPages keeps the order of one read. A forward read is in sequence order. A read of the newest
// rows is in event-time order, and its pages arrive from the newest one to the oldest one.
func joinLogPages(pages [][]LogEventRecord, forward bool) []LogEventRecord {
	if len(pages) == 1 {
		return pages[0]
	}
	if forward {
		return slices.Concat(pages...)
	}
	var ordered []*LogEventRecord
	for _, page := range slices.Backward(pages) {
		for index := range page {
			ordered = append(ordered, &page[index])
		}
	}
	slices.SortStableFunc(ordered, func(a, b *LogEventRecord) int { return a.Timestamp.Compare(b.Timestamp) })
	events := make([]LogEventRecord, 0, len(ordered))
	for _, event := range ordered {
		events = append(events, *event)
	}
	return events
}
