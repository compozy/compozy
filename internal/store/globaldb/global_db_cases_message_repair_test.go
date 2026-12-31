package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: a message admission survives a failed ledger write and restart;
// deletion repairs the session's open facts before source rows disappear.
// Owner: globaldb savepoints; suite: TestCaseLedgerLifecycle.
func TestCaseMessageRepair(t *testing.T) {
	t.Parallel()
	t.Run("Should resume a partially committed admission across many cases", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now()
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		repo := db.Cases()
		const total = 2*caseBackfillRowsPerWrite + 1
		for i := range total {
			id := seedBoundaryCase(t, db, workspace, fmt.Sprintf("message-%d", i))
			if err := repo.queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
				ID: "pick_" + id, CaseID: id, Kind: "pick", SessionID: parent, WholeSession: 1,
				WorkspaceID: workspace, ProfileID: store.DefaultProfileID, StartedAt: store.FormatTimestamp(at),
			}); err != nil {
				t.Fatal(err)
			}
		}
		req := promptAdmissionRequest(workspace, "recipient", "many", at.Add(time.Minute))
		req.Origin = []byte(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}`)
		if _, created, err := db.ClaimSessionPromptAdmission(ctx, req); err != nil || !created {
			t.Fatalf("created = %v, error = %v", created, err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE session_prompt_admissions SET state='dispatch_committed' WHERE id=?", req.ID); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := repo.Maintain(ctx, 100); err != nil {
				t.Fatal(err)
			}
		}
		interrupted := errors.New("stop before second commit")
		commits := 0
		fenced := store.ContextWithMutationCommitFence(ctx, func(context.Context) error {
			commits++
			if commits == 2 {
				return interrupted
			}
			return nil
		})
		if err := repo.Maintain(fenced, 100); !errors.Is(err, interrupted) {
			t.Fatalf("interrupted recovery returned %v", err)
		}
		attempts, err := repo.readQueries.ListCaseAdmissionAttempts(ctx, req.ID)
		if err != nil || len(attempts) < 1 || len(attempts) > caseBackfillRowsPerWrite {
			t.Fatalf("first batch = %d attempts, error = %v", len(attempts), err)
		}
		position, err := loadCaseBackfillPosition(ctx, repo.readQueries)
		if err != nil || position.Phase != "messages" || position.After != "" {
			t.Fatalf("partial position = %+v, error = %v", position, err)
		}
		if err := repo.Maintain(ctx, 100); err != nil {
			t.Fatal(err)
		}
		attempts, err = repo.readQueries.ListCaseAdmissionAttempts(ctx, req.ID)
		if err != nil || len(attempts) != total {
			t.Fatalf("recovered %d attempts, error = %v", len(attempts), err)
		}
	})
	t.Run("Should repair an admitted message after reopening the database", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		if _, err := db.DB().
			ExecContext(t.Context(), `CREATE TRIGGER fail_case_message BEFORE INSERT ON case_attempts WHEN NEW.kind='prompted' BEGIN SELECT RAISE(FAIL,'message fixture'); END`); err != nil {
			t.Fatal(err)
		}
		req := promptAdmissionRequest(workspace, "recipient", "message", at.Add(time.Minute))
		req.Origin = json.RawMessage(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn","hop":1}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created=%v err=%v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
		path := db.Path()
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		db = openGlobalDBForTest(t, path)
		if _, err := db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_case_message"); err != nil {
			t.Fatal(err)
		}
		if err := db.Cases().Maintain(t.Context(), 100); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Attempts) != 2 || len(snapshot.Gaps) != 0 {
			t.Fatalf("snapshot=%+v", snapshot)
		}
		revision := snapshot.Revision
		if err := db.Cases().Maintain(t.Context(), 100); err != nil {
			t.Fatal(err)
		}
		snapshot, err = db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Revision != revision {
			t.Fatal("repair replay changed revision")
		}
	})
	for _, writeFails := range []bool{false, true} {
		name := "Should end a message whose dispatch failed until its turn reports a result"
		if writeFails {
			name = "Should end an undelivered message when its failed ledger write is repaired"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			registerSubagentSession(t, db, workspace, "recipient", "", "", at)
			req := promptAdmissionRequest(workspace, "recipient", "refused", at.Add(time.Minute))
			req.Origin = json.RawMessage(
				`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn","hop":1}`,
			)
			if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
				t.Fatalf("created=%v err=%v", created, err)
			}
			if writeFails {
				if _, err := db.DB().
					ExecContext(t.Context(), `CREATE TRIGGER fail_undelivered BEFORE UPDATE ON case_attempts
WHEN NEW.last_status='unknown' BEGIN SELECT RAISE(FAIL,'undelivered fixture'); END`); err != nil {
					t.Fatal(err)
				}
			}
			failedAt := at.Add(2 * time.Minute)
			if err := db.CommitSessionPromptDispatch(
				t.Context(), workspace, "recipient", req.IdempotencyKey, failedAt,
			); err != nil {
				t.Fatal(err)
			}
			if err := db.MarkSessionPromptAdmissionIndeterminate(
				t.Context(), workspace, "recipient", req.IdempotencyKey, "driver refused", failedAt,
			); err != nil {
				t.Fatal(err)
			}
			if writeFails {
				if _, err := db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_undelivered"); err != nil {
					t.Fatal(err)
				}
				if err := db.Cases().Maintain(t.Context(), 100); err != nil {
					t.Fatal(err)
				}
			}
			message := loadPromptedAttempt(t, db, caseID)
			if message.Status != "unknown" || message.EndedAt != store.FormatTimestamp(failedAt) ||
				message.Error == nil || message.Error.Detail != "driver refused" {
				t.Fatalf("undelivered message=%+v error=%+v", message, message.Error)
			}
			activity := &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: req.TurnID}}
			if err := db.RecordCaseActivity(t.Context(), "recipient", activity, failedAt.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			var running bool
			if err := db.DB().QueryRowContext(t.Context(), `SELECT last_status='running' AND ended_at='' AND error=''
FROM case_attempts WHERE admission_id=?`, req.ID).Scan(&running); err != nil || !running {
				t.Fatalf("the message whose turn runs is not running again: err=%v", err)
			}
			doneAt := failedAt.Add(time.Minute)
			if err := db.RecordCaseTurnEnd(
				t.Context(), "recipient", req.TurnID, "completed", "", doneAt,
			); err != nil {
				t.Fatal(err)
			}
			message = loadPromptedAttempt(t, db, caseID)
			if message.Status != "completed" || message.EndedAt != store.FormatTimestamp(doneAt) ||
				message.Error != nil {
				t.Fatalf("late result=%+v error=%+v", message, message.Error)
			}
			if err := db.RecordCaseActivity(t.Context(), "recipient", activity, doneAt.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if message = loadPromptedAttempt(t, db, caseID); message.Status != "completed" {
				t.Fatalf("late activity reopened a finished message: %+v", message)
			}
		})
	}
	t.Run("Should not leave a sent message in the queue when its session stops without a result", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		req := promptAdmissionRequest(workspace, "recipient", "crashed", at.Add(time.Minute))
		req.Origin = json.RawMessage(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn","hop":1}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created=%v err=%v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateSessionState(t.Context(), store.SessionStateUpdate{
			ID: "recipient", State: globalDBSessionStateStopped, UpdatedAt: at.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		if message := loadPromptedAttempt(t, db, caseID); message.Status != "unknown" {
			t.Fatalf("message of a stopped session=%+v", message)
		}
	})
	t.Run("Should end a queued message whose dispatch failed", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		req := promptAdmissionRequest(workspace, "recipient", "queued", at.Add(time.Minute))
		req.Origin = json.RawMessage(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn","hop":1}`)
		_, entry, _, _, err := db.EnqueueAdmittedSessionInput(t.Context(), req, store.SessionInputQueueInsert{
			ID: "queued-entry", SessionID: "recipient", Text: "queued once", QueueCap: 10, Now: req.Now,
		})
		if err != nil {
			t.Fatal(err)
		}
		failedAt := at.Add(2 * time.Minute)
		if _, ok, err := db.ClaimNextSessionInput(t.Context(), "recipient", failedAt); err != nil || !ok {
			t.Fatalf("claimed=%v err=%v", ok, err)
		}
		if err := db.MarkSessionInputFailed(
			t.Context(), "recipient", entry.ID, "driver refused", failedAt,
		); err != nil {
			t.Fatal(err)
		}
		message := loadPromptedAttempt(t, db, caseID)
		if message.Status != "failed" || message.EndedAt != store.FormatTimestamp(failedAt) ||
			message.Error == nil || message.Error.Detail != "driver refused" {
			t.Fatalf("queued message=%+v error=%+v", message, message.Error)
		}
	})
	for _, repairFails := range []bool{false, true} {
		name := "Should repair delegation before deleting its parent"
		if repairFails {
			name = "Should still delete the parent when delegation repair fails"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			if _, err := db.DB().
				ExecContext(t.Context(), `CREATE TRIGGER fail_case_delegation_delete BEFORE INSERT ON case_attempts WHEN NEW.kind='delegated' BEGIN SELECT RAISE(FAIL,'delegation fixture'); END`); err != nil {
				t.Fatal(err)
			}
			reserveSubagent(t, db, workspace, parent, "delegate", at.Add(time.Minute))
			if !repairFails {
				if _, err := db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_case_delegation_delete"); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.DeleteSession(t.Context(), parent); err != nil {
				t.Fatal(err)
			}
			snapshot, err := db.Cases().Load(t.Context(), caseID)
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if repairFails {
				want = 1
			}
			if len(snapshot.Attempts) != want {
				t.Fatalf("attempts=%+v", snapshot.Attempts)
			}
			missing := false
			for _, gap := range snapshot.Gaps {
				if gap.Kind == "not_recorded" {
					missing = true
				}
			}
			if missing != repairFails {
				t.Fatalf("gaps=%+v", snapshot.Gaps)
			}
		})
	}
	t.Run("Should recover a message in another case and a changed delivery state", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now()
		first := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		maintainCaseLedger(t, db)
		req := promptAdmissionRequest(workspace, "recipient", "partial", at.Add(time.Second))
		req.Origin = []byte(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created = %v, error = %v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(),
			workspace,
			req.SessionID,
			req.IdempotencyKey,
			req.Now,
		); err != nil {
			t.Fatal(err)
		}
		second := seedBoundaryCase(t, db, workspace, "LIFECYCLE-2")
		q := sqlcgen.New(db.DB())
		if err := q.InsertCaseAttempt(t.Context(), sqlcgen.InsertCaseAttemptParams{
			ID: "second-pick", CaseID: second, Kind: "pick", SessionID: parent, WholeSession: 1,
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace, LastStatus: "running",
			StartedAt: store.FormatTimestamp(at),
		}); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		for _, id := range []string{first, second} {
			if _, err := q.GetCaseAttempt(t.Context(), "prompted_"+req.ID+"_"+id); err != nil {
				t.Fatalf("case %s missing prompted attempt: %v", id, err)
			}
		}
		// The sender reaches the second case only through its whole-session attempt.
		missing := "prompted_" + req.ID + "_" + second
		if _, err := db.DB().ExecContext(t.Context(), "DELETE FROM case_attempts WHERE id = ?", missing); err != nil {
			t.Fatal(err)
		}
		cutoff := store.FormatTimestamp(at.Add(-48 * time.Hour))
		candidates, err := db.Cases().listCaseRecoveryAdmissions(t.Context(), cutoff, "", 100)
		if err != nil || len(candidates) != 1 || candidates[0] != req.ID {
			t.Fatalf("whole-session candidates = %v, error = %v", candidates, err)
		}
		maintainCaseLedger(t, db)
		if _, err := q.GetCaseAttempt(t.Context(), missing); err != nil {
			t.Fatalf("whole-session attribution did not recover: %v", err)
		}
		// Bypass the normal case write to simulate a missed indeterminate transition.
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE session_prompt_admissions SET state='indeterminate', indeterminate_reason='fixture' WHERE id=?", req.ID); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		for _, id := range []string{first, second} {
			a, err := q.GetCaseAttempt(t.Context(), "prompted_"+req.ID+"_"+id)
			if err != nil || a.LastStatus != "unknown" || a.EndedAt == "" {
				t.Fatalf("case %s changed attempt = %+v, error = %v", id, a, err)
			}
		}
	})
	t.Run("Should skip admissions in sessions with unrelated past case work", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now()
		first := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		older := seedBoundaryCase(t, db, workspace, "older-case")
		q := sqlcgen.New(db.DB())
		for _, sessionID := range []string{parent, "recipient"} {
			a := sqlcgen.InsertCaseAttemptParams{
				ID: "older-" + sessionID, CaseID: older, Kind: "pick", SessionID: sessionID,
				ProfileID: store.DefaultProfileID, WorkspaceID: workspace, LastStatus: "completed",
				StartedAt: store.FormatTimestamp(at.Add(-time.Hour)), EndedAt: store.FormatTimestamp(at),
			}
			if err := q.InsertCaseAttempt(t.Context(), a); err != nil {
				t.Fatal(err)
			}
			if err := q.InsertCaseAttemptTurn(t.Context(), sqlcgen.InsertCaseAttemptTurnParams{
				SessionID: sessionID, AttemptID: a.ID, TurnID: "older-turn",
				Rule: "picked_turn", StartedAt: a.StartedAt, EndedAt: a.EndedAt, Outcome: "completed",
			}); err != nil {
				t.Fatal(err)
			}
		}
		maintainCaseLedger(t, db)
		for suffix, origin := range map[string]string{
			"handoff":  `{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}`,
			"operator": `{"kind":"operator"}`,
		} {
			req := promptAdmissionRequest(workspace, "recipient", suffix, at.Add(time.Minute))
			req.Origin = []byte(origin)
			if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
				t.Fatalf("created = %v, error = %v", created, err)
			}
			if err := db.CommitSessionPromptDispatch(
				t.Context(),
				workspace,
				req.SessionID,
				req.IdempotencyKey,
				req.Now,
			); err != nil {
				t.Fatal(err)
			}
		}
		candidates, err := db.Cases().
			listCaseRecoveryAdmissions(t.Context(), store.FormatTimestamp(at.Add(-48*time.Hour)), "", 100)
		if err != nil || len(candidates) != 0 {
			t.Fatalf("unrelated past work caused replay: candidates = %v, error = %v", candidates, err)
		}
		if _, err := q.GetCaseAttempt(t.Context(), "prompted_admission-handoff_"+first); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), older)
		if err != nil || len(snapshot.Attempts) != 2 {
			t.Fatalf("older case attempts = %d, error = %v", len(snapshot.Attempts), err)
		}
	})
	t.Run("Should repair an undelivered message after the receiving turn changes", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now()
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE sessions SET state='active', activity_json='{"turn_id":"picked-turn"}' WHERE id=?`, parent); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		req := promptAdmissionRequest(workspace, parent, "undelivered", at.Add(time.Minute))
		req.Origin = []byte(`{"kind":"operator"}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created = %v, error = %v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(),
			workspace,
			req.SessionID,
			req.IdempotencyKey,
			req.Now,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE sessions SET activity_json='{"turn_id":"unrelated-turn"}' WHERE id=?`, parent); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE session_prompt_admissions SET state='indeterminate', indeterminate_reason='fixture' WHERE id=?", req.ID); err != nil {
			t.Fatal(err)
		}
		maintainCaseLedger(t, db)
		a, err := db.Cases().readQueries.GetCaseAttempt(t.Context(), "prompted_"+req.ID+"_"+caseID)
		if err != nil || a.LastStatus != "unknown" || a.EndedAt == "" {
			t.Fatalf("undelivered attempt = %+v, error = %v", a, err)
		}
		candidates, err := db.Cases().
			listCaseRecoveryAdmissions(t.Context(), store.FormatTimestamp(at.Add(-48*time.Hour)), "", 100)
		if err != nil || len(candidates) != 0 {
			t.Fatalf("settled delivery caused replay: candidates = %v, error = %v", candidates, err)
		}
	})
	t.Run("Should recover a later message that becomes eligible in the same maintenance pass", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now().Add(-47 * time.Hour)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		registerSubagentSession(t, db, workspace, "leaf", "", "", at)
		maintainCaseLedger(t, db)

		first := promptAdmissionRequest(workspace, "recipient", "chain-1", at.Add(time.Minute))
		first.Origin = []byte(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}`)
		second := promptAdmissionRequest(workspace, "leaf", "chain-2", at.Add(2*time.Minute))
		second.Origin = []byte(`{"kind":"session","session_id":"recipient","sender_turn_id":"turn-chain-1"}`)
		for _, req := range []*store.SessionPromptAdmissionRequest{&first, &second} {
			if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), *req); err != nil || !created {
				t.Fatalf("created = %v, error = %v", created, err)
			}
			// Simulate a committed admission whose case write was missed.
			if _, err := db.DB().
				ExecContext(t.Context(), "UPDATE session_prompt_admissions SET state='dispatch_committed' WHERE id=?", req.ID); err != nil {
				t.Fatal(err)
			}
		}
		repo := db.Cases()
		for range 2 {
			if err := repo.Maintain(t.Context(), 100); err != nil {
				t.Fatal(err)
			}
		}
		position, err := loadCaseBackfillPosition(t.Context(), repo.readQueries)
		if err != nil || position.Phase != "messages" {
			t.Fatalf("position = %+v, error = %v", position, err)
		}
		if err := repo.Maintain(t.Context(), 100); err != nil {
			t.Fatal(err)
		}
		for _, req := range []*store.SessionPromptAdmissionRequest{&first, &second} {
			if _, err := repo.readQueries.GetCaseAttempt(t.Context(), "prompted_"+req.ID+"_"+caseID); err != nil {
				t.Fatalf("message %s did not recover in this phase: %v", req.ID, err)
			}
		}
		position, err = loadCaseBackfillPosition(t.Context(), repo.readQueries)
		if err != nil || position.Phase != "pull_requests" {
			t.Fatalf("position = %+v, error = %v", position, err)
		}
	})
}

func loadPromptedAttempt(t *testing.T, db *GlobalDB, caseID string) cases.AttemptRecord {
	t.Helper()
	snapshot, err := db.Cases().Load(t.Context(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	for index := range snapshot.Attempts {
		if snapshot.Attempts[index].Kind == "prompted" {
			return snapshot.Attempts[index]
		}
	}
	t.Fatalf("no prompted attempt in %+v", snapshot.Attempts)
	return cases.AttemptRecord{}
}
