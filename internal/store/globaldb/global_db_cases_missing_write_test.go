package globaldb

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: one missing write is one open row, facts that keep failing do not starve the others, and a
// fact with nothing left to write is closed.
// Owner: globaldb savepoints; suite: TestCaseLedgerLifecycle.
func TestCaseMissingWrites(t *testing.T) {
	t.Parallel()
	admit := func(t *testing.T, db *GlobalDB, workspace, recipient, suffix, sender string, at time.Time) {
		t.Helper()
		req := promptAdmissionRequest(workspace, recipient, suffix, at)
		req.Origin = json.RawMessage(
			`{"kind":"session","session_id":"` + sender + `","sender_turn_id":"picked-turn","hop":1}`,
		)
		if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(t *testing.T, db *GlobalDB, query string) {
		t.Helper()
		if _, err := db.DB().ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	repair := func(t *testing.T, db *GlobalDB, limit int, at time.Time) {
		t.Helper()
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"repair fixture",
			func(tx globalSQLExecutor) error { return repairCaseFacts(t.Context(), tx, limit, at) },
		); err != nil {
			t.Fatal(err)
		}
	}
	count := func(t *testing.T, db *GlobalDB, caseID, kind string) int {
		t.Helper()
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for index := range facts {
			if facts[index].Kind == kind {
				total++
			}
		}
		return total
	}

	t.Run("Should keep one row for a write that fails again", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_prompted BEFORE INSERT ON case_attempts WHEN NEW.kind='prompted' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		before := caseUpdatedAt(t, db, caseID)
		admit(t, db, workspace, "recipient", "message", parent, at.Add(time.Minute))
		for range 3 {
			repair(t, db, 100, at.Add(2*time.Minute))
		}
		if updated := caseUpdatedAt(t, db, caseID); updated != before {
			t.Fatalf("updated=%s, want %s: a missing record is no work", updated, before)
		}
		if missing, repaired := count(t, db, caseID, caseFactWriteMissing),
			count(t, db, caseID, caseFactWriteRepaired); missing != 1 || repaired != 0 {
			t.Fatalf("missing=%d repaired=%d, want 1 and 0", missing, repaired)
		}
	})

	t.Run("Should reach a newer fact behind a batch that always fails", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "failing", "", "", at)
		registerSubagentSession(t, db, workspace, "healthy", "", "", at)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_always BEFORE INSERT ON case_attempts WHEN NEW.session_id='failing' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		exec(
			t,
			db,
			`CREATE TRIGGER fail_once BEFORE INSERT ON case_attempts WHEN NEW.session_id='healthy' BEGIN SELECT RAISE(FAIL,'fixture'); END`,
		)
		admit(t, db, workspace, "failing", "failing", parent, at.Add(time.Minute))
		admit(t, db, workspace, "healthy", "healthy", parent, at.Add(2*time.Minute))
		exec(t, db, `DROP TRIGGER fail_once`)
		for index := range 100 {
			if err := sqlcgen.New(db.DB()).InsertCaseFact(t.Context(), sqlcgen.InsertCaseFactParams{
				ID:     fmt.Sprintf("stuck-%03d", index),
				CaseID: caseID,
				Kind:   caseFactWriteMissing,
				At:     store.FormatTimestamp(at),
				Detail: `{"transition":"message","source_id":"admission-failing"}`,
			}); err != nil {
				t.Fatal(err)
			}
		}
		repair(t, db, 100, at.Add(3*time.Minute))
		repair(t, db, 100, at.Add(4*time.Minute))
		if repaired := count(t, db, caseID, caseFactWriteRepaired); repaired != 1 {
			t.Fatalf("repaired=%d, want the healthy message", repaired)
		}
		want := store.FormatTimestamp(at.Add(2 * time.Minute))
		if updated := caseUpdatedAt(t, db, caseID); updated != want {
			t.Fatalf("updated=%s, want the time of the message %s and not of its repair", updated, want)
		}
	})

	t.Run("Should close what has nothing to write and skip a gone source", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		admit(t, db, workspace, parent, "self", parent, at.Add(time.Minute))
		for id, detail := range map[string]string{
			"self": `{"transition":"message","source_id":"admission-self"}`,
			"gone": `{"transition":"pull_request","source_id":"workspace\nrepo\nbranch"}`,
		} {
			if err := sqlcgen.New(db.DB()).InsertCaseFact(t.Context(), sqlcgen.InsertCaseFactParams{
				ID: id, CaseID: caseID, Kind: caseFactWriteMissing,
				At: store.FormatTimestamp(at), Detail: detail,
			}); err != nil {
				t.Fatal(err)
			}
		}
		repair(t, db, 100, at.Add(2*time.Minute))
		open, err := db.SessionRepo.readQueries.ListCaseMissingFacts(
			t.Context(),
			sqlcgen.ListCaseMissingFactsParams{SessionID: "", BatchLimit: 100},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(open) != 0 || count(t, db, caseID, caseFactWriteRepaired) != 1 {
			t.Fatalf("open=%+v", open)
		}
	})
}

func caseUpdatedAt(t *testing.T, db *GlobalDB, caseID string) string {
	t.Helper()
	var updated string
	if err := db.DB().QueryRowContext(t.Context(), `SELECT updated_at FROM cases WHERE id=?`, caseID).
		Scan(&updated); err != nil {
		t.Fatal(err)
	}
	return updated
}
