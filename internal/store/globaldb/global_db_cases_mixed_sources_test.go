package globaldb

import (
	"context"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
)

func TestCaseLedgerMixedSourceOutcome(t *testing.T) {
	t.Parallel()
	db, repo, instance, at := quietCheckFixture(t)
	insertQuietCheck(t, db, instance, "mixed", "quiet", "quiet", at, false, false)
	if _, err := db.DB().
		ExecContext(t.Context(), "UPDATE agent_heartbeat_wake_events SET sources_asked=2 WHERE id='mixed'"); err != nil {
		t.Fatal(err)
	}
	polls := []heartbeat.PolledSource{
		{
			Polled: true,
			Ref:    source.Ref{ID: "alarms", Script: "alarms"},
			Err:    source.Failure("source_timeout", "Timed out"),
		},
		{Polled: true, Ref: source.Ref{ID: "issues", Script: "issues"}, Result: source.Result{
			Items: []source.Item{{Key: "A", Title: "Alert"}},
		}},
	}
	if err := store.ExecuteWriteOperation(
		t.Context(),
		db.db,
		"mixed source fixture",
		func(ctx context.Context, tx *store.WriteTx) error {
			recordHeartbeatSourceOutcomes(ctx, tx, instance, "mixed", polls, at, at.Add(time.Hour))
			recordCaseSightings(ctx, tx, instance, "mixed", polls, at)
			return nil
		},
	); err != nil {
		t.Fatal(err)
	}
	page, err := cases.NewService(db.Cases()).List(t.Context(), cases.Query{Stage: "all"}, cases.AccessFilter{
		AllProfiles: true, AllWorkspaces: true,
	})
	if err != nil || len(page.Cases) != 1 {
		t.Fatalf("healthy source lost its case: %+v, %v", page, err)
	}
	summary, err := repo.QuietCheckIns(t.Context(), instance, agentinstance.CheckInFilter{QuietReason: "nothing_found"})
	if err != nil || summary.CalledModelTotal != 1 || len(summary.Groups) != 0 ||
		len(summary.SourceFailures) != 1 || summary.SourceFailures[0].CalledModelCount != 1 {
		t.Fatalf("mixed outcome was summarized as quiet: %+v, %v", summary, err)
	}
	checks, err := repo.ListFilteredCheckIns(
		t.Context(),
		instance,
		"",
		20,
		agentinstance.CheckInFilter{FailedSource: "alarms"},
	)
	if err != nil || len(checks) != 1 || !checks[0].CalledModel {
		t.Fatalf("failed source drilldown lost model-called check: %+v, %v", checks, err)
	}
}
