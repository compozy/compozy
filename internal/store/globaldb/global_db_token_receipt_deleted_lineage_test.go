package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestTokenUsageReceiptPreservesOwnedDescendantAfterPlainDelete(t *testing.T) {
	t.Run("Should count a surviving descendant's missing receipt after reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "deleted-lineage.db")
		at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
		db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return at }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Errorf("close lineage registry: %v", err)
			}
		})
		instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "writer", CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		const main = "budget-lineage-main"
		const middle = "budget-lineage-middle"
		const leaf = "budget-lineage-leaf"
		const side = "budget-lineage-side"
		stamp := store.FormatTimestamp(at)
		for _, entry := range []struct{ id, parent, instance, kind string }{
			{main, "", instance.ID, ""},
			{middle, main, "", "spawn"},
			{leaf, middle, "", "spawn"},
			{"budget-lineage-fork", middle, "", "fork"},
			{side, main, "", "side"},
		} {
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO sessions
				(id, profile_id, scope, agent_name, workspace_id, session_type, state,
				 parent_session_id, root_session_id, instance_id, lineage_kind, created_at, updated_at)
				VALUES (?, ?, 'global', 'writer', '', 'user', 'stopped', NULLIF(?,''), ?,
				 NULLIF(?,''), ?, ?, ?)`,
				entry.id, store.DefaultProfileID, entry.parent, main, entry.instance, entry.kind, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Instances().BindMain(ctx, instance.ID, main); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, middle); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err = OpenGlobalDB(ctx, path, WithClock(func() time.Time { return at }))
		if err != nil {
			t.Fatal(err)
		}
		candidates, err := db.ListDailyBudgetReconcileSessions(ctx, instance.ID)
		if err != nil || len(candidates) != 2 || candidates[0].ID != leaf || candidates[1].ID != main {
			t.Fatalf("restart recovery candidates = %+v, err=%v; want the owned leaf and main", candidates, err)
		}
		for _, sessionID := range []string{leaf, "budget-lineage-fork", side} {
			stats := store.TokenStatsUpdate{SessionID: sessionID, TurnID: "pending-completion",
				AgentName: "writer", TotalTokens: new(int64(7)), CostStatus: "unknown",
				CostSource: "none", Turns: 1, UpdatedAt: at}
			daily := store.TokenUsageDailyUpdate{ProfileID: store.DefaultProfileID, Day: store.LocalDay(at),
				AgentName: stats.AgentName, TotalTokens: stats.TotalTokens, CostStatus: stats.CostStatus,
				CostSource: stats.CostSource, Turns: 1, UpdatedAt: at}
			for range 2 {
				if err := db.BackfillDailyBudgetReceipt(ctx, stats, daily, true); err != nil {
					t.Fatal(err)
				}
			}
		}
		usage, err := db.Instances().ReadDailyBudgetUsage(ctx, instance.ID, at)
		if err != nil || usage.Tokens != 7 {
			t.Fatalf("instance usage = %+v, err=%v, want only the owned leaf's 7 tokens", usage, err)
		}
		if err := db.Instances().SetDailyBudgetLimits(ctx, instance.ID, agentinstance.DailyBudgetLimits{
			Tokens: new(int64(7)),
		}); err != nil {
			t.Fatal(err)
		}
		if allowed, trip, err := db.Instances().AdmitDailyBudgetTurn(ctx, main); err != nil || allowed || trip == nil {
			t.Fatalf("main at cap: allowed=%v trip=%+v err=%v", allowed, trip, err)
		}
		if allowed, trip, err := db.Instances().AdmitDailyBudgetTurn(ctx, side); err != nil || !allowed || trip != nil {
			t.Fatalf("side chat with paused parent: allowed=%v trip=%+v err=%v", allowed, trip, err)
		}
		assertBudgetSideQueueIsolation(t, db, instance.ID, leaf, side, at)
		var catalogEntries int
		if err := db.DB().
			QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE id=?`, middle).
			Scan(&catalogEntries); err != nil ||
			catalogEntries != 0 {
			t.Fatalf("deleted catalog entries=%d err=%v, want the parent still deleted", catalogEntries, err)
		}
	})
}

