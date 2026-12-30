package store_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	globalschema "github.com/compozy/compozy/internal/store/globaldb/schema"
	"github.com/compozy/compozy/internal/store/searchdb"
	searchschema "github.com/compozy/compozy/internal/store/searchdb/schema"
	"github.com/compozy/compozy/internal/store/sessiondb"
	sessionschema "github.com/compozy/compozy/internal/store/sessiondb/schema"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	telemetryschema "github.com/compozy/compozy/internal/store/telemetrydb/schema"
	"github.com/compozy/compozy/internal/store/workspacedb"
	workspaceschema "github.com/compozy/compozy/internal/store/workspacedb/schema"
	"github.com/compozy/compozy/internal/testutil"
	_ "modernc.org/sqlite"
)

const migrationTestTimeout = 3 * time.Minute

func migrationTestContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), migrationTestTimeout)
	t.Cleanup(cancel)
	return ctx
}

func reserveGlobalMigration(t *testing.T) func() {
	t.Helper()
	release, err := testutil.AcquireMigrationSlot(t.Context(), testutil.GlobalMigrationSlots, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

type productionMigrationStream struct {
	name              string
	stream            store.MigrationStream
	schemaFS          fs.FS
	declarativeSource string
}

func productionMigrationStreams() []productionMigrationStream {
	return []productionMigrationStream{
		{
			name:              "global",
			stream:            globaldb.MigrationStream(),
			schemaFS:          globalschema.Files,
			declarativeSource: "definitions",
		},
		{
			name: "telemetry", stream: telemetrydb.MigrationStream(),
			schemaFS: telemetryschema.Files, declarativeSource: "schema.sql",
		},
	}
}

func migrationStreamsUnderTest() []productionMigrationStream {
	// Invariant: each persisted SQLite stream has an independent, lossless migration
	// history. The search file is derived, so the production list for user data leaves it out.
	return append(productionMigrationStreams(), []productionMigrationStream{
		{
			name:              "session",
			stream:            sessiondb.MigrationStream(),
			schemaFS:          sessionschema.Files,
			declarativeSource: "schema.sql",
		},
		{
			name:              "workspace",
			stream:            workspacedb.MigrationStream(),
			schemaFS:          workspaceschema.Files,
			declarativeSource: "definitions",
		},
		{
			name:              "search",
			stream:            searchdb.MigrationStream(),
			schemaFS:          searchschema.Files,
			declarativeSource: "schema.sql",
		},
	}...)
}

func TestProductionMigrationStreams(t *testing.T) {
	t.Run("Should embed maintained sequential baseline streams [IT-029]", func(t *testing.T) {
		t.Parallel()

		production := productionMigrationStreams()
		if len(production) != 2 || production[0].name != "global" || production[1].name != "telemetry" {
			t.Fatalf("production migration streams = %+v, want global and telemetry", production)
		}
		streams := migrationStreamsUnderTest()
		seenTables := make(map[string]string)
		for _, item := range streams {
			if item.stream.Name != item.name {
				t.Fatalf("stream name = %q, want %q", item.stream.Name, item.name)
			}
			if owner, exists := seenTables[item.stream.VersionTable]; exists {
				t.Fatalf("version table %q shared by %s and %s", item.stream.VersionTable, owner, item.name)
			}
			seenTables[item.stream.VersionTable] = item.name
			versions := embeddedMigrationVersions(t, item.stream)
			foundBaseline := false
			for _, version := range versions {
				if version == 1 {
					foundBaseline = true
				}
			}
			slices.Sort(versions)
			if !foundBaseline || len(versions) == 0 {
				t.Fatalf("%s migrations have no 00001_baseline.sql", item.name)
			}
			for index, version := range versions {
				if want := index + 1; version != want {
					t.Fatalf("%s migration versions = %v, want sequential versions from 1", item.name, versions)
				}
			}
			if _, err := fs.ReadFile(item.stream.FS, item.stream.Dir+"/atlas.sum"); err != nil {
				t.Fatalf("read %s atlas.sum: %v", item.name, err)
			}
		}
	})

	t.Run("Should preserve indexed messages when the memory index is added", func(t *testing.T) {
		t.Parallel()
		ctx := migrationTestContext(t)
		filename := searchdb.Path(filepath.Join(t.TempDir(), "compozy.db"))
		stream := searchdb.MigrationStream()
		prefix := migrationPrefixStream(t, stream, 4)
		prior, err := store.OpenSQLiteDatabase(ctx, filename, func(ctx context.Context, db *sql.DB) error {
			if err := store.Apply(ctx, db, prefix); err != nil {
				return err
			}
			_, err := db.ExecContext(ctx, `INSERT INTO indexed_sessions (session_id, format, state)
				VALUES ('session', 1, 'ready');
				INSERT INTO messages (session_id, entry_key, sequence, author, occurred_at, content)
				VALUES ('session', 'entry', 1, 'operator', 1, 'prior message')`)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		current, err := searchdb.Open(ctx, filename)
		if err != nil {
			t.Fatal(err)
		}
		if err := current.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err := store.OpenSQLiteReadPool(ctx, filename)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Errorf("close search database: %v", err)
			}
		})
		if err := store.RequireCurrent(ctx, db, stream); err != nil {
			t.Fatal(err)
		}
		var content string
		if err := db.QueryRowContext(ctx, `SELECT content FROM messages_fts WHERE messages_fts MATCH 'prior'`).
			Scan(&content); err != nil {
			t.Fatal(err)
		}
		if content != "prior message" {
			t.Fatalf("indexed text = %q, want prior message", content)
		}
	})

	t.Run("Should preserve local journal rows without a computer on workspace upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := migrationTestContext(t)
		db := openStreamTestDB(t, "workspace-v12-upgrade.db")
		stream := workspacedb.MigrationStream()
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 11)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO terminal_commands
 (id,profile_id,actor_kind,actor_id,command,cwd,started_at,exit_cause,detected_by,approval,output_bytes,truncated)
 VALUES ('cmd','profile','agent','local','pwd','/tmp',10,'exited','exact','allowlisted',4,0)`); err != nil {
			t.Fatal(err)
		}
		if err := store.Apply(ctx, db, stream); err != nil {
			t.Fatal(err)
		}
		var actor, computerID, computerName string
		if err := db.QueryRowContext(ctx, `SELECT actor_id,actor_computer_id,actor_computer_name FROM terminal_commands WHERE id='cmd'`).
			Scan(&actor, &computerID, &computerName); err != nil {
			t.Fatal(err)
		}
		if actor != "local" || computerID != "" || computerName != "" {
			t.Fatalf("upgraded actor = %q, %q, %q", actor, computerID, computerName)
		}
	})
	t.Run("Should roll back and retry workspace v4 while preserving terminal relations", func(t *testing.T) {
		t.Parallel()

		ctx := migrationTestContext(t)
		db := openStreamTestDB(t, "workspace-v4-upgrade.db")
		stream := workspacedb.MigrationStream()
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 3)); err != nil {
			t.Fatalf("Apply(workspace v3) error = %v", err)
		}
		statements := []string{
			`INSERT INTO terminal_recordings (
				id, terminal_id, profile_id, digest, path, started_at, bytes, expires_at
			) VALUES ('rec-v3', 'term-v3', 'profile-v3', 'digest-rec', '/tmp/rec-v3', 10, 12, 100)`,
			`INSERT INTO terminal_commands (
				id, terminal_id, profile_id, actor_kind, actor_id, command, cwd, started_at,
				exit_cause, detected_by, approval, output_bytes, truncated, recording_id
			) VALUES ('cmd-v3', 'term-v3', 'profile-v3', 'human', 'operator', 'pwd', '/tmp', 10,
				'exited', 'exact', 'human', 4, 0, 'rec-v3')`,
			`INSERT INTO terminal_artifacts (
				id, terminal_id, command_id, profile_id, digest, path, bytes, expires_at
			) VALUES ('art-v3', 'term-v3', 'cmd-v3', 'profile-v3', 'digest-art', '/tmp/art-v3', 4, 100)`,
			`INSERT INTO terminal_commands (
				id, profile_id, actor_kind, actor_id, command, cwd, started_at,
				exit_cause, detected_by, approval, output_bytes, truncated
			) VALUES (NULL, 'profile-v3', 'human', 'operator', 'invalid', '/tmp', 11,
				'exited', 'idle', 'human', 0, 0)`,
		}
		for index, statement := range statements {
			if _, err := db.ExecContext(ctx, statement); err != nil {
				t.Fatalf("seed workspace v3 statement %d: %v", index+1, err)
			}
		}

		stream.Bootstrap = nil
		if err := store.Apply(ctx, db, stream); err == nil {
			t.Fatal("Apply(workspace v4 with nullable id) error = nil, want transactional copy failure")
		}
		status, err := store.Status(ctx, db, stream)
		if err != nil {
			t.Fatalf("Status(after failed v4) error = %v", err)
		}
		if status.Version != 3 || status.AppliedCount != 3 {
			t.Fatalf("Status(after failed v4) = %#v, want v3 unchanged", status)
		}
		var temporaryTables int
		if err := db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name LIKE 'new_terminal_%'`,
		).Scan(&temporaryTables); err != nil {
			t.Fatalf("query temporary rebuild tables: %v", err)
		}
		if temporaryTables != 0 {
			t.Fatalf("temporary rebuild tables = %d, want rollback to remove all", temporaryTables)
		}
		assertTerminalRelationCounts(t, db, 1, 2, 1)

		if _, err := db.ExecContext(ctx, `DELETE FROM terminal_commands WHERE id IS NULL`); err != nil {
			t.Fatalf("remove invalid v3 command: %v", err)
		}
		if err := store.Apply(ctx, db, stream); err != nil {
			t.Fatalf("retry workspace v4 error = %v", err)
		}
		assertTerminalRelationCounts(t, db, 1, 1, 1)
		var relationCount int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*)
			FROM terminal_artifacts a
			JOIN terminal_commands c ON c.id = a.command_id
			JOIN terminal_recordings r ON r.id = c.recording_id
			WHERE a.id = 'art-v3' AND c.id = 'cmd-v3' AND r.id = 'rec-v3'`,
		).Scan(&relationCount); err != nil {
			t.Fatalf("query preserved terminal relation: %v", err)
		}
		if relationCount != 1 {
			t.Fatalf("preserved terminal relation count = %d, want 1", relationCount)
		}
		for _, table := range []string{"terminal_recordings", "terminal_commands", "terminal_artifacts"} {
			var hardenedID int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info(?)
				WHERE name = 'id' AND type = 'TEXT' AND "notnull" = 1 AND pk = 1`, table).Scan(&hardenedID); err != nil {
				t.Fatalf("inspect %s.id after migration: %v", table, err)
			}
			if hardenedID != 1 {
				t.Fatalf("%s.id hardened schema count = %d, want 1", table, hardenedID)
			}
		}
		var durableOutputTail int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('terminal_commands')
			WHERE name = 'output_tail_json'`).Scan(&durableOutputTail); err != nil {
			t.Fatalf("inspect removed durable output tail: %v", err)
		}
		if durableOutputTail != 0 {
			t.Fatalf("durable output tail column count = %d, want 0", durableOutputTail)
		}
	})
}

func migrationPrefixStream(t *testing.T, stream store.MigrationStream, head int) store.MigrationStream {
	t.Helper()

	files := fstest.MapFS{}
	directory := &atlasmigrate.MemDir{}
	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		t.Fatalf("read %s migration directory: %v", stream.Name, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".sql" {
			continue
		}
		separator := strings.IndexByte(entry.Name(), '_')
		if separator <= 0 {
			t.Fatalf("migration filename %q has no version prefix", entry.Name())
		}
		version, err := strconv.Atoi(entry.Name()[:separator])
		if err != nil {
			t.Fatalf("parse migration version from %q: %v", entry.Name(), err)
		}
		if version > head {
			continue
		}
		contents, err := fs.ReadFile(stream.FS, path.Join(stream.Dir, entry.Name()))
		if err != nil {
			t.Fatalf("read migration %q: %v", entry.Name(), err)
		}
		if err := directory.WriteFile(entry.Name(), contents); err != nil {
			t.Fatalf("write migration prefix %q: %v", entry.Name(), err)
		}
		files[path.Join(stream.Dir, entry.Name())] = &fstest.MapFile{Data: contents}
	}
	checksum, err := directory.Checksum()
	if err != nil {
		t.Fatalf("checksum %s migration prefix: %v", stream.Name, err)
	}
	checksumBytes, err := checksum.MarshalText()
	if err != nil {
		t.Fatalf("marshal %s migration prefix checksum: %v", stream.Name, err)
	}
	files[path.Join(stream.Dir, atlasmigrate.HashFileName)] = &fstest.MapFile{Data: checksumBytes}

	stream.FS = files
	stream.Bootstrap = nil
	return stream
}

func assertTerminalRelationCounts(
	t *testing.T,
	db *sql.DB,
	recordings int,
	commands int,
	artifacts int,
) {
	t.Helper()
	ctx := testutil.Context(t)
	counts := []struct {
		table string
		want  int
	}{
		{table: "terminal_recordings", want: recordings},
		{table: "terminal_commands", want: commands},
		{table: "terminal_artifacts", want: artifacts},
	}
	for _, count := range counts {
		var got int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+count.table).Scan(&got); err != nil {
			t.Fatalf("query %s count: %v", count.table, err)
		}
		if got != count.want {
			t.Fatalf("%s count = %d, want %d", count.table, got, count.want)
		}
	}
}

func embeddedMigrationVersions(t *testing.T, stream store.MigrationStream) []int {
	t.Helper()

	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		t.Fatalf("read %s migration directory: %v", stream.Name, err)
	}
	versions := make([]int, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".sql" {
			continue
		}
		separator := strings.IndexByte(entry.Name(), '_')
		if separator <= 0 {
			t.Fatalf("%s migration filename %q has no version prefix", stream.Name, entry.Name())
		}
		version, err := strconv.Atoi(entry.Name()[:separator])
		if err != nil {
			t.Fatalf("parse %s migration version: %v", stream.Name, err)
		}
		if version == 1 && entry.Name() != "00001_baseline.sql" {
			t.Fatalf("%s first migration = %q, want 00001_baseline.sql", stream.Name, entry.Name())
		}
		versions = append(versions, version)
	}
	if len(versions) == 0 {
		t.Fatalf("%s migration directory contains no SQL migrations", stream.Name)
	}
	slices.Sort(versions)
	return versions
}

func openStreamTestDB(t *testing.T, name string) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	if err := db.PingContext(testutil.Context(t)); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("close failed database: %v", closeErr)
		}
		t.Fatalf("ping %s: %v", path, err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
			t.Errorf("close %s: %v", path, err)
		}
	})
	return db
}

func assertSQLiteIntegrity(t *testing.T, streamName string, db *sql.DB) {
	t.Helper()
	ctx := testutil.Context(t)
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		t.Fatalf("run %s integrity_check: %v", streamName, err)
	}
	if integrity != "ok" {
		t.Fatalf("%s integrity_check = %q, want ok", streamName, integrity)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatalf("run %s foreign_key_check: %v", streamName, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close %s foreign_key_check rows: %v", streamName, err)
		}
	}()
	if rows.Next() {
		var table string
		var rowID sql.NullInt64
		var parent string
		var foreignKeyID int
		if err := rows.Scan(&table, &rowID, &parent, &foreignKeyID); err != nil {
			t.Fatalf("scan %s foreign_key_check result: %v", streamName, err)
		}
		t.Fatalf(
			"%s foreign_key_check violation: table=%q row_id=%v parent=%q foreign_key_id=%d",
			streamName,
			table,
			rowID,
			parent,
			foreignKeyID,
		)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate %s foreign_key_check results: %v", streamName, err)
	}
}

func BenchmarkCurrentMigrationStream(b *testing.B) {
	for _, item := range migrationStreamsUnderTest() {
		b.Run(item.name, func(b *testing.B) {
			ctx := store.WithMigrationLogger(b.Context(), slog.New(slog.NewTextHandler(io.Discard, nil)))
			path := filepath.Join(b.TempDir(), "current.db")
			initialize := func(ctx context.Context, db *sql.DB) error { return store.Apply(ctx, db, item.stream) }
			db, err := store.OpenSQLiteDatabase(ctx, path, initialize)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			})
			b.Run("status", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if err := store.RequireCurrent(ctx, db, item.stream); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("open", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					reopened, err := store.OpenSQLiteDatabase(ctx, path, initialize)
					if err != nil {
						b.Fatal(err)
					}
					if err := reopened.Close(); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
func TestPerfIndexMigrationsUpgradeFromPriorHeads(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should upgrade globaldb from 00252 to latest preserving rows and creating performance indexes",
		func(t *testing.T) {
			t.Parallel()
			reserveGlobalMigration(t)
			ctx := migrationTestContext(t)
			db := openStreamTestDB(t, "global-perf-indexes.db")
			stream := globaldb.MigrationStream()
			// Replay the actual prefix so later schema additions cannot leak into the upgrade fixture.
			if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 252)); err != nil {
				t.Fatalf("prepare 00252 state: %v", err)
			}
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO workspaces(id, root_dir, name, created_at, updated_at)
			 VALUES ('ws-mig', '/tmp/ws-mig', 'Mig', '2026-05-01T00:00:00Z', '2026-05-01T00:00:00Z')`,
			); err != nil {
				t.Fatalf("seed workspace: %v", err)
			}
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO sessions(id, profile_id, workspace_id, name, agent_name, provider, state, failure_kind, created_at, updated_at)
			 VALUES ('sess-parent', '00000000000000000000000000', 'ws-mig', 'Parent', 'coder', 'claude', 'stopped', 'process', '2026-05-01T00:00:00Z', '2026-05-01T00:00:00Z')`,
			); err != nil {
				t.Fatalf("seed parent session: %v", err)
			}
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO sessions(id, profile_id, workspace_id, name, agent_name, provider, state, parent_session_id, lineage_kind, created_at, updated_at)
			 VALUES ('sess-child', '00000000000000000000000000', 'ws-mig', 'Child', 'coder', 'claude', 'active', 'sess-parent', 'spawn', '2026-05-01T00:00:00Z', '2026-05-01T00:00:00Z')`,
			); err != nil {
				t.Fatalf("seed child session: %v", err)
			}

			stream.Bootstrap = nil
			if err := store.Apply(ctx, db, stream); err != nil {
				t.Fatalf("Apply(global latest) error = %v", err)
			}

			var sessionCount int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE workspace_id = 'ws-mig'`).
				Scan(&sessionCount); err != nil {
				t.Fatal(err)
			}
			if sessionCount != 2 {
				t.Fatalf("sessions count after upgrade = %d, want 2", sessionCount)
			}
			for _, wantIndex := range []string{
				"idx_sessions_parent",
				"idx_sessions_failure_summary",
				"idx_sessions_label_scope",
				"idx_session_subagents_live",
				"idx_session_subagents_delivery_pending",
				"idx_reply_watches_pending",
				"idx_reply_watches_target_pending",
				"idx_reply_watches_rearm",
				"idx_session_input_queue_dispatching",
				"idx_session_input_queue_session_message",
				"idx_session_input_queue_human_turn",
				"idx_loop_executions_open",
			} {
				var found int
				if err := db.QueryRowContext(
					ctx,
					`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
					wantIndex,
				).Scan(&found); err != nil {
					t.Fatalf("inspect index %q: %v", wantIndex, err)
				}
				if found != 1 {
					t.Fatalf("index %q missing after globaldb upgrade", wantIndex)
				}
			}
			assertSQLiteIntegrity(t, "global perf index upgrade", db)
		},
	)

	t.Run("Should upgrade telemetrydb from 00005 to latest preserving rows and compacting indexes", func(t *testing.T) {
		t.Parallel()
		ctx := migrationTestContext(t)
		db := openStreamTestDB(t, "telemetry-perf-indexes.db")
		stream := telemetrydb.MigrationStream()
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 5)); err != nil {
			t.Fatalf("Apply(telemetry prefix 5) error = %v", err)
		}
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO event_summaries(id, profile_id, workspace_id, session_id, type, provider, outcome, summary, timestamp)
			 VALUES ('ev-1', '00000000000000000000000000', 'ws-mig', 'sess-1', 'session.created', 'claude', 'info', 'ok', '2026-05-01T00:00:00Z')`,
		); err != nil {
			t.Fatalf("seed event summary: %v", err)
		}

		stream.Bootstrap = nil
		if err := store.Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply(telemetry latest) error = %v", err)
		}

		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM event_summaries WHERE id = 'ev-1'`).
			Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("preserved event_summaries count = %d, want 1", count)
		}
		for _, droppedIndex := range []string{"idx_summaries_provider_timestamp", "idx_summaries_task"} {
			var found int
			if err := db.QueryRowContext(
				ctx,
				`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
				droppedIndex,
			).Scan(&found); err != nil {
				t.Fatalf("inspect dropped index %q: %v", droppedIndex, err)
			}
			if found != 0 {
				t.Fatalf("retired/bloated index %q still exists after telemetrydb upgrade", droppedIndex)
			}
		}
		var keys string
		if err := db.QueryRowContext(
			ctx,
			`SELECT group_concat(name || CASE "desc" WHEN 1 THEN ' DESC' ELSE ' ASC' END, ', ' ORDER BY seqno)
			 FROM pragma_index_xinfo('idx_summaries_profile_timestamp') WHERE key = 1`,
		).Scan(&keys); err != nil {
			t.Fatalf("inspect profile index keys: %v", err)
		}
		// Rows arrive in ascending time, so an ascending key appends to full pages.
		if want := "profile_id ASC, timestamp ASC"; keys != want {
			t.Fatalf("profile index keys = %q, want %q", keys, want)
		}
		assertSQLiteIntegrity(t, "telemetry perf index upgrade", db)
	})
}
