//go:build integration

package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/testutil"
)

// Invariant: the rebuild that admits pull_request monitors keeps every existing monitor row.
func TestGlobalDBSessionMonitorKindMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should keep existing monitors and admit the new kind", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00175_schema.sql"))
		if err != nil {
			t.Fatalf("open prefix before 00175 error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO session_monitors (
			id, session_id, workspace_id, profile_id, kind, description, terminal_id, until, timeout_ms, status,
			created_at, deadline_at, exit_code, owner_binding, version
		) VALUES ('mon-aaaaaaaaaaaa', 'sess-1', 'ws-1', 'prof-1', 'terminal', 'wait for CI', 'term-1', 'exit', 60000,
			'active', '2026-11-01T09:00:00Z', '2026-11-01T10:00:00Z', 3, 'binding', 4)`); err != nil {
			t.Fatalf("seed monitor before 00175 error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close prefix before 00175 error = %v", err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade through 00175 error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close upgraded database error = %v", closeErr)
			}
		})
		records, err := upgraded.LoadMonitors(ctx)
		if err != nil || len(records) != 1 {
			t.Fatalf("LoadMonitors() = %+v, %v", records, err)
		}
		mon := records[0].Monitor
		if mon.Kind != monitor.KindTerminal || mon.TerminalID != "term-1" || mon.ExitCode == nil || *mon.ExitCode != 3 {
			t.Fatalf("migrated monitor = %+v", records[0])
		}
		if records[0].Terminal != (monitor.TerminalContext{}) || records[0].AwaitingTurn {
			t.Fatalf("unexpected monitor recovery data: %+v", records[0])
		}
		if records[0].OwnerBinding != "binding" || records[0].Version != 4 || mon.FireCount != 0 || mon.Branch != "" {
			t.Fatalf("migrated monitor = %+v", records[0])
		}
		deadline := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
		if mon.Until != "exit" || records[0].Timeout != time.Minute || mon.Status != monitor.StatusActive ||
			!mon.DeadlineAt.Equal(deadline) {
			t.Fatalf("migrated wait = %+v", records[0])
		}
		if err := upgraded.SaveMonitor(ctx, monitor.Record{
			Monitor: monitor.Monitor{
				ID: "mon-bbbbbbbbbbbb", SessionID: "sess-1", Kind: monitor.KindPullRequest, Description: "watch my PR",
				Branch: "feat/x", Status: monitor.StatusActive, CreatedAt: time.Now(), DeadlineAt: time.Now(),
			},
			WorkspaceID: "ws-1", ProfileID: "prof-1", Version: 1,
		}); err != nil {
			t.Fatalf("save pull_request monitor error = %v", err)
		}
	})
}

func TestGlobalDBSessionMonitorsBackfillTargetScopesMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should backfill immutable session target scopes without losing retained outcomes", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		upgradePath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(
			t,
			upgradePath,
			globalMigrationPrefixBefore(t, "00205_schema.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		const seed = `INSERT INTO session_monitors
   (id,session_id,workspace_id,profile_id,kind,description,until,status,created_at,deadline_at,
    target_session_ids,states,targets,version)
   VALUES ('mon-legacy','sess-owner','ws-own','prof-own','session','wait','all','delivering',
    '2026-11-01T09:00:00Z','2026-11-01T10:00:00Z','["sess-a","sess-deleted"]','["idle"]',
    '[{"session_id":"sess-deleted","state":"gone","matched":true}]',7)`
		_, seedErr := prefix.ExecContext(ctx, seed)
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(upgradePath))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(
			seedErr,
			bindTelemetryDestination(ctx, prefix, target.DB()),
			target.Close(ctx),
			prefix.Close(),
		); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, upgradePath)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		rows, err := upgraded.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := []monitor.TargetScope{
			{SessionID: "sess-a", WorkspaceID: "ws-own", ProfileID: "prof-own"},
			{SessionID: "sess-deleted", WorkspaceID: "ws-own", ProfileID: "prof-own"},
		}
		if len(rows) != 1 || !slices.Equal(rows[0].Monitor.TargetScopes, want) || rows[0].Version != 7 ||
			len(rows[0].Monitor.Targets) != 1 || rows[0].Monitor.Targets[0].State != monitor.TargetStateGone ||
			!rows[0].Monitor.Targets[0].Matched {
			t.Fatalf("migrated monitor = %+v", rows)
		}
	})
}

func TestGlobalDBSessionMonitorsSessionKindMigration(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)

	t.Run("Should preserve terminal and timer monitors across the session kind migration", func(t *testing.T) {
		ctx := globalMigrationTestContext(t)
		upgradePath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(
			t,
			upgradePath,
			globalMigrationPrefixBefore(t, "00174_schema.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		const seed = `INSERT INTO session_monitors
   (id,session_id,workspace_id,profile_id,kind,description,terminal_id,until,timeout_ms,status,created_at,deadline_at,owner_binding,version)
   VALUES (?,'sess-1','ws-1','prof-1',?,'wait',?,?,3600000,'active','2026-11-01T09:00:00Z','2026-11-01T10:00:00Z','binding',3)`
		_, terminalErr := prefix.ExecContext(ctx, seed, "mon-terminal", "terminal", "term-1", "exit")
		_, timerErr := prefix.ExecContext(ctx, seed, "mon-timer", "timer", "", "")
		if err := errors.Join(terminalErr, timerErr, prefix.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, upgradePath)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		got, err := upgraded.LoadMonitors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Monitor.ID != "mon-terminal" || got[0].Monitor.TerminalID != "term-1" ||
			got[0].Monitor.Until != "exit" || got[0].OwnerBinding != "binding" || got[0].Version != 3 ||
			got[1].Monitor.ID != "mon-timer" || got[1].Monitor.Kind != monitor.KindTimer ||
			got[0].Monitor.TargetSessionIDs != nil {
			t.Fatalf("migrated monitors = %+v", got)
		}
		if err := upgraded.SaveMonitor(ctx, monitor.Record{
			Monitor: monitor.Monitor{
				ID: "mon-session", SessionID: "sess-1", Kind: monitor.KindSession, Description: "wait",
				Status: monitor.StatusActive, CreatedAt: at, DeadlineAt: at, TargetSessionIDs: []string{"sess-a"},
			},
			WorkspaceID: "ws-1", ProfileID: "prof-1", Version: 1,
		}); err != nil {
			t.Fatalf("SaveMonitor(session) error = %v, want the widened kind accepted", err)
		}
	})
}

func TestGlobalDBSessionProcessObservationsKernelIdentityMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve observations while adding kernel identity", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00158_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		_, err = prior.ExecContext(ctx, `INSERT INTO session_process_observations
   (pid,started_at,session_id,workspace_id,profile_id,session_name,pgid,first_seen,group_observed_at,attribution)
   VALUES (1234,'2026-10-29T10:00:00Z','retained','ws','profile','Kept',1234,'2026-10-29T10:00:01Z','2026-10-29T10:00:00Z','lineage')`)
		if err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			rows, err := upgraded.LoadProcessObservations(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].PID != 1234 || rows[0].Owner.Name != "Kept" || rows[0].KernelToken != "" ||
				rows[0].Attribution != "lineage" {
				t.Fatalf("preserved rows=%+v", rows)
			}
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}
