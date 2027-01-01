package globaldb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// IT-012 keeps usage under the executing agent and charges the main agent's limits.
func checkMemberSpendTelemetry(t *testing.T, db *GlobalDB, project string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	activity, err := db.Instances().ReadActivity(ctx, agentinstance.ActivityQuery{
		ProfileID: store.DefaultProfileID, AgentName: "reviewer", WorkspaceIDs: []string{project}, Since: at,
	})
	if err != nil || len(activity.CostByProject) != 1 {
		t.Fatalf("member activity = %+v, %v", activity, err)
	}
	cost := activity.CostByProject[0]
	if cost.WorkspaceID != project || cost.Tokens != 20 || cost.USDEstimate != 1.25 {
		t.Fatalf("member project cost = %+v", cost)
	}
	agents, err := db.ListTokenUsageByAgent(ctx, store.OverviewDayQuery{
		ReadScope: store.ReadScope{
			ProfileID: store.DefaultProfileID,
		},
		SinceDay:    store.LocalDay(at),
		WorkspaceID: project,
	})
	if err != nil || len(agents) != 1 || agents[0].AgentName != "reviewer" || agents[0].TotalTokens != 20 {
		t.Fatalf("project usage by agent = %+v, %v", agents, err)
	}
}

func checkStoredSpendReceipt(t *testing.T, db *GlobalDB, id, want, project string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	owner, err := db.DailyBudgetSessionOwner(ctx, id)
	if err != nil || owner.InstanceID != want || owner.Unresolved {
		t.Fatalf("owner of %s = %+v, %v, want %q", id, owner, err, want)
	}
	candidates, err := db.ListUnresolvedSessionBudgetCandidates(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if id == "leaf" || id == "spawn" {
		if len(candidates) != 1 || candidates[0].InstanceID != want {
			t.Fatalf("potential owners of %s = %+v", id, candidates)
		}
	} else if len(candidates) != 0 {
		t.Fatalf("unexpected potential owners of %s = %+v", id, candidates)
	}
	stats := store.TokenStatsUpdate{
		SessionID: id, TurnID: "done", AgentName: "writer", TotalTokens: new(int64(20)),
		CostAmount: new(1.25), CostCurrency: new("USD"), CostStatus: "actual", CostSource: "agent_reported",
		Turns: 1, UpdatedAt: at,
	}
	daily := store.TokenUsageDailyUpdate{
		ProfileID: store.DefaultProfileID, Day: store.LocalDay(at), AgentName: stats.AgentName,
		TotalTokens: stats.TotalTokens, CostAmount: stats.CostAmount, CostCurrency: stats.CostCurrency,
		CostStatus: stats.CostStatus, CostSource: stats.CostSource, Turns: 1, UpdatedAt: at,
	}
	if id == "member" {
		stats.AgentName, daily.AgentName, daily.WorkspaceID = "reviewer", "reviewer", project
	}
	if accepted, err := db.RecordTokenUsageOnce(ctx, stats, daily); err != nil || !accepted {
		t.Fatalf("receipt for %s = %t, %v", id, accepted, err)
	}
	if err := db.BackfillDailyBudgetReceipt(ctx, stats, daily, true); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := db.DB().QueryRowContext(ctx,
		"SELECT instance_id FROM token_usage_receipts WHERE session_id=?", id).Scan(&got); err != nil || got != want {
		t.Fatalf("receipt owner for %s = %q, %v, want %q", id, got, err, want)
	}
}

func checkStoredSpendQueue(t *testing.T, db *GlobalDB, owner string, owned []string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	for _, id := range slices.Concat(owned, []string{"old"}) {
		held := id != "old"
		if allowed, _, err := db.Instances().AdmitDailyBudgetTurn(ctx, id); err != nil || allowed == held {
			t.Fatalf("admission for %s = %t, %v", id, allowed, err)
		}
		if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: id + "-input", SessionID: id, Text: "work", QueueCap: 2, Now: at,
			Origin: json.RawMessage(`{"kind":"session","session_id":"peer","hop":1}`),
		}); err != nil {
			t.Fatal(err)
		}
		checkStoredSpendDispatch(t, db, id, owner, held, at)
	}
	if _, claimed, err := db.ClaimNextSessionInput(ctx, "old", at); err != nil || !claimed {
		t.Fatalf("legacy provenance claim = %v, %v", claimed, err)
	}
	if n, err := db.Instances().HeldWakes(ctx, owner); err != nil || n != int64(len(owned)) {
		t.Fatalf("held wakes = %d, %v", n, err)
	}
	if err := db.Instances().SetDailyBudgetLimits(ctx, owner, agentinstance.DailyBudgetLimits{}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().Resume(ctx, owner, 10, true); err != nil {
		t.Fatal(err)
	}
	if ids, err := db.Instances().QueuedSessions(ctx, owner, ""); err != nil || !slices.Equal(ids, owned) {
		t.Fatalf("resumed queues = %v, %v", ids, err)
	}
}

func checkStoredSpendDispatch(t *testing.T, db *GlobalDB, id, owner string, held bool, at time.Time) {
	t.Helper()
	ctx := t.Context()
	q := sqlcgen.New(db.readDB)
	hold, err := q.GetSessionInputHold(ctx, id)
	if (held && (err != nil || hold.ID != owner)) || (!held && !errors.Is(err, sql.ErrNoRows)) {
		t.Fatalf("hold for %s = %+v, %v", id, hold, err)
	}
	if hold, err := db.SessionInputHold(ctx, id); err != nil || (hold != nil) != held ||
		(held && hold.InstanceID != owner) {
		t.Fatalf("queued hold for %s = %+v, %v", id, hold, err)
	}
	if _, found, err := db.PeekNextSessionInput(ctx, id); err != nil || found == held {
		t.Fatalf("peek for %s = %t, %v", id, found, err)
	}
	month := agentinstance.BudgetMonth(at)
	_, err = q.GetNextDispatchableSessionInput(ctx, sqlcgen.GetNextDispatchableSessionInputParams{
		SessionID: id, Month: month, QueuedStatus: "queued", DeferredWakeIds: "[]",
	})
	if (held && !errors.Is(err, sql.ErrNoRows)) || (!held && err != nil) {
		t.Fatalf("dispatch for %s = %v", id, err)
	}
	batch, err := q.ListDispatchableSessionInputs(ctx, sqlcgen.ListDispatchableSessionInputsParams{
		SessionID: id, Month: month, RowLimit: 2,
	})
	if err != nil || (len(batch) == 0) != held {
		t.Fatalf("batch for %s = %+v, %v", id, batch, err)
	}
}
