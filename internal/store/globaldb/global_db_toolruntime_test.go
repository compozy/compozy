package globaldb

import (
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolruntime"
)

// Invariant: an observed identity keeps its latest owner across durable reads.
// Owning layer/canonical suite: globaldb process-record persistence.
func TestGlobalDBSessionProcessObservations(t *testing.T) {
	t.Parallel()
	t.Run("Should replace ownership without replacing the process identity or first observation", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		start := time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)
		observation := sessionprocess.Observation{
			PID: 1234, StartedAt: start, FirstSeen: start.Add(time.Second),
			Owner:       sessionprocess.Owner{SessionID: "sess-old", WorkspaceID: "ws-old", ProfileID: "profile-old"},
			Attribution: "lineage",
			KernelToken: "boot:123",
		}
		if err := db.SaveProcessObservations(ctx, []sessionprocess.Observation{observation}, nil); err != nil {
			t.Fatal(err)
		}
		observation.Owner = sessionprocess.Owner{
			SessionID: "sess-new", WorkspaceID: "ws-new", ProfileID: "profile-new", Name: "Moved session",
		}
		observation.Attribution = "env"
		if err := db.SaveProcessObservations(ctx, []sessionprocess.Observation{observation}, nil); err != nil {
			t.Fatal(err)
		}
		rows, err := db.LoadProcessObservations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0] != observation {
			t.Fatalf("reloaded observations = %+v, want %+v", rows, observation)
		}
	})
	// Invariant: the additive token migration preserves legacy observations across reopen.
}

