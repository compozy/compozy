package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"
	atlasschema "ariga.io/atlas/sql/schema"
	atlassqlite "ariga.io/atlas/sql/sqlite"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	globalschema "github.com/compozy/compozy/internal/store/globaldb/schema"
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
	// history. The canonical migration suites also own the new telemetry file.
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

func TestProductionMigrationStreamsFreshReopenAndAhead(t *testing.T) {
	t.Run("Should preserve telemetry values and sequence through the activity index upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := migrationTestContext(t)
		stream := telemetrydb.MigrationStream()
		path := filepath.Join(t.TempDir(), "telemetry.db")
		prior, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		if err := store.Apply(ctx, prior, migrationPrefixStream(t, stream, 4)); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO event_summaries(seq,id,profile_id,agent_name,workspace_id,type,timestamp,content_json,summary) VALUES (42,'retained','profile','agent','workspace','thought','2026-11-01T12:00:00Z','{"keep":true}','retained summary')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		versions := embeddedMigrationVersions(t, stream)
		wantHead := int64(versions[len(versions)-1])
		for range 2 {
			upgraded, err := telemetrydb.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			var seq int
			var content, summary string
			err = upgraded.DB().
				QueryRowContext(ctx, `SELECT seq,content_json,summary FROM event_summaries WHERE id='retained'`).
				Scan(&seq, &content, &summary)
			status, statusErr := upgraded.Status(ctx)
			closeErr := upgraded.Close(context.WithoutCancel(ctx))
			if err := errors.Join(err, statusErr, closeErr); err != nil {
				t.Fatal(err)
			}
			if seq != 42 || content != `{"keep":true}` || summary != "retained summary" || status.Version != wantHead {
				t.Fatalf("upgraded telemetry: %d %s %s %+v (want version %d)", seq, content, summary, status, wantHead)
			}
		}
	})

	for _, item := range migrationStreamsUnderTest() {
		name := "Should fresh-apply, reopen, and reject an ahead " + item.name + " stream"
		if item.name == "global" {
			name += " [UT-160]"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := migrationTestContext(t)
			stream := item.stream
			stream.Bootstrap = nil
			versions := embeddedMigrationVersions(t, stream)
			head := int64(versions[len(versions)-1])
			path := filepath.Join(t.TempDir(), item.name+"-reopen.db")
			first, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatalf("open fresh %s stream: %v", item.name, err)
			}
			firstOpen := true
			t.Cleanup(func() {
				if firstOpen {
					if err := first.Close(); err != nil {
						t.Errorf("close fresh %s stream after failure: %v", item.name, err)
					}
				}
			})
			if err := store.Apply(ctx, first, stream); err != nil {
				t.Fatalf("Apply(%s fresh) error = %v", item.name, err)
			}
			before, err := store.Status(ctx, first, stream)
			if err != nil {
				t.Fatalf("Status(%s fresh) error = %v", item.name, err)
			}
			if before.Version != head || before.AppliedCount != len(versions) {
				t.Fatalf(
					"Status(%s fresh) = %#v, want head %d with %d migrations",
					item.name,
					before,
					head,
					len(versions),
				)
			}
			if err := first.Close(); err != nil {
				t.Fatalf("close fresh %s stream: %v", item.name, err)
			}
			firstOpen = false

			reopened, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatalf("reopen %s stream: %v", item.name, err)
			}
			t.Cleanup(func() {
				if err := reopened.Close(); err != nil {
					t.Errorf("close reopened %s stream: %v", item.name, err)
				}
			})
			if err := store.Apply(ctx, reopened, stream); err != nil {
				t.Fatalf("Apply(%s reopen) error = %v", item.name, err)
			}
			after, err := store.Status(ctx, reopened, stream)
			if err != nil {
				t.Fatalf("Status(%s reopen) error = %v", item.name, err)
			}
			if after != before {
				t.Fatalf("Status(%s reopen) = %#v, want %#v", item.name, after, before)
			}
			assertSQLiteIntegrity(t, item.name, reopened)
			assertProductionMigrationSchemaEquivalence(t, item, reopened)

			aheadCtx := migrationTestContext(t)
			aheadDB := openStreamTestDB(t, item.name+"-ahead.db")
			if _, err := aheadDB.ExecContext(aheadCtx, fmt.Sprintf(`CREATE TABLE %q (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				version_id INTEGER NOT NULL,
				is_applied INTEGER NOT NULL,
				tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)`, stream.VersionTable)); err != nil {
				t.Fatalf("create %s version table: %v", item.name, err)
			}
			if _, err := aheadDB.ExecContext(
				aheadCtx,
				fmt.Sprintf("INSERT INTO %q (version_id, is_applied) VALUES (?, 1)", stream.VersionTable),
				head+1,
			); err != nil {
				t.Fatalf("seed ahead %s version: %v", item.name, err)
			}
			if err := store.Apply(aheadCtx, aheadDB, stream); !errors.Is(err, store.ErrSchemaAhead) {
				t.Fatalf("Apply(%s ahead) error = %v, want ErrSchemaAhead", item.name, err)
			}
		})
	}
}

