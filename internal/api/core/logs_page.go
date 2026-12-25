package core

import (
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

// parseLogsPageQuery adds the scope and the backward cursor of the log list to the shared filters.
// The live stream has its own resume cursor, so it does not read before_seq.
func parseLogsPageQuery(c *gin.Context, readScope store.ReadScope) (store.EventSummaryQuery, error) {
	query, err := ParseLogsQuery(c)
	if err != nil {
		return store.EventSummaryQuery{}, err
	}
	query.ReadScope = readScope
	query.BeforeSequence, err = ParseOptionalInt64(c.Query("before_seq"))
	if err != nil {
		return store.EventSummaryQuery{}, err
	}
	if err := query.Validate(); err != nil {
		return store.EventSummaryQuery{}, err
	}
	return query, nil
}

func logsListResponseFromPage(page store.EventSummaryPage) contract.LogsListResponse {
	events := make([]contract.LogEventPayload, 0, len(page.Events))
	for index := range page.Events {
		events = append(events, LogEventPayloadFromSummary(page.Events[index]))
	}
	return contract.LogsListResponse{
		Events: events, Truncated: page.Truncated,
		NextBeforeSeq: page.NextBeforeSequence, NextAfterSeq: page.NextAfterSequence,
	}
}