func TestGlobalDBToolProcessRecords(t *testing.T) {
	t.Parallel()

	t.Run("Should persist and update tool process records", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		startedAt := time.Date(2026, 4, 24, 11, 0, 0, 0, time.UTC)
		record := toolruntime.ProcessRecord{
			ID:             "proc-globaldb",
			Source:         toolruntime.ProcessSourceACPTerminal,
			Owner:          toolruntime.ProcessOwner{SessionID: "sess-1", TurnID: "turn-1", TerminalID: "term-1"},
			PID:            1234,
			ProcessGroupID: 1234,
			Command:        "sleep",
			Args:           []string{"60"},
			Cwd:            "/workspace",
			StartedAt:      startedAt,
			StartedByPID:   4321,
			State:          toolruntime.ProcessStateRunning,
			CreatedAt:      startedAt,
			UpdatedAt:      startedAt,
		}

		if err := globalDB.UpsertProcessRecord(ctx, record); err != nil {
			t.Fatalf("UpsertProcessRecord() error = %v", err)
		}
		records, err := globalDB.ListProcessRecords(ctx, toolruntime.ProcessQuery{
			Scope: toolruntime.InterruptScope{SessionID: "sess-1", TurnID: "turn-1"},
		})
		if err != nil {
			t.Fatalf("ListProcessRecords() error = %v", err)
		}
		if got, want := len(records), 1; got != want {
			t.Fatalf("records = %d, want %d", got, want)
		}
		if records[0].Owner.TerminalID != "term-1" || records[0].Args[0] != "60" {
			t.Fatalf("record = %#v, want persisted owner and args", records[0])
		}

		exitCode := 130
		completedAt := startedAt.Add(time.Minute)
		if err := globalDB.UpdateProcessRecordState(ctx, toolruntime.ProcessStateUpdate{
			ID:          record.ID,
			State:       toolruntime.ProcessStateInterrupted,
			ExitCode:    &exitCode,
			Error:       "canceled",
			UpdatedAt:   completedAt,
			CompletedAt: &completedAt,
		}); err != nil {
			t.Fatalf("UpdateProcessRecordState() error = %v", err)
		}
		records, err = globalDB.ListProcessRecords(ctx, toolruntime.ProcessQuery{
			IDs:    []string{record.ID},
			States: []toolruntime.ProcessState{toolruntime.ProcessStateInterrupted},
		})
		if err != nil {
			t.Fatalf("ListProcessRecords(updated) error = %v", err)
		}
		if got, want := len(records), 1; got != want {
			t.Fatalf("updated records = %d, want %d", got, want)
		}
		updated := records[0]
		if updated.ExitCode == nil || *updated.ExitCode != exitCode {
			t.Fatalf("updated.ExitCode = %v, want %d", updated.ExitCode, exitCode)
		}
		if updated.CompletedAt == nil || !updated.CompletedAt.Equal(completedAt) {
			t.Fatalf("updated.CompletedAt = %v, want %s", updated.CompletedAt, completedAt)
		}
	})

	t.Run("Should reject state updates for missing records", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		err := globalDB.UpdateProcessRecordState(ctx, toolruntime.ProcessStateUpdate{
			ID:        "proc-missing",
			State:     toolruntime.ProcessStateCompleted,
			UpdatedAt: time.Date(2026, 4, 24, 11, 0, 0, 0, time.UTC),
		})
		if !errors.Is(err, toolruntime.ErrProcessNotFound) {
			t.Fatalf("UpdateProcessRecordState(missing) error = %v, want ErrProcessNotFound", err)
		}
	})

	t.Run("Should sweep only old finished process records in bounded batches", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		cutoff := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
		old := cutoff.Add(-time.Minute)
		for _, record := range []toolruntime.ProcessRecord{
			{ID: "old-completed", State: toolruntime.ProcessStateCompleted, UpdatedAt: old},
			{ID: "old-failed", State: toolruntime.ProcessStateFailed, UpdatedAt: old},
			{ID: "old-stale", State: toolruntime.ProcessStateStale, UpdatedAt: old},
			{ID: "old-interrupted", State: toolruntime.ProcessStateInterrupted, UpdatedAt: old},
			{ID: "old-interrupting", State: toolruntime.ProcessStateInterrupting, UpdatedAt: old},
			{ID: "old-running", State: toolruntime.ProcessStateRunning, UpdatedAt: old},
			{ID: "fresh-completed", State: toolruntime.ProcessStateCompleted, UpdatedAt: cutoff},
		} {
			record.Source = toolruntime.ProcessSourceTerminal
			record.CreatedAt = old
			if err := globalDB.UpsertProcessRecord(ctx, record); err != nil {
				t.Fatalf("UpsertProcessRecord(%q) error = %v", record.ID, err)
			}
		}
		for _, want := range []int64{3, 1, 0} {
			deleted, err := globalDB.SweepFinishedProcessRecords(ctx, cutoff, 3)
			if err != nil {
				t.Fatalf("SweepFinishedProcessRecords() error = %v", err)
			}
			if deleted != want {
				t.Fatalf("SweepFinishedProcessRecords() = %d, want %d", deleted, want)
			}
		}
		want := []string{"fresh-completed", "old-interrupting", "old-running"}
		if got := toolProcessIDs(t, globalDB); !slices.Equal(got, want) {
			t.Fatalf("process records after the sweep = %v, want %v", got, want)
		}
	})

	t.Run("Should delete the finished process records of a deleted session", func(t *testing.T) {
		t.Parallel()

		at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
		for name, remove := range map[string]func(*testing.T, *GlobalDB, string) error{
			"session delete": func(t *testing.T, globalDB *GlobalDB, _ string) error {
				return globalDB.DeleteSession(testutil.Context(t), "sess-deleted")
			},
			"archived session delete": func(t *testing.T, globalDB *GlobalDB, workspaceID string) error {
				ctx := testutil.Context(t)
				if _, err := globalDB.SetSessionArchived(ctx, workspaceID, "sess-deleted", true); err != nil {
					return err
				}
				return globalDB.DeleteArchivedSession(ctx, store.ArchivedSessionDelete{
					SessionID: "sess-deleted", ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID,
				})
			},
			"workspace delete": func(t *testing.T, globalDB *GlobalDB, workspaceID string) error {
				return globalDB.DeleteWorkspace(testutil.Context(t), workspaceID)
			},
		} {
			t.Run("Should cover the "+name, func(t *testing.T) {
				t.Parallel()

				ctx := testutil.Context(t)
				globalDB := openTestGlobalDB(t)
				deleted := registerWorkspaceForGlobalTests(
					t,
					globalDB,
					"deleted",
					filepath.Join(t.TempDir(), "deleted"),
				)
				kept := registerWorkspaceForGlobalTests(t, globalDB, "kept", filepath.Join(t.TempDir(), "kept"))
				for id, workspaceID := range map[string]string{"sess-deleted": deleted, "sess-kept": kept} {
					info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, globalDBSessionStateStopped, at)
					if err := globalDB.RegisterSession(ctx, &info); err != nil {
						t.Fatalf("RegisterSession(%q) error = %v", id, err)
					}
					for _, state := range []toolruntime.ProcessState{
						toolruntime.ProcessStateCompleted, toolruntime.ProcessStateInterrupting,
					} {
						if err := globalDB.UpsertProcessRecord(ctx, toolruntime.ProcessRecord{
							ID: id + "-" + string(state), Source: toolruntime.ProcessSourceTerminal,
							Owner: toolruntime.ProcessOwner{SessionID: id}, Command: "make", State: state,
							CreatedAt: at, UpdatedAt: at,
						}); err != nil {
							t.Fatalf("UpsertProcessRecord(%q, %q) error = %v", id, state, err)
						}
					}
				}

				if err := remove(t, globalDB, deleted); err != nil {
					t.Fatalf("%s error = %v", name, err)
				}

				// An unfinished process still needs its record for recovery.
				want := []string{"sess-deleted-interrupting", "sess-kept-completed", "sess-kept-interrupting"}
				if got := toolProcessIDs(t, globalDB); !slices.Equal(got, want) {
					t.Fatalf("process records after the %s = %v, want %v", name, got, want)
				}
			})
		}
	})
}

