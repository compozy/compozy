package globaldb

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/stretchr/testify/require"
)

// The repository suite owns atomic ledger writes, durable identity and query-level visibility.
func TestCaseLedger(t *testing.T) {
	t.Parallel()
	t.Run("Should retain one identity through repeated sightings and explicit aliases", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		origin := cases.Origin{
			Kind:      "synthetic_source",
			Label:     "Synthetic",
			ProfileID: store.DefaultProfileID,
			SourceID:  "issues",
		}
		var first, second string
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				var err error
				first, err = recordCaseSighting(
					ctx,
					q,
					origin,
					cases.SignalSighting{Key: "ISSUE-1", Title: "First"},
					at,
				)
				if err != nil {
					return err
				}
				second, err = recordCaseSighting(
					ctx,
					q,
					origin,
					cases.SignalSighting{Key: "ISSUE-1", CaseKey: "incident", Title: "Updated"},
					at.Add(time.Hour),
				)
				return err
			},
		)
		require.NoError(t, err)
		require.Equal(t, first, second)
		snapshot, err := db.Cases().Load(t.Context(), first)
		require.NoError(t, err)
		require.Equal(t, "incident", snapshot.Summary.CaseKey)
		require.Len(t, snapshot.Sightings, 1)
		require.Equal(t, "Updated", snapshot.Summary.Origin.Signals[0].Title)
	})
	t.Run("Should preserve owner changes and expose a gap after a ledger savepoint fails", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		var id string
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case failure fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				var err error
				id, err = recordCaseSighting(
					ctx,
					q,
					cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID},
					cases.SignalSighting{Key: "ISSUE-2", Title: "Safe"},
					at,
				)
				if err != nil {
					return err
				}
				caseSavepoint(ctx, tx, "sighting", &id, "ISSUE-2", at, func() error {
					if _, err := tx.ExecContext(
						ctx,
						"UPDATE cases SET title = 'discarded' WHERE id = ?",
						id,
					); err != nil {
						return err
					}
					return errors.New("injected ledger failure")
				})
				return q.UpsertAppMetadata(
					ctx,
					sqlcgen.UpsertAppMetadataParams{
						Key:       "owner",
						Value:     "committed",
						UpdatedAt: store.FormatTimestamp(at),
					},
				)
			},
		)
		require.NoError(t, err)
		snapshot, err := db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, "Safe", snapshot.Summary.Title)
		require.Len(t, snapshot.Gaps, 1)
		value, found, err := db.GetAppMetadata(t.Context(), "owner")
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, "committed", value)
	})
	t.Run("Should count and search only authorized origins", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case visibility fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				_, err := recordCaseSighting(
					ctx,
					q,
					cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID, WorkspaceID: "private"},
					cases.SignalSighting{Key: "PRIVATE-1", Title: "Hidden"},
					at,
				)
				return err
			},
		)
		require.NoError(t, err)
		service := cases.NewService(db.Cases())
		page, err := service.List(
			t.Context(),
			cases.Query{Search: "PRIVATE-1"},
			cases.AccessFilter{ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{"public"}},
		)
		require.NoError(t, err)
		require.Zero(t, page.Total)
		require.Zero(t, page.NoWorkTotal)
		require.Empty(t, page.Cases)
	})
	t.Run("Should fence summary writes against a newer revision", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		var id string
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"case revision fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				var err error
				id, err = recordCaseSighting(
					ctx,
					sqlcgen.New(tx),
					cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID},
					cases.SignalSighting{Key: "ISSUE-3"},
					at,
				)
				return err
			},
		)
		require.NoError(t, err)
		snapshot, err := db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.NoError(t, db.Cases().SaveSummary(t.Context(), id, cases.Summary{State: "failed"}, snapshot.Revision-1))
		snapshot, err = db.Cases().Load(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, "settled", snapshot.Summary.State)
		require.NoError(
			t,
			db.Cases().
				SaveSummary(t.Context(), id, cases.Summary{State: "settled", ClosedAt: store.FormatTimestamp(at)}, snapshot.Revision),
		)
		removed, err := db.Cases().Sweep(t.Context(), at.Add(time.Hour), 1000)
		require.NoError(t, err)
		require.Equal(t, 1, removed)
		_, err = db.Cases().Load(t.Context(), id)
		require.ErrorIs(t, err, cases.ErrNotFound)
		var count int
		require.NoError(
			t,
			db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_keys WHERE case_id = ?", id).Scan(&count),
		)
		require.Zero(t, count)
	})
}

