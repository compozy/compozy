package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func caseReportSignals(
	ctx context.Context,
	q *sqlcgen.Queries,
	instance sqlcgen.AgentInstance,
	reportID string,
	index int,
	sourceID, key string,
) ([]sqlcgen.CaseSignal, error) {
	report, err := q.GetCaseReport(ctx, reportID)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal       `json:"proposals"`
		Source    *heartbeat.AutomationEventSource `json:"source"`
	}
	if err := json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		return nil, err
	}
	if index < 0 || index >= len(payload.Proposals) {
		return nil, nil
	}
	sources := payload.Proposals[index].Sources
	if len(sources) == 0 && payload.Source != nil {
		sources = []heartbeat.AutomationEventSource{*payload.Source}
	}
	for _, source := range sources {
		if source.SourceID != sourceID || source.ItemKey != key {
			continue
		}
		id, err := q.GetCaseAlias(
			ctx,
			sqlcgen.GetCaseAliasParams{
				ProfileID:   instance.ProfileID,
				WorkspaceID: instance.WorkspaceID,
				OriginKind:  caseOriginHeartbeatSource,
				SourceID:    sourceID,
				SourceRef:   source.SourceRef,
				KeyKind:     caseSignalKeyField,
				Key:         key,
			},
		)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		signal, err := q.GetCaseSignal(ctx, sqlcgen.GetCaseSignalParams{CaseID: id, SignalKey: key})
		if err != nil {
			return nil, err
		}
		return []sqlcgen.CaseSignal{signal}, nil
	}
	return nil, nil
}