func assertBudgetSideQueueIsolation(t *testing.T, db *GlobalDB, instanceID, leaf, side string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	for _, id := range []string{leaf, side} {
		if _, err := db.DB().ExecContext(ctx, `UPDATE sessions SET state='active' WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: id + "-input", SessionID: id, Text: "agent input",
			Origin: json.RawMessage(`{"kind":"session","session_id":"peer","hop":1}`), QueueCap: 2, Now: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []struct {
		id  string
		app bool
	}{{id: "operator"}, {id: "app", app: true}} {
		if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: input.id, SessionID: leaf, Text: "interactive input", HumanIngress: true, AppIngress: input.app,
			QueueCap: 3, Now: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if held, err := db.Instances().HeldWakes(ctx, instanceID); err != nil || held != 2 {
		t.Fatalf("held wakes = %d, %v; want the owned leaf's agent and app inputs", held, err)
	}
	if metrics, err := db.Instances().
		Metrics(ctx, store.DefaultProfileID, ""); err != nil ||
		metrics.HeldInputCount != 2 {
		t.Fatalf("held input metrics = %+v, %v; want the owned leaf's agent and app inputs", metrics, err)
	}
	if _, promoted, err := db.PromoteQueuedAgentSessionInputToSteer(
		ctx,
		side,
		side+"-input",
		"live-turn",
		at,
	); err != nil ||
		!promoted {
		t.Fatalf("side promotion = %t, %v; want allowed", promoted, err)
	}
	if _, reserved, err := db.ReserveSessionSteer(ctx, side, side+"-input", at); err != nil || !reserved {
		t.Fatalf("side reservation = %t, %v; want allowed", reserved, err)
	}
	if err := db.Instances().
		SetDailyBudgetLimits(ctx, instanceID, agentinstance.DailyBudgetLimits{Tokens: new(int64(8))}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().Resume(ctx, instanceID, 10, true); err != nil {
		t.Fatal(err)
	}
	if sessions, err := db.Instances().
		QueuedSessions(ctx, instanceID, ""); err != nil || len(sessions) != 1 ||
		sessions[0] != leaf {
		t.Fatalf("post-resume queues = %v, %v; want the owned leaf behind the deleted parent", sessions, err)
	}
	assertBudgetRecoveryPreservesManualSideHold(t, db, instanceID, leaf, side, at)
}

func assertBudgetRecoveryPreservesManualSideHold(
	t *testing.T,
	db *GlobalDB,
	instanceID, leaf, side string,
	at time.Time,
) {
	t.Helper()
	ctx := t.Context()
	if _, err := db.Instances().Pause(ctx, instanceID, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := db.QuarantineDailyBudgetInstance(ctx, instanceID); err != nil {
		t.Fatal(err)
	}
	if allowed, _, err := db.Instances().AdmitDailyBudgetTurn(ctx, leaf); err != nil || allowed {
		t.Fatalf("owned admission with pending recovery = %t, %v; want blocked", allowed, err)
	}
	if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
		ID: "side-manual-hold", SessionID: side, Text: "agent input",
		Origin: json.RawMessage(`{"kind":"session","session_id":"another-peer","hop":1}`), QueueCap: 2, Now: at,
	}); err != nil {
		t.Fatal(err)
	}
	if hold, err := db.SessionInputHold(ctx, side); err != nil || hold == nil || hold.Reason != "manual" {
		t.Fatalf("side manual hold = %+v, %v; want the preexisting pause", hold, err)
	}
	if held, err := db.Instances().HeldWakes(ctx, instanceID); err != nil || held != 3 {
		t.Fatalf(
			"held wakes with manual and recovery fences = %d, %v; want the two leaf inputs and the side input",
			held,
			err,
		)
	}
}

func checkTriageReceiptOwnerAfterRotation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "triage-owner.db")
	copyCurrentSchemaGlobalDBSeed(t, path)
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	open := func(now time.Time) *GlobalDB {
		t.Helper()
		db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open(at)
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "triage-origin", "main")
	instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
		PermissionCeiling: "{}", CreatedByKind: "human",
	}, main, 10)
	if err != nil {
		t.Fatal(err)
	}
	registerTriageReceiptSessions(t, db, workspace, main, at)
	count, err := db.Instances().RotationAdmissionCount(ctx, main)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Instances().PublishRotation(ctx, agentinstance.RotationPublication{
		InstanceID: instance.ID, PredecessorID: main, SuccessorID: "next", AdmissionCount: count,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	db = open(at.AddDate(0, 0, 1))
	for id, want := range map[string]string{"triage": instance.ID, "system": "", "user": "", "foreign": ""} {
		owner, err := db.DailyBudgetSessionOwner(ctx, id)
		if err != nil || owner.Unresolved || owner.InstanceID != want {
			t.Fatalf("budget owner for %s = %+v, error %v, want %q", id, owner, err, want)
		}
	}
	candidates, err := db.ListDailyBudgetReconcileSessions(ctx, instance.ID)
	if err != nil || len(candidates) != 3 || candidates[0].ID != main || candidates[1].ID != "next" ||
		candidates[2].ID != "triage" || candidates[2].InstanceID != instance.ID || candidates[2].UnresolvedOwner {
		t.Fatalf("expected both main sessions and their triage session, got %+v, error %v", candidates, err)
	}
	stats := store.TokenStatsUpdate{SessionID: "triage", TurnID: "turn-triage",
		AgentName: "coder", TotalTokens: new(int64(7)), CostStatus: "unknown",
		CostSource: "none", Turns: 1, UpdatedAt: at}
	daily := store.TokenUsageDailyUpdate{ProfileID: instance.ProfileID, Day: store.LocalDay(at),
		WorkspaceID: workspace, AgentName: stats.AgentName, TotalTokens: stats.TotalTokens,
		CostStatus: stats.CostStatus, CostSource: stats.CostSource, Turns: 1, UpdatedAt: at}
	for range 2 {
		if err := db.BackfillDailyBudgetReceipt(ctx, stats, daily, true); err != nil {
			t.Fatal(err)
		}
	}
	for day, want := range []int64{7, 0} {
		usage, err := db.Instances().ReadDailyBudgetUsage(ctx, instance.ID, at.AddDate(0, 0, day))
		if err != nil || usage.Tokens != want {
			t.Fatalf("day %d usage = %+v, error %v, want %d tokens", day, usage, err, want)
		}
	}
}

func registerTriageReceiptSessions(t *testing.T, db *GlobalDB, workspace, main string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	next := store.SessionInfo{
		ProfileID: store.DefaultProfileID, ID: "next", AgentName: "coder", WorkspaceID: workspace,
		Provider: "claude", RuntimeStatus: store.SessionRuntimeUnbound, State: "active",
		CreatedAt: at, UpdatedAt: at,
	}
	if err := db.RegisterSession(ctx, &next); err != nil {
		t.Fatal(err)
	}
	other := registerWorkspaceForGlobalTests(t, db, "other", t.TempDir())
	stamp := store.FormatTimestamp(at)
	for _, row := range []struct{ id, kind, workspace string }{
		{"triage", "triage", workspace}, {"system", "system", workspace},
		{"user", "user", workspace}, {"foreign", "triage", other},
	} {
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO sessions
			(id,profile_id,scope,agent_name,workspace_id,session_type,state,parent_session_id,
			root_session_id,lineage_kind,created_at,updated_at)
			VALUES (?,?,'workspace','coder',?,?,'stopped',?,?,'provenance',?,?)`,
			row.id, store.DefaultProfileID, row.workspace, row.kind, main, main, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
}

// IT-012 uses one session tree for receipts, reconciliation, admission and queue dispatch.
func checkStoredSpendOwners(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	db.now = func() time.Time { return at }
	setupDailyBudgetBellFixture(t, db, at)
	const owner = "receipt-bell"
	const main = "receipt-bell-main"
	limits := agentinstance.MonthlyBudgetLimits{Tokens: 1000, USD: 100}
	if err := db.SetGlobalMonthlyBudget(ctx, limits); err != nil {
		t.Fatal(err)
	}
	if err := db.Instances().SetMonthlyBudget(ctx, store.DefaultProfileID, owner, limits); err != nil {
		t.Fatal(err)
	}
	peer, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "peer", CreatedByKind: "human", PermissionCeiling: "{}",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, "UPDATE sessions SET spend_instance_id=? WHERE id=?", peer.ID, main); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, parent, spend string
		kind              store.LineageKind
	}{
		{"spawn", main, "", store.LineageKindSpawn},
		{"goal", main, owner, store.LineageKindProvenance},
		{"member", main, owner, store.LineageKindProvenance},
		{"old", main, "", store.LineageKindProvenance},
		{"deleted", main, owner, store.LineageKindProvenance},
		{"leaf", "deleted", "", store.LineageKindSpawn},
	} {
		session := store.SessionInfo{
			ID: row.id, ProfileID: store.DefaultProfileID, AgentName: "writer", State: "active",
			SessionType: "user", RuntimeStatus: store.SessionRuntimeUnbound, SpendInstanceID: row.spend,
			Lineage:   &store.SessionLineage{Kind: row.kind, ParentSessionID: row.parent, RootSessionID: main, SpawnDepth: 1},
			CreatedAt: at, UpdatedAt: at,
		}
		if row.kind == store.LineageKindSpawn {
			session.SessionType = "spawned"
		}
		if row.parent != main {
			session.Lineage.SpawnDepth = 2
		}
		if err := db.RegisterSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
		session.SpendInstanceID = peer.ID
		if err := db.RegisterSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteSession(ctx, "deleted"); err != nil {
		t.Fatal(err)
	}
	owned := []string{"goal", "leaf", "member", main, "spawn"}
	for _, scope := range []string{"", owner, peer.ID} {
		rows, err := db.ListDailyBudgetReconcileSessions(ctx, scope)
		want := owned
		if scope == peer.ID {
			want = nil
		}
		if err != nil || len(rows) != len(want) {
			t.Fatalf("reconcile scope %q = %+v, %v", scope, rows, err)
		}
		for i, row := range rows {
			if row.ID != want[i] || row.InstanceID != owner || row.UnresolvedOwner {
				t.Fatalf("reconcile scope %q row %d = %+v", scope, i, row)
			}
		}
	}
	for _, id := range owned {
		checkStoredSpendReceipt(t, db, id, owner, at)
	}
	checkStoredSpendReceipt(t, db, "old", "", at)
	usage, err := db.Instances().ReadDailyBudgetUsage(ctx, owner, at)
	if err != nil || usage.Tokens != 100 || usage.USD == nil || usage.USD.FloatString(2) != "6.25" {
		t.Fatalf("daily usage = %+v, %v", usage, err)
	}
	for _, scope := range []string{owner, agentinstance.GlobalBudgetScope} {
		status, err := db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, scope)
		if err != nil || status.UsedTokens != 100 || status.UsedUSD != 6.25 {
			t.Fatalf("monthly scope %q = %+v, %v", scope, status, err)
		}
	}
	checkStoredSpendQueue(t, db, owner, owned, at)
}

func checkStoredSpendReceipt(t *testing.T, db *GlobalDB, id, want string, at time.Time) {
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
	q := sqlcgen.New(db.readDB)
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
