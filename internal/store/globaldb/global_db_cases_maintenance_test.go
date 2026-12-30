package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

// Invariant: maintenance skips recorded admissions, recovers missing work, and loads large cases with bounded queries.
// Owner: globaldb case recovery and snapshot reads.
func TestCaseLedgerMaintenance(t *testing.T) {
	t.Parallel()
	t.Run("Should bound live and recovered pull request writes by case and retain every attempt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, session, at := subagentFixture(t)
		const attempts = 2048
		const totalCases = 2*caseBackfillRowsPerWrite + 1
		const url = "https://github.com/example/project/pull/42"
		if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET branch='delivery' WHERE id=?", session); err != nil {
			t.Fatal(err)
		}
		first := seedBoundaryCase(t, db, workspace, "busy")
		if _, err := db.DB().ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
INSERT INTO case_attempts(id,case_id,kind,session_id,profile_id,workspace_id,started_at,ended_at,last_status)
SELECT printf('attempt-%04d',i),?,'prompted',?,?,?,?,?,'completed' FROM n`,
			attempts, first, session, store.DefaultProfileID, workspace, store.FormatTimestamp(at), store.FormatTimestamp(at)); err != nil {
			t.Fatal(err)
		}
		for i := range totalCases - 1 {
			id := seedBoundaryCase(t, db, workspace, fmt.Sprintf("case-%d", i))
			if err := db.Cases().queries.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
				ID:          "pick_" + id,
				CaseID:      id,
				Kind:        "pick",
				SessionID:   session,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspace,
				StartedAt:   store.FormatTimestamp(at),
			}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.DB().
			ExecContext(ctx, `INSERT INTO case_facts(id,case_id,attempt_id,kind,at,stated_by,outcome_kind,label,url,strength,detail)
SELECT 'old_'||id,case_id,id,'outcome',?,'forge','pull_request','Original',?,2,
'{"artifact":{"ref":"#42","state":"open"},"evidence":"derived","rule":"session_branch"}' FROM case_attempts WHERE case_id=?`,
				store.FormatTimestamp(at), url, first); err != nil {
			t.Fatal(err)
		}
		recorder := &statementRecorder{DBTX: db.readDB}
		q := sqlcgen.New(recorder)
		if _, err := q.GetCasePullRequestObservation(ctx, sqlcgen.GetCasePullRequestObservationParams{
			CaseID: first, Url: url, At: store.FormatTimestamp(at),
		}); err != nil {
			t.Fatal(err)
		}
		plan := explainQueryPlan(t, db.readDB, recorder.query, first, url, store.FormatTimestamp(at))
		if !strings.Contains(plan, "SEARCH case_facts USING INDEX idx_case_facts_pull_request") ||
			strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("observation lookup requires a scan or sort: %s", plan)
		}
		if _, err := q.GetCasePullRequestMember(ctx, sqlcgen.GetCasePullRequestMemberParams{
			CaseID: first, SessionID: session, ThroughTime: store.FormatTimestamp(at),
		}); err != nil {
			t.Fatal(err)
		}
		plan = explainQueryPlan(t, db.readDB, recorder.query, session, first, store.FormatTimestamp(at))
		if !strings.Contains(plan, "idx_case_attempts_session_case") ||
			!strings.Contains(plan, "idx_case_attempts_membership") ||
			strings.Contains(plan, "TEMP B-TREE") ||
			strings.Contains(plan, "SCAN ") {
			t.Fatalf("membership requires a scan or sort: %s", plan)
		}
		observed := at.Add(time.Hour)
		entry := worktree.PullRequestEntry{
			Key: worktree.PullRequestKey{
				WorkspaceID: workspace,
				RepoKey:     "github.com/example/project",
				Branch:      "delivery",
			},
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				Title:     "Revised",
				PRURL:     url,
				PRState:   new("open"),
				FetchedAt: &observed,
			},
		}
		targets, err := casePullRequestTargets(ctx, db.Cases().readQueries, entry.Key)
		if err != nil || len(targets) != totalCases {
			t.Fatalf("targets = %d, error = %v", len(targets), err)
		}
		assertCaseWriteBatches(t, db, "Revised", totalCases, true, func(ctx context.Context) error {
			return db.Worktrees.SavePullRequest(ctx, entry)
		})
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE forge_pull_requests SET title='Merged', pr_state='merged',observed_at=?`,
				store.FormatTimestamp(observed.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			if err := db.Cases().Maintain(ctx, 100); err != nil {
				t.Fatal(err)
			}
		}
		assertCaseWriteBatches(t, db, "Merged", totalCases, false, func(ctx context.Context) error {
			return db.Cases().Maintain(ctx, 100)
		})
		maintainCaseLedger(t, db)
		var facts, links int
		if err := db.readDB.QueryRowContext(ctx, `SELECT COUNT(*),(SELECT COUNT(*) FROM case_pull_request_links)
FROM case_facts WHERE outcome_kind='pull_request'`).Scan(&facts, &links); err != nil || facts != attempts+2*totalCases || links != 2*totalCases {
			t.Fatalf("facts = %d, links = %d, error = %v", facts, links, err)
		}
		counter := &caseQueryCounter{DBTX: db.readDB}
		snapshot, err := loadCaseSnapshot(ctx, sqlcgen.New(counter), first)
		if err != nil || len(snapshot.Outcomes) != 3*attempts || counter.reads > 19 {
			t.Fatalf("outcomes = %d, reads = %d, error = %v", len(snapshot.Outcomes), counter.reads, err)
		}
		seen := map[string]bool{}
		counts := map[string]int{}
		for _, o := range snapshot.Outcomes {
			if o.URL != url || o.Evidence != "derived" || o.AttemptID == "" || seen[o.ID] ||
				(o.Label == "Original" && o.ID != "old_"+o.AttemptID) {
				t.Fatalf("unexpected outcome %+v", o)
			}
			seen[o.ID] = true
			counts[o.AttemptID]++
		}
		for _, a := range snapshot.Attempts {
			if counts[a.ID] != 3 {
				t.Fatalf("attempt %s has %d outcomes", a.ID, counts[a.ID])
			}
		}
		service := cases.NewService(db.Cases())
		access := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		page, err := service.Get(ctx, first, access, "attempt-2048")
		if err != nil || page.Counts.Attempts != attempts || page.Outcome == nil || page.Outcome.URL != url ||
			page.Outcome.Artifact == nil || page.Outcome.Artifact.State != "merged" || len(page.OtherOutcomes) != attempts-1 {
			t.Fatalf(
				"case counts = %+v, outcome = %+v, alternatives = %d, error = %v",
				page.Counts,
				page.Outcome,
				len(page.OtherOutcomes),
				err,
			)
		}
		results := map[string]bool{}
		for _, node := range page.Graph.Nodes {
			if o := node.Outcome; o != nil {
				if o.URL != url || o.Label != "Merged" || counts[o.AttemptID] != 3 {
					t.Fatalf("unexpected result node %+v", node)
				}
				results[o.AttemptID] = true
			}
		}
		if len(results) != attempts {
			t.Fatalf("graph links %d attempts, want %d", len(results), attempts)
		}
		events, err := service.Events(ctx, first, cases.EventsQuery{Kinds: []string{"outcome"}, Limit: 20}, access)
		if err != nil || events.Total != 3*attempts || events.NextCursor == "" || len(events.Events) != 20 ||
			events.Events[0].ID != "old_attempt-0001" {
			t.Fatalf("event total = %d, error = %v", events.Total, err)
		}
	})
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

		repo := db.Cases()
		cutoff := store.FormatTimestamp(at.Add(-48 * time.Hour))
		candidates, err := repo.listCaseRecoveryAdmissions(t.Context(), cutoff, "", 100)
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
		maintainCaseLedger(t, db)
		unchanged, err := repo.Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(refreshed, unchanged) {
			t.Fatal("maintenance changed the recorded case snapshot")
		}

		// Simulate a source write that committed without its case attempt or a missing-write fact.
		if _, err := db.DB().
			ExecContext(t.Context(), "DELETE FROM case_attempts WHERE id = ?", "prompted_admission-3400_"+caseID); err != nil {
			t.Fatal(err)
		}
		candidates, err = repo.listCaseRecoveryAdmissions(t.Context(), cutoff, "", 100)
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
		candidates, err = repo.listCaseRecoveryAdmissions(t.Context(), cutoff, "", 100)
		if err != nil || len(candidates) != 0 {
			t.Fatalf("repaired candidates = %v, error = %v", candidates, err)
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
 last_status, started_at, ended_at, whole_session)
