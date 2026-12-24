package globaldb

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: a resumed child retains its earlier stall and receives settlement;
// a wake joins only the caller selected by the durable wake message ID.
// Owner: globaldb lifecycle; suite: TestCaseLedgerLifecycle.
func TestCaseResumedSettlement(t *testing.T) {
	t.Parallel()
	t.Run("Should settle the resumed attempt and retain the historical stall", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		reserveSubagent(t, db, workspace, parent, "delegate", at.Add(time.Minute))
		registerSubagentSession(t, db, workspace, "child", parent, "", at)
		if _, err := db.LinkChild(t.Context(), "delegate", "child", at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		meta := &store.SessionLivenessMeta{
			StallState: store.SessionStallStateDetected,
			Activity:   &store.SessionActivityMeta{TurnID: "child-turn", LastActivityAt: &at},
		}
		if err := db.RecordCaseActivity(t.Context(), "child", meta, at.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		req := promptAdmissionRequest(workspace, "child", "resume", at.Add(3*time.Minute))
		req.Origin = json.RawMessage(`{"kind":"operator"}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created=%v err=%v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
		if _, changed, err := db.FinalizeSubagent(
			t.Context(),
			store.SubagentFinalize{
				ID:        "delegate",
				Status:    store.SubagentStatusCompleted,
				SettledAt: at.Add(4 * time.Minute),
			},
		); err != nil ||
			!changed {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		snapshot, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Attempts) != 3 || snapshot.Attempts[1].Status != "stalled" ||
			snapshot.Attempts[2].Status != "completed" {
			t.Fatalf("attempts=%+v", snapshot.Attempts)
		}
		value := cases.Assemble(&snapshot)
		if value.State == "stalled" || value.Counts.Stalls != 1 {
			t.Fatalf("state=%s counts=%+v", value.State, value.Counts)
		}
		// Stopping a session that already settled updates its row, and that is no work.
		if _, changed, err := db.UpdateSubagentChildActivity(
			t.Context(), "delegate", store.SubagentChildActivityStopped, at.Add(time.Hour),
		); err != nil || !changed {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		if err := db.UpdateSessionState(t.Context(), store.SessionStateUpdate{
			ID: "child", State: globalDBSessionStateStopped, UpdatedAt: at.Add(time.Hour),
			AttentionTransition: true,
		}); err != nil {
			t.Fatal(err)
		}
		snapshot, err = db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		stopped := cases.Assemble(&snapshot)
		if stopped.UpdatedAt != value.UpdatedAt || stopped.ClosedAt != value.ClosedAt {
			t.Fatalf("stop moved the end: updated %q to %q, closed %q to %q",
				value.UpdatedAt, stopped.UpdatedAt, value.ClosedAt, stopped.ClosedAt)
		}
	})
	t.Run("Should join a wake by message identity and ignore an unrelated queue entry", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		reserveSubagent(t, db, workspace, parent, "delegate", at.Add(time.Minute))
		if _, err := db.DB().ExecContext(
			t.Context(),
			`INSERT INTO session_subagent_wakes (wake_message_id, workspace_id, parent_session_id, state, route, created_at, updated_at)
			VALUES ('wake', ?, ?, 'open', 'queue', ?, ?)`,
			workspace, parent, store.FormatTimestamp(at), store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE session_subagents SET wake_message_id='wake' WHERE id='delegate'`); err != nil {
			t.Fatal(err)
		}
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"record wake fixture",
			func(exec globalSQLExecutor) error {
				recordCaseQueueTurn(
					t.Context(),
					exec,
					&store.SessionInputQueueEntry{ID: "queue", MessageID: "wake"},
					"wake-turn",
					at.Add(2*time.Minute),
				)
				recordCaseQueueTurn(
					t.Context(),
					exec,
					&store.SessionInputQueueEntry{ID: "unrelated", MessageID: "other"},
					"other-turn",
					at.Add(3*time.Minute),
				)
				return nil
			},
		); err != nil {
			t.Fatal(err)
		}
		turns, err := db.SessionRepo.readQueries.ListCaseAttemptTurns(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(
			turns,
			func(turn sqlcgen.CaseAttemptTurn) bool { return turn.TurnID == "wake-turn" && turn.Rule == "wake_turn" },
		) ||
			slices.ContainsFunc(turns, func(turn sqlcgen.CaseAttemptTurn) bool { return turn.TurnID == "other-turn" }) {
			t.Fatalf("turns=%+v", turns)
		}
	})
}
