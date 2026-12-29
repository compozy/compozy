package globaldb

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := second; actual != first {
			t.Fatalf("second = %#v, want %#v", actual, first)
		}
		snapshot, err := db.Cases().Load(t.Context(), first)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := snapshot.Summary.CaseKey; actual != "incident" {
			t.Fatalf("snapshot.Summary.CaseKey = %#v, want %#v", actual, "incident")
		}
		if actual := len(snapshot.Sightings); actual != 1 {
			t.Fatalf("len(snapshot.Sightings) = %d, want %d", actual, 1)
		}
		if actual := snapshot.Summary.Origin.Signals[0].Title; actual != "Updated" {
			t.Fatalf("snapshot.Summary.Origin.Signals[0].Title = %#v, want %#v", actual, "Updated")
		}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := snapshot.Summary.Title; actual != "Safe" {
			t.Fatalf("snapshot.Summary.Title = %#v, want %#v", actual, "Safe")
		}
		if actual := len(snapshot.Gaps); actual != 1 {
			t.Fatalf("len(snapshot.Gaps) = %d, want %d", actual, 1)
		}
		value, found, err := db.GetAppMetadata(t.Context(), "owner")
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := found; !actual {
			t.Fatalf("found = %v, want true", actual)
		}
		if actual := value; actual != "committed" {
			t.Fatalf("value = %#v, want %#v", actual, "committed")
		}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		service := cases.NewService(db.Cases())
		page, err := service.List(
			t.Context(),
			cases.Query{Search: "PRIVATE-1"},
			cases.AccessFilter{ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{"public"}},
		)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := page.Total; actual != 0 {
			t.Fatalf("page.Total = %v, want zero", actual)
		}
		if actual := page.NoWorkTotal; actual != 0 {
			t.Fatalf("page.NoWorkTotal = %v, want zero", actual)
		}
		if actual := len(page.Cases); actual != 0 {
			t.Fatalf("len(page.Cases) = %d, want zero", actual)
		}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if err := db.Cases().
			SaveSummary(t.Context(), id, &cases.Summary{State: "failed"}, cases.SummaryBasis{Revision: snapshot.Revision - 1}); err != nil {
			t.Fatalf("db.Cases error = %v, want nil", err)
		}
		snapshot, err = db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := snapshot.Summary.State; actual != "settled" {
			t.Fatalf("snapshot.Summary.State = %#v, want %#v", actual, "settled")
		}
		if err := db.Cases().
			SaveSummary(t.Context(), id, &cases.Summary{State: "settled", ClosedAt: store.FormatTimestamp(at)}, cases.SummaryBasis{Revision: snapshot.Revision, ObservedAt: snapshot.ObservedAt}); err != nil {
			t.Fatalf("db.Cases error = %v, want nil", err)
		}
		removed, err := db.Cases().Sweep(t.Context(), at.Add(time.Hour), 1000)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := removed; actual != 1 {
			t.Fatalf("removed = %#v, want %#v", actual, 1)
		}
		_, err = db.Cases().Load(t.Context(), id)
		if !errors.Is(err, cases.ErrNotFound) {
			t.Fatalf("err = %v, want %v", err, cases.ErrNotFound)
		}
		var count int
		if err := db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM case_keys WHERE case_id = ?", id).
			Scan(&count); err != nil {
			t.Fatalf("db.readDB.QueryRowContext error = %v, want nil", err)
		}
		if actual := count; actual != 0 {
			t.Fatalf("count = %v, want zero", actual)
		}
	})
}