// Suite: command-palette migration tail.
// Invariant: 00078 remains the approval boundary, 00079 adds the three
// workspace-scoped personalization tables plus their deletion trigger, and
// 00080 rebuilds the recovery index so resume_fence precedes expires_at.
// Owning layer: global migration stream. Canonical suite: this file.
func TestGlobalCommandPaletteMigrationTail(t *testing.T) {
	t.Parallel()

	t.Run("Should upgrade 00078 to 00079 and cascade workspace personalization [IT-020]", func(t *testing.T) {
		t.Parallel()
		ctx := migrationTestContext(t)
		db := openStreamTestDB(t, "global-command-palette-tail.db")
		stream := globaldb.MigrationStream()
		stream.Bootstrap = nil
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 78)); err != nil {
			t.Fatalf("Apply(global through 00078) error = %v", err)
		}
		if !sqliteTableExists(t, db, "tool_approval_pending") {
			t.Fatal("tool_approval_pending missing at 00078")
		}
		for _, table := range []string{"cmd_palette_usage", "cmd_palette_query_hits", "cmd_palette_pins"} {
			if sqliteTableExists(t, db, table) {
				t.Fatalf("table %q exists before 00079", table)
			}
		}

		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 79)); err != nil {
			t.Fatalf("Apply(global through 00079) error = %v", err)
		}
		before := sqliteIndexSQL(t, db, "idx_tool_approval_pending_recovery")
		if !strings.Contains(before, "expires_at") ||
			strings.Index(before, "expires_at") > strings.Index(before, "resume_fence") {
			t.Fatalf("recovery index at 00079 = %q, want expires_at before resume_fence", before)
		}
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 80)); err != nil {
			t.Fatalf("Apply(global through 00080) error = %v", err)
		}

		for _, table := range []string{"cmd_palette_usage", "cmd_palette_query_hits", "cmd_palette_pins"} {
			if !sqliteTableExists(t, db, table) {
				t.Fatalf("table %q missing after 00079", table)
			}
		}
		var triggerCount int
		if err := db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = ?`,
			"cmd_palette_workspace_delete",
		).Scan(&triggerCount); err != nil {
			t.Fatalf("query command palette delete trigger: %v", err)
		}
		if triggerCount != 1 {
			t.Fatalf("command palette delete trigger count = %d, want 1", triggerCount)
		}

		workspaceID := "workspace-migration-tail"
		if _, err := db.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, default_agent, sandbox_ref, created_at, updated_at
		) VALUES (?, ?, '[]', ?, '', '', ?, ?)`,
			workspaceID,
			"/tmp/workspace-migration-tail",
			"migration-tail",
			"2026-08-19T12:00:00Z",
			"2026-08-19T12:00:00Z",
		); err != nil {
			t.Fatalf("insert migration-tail workspace: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO cmd_palette_usage (
				workspace_id, command_id, use_count, frecency_weight, last_used_at, updated_at
			) VALUES (?, 'session.new', 1, 1, 1, 1)`, workspaceID,
		); err != nil {
			t.Fatalf("insert command palette usage: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO cmd_palette_query_hits (
				workspace_id, query, command_id, weight, last_used_at
			) VALUES (?, 'new', 'session.new', 1, 1)`, workspaceID,
		); err != nil {
			t.Fatalf("insert command palette query hit: %v", err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO cmd_palette_pins (workspace_id, command_id, pinned_at)
			 VALUES (?, 'session.new', 1)`, workspaceID,
		); err != nil {
			t.Fatalf("insert command palette pin: %v", err)
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, workspaceID); err != nil {
			t.Fatalf("delete migration-tail workspace: %v", err)
		}
		var remainingRows int
		if err := db.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM cmd_palette_usage WHERE workspace_id = ?) +
			(SELECT COUNT(*) FROM cmd_palette_query_hits WHERE workspace_id = ?) +
			(SELECT COUNT(*) FROM cmd_palette_pins WHERE workspace_id = ?)`,
			workspaceID,
			workspaceID,
			workspaceID,
		).Scan(&remainingRows); err != nil {
			t.Fatalf("query command palette cascade count: %v", err)
		}
		if remainingRows != 0 {
			t.Fatalf("command palette cascade count = %d, want 0", remainingRows)
		}
		if sqlText := sqliteIndexSQL(t, db, "idx_tool_approval_pending_recovery"); !strings.Contains(
			sqlText,
			"resume_fence",
		) || strings.Index(sqlText, "resume_fence") > strings.Index(sqlText, "expires_at") {
			t.Fatalf("recovery index after tail = %q, want resume_fence before expires_at", sqlText)
		}
		assertSQLiteIntegrity(t, "global command palette migration tail", db)
	})
}

