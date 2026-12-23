package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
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
	facts, err := r.readQueries.ListCaseUnrepairedFacts(ctx)
	if err != nil {
		return health, err
	}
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
		case "message":
			_, err = r.readQueries.GetCaseAdmission(ctx, detail.SourceID)
			repairable = err == nil
		case "check":
			_, err = r.readQueries.GetCaseCheckPreview(ctx, detail.SourceID)
			repairable = err == nil
		case "proposal", "pick":
			_, err = r.readQueries.GetCaseReport(ctx, detail.SourceID)
			repairable = err == nil
		case "delegation", "child_link", "subagent_status":
			_, err = r.readQueries.GetSubagent(ctx, detail.SourceID)
			repairable = err == nil
		case "pull_request":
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
			health.RepairPending++
		} else {
			health.Unrecoverable++
		}
	}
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