func TestCaseLedgerSightings(t *testing.T) {
	t.Parallel()
	db, workspace, parent, at := subagentFixture(t)
	instance, err := db.Instances().
		Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, parent, 10)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	poll := heartbeat.PolledSource{
		Polled: true,
		Ref:    source.Ref{ID: "issues", Script: "poll"},
		Result: source.Result{Items: []source.Item{{Key: "ISSUE-1", Title: "Alert"}}},
	}
	write := func(p heartbeat.PolledSource, at time.Time) {
		t.Helper()
		if err := store.ExecuteWriteOperation(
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
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
	}
	for i := range 200 {
		write(poll, at.Add(time.Duration(i)*time.Second))
	}
	page, err := cases.NewService(db.Cases()).
		List(t.Context(), cases.Query{Search: "ISSUE-1"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(page.Cases); actual != 1 {
		t.Fatalf("len(page.Cases) = %d, want %d", actual, 1)
	}
	id := page.Cases[0].ID
	snapshot, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(snapshot.Sightings); actual != 1 {
		t.Fatalf("len(snapshot.Sightings) = %d, want %d", actual, 1)
	}
	if actual := len(snapshot.Attempts); actual != 1 {
		t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 1)
	}
	if actual := snapshot.Attempts[0].Status; actual != "canceled" {
		t.Fatalf("snapshot.Attempts[0].Status = %#v, want %#v", actual, "canceled")
	}
	if actual := snapshot.Summary.Origin.Signals[0].LastSeenAt; actual != store.FormatTimestamp(
		at.Add(199*time.Second),
	) {
		t.Fatalf(
			"snapshot.Summary.Origin.Signals[0].LastSeenAt = %#v, want %#v",
			actual,
			store.FormatTimestamp(at.Add(199*time.Second)),
		)
	}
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
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(snapshot.Sightings); actual != 1 {
		t.Fatalf("len(snapshot.Sightings) = %d, want %d", actual, 1)
	}
	if actual := snapshot.Revision; actual != initialRevision {
		t.Fatalf("snapshot.Revision = %#v, want %#v", actual, initialRevision)
	}
	if actual := snapshot.Summary.UpdatedAt; actual != initialUpdated {
		t.Fatalf("snapshot.Summary.UpdatedAt = %#v, want %#v", actual, initialUpdated)
	}
	empty := poll
	empty.Result = source.Result{}
	write(empty, at.Add(4*time.Hour))
	write(poll, at.Add(5*time.Hour))
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(snapshot.Sightings); actual != 2 {
		t.Fatalf("len(snapshot.Sightings) = %d, want %d", actual, 2)
	}
	if actual := len(snapshot.Attempts); actual != 2 {
		t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 2)
	}
	before, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	preview, err := db.Instances().SourceCases(t.Context(), instance.ID, []heartbeat.PolledSource{{
		Polled: true, Ref: poll.Ref,
		Result: source.Result{Items: []source.Item{
			{Key: "ISSUE-2", CaseKey: "OTHER"}, {Key: "ISSUE-1", CaseKey: "GROUP"}, {Key: "ISSUE-4", CaseKey: "GROUP"},
			{Key: "ISSUE-3", Status: "resolved"}, {Key: "ISSUE-5", CaseKey: "NEXT"}, {Key: "ISSUE-6", CaseKey: "NEXT"},
		}},
	}})
	if err != nil {
		t.Fatalf("db.Instances().SourceCases error = %v, want nil", err)
	}
	if want := []heartbeat.SourceCase{
		{SourceID: "issues", ItemKey: "ISSUE-2", CaseKey: "OTHER", NewCase: 1},
		{SourceID: "issues", ItemKey: "ISSUE-1", CaseKey: "GROUP", CaseID: id},
		{SourceID: "issues", ItemKey: "ISSUE-4", CaseKey: "GROUP", CaseID: id},
		{SourceID: "issues", ItemKey: "ISSUE-5", CaseKey: "NEXT", NewCase: 2},
		{SourceID: "issues", ItemKey: "ISSUE-6", CaseKey: "NEXT", NewCase: 2},
	}; !slices.Equal(preview, want) {
		t.Fatalf("source cases = %#v, want %#v", preview, want)
	}
	poll.Result.Items[0].Title = "Changed alert"
	write(poll, at.Add(6*time.Hour))
	after, err := sqlcgen.New(db.readDB).GetCase(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := after.Revision; actual != before.Revision+2 {
		t.Fatalf("after.Revision = %#v, want %#v", actual, before.Revision+2)
	}
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(snapshot.Attempts); actual != 3 {
		t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 3)
	}
	if actual := len(snapshot.Sightings); actual != 2 {
		t.Fatalf("a changed item counted as a new occurrence: sightings = %d, want 2", actual)
	}
	_, err = db.InstanceReports().AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{
		SourceKey: "occ:proposed-again",
		Kind:      "proposal",
		Payload: []byte(
			`{"proposals":[{"title":"Investigate again","body":"Inspect","item_keys":["source:issues:ISSUE-1"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-1"}]}]}`,
		),
	})
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if err := store.ExecuteWriteOperation(
		t.Context(),
		db.db,
		"repeat proposal",
		func(ctx context.Context, tx *store.WriteTx) error {
			// This check admits the case, and its session does not start.
			changed := poll
			changed.Result.Items = []source.Item{{Key: "ISSUE-1", Title: "Alert before a failed start"}}
			admittedAt := at.Add(6*time.Hour + 30*time.Minute)
			recordCaseSightings(ctx, tx, instance.ID, "never-started", []heartbeat.PolledSource{changed}, admittedAt)
			recordCaseFinish(ctx, tx, &heartbeat.FinishRequest{
				InstanceID: instance.ID, OccurrenceID: "never-started", Now: admittedAt.Add(time.Second),
				Result: string(heartbeat.WakeResultFailed), NoSession: true,
			}, sqlcgen.AgentInstanceWakeState{
				OccurrenceStartedAt: store.FormatTimestamp(admittedAt), TriageSessionID: "sess-never-started",
			})
			recordCaseFinish(ctx, tx, &heartbeat.FinishRequest{
				InstanceID:   instance.ID,
				OccurrenceID: "proposed-again",
				Report:       &agentinstance.ReportInput{},
				Now:          at.Add(7 * time.Hour),
				NoSession:    true,
			}, sqlcgen.AgentInstanceWakeState{
				OccurrenceStartedAt: store.FormatTimestamp(
					at.Add(7 * time.Hour),
				),
				TriageSessionID: "sess-never-started",
			})
			return nil
		},
	); err != nil {
		t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
	}
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(snapshot.Attempts); actual != 5 {
		t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 5)
	}
	admitted := slices.IndexFunc(snapshot.Attempts, func(a cases.AttemptRecord) bool {
		return a.ID == caseCheckPrefix+"never-started_"+id
	})
	if admitted < 0 || snapshot.Attempts[admitted].SessionID != "" {
		t.Fatalf("attempts = %+v, want the admitted check without a session", snapshot.Attempts)
	}
	if slices.ContainsFunc(snapshot.Attempts, func(a cases.AttemptRecord) bool { return a.Deleted }) {
		t.Fatal("a check whose session never started was recorded as a deleted session")
	}
	q := sqlcgen.New(db.readDB)
	absenceQuery := sqlcgen.ListCaseSourceCasesParams{ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		OriginKind: "heartbeat_source", SourceID: "issues", SourceRef: "script:poll", PresentKeys: `["ISSUE-1"]`}
	absent, err := q.ListCaseSourceCases(t.Context(), absenceQuery)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(absent); actual != 0 {
		t.Fatalf("len(absent) = %d, want zero", actual)
	}
	absenceQuery.PresentKeys = `[]`
	absent, err = q.ListCaseSourceCases(t.Context(), absenceQuery)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := absent; !reflect.DeepEqual(actual, []string{id}) {
		t.Fatalf("absent = %#v, want %#v", actual, []string{id})
	}
	write(empty, at.Add(8*time.Hour))
	absent, err = q.ListCaseSourceCases(t.Context(), absenceQuery)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(absent); actual != 0 {
		t.Fatalf("len(absent) = %d, want zero", actual)
	}
	// A source that still lists the item after the operator's resolved does not reopen the case [IT-043].
	poll.Result.Items[0].Title = "Alert"
	write(poll, at.Add(8*time.Hour))
	db.now = func() time.Time { return at.Add(9 * time.Hour) }
	if _, err := cases.NewService(db.Cases()).Conclude(
		t.Context(),
		cases.OperatorStatement{CaseID: id, Kind: "resolved"},
		cases.AccessFilter{AllProfiles: true, AllWorkspaces: true},
	); err != nil {
		t.Fatal(err)
	}
	state := func() (string, int) {
		t.Helper()
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		value := cases.Assemble(&snapshot)
		return value.State, len(value.Periods)
	}
	write(poll, at.Add(10*time.Hour))
	if got, periods := state(); got != "resolved" || periods != 1 {
		t.Fatalf("state=%s periods=%d, want resolved in one period", got, periods)
	}
	write(empty, at.Add(11*time.Hour))
	write(poll, at.Add(12*time.Hour))
	if got, periods := state(); got != "regressed" || periods != 2 {
		t.Fatalf("state=%s periods=%d, want regressed in two periods", got, periods)
	}
	// The case keeps its proposals after the retention removed the delivered reports [IT-005].
	snapshot, err = db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(t.Context(), `UPDATE agent_instance_reports
		SET state='delivered', picks_tracked=0, delivered_at=created_at`); err != nil {
		t.Fatal(err)
	}
	swept, err := db.InstanceReports().SweepTerminalReports(t.Context(), at.AddDate(10, 0, 0), 0, 100)
	if err != nil || swept == 0 {
		t.Fatalf("swept = %d, err = %v, want the delivered reports", swept, err)
	}
	kept, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kept.Attempts, snapshot.Attempts) || !reflect.DeepEqual(kept.Links, snapshot.Links) {
		t.Fatalf("attempts after the sweep = %+v, want %+v", kept.Attempts, snapshot.Attempts)
	}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = db.DB().
			ExecContext(t.Context(), `CREATE TRIGGER fail_case_signal BEFORE INSERT ON case_signals BEGIN SELECT RAISE(FAIL,'injected'); END`)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		polls := []heartbeat.PolledSource{
			{
				Polled: true,
				Ref:    source.Ref{ID: "issues", Script: "poll"},
				Result: source.Result{Items: []source.Item{{Key: "NEW"}}},
			},
		}
		if err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"missing item fixture",
			func(ctx context.Context, tx *store.WriteTx) error {
				recordHeartbeatSourceOutcomes(ctx, tx, instance.ID, "check", polls, at, at.Add(time.Hour))
				recordCaseSightings(ctx, tx, instance.ID, "check", polls, at)
				return nil
			},
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
		rows, err := sqlcgen.New(db.readDB).
			ListHeartbeatSourceOutcomes(t.Context(), sqlcgen.ListHeartbeatSourceOutcomesParams{InstanceID: instance.ID, CheckID: "check"})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(rows); actual != 1 {
			t.Fatalf("len(rows) = %d, want %d", actual, 1)
		}
		if actual := rows[0].ItemsMissing; actual != 1 {
			t.Fatalf("rows[0].ItemsMissing = %#v, want %#v", actual, 1)
		}
		var count int
		if err := db.readDB.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM cases").Scan(&count); err != nil {
			t.Fatalf("db.readDB.QueryRowContext error = %v, want nil", err)
		}
		if actual := count; actual != 0 {
			t.Fatalf("count = %v, want zero", actual)
		}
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
			if err := store.ExecuteWriteOperation(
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
			); err != nil {
				t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
			}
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
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if bound {
				_, err = db.DB().
					ExecContext(t.Context(), `CREATE TRIGGER fail_case_delegation BEFORE INSERT ON case_attempts WHEN NEW.kind='delegated' BEGIN SELECT RAISE(FAIL,'injected'); END`)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
			reserved := reserveSubagent(t, db, workspace, parent, "delegation", at.Add(time.Minute))
			if actual := reserved.ID; actual != "delegation" {
				t.Fatalf("reserved.ID = %#v, want %#v", actual, "delegation")
			}
			other, err := db.Cases().Load(t.Context(), otherID)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(other.Attempts); actual != 1 {
				t.Fatalf("len(other.Attempts) = %d, want %d", actual, 1)
			}
			if actual := len(other.Gaps); actual != 0 {
				t.Fatalf("len(other.Gaps) = %d, want zero", actual)
			}
			snapshot, err := db.Cases().Load(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(snapshot.Attempts); actual != 1 {
				t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 1)
			}
			if !bound {
				if actual := len(snapshot.Gaps); actual != 0 {
					t.Fatalf("len(snapshot.Gaps) = %d, want zero", actual)
				}
				return
			}
			if actual := len(snapshot.Gaps); actual != 1 {
				t.Fatalf("len(snapshot.Gaps) = %d, want %d", actual, 1)
			}
			_, err = db.DB().ExecContext(t.Context(), "DROP TRIGGER fail_case_delegation")
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatalf("db.Cases error = %v, want nil", err)
			}
			snapshot, err = db.Cases().Load(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(snapshot.Attempts); actual != 2 {
				t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 2)
			}
			if actual := len(snapshot.Gaps); actual != 0 {
				t.Fatalf("len(snapshot.Gaps) = %d, want zero", actual)
			}
			registerSubagentSession(t, db, workspace, "child", parent, "", at)
			_, err = db.LinkChild(t.Context(), "delegation", "child", at.Add(2*time.Minute))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			snapshot, err = db.Cases().Load(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := snapshot.Attempts[1].SessionID; actual != "child" {
				t.Fatalf("snapshot.Attempts[1].SessionID = %#v, want %#v", actual, "child")
			}
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatalf("db.Cases error = %v, want nil", err)
			}
			again, err := db.Cases().Load(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(again.Attempts); actual != 2 {
				t.Fatalf("len(again.Attempts) = %d, want %d", actual, 2)
			}
		})
	}
}

