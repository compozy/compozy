package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceReportRepo) projectReportToolCalls(
	ctx context.Context,
	rows []sqlcgen.AgentInstanceReport,
) ([]agentinstance.Report, error) {
	reports, err := instanceReports(rows)
	if err != nil {
		return nil, err
	}
	for i := range reports {
		report := &reports[i]
		if err := r.ProjectPicks(ctx, report); err != nil {
			return nil, err
		}
		occurrence, ok := strings.CutPrefix(report.SourceKey, "occ:")
		if !ok {
			continue
		}
		summary, err := r.readQueries.CheckInToolCallSummary(ctx, occurrence)
		if err != nil {
			return nil, err
		}
		var payload map[string]jsontext.Value
		if err := json.Unmarshal(report.Payload, &payload); err != nil {
			return nil, err
		}
		wake, err := r.readQueries.GetInstanceCheckInOccurrence(
			ctx,
			sqlcgen.GetInstanceCheckInOccurrenceParams{InstanceID: report.InstanceID, OccurrenceID: occurrence},
		)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil && wake.ReadStatus != "" {
			payload["read_status"], err = json.Marshal(wake.ReadStatus)
			if err != nil {
				return nil, err
			}
			payload["unsatisfied_reads"] = jsontext.Value(wake.UnsatisfiedReads)
			payload["read_evidence"] = jsontext.Value(wake.ReadEvidence)
		}
		payload["tool_calls"], err = json.Marshal(
			agentinstance.CheckInToolSummary{
				Total:       summary.Total,
				WritesDone:  summary.WritesDone,
				WritesMaybe: summary.WritesMaybe,
				Denied:      summary.Denied, Errors: summary.Errors,
			},
		)
		if err != nil {
			return nil, err
		}
		report.Payload, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	return reports, nil
}
