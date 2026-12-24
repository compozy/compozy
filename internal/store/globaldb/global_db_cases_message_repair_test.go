package globaldb

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
)

// Invariant: a message admission survives a failed ledger write and restart;
// deletion repairs the session's open facts before source rows disappear.
// Owner: globaldb savepoints; suite: TestCaseLedgerLifecycle.
func TestCaseMessageRepair(t *testing.T) {
	t.Parallel()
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