func TestCaseLedgerSightings(t *testing.T) {
	t.Parallel()
	db, workspace, parent, at := subagentFixture(t)
	instance, err := db.Instances().
		Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, parent, 10)
	require.NoError(t, err)
	poll := heartbeat.PolledSource{
		Polled: true,
		Ref:    source.Ref{ID: "issues", Script: "poll"},
		Result: source.Result{Items: []source.Item{{Key: "ISSUE-1", Title: "Alert"}}},
	}
	write := func(p heartbeat.PolledSource, at time.Time) {
		t.Helper()
		require.NoError(
			t,
			store.ExecuteWriteOperation(
				t.Context(),
				db.db,
				"case source fixture",
				func(ctx context.Context, tx *store.WriteTx) error {
					occurrence := "poll-" + store.FormatTimestamp(at)
					recordCaseSightings(ctx, tx, instance.ID, occurrence, []heartbeat.PolledSource{p}, at)
					recordCaseChecks(
						ctx,
						tx,
						&heartbeat.FinishRequest{InstanceID: instance.ID, OccurrenceID: occurrence,
							Result: string(heartbeat.WakeResultCancelled), Now: at.Add(time.Millisecond)},
						sqlcgen.AgentInstanceWakeState{OccurrenceStartedAt: store.FormatTimestamp(at)},
					)
					return nil
				},
			),
		)
	}
	for i := range 200 {
		write(poll, at.Add(time.Duration(i)*time.Second))
	}
	page, err := cases.NewService(db.Cases()).
		List(t.Context(), cases.Query{Search: "ISSUE-1"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
	require.NoError(t, err)
	require.Len(t, page.Cases, 1)
	id := page.Cases[0].ID
	snapshot, err := db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, snapshot.Sightings, 1)
	require.Len(t, snapshot.Attempts, 1)
	require.Equal(t, "canceled", snapshot.Attempts[0].Status)
	require.Equal(t, store.FormatTimestamp(at.Add(199*time.Second)), snapshot.Summary.Origin.Signals[0].LastSeenAt)
	initialRevision, initialUpdated := snapshot.Revision, snapshot.Summary.UpdatedAt
	partial := poll
	partial.Result = source.Result{More: true}
	write(partial, at.Add(time.Hour))
	failed := partial
	failed.Result.More = false
	failed.Err = &source.Error{}
	write(failed, at.Add(2*time.Hour))
	write(poll, at.Add(3*time.Hour))
	snapshot, err = db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, snapshot.Sightings, 1)
	require.Equal(t, initialRevision, snapshot.Revision)
	require.Equal(t, initialUpdated, snapshot.Summary.UpdatedAt)
	empty := poll
	empty.Result = source.Result{}
	write(empty, at.Add(4*time.Hour))
	write(poll, at.Add(5*time.Hour))
	snapshot, err = db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, snapshot.Sightings, 2)
	require.Len(t, snapshot.Attempts, 2)
	before, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
	require.NoError(t, err)
	poll.Result.Items[0].Title = "Changed alert"
	write(poll, at.Add(6*time.Hour))
	after, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, before.Revision+1, after.Revision)
	snapshot, err = db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, snapshot.Attempts, 2)
	_, err = db.InstanceReports().AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{
		SourceKey: "occ:proposed-again",
		Kind:      "proposal",
		Payload: []byte(
			`{"proposals":[{"title":"Investigate again","item_keys":["source:issues:ISSUE-1"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-1"}]}]}`,
		),
	})
	require.NoError(t, err)
	require.NoError(
		t,
		store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"repeat proposal",
			func(ctx context.Context, tx *store.WriteTx) error {
				recordCaseFinish(ctx, tx, &heartbeat.FinishRequest{
					InstanceID:   instance.ID,
					OccurrenceID: "proposed-again",
					Report:       &agentinstance.ReportInput{},
					Now:          at.Add(7 * time.Hour),
				}, sqlcgen.AgentInstanceWakeState{OccurrenceStartedAt: store.FormatTimestamp(at.Add(7 * time.Hour))})
				return nil
			},
		),
	)
	snapshot, err = db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, snapshot.Attempts, 3)
	q := sqlcgen.New(db.readDB)
	absenceQuery := sqlcgen.ListCaseSourceCasesParams{ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		OriginKind: "heartbeat_source", SourceID: "issues", SourceRef: "script:poll", PresentKeys: `["ISSUE-1"]`}
	absent, err := q.ListCaseSourceCases(t.Context(), absenceQuery)
	require.NoError(t, err)
	require.Empty(t, absent)
	absenceQuery.PresentKeys = `[]`
	absent, err = q.ListCaseSourceCases(t.Context(), absenceQuery)
	require.NoError(t, err)
	require.Equal(t, []string{id}, absent)
	write(empty, at.Add(8*time.Hour))
	absent, err = q.ListCaseSourceCases(t.Context(), absenceQuery)
	require.NoError(t, err)
	require.Empty(t, absent)
}

