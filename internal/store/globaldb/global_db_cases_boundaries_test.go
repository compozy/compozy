package globaldb

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/stretchr/testify/require"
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
			require.NoError(t, err)
		}
		require.NotEmpty(t, ids[0])
		require.Equal(t, ids[0], ids[1])
		snapshot, err := db.Cases().Load(t.Context(), ids[0])
		require.NoError(t, err)
		require.Len(t, snapshot.Summary.Origin.Signals, 1)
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
		require.NoError(t, err)
		_, err = db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET state='stopped' WHERE id='foreign-attempt-session'")
		require.NoError(t, err)
		require.NoError(t, db.DeleteWorkspace(t.Context(), workspace))
		_, err = db.Cases().Load(t.Context(), id)
		require.ErrorIs(t, err, cases.ErrNotFound)
		foreign, err := db.Cases().Load(t.Context(), other)
		require.NoError(t, err)
		require.Len(t, foreign.Attempts, 1)
		require.True(t, foreign.Attempts[0].Deleted)
		require.Equal(t, "session_deleted", cases.Assemble(foreign).Gaps[0].Kind)
		var aliases int
		require.NoError(
			t,
			db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_keys WHERE case_id = ?", id).
				Scan(&aliases),
		)
		require.Zero(t, aliases)
	})
	t.Run("Should keep reads free of summary and repair writes", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		id := seedBoundaryCase(t, db, "", "case-read")
		before, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		require.NoError(t, err)
		service := cases.NewService(db.Cases())
		access := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		_, err = service.List(t.Context(), cases.Query{Search: "case-read"}, access)
		require.NoError(t, err)
		_, err = service.Get(t.Context(), id, access)
		require.NoError(t, err)
		after, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, before, after)
	})
	t.Run("Should retain a recorded pull request after its session disappears", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedBoundaryCase(t, db, workspace, "case-pr")
		require.NoError(
			t,
			store.ExecuteWriteOperation(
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
			),
		)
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
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		later := at.Add(time.Hour)
		entry.Facts.FetchedAt = &later
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		entry.Facts.FetchedAt = nil
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		snapshot, err := db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, snapshot.Outcomes, 1)
		require.Equal(t, "#1", snapshot.Outcomes[0].Artifact.Ref)
		revision, updated := snapshot.Revision, snapshot.Summary.UpdatedAt
		for range 4 {
			require.NoError(t, db.Cases().Maintain(t.Context(), 100))
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, snapshot.Outcomes, 1)
		require.Equal(t, revision, snapshot.Revision)
		require.Equal(t, updated, snapshot.Summary.UpdatedAt)
		entry.Facts.Title = "Changed title"
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		state = "closed"
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		state = "merged"
		require.NoError(t, db.Worktrees.SavePullRequest(t.Context(), entry))
		snapshot, err = db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.Len(t, snapshot.Outcomes, 4)
		require.NoError(t, db.DeleteSession(t.Context(), parent))
		snapshot, err = db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		value := cases.Assemble(snapshot)
		require.Equal(t, "delivered", value.State)
		require.Equal(t, 2, value.Outcome.Strength)
		require.Equal(t, "session_deleted", value.Gaps[0].Kind)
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
				require.NoError(t, err)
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
				require.NoError(t, err)
			}
			_, err := db.DB().
				ExecContext(t.Context(), "UPDATE sessions SET updated_at=? WHERE id=?", store.FormatTimestamp(cutoff.Add(time.Hour)), parent)
			require.NoError(t, err)
			old, err := db.Cases().Load(t.Context(), ids["old"])
			require.NoError(t, err)
			require.Equal(t, store.FormatTimestamp(at), old.Summary.UpdatedAt)
			dirty, err := db.Cases().Dirty(t.Context(), 100)
			require.NoError(t, err)
			require.ElementsMatch(t, []string{ids["live"], ids["whole"]}, dirty)
			disabled, err := cases.NewService(db.Cases()).Sweep(t.Context(), 0)
			require.NoError(t, err)
			require.Zero(t, disabled)
			removed, err := db.Cases().Sweep(t.Context(), cutoff, 100)
			require.NoError(t, err)
			require.Equal(t, 1, removed)
			_, err = db.Cases().Load(t.Context(), ids["old"])
			require.ErrorIs(t, err, cases.ErrNotFound)
			for _, name := range []string{"boundary", "live", "whole"} {
				_, err := db.Cases().Load(t.Context(), ids[name])
				require.NoError(t, err)
			}
		},
	)
}

func seedBoundaryCase(t *testing.T, db *GlobalDB, workspace, key string) string {
	t.Helper()
	var id string
	require.NoError(
		t,
		store.ExecuteWriteOperation(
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
		),
	)
	return id
}