func toolProcessIDs(t *testing.T, globalDB *GlobalDB) []string {
	t.Helper()
	records, err := globalDB.ListProcessRecords(testutil.Context(t), toolruntime.ProcessQuery{})
	if err != nil {
		t.Fatalf("ListProcessRecords() error = %v", err)
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	slices.Sort(ids)
	return ids
}

// Invariant: a monitor definition and lifecycle survive a reopen, a stale write never
// overwrites a newer one, and retention prunes only finished monitors.
// Owning layer/canonical suite: globaldb daemon-owned wait persistence.
func TestGlobalDBSessionMonitors(t *testing.T) {
	t.Run("Should preserve redacted command context and retain a refusal until the next turn", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws, id := registerHeartbeatWorkspaceAndSession(t, db, "terminal-restart", "sess-terminal")
		at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		rec := monitor.Record{
			Version:      1,
			WorkspaceID:  ws,
			ProfileID:    store.DefaultProfileID,
			AwaitingTurn: true,
			Terminal:     &monitor.TerminalContext{Command: "make test", CWD: "/project"},
			Monitor: monitor.Monitor{
				ID:         "mon-terminal",
				SessionID:  id,
				Kind:       monitor.KindTerminal,
				Status:     monitor.StatusInterrupted,
				Reason:     "owner_disabled",
				CreatedAt:  at,
				DeadlineAt: at.Add(time.Minute),
				FiredAt:    at,
			},
		}
		for _, state := range []struct{ keep, ended bool }{{true, false}, {true, true}, {false, false}} {
			keep := state.keep
			rec.AwaitingTurn, rec.TurnEnded = keep, state.ended
			if err := db.SaveMonitor(t.Context(), rec); err != nil {
				t.Fatal(err)
			}
			if err := db.PruneFinishedMonitors(t.Context(), at.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			rows, err := db.LoadMonitors(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			index := slices.IndexFunc(rows, func(row monitor.Record) bool { return row.Monitor.ID == rec.Monitor.ID })
			if (index >= 0) != keep {
				t.Fatalf("records=%v, want retained=%t", rows, keep)
			}
			if keep && (!rows[index].AwaitingTurn || rows[index].TurnEnded != rec.TurnEnded ||
				!reflect.DeepEqual(rows[index].Terminal, rec.Terminal)) {
				t.Fatal(rows[index])
			}
			rec.Version++
		}
	})
	t.Run("Should persist the browser target and HTTP status threshold [IT-016]", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspaceID, owner := registerHeartbeatWorkspaceAndSession(t, db, "browser-watch", "sess-browser")
		record := monitor.Record{
			WorkspaceID: workspaceID,
			ProfileID:   store.DefaultProfileID,
			Version:     1,
			Timeout:     time.Hour,
			Monitor: monitor.Monitor{ID: "mon-browser", SessionID: owner, Kind: monitor.KindBrowser,
				BrowserTabID: "brw_a", Until: monitor.UntilHTTPError, StatusMin: 500, Description: "checkout",
				Status: monitor.StatusActive, CreatedAt: time.Now(), DeadlineAt: time.Now().Add(time.Hour)},
		}
		if err := db.SaveMonitor(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		records, err := db.LoadMonitors(t.Context())
		if err != nil || !slices.ContainsFunc(records, func(r monitor.Record) bool {
			return r.Monitor.ID == record.Monitor.ID && r.Monitor.BrowserTabID == "brw_a" &&
				r.Monitor.StatusMin == 500 &&
				r.Timeout == time.Hour
		}) {
			t.Fatalf("restored records = %+v, error = %v", records, err)
		}
	})

	// Invariant (UT-029): a lost main-session wake and its one report commit together; stale writes do not report.
	// Owning layer: durable monitor persistence; canonical suite: TestGlobalDBSessionMonitors.
	for _, status := range []monitor.Status{monitor.StatusInterrupted, monitor.StatusUndelivered, monitor.StatusCanceled} {
		t.Run("Should report a lost main wake once for "+string(status), func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			workspaceID, main := registerHeartbeatWorkspaceAndSession(t, db, "lost-monitor", "sess-lost-monitor")
			instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
				ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspaceID,
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, main, 10)
			if err != nil {
				t.Fatal(err)
			}
			record := monitor.Record{Monitor: monitor.Monitor{
				ID:          "mon-lost",
				Description: "PR completion",
				SessionID:   main,
				Kind:        monitor.KindPullRequest,
				Status:      monitor.StatusActive,
				CreatedAt:   time.Now(),
				DeadlineAt:  time.Now().Add(time.Hour),
				FireCount:   1,
			}, ProfileID: instance.ProfileID, WorkspaceID: workspaceID, Version: 2}
			if err := db.SaveMonitor(t.Context(), record); err != nil {
				t.Fatal(err)
			}
			record.Monitor.Status, record.Version = status, 1
			if err := db.SaveMonitor(t.Context(), record); err != nil {
				t.Fatal(err)
			}
			query := agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10}
			reports, err := db.InstanceReports().ListReports(t.Context(), query)
			if err != nil || len(reports) != 0 {
				t.Fatalf("stale loss reported: %+v, %v", reports, err)
			}
			record.Version = 3
			for range 2 {
				if err := db.SaveMonitor(t.Context(), record); err != nil {
					t.Fatal(err)
				}
			}
			record.Version++
			if err := db.SaveMonitor(t.Context(), record); err != nil {
				t.Fatal(err)
			}
			reports, err = db.InstanceReports().ListReports(t.Context(), query)
			if err != nil || len(reports) != 1 || reports[0].SourceKey != "monitor:mon-lost:1" ||
				reports[0].Kind != "failure" {
				t.Fatalf("lost wake reports: %+v, %v", reports, err)
			}
			if !strings.Contains(string(reports[0].Payload), `"reason":"wake_lost"`) ||
				!strings.Contains(string(reports[0].Payload), `"detail":"PR completion"`) {
				t.Fatalf("lost wake payload: %s", reports[0].Payload)
			}
			if err := reports[0].Validate(); err != nil {
				t.Fatal(err)
			}
			record.Version++
			record.Monitor.FireCount = 2
			if err := db.SaveMonitor(t.Context(), record); err != nil {
				t.Fatal(err)
			}
			reports, err = db.InstanceReports().ListReports(t.Context(), query)
			if err != nil || len(reports) != 2 {
				t.Fatalf("distinct wake reports: %+v, %v", reports, err)
			}
			for _, scenario := range []struct {
				name    string
				status  monitor.Status
				reason  string
				profile string
			}{
				{"delivered", monitor.StatusFired, "exit", instance.ProfileID},
				{"shutdown", monitor.StatusCanceled, "shutdown", instance.ProfileID},
				{"owner-cancel", monitor.StatusCanceled, monitor.ReasonCancelRequested, instance.ProfileID},
				{"other-profile", status, "", "other"},
			} {
				record.Monitor.ID = "mon-" + scenario.name
				record.Monitor.Status, record.Monitor.Reason, record.ProfileID = scenario.status, scenario.reason, scenario.profile
				if err := db.SaveMonitor(t.Context(), record); err != nil {
					t.Fatal(err)
				}
			}
			reports, err = db.InstanceReports().ListReports(t.Context(), query)
			if err != nil || len(reports) != 2 {
				t.Fatalf("unrelated terminal states reported: %+v, %v", reports, err)
			}
			// Stopping the owner is not its choice to drop the wait: the restarted main learns of the loss.
			record.Monitor.ID = "mon-session-stopped"
			record.Monitor.Status, record.Monitor.Reason, record.ProfileID =
				monitor.StatusCanceled, monitor.ReasonSessionStopped, instance.ProfileID
			if err := db.SaveMonitor(t.Context(), record); err != nil {
				t.Fatal(err)
			}
			reports, err = db.InstanceReports().ListReports(t.Context(), query)
			if err != nil || len(reports) != 3 {
				t.Fatalf("session-stopped wake reports: %+v, %v", reports, err)
			}
		})
	}
	t.Parallel()
	suite := t
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	copyCurrentSchemaGlobalDBSeed(t, path)
	db := openGlobalDBForTest(t, path)
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	code := 2
	active := monitor.Record{
		Monitor: monitor.Monitor{
			ID: "mon-aaaaaaaaaaaa", SessionID: "sess-1", Kind: monitor.KindTerminal, Description: "wait for CI",
			TerminalID: "term-1", Run: 1, Until: monitor.UntilMatch, Pattern: "done", Status: monitor.StatusActive,
			CreatedAt: at, DeadlineAt: at.Add(time.Hour),
		},
		WorkspaceID: "ws-1", ProfileID: "prof-1", Timeout: time.Hour, OwnerBinding: `{"turn_id":""}`, Version: 1,
		OwnerCheckFailedAt: new(at.Add(time.Minute)),
	}
	t.Run("Should bind a legacy terminal monitor without a run to the first run", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		legacy := active
		legacy.Monitor.Run = 0
		if err := db.SaveMonitor(t.Context(), legacy); err != nil {
			t.Fatal(err)
		}
		records, err := db.LoadMonitors(t.Context())
		if err != nil || len(records) != 1 || !reflect.DeepEqual(records[0], active) {
			t.Fatalf("legacy monitor = %+v, %v", records, err)
		}
	})
	t.Run("Should keep the remote terminal scope separate from the monitor owner", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		watch := active
		watch.Monitor.ComputerID = "studio"
		watch.Monitor.Run = 7
		watch.Monitor.TargetScopes = []monitor.TargetScope{{WorkspaceID: "remote-project", ProfileID: "other-profile"}}
		if err := db.SaveMonitor(t.Context(), watch); err != nil {
			t.Fatal(err)
		}
		records, err := db.LoadMonitors(t.Context())
		if err != nil || len(records) != 1 || !reflect.DeepEqual(records[0], watch) {
			t.Fatalf("recovered monitor = %+v, %v", records, err)
		}
	})
	t.Run("Should require a next-idle reader only until settlement", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		watch := monitor.Record{
			Monitor: monitor.Monitor{
				ID: "mon-dddddddddddd", SessionID: "sess-1", Kind: monitor.KindSession, Description: "wait for work",
				Until: monitor.UntilAll, Status: monitor.StatusActive, CreatedAt: at, DeadlineAt: at.Add(time.Hour),
				TargetSessionIDs: []string{"sess-a"}, States: []string{monitor.TargetStateNextIdle},
				TargetScopes: []monitor.TargetScope{
					{SessionID: "sess-a", WorkspaceID: "ws-1", ProfileID: "prof-1", SettledRevision: 7},
				},
			},
			WorkspaceID: "ws-1", ProfileID: "prof-1", Timeout: time.Hour, Version: 1,
		}
		for _, status := range []monitor.Status{monitor.StatusActive, monitor.StatusCanceled} {
			watch.Monitor.Status = status
			if err := db.SaveMonitor(ctx, watch); err != nil {
				t.Fatal(err)
			}
			records, err := db.LoadMonitors(ctx)
			if err != nil || len(records) != 1 || !reflect.DeepEqual(records[0].Monitor, watch.Monitor) {
				t.Fatalf("monitor after %s = %+v, %v", status, records, err)
			}
			var data string
			if err := db.DB().QueryRowContext(ctx,
				"SELECT target_scopes FROM session_monitors WHERE id = ?", watch.Monitor.ID).Scan(&data); err != nil {
				t.Fatal(err)
			}
			var legacy []monitor.TargetScope
			err = json.Unmarshal([]byte(data), &legacy)
			if (err == nil) != (status == monitor.StatusCanceled) {
				t.Fatalf("legacy reader after %s = %v", status, err)
			}
			watch.Version++
		}
		// A second registration can commit after the operator confirms the first cancellation.
		incompatible := func(want int) {
			t.Helper()
			var count int
			const query = "SELECT count(*) FROM session_monitors WHERE json_type(target_scopes) = 'object'"
			if err := db.DB().QueryRowContext(ctx, query).Scan(&count); err != nil || count != want {
				t.Fatalf("incompatible registrations = %d, %v, want %d", count, err, want)
			}
		}
		incompatible(0)
		watch.Monitor.ID, watch.Monitor.SessionID = "mon-eeeeeeeeeeee", "sess-2"
		watch.Monitor.Status = monitor.StatusActive
		if err := db.SaveMonitor(ctx, watch); err != nil {
			t.Fatal(err)
		}
		incompatible(1)
		watch.Version++
		watch.Monitor.Status = monitor.StatusCanceled
		if err := db.SaveMonitor(ctx, watch); err != nil {
			t.Fatal(err)
		}
		incompatible(0)
	})
	t.Run("Should store session targets and record their fired states", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		watch := monitor.Record{
			Monitor: monitor.Monitor{
				ID: "mon-cccccccccccc", SessionID: "sess-2", Kind: monitor.KindSession, Description: "wait for workers",
				Until: monitor.UntilAll, Status: monitor.StatusActive, CreatedAt: at, DeadlineAt: at.Add(time.Hour),
				TargetSessionIDs: []string{"sess-a", "sess-b"}, States: []string{monitor.TargetStateIdle},
				TargetScopes: []monitor.TargetScope{
					{SessionID: "sess-a", WorkspaceID: "ws-foreign", ProfileID: "prof-1"},
					{SessionID: "sess-b", WorkspaceID: "ws-1", ProfileID: "prof-other"},
				},
			},
			WorkspaceID: "ws-1", ProfileID: "prof-1", Timeout: time.Hour, Version: 1,
		}
		if err := db.SaveMonitor(ctx, watch); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db = openGlobalDBForTest(suite, path)
		activeRows, err := db.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		activeIndex := slices.IndexFunc(
			activeRows,
			func(record monitor.Record) bool { return record.Monitor.ID == watch.Monitor.ID },
		)
		if activeIndex < 0 || !reflect.DeepEqual(activeRows[activeIndex].Monitor, watch.Monitor) {
			t.Fatalf("active monitor scopes did not round-trip: %+v", activeRows)
		}
		watch.Monitor.Status = monitor.StatusDelivering
		watch.Monitor.FiredAt = at.Add(time.Minute)
		watch.Monitor.Reason = monitor.ReasonConditionMet
		watch.Monitor.Targets = []monitor.TargetStatus{
			{SessionID: "sess-a", Name: "Worker A", State: monitor.TargetStateIdle, Matched: true},
			{SessionID: "sess-b", State: monitor.TargetStateGone, Matched: true},
		}
		watch.Version = 2
		if err := db.SaveMonitor(ctx, watch); err != nil {
			t.Fatal(err)
		}
		got, err := db.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		index := slices.IndexFunc(
			got,
			func(record monitor.Record) bool { return record.Monitor.ID == watch.Monitor.ID },
		)
		if index < 0 || !reflect.DeepEqual(got[index].Monitor, watch.Monitor) {
			t.Fatalf("LoadMonitors() = %+v; want %+v", got, watch.Monitor)
		}
		if _, err := db.DB().
			ExecContext(ctx, `DELETE FROM session_monitors WHERE id = ?`, watch.Monitor.ID); err != nil {
			t.Fatal(err)
		}
	})
	// Invariant: upgrades retain the immutable local ownership of every pre-policy session watch.
	// Owner: global SQLite migration; canonical suite: TestGlobalDBSessionMonitors.
	t.Run("Should round-trip the definition, owner binding, and version across a reopen", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		if err := db.SaveMonitor(ctx, active); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		// The reopened handle belongs to the suite, not this subtest, so later subtests keep using it.
		db = openGlobalDBForTest(suite, path)
		got, err := db.LoadMonitors(ctx)
		if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Monitor, active.Monitor) ||
			got[0].Timeout != time.Hour || got[0].OwnerBinding != active.OwnerBinding ||
			got[0].OwnerCheckFailedAt == nil || !got[0].OwnerCheckFailedAt.Equal(*active.OwnerCheckFailedAt) ||
			got[0].WorkspaceID != "ws-1" || got[0].ProfileID != "prof-1" ||
			got[0].Version != active.Version {
			t.Fatalf("LoadMonitors() = %+v, %v; want %+v", got, err, active)
		}
	})
	t.Run("Should round-trip a pull_request watch and update its cursor and fires", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		watch := monitor.Record{
			Monitor: monitor.Monitor{
				ID: "mon-bbbbbbbbbbbb", SessionID: "sess-1", Kind: monitor.KindPullRequest, Description: "watch my PR",
				Branch: "feat/x", Status: monitor.StatusActive, CreatedAt: at, DeadlineAt: at.Add(6 * time.Hour),
			},
			WorkspaceID: "ws-1", ProfileID: "prof-1", Timeout: 6 * time.Hour, Version: 1,
			PullRequest: &monitor.PullRequestRecord{RepoKey: "forge.test/acme/repo", Cursor: `{"cursor":{"head":"a"}}`},
		}
		if err := db.SaveMonitor(ctx, watch); err != nil {
			t.Fatal(err)
		}
		fired := watch
		fired.Monitor.Status, fired.Monitor.FireCount = monitor.StatusDelivering, 3
		fired.Monitor.LastFiredAt = new(at.Add(time.Minute))
		fired.PullRequest = new(*watch.PullRequest)
		fired.PullRequest.Cursor, fired.Version = `{"cursor":{"head":"b"}}`, 2
		if err := db.SaveMonitor(ctx, fired); err != nil {
			t.Fatal(err)
		}
		records, err := db.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		index := slices.IndexFunc(records, func(r monitor.Record) bool { return r.Monitor.ID == watch.Monitor.ID })
		if index < 0 || !reflect.DeepEqual(records[index].Monitor, fired.Monitor) ||
			!reflect.DeepEqual(records[index].PullRequest, fired.PullRequest) {
			t.Fatalf("LoadMonitors() = %+v, want %+v", records, fired)
		}
		canceled := fired
		canceled.Monitor.Status, canceled.Monitor.FiredAt, canceled.Version = monitor.StatusCanceled, at, 3
		if err := db.SaveMonitor(ctx, canceled); err != nil {
			t.Fatal(err)
		}
		if err := db.PruneFinishedMonitors(ctx, at.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		pruned, err := db.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(pruned, func(r monitor.Record) bool { return r.Monitor.ID == watch.Monitor.ID }) {
			t.Fatalf("PruneFinishedMonitors() kept %s", watch.Monitor.ID)
		}
	})
	t.Run("Should apply newer versions and ignore stale and equal-version writes", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		fired := active
		fired.Monitor.Status, fired.Monitor.Reason, fired.Monitor.ExitCode = monitor.StatusFired, monitor.ReasonExit, &code
		fired.Monitor.FiredAt, fired.Version = at.Add(time.Minute), 3
		// A newer write that clears the owner-check anchor must clear it in the store.
		fired.OwnerCheckFailedAt = nil
		if err := db.SaveMonitor(ctx, fired); err != nil {
			t.Fatal(err)
		}
		stale := active
		stale.Monitor.Status, stale.Version = monitor.StatusDelivering, 2
		if err := db.SaveMonitor(ctx, stale); err != nil {
			t.Fatal(err)
		}
		equal := fired
		equal.Monitor.Status, equal.Monitor.Reason = monitor.StatusUndelivered, "other"
		if err := db.SaveMonitor(ctx, equal); err != nil {
			t.Fatal(err)
		}
		got, err := db.LoadMonitors(ctx)
		if err != nil || len(got) != 1 || got[0].Version != 3 || got[0].Monitor.Status != monitor.StatusFired ||
			got[0].Monitor.Reason != monitor.ReasonExit ||
			got[0].Monitor.ExitCode == nil || *got[0].Monitor.ExitCode != code ||
			!got[0].Monitor.FiredAt.Equal(fired.Monitor.FiredAt) || got[0].OwnerCheckFailedAt != nil {
			t.Fatalf("LoadMonitors() = %+v, %v; want the version-3 fired row with the anchor cleared", got, err)
		}
	})
	t.Run("Should prune finished monitors before the cutoff and keep boundary and occupying ones", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		cutoff := at.Add(time.Hour)
		save := func(id string, status monitor.Status, firedAt time.Time) {
			record := active
			record.Monitor.ID, record.Monitor.Status, record.Monitor.FiredAt = id, status, firedAt
			record.Version = 1
			if err := db.SaveMonitor(ctx, record); err != nil {
				t.Fatal(err)
			}
		}
		save("mon-bbbbbbbbbbbb", monitor.StatusActive, time.Time{})
		save("mon-cccccccccccc", monitor.StatusDelivering, time.Time{})
		save("mon-dddddddddddd", monitor.StatusFired, cutoff)
		save("mon-eeeeeeeeeeee", monitor.StatusCanceled, cutoff.Add(-time.Second))
		if err := db.PruneFinishedMonitors(ctx, cutoff); err != nil {
			t.Fatal(err)
		}
		got, err := db.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, record := range got {
			ids = append(ids, record.Monitor.ID)
		}
		want := []string{"mon-bbbbbbbbbbbb", "mon-cccccccccccc", "mon-dddddddddddd"}
		if !slices.Equal(ids, want) {
			t.Fatalf("remaining monitors = %v, want %v: finished rows before the cutoff go, the boundary row and "+
				"occupying rows stay", ids, want)
		}
	})
}