func TestCaseLedgerMissingSourceItems(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the source outcome when creating the case rolls back", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, parent, 10)
		require.NoError(t, err)
		_, err = db.DB().
			ExecContext(t.Context(), `CREATE TRIGGER fail_case_signal BEFORE INSERT ON case_signals BEGIN SELECT RAISE(FAIL,'injected'); END`)
		require.NoError(t, err)
		polls := []heartbeat.PolledSource{
			{
				Polled: true,
				Ref:    source.Ref{ID: "issues", Script: "poll"},
				Result: source.Result{Items: []source.Item{{Key: "NEW"}}},
			},
		}
		require.NoError(
			t,
			store.ExecuteWriteOperation(
				t.Context(),
				db.db,
				"missing item fixture",
				func(ctx context.Context, tx *store.WriteTx) error {
					recordHeartbeatSourceOutcomes(ctx, tx, instance.ID, "check", polls, at, at.Add(time.Hour))
					recordCaseSightings(ctx, tx, instance.ID, "check", polls, at)
					return nil
				},
			),
		)
		rows, err := sqlcgen.New(db.readDB).
			ListHeartbeatSourceOutcomes(t.Context(), sqlcgen.ListHeartbeatSourceOutcomesParams{InstanceID: instance.ID, CheckID: "check"})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.EqualValues(t, 1, rows[0].ItemsMissing)
		var count int
		require.NoError(t, db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM cases").Scan(&count))
		require.Zero(t, count)
	})
}

