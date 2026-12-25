package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

func TestCaseLedgerBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize concurrent sightings into one case", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		var group sync.WaitGroup
		ids := make([]string, 2)
		errs := make([]error, 2)
		for i := range 2 {
			group.Go(func() {
				errs[i] = store.ExecuteWriteOperation(
					t.Context(),
					db.db,
					"concurrent sighting",
					func(ctx context.Context, tx *store.WriteTx) error {
						var err error
						ids[i], err = recordCaseSighting(ctx, sqlcgen.New(tx),
							cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID},
							cases.SignalSighting{Key: "concurrent"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
						return err
					},
				)
			})
		}
		group.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
		}
		if actual := len(ids[0]); actual == 0 {
			t.Fatalf("len(ids[0]) = %d, want nonzero", actual)
		}
		if actual := ids[1]; actual != ids[0] {
			t.Fatalf("ids[1] = %#v, want %#v", actual, ids[0])
		}
		snapshot, err := db.Cases().Load(t.Context(), ids[0])
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Summary.Origin.Signals); actual != 1 {
			t.Fatalf("len(snapshot.Summary.Origin.Signals) = %d, want %d", actual, 1)
		}
	})
	t.Run("Should delete only the workspace origin and cascade its ledger", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "case-space", filepath.Join(t.TempDir(), "space"))
		id := seedBoundaryCase(t, db, workspace, "case-delete")
		other := seedBoundaryCase(t, db, "", "case-retain")
		registerSubagentSession(
			t,
			db,
			workspace,
			"foreign-attempt-session",
			"",
			"",
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		)
		_, err := db.DB().
			ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,session_id,workspace_id,profile_id,last_status,started_at,ended_at)
			VALUES ('foreign-attempt',?,'pick','foreign-attempt-session',?,?,'completed','2026-01-01T00:00:00Z','2026-01-01T01:00:00Z')`, other, workspace, store.DefaultProfileID)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET state='stopped' WHERE id='foreign-attempt-session'")
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if err := db.DeleteWorkspace(t.Context(), workspace); err != nil {
			t.Fatalf("db.DeleteWorkspace error = %v, want nil", err)
		}
		_, err = db.Cases().Load(t.Context(), id)
		if !errors.Is(err, cases.ErrNotFound) {
			t.Fatalf("err = %v, want %v", err, cases.ErrNotFound)
		}
		foreign, err := db.Cases().Load(t.Context(), other)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(foreign.Attempts); actual != 1 {
			t.Fatalf("len(foreign.Attempts) = %d, want %d", actual, 1)
		}
		if actual := foreign.Attempts[0].Deleted; !actual {
			t.Fatalf("foreign.Attempts[0].Deleted = %v, want true", actual)
		}
		if actual := cases.Assemble(&foreign).Gaps[0].Kind; actual != "session_deleted" {
			t.Fatalf("cases.Assemble(&foreign).Gaps[0].Kind = %#v, want %#v", actual, "session_deleted")
		}
		var aliases int
		if err := db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_keys WHERE case_id = ?", id).
			Scan(&aliases); err != nil {
			t.Fatalf("db.readDB.QueryRowContext error = %v, want nil", err)
		}
		if actual := aliases; actual != 0 {
			t.Fatalf("aliases = %v, want zero", actual)
		}
	})
	t.Run("Should keep reads free of summary and repair writes", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		id := seedBoundaryCase(t, db, "", "case-read")
		before, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		service := cases.NewService(db.Cases())
		access := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		_, err = service.List(t.Context(), cases.Query{Search: "case-read"}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = service.Get(t.Context(), id, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		after, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := after; !reflect.DeepEqual(actual, before) {
			t.Fatalf("after = %#v, want %#v", actual, before)
		}
	})
	t.Run("Should retain a recorded pull request after its session disappears", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedBoundaryCase(t, db, workspace, "case-pr")
		if err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case PR fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				if _, err := tx.ExecContext(
					ctx,
					"UPDATE sessions SET branch = 'case-change' WHERE id = ?",
					parent,
				); err != nil {
					return err
				}
				return sqlcgen.New(tx).InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
					ID:          "pick-pr",
					CaseID:      id,
					Kind:        "pick",
					SessionID:   parent,
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: workspace,
					AgentName:   "Coder",
					LastStatus:  "completed",
					StartedAt:   store.FormatTimestamp(at),
					EndedAt:     store.FormatTimestamp(at.Add(time.Minute)),
				})
			},
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
		state := "open"
		entry := worktree.PullRequestEntry{
			Key: worktree.PullRequestKey{
				WorkspaceID: workspace,
				RepoKey:     "github.com/example/project",
				Branch:      "case-change",
			},
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				PRURL:     "https://github.com/example/project/pull/1",
				PRState:   &state,
				FetchedAt: &at,
			},
		}
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		later := at.Add(time.Hour)
		entry.Facts.FetchedAt = &later
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		entry.Facts.FetchedAt = nil
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 1 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 1)
		}
		if actual := snapshot.Outcomes[0].Artifact.Ref; actual != "#1" {
			t.Fatalf("snapshot.Outcomes[0].Artifact.Ref = %#v, want %#v", actual, "#1")
		}
		revision, updated := snapshot.Revision, snapshot.Summary.UpdatedAt
		for range 4 {
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatalf("db.Cases error = %v, want nil", err)
			}
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 1 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 1)
		}
		if actual := snapshot.Revision; actual != revision {
			t.Fatalf("snapshot.Revision = %#v, want %#v", actual, revision)
		}
		if actual := snapshot.Summary.UpdatedAt; actual != updated {
			t.Fatalf("snapshot.Summary.UpdatedAt = %#v, want %#v", actual, updated)
		}
		entry.Facts.Title = "Changed title"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		state = "closed"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		state = "merged"
		if err := db.Worktrees.SavePullRequest(t.Context(), entry); err != nil {
			t.Fatalf("db.Worktrees.SavePullRequest error = %v, want nil", err)
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(snapshot.Outcomes); actual != 4 {
			t.Fatalf("len(snapshot.Outcomes) = %d, want %d", actual, 4)
		}
		before := cases.Assemble(&snapshot)
		if err := db.DeleteSession(t.Context(), parent); err != nil {
			t.Fatalf("db.DeleteSession error = %v, want nil", err)
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		value := cases.Assemble(&snapshot)
		if value.UpdatedAt != before.UpdatedAt || value.ClosedAt != before.ClosedAt {
			t.Fatalf("deletion moved the end: updated %q to %q, closed %q to %q",
				before.UpdatedAt, value.UpdatedAt, before.ClosedAt, value.ClosedAt)
		}
		if actual := value.State; actual != "delivered" {
			t.Fatalf("value.State = %#v, want %#v", actual, "delivered")
		}
		if actual := value.Outcome.Strength; actual != 2 {
			t.Fatalf("value.Outcome.Strength = %#v, want %#v", actual, 2)
		}
		if actual := value.Gaps[0].Kind; actual != "session_deleted" {
			t.Fatalf("value.Gaps[0].Kind = %#v, want %#v", actual, "session_deleted")
		}
	})
}

func TestCaseLedgerRetention(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should retain the exact boundary and live work without extending ended main-session attempts",
		func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			cutoff := at.Add(24 * time.Hour)
			ids := map[string]string{}
			for _, name := range []string{"old", "boundary", "live", "whole"} {
				id := seedBoundaryCase(t, db, workspace, name)
				ids[name] = id
				closed := cutoff.Add(-time.Nanosecond)
				if name == "boundary" {
					closed = cutoff
				}
				_, err := db.DB().
					ExecContext(t.Context(), `UPDATE cases SET state='settled', closed_at=?, updated_at=?, summarized_revision=revision WHERE id=?`, store.FormatTimestamp(closed), store.FormatTimestamp(at), id)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				ended, status, whole := store.FormatTimestamp(at.Add(time.Hour)), "completed", 0
				if name == "live" {
					ended, status = "", "running"
				}
				if name == "whole" {
					whole = 1
				}
				_, err = db.DB().
					ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,session_id,profile_id,workspace_id,whole_session,last_status,started_at,ended_at)
				VALUES (?,?, 'pick',?,?,?,?,?,?,?)`, name, id, parent, store.DefaultProfileID, workspace, whole, status, store.FormatTimestamp(at), ended)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
			_, err := db.DB().
				ExecContext(t.Context(), "UPDATE sessions SET updated_at=? WHERE id=?", store.FormatTimestamp(cutoff.Add(time.Hour)), parent)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			old, err := db.Cases().Load(t.Context(), ids["old"])
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := old.Summary.UpdatedAt; actual != store.FormatTimestamp(at) {
				t.Fatalf("old.Summary.UpdatedAt = %#v, want %#v", actual, store.FormatTimestamp(at))
			}
			dirty, err := db.Cases().Dirty(t.Context(), 100)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			got := slices.Clone(dirty)
			slices.Sort(got)
			want := []string{ids["live"], ids["whole"]}
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("dirty case IDs = %v, want %v", got, want)
			}
			disabled, err := cases.NewService(db.Cases()).Sweep(t.Context(), 0)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := disabled; actual != 0 {
				t.Fatalf("disabled = %v, want zero", actual)
			}
			removed, err := db.Cases().Sweep(t.Context(), cutoff, 100)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := removed; actual != 1 {
				t.Fatalf("removed = %#v, want %#v", actual, 1)
			}
			_, err = db.Cases().Load(t.Context(), ids["old"])
			if !errors.Is(err, cases.ErrNotFound) {
				t.Fatalf("err = %v, want %v", err, cases.ErrNotFound)
			}
			for _, name := range []string{"boundary", "live", "whole"} {
				_, err := db.Cases().Load(t.Context(), ids[name])
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
		},
	)
}

func seedBoundaryCase(t *testing.T, db *GlobalDB, workspace, key string) string {
	t.Helper()
	var id string
	if err := store.ExecuteWriteOperation(
		t.Context(),
		db.db,
		"case boundary fixture",
		func(ctx context.Context, tx *store.WriteTx) error {
			var err error
			id, err = recordCaseSighting(ctx, sqlcgen.New(tx),
				cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID, WorkspaceID: workspace},
				cases.SignalSighting{Key: key, Title: key}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			return err
		},
	); err != nil {
		t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
	}
	return id
}