// Suite: profiles migration tail.
// Invariant: 00086 seeds the permanent default owner before backfill, preserves
// pre-profile owner and personalization rows, and installs the immutable,
// active-owner contract on every durable work root.
// Owning layer: global migration stream. Canonical suite: this file.
func TestGlobalProfilesMigrationTail(t *testing.T) {
	t.Parallel()

	ctx := migrationTestContext(t)
	db := openStreamTestDB(t, "global-profiles-tail.db")
	stream := globaldb.MigrationStream()
	stream.Bootstrap = nil
	if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 85)); err != nil {
		t.Fatalf("Apply(global through 00085) error = %v", err)
	}

	const (
		workspaceID = "workspace-profiles-tail"
		createdAt   = "2026-08-20T12:00:00Z"
	)
	if _, err := db.ExecContext(ctx, `INSERT INTO workspaces (
		id, root_dir, add_dirs, name, default_agent, sandbox_ref, created_at, updated_at
	) VALUES (?, ?, '[]', ?, '', '', ?, ?)`,
		workspaceID, "/tmp/workspace-profiles-tail", "profiles-tail", createdAt, createdAt,
	); err != nil {
		t.Fatalf("insert pre-profile workspace: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (
		id, agent_name, workspace_id, state, created_at, updated_at
	) VALUES ('session-profiles-tail', 'coder', ?, 'active', ?, ?)`, workspaceID, createdAt, createdAt); err != nil {
		t.Fatalf("insert pre-profile session: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO token_usage_daily (
		day, workspace_id, agent_name, input_tokens, output_tokens, total_tokens, updated_at
	) VALUES ('2026-08-20', ?, 'coder', 3, 5, 8, ?)`, workspaceID, createdAt); err != nil {
		t.Fatalf("insert pre-profile token usage: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO notification_cursors (
		scope_kind, workspace_id, consumer_id, stream_name, subject_id, last_sequence, updated_at
	) VALUES ('workspace', ?, 'consumer-tail', 'task_events', 'task-tail', 7, ?)`, workspaceID, createdAt); err != nil {
		t.Fatalf("insert pre-profile notification cursor: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO tool_approval_pending (
		approval_id, workspace_id, invocation_id, target_kind, tool_id, args_json,
		approval_status, requested_at, expires_at
	) VALUES ('apr_profiles_tail', ?, 'invocation-profiles-tail', 'tool', 'compozy__status', '{}',
		'pending', 1, 2)`, workspaceID); err != nil {
		t.Fatalf("insert pre-profile pending approval: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO cmd_palette_usage (
		workspace_id, command_id, use_count, frecency_weight, last_used_at, updated_at
	) VALUES (?, 'session.new', 4, 2.5, 11, 12)`, workspaceID); err != nil {
		t.Fatalf("insert pre-profile palette usage: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO cmd_palette_query_hits (
		workspace_id, query, command_id, weight, last_used_at
	) VALUES (?, 'new', 'session.new', 3.5, 13)`, workspaceID); err != nil {
		t.Fatalf("insert pre-profile palette query hit: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO cmd_palette_pins (
		workspace_id, command_id, pinned_at
	) VALUES (?, 'session.new', 14)`, workspaceID); err != nil {
		t.Fatalf("insert pre-profile palette pin: %v", err)
	}

	if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 86)); err != nil {
		t.Fatalf("Apply(global through 00086) error = %v", err)
	}

	var name, color, icon, state string
	if err := db.QueryRowContext(ctx, `SELECT name, color, icon, state FROM profiles WHERE id = ?`,
		store.DefaultProfileID,
	).Scan(&name, &color, &icon, &state); err != nil {
		t.Fatalf("query permanent default profile: %v", err)
	}
	if name != "default" || color != "#8E8EB5" || icon != "circle" || state != "active" {
		t.Fatalf("default profile = (%q, %q, %q, %q), want exact permanent seed", name, color, icon, state)
	}

	ownerRoots := []string{
		"sessions", "tasks", "loop_runs", "automation_jobs", "automation_triggers",
		"automation_suggestions", "bridge_instances", "worktrees", "network_channels",
		"network_direct_rooms", "network_threads", "network_work", "notification_cursors",
		"tool_approval_grants", "event_summaries", "dead_entities", "token_usage_daily",
		"tool_approval_pending",
	}
	for _, table := range ownerRoots {
		if !sqliteColumns(t, db, table)["profile_id"] {
			t.Fatalf("table %q missing profile_id after 00086", table)
		}
		for _, suffix := range []string{"profile_owner_active", "profile_owner_immutable"} {
			var count int
			if err := db.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = ?`,
				table+"_"+suffix,
			).Scan(&count); err != nil {
				t.Fatalf("query %s %s trigger: %v", table, suffix, err)
			}
			if count != 1 {
				t.Fatalf("%s %s trigger count = %d, want 1", table, suffix, count)
			}
		}
	}

	for _, assertion := range []struct {
		name  string
		query string
		args  []any
		want  int64
	}{
		{name: "session owner", query: `SELECT COUNT(*) FROM sessions WHERE id = 'session-profiles-tail' AND profile_id = ?`, args: []any{store.DefaultProfileID}, want: 1},
		{name: "token usage owner", query: `SELECT total_tokens FROM token_usage_daily WHERE day = '2026-08-20' AND profile_id = ? AND workspace_id = ? AND agent_name = 'coder'`, args: []any{store.DefaultProfileID, workspaceID}, want: 8},
		{name: "cursor owner", query: `SELECT last_sequence FROM notification_cursors WHERE profile_id = ? AND workspace_id = ? AND consumer_id = 'consumer-tail'`, args: []any{store.DefaultProfileID, workspaceID}, want: 7},
		{name: "pending approval owner", query: `SELECT COUNT(*) FROM tool_approval_pending WHERE approval_id = 'apr_profiles_tail' AND profile_id = ?`, args: []any{store.DefaultProfileID}, want: 1},
		{name: "palette usage lens", query: `SELECT use_count FROM cmd_palette_usage WHERE workspace_id = ? AND profile_lens_id = ? AND command_id = 'session.new'`, args: []any{workspaceID, store.DefaultProfileID}, want: 4},
		{name: "palette query lens", query: `SELECT CAST(weight AS INTEGER) FROM cmd_palette_query_hits WHERE workspace_id = ? AND profile_lens_id = ? AND query = 'new'`, args: []any{workspaceID, store.DefaultProfileID}, want: 3},
		{name: "palette pin lens", query: `SELECT pinned_at FROM cmd_palette_pins WHERE workspace_id = ? AND profile_lens_id = ? AND command_id = 'session.new'`, args: []any{workspaceID, store.DefaultProfileID}, want: 14},
	} {
		var got int64
		if err := db.QueryRowContext(ctx, assertion.query, assertion.args...).Scan(&got); err != nil {
			t.Fatalf("query preserved %s: %v", assertion.name, err)
		}
		if got != assertion.want {
			t.Fatalf("preserved %s = %d, want %d", assertion.name, got, assertion.want)
		}
	}

	const otherProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if _, err := db.ExecContext(ctx, `INSERT INTO profiles (
		id, name, color, icon, state, created_at
	) VALUES (?, 'other', '#8E8EB5', 'circle', 'active', ?)`, otherProfileID, createdAt); err != nil {
		t.Fatalf("insert second profile: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE sessions SET profile_id = ? WHERE id = 'session-profiles-tail'`, otherProfileID,
	); err == nil || !strings.Contains(err.Error(), "profile_owner_immutable") {
		t.Fatalf("update immutable session owner error = %v, want profile_owner_immutable", err)
	}

	const (
		archivedProfileID    = "01ARZ3NDEKTSV4RRFFQ69G5FAW"
		unavailableProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAX"
	)
	if _, err := db.ExecContext(ctx, `INSERT INTO profiles (
		id, name, color, icon, state, created_at, archived_at
	) VALUES
		(?, 'archived', '#8E8EB5', 'circle', 'archived', ?, ?),
		(?, 'unavailable', '#8E8EB5', 'circle', 'active', ?, NULL)`,
		archivedProfileID, createdAt, createdAt, unavailableProfileID, createdAt,
	); err != nil {
		t.Fatalf("insert guarded profile fixtures: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO profile_lifecycle_ops (
		id, kind, profile_id, plan_revision, status, created_at, updated_at
	) VALUES ('op_profiles_tail', 'rename', ?, 'revision-tail', 'applied', ?, ?)`,
		unavailableProfileID, createdAt, createdAt,
	); err != nil {
		t.Fatalf("insert unavailable profile lifecycle fixture: %v", err)
	}

	for _, assertion := range []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{
			name: "archived pending approval owner",
			query: `INSERT INTO tool_approval_pending (
				approval_id, profile_id, workspace_id, invocation_id, target_kind, tool_id,
				args_json, approval_status, requested_at, expires_at
			) VALUES ('apr_tail_archived', ?, ?, 'invocation-tail-archived', 'tool',
				'compozy__status', '{}', 'pending', 1, 2)`,
			args: []any{archivedProfileID, workspaceID}, want: "profile_archived",
		},
		{
			name: "unavailable pending approval owner",
			query: `INSERT INTO tool_approval_pending (
				approval_id, profile_id, workspace_id, invocation_id, target_kind, tool_id,
				args_json, approval_status, requested_at, expires_at
			) VALUES ('apr_tail_unavailable', ?, ?, 'invocation-tail-unavailable', 'tool',
				'compozy__status', '{}', 'pending', 1, 2)`,
			args: []any{unavailableProfileID, workspaceID}, want: "profile_unavailable",
		},
		{
			name: "archived worktree owner",
			query: `INSERT INTO worktrees (
				id, profile_id, workspace_id, name, branch, path, state, origin, setup_state,
				created_at, updated_at
			) VALUES ('worktree-tail-archived', ?, ?, 'archived', 'tail/archived',
				'/tmp/worktree-tail-archived', 'ready', 'manual', 'none', ?, ?)`,
			args: []any{archivedProfileID, workspaceID, createdAt, createdAt}, want: "profile_archived",
		},
		{
			name: "unavailable worktree owner",
			query: `INSERT INTO worktrees (
				id, profile_id, workspace_id, name, branch, path, state, origin, setup_state,
				created_at, updated_at
			) VALUES ('worktree-tail-unavailable', ?, ?, 'unavailable', 'tail/unavailable',
				'/tmp/worktree-tail-unavailable', 'ready', 'manual', 'none', ?, ?)`,
			args: []any{unavailableProfileID, workspaceID, createdAt, createdAt}, want: "profile_unavailable",
		},
	} {
		if _, err := db.ExecContext(ctx, assertion.query, assertion.args...); err == nil ||
			!strings.Contains(err.Error(), assertion.want) {
			t.Fatalf("insert %s error = %v, want %q", assertion.name, err, assertion.want)
		}
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO worktrees (
		id, profile_id, workspace_id, name, branch, path, state, origin, setup_state,
		created_at, updated_at
	) VALUES ('worktree-profiles-tail', ?, ?, 'tail', 'tail/default',
		'/tmp/worktree-profiles-tail', 'ready', 'manual', 'none', ?, ?)`,
		store.DefaultProfileID, workspaceID, createdAt, createdAt,
	); err != nil {
		t.Fatalf("insert active worktree owner fixture: %v", err)
	}
	for _, assertion := range []struct {
		name  string
		query string
	}{
		{
			name: "pending approval owner",
			query: `UPDATE tool_approval_pending SET profile_id = '` + otherProfileID + `'
				WHERE approval_id = 'apr_profiles_tail'`,
		},
		{
			name: "worktree owner",
			query: `UPDATE worktrees SET profile_id = '` + otherProfileID + `'
				WHERE id = 'worktree-profiles-tail'`,
		},
	} {
		if _, err := db.ExecContext(ctx, assertion.query); err == nil ||
			!strings.Contains(err.Error(), "profile_owner_immutable") {
			t.Fatalf("update immutable %s error = %v, want profile_owner_immutable", assertion.name, err)
		}
	}
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("enable foreign keys for restriction assertion: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`DELETE FROM profiles WHERE id = ?`, store.DefaultProfileID,
	); err == nil {
		t.Fatal("delete profile with owned work error = nil, want FK restriction")
	}

	const emptyWorkspaceID = "workspace-selection-cascade"
	if _, err := db.ExecContext(ctx, `INSERT INTO workspaces (
		id, root_dir, add_dirs, name, default_agent, sandbox_ref, created_at, updated_at
	) VALUES (?, ?, '[]', ?, '', '', ?, ?)`,
		emptyWorkspaceID, "/tmp/workspace-selection-cascade", "selection-cascade", createdAt, createdAt,
	); err != nil {
		t.Fatalf("insert selection workspace: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO profile_selections (
		lens, workspace_id, profile_id, updated_at
	) VALUES ('workspace', ?, ?, ?)`, emptyWorkspaceID, store.DefaultProfileID, createdAt); err != nil {
		t.Fatalf("insert profile selection: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, emptyWorkspaceID); err != nil {
		t.Fatalf("delete selection workspace: %v", err)
	}
	var remainingSelections int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM profile_selections WHERE workspace_id = ?`, emptyWorkspaceID,
	).Scan(&remainingSelections); err != nil {
		t.Fatalf("query selection cascade: %v", err)
	}
	if remainingSelections != 0 {
		t.Fatalf("selection rows after workspace delete = %d, want 0", remainingSelections)
	}
	assertSQLiteIntegrity(t, "global profiles migration tail", db)
}

