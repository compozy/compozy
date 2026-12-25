package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
)

func (r *CaseRepo) BackfillComplete(ctx context.Context) (bool, error) {
	position, err := r.readQueries.GetAppMetadata(ctx, caseBackfillKey)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		var cursor caseBackfillPosition
		if err := json.Unmarshal([]byte(position), &cursor); err != nil {
			return false, err
		}
		return cursor.Complete, nil
	}
	return false, nil
}

func (r *CaseRepo) Health(ctx context.Context) (cases.Health, error) {
	var health cases.Health
	var err error
	health.BackfillComplete, err = r.BackfillComplete(ctx)
	if err != nil {
		return health, err
	}
	stats, err := r.readQueries.GetCaseLedgerHealth(ctx)
	if err != nil {
		return health, err
	}
	health.SummaryPending, health.KeyConflicts = stats.SummaryPending, stats.KeyConflicts
	warnings, err := r.readQueries.ListCaseKeyWarnings(ctx)
	if err != nil {
		return health, fmt.Errorf("list case key warnings: %w", err)
	}
	for _, w := range warnings {
		health.KeyWarnings = append(health.KeyWarnings, cases.KeyWarning{
			Code: w.Code, ProfileName: w.ProfileName, AgentName: w.AgentName, SourceID: w.SourceID,
		})
	}
	facts, err := r.readQueries.ListCaseUnrepairedFacts(ctx)
	if err != nil {
		return health, err
	}
	pending, lost := map[string]bool{}, map[string]bool{}
	for _, fact := range facts {
		var detail struct {
			Transition string `json:"transition"`
			SourceID   string `json:"source_id"`
		}
		if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
			return health, err
		}
		repairable := false
		switch detail.Transition {
		case loopRunEventPayloadKeyMessage:
			_, err = r.readQueries.GetCaseAdmission(ctx, detail.SourceID)
			repairable = err == nil
		case caseKindCheck:
			_, err = r.readQueries.GetCaseCheckPreview(ctx, detail.SourceID)
			repairable = err == nil
		case instanceReportProposal, caseKindPick:
			_, err = r.readQueries.GetCaseReport(ctx, detail.SourceID)
			repairable = err == nil
		case caseTransitionDelegation, caseTransitionChildLink, caseTransitionSubagentStatus:
			_, err = r.readQueries.GetSubagent(ctx, detail.SourceID)
			repairable = err == nil
		case caseKindPullRequest:
			parts := strings.Split(detail.SourceID, "\n")
			if len(parts) == 3 {
				_, err = r.readQueries.GetCasePullRequest(
					ctx,
					sqlcgen.GetCasePullRequestParams{WorkspaceID: parts[0], RepoKey: parts[1], Branch: parts[2]},
				)
				repairable = err == nil
			}
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return health, err
		}
		if repairable {
			pending[fact.CaseID] = true
		} else {
			lost[fact.CaseID] = true
		}
	}
	health.RepairPending, health.Unrecoverable = int64(len(pending)), int64(len(lost))
	var age time.Duration
	if stats.OldestPending != "" {
		oldest, err := time.Parse(time.RFC3339Nano, stats.OldestPending)
		if err != nil {
			return health, err
		}
		age = r.now().Sub(oldest)
	}
	telemetry.RecordCaseSummaryBacklog(ctx, health.SummaryPending, age)
	return health, nil
}