func TestCaseLedgerCatalog(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	at := "2026-01-01T00:00:00Z"
	if err := store.ExecuteWriteOperation(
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
	); err != nil {
		t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
	}
	service := cases.NewService(db.Cases())
	access := cases.AccessFilter{ProfileID: store.DefaultProfileID, AllWorkspaces: true}
	page, err := service.List(t.Context(), cases.Query{}, access)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(page.Cases); actual != 0 {
		t.Fatalf("len(page.Cases) = %d, want zero", actual)
	}
	if actual := page.Total; actual != 0 {
		t.Fatalf("page.Total = %v, want zero", actual)
	}
	if actual := page.NoWorkTotal; actual != 5000 {
		t.Fatalf("page.NoWorkTotal = %#v, want %#v", actual, 5000)
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err = service.List(t.Context(), cases.Query{Stage: "no_work", Limit: 100, Cursor: cursor}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := page.Total; actual != 5000 {
			t.Fatalf("page.Total = %#v, want %#v", actual, 5000)
		}
		for _, value := range page.Cases {
			if actual := seen[value.ID]; actual {
				t.Fatalf("seen[value.ID] = %v, want false", actual)
			}
			seen[value.ID] = true
		}
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	if actual := len(seen); actual != 5000 {
		t.Fatalf("len(seen) = %d, want %d", actual, 5000)
	}
	for _, search := range []string{"árvore", "%", "_", "<b>"} {
		page, err := service.List(t.Context(), cases.Query{Search: search, Limit: 1}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := page.Total; actual != 5000 {
			t.Fatalf("page.Total = %#v, want %#v", actual, 5000)
		}
		if actual := page.Stage; actual != "all" {
			t.Fatalf("page.Stage = %#v, want %#v", actual, "all")
		}
	}
	if err := store.ExecuteWriteOperation(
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
	); err != nil {
		t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
	}
	value, err := service.Get(t.Context(), "case-0000", access)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := value.Counts.Attempts; actual != 150 {
		t.Fatalf("value.Counts.Attempts = %#v, want %#v", actual, 150)
	}
	// The detail pages the attempts, and the graph still counts every one of them.
	agents := 0
	for _, node := range value.Graph.Nodes {
		if node.Kind != "agent" {
			continue
		}
		agents++
		if node.AttemptsTotal != 150 {
			t.Fatalf("node.AttemptsTotal = %d, want 150", node.AttemptsTotal)
		}
	}
	if agents != 1 {
		t.Fatalf("agent nodes = %d, want 1", agents)
	}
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
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	_, err = db.InstanceReports().
		AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{SourceKey: "occ:backfill", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Investigate ISSUE-9","body":"Inspect the alert","item_keys":["source:issues:ISSUE-9"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-9","summary":"Stored alert"}]}]}`)})
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if err := db.Cases().Maintain(t.Context(), 1); err != nil {
		t.Fatalf("db.Cases error = %v, want nil", err)
	}
	page, err := cases.NewService(db.Cases()).
		List(t.Context(), cases.Query{Search: "ISSUE-9"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(page.Cases); actual != 1 {
		t.Fatalf("len(page.Cases) = %d, want %d", actual, 1)
	}
	id := page.Cases[0].ID
	first, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := len(first.Attempts); actual != 1 {
		t.Fatalf("len(first.Attempts) = %d, want %d", actual, 1)
	}
	if err := db.Close(t.Context()); err != nil {
		t.Fatalf("db.Close error = %v, want nil", err)
	}
	db = openGlobalDBForTest(t, path)
	for range 8 {
		if err := db.Cases().Maintain(t.Context(), 1); err != nil {
			t.Fatalf("db.Cases error = %v, want nil", err)
		}
	}
	again, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := again.Revision; actual != first.Revision {
		t.Fatalf("again.Revision = %#v, want %#v", actual, first.Revision)
	}
	if actual := again.Attempts; !reflect.DeepEqual(actual, first.Attempts) {
		t.Fatalf("again.Attempts = %#v, want %#v", actual, first.Attempts)
	}
	state, err := db.Cases().Health(t.Context())
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	if actual := state.BackfillComplete; !actual {
		t.Fatalf("state.BackfillComplete = %v, want true", actual)
	}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		finalReport := fmt.Sprintf("report-%03d", caseBackfillRowsPerWrite)
		payloads := make([]string, caseBackfillRowsPerWrite+1)
		for i := range payloads {
			payloads[i] = `{"proposals":[]}`
		}
		payloads[0] = `{"proposals":[{"title":"First","item_keys":["source:issues:FIRST"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"FIRST"}]}]}`
		payloads[1] = `{"proposals":"invalid-shape"}`
		payloads[len(payloads)-1] = `{"proposals":[{"title":"Last","item_keys":["source:issues:LAST"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"LAST"}]}]}`
		for i, payload := range payloads {
			id := fmt.Sprintf("report-%03d", i)
			_, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at) VALUES (?,?,?,'proposal',?,?)`,
					id,
					instance.ID, fmt.Sprintf("occ:bad-%d", i), payload, store.FormatTimestamp(at))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
		}
		interrupted := errors.New("fixture interrupted backfill")
		commits := 0
		ctx := store.ContextWithMutationCommitFence(t.Context(), func(context.Context) error {
			commits++
			if commits == 2 {
				return interrupted
			}
			return nil
		})
		if err := db.Cases().Maintain(ctx, 100); !errors.Is(err, interrupted) {
			t.Fatalf("Maintain error = %v, want interruption in the second transaction", err)
		}
		position, err := loadCaseBackfillPosition(t.Context(), db.Cases().readQueries)
		if err != nil || position.Phase != caseBackfillReports || position.After < "report-000" ||
			position.After >= finalReport {
			t.Fatalf("position = %+v, error = %v, want a committed prefix of the reports", position, err)
		}
		if err := db.Close(t.Context()); err != nil {
			t.Fatalf("db.Close error = %v, want nil", err)
		}
		db = openGlobalDBForTest(t, path)
		for range 8 {
			if err := db.Cases().Maintain(t.Context(), 100); err != nil {
				t.Fatalf("db.Cases error = %v, want nil", err)
			}
		}
		page, err := cases.NewService(db.Cases()).
			List(t.Context(), cases.Query{Stage: "all"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := page.Total; actual != 2 {
			t.Fatalf("page.Total = %#v, want %#v", actual, 2)
		}
		complete, err := db.Cases().BackfillComplete(t.Context())
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := complete; !actual {
			t.Fatalf("complete = %v, want true", actual)
		}
		_, err = db.DB().
			ExecContext(t.Context(), `INSERT INTO case_facts(id,case_id,kind,at,detail) VALUES ('bad-health',?,'write_missing',?,'{"transition":42}')`, page.Cases[0].ID, store.FormatTimestamp(at))
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		_, err = db.Cases().Health(t.Context())
		if err == nil {
			t.Fatal("err = nil, want an error")
		}
		complete, err = db.Cases().BackfillComplete(t.Context())
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := complete; !actual {
			t.Fatalf("complete = %v, want true", actual)
		}
	})
}