func TestGlobalExtensionManifestV2Migration(t *testing.T) {
	t.Run("Should migrate extension manifests to the v2 contract", func(t *testing.T) {
		t.Parallel()

		ctx := migrationTestContext(t)
		db := openStreamTestDB(t, "extension-manifest-v2.db")
		stream := globaldb.MigrationStream()
		if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 27)); err != nil {
			t.Fatalf("Apply(global prefix) error = %v", err)
		}
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO extensions (
			name, version, source, manifest_path, installed_at,
			capabilities, actions, checksum, provenance_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"fixture-ext",
			"0.1.0",
			"user",
			"/extensions/fixture-ext/extension.toml",
			"2026-07-28T00:00:00Z",
			`{"provides":["memory.backend","tool.provider"]}`,
			`{"requires":["memory/store","sessions/list"]}`,
			"sha256:fixture",
			`{"source_kind":"local"}`,
		); err != nil {
			t.Fatalf("seed manifest v1 extension: %v", err)
		}

		stream.Bootstrap = nil
		if err := store.Apply(ctx, db, stream); err != nil {
			t.Fatalf("Apply(global) error = %v", err)
		}

		var providesJSON string
		var permissionsJSON string
		if err := db.QueryRowContext(
			ctx,
			`SELECT provides_json, permissions_json FROM extensions WHERE name = ?`,
			"fixture-ext",
		).Scan(&providesJSON, &permissionsJSON); err != nil {
			t.Fatalf("query migrated extension: %v", err)
		}
		if got, want := providesJSON, `["memory.backend","tool.provider"]`; got != want {
			t.Fatalf("provides_json = %q, want %q", got, want)
		}
		if got, want := permissionsJSON, `["memory/store","sessions/list"]`; got != want {
			t.Fatalf("permissions_json = %q, want %q", got, want)
		}
		for _, table := range []string{"extensions", "extension_dev_links"} {
			if !sqliteTableExists(t, db, table) {
				t.Fatalf("table %q missing after manifest v2 migration", table)
			}
		}
		columns := sqliteColumns(t, db, "extensions")
		for _, removed := range []string{"capabilities", "actions"} {
			if columns[removed] {
				t.Fatalf("extensions column %q remains after manifest v2 migration", removed)
			}
		}
		for _, added := range []string{"provides_json", "permissions_json"} {
			if !columns[added] {
				t.Fatalf("extensions column %q missing after manifest v2 migration", added)
			}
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

// Invariant: full replay, declarative schema, and bootstrap have identical
// structures and seed rows. Reuse the fresh/reopen suite's real replay.
func assertProductionMigrationSchemaEquivalence(t *testing.T, item productionMigrationStream, migrationDB *sql.DB) {
	t.Helper()
	ctx := migrationTestContext(t)
	if _, err := migrationDB.ExecContext(ctx, "DROP TABLE "+item.stream.VersionTable); err != nil {
		t.Fatalf("drop %s migration version table: %v", item.name, err)
	}
	schemaDB := openStreamTestDB(t, item.name+"-schema.db")
	executeDeclarativeSchema(t, schemaDB, item.schemaFS, item.declarativeSource)
	assertMigrationSchemaEquivalent(t, item.name, migrationDB, schemaDB, item.stream.VersionTable)

	bootstrapDB := openStreamTestDB(t, item.name+"-bootstrap.db")
	if err := store.Apply(ctx, bootstrapDB, item.stream); err != nil {
		t.Fatalf("Apply(%s bootstrap) error = %v", item.name, err)
	}
	assertMigrationSchemaEquivalent(
		t,
		item.name+" bootstrap",
		bootstrapDB,
		migrationDB,
		item.stream.VersionTable,
	)
	if got, want := normalizedSQLiteTableCounts(t, bootstrapDB, item.stream.VersionTable),
		normalizedSQLiteTableCounts(t, migrationDB, item.stream.VersionTable); got != want {
		t.Fatalf("%s bootstrap row counts = %q, want replay counts %q", item.name, got, want)
	}
}

func assertMigrationSchemaEquivalent(
	t *testing.T,
	streamName string,
	migrationDB *sql.DB,
	declarativeDB *sql.DB,
	versionTable string,
) {
	t.Helper()
	ctx := testutil.Context(t)
	migrationDriver, err := atlassqlite.Open(migrationDB)
	if err != nil {
		t.Fatalf("open %s migration schema inspector: %v", streamName, err)
	}
	declarativeDriver, err := atlassqlite.Open(declarativeDB)
	if err != nil {
		t.Fatalf("open %s declarative schema inspector: %v", streamName, err)
	}
	migrationRealm, err := migrationDriver.InspectRealm(ctx, nil)
	if err != nil {
		t.Fatalf("inspect %s migration schema: %v", streamName, err)
	}
	declarativeRealm, err := declarativeDriver.InspectRealm(ctx, nil)
	if err != nil {
		t.Fatalf("inspect %s declarative schema: %v", streamName, err)
	}
	removeSchemaTable(migrationRealm, versionTable)
	normalizeSQLiteAutoIndexes(migrationRealm)
	normalizeSQLiteAutoIndexes(declarativeRealm)
	changes, err := migrationDriver.RealmDiff(
		migrationRealm,
		declarativeRealm,
		atlasschema.DiffNormalized(),
	)
	if err != nil {
		t.Fatalf("diff %s migration and declarative schemas: %v", streamName, err)
	}
	if len(changes) != 0 {
		t.Fatalf(
			"%s migrations schema differs structurally from declarative schema\n--- migrations ---\n%s\n--- declarative ---\n%s",
			streamName,
			normalizedSQLiteSchema(t, migrationDB, versionTable),
			normalizedSQLiteSchema(t, declarativeDB, ""),
		)
	}

	gotNonAtlas := normalizedSQLiteObjects(t, migrationDB, "trigger", "view")
	wantNonAtlas := normalizedSQLiteObjects(t, declarativeDB, "trigger", "view")
	if gotNonAtlas != wantNonAtlas {
		t.Fatalf(
			"%s migration triggers/views differ from declarative schema\n--- migrations ---\n%s\n--- declarative ---\n%s",
			streamName,
			gotNonAtlas,
			wantNonAtlas,
		)
	}
}

func removeSchemaTable(realm *atlasschema.Realm, tableName string) {
	for _, schemaObject := range realm.Schemas {
		tables := schemaObject.Tables[:0]
		for _, table := range schemaObject.Tables {
			if table.Name != tableName {
				tables = append(tables, table)
			}
		}
		schemaObject.Tables = tables
	}
}

func normalizeSQLiteAutoIndexes(realm *atlasschema.Realm) {
	for _, schemaObject := range realm.Schemas {
		for _, table := range schemaObject.Tables {
			for _, index := range table.Indexes {
				if !strings.HasPrefix(index.Name, "sqlite_autoindex_") || sqliteIndexOrigin(index) != "u" {
					continue
				}
				parts := make([]string, 0, len(index.Parts)+1)
				parts = append(parts, table.Name)
				for _, part := range index.Parts {
					if part.C != nil {
						parts = append(parts, part.C.Name)
					}
				}
				if len(parts) > 1 {
					index.Name = strings.Join(parts, "_")
				}
			}
		}
	}
}

func sqliteIndexOrigin(index *atlasschema.Index) string {
	for _, attribute := range index.Attrs {
		if origin, ok := attribute.(*atlassqlite.IndexOrigin); ok {
			return origin.O
		}
	}
	return ""
}

func executeDeclarativeSchema(t *testing.T, db *sql.DB, schemaFS fs.FS, source string) {
	t.Helper()
	info, err := fs.Stat(schemaFS, source)
	if err != nil {
		t.Fatalf("stat declarative schema source %q: %v", source, err)
	}
	files := []string{source}
	if info.IsDir() {
		files = files[:0]
		entries, err := fs.ReadDir(schemaFS, source)
		if err != nil {
			t.Fatalf("read declarative schema directory %q: %v", source, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || path.Ext(entry.Name()) != ".sql" {
				continue
			}
			files = append(files, path.Join(source, entry.Name()))
		}
	}
	if len(files) == 0 {
		t.Fatalf("declarative schema source %q contains no SQL files", source)
	}
	for _, name := range files {
		contents, err := fs.ReadFile(schemaFS, name)
		if err != nil {
			t.Fatalf("read declarative schema file %q: %v", name, err)
		}
		if _, err := db.ExecContext(testutil.Context(t), string(contents)); err != nil {
			t.Fatalf("execute declarative schema file %q: %v", name, err)
		}
	}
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

func normalizedSQLiteSchema(t *testing.T, db *sql.DB, excludedVersionTable string) string {
	t.Helper()
	rows, err := db.QueryContext(testutil.Context(t), `SELECT type, name, sql FROM sqlite_master
		WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close sqlite_master rows: %v", err)
		}
	}()
	objects := make([]string, 0)
	for rows.Next() {
		var kind string
		var name string
		var statement string
		if err := rows.Scan(&kind, &name, &statement); err != nil {
			t.Fatalf("scan sqlite_master: %v", err)
		}
		if name == excludedVersionTable {
			continue
		}
		objects = append(objects, fmt.Sprintf("%s|%s|%s", kind, name, normalizeSchemaSQL(statement)))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite_master: %v", err)
	}
	return strings.Join(objects, "\n")
}

func normalizedSQLiteTableCounts(t *testing.T, db *sql.DB, excludedVersionTable string) string {
	t.Helper()
	rows, err := db.QueryContext(testutil.Context(t), `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> ? ORDER BY name`, excludedVersionTable)
	if err != nil {
		t.Fatalf("query sqlite table names: %v", err)
	}
	tableNames := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan sqlite table name: %v", err)
		}
		tableNames = append(tableNames, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite table names: %v", err)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close sqlite table names: %v", err)
	}
	counts := make([]string, 0, len(tableNames))
	for _, name := range tableNames {
		var count int
		quotedName := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		if err := db.QueryRowContext(testutil.Context(t), "SELECT COUNT(*) FROM "+quotedName).Scan(&count); err != nil {
			t.Fatalf("count rows in %s: %v", name, err)
		}
		counts = append(counts, fmt.Sprintf("%s=%d", name, count))
	}
	return strings.Join(counts, ",")
}

func normalizedSQLiteObjects(t *testing.T, db *sql.DB, objectTypes ...string) string {
	t.Helper()
	wanted := make(map[string]bool, len(objectTypes))
	for _, objectType := range objectTypes {
		wanted[objectType] = true
	}
	rows, err := db.QueryContext(testutil.Context(t), `SELECT type, name, sql FROM sqlite_master
		WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatalf("query sqlite_master objects: %v", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close sqlite_master object rows: %v", err)
		}
	}()
	objects := make([]string, 0)
	for rows.Next() {
		var kind string
		var name string
		var statement string
		if err := rows.Scan(&kind, &name, &statement); err != nil {
			t.Fatalf("scan sqlite_master object: %v", err)
		}
		if wanted[kind] {
			objects = append(objects, fmt.Sprintf("%s|%s|%s", kind, name, normalizeSchemaSQL(statement)))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate sqlite_master objects: %v", err)
	}
	return strings.Join(objects, "\n")
}

func sqliteIndexSQL(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var sqlText string
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?`,
		name,
	).Scan(&sqlText); err != nil {
		t.Fatalf("query index %s sql: %v", name, err)
	}
	return sqlText
}

func sqliteTableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`,
		table,
	).Scan(&exists); err != nil {
		t.Fatalf("query table %s existence: %v", table, err)
	}
	return exists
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

func sqliteColumns(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.QueryContext(testutil.Context(t), `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("query table %s columns: %v", table, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close table %s column rows: %v", table, err)
		}
	}()

	columns := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table %s column: %v", table, err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table %s columns: %v", table, err)
	}
	return columns
}

func normalizeSchemaSQL(statement string) string {
	normalized := strings.Join(strings.Fields(strings.ReplaceAll(statement, "`", "")), " ")
	normalized = strings.ReplaceAll(normalized, "( ", "(")
	return strings.ReplaceAll(normalized, " )", ")")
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

// Invariant: direct upgrades losslessly mark every legacy lineage/instance shape exactly once.
// Owner: global data migration; canonical suite: migration streams (UT-112).
func TestPermissionIntentMarkerMigration(t *testing.T) {
	// Prepare the real historical prefix once before parallel upgrades. Replaying it
	// per case contends on expensive schema rebuilds under the race detector.
	stream := globaldb.MigrationStream()
	prefixPath := filepath.Join(t.TempDir(), "permission-intent-prefix.db")
	prefixDB, err := sql.Open("sqlite", prefixPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := prefixDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.Apply(migrationTestContext(t), prefixDB, migrationPrefixStream(t, stream, 199)); err != nil {
		t.Fatal(err)
	}
	if err := prefixDB.Close(); err != nil {
		t.Fatal(err)
	}
	prefix, err := os.ReadFile(prefixPath)
	if err != nil {
		t.Fatal(err)
	}

	t.Parallel()
	// Invariant: v0.7.0 access survives both direct upgrades and an already-applied 00202.
	for _, prior := range []int{199, 202, 203} {
		t.Run(fmt.Sprintf("Should preserve pre-upgrade authority after migration %d", prior), func(t *testing.T) {
			t.Parallel()
			ctx := migrationTestContext(t)
			dbPath := filepath.Join(t.TempDir(), "permission-intent.db")
			if err := os.WriteFile(dbPath, prefix, 0o600); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})
			const nativePolicy = `{"tools":["compozy__session_list"],"skills":["review"],"workspace_paths":["/project"],"mcp_servers":[],"materialized_tools":true}`
			const legacyPolicy = `{"tools":["compozy__session_list"],"mcp_servers":["linear"]}`
			const authoredPolicy = `{"tools":["compozy__session_list"],"mcp_servers":["linear"],"materialized_mcp_servers":false}`
			const markedPolicy = `{"mcp_servers_mode":"list","tools_mode":"list","ancestor_mcp_ceiling":[],"tools":[],"mcp_servers":[]}`
			type sessionFixture struct {
				id, kind, typ, raw string
				archived           bool
			}
			fixtures := []sessionFixture{
				{"root", "", "user", legacyPolicy, false},
				{"same-second", "", "user", legacyPolicy, false},
				{"delegated-root", "", "system", legacyPolicy, false},
				{"delegated-child", "provenance", "user", legacyPolicy, false},
				{
					"ceiling-marked",
					"provenance",
					"user",
					`{"tools_mode":"inherit","mcp_servers_mode":"inherit","ancestor_mcp_ceiling":[],"tools":[],"mcp_servers":[]}`,
					false,
				},
				{"delegated-grandchild", "fork", "user", nativePolicy, true},
				{"depth-zero-root", "", "system", legacyPolicy, false},
				{"depth-zero-child", "provenance", "user", legacyPolicy, false},
				{"foreign-profile", "provenance", "user", legacyPolicy, false},
				{"materialized-root", "", "user", nativePolicy, false},
				{"fork", "fork", "user", nativePolicy, false},
				{"continue", "continue", "user", nativePolicy, false},
				{"provenance", "provenance", "user", `{"tools":[]}`, false},
				{"system-provenance", "provenance", "system", `{"tools":[]}`, false},
				{"recovery", "recovery", "system", nativePolicy, false},
				{"spawn", "spawn", "spawned", nativePolicy, false},
				{"coordinator-child", "spawn", "coordinator", nativePolicy, false},
				{"archived", "provenance", "user", authoredPolicy, true},
				{
					"materialized-mcp", "fork", "user",
					`{"mcp_servers":["linear"],"materialized_mcp_servers":true}`, false,
				},
				{"already-marked", "", "user", markedPolicy, false},
				{"authored-override", "", "user", authoredPolicy, false},
			}
			const foreignProfileID = "01FFFFFFFFFFFFFFFFFFFFFFFF"
			if _, err := db.ExecContext(ctx, `INSERT INTO profiles
			(id,name,color,emoji,created_at) VALUES (?, 'foreign', 'blue', 'F', '2026-11-01T00:00:00Z')`,
				foreignProfileID); err != nil {
				t.Fatal(err)
			}
			for _, fixture := range fixtures {
				var archived any
				if fixture.archived {
					archived = "2026-11-01T00:00:00Z"
				}
				profileID := store.DefaultProfileID
				if fixture.id == "foreign-profile" {
					profileID = foreignProfileID
				}
				if _, err := db.ExecContext(ctx, `INSERT INTO sessions
			(id,profile_id,agent_name,scope,workspace_id,state,session_type,lineage_kind,permission_policy_json,archived_at,created_at,updated_at)
			VALUES (?, ?,'coder','global','','stopped',?,?,?,?, '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`,
					fixture.id, profileID, fixture.typ, fixture.kind, fixture.raw, archived); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.ExecContext(
				ctx,
				`INSERT INTO session_creation_profiles (profile_ref, profile_json, created_at)
		VALUES ('authored-override', '{"allowed_tools":["compozy__session_list"]}', '2026-11-01T00:00:00Z');
		UPDATE sessions SET creation_profile_ref = 'authored-override' WHERE id = 'authored-override'`,
			); err != nil {
				t.Fatal(err)
			}
			for _, depth := range []int{0, 1} {
				if _, err := db.ExecContext(
					ctx,
					`INSERT INTO agent_instances
			(id,profile_id,agent_name,state,depth,permission_ceiling,created_by_kind,created_by_id,created_at,updated_at,archived_at)
			VALUES (?, ?,?,'paused',?,?,'human','operator','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z',?)`,
					fmt.Sprintf(
						"instance-%d",
						depth,
					),
					store.DefaultProfileID,
					fmt.Sprintf("coder-%d", depth),
					depth,
					authoredPolicy,
					[]any{nil, "2026-11-02T00:00:00Z"}[depth],
				); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.ExecContext(ctx, `
UPDATE sessions SET instance_id='instance-1' WHERE id='delegated-root';
UPDATE sessions SET parent_session_id='delegated-root' WHERE id IN ('delegated-child','foreign-profile','ceiling-marked');
UPDATE sessions SET parent_session_id='delegated-child' WHERE id='delegated-grandchild';
UPDATE sessions SET instance_id='instance-0' WHERE id='depth-zero-root';
UPDATE sessions SET parent_session_id='depth-zero-root' WHERE id='depth-zero-child';
UPDATE sessions SET created_at='2026-11-01T00:00:00.500Z' WHERE id='same-second'`); err != nil {
				t.Fatal(err)
			}
			if prior >= 202 {
				if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 202)); err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(
					ctx,
					`UPDATE goose_db_version_global SET tstamp='2026-11-01 00:00:00' WHERE version_id=202 AND is_applied=1`,
				); err != nil {
					t.Fatal(err)
				}
				if prior == 203 {
					if err := store.Apply(ctx, db, migrationPrefixStream(t, stream, 203)); err != nil {
						t.Fatal(err)
					}
				}
				const explicitPolicy = `{"mcp_servers_mode":"list","tools_mode":"list","tools":["compozy__session_list"],"mcp_servers":["linear"]}`
				for _, kind := range []string{"", "provenance"} {
					id := "new-head-" + kind
					policy := explicitPolicy
					if kind == "provenance" {
						policy = `{"tools_mode":"inherit","mcp_servers_mode":"inherit","tools":[],"mcp_servers":[]}`
					}
					if _, err := db.ExecContext(ctx, `INSERT INTO sessions
				(id,profile_id,agent_name,scope,workspace_id,state,session_type,lineage_kind,permission_policy_json,created_at,updated_at)
				SELECT ?,?,'coder','global','','stopped','user',?,?,datetime(tstamp,'+1 second'),datetime(tstamp,'+1 second')
				FROM goose_db_version_global WHERE version_id=202 AND is_applied=1`,
						id, store.DefaultProfileID, kind, policy); err != nil {
						t.Fatal(err)
					}
					if _, err := db.ExecContext(
						ctx,
						`UPDATE sessions SET parent_session_id='delegated-root' WHERE id=?`,
						id,
					); err != nil {
						t.Fatal(err)
					}
					fixtures = append(fixtures, sessionFixture{id, kind, "user", policy, false})
				}
			}
			// This fixture owns SQL migration intent; runtime telemetry relocation has its own suite.
			if err := store.Apply(ctx, db, stream); err != nil {
				t.Fatal(err)
			}
			if err := store.RequireCurrent(ctx, db, stream); err != nil {
				t.Fatalf("upgraded schema: %v", err)
			}
			before := map[string]string{}
			verify := func() {
				t.Helper()
				for _, fixture := range fixtures {
					var raw string
					if err := db.QueryRowContext(
						ctx, `SELECT permission_policy_json FROM sessions WHERE id=?`, fixture.id,
					).Scan(&raw); err != nil {
						t.Fatal(err)
					}
					original, err := store.DecodeSessionPermissionPolicy(fixture.raw)
					if err != nil {
						t.Fatal(err)
					}
					want := store.NormalizeSessionPermissionPolicy(original)
					if want.ToolsMode == "" {
						want.ToolsMode = store.PermissionInherit
						want.MCPServersMode = store.PermissionInherit
						if fixture.kind == "spawn" || fixture.typ == "spawned" || fixture.typ == "coordinator" {
							want.ToolsMode, want.MCPServersMode = store.PermissionList, store.PermissionList
						}
						if fixture.id == "authored-override" {
							want.ToolsMode = store.PermissionList
						}
					}
					if fixture.id == "same-second" && prior >= 202 {
						want.ToolsMode, want.MCPServersMode = store.PermissionList, store.PermissionList
					}
					if strings.HasPrefix(fixture.id, "delegated-") {
						want.ToolsMode, want.MCPServersMode = store.PermissionList, store.PermissionList
					}
					got, err := store.DecodeSessionPermissionPolicy(raw)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("%s: got=%+v want=%+v err=%v", fixture.id, got, want, err)
					}
					if previous, ok := before[fixture.id]; ok && raw != previous {
						t.Fatalf("non-idempotent session %s", fixture.id)
					}
					before[fixture.id] = raw
				}
				for _, depth := range []int{0, 1} {
					id := fmt.Sprintf("instance-%d", depth)
					var raw string
					if err := db.QueryRowContext(
						ctx, `SELECT permission_ceiling FROM agent_instances WHERE id=?`, id,
					).Scan(&raw); err != nil {
						t.Fatal(err)
					}
					original, err := store.DecodeSessionPermissionPolicy(authoredPolicy)
					if err != nil {
						t.Fatal(err)
					}
					got, err := store.DecodeSessionPermissionPolicy(raw)
					want := store.DecodeInstanceCeilingIntent(original, depth)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("%s: got=%+v want=%+v err=%v", id, got, want, err)
					}
					if previous, ok := before[id]; ok && raw != previous {
						t.Fatalf("non-idempotent instance %s", id)
					}
					before[id] = raw
				}
			}
			verify()
			migration, err := fs.ReadFile(globalschema.Files, "migrations/00204_repair_legacy_permission_intent.sql")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, string(migration)); err != nil {
				t.Fatal(err)
			}
			verify()
		})
	}
}

func TestPerfIndexMigrationsUpgradeFromPriorHeads(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should upgrade globaldb from 00252 to latest preserving rows and creating performance indexes",
		func(t *testing.T) {
			t.Parallel()
			ctx := migrationTestContext(t)
			db := openStreamTestDB(t, "global-perf-indexes.db")
			stream := globaldb.MigrationStream()
			// Bootstrap quickly, roll back only migration 00253's index DDL and version row to
			// reach the exact 00252 state without replaying 252 historical migrations under -race.
			if err := store.Apply(ctx, db, stream); err != nil {
				t.Fatalf("Apply(global bootstrap) error = %v", err)
			}
			if _, err := db.ExecContext(ctx, `
			DROP INDEX idx_tool_processes_extension;
			CREATE INDEX idx_tool_processes_extension ON tool_processes(extension_name);
			DROP INDEX idx_tool_processes_hook;
			CREATE INDEX idx_tool_processes_hook ON tool_processes(hook_name);
			DROP INDEX idx_tool_processes_terminal;
			CREATE INDEX idx_tool_processes_terminal ON tool_processes(terminal_id);
			DROP INDEX idx_tool_processes_tool_call;
			CREATE INDEX idx_tool_processes_tool_call ON tool_processes(tool_call_id);
			DROP INDEX idx_session_subagents_live;
			DROP INDEX idx_session_subagents_delivery_pending;
			DROP INDEX idx_session_input_queue_dispatching;
			DROP INDEX idx_session_input_queue_session_message;
			DROP INDEX idx_session_input_queue_human_turn;
			DROP INDEX idx_reply_watches_pending;
			DROP INDEX idx_reply_watches_target_pending;
			DROP INDEX idx_reply_watches_rearm;
			DROP INDEX idx_loop_executions_open;
			DROP INDEX idx_sessions_parent;
			CREATE INDEX idx_sessions_parent ON sessions(parent_session_id);
			DROP INDEX idx_sessions_failure_summary;
			DELETE FROM goose_db_version_global WHERE version_id >= 253;
		`); err != nil {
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
		assertSQLiteIntegrity(t, "telemetry perf index upgrade", db)
	})
}
