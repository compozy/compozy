package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type finishedSessionSummaryStore interface {
	SummarizeFinishedSessions(
		ctx context.Context,
		query globaldb.FinishedSessionSummaryQuery,
	) (globaldb.FinishedSessionSummary, error)
}

type daemonFinishedSessionSummarizer struct {
	store finishedSessionSummaryStore
}

var _ core.FinishedSessionSummarizer = (*daemonFinishedSessionSummarizer)(nil)

func newDaemonFinishedSessionSummarizer(registry Registry) core.FinishedSessionSummarizer {
	store, ok := any(registry).(finishedSessionSummaryStore)
	if !ok {
		return nil
	}
	return &daemonFinishedSessionSummarizer{store: store}
}

func (s *daemonFinishedSessionSummarizer) SummarizeFinishedSessions(
	ctx context.Context,
	query core.FinishedSessionSummaryQuery,
) (contract.FinishedSessionsSummaryResponse, error) {
	summary, err := s.store.SummarizeFinishedSessions(ctx, globaldb.FinishedSessionSummaryQuery{
		ReadScope:       query.ReadScope,
		WorkspaceID:     query.WorkspaceID,
		AllWorkspaces:   query.AllWorkspaces,
		WorkspaceIDs:    append([]string(nil), query.WorkspaceIDs...),
		EndedSince:      query.EndedSince,
		TZOffsetMinutes: cloneIntPtr(query.TZOffsetMinutes),
	})
	if err != nil {
		return contract.FinishedSessionsSummaryResponse{}, err
	}
	days := make([]contract.FinishedSessionDayPayload, 0, len(summary.Days))
	for _, day := range summary.Days {
		days = append(days, contract.FinishedSessionDayPayload{
			Date:     day.Date,
			Finished: int(day.Finished),
		})
	}
	return contract.FinishedSessionsSummaryResponse{Days: days}, nil
}
