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
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestCaseLedgerSourceResolution(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	origin := cases.Origin{Kind: "heartbeat_source", ProfileID: store.DefaultProfileID, SourceID: "issues"}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	write := func(item cases.SignalSighting, offset time.Duration) string {
		t.Helper()
		var id string
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"source resolution fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				var err error
				id, err = recordCaseSighting(ctx, sqlcgen.New(tx), origin, item, at.Add(offset))
				return err
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	item := cases.SignalSighting{Key: "A", CaseKey: "incident", Title: "First"}
	id := write(item, 0)
	unknown := item
	unknown.Key, unknown.Resolved = "unknown", true
	if got := write(unknown, time.Second); got != "" {
		t.Fatalf("unknown signal attached to existing explicit case: %s", got)
	}
	second := item
	second.Key = "B"
	if got := write(second, time.Second); got != id {
		t.Fatalf("explicit key did not group signals: %s != %s", got, id)
	}
	item.Resolved = true
	write(item, 2*time.Second)
	snapshot, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got := cases.Assemble(&snapshot); got.State == "resolved" || got.Origin.Signals[0].Outcome == nil {
		t.Fatalf("partial resolution = %+v", got)
	}
	second.Resolved = true
	write(second, 3*time.Second)
	for i := range 100 {
		write(item, time.Duration(i+4)*time.Second)
	}
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Outcomes) != 2 || cases.Assemble(&snapshot).State != "resolved" {
		t.Fatalf("repeated resolution grew history or failed: %+v", snapshot)
	}
	item.Resolved = false
	write(item, time.Hour)
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	got := cases.Assemble(&snapshot)
	if got.State != "regressed" || len(got.Periods) != 2 || got.Origin.Signals[0].Outcome != nil {
		t.Fatalf("returned signal retained old resolution: %+v", got)
	}
	write(cases.SignalSighting{Key: "C", CaseKey: "other", Title: "Other"}, 2*time.Hour)
	item.CaseKey = "other"
	write(item, 3*time.Hour)
	before, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		write(item, 3*time.Hour+time.Duration(i+1)*time.Second)
	}
	after, err := db.Cases().Load(t.Context(), id)
	if err != nil || before.Revision != after.Revision {
		t.Fatalf("unchanged conflict advanced revision: %d -> %d, %v", before.Revision, after.Revision, err)
	}
}

func TestCaseSourceWarnings(t *testing.T) {
	t.Parallel()
	db, workspace, parent, at := subagentFixture(t)
	instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
		PermissionCeiling: "{}", CreatedByKind: "human",
	}, parent, 10)
	if err != nil {
		t.Fatal(err)
	}
	ref := source.Ref{ID: "issues", Script: "poll"}
	states, err := db.Instances().SourceStates(t.Context(), instance.ID, []source.Ref{ref}, false, at)
	if err != nil {
		t.Fatal(err)
	}
	result := source.Result{Items: []source.Item{{Key: "A", Title: "Alert", CaseKey: "invalid key", Status: "invalid"}}}
	if err := source.ValidateResult(result, source.Limits{MaxItems: 10}); err != nil {
		t.Fatal(err)
	}
	if err := db.Instances().SourcePollStatus(t.Context(), instance.ID, heartbeat.PolledSource{
		Polled: true, Ref: ref, RefDigest: states[0].RefDigest, Result: result,
	}, at, time.Time{}); err != nil {
		t.Fatal(err)
	}
	statuses, err := db.Instances().SourceStatuses(t.Context(), instance.ID)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "ok" || statuses[0].Error != nil ||
		len(statuses[0].Warnings) != 2 {
		t.Fatalf("optional field warnings became a failed source: %+v, %v", statuses, err)
	}
	if _, err := db.DB().ExecContext(t.Context(),
		"UPDATE agent_instance_source_states SET last_error_detail='not a list' WHERE instance_id=?",
		instance.ID); err != nil {
		t.Fatal(err)
	}
	statuses, err = db.Instances().SourceStatuses(t.Context(), instance.ID)
	if err != nil || len(statuses) != 1 || statuses[0].Status != "ok" || len(statuses[0].Warnings) != 0 {
		t.Fatalf("unreadable warnings broke the status read: %+v, %v", statuses, err)
	}
	if err := sqlcgen.New(db.DB()).WarnHeartbeatSourceCaseConflict(t.Context(),
		sqlcgen.WarnHeartbeatSourceCaseConflictParams{InstanceID: instance.ID, SourceID: ref.ID}); err != nil {
		t.Fatalf("malformed warnings broke the conflict warning: %v", err)
	}
}