func TestCaseLedgerDelegation(t *testing.T) {
	t.Parallel()
	for _, bound := range []bool{true, false} {
		name := "Should exclude a delegation outside the picked turn"
		if bound {
			name = "Should record and repair a delegated child without replaying its work"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			otherID := seedBoundaryCase(t, db, workspace, "other-case")
			require.NoError(
				t,
				store.ExecuteWriteOperation(
					t.Context(),
					db.db,
					"second case turn",
					func(ctx context.Context, tx *store.WriteTx) error {
						q := sqlcgen.New(tx)
						if err := q.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
							ID:          "other-pick",
							CaseID:      otherID,
							Kind:        "pick",
							SessionID:   parent,
							ProfileID:   store.DefaultProfileID,
							WorkspaceID: workspace,
							LastStatus:  "completed",
							StartedAt:   store.FormatTimestamp(at),
							EndedAt:     store.FormatTimestamp(at.Add(time.Second)),
						}); err != nil {
							return err
						}
						signals, err := q.ListCaseSignals(ctx, otherID)
						if err != nil {
							return err
						}
						if err := q.InsertCaseAttemptSignal(ctx, sqlcgen.InsertCaseAttemptSignalParams{
							AttemptID: "other-pick", SignalID: signals[0].ID, Evidence: "recorded", Rule: "picked_turn",
						}); err != nil {
							return err
						}
						return q.InsertCaseAttemptTurn(
							ctx,
							sqlcgen.InsertCaseAttemptTurnParams{SessionID: parent, TurnID: "other-case-turn",
								AttemptID: "other-pick", Rule: "picked_turn", StartedAt: store.FormatTimestamp(at)},
						)
					},
				),
			)
			var id string
			err := store.ExecuteWriteOperation(
				t.Context(),
				db.db,
				"case membership fixture",
				func(ctx context.Context, tx *store.WriteTx) error {
					q := sqlcgen.New(tx)
					var err error
					id, err = recordCaseSighting(
						ctx,
						q,
						cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID, WorkspaceID: workspace},
						cases.SignalSighting{Key: "ISSUE-1"},
						at,
					)
					if err != nil {
						return err
					}
					if err := q.InsertCaseAttempt(
						ctx,
						sqlcgen.InsertCaseAttemptParams{
							ID:          "pick",
							CaseID:      id,
							Kind:        "pick",
							SessionID:   parent,
							ProfileID:   store.DefaultProfileID,
							WorkspaceID: workspace,
							AgentName:   "coder",
							LastStatus:  "completed",
							StartedAt:   store.FormatTimestamp(at),
						},
					); err != nil {
						return err
					}
					turn := "unrelated"
					if bound {
						turn = "turn"
					}
					if err := q.InsertCaseAttemptTurn(
						ctx,
						sqlcgen.InsertCaseAttemptTurnParams{
							SessionID: parent,
							TurnID:    turn,
							AttemptID: "pick",
							Rule:      "picked_turn",
							StartedAt: store.FormatTimestamp(at),
						},
					); err != nil {
						return err
					}
					signals, err := q.ListCaseSignals(ctx, id)
					if err != nil {
						return err
					}
					return q.InsertCaseAttemptSignal(
						ctx,
						sqlcgen.InsertCaseAttemptSignalParams{
							AttemptID: "pick",
							SignalID:  signals[0].ID,
							Evidence:  "recorded",
							Rule:      "picked_turn",
						},
					)
				},
			)
			require.NoError(t, err)
			if bound {
				_, err = db.DB().
					ExecContext(t.Context(), `CREATE TRIGGER fail_case_delegation BEFORE INSERT ON case_attempts WHEN NEW.kind='delegated' BEGIN SELECT RAISE(FAIL,'injected'); END`)
				require.NoError(t, err)
			}
			reserved := reserveSubagent(t, db, workspace, parent, "delegation", at.Add(time.Minute))
			require.Equal(t, "delegation", reserved.ID)
			other, err := db.Cases().Load(t.Context(), otherID)
			require.NoError(t, err)
			require.Len(t, other.Attempts, 1)
			require.Empty(t, other.Gaps)
			snapshot, err := db.Cases().Load(t.Context(), id)
			require.NoError(t, err)
			require.Len(t, snapshot.Attempts, 1)
			if !bound {
				require.Empty(t, snapshot.Gaps)
				return
			}
			require.Len(t, snapshot.Gaps, 1)
			_, err = db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_case_delegation")
			require.NoError(t, err)
			require.NoError(t, db.Cases().Maintain(t.Context(), 100))
			snapshot, err = db.Cases().Load(t.Context(), id)
			require.NoError(t, err)
			require.Len(t, snapshot.Attempts, 2)
			require.Empty(t, snapshot.Gaps)
			registerSubagentSession(t, db, workspace, "child", parent, "", at)
			_, err = db.LinkChild(t.Context(), "delegation", "child", at.Add(2*time.Minute))
			require.NoError(t, err)
			snapshot, err = db.Cases().Load(t.Context(), id)
			require.NoError(t, err)
			require.Equal(t, "child", snapshot.Attempts[1].SessionID)
			require.NoError(t, db.Cases().Maintain(t.Context(), 100))
			again, err := db.Cases().Load(t.Context(), id)
			require.NoError(t, err)
			require.Len(t, again.Attempts, 2)
		})
	}
}

