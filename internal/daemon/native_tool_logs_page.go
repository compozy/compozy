package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// nativeLogSearchRows bounds the ledger rows that one text search reads. No index covers the text, so a
// search of rare text continues from the cursor of its result.
const nativeLogSearchRows = 50_000

// nativeLogsPage is one bounded result of the log tools. A truncated page names the cursor that continues
// it: next_before_seq for older rows, or next_after_seq for a call that used after_seq.
type nativeLogsPage struct {
	events    []contract.LogEventPayload
	truncated bool
	before    int64
	after     int64
}

func (p *nativeLogsPage) result(key string) (toolspkg.ToolResult, error) {
	result := map[string]any{key: p.events, "truncated": p.truncated}
	if p.before > 0 {
		result["next_before_seq"] = p.before
	}
	if p.after > 0 {
		result["next_after_seq"] = p.after
	}
	return structuredResult(result, fmt.Sprintf("%d logs", len(p.events)))
}

func (n *daemonNativeTools) readLogsPage(ctx context.Context, query store.EventSummaryQuery) (*nativeLogsPage, error) {
	page, err := store.ReadEventSummaryPage(ctx, query, n.deps.Observer.QueryEvents)
	if err != nil {
		return nil, err
	}
	return &nativeLogsPage{
		events: logEventPayloads(page.Events), truncated: page.Truncated,
		before: page.NextBeforeSequence, after: page.NextAfterSequence,
	}, nil
}

// searchLogs reads the ledger in pages from the newest row, or forward from after_seq, and keeps the rows
// whose public text contains the needle. It stops at the limit or at the row budget, so a truncated result
// can have fewer matches than the limit.
func (n *daemonNativeTools) searchLogs(
	ctx context.Context,
	query store.EventSummaryQuery,
	text string,
) (*nativeLogsPage, error) {
	needle := strings.ToLower(strings.TrimSpace(text))
	limit := query.PageLimit()
	forward := query.ReadsForward()
	query.Limit = store.MaxEventSummaryLimit
	query.SequenceOrder = true
	result := &nativeLogsPage{events: []contract.LogEventPayload{}}
	for scanned := 0; ; {
		page, err := store.ReadEventSummaryPage(ctx, query, n.deps.Observer.QueryEvents)
		if err != nil {
			return nil, err
		}
		if !forward {
			slices.Reverse(page.Events)
		}
		for index := range page.Events {
			event := logEventPayload(&page.Events[index])
			if !logEventContains(&event, needle) {
				continue
			}
			result.events = append(result.events, event)
			if len(result.events) == limit {
				result.truncated = page.Truncated || index < len(page.Events)-1
				return result.finish(forward, page.Events[index].Sequence), nil
			}
		}
		scanned += len(page.Events)
		if !page.Truncated || scanned >= nativeLogSearchRows {
			result.truncated = page.Truncated
			return result.finish(forward, max(page.NextBeforeSequence, page.NextAfterSequence)), nil
		}
		query.BeforeSequence, query.AfterSequence = page.NextBeforeSequence, page.NextAfterSequence
	}
}

// finish sets the cursor of a truncated search and gives its rows the order of the log list.
func (p *nativeLogsPage) finish(forward bool, cursor int64) *nativeLogsPage {
	if forward {
		if p.truncated {
			p.after = cursor
		}
		return p
	}
	if p.truncated {
		p.before = cursor
	}
	slices.Reverse(p.events)
	slices.SortStableFunc(p.events, func(a, b contract.LogEventPayload) int { return a.Timestamp.Compare(b.Timestamp) })
	return p
}

func logEventContains(event *contract.LogEventPayload, needle string) bool {
	return slices.ContainsFunc(
		[]string{event.ID, event.SessionID, event.Type, event.AgentName, event.Summary},
		func(value string) bool { return strings.Contains(strings.ToLower(value), needle) },
	)
}