SELECT 'prompted_' || id || '_' || ?, ?, 'prompted', 'lifecycle-pick', 'parent', session_id, workspace_id, ?,
 id, 'completed', created_at, created_at, 1 FROM session_prompt_admissions WHERE session_id = 'recipient'`,
		caseID, caseID, store.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.DB().
		ExecContext(ctx, `INSERT INTO case_attempt_turns (session_id, turn_id, attempt_id, rule, started_at, ended_at, outcome)
SELECT a.session_id, p.turn_id, a.id, 'message_turn', a.started_at, a.ended_at, 'completed'
FROM case_attempts a JOIN session_prompt_admissions p ON p.id = a.admission_id WHERE a.case_id = ?`, caseID)
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlcgen.New(db.DB()).
		MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: stamp}); err != nil {
		t.Fatal(err)
	}
}

// Observe the committed prefix on the reader while each writer still owns its transaction.
func assertCaseWriteBatches(
	t *testing.T,
	db *GlobalDB,
	label string,
	total int,
	live bool,
	run func(context.Context) error,
) {
	t.Helper()
	commits, previous := 0, 0
	check := func() {
		t.Helper()
		var n int
		if err := db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_facts WHERE outcome_kind='pull_request' AND label=?", label).
			Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n-previous > caseBackfillRowsPerWrite || live && commits <= 1 && n != 0 {
			t.Fatalf("commit %d moved from %d to %d facts", commits, previous, n)
		}
		previous = n
	}
	ctx := store.ContextWithMutationCommitFence(t.Context(), func(context.Context) error {
		check()
		commits++
		return nil
	})
	if err := run(ctx); err != nil {
		t.Fatal(err)
	}
	check()
	if previous != total || commits < 3 {
		t.Fatalf("got %d facts in %d commits, want %d facts in bounded batches", previous, commits, total)
	}
}