func TestCaseLedgerCatalog(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	at := "2026-01-01T00:00:00Z"
	require.NoError(
		t,
		store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"catalog fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				for i := range 5000 {
					if err := q.InsertCase(
						ctx,
						sqlcgen.InsertCaseParams{
							ID:         fmt.Sprintf("case-%04d", i),
							ProfileID:  store.DefaultProfileID,
							OriginKind: "synthetic",
							Title:      "Árvore 100%_<b>",
							OpenedAt:   at,
							UpdatedAt:  at,
						},
					); err != nil {
						return err
					}
				}
				return nil
			},
		),
	)
	service := cases.NewService(db.Cases())
	access := cases.AccessFilter{ProfileID: store.DefaultProfileID, AllWorkspaces: true}
	page, err := service.List(t.Context(), cases.Query{}, access)
	require.NoError(t, err)
	require.Empty(t, page.Cases)
	require.Zero(t, page.Total)
	require.Equal(t, 5000, page.NoWorkTotal)
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err = service.List(t.Context(), cases.Query{Stage: "no_work", Limit: 100, Cursor: cursor}, access)
		require.NoError(t, err)
		require.Equal(t, 5000, page.Total)
		for _, value := range page.Cases {
			require.False(t, seen[value.ID])
			seen[value.ID] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	require.Len(t, seen, 5000)
	for _, search := range []string{"árvore", "%", "_", "<b>"} {
		page, err := service.List(t.Context(), cases.Query{Search: search, Limit: 1}, access)
		require.NoError(t, err)
		require.Equal(t, 5000, page.Total)
		require.Equal(t, "all", page.Stage)
	}
	require.NoError(
		t,
		store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"large case attempts",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				for i := range 150 {
					if err := q.InsertCaseAttempt(
						ctx,
						sqlcgen.InsertCaseAttemptParams{ID: fmt.Sprintf("attempt-%03d", i),
							CaseID: "case-0000", Kind: "pick", ProfileID: store.DefaultProfileID, AgentName: "coder",
							LastStatus: "completed", StartedAt: at, EndedAt: at},
					); err != nil {
						return err
					}
				}
				return nil
			},
		),
	)
	value, err := service.Get(t.Context(), "case-0000", access)
	require.NoError(t, err)
	require.Equal(t, 150, value.Counts.Attempts)
}

func TestCaseLedgerBackfill(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	copyCurrentSchemaGlobalDBSeed(t, path)
	db := openGlobalDBForTest(t, path)
	workspace := registerWorkspaceForGlobalTests(t, db, "backfill", filepath.Join(t.TempDir(), "workspace"))
	parent := "parent"
	registerSubagentSession(t, db, workspace, parent, "", "", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	instance, err := db.Instances().
		Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, parent, 10)
	require.NoError(t, err)
	_, err = db.InstanceReports().
		AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{SourceKey: "occ:backfill", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Investigate ISSUE-9","body":"Inspect the alert","item_keys":["source:issues:ISSUE-9"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-9","summary":"Stored alert"}]}]}`)})
	require.NoError(t, err)
	require.NoError(t, db.Cases().Maintain(t.Context(), 1))
	page, err := cases.NewService(db.Cases()).
		List(t.Context(), cases.Query{Search: "ISSUE-9"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
	require.NoError(t, err)
	require.Len(t, page.Cases, 1)
	id := page.Cases[0].ID
	first, err := db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Len(t, first.Attempts, 1)
	require.NoError(t, db.Close(t.Context()))
	db = openGlobalDBForTest(t, path)
	for range 8 {
		require.NoError(t, db.Cases().Maintain(t.Context(), 1))
	}
	again, err := db.Cases().Load(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, first.Revision, again.Revision)
	require.Equal(t, first.Attempts, again.Attempts)
	state, err := db.Cases().Health(t.Context())
	require.NoError(t, err)
	require.True(t, state.BackfillComplete)
}

func TestCaseLedgerBackfillInvalidRows(t *testing.T) {
	t.Parallel()
	t.Run("Should advance past a malformed report between two good reports and survive restart", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)
		db := openGlobalDBForTest(t, path)
		workspace := registerWorkspaceForGlobalTests(t, db, "bad-report", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		registerSubagentSession(t, db, workspace, "parent", "", "", at)
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID,
			AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, "parent", 10)
		require.NoError(t, err)
		for i, payload := range []string{
			`{"proposals":[{"title":"First","item_keys":["source:issues:FIRST"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"FIRST"}]}]}`,
			`{"proposals":"invalid-shape"}`,
			`{"proposals":[{"title":"Last","item_keys":["source:issues:LAST"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"LAST"}]}]}`,
		} {
			_, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at) VALUES (?,?,?,'proposal',?,?)`,
					fmt.Sprintf("report-%d", i),
					instance.ID, fmt.Sprintf("occ:bad-%d", i), payload, store.FormatTimestamp(at))
			require.NoError(t, err)
		}
		require.NoError(t, db.Cases().Maintain(t.Context(), 1))
		require.NoError(t, db.Cases().Maintain(t.Context(), 1))
		require.NoError(t, db.Close(t.Context()))
		db = openGlobalDBForTest(t, path)
		for range 8 {
			require.NoError(t, db.Cases().Maintain(t.Context(), 1))
		}
		page, err := cases.NewService(db.Cases()).
			List(t.Context(), cases.Query{Stage: "all"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
		require.NoError(t, err)
		require.Equal(t, 2, page.Total)
		complete, err := db.Cases().BackfillComplete(t.Context())
		require.NoError(t, err)
		require.True(t, complete)
		_, err = db.DB().
			ExecContext(t.Context(), `INSERT INTO case_facts(id,case_id,kind,at,detail) VALUES ('bad-health',?,'write_missing',?,'{"transition":42}')`, page.Cases[0].ID, store.FormatTimestamp(at))
		require.NoError(t, err)
		_, err = db.Cases().Health(t.Context())
		require.Error(t, err)
		complete, err = db.Cases().BackfillComplete(t.Context())
		require.NoError(t, err)
		require.True(t, complete)
	})
}

