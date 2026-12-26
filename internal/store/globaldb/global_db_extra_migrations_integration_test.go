//go:build integration

package globaldb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

// Invariant UT-115: observation cursors preserve old rowids and never reuse a
// sequence after retention, VACUUM or reopen. Owner: global observation store.
func TestGlobalDBEventSummarySequenceMigration(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00107_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prefix.ExecContext(ctx, `INSERT INTO event_summaries(rowid,id,profile_id,type,summary,timestamp)
 VALUES (7,'old-7',?,'settings.changed','retained seven','2026-07-01T12:00:00Z'),
 (101,'old-101',?,'settings.changed','retained last','2026-06-01T12:00:00Z')`, store.DefaultProfileID, store.DefaultProfileID); err != nil {
		t.Fatal(err)
	}
	if err := prefix.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	rows, err := db.ListEventSummaries(
		ctx,
		EventSummaryQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AfterSequence: 7, Limit: 1},
	)
	if err != nil || len(rows) != 1 || rows[0].Sequence != 101 || rows[0].Summary != "retained last" {
		t.Fatalf("resumed migration rows = %+v, %v", rows, err)
	}
	t.Run("Should return the migrated event summary head", func(t *testing.T) {
		if head, err := db.EventSummaryHeadSequence(ctx); err != nil || head != 101 {
			t.Fatalf("event summary head sequence = %d, %v, want 101", head, err)
		}
	})
	if _, err := db.telemetry.DB().ExecContext(ctx, `DELETE FROM event_summaries`); err != nil {
		t.Fatal(err)
	}
	t.Run("Should return zero after deleting all event summaries", func(t *testing.T) {
		if head, err := db.EventSummaryHeadSequence(ctx); err != nil || head != 0 {
			t.Fatalf("empty ledger head sequence = %d, %v, want 0", head, err)
		}
	})
	if _, err := db.telemetry.DB().ExecContext(ctx, `VACUUM`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	db, err = OpenGlobalDB(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.WriteEventSummaries(
		ctx,
		[]store.EventSummary{
			{
				ProfileID: store.DefaultProfileID,
				ID:        "new",
				Type:      "settings.changed",
				Summary:   "new",
				Timestamp: time.Now(),
			},
		},
	); err != nil {
		t.Fatal(err)
	}
	rows, err = db.ListEventSummaries(
		ctx,
		EventSummaryQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AfterSequence: 101, Limit: 1},
	)
	if err != nil || len(rows) != 1 || rows[0].Sequence <= 101 {
		t.Fatalf("cursor reused after sweep/reopen: %+v, %v", rows, err)
	}
}

