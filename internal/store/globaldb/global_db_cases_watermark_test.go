package globaldb

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: a write that no summary uses is read once. It neither keeps a case dirty nor moves its shown time.
// Owner: globaldb summaries; suite: TestCaseLedgerLifecycle.
func TestCaseSummaryWatermark(t *testing.T) {
	t.Parallel()
	t.Run("Should clear a superseded attempt write and let the case expire", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		reserveSubagent(t, db, workspace, parent, "delegate", at.Add(time.Minute))
		registerSubagentSession(t, db, workspace, "child", parent, "", at)
		if _, err := db.LinkChild(t.Context(), "delegate", "child", at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		req := promptAdmissionRequest(workspace, "child", "resume", at.Add(2*time.Minute))
		req.Origin = json.RawMessage(`{"kind":"operator"}`)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("created=%v err=%v", created, err)
		}
		service := cases.NewService(db.Cases())
		refreshCases(t, service, 100)
		before := caseRow(t, db, caseID)

		if _, changed, err := db.UpdateSubagentChildActivity(
			t.Context(), "delegate", store.SubagentChildActivityWorking, at.Add(time.Hour),
		); err != nil || !changed {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		assertDirtyCases(t, db, 1)
		refreshCases(t, service, 100)
		assertDirtyCases(t, db, 0)
		if after := caseRow(t, db, caseID); after.UpdatedAt != before.UpdatedAt {
			t.Fatalf("updated_at = %s, want %s", after.UpdatedAt, before.UpdatedAt)
		}

		if _, err := db.DB().ExecContext(t.Context(),
			`UPDATE session_subagents SET status='completed' WHERE id='delegate'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(t.Context(),
			`UPDATE cases SET state='settled', closed_at=?, summarized_revision=revision WHERE id=?`,
			store.FormatTimestamp(at), caseID); err != nil {
			t.Fatal(err)
		}
		removed, err := db.Cases().Sweep(t.Context(), at.Add(48*time.Hour), 100)
		if err != nil || removed != 1 {
			t.Fatalf("removed=%d err=%v", removed, err)
		}
	})
	t.Run("Should reach a new case past more stale candidates than the batch limit", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		for index := range 3 {
			seedSupersededCase(t, db, workspace, parent, fmt.Sprintf("stale-%d", index), at)
		}
		service := cases.NewService(db.Cases())
		refreshCases(t, service, 100)
		if _, err := db.DB().ExecContext(t.Context(),
			`UPDATE session_subagents SET updated_at=?`, store.FormatTimestamp(at.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		seedBoundaryCase(t, db, workspace, "fresh")
		refreshCases(t, service, 2)
		refreshCases(t, service, 2)
		assertDirtyCases(t, db, 0)
	})
}

// seedSupersededCase stores a delegated attempt that a later attempt of the same child session replaced.
func seedSupersededCase(t *testing.T, db *GlobalDB, workspace, parent, key string, at time.Time) {
	t.Helper()
	caseID := seedBoundaryCase(t, db, workspace, key)
	reserveSubagent(t, db, workspace, parent, key, at)
	if err := db.SessionRepo.withImmediateTransaction(
		t.Context(),
		"seed superseded attempt",
		func(exec globalSQLExecutor) error {
			q := sqlcgen.New(exec)
			for index, attempt := range []sqlcgen.InsertCaseAttemptParams{
				{Kind: "delegated", SubagentID: key},
				{Kind: "prompted"},
			} {
				attempt.ID = fmt.Sprintf("%s-%d", key, index)
				attempt.CaseID, attempt.SessionID = caseID, key+"-child"
				attempt.ProfileID, attempt.WorkspaceID = store.DefaultProfileID, workspace
				attempt.LastStatus = "completed"
				attempt.StartedAt = store.FormatTimestamp(at.Add(time.Duration(index) * time.Second))
				attempt.EndedAt = attempt.StartedAt
				if err := q.InsertCaseAttempt(t.Context(), attempt); err != nil {
					return err
				}
			}
			return nil
		},
	); err != nil {
		t.Fatal(err)
	}
}

func refreshCases(t *testing.T, service *cases.Service, limit int) {
	t.Helper()
	if err := service.Refresh(t.Context(), limit); err != nil {
		t.Fatal(err)
	}
}

func assertDirtyCases(t *testing.T, db *GlobalDB, want int) {
	t.Helper()
	ids, err := db.Cases().Dirty(t.Context(), 100)
	if err != nil || len(ids) != want {
		t.Fatalf("dirty=%v err=%v, want %d", ids, err, want)
	}
}

func caseRow(t *testing.T, db *GlobalDB, id string) sqlcgen.Case {
	t.Helper()
	row, err := db.SessionRepo.readQueries.GetCase(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}
