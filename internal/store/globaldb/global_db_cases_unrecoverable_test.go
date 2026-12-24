package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// Invariant: restarting cannot manufacture a lost transient observation.
// Owner: globaldb savepoints; suite: TestCaseLedgerLifecycle.
func TestCaseUnrecoverableWrites(t *testing.T) {
	t.Parallel()
	for _, transition := range []string{"stall", "refused", "turn_end", "session_deleted"} {
		t.Run("Should retain the missing "+transition+" after restart", func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			trigger := ""
			switch transition {
			case "stall":
				trigger = `CREATE TRIGGER fail_case_observation BEFORE INSERT ON case_facts WHEN NEW.kind='stall_detected' BEGIN SELECT RAISE(FAIL,'fixture'); END`
			case "refused":
				trigger = `CREATE TRIGGER fail_case_observation BEFORE INSERT ON case_attempts WHEN NEW.kind='delegated' BEGIN SELECT RAISE(FAIL,'fixture'); END`
			case "turn_end":
				trigger = `CREATE TRIGGER fail_case_observation BEFORE UPDATE ON case_attempt_turns BEGIN SELECT RAISE(FAIL,'fixture'); END`
			case "session_deleted":
				if err := db.RecordCaseTurnEnd(
					t.Context(),
					parent,
					"picked-turn",
					"completed",
					"",
					at.Add(time.Minute),
				); err != nil {
					t.Fatal(err)
				}
				trigger = `CREATE TRIGGER fail_case_observation BEFORE UPDATE OF session_deleted_at ON case_attempts BEGIN SELECT RAISE(FAIL,'fixture'); END`
			}
			if _, err := db.DB().ExecContext(t.Context(), trigger); err != nil {
				t.Fatal(err)
			}
			var err error
			switch transition {
			case "stall":
				err = db.RecordCaseActivity(
					t.Context(),
					parent,
					&store.SessionLivenessMeta{
						StallState: store.SessionStallStateDetected,
						Activity:   &store.SessionActivityMeta{TurnID: "picked-turn", LastActivityAt: &at},
					},
					at.Add(2*time.Minute),
				)
			case "refused":
				err = db.RecordCaseRefusal(
					t.Context(),
					store.CaseRefusal{
						ID:        "refused",
						SessionID: parent,
						TurnID:    "picked-turn",
						AgentName: "Reviewer",
						Error:     "capacity",
					},
				)
			case "turn_end":
				err = db.RecordCaseTurnEnd(t.Context(), parent, "picked-turn", "completed", "", at.Add(2*time.Minute))
			case "session_deleted":
				err = db.DeleteSession(t.Context(), parent)
			}
			if err != nil {
				t.Fatalf("owner failed: %v", err)
			}
			path := db.Path()
			if err := db.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			db = openGlobalDBForTest(t, path)
			if _, err := db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_case_observation"); err != nil {
				t.Fatal(err)
			}
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatal(err)
			}
			facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
			if err != nil {
				t.Fatal(err)
			}
			missing := 0
			for _, fact := range facts {
				if fact.Kind == "write_missing" {
					missing++
				}
				if fact.Kind == "write_repaired" {
					t.Fatal("lost observation marked repaired")
				}
			}
			if missing != 1 {
				t.Fatalf("missing facts=%d", missing)
			}
			if transition == "session_deleted" {
				snapshot, err := db.Cases().Load(t.Context(), caseID)
				if err != nil {
					t.Fatal(err)
				}
				if !snapshot.Attempts[0].Deleted || snapshot.Attempts[0].DeletedAt != "" ||
					snapshot.Attempts[0].Status != "completed" {
					t.Fatalf("attempt=%+v", snapshot.Attempts[0])
				}
			}
		})
	}
}