// Invariant: relocation preserves every persisted value and the cursor high-water
// mark across a failed acknowledgement. Owner: global migration/open suite.
func TestGlobalDBTelemetryRelocation(t *testing.T) {
	seedPreviousTelemetry := func(t *testing.T, path string) {
		t.Helper()
		ctx := t.Context()
		db, err := store.OpenSQLiteDatabase(ctx, path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
			t.Fatal(err)
		}
		stepper, err := store.NewMigrationStepper(ctx, db, telemetrydb.MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stepper.UpTo(ctx, 5); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("Should report a telemetry index upgrade once and stay quiet at head", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "telemetry.db")
		seedPreviousTelemetry(t, path)
		var stages []MigrationProgress
		for range 2 {
			ledger, err := openTelemetryWithProgress(
				ctx,
				path,
				func(p MigrationProgress) { stages = append(stages, p) },
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := ledger.Close(context.WithoutCancel(ctx)); err != nil {
				t.Fatal(err)
			}
		}
		if len(stages) != 2 || stages[0] != (MigrationProgress{Stage: MigrationStageDatabaseUpgrade}) ||
			stages[1] != (MigrationProgress{Stage: MigrationStageDatabaseUpgrade, Done: true}) {
			t.Fatalf("telemetry upgrade progress = %+v", stages)
		}
	})
	t.Parallel()
	// Fresh bootstrap and cross-file recovery share this migration/open owner.
	for _, stage := range []string{"before sibling creation", "after sibling binding", "with a foreign sibling"} {
		t.Run("Should resume fresh telemetry initialization "+stage, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			source, err := store.OpenSQLiteDatabase(ctx, path, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := source.Close(); err != nil {
					t.Error(err)
				}
			})
			bootstrapped, err := bootstrapGlobalTelemetry(ctx, source)
			if err != nil || !bootstrapped {
				t.Fatalf("fresh bootstrap = %v, %v", bootstrapped, err)
			}
			if pending, err := pendingTelemetryInitialization(ctx, source); err != nil || !pending {
				t.Fatalf("pending fresh initialization = %v, %v", pending, err)
			}
			if stage != "before sibling creation" {
				target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := target.Close(context.WithoutCancel(ctx)); err != nil {
						t.Error(err)
					}
				})
				if stage == "after sibling binding" {
					err = bindTelemetryDestination(ctx, source, target.DB())
				} else {
					_, err = target.DB().
						ExecContext(ctx, "INSERT INTO telemetry_identity(singleton, identity) VALUES (1, 'foreign-family')")
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := target.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := source.Close(); err != nil {
				t.Fatal(err)
			}
			opened, err := OpenGlobalDB(ctx, path)
			if stage == "with a foreign sibling" {
				if opened != nil {
					if closeErr := opened.Close(ctx); closeErr != nil {
						t.Error(closeErr)
					}
				}
				if err == nil || !strings.Contains(err.Error(), "does not match the core") {
					t.Fatalf("foreign fresh destination = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := opened.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			if pending, err := pendingTelemetryInitialization(ctx, opened.DB()); err != nil || pending {
				t.Fatalf("completed fresh initialization = %v, %v", pending, err)
			}
			if err := verifyTelemetryIdentity(ctx, opened.DB(), opened.telemetry.DB()); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("Should resume committed copies without loss or duplicate cursors", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00191_telemetry_export_complete.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		_, err = source.ExecContext(ctx, `INSERT INTO event_summary_export
		(seq,id,profile_id,session_id,workspace_id,worktree_id,type,agent_name,content_json,task_id,run_id,
		workflow_id,claim_token_hash,lease_until,coordinator_session_id,scheduler_reason,hook_event,hook_name,
		actor_kind,actor_id,release_reason,parent_session_id,root_session_id,spawn_depth,provider,outcome,summary,timestamp)
		VALUES(7,'relocated',?,'session','workspace','worktree','settings.changed','coder','{"value":42}',
		'task','run','workflow','hash','2026-11-03T20:00:00Z','coordinator','scheduled','before','hook',
		'agent','actor','released','parent','root',2,'codex','success','preserved','2026-11-03T19:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(
			ctx,
			`UPDATE sqlite_sequence SET seq = 900 WHERE name = 'event_summary_export'`,
		); err != nil {
			t.Fatal(err)
		}
		columns, expected, err := readTelemetryExportBatch(ctx, source, telemetryExportBatchBytes)
		if err != nil {
			t.Fatal(err)
		}
		// Production binds the destination before committing the source freeze.
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := bindTelemetryDestination(ctx, source, target.DB()); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(ctx, `CREATE TRIGGER fail_export_ack BEFORE DELETE ON event_summary_export
		BEGIN SELECT RAISE(ABORT, 'injected export acknowledgement failure'); END`); err != nil {
			t.Fatal(err)
		}
		if err := applyTelemetryRelocation(
			ctx,
			source,
			path,
			telemetryExportVersion,
			nil,
		); err == nil ||
			!strings.Contains(err.Error(), "injected export acknowledgement failure") {
			t.Fatalf("interrupted export = %v, want retained source after committed target", err)
		}
		var remaining int
		if err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summary_export").
			Scan(&remaining); err != nil ||
			remaining != 1 {
			t.Fatalf("source after interrupted acknowledgement = %d, %v", remaining, err)
		}
		if _, err := source.ExecContext(ctx, "DROP TRIGGER fail_export_ack"); err != nil {
			t.Fatal(err)
		}
		if err := source.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		actual := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range actual {
			dest[i] = &actual[i]
		}
		if err := upgraded.telemetry.DB().
			QueryRowContext(ctx, "SELECT * FROM event_summaries WHERE id = 'relocated'").
			Scan(dest...); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actual, expected[0]) {
			t.Fatalf("relocated payload changed: got %#v, want %#v", actual, expected[0])
		}
		if err := upgraded.WriteEventSummary(
			ctx,
			store.EventSummary{ID: "after-relocation", ProfileID: store.DefaultProfileID, Type: "settings.changed"},
		); err != nil {
			t.Fatal(err)
		}
		rows, err := upgraded.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, AfterSequence: 900},
		)
		if err != nil || len(rows) != 1 || rows[0].ID != "after-relocation" || rows[0].Sequence != 901 {
			t.Fatalf("resumed cursor = %#v, %v", rows, err)
		}
	})
	t.Run("Should report completion only after the relocation schema steps", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00189_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.ExecContext(ctx, `INSERT INTO event_summaries(seq,id,profile_id,type,timestamp)
			VALUES (1,'a',?,'settings.changed','2026-11-03T19:00:00Z'),
			(2,'b',?,'settings.changed','2026-11-03T19:00:00Z')`, store.DefaultProfileID, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		seedPreviousTelemetry(t, telemetrydb.Path(path))
		var reported []MigrationProgress
		var versionAtDone int64
		if err := applyTelemetryRelocation(ctx, source, path, 185, func(progress MigrationProgress) {
			reported = append(reported, progress)
			if progress.Done {
				status, err := store.Status(ctx, source, MigrationStream())
				if err != nil {
					t.Error(err)
					return
				}
				versionAtDone = status.Version
			}
		}); err != nil {
			t.Fatal(err)
		}
		if versionAtDone != telemetryMovedVersion {
			t.Fatalf(
				"schema version when Done was reported = %d, want exactly %d",
				versionAtDone,
				telemetryMovedVersion,
			)
		}
		wantProgress := []MigrationProgress{
			{Stage: MigrationStageTelemetryRelocation},
			{Stage: MigrationStageTelemetryRelocation, Completed: 0, Total: 2},
			{Stage: MigrationStageTelemetryRelocation, Completed: 2, Total: 2},
			{Stage: MigrationStageTelemetryRelocation, Completed: 2, Total: 2},
			{Stage: MigrationStageTelemetryRelocation, Done: true},
		}
		if !reflect.DeepEqual(reported, wantProgress) {
			t.Fatalf("relocation progress = %#v, want %#v", reported, wantProgress)
		}
		status, err := store.Status(ctx, source, MigrationStream())
		if err != nil || status.Version < telemetryMovedVersion {
			t.Fatalf("schema after reported completion = %#v, %v", status, err)
		}
	})
	t.Run("Should bound each export batch by payload bytes while always advancing", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00191_telemetry_export_complete.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.ExecContext(ctx, `WITH RECURSIVE rows(n) AS (
			SELECT 1 UNION ALL SELECT n+1 FROM rows WHERE n<4
		) INSERT INTO event_summary_export(seq,id,profile_id,type,summary,timestamp)
		SELECT n,'large-'||n,?,'settings.changed',hex(randomblob(4096)),'2026-11-03T19:00:00Z' FROM rows`,
			store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		_, oversized, err := readTelemetryExportBatch(ctx, source, 1024)
		if err != nil || len(oversized) != 1 {
			t.Fatalf("oversized row batch = %d rows, %v; want exactly one", len(oversized), err)
		}
		_, bounded, err := readTelemetryExportBatch(ctx, source, 3*8192)
		if err != nil || len(bounded) != 3 {
			t.Fatalf("budgeted batch = %d rows, %v; want 3 rows of 8 KiB summaries", len(bounded), err)
		}
		for i, row := range bounded {
			if got, want := row[0], int64(i+1); got != want {
				t.Fatalf("budgeted batch row %d seq = %v, want %d", i, got, want)
			}
		}
	})
	t.Run("Should refuse a lost destination after acknowledging an export batch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00189_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.ExecContext(ctx, `WITH RECURSIVE rows(n) AS (
			SELECT 1 UNION ALL SELECT n+1 FROM rows WHERE n<?
		) INSERT INTO event_summaries(seq,id,profile_id,type,timestamp)
		SELECT n,'export-'||n,?,'settings.changed','2026-11-03T19:00:00Z' FROM rows`,
			telemetryExportBatch+1, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(
			ctx,
			fmt.Sprintf(`CREATE TRIGGER fail_export_tail BEFORE DELETE ON event_summaries
			WHEN OLD.seq>%d BEGIN SELECT RAISE(ABORT, 'export tail interrupted'); END`, telemetryExportBatch),
		); err != nil {
			t.Fatal(err)
		}
		var reported []MigrationProgress
		if err := applyTelemetryRelocation(ctx, source, path, 185, func(progress MigrationProgress) {
			reported = append(reported, progress)
		}); err == nil ||
			!strings.Contains(err.Error(), "export tail interrupted") {
			t.Fatalf("export interruption = %v", err)
		}
		// Progress counts only acknowledged batches, so an interrupted export never reports completion.
		wantProgress := []MigrationProgress{
			{Stage: MigrationStageTelemetryRelocation},
			{Stage: MigrationStageTelemetryRelocation, Completed: 0, Total: telemetryExportBatch + 1},
			{
				Stage:     MigrationStageTelemetryRelocation,
				Completed: telemetryExportBatch,
				Total:     telemetryExportBatch + 1,
			},
		}
		if !reflect.DeepEqual(reported, wantProgress) {
			t.Fatalf("interrupted progress = %#v, want %#v", reported, wantProgress)
		}
		var remaining int
		if err := source.QueryRowContext(ctx, "SELECT count(*) FROM event_summary_export").
			Scan(&remaining); err != nil ||
			remaining != 1 {
			t.Fatalf("unacknowledged rows = %d, %v; want 1", remaining, err)
		}
		if _, err := source.ExecContext(ctx, "DROP TRIGGER fail_export_tail"); err != nil {
			t.Fatal(err)
		}
		if err := source.Close(); err != nil {
			t.Fatal(err)
		}
		target := telemetrydb.Path(path)
		if err := os.Rename(target, target+".preserved"); err != nil {
			t.Fatal(err)
		}
		opened, err := openGlobalMigrationUpgrade(t, path)
		if err == nil {
			if closeErr := opened.Close(ctx); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal("interrupted export recreated a missing destination")
		}
		if !strings.Contains(err.Error(), "telemetry database is required") {
			t.Fatalf("missing destination diagnostic = %v", err)
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing destination was changed: %v", err)
		}
		if err := os.WriteFile(target, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		opened, err = openGlobalMigrationUpgrade(t, path)
		if err == nil {
			if closeErr := opened.Close(ctx); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal("interrupted export accepted an empty replacement")
		}
		if !strings.Contains(err.Error(), "telemetry database is uninitialized") {
			t.Fatalf("empty destination diagnostic = %v", err)
		}
		replacement, err := telemetrydb.Open(ctx, target)
		if err != nil {
			t.Fatal(err)
		}
		if err := replacement.Close(ctx); err != nil {
			t.Fatal(err)
		}
		opened, err = openGlobalMigrationUpgrade(t, path)
		if err == nil {
			if closeErr := opened.Close(ctx); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal("interrupted export accepted an initialized replacement")
		}
		if !strings.Contains(err.Error(), "telemetry identity is required") {
			t.Fatalf("initialized replacement diagnostic = %v", err)
		}
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(target+".preserved", target); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		var count, highWater int
		if err := upgraded.readDB.QueryRowContext(ctx, "SELECT count(*),max(seq) FROM event_summaries").
			Scan(&count, &highWater); err != nil || count != telemetryExportBatch+1 ||
			highWater != telemetryExportBatch+1 {
			t.Fatalf("restored export = %d rows through %d, %v", count, highWater, err)
		}
	})
	t.Run("Should preserve a retired cursor when every source row was deleted", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00189_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(
			ctx,
			`INSERT INTO event_summaries(seq,id,profile_id,type,timestamp) VALUES(420,'retired',?,'settings.changed','2026-11-03T19:00:00Z')`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(ctx, "DELETE FROM event_summaries"); err != nil {
			t.Fatal(err)
		}
		if err := source.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := upgraded.WriteEventSummary(
			ctx,
			store.EventSummary{ID: "new", ProfileID: store.DefaultProfileID, Type: "settings.changed"},
		); err != nil {
			t.Fatal(err)
		}
		rows, err := upgraded.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, AfterSequence: 420},
		)
		if err != nil || len(rows) != 1 || rows[0].Sequence != 421 {
			t.Fatalf("retired cursor = %#v, %v", rows, err)
		}
	})
	t.Run("Should refuse a missing relocated file without replacing retained telemetry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		path := db.Path()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		target := telemetrydb.Path(path)
		if err := os.Rename(target, target+".preserved"); err != nil {
			t.Fatal(err)
		}
		opened, err := OpenGlobalDB(ctx, path)
		if err == nil {
			if closeErr := opened.Close(ctx); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal("missing telemetry silently recreated")
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing file was changed: %v", err)
		}
	})
	t.Run("Should refuse a conflicting destination without deleting the source", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00191_telemetry_export_complete.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.ExecContext(
			ctx,
			`INSERT INTO event_summary_export(seq,id,profile_id,type,summary,timestamp) VALUES(1,'collision',?,'settings.changed','source','2026-11-03T19:00:00Z')`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatal(err)
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := bindTelemetryDestination(ctx, source, target.DB()); err != nil {
			t.Fatal(err)
		}
		if _, err := target.DB().
			ExecContext(ctx, `INSERT INTO event_summaries(seq,id,profile_id,type,summary,timestamp) VALUES(1,'collision',?,'settings.changed','other','2026-11-03T19:00:00Z')`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := applyTelemetryRelocation(ctx, source, path, telemetryExportVersion, nil); err == nil ||
			!strings.Contains(err.Error(), "collides with different stored values") {
			t.Fatalf("conflicting payload diagnostic = %v", err)
		}
		var summary string
		if err := source.QueryRowContext(ctx, "SELECT summary FROM event_summary_export WHERE id = 'collision'").
			Scan(&summary); err != nil ||
			summary != "source" {
			t.Fatalf("preserved source = %q, %v", summary, err)
		}
	})
	t.Run("Should refuse telemetry belonging to another core after a completed upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		if err := db.WriteEventSummary(ctx, store.EventSummary{
			ID: "retained", ProfileID: store.DefaultProfileID, Type: "settings.changed", Summary: "original",
		}); err != nil {
			t.Fatal(err)
		}
		path := db.Path()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		other, err := OpenGlobalDB(ctx, filepath.Join(t.TempDir(), GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		otherPath := telemetrydb.Path(other.Path())
		if err := other.Close(ctx); err != nil {
			t.Fatal(err)
		}
		target := telemetrydb.Path(path)
		if err := os.Rename(target, target+".preserved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(otherPath, target); err != nil {
			t.Fatal(err)
		}
		opened, err := OpenGlobalDB(ctx, path)
		if err == nil {
			if closeErr := opened.Close(ctx); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal("completed upgrade accepted another core's telemetry")
		}
		if !strings.Contains(err.Error(), "telemetry identity does not match") {
			t.Fatalf("replacement diagnostic = %v", err)
		}
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(target+".preserved", target); err != nil {
			t.Fatal(err)
		}
		opened, err = OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := opened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		rows, err := opened.ListEventSummaries(ctx, store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil || len(rows) != 1 || rows[0].ID != "retained" || rows[0].Summary != "original" {
			t.Fatalf("restored original = %#v, %v", rows, err)
		}
	})
	t.Run("Should resume binding before freezing or deleting the source", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		source, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00189_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := source.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := source.ExecContext(
			ctx,
			`INSERT INTO event_summaries(id,profile_id,type,timestamp) VALUES('binding',?,'settings.changed','2026-11-03T19:00:00Z')`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatal(err)
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := target.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if _, err := target.DB().ExecContext(ctx, `CREATE TRIGGER interrupt_binding BEFORE INSERT ON telemetry_identity
			BEGIN SELECT RAISE(ABORT, 'binding interrupted'); END`); err != nil {
			t.Fatal(err)
		}
		if err := applyTelemetryRelocation(ctx, source, path, 185, nil); err == nil ||
			!strings.Contains(err.Error(), "binding interrupted") {
			t.Fatalf("interrupted binding = %v", err)
		}
		var count int
		if err := source.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summaries").
			Scan(&count); err != nil ||
			count != 1 {
			t.Fatalf("source before binding = %d, %v", count, err)
		}
		if _, err := target.DB().ExecContext(ctx, "DROP TRIGGER interrupt_binding"); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := source.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		rows, err := upgraded.ListEventSummaries(ctx, store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil || len(rows) != 1 || rows[0].ID != "binding" {
			t.Fatalf("resumed binding = %#v, %v", rows, err)
		}
	})
}
