package globaldb

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: maintenance skips recorded admissions, recovers missing work, and loads large cases with bounded queries.
// Owner: globaldb case recovery and snapshot reads. Suite: TestCaseLedgerBackfill.
func TestCaseLedgerMaintenance(t *testing.T) {
	t.Parallel()
	t.Run("Should skip recorded recent admissions and refresh a large case with bounded reads", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, _ := subagentFixture(t)
		at := db.now()
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		registerSubagentSession(t, db, workspace, "unrelated", "", "", at)
		maintainCaseLedger(t, db)
		small := &caseQueryCounter{DBTX: db.readDB}
		if _, err := loadCaseSnapshot(t.Context(), sqlcgen.New(small), caseID); err != nil {
			t.Fatal(err)
		}
		seedCaseMaintenanceHistory(t, db, workspace, caseID, at)

		q := db.Cases().readQueries
		params := sqlcgen.ListCaseRecentAdmissionsParams{
			CreatedAt: store.FormatTimestamp(at.Add(-48 * time.Hour)), BatchLimit: 100,
		}
		candidates, err := q.ListCaseRecentAdmissions(t.Context(), params)
		if err != nil || len(candidates) != 0 {
			t.Fatalf("recorded and unrelated candidates = %v, error = %v", candidates, err)
		}
		large := &caseQueryCounter{DBTX: db.readDB}
		snapshot, err := loadCaseSnapshot(t.Context(), sqlcgen.New(large), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Attempts) != 3401 || large.reads != small.reads || large.reads > 19 {
			t.Fatalf("attempts = %d, reads small = %d, large = %d", len(snapshot.Attempts), small.reads, large.reads)
		}
		t.Logf("snapshot reads: 1 attempt = %d, 3401 attempts = %d", small.reads, large.reads)
		assembled := cases.Assemble(&snapshot)
		service := cases.NewService(db.Cases())
		if err := service.Refresh(t.Context(), 100); err != nil {
			t.Fatal(err)
		}
		refreshed, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if refreshed.Summary.Counts != assembled.Counts || refreshed.Summary.State != assembled.State {
			t.Fatalf("stored summary = %+v, assembled = %+v", refreshed.Summary.Counts, assembled.Counts)
		}

		// Simulate a source write that committed without its case attempt or a missing-write fact.
		if _, err := db.DB().ExecContext(t.Context(), "DELETE FROM case_attempts WHERE id = ?", "prompted_admission-3400_"+caseID); err != nil {
			t.Fatal(err)
		}
		candidates, err = q.ListCaseRecentAdmissions(t.Context(), params)
		if err != nil || len(candidates) != 1 || candidates[0] != "admission-3400" {
			t.Fatalf("missing candidates = %v, error = %v", candidates, err)
		}
		maintainCaseLedger(t, db)
		repaired, err := db.Cases().Load(t.Context(), caseID)
		if err != nil || len(repaired.Attempts) != 3401 {
			t.Fatalf("repaired attempts = %d, error = %v", len(repaired.Attempts), err)
		}
		for _, gap := range repaired.Gaps {
			if gap.Kind == "not_recorded" {
				t.Fatalf("unexpected gap after recovery: %+v", gap)
			}
		}
		candidates, err = q.ListCaseRecentAdmissions(t.Context(), params)
		if err != nil || len(candidates) != 0 {
			t.Fatalf("repaired candidates = %v, error = %v", candidates, err)
		}
	})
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
		if err := db.CommitSessionPromptDispatch(t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now); err != nil {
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
		// Bypass the normal case write to simulate a missed indeterminate transition.
		if _, err := db.DB().ExecContext(t.Context(), "UPDATE session_prompt_admissions SET state='indeterminate', indeterminate_reason='fixture' WHERE id=?", req.ID); err != nil {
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

}

type caseQueryCounter struct {
	sqlcgen.DBTX
	reads int
}

func (q *caseQueryCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	q.reads++
	return q.DBTX.QueryContext(ctx, query, args...)
}

func (q *caseQueryCounter) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	q.reads++
	return q.DBTX.QueryRowContext(ctx, query, args...)
}

func seedCaseMaintenanceHistory(t *testing.T, db *GlobalDB, workspace, caseID string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	stamp := store.FormatTimestamp(at)
	_, err := db.DB().ExecContext(ctx, `WITH RECURSIVE history(n) AS (
 VALUES(1) UNION ALL SELECT n+1 FROM history WHERE n < 7200
)
INSERT INTO session_prompt_admissions (id, workspace_id, session_id, message_id, idempotency_key,
 operation, fingerprint_version, request_fingerprint, state, authored_text, origin_json, turn_id, event_id, created_at, updated_at)
SELECT 'admission-' || n, ?, CASE WHEN n <= 3400 THEN 'recipient' ELSE 'unrelated' END,
 'message-' || n, 'idem-' || n, 'prompt', 'prompt/v1', 'fixture', 'completed', 'message',
 CASE WHEN n <= 3400 THEN '{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}' ELSE '{"kind":"operator"}' END,
 'turn-' || n, 'event-' || n, ?, ? FROM history`, workspace, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, `INSERT INTO case_attempts
 (id, case_id, kind, caller_attempt_id, caller_session_id, session_id, workspace_id, profile_id, admission_id,
 last_status, started_at, ended_at)
SELECT 'prompted_' || id || '_' || ?, ?, 'prompted', 'lifecycle-pick', 'parent', session_id, workspace_id, ?,
 id, 'completed', created_at, created_at FROM session_prompt_admissions WHERE session_id = 'recipient'`,
		caseID, caseID, store.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().ExecContext(ctx, `INSERT INTO case_attempt_turns (session_id, turn_id, attempt_id, rule, started_at, ended_at, outcome)
SELECT a.session_id, p.turn_id, a.id, 'message_turn', a.started_at, a.ended_at, 'completed'
FROM case_attempts a JOIN session_prompt_admissions p ON p.id = a.admission_id WHERE a.case_id = ?`, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlcgen.New(db.DB()).MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: stamp}); err != nil {
		t.Fatal(err)
	}
}