func TestCaseLedgerPageChanges(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude changed rows from an existing traversal and include them on refresh", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
		db.now = func() time.Time { return now }
		ids := []string{
			seedBoundaryCase(t, db, "", "first"),
			seedBoundaryCase(t, db, "", "second"),
			seedBoundaryCase(t, db, "", "third"),
		}
		service := cases.NewService(db.Cases())
		access := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		page, err := service.List(t.Context(), cases.Query{Stage: "all", Limit: 1}, access)
		require.NoError(t, err)
		require.Len(t, page.Cases, 1)
		first := page.Cases[0].ID
		var changed, stable string
		for _, id := range ids {
			if id != first {
				if changed == "" {
					changed = id
				} else {
					stable = id
				}
			}
		}
		now = now.Add(time.Hour)
		_, err = db.DB().
			ExecContext(t.Context(), "UPDATE cases SET updated_at=? WHERE id IN (?,?)", store.FormatTimestamp(now), first, changed)
		require.NoError(t, err)
		next, err := service.List(t.Context(), cases.Query{Stage: "all", Limit: 1, Cursor: page.NextCursor}, access)
		require.NoError(t, err)
		require.Equal(t, 2, next.ChangedSince)
		require.Len(t, next.Cases, 1)
		require.Equal(t, stable, next.Cases[0].ID)
		require.Empty(t, next.NextCursor)
		fresh, err := service.List(t.Context(), cases.Query{Stage: "all", Limit: 3}, access)
		require.NoError(t, err)
		require.Len(t, fresh.Cases, 3)
		require.Zero(t, fresh.ChangedSince)
	})
}

func TestCaseLedgerSearchSignals(t *testing.T) {
	t.Parallel()
	t.Run("Should match an exact URL or second signal without changing the origin order", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		require.NoError(
			t,
			store.ExecuteWriteOperation(
				t.Context(),
				db.db,
				"multi signal search",
				func(ctx context.Context, tx *store.WriteTx) error {
					q := sqlcgen.New(tx)
					origin := cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID}
					for i, key := range []string{"FIRST", "SECOND"} {
						if _, err := recordCaseSighting(
							ctx,
							q,
							origin,
							cases.SignalSighting{Key: key, CaseKey: "shared", Title: key,
								URL: "https://example.invalid/" + key},
							at.Add(time.Duration(i)*time.Minute),
						); err != nil {
							return err
						}
					}
					return nil
				},
			),
		)
		for _, search := range []string{"SECOND", "https://example.invalid/SECOND"} {
			page, err := cases.NewService(db.Cases()).
				List(t.Context(), cases.Query{Search: search}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
			require.NoError(t, err)
			require.Equal(t, 1, page.Total)
			require.Equal(t, "FIRST", page.Cases[0].Origin.Signals[0].Key)
			require.NotNil(t, page.Cases[0].MatchedSignal)
			require.Equal(t, "SECOND", page.Cases[0].MatchedSignal.Key)
		}
	})
}