func TestCaseLedgerBackfillFailingRow(t *testing.T) {
	t.Parallel()
	t.Run("Should skip a row that always fails and complete the backfill", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "failing-row", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		registerSubagentSession(t, db, workspace, "parent", "", "", at)
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID,
			AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, "parent", 10)
		if err != nil {
			t.Fatal(err)
		}
		for i, key := range []string{"BROKEN", "GOOD"} {
			payload := fmt.Sprintf(`{"proposals":[{"title":%[1]q,"sources":[{"source_id":"issues",`+
				`"source_ref":"script:poll","item_key":%[1]q}]}]}`, key)
			if _, err := db.DB().ExecContext(t.Context(),
				`INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at)
				 VALUES (?,?,?,'proposal',?,?)`,
				fmt.Sprintf("report-%d", i), instance.ID, "occ:"+key, payload, store.FormatTimestamp(at),
			); err != nil {
				t.Fatal(err)
			}
		}
		// A pick index that is not a number fails each read of the first report.
		if _, err := db.DB().ExecContext(t.Context(),
			`INSERT INTO agent_instance_proposal_picks(report_id,proposal_index,instance_id,actor,target_session_id,picked_at)
			 VALUES ('report-0','broken',?,'operator','parent',?)`, instance.ID, store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		for range 8 {
			if err := db.Cases().Maintain(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
		}
		page, err := cases.NewService(db.Cases()).
			List(t.Context(), cases.Query{Stage: "all"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
		if err != nil || page.Total != 1 {
			t.Fatalf("total=%d err=%v, want only the good report", page.Total, err)
		}
		complete, err := db.Cases().BackfillComplete(t.Context())
		if err != nil || !complete {
			t.Fatalf("complete=%v err=%v", complete, err)
		}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(page.Cases); actual != 1 {
			t.Fatalf("len(page.Cases) = %d, want %d", actual, 1)
		}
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
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		next, err := service.List(t.Context(), cases.Query{Stage: "all", Limit: 1, Cursor: page.NextCursor}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := next.ChangedSince; actual != 2 {
			t.Fatalf("next.ChangedSince = %#v, want %#v", actual, 2)
		}
		if actual := len(next.Cases); actual != 1 {
			t.Fatalf("len(next.Cases) = %d, want %d", actual, 1)
		}
		if actual := next.Cases[0].ID; actual != stable {
			t.Fatalf("next.Cases[0].ID = %#v, want %#v", actual, stable)
		}
		if actual := len(next.NextCursor); actual != 0 {
			t.Fatalf("len(next.NextCursor) = %d, want zero", actual)
		}
		fresh, err := service.List(t.Context(), cases.Query{Stage: "all", Limit: 3}, access)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(fresh.Cases); actual != 3 {
			t.Fatalf("len(fresh.Cases) = %d, want %d", actual, 3)
		}
		if actual := fresh.ChangedSince; actual != 0 {
			t.Fatalf("fresh.ChangedSince = %v, want zero", actual)
		}
	})
}

func TestCaseLedgerStateFilterDisclosure(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, origin, attempt, state string
		want                         int
	}{
		{"Should not match a source result without access to the source", "hidden", "reader", "resolved", 0},
		{"Should not match the result of a hidden session", "reader", "hidden", "no_action", 0},
		{"Should not match a stall that a hidden result could cover", "hidden", "reader", "stalled", 0},
		{"Should match a live state of a partly readable case", "hidden", "reader", "needs_operator", 1},
		{"Should match a result of a case read in full", "reader", "reader", "resolved", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			id := seedBoundaryCase(t, db, test.origin, "disclosure")
			if _, err := db.DB().ExecContext(t.Context(),
				`INSERT INTO case_attempts(id,case_id,kind,profile_id,workspace_id) VALUES ('seen',?,'pick',?,'reader'),
				 ('other',?,'pick',?,?)`,
				id, store.DefaultProfileID, id, store.DefaultProfileID, test.attempt,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(t.Context(), `UPDATE cases SET state=? WHERE id=?`, test.state, id); err != nil {
				t.Fatal(err)
			}
			page, err := cases.NewService(db.Cases()).List(t.Context(),
				cases.Query{Stage: "all", States: []string{test.state}},
				cases.AccessFilter{ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{"reader"}})
			if err != nil || page.Total != test.want || len(page.Cases) != test.want {
				t.Fatalf("total=%d rows=%d err=%v, want %d", page.Total, len(page.Cases), err, test.want)
			}
		})
	}
}

func TestCaseLedgerStreamChanges(t *testing.T) {
	t.Parallel()
	t.Run("Should return each committed change once, also after the latest case is removed", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		repo := db.Cases()
		all := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		position, err := repo.ChangeHead(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		read := func(access cases.AccessFilter, want ...string) {
			t.Helper()
			changes, next, err := repo.Changes(t.Context(), access, position)
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{}
			for _, change := range changes {
				ids = append(ids, change.CaseID)
			}
			if !slices.Equal(ids, want) {
				t.Fatalf("changes = %v, want %v", ids, want)
			}
			position = next
		}
		first := seedBoundaryCase(t, db, "", "stream-first")
		read(all, first)
		read(all)
		if _, err := db.DB().ExecContext(t.Context(), "DELETE FROM cases WHERE id=?", first); err != nil {
			t.Fatal(err)
		}
		second := seedBoundaryCase(t, db, "", "stream-second")
		read(all, second)
		before := position
		seedBoundaryCase(t, db, "", "stream-hidden")
		read(cases.AccessFilter{ProfileID: "other"})
		if position <= before {
			t.Fatalf("position = %d, want past %d", position, before)
		}
	})
}

func TestCaseLedgerSummaryChange(t *testing.T) {
	t.Parallel()
	t.Run("Should return a case again when its summary moves it into the list", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		repo := db.Cases()
		all := cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
		id := seedBoundaryCase(t, db, "", "summary-change")
		// The reader has the first change of the case, while the list still hides it.
		position, err := repo.ChangeHead(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := repo.Load(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		basis := cases.SummaryBasis{Revision: snapshot.Revision, ObservedAt: snapshot.ObservedAt}
		save := func(summary cases.Summary, basis cases.SummaryBasis, want int) {
			t.Helper()
			if err := repo.SaveSummary(t.Context(), id, &summary, basis); err != nil {
				t.Fatal(err)
			}
			changes, next, err := repo.Changes(t.Context(), all, position)
			if err != nil {
				t.Fatal(err)
			}
			if len(changes) != want {
				t.Fatalf("changes = %v, want %d", changes, want)
			}
			position = next
		}
		worked := cases.Summary{State: "in_progress", Worked: true}
		stale := basis
		stale.Revision--
		save(worked, stale, 0)
		save(worked, basis, 1)
		save(worked, basis, 0)
		save(cases.Summary{State: "failed", Worked: true}, basis, 1)
	})
}

func TestCaseLedgerSearchSignals(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore case and accents in a title", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		if err := store.ExecuteWriteOperation(
			t.Context(),
			db.db,
			"accented title search",
			func(ctx context.Context, tx *store.WriteTx) error {
				q := sqlcgen.New(tx)
				origin := cases.Origin{Kind: "synthetic", ProfileID: store.DefaultProfileID}
				for key, title := range map[string]string{
					"ONE": "Gestão de notas", "TWO": "Gestao mensal", "THREE": "Notas",
				} {
					if _, err := recordCaseSighting(
						ctx,
						q,
						origin,
						cases.SignalSighting{Key: key, CaseKey: key, Title: title},
						time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					); err != nil {
						return err
					}
				}
				return nil
			},
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
		for _, search := range []string{"gestao", "GESTÃO"} {
			page, err := cases.NewService(db.Cases()).
				List(t.Context(), cases.Query{Search: search}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
			if err != nil {
				t.Fatalf("List(%q) error = %v, want nil", search, err)
			}
			if page.Total != 2 {
				t.Fatalf("List(%q).Total = %d, want 2", search, page.Total)
			}
		}
	})
	t.Run("Should match an exact URL or second signal without changing the origin order", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := store.ExecuteWriteOperation(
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
		); err != nil {
			t.Fatalf("store.ExecuteWriteOperation error = %v, want nil", err)
		}
		for _, search := range []string{"SECOND", "https://example.invalid/SECOND"} {
			page, err := cases.NewService(db.Cases()).
				List(t.Context(), cases.Query{Search: search}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := page.Total; actual != 1 {
				t.Fatalf("page.Total = %#v, want %#v", actual, 1)
			}
			if actual := page.Cases[0].Origin.Signals[0].Key; actual != "FIRST" {
				t.Fatalf("page.Cases[0].Origin.Signals[0].Key = %#v, want %#v", actual, "FIRST")
			}
			if actual := page.Cases[0].MatchedSignal; actual == nil {
				t.Fatalf("page.Cases[0].MatchedSignal = %#v, want non-nil", actual)
			}
			if actual := page.Cases[0].MatchedSignal.Key; actual != "SECOND" {
				t.Fatalf("page.Cases[0].MatchedSignal.Key = %#v, want %#v", actual, "SECOND")
			}
		}
	})
}

func TestCaseCatalogSessionAttempt(t *testing.T) {
	t.Parallel()
	t.Run("Should name the latest attempt of the session that the reader may see", func(t *testing.T) {
		t.Parallel()
		attempt := func(id, session, startedAt string, accessible bool) cases.Attempt {
			return cases.Attempt{
				ID:        id,
				StartedAt: startedAt,
				Session:   &cases.SessionRef{Accessible: accessible, SessionID: session},
			}
		}
		steps := []cases.Step{
			{Attempts: []cases.Attempt{attempt("late", "s-demo", "2026-01-01T03:00:00Z", true)}},
			{Attempts: []cases.Attempt{
				attempt("early", "s-demo", "2026-01-01T01:00:00Z", true),
				attempt("other", "s-other", "2026-01-01T04:00:00Z", true),
				attempt("hidden", "s-demo", "2026-01-01T05:00:00Z", false),
			}},
		}
		if got := latestSessionAttempt(steps, "s-demo"); got != "late" {
			t.Fatalf("latestSessionAttempt() = %q, want late", got)
		}
	})
}
