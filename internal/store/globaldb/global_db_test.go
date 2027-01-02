package globaldb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/extensionenv"
	"github.com/compozy/compozy/internal/heartbeat"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

func eventSummaryWithContent(summary EventSummary, content json.RawMessage) EventSummary {
	summary.SetContent(content)
	return summary
}

type SessionInfo = store.SessionInfo
type SessionStateUpdate = store.SessionStateUpdate
type SessionListQuery = store.SessionListQuery
type EventSummary = store.EventSummary
type EventSummaryQuery = store.EventSummaryQuery
type TokenStats = store.TokenStats
type TokenStatsUpdate = store.TokenStatsUpdate
type TokenStatsQuery = store.TokenStatsQuery
type PermissionLogEntry = store.PermissionLogEntry
type PermissionLogQuery = store.PermissionLogQuery

const GlobalDatabaseName = store.GlobalDatabaseName
const defaultSessionType = "user"

const globalDBExtensionProvenanceJSONKey = "provenance_json"
const sqliteDriverName = "sqlite"

var testGlobalDBCurrentSchemaSeedPath string
var testGlobalDBMigrationSeeds *globalMigrationSeedStore

func formatTimestamp(value time.Time) string {
	return store.FormatTimestamp(value)
}

func sqliteDSN(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func SessionMetaFile(sessionDir string) string {
	return store.SessionMetaFile(sessionDir)
}

func ReadSessionMeta(path string) (store.SessionMeta, error) {
	return store.ReadSessionMeta(path)
}

func TestMain(m *testing.M) {
	code := runGlobalDBTests(m)
	os.Exit(code)
}

func runGlobalDBTests(m *testing.M) (code int) {
	// Crash helpers reopen the parent's database and exit without running
	// defers. They never use the migration fixtures or the current schema seed.
	if os.Getenv(pendingInteractionCrashDBEnv) != "" {
		return m.Run()
	}
	dir, err := os.MkdirTemp("", "compozy-globaldb-current-schema-*")
	if err != nil {
		reportTestMainError("MkdirTemp(globaldb seed) error = %v", err)
		return 1
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			reportTestMainError("RemoveAll(globaldb seed) error = %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()

	ctx := context.Background()
	migrationSeeds := newGlobalMigrationSeedStore(dir)
	defer func() {
		if closeErr := migrationSeeds.close(); closeErr != nil {
			reportTestMainError("Close(globaldb migration seeds) error = %v", closeErr)
			if code == 0 {
				code = 1
			}
		}
	}()
	// Historical SQL prefixes remain migration fixtures built lazily on demand.
	// The current family is created by its production owner, including the cross-file identity.
	path := filepath.Join(dir, "current-"+GlobalDatabaseName)
	globalDB, err := OpenGlobalDB(ctx, path)
	if err != nil {
		reportTestMainError("OpenGlobalDB(globaldb seed) error = %v", err)
		return 1
	}
	if err := globalDB.Close(ctx); err != nil {
		reportTestMainError("Close(globaldb seed) error = %v", err)
		return 1
	}

	testGlobalDBCurrentSchemaSeedPath = path
	testGlobalDBMigrationSeeds = migrationSeeds
	return m.Run()
}

func reportTestMainError(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, format+"\n", args...); err != nil {
		panic(err)
	}
}

func TestOpenGlobalDBAppliesGlobalMigrationsAndEnablesWAL(t *testing.T) {
	t.Parallel()

	t.Run("Should reject unknown delivery check states and retain the prior state", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		_, sessionID := registerHeartbeatWorkspaceAndSession(t, db, "delivery-states", "delivery-origin")
		const save = `INSERT INTO turn_checks (origin_session_id, request_id, state, checked_turn_id, updated_at)
			VALUES (?, 'request', ?, 'turn', 1)
			ON CONFLICT(origin_session_id, request_id) DO UPDATE SET state=excluded.state`
		for _, state := range []string{
			"checking", "due", "queued", "unchecked", "blocked", "waiting", "done", "needs_you", "superseded",
		} {
			if _, err := db.DB().ExecContext(ctx, save, sessionID, state); err != nil {
				t.Fatalf("save state %q: %v", state, err)
			}
		}
		if _, err := db.DB().ExecContext(ctx, save, sessionID, "unknown"); err == nil {
			t.Fatal("unknown state was accepted")
		}
		var state string
		err := db.DB().QueryRowContext(ctx,
			"SELECT state FROM turn_checks WHERE origin_session_id=? AND request_id='request'", sessionID,
		).Scan(&state)
		if err != nil || state != "superseded" {
			t.Fatalf("state after rejected write = %q, error = %v", state, err)
		}
	})

	// Invariant: upgrading repairs only stale deleted-child activity and preserves delegated history on reopen.
	t.Run("Should keep request reads independent of an exhausted writer pool", func(t *testing.T) {
		t.Parallel()
		g := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, g, "read-isolation", t.TempDir())
		g.db.SetMaxOpenConns(1)
		conn, err := g.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		}()
		if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := conn.ExecContext(testutil.Context(t), "ROLLBACK"); err != nil {
				t.Error(err)
			}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		workspace, err := g.GetWorkspace(ctx, workspaceID)
		if err != nil || workspace.ID != workspaceID {
			t.Fatalf("workspace read while writer held: %+v, %v", workspace, err)
		}
		page, err := g.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, Limit: 30, Sort: sessionCatalogSortRecent,
		})
		if err != nil || len(page.Sessions) != 0 || page.Total != 0 {
			t.Fatalf("catalog read while writer held: %+v, %v", page, err)
		}
		if _, err := g.GetSessionHealth(ctx, "missing-session"); !errors.Is(err, heartbeat.ErrSessionHealthNotFound) {
			t.Fatalf("health read while writer held: %v", err)
		}
		if _, err := g.readDB.ExecContext(ctx, "DELETE FROM workspaces"); err == nil {
			t.Fatal("read pool allowed a mutation")
		}
	})

	t.Run("Should verify the permanent default profile without repairing invalid identity", func(t *testing.T) {
		t.Parallel()

		globalDB := openFreshTestGlobalDB(t)
		ctx := testutil.Context(t)
		if err := globalDB.VerifyDefaultProfile(ctx); err != nil {
			t.Fatalf("VerifyDefaultProfile() error = %v", err)
		}
		assertSQLInt64(
			ctx,
			t,
			globalDB.db,
			`SELECT COUNT(*) FROM sqlite_master
			 WHERE type = 'table' AND name = 'phase0_operator_home_context'`,
			0,
		)
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE profiles SET name = 'renamed-default' WHERE id = ?`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatalf("corrupt default profile fixture error = %v", err)
		}
		if err := globalDB.VerifyDefaultProfile(ctx); err == nil || !strings.Contains(
			err.Error(),
			"does not match the permanent identity",
		) {
			t.Fatalf("VerifyDefaultProfile(corrupt) error = %v, want permanent identity mismatch", err)
		}
		var name string
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT name FROM profiles WHERE id = ?`,
			store.DefaultProfileID,
		).Scan(&name); err != nil {
			t.Fatalf("read corrupt default profile error = %v", err)
		}
		if name != "renamed-default" {
			t.Fatalf("VerifyDefaultProfile() repaired name = %q, want verify-only state", name)
		}
	})

	for _, tc := range []struct {
		name  string
		query string
		want  string
	}{
		{name: "Should reject a missing permanent default profile", query: `DELETE FROM profiles WHERE id = ?`, want: "default profile seed is missing"},
		{name: "Should reject an archived permanent default profile", query: `UPDATE profiles SET state = 'archived', archived_at = '2026-10-28T12:00:00Z' WHERE id = ?`, want: "does not match the permanent identity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			globalDB := openFreshTestGlobalDB(t)
			if _, err := globalDB.db.ExecContext(ctx, tc.query, store.DefaultProfileID); err != nil {
				t.Fatalf("prepare invalid default profile: %v", err)
			}
			if err := globalDB.VerifyDefaultProfile(ctx); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("VerifyDefaultProfile() = %v, want %q", err, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		color string
		icon  sql.NullString
		emoji sql.NullString
	}{
		{name: "Should preserve customized default profile color", color: "#4cb782", icon: sql.NullString{String: "circle", Valid: true}},
		{name: "Should preserve customized default profile icon", color: "#8E8EB5", icon: sql.NullString{String: "apple", Valid: true}},
		{name: "Should preserve customized default profile color and icon", color: "#4cb782", icon: sql.NullString{String: "apple", Valid: true}},
		{name: "Should preserve customized default profile emoji", color: "#4cb782", emoji: sql.NullString{String: "🍎", Valid: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			globalDB := openGlobalDBForTest(t, path)
			if _, err := globalDB.db.ExecContext(ctx,
				`UPDATE profiles SET color = ?, icon = ?, emoji = ? WHERE id = ?`,
				tc.color, tc.icon, tc.emoji, store.DefaultProfileID,
			); err != nil {
				t.Fatalf("customize default profile: %v", err)
			}
			if err := globalDB.Close(ctx); err != nil {
				t.Fatalf("close customized database: %v", err)
			}
			reopened := openGlobalDBForTest(t, path)
			if err := reopened.VerifyDefaultProfile(ctx); err != nil {
				t.Fatalf("verify customized default profile after reopen: %v", err)
			}
			var color string
			var icon, emoji sql.NullString
			if err := reopened.db.QueryRowContext(ctx,
				`SELECT color, icon, emoji FROM profiles WHERE id = ?`, store.DefaultProfileID,
			).Scan(&color, &icon, &emoji); err != nil {
				t.Fatalf("read customized default profile: %v", err)
			}
			if color != tc.color || icon != tc.icon || emoji != tc.emoji {
				t.Fatalf(
					"presentation = (%q, %+v, %+v), want (%q, %+v, %+v)",
					color,
					icon,
					emoji,
					tc.color,
					tc.icon,
					tc.emoji,
				)
			}
		})
	}

	t.Run("Should apply the complete global migration stream before repository use", func(t *testing.T) {
		t.Parallel()

		globalDB := openFreshTestGlobalDB(t)

		assertTablesPresent(
			t,
			globalDB.db,
			globalMigrationVersionTable,
			"workspaces",
			"sessions",
			"session_pending_interactions",
			"event_summary_outbox",
			"telemetry_deleted_scopes",
			"telemetry_deleted_sessions",
			"token_stats",
			"permission_log",
			"extensions",
			"extension_dev_links",
			"config_apply_records",
			"scheduler_pause",
			"loop_executions",
			"loop_execution_terminal_commands",
			"worktrees",
			"worktree_status",
			"worktree_forge_status_legacy",
			"forge_pull_requests",
			"worktree_exit_ops",
			"credential_sources",
			"credential_admission",
			"credential_approval_keys",
			"credential_requests",
			"credential_grants",
			"credential_uses",
		)
		assertIndexesPresent(t, globalDB.db, "credential_approval_keys", "idx_credential_keys_slot")
		assertIndexesPresent(
			t,
			globalDB.db,
			"credential_requests",
			"idx_credential_requests_open",
			"idx_credential_requests_due",
			"idx_credential_requests_wake",
			"idx_credential_requests_session",
		)
		assertIndexesPresent(t, globalDB.db, "credential_grants", "idx_credential_grants_active")
		assertIndexesPresent(t, globalDB.db, "credential_uses", "idx_credential_uses_time")
		assertTableHasColumns(t, globalDB.db, "sessions", []string{
			"worktree_id",
			"notify_creator",
			"pending_permission_count",
			"pending_clarify_count",
			"pending_credential_count",
			"blocker_revision",
			"blocker_ack_revision",
			"attention_revision",
			"last_settled_revision",
			"last_seen_revision",
			"last_seen_at",
			"attention_changed_at",
		})
		assertTableHasColumns(t, globalDB.db, "session_pending_interactions", []string{
			"interaction_id",
			"session_id",
			"kind",
			"provider_request_id",
			"payload_json",
			"status",
			"resolution",
		})
		assertIndexesPresent(
			t,
			globalDB.db,
			"session_pending_interactions",
			"idx_session_pending_interactions_session_status",
			"uq_session_pending_interactions_active_provider_request",
		)
		assertTableHasColumns(t, globalDB.telemetry.DB(), "event_summaries", []string{"worktree_id"})
		assertTableHasColumns(t, globalDB.db, "extensions", []string{"format", "ingest_diagnostics_json"})
		assertTableHasColumns(
			t,
			globalDB.db,
			"extension_dev_links",
			[]string{"format", "ingest_diagnostics_json"},
		)
		assertTableHasColumns(t, globalDB.db, "extension_env_bindings", []string{"mcp_server", "header_name"})
		for _, table := range []string{"sessions", "loop_executions", "loop_runs"} {
			assertTableExcludesColumns(t, globalDB.db, table, []string{
				"network_spec_json",
				"network_mode",
				"network_channel",
				"network_source",
			})
		}
		assertTableExcludesColumns(t, globalDB.db, "sessions", []string{"channel"})
		assertTableExcludesColumns(t, globalDB.db, "loop_executions", []string{"coordination_channel_id"})
		assertTableHasColumns(t, globalDB.telemetry.DB(), "event_summaries", []string{
			"provider",
			"outcome",
		})
		assertTableHasColumns(t, globalDB.db, "model_catalog_rows", []string{
			"cost_cache_read_per_million",
			"cost_cache_write_per_million",
			"cost_reasoning_per_million",
		})
		for _, absent := range []string{"schema_migrations", "memory_events", "goose_db_version_memory", "worktree_forge_status"} {
			exists, err := tableExists(testutil.Context(t), globalDB.db, absent)
			if err != nil {
				t.Fatalf("tableExists(%q) error = %v", absent, err)
			}
			if exists {
				t.Fatalf("global stream unexpectedly owns table %q", absent)
			}
		}
		assertTableColumns(t, globalDB.db, "config_apply_records", []string{
			"id",
			"desired_config_hash",
			"active_config_hash",
			"generation",
			"actor",
			"write_target",
			"write_path",
			"diff_class",
			"status",
			"diagnostic_json",
			"created_at",
			"applied_at",
			"updated_at",
		})
		assertIndexesPresent(
			t,
			globalDB.db,
			"config_apply_records",
			"idx_config_apply_records_desired",
			"idx_config_apply_records_active",
			"idx_config_apply_records_generation",
			"idx_config_apply_records_actor",
			"idx_config_apply_records_status",
		)
		assertTableColumns(t, globalDB.db, "loop_execution_terminal_commands", []string{
			"command_id",
			"execution_id",
			"loop_run_id",
			"workspace_id",
			"kind",
			"phase",
			"source_status",
			"source_session_id",
			"source_claim_token_hash",
			"source_lease_until",
			"intent_json",
			"actor_json",
			"command_at",
			"admitted_at",
			"updated_at",
		})
		assertIndexesPresent(
			t,
			globalDB.db,
			"loop_execution_terminal_commands",
			"idx_loop_execution_terminal_commands_phase",
		)
		var terminalGuardCount int
		if err := globalDB.db.QueryRowContext(
			testutil.Context(t),
			`SELECT COUNT(*) FROM sqlite_master
			 WHERE type = 'trigger'
			   AND name IN (
				   'trg_loop_executions_terminal_command_guard',
				   'trg_loop_executions_terminal_command_delete_guard',
				   'trg_loop_runs_terminal_command_delete_guard'
			   )`,
		).Scan(&terminalGuardCount); err != nil {
			t.Fatalf("query terminal command guard trigger error = %v", err)
		}
		if terminalGuardCount != 3 {
			t.Fatalf("terminal command guard trigger count = %d, want 3", terminalGuardCount)
		}
		assertJournalModeWAL(t, globalDB.db)
		assertSynchronousNormal(t, globalDB.db)
		status, err := store.Status(testutil.Context(t), globalDB.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(global) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		workspaces, err := globalDB.ListWorkspaces(testutil.Context(t))
		if err != nil {
			t.Fatalf("ListWorkspaces() error = %v", err)
		}
		if len(workspaces) != 0 {
			t.Fatalf("ListWorkspaces() = %#v, want empty fresh repository", workspaces)
		}
	})
}

func TestGlobalDBRepositoryComposition(t *testing.T) {
	t.Run("Should expose unique repository methods without lifecycle ownership", func(t *testing.T) {
		t.Parallel()

		facadeType := reflect.TypeFor[GlobalDB]()
		methodOwners := make(map[string]string)
		repositoryCount := 0
		for field := range facadeType.Fields() {
			if !isRepositoryField(field) {
				continue
			}
			repositoryCount++
			repositoryType := field.Type
			for method := range repositoryType.Methods() {
				if method.Name == "Close" || method.Name == "Path" || method.Name == "Checkpoint" {
					t.Fatalf("repository %s owns facade lifecycle method %s", field.Name, method.Name)
				}
				if owner, exists := methodOwners[method.Name]; exists {
					t.Fatalf("repository method %s is ambiguous between %s and %s", method.Name, owner, field.Name)
				}
				methodOwners[method.Name] = field.Name
			}
		}
		if repositoryCount == 0 {
			t.Fatal("repository reflection found no embedded repositories")
		}
	})

	t.Run("Should initialize every embedded repository after open", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		facadeType := reflect.TypeFor[GlobalDB]()
		facadeValue := reflect.ValueOf(globalDB).Elem()
		for field := range facadeType.Fields() {
			if !isRepositoryField(field) {
				continue
			}
			if facadeValue.FieldByIndex(field.Index).IsNil() {
				t.Fatalf("embedded repository %s is nil after OpenGlobalDB", field.Name)
			}
		}
	})
}

func isRepositoryField(field reflect.StructField) bool {
	return field.Anonymous &&
		field.Type.Kind() == reflect.Pointer &&
		strings.HasSuffix(field.Type.Elem().Name(), "Repo")
}

func TestOpenGlobalDBReopenPreservesRowsAndStatus(t *testing.T) {
	t.Parallel()

	// Invariant: closing preserves committed rows without waiting for an external reader's snapshot.
	t.Run("Should close with a retained reader and preserve committed metadata across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		globalDB := openTestGlobalDB(t)
		const key = "close.snapshot"
		if err := globalDB.SetAppMetadata(ctx, key, "before"); err != nil {
			t.Fatal(err)
		}
		externalDB, err := sql.Open(sqliteDriverName, sqliteDSN(globalDB.Path()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := externalDB.Close(); err != nil {
				t.Error(err)
			}
		})
		reader, err := externalDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
				t.Error(err)
			}
		})
		var snapshot string
		if err := reader.QueryRowContext(ctx, "SELECT value FROM app_metadata WHERE key = ?", key).
			Scan(&snapshot); err != nil || snapshot != "before" {
			t.Fatalf("initial reader snapshot = %q, error = %v, want before", snapshot, err)
		}
		if err := globalDB.SetAppMetadata(ctx, key, "after"); err != nil {
			t.Fatal(err)
		}
		closeCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := globalDB.Close(closeCtx); err != nil {
			t.Fatalf("Close with retained reader error = %v", err)
		}
		if err := reader.QueryRowContext(ctx, "SELECT value FROM app_metadata WHERE key = ?", key).
			Scan(&snapshot); err != nil || snapshot != "before" {
			t.Fatalf("retained reader snapshot = %q, error = %v, want before", snapshot, err)
		}
		if err := reader.Rollback(); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, globalDB.Path())
		value, found, err := reopened.GetAppMetadata(ctx, key)
		if err != nil || !found || value != "after" {
			t.Fatalf("metadata after reopen = %q, found = %t, error = %v, want after", value, found, err)
		}
	})

	t.Run("Should preserve rows and migration status across reopen", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		// Fresh migration replay has its own open/migration suite. This case
		// owns row/status preservation on reopen and starts from the template.
		copyCurrentSchemaGlobalDBSeed(t, path)
		first, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		firstStatus, err := store.Status(ctx, first.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(first) error = %v", err)
		}
		root := t.TempDir()
		workspace := compozyworkspace.Workspace{
			ID:        "ws-reopen",
			RootDir:   root,
			Name:      "reopen",
			CreatedAt: time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC),
		}
		if err := first.InsertWorkspace(ctx, workspace); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		worktree := worktreepkg.Worktree{
			ID: "wt-reopen", WorkspaceID: workspace.ID, Name: "reopen-worktree",
			Branch: "feature/reopen", Path: filepath.Join(t.TempDir(), "reopen-worktree"),
			State: worktreepkg.StateReady, Origin: worktreepkg.OriginManual, SetupState: worktreepkg.SetupNone,
			ProfileID: store.DefaultProfileID,
			CreatedAt: workspace.CreatedAt, UpdatedAt: workspace.UpdatedAt,
		}
		if err := first.Worktrees.Insert(ctx, worktree); err != nil {
			t.Fatalf("Worktrees.Insert() error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(second) error = %v", err)
			}
		})
		secondStatus, err := store.Status(ctx, second.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(second) error = %v", err)
		}
		if secondStatus != firstStatus {
			t.Fatalf("Status(second) = %#v, want unchanged %#v", secondStatus, firstStatus)
		}
		loaded, err := second.GetWorkspace(ctx, workspace.ID)
		if err != nil {
			t.Fatalf("GetWorkspace(after reopen) error = %v", err)
		}
		if loaded.ID != workspace.ID || loaded.RootDir != workspace.RootDir || loaded.Name != workspace.Name {
			t.Fatalf("GetWorkspace(after reopen) = %#v, want %#v", loaded, workspace)
		}
		loadedWorktree, err := second.Worktrees.Get(ctx, workspace.ID, worktree.ID)
		if err != nil {
			t.Fatalf("Worktrees.Get(after reopen) error = %v", err)
		}
		if loadedWorktree.ID != worktree.ID || loadedWorktree.Path != worktree.Path ||
			loadedWorktree.State != worktreepkg.StateReady {
			t.Fatalf("Worktrees.Get(after reopen) = %#v, want %#v", loadedWorktree, worktree)
		}
	})
}

const phase0FixtureTime = "2026-08-21T12:00:00Z"

func assertSQLInt64(ctx context.Context, t *testing.T, db *sql.DB, query string, want int64) {
	t.Helper()

	var got int64
	if err := db.QueryRowContext(ctx, query).Scan(&got); err != nil {
		t.Fatalf("query %q error = %v", query, err)
	}
	if got != want {
		t.Fatalf("query %q = %d, want %d", query, got, want)
	}
}

func assertNoForeignKeyViolations(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("query foreign_key_check error = %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Errorf("close foreign_key_check rows error = %v", closeErr)
		}
	}()
	if !rows.Next() {
		return
	}
	var table, parent string
	var rowID sql.NullInt64
	var foreignKeyID int
	if err := rows.Scan(&table, &rowID, &parent, &foreignKeyID); err != nil {
		t.Fatalf("scan foreign_key_check result error = %v", err)
	}
	t.Fatalf("foreign_key_check violation: table=%q row_id=%v parent=%q foreign_key_id=%d",
		table, rowID, parent, foreignKeyID)
}

func assertCompleteMigrationStream(t *testing.T, status store.StreamStatus, stream store.MigrationStream) {
	t.Helper()

	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		t.Fatalf("read %s migration directory: %v", stream.Name, err)
	}
	wantVersion := int64(0)
	wantAppliedCount := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".sql" {
			continue
		}
		separator := strings.IndexByte(entry.Name(), '_')
		if separator <= 0 {
			t.Fatalf("%s migration filename %q has no version prefix", stream.Name, entry.Name())
		}
		version, err := strconv.ParseInt(entry.Name()[:separator], 10, 64)
		if err != nil {
			t.Fatalf("parse %s migration version: %v", stream.Name, err)
		}
		wantVersion = max(wantVersion, version)
		wantAppliedCount++
	}
	if status.Version != wantVersion || status.AppliedCount != wantAppliedCount {
		t.Fatalf(
			"Status(%s) = %#v, want version %d with %d applied migrations",
			stream.Name,
			status,
			wantVersion,
			wantAppliedCount,
		)
	}
}

func TestOpenGlobalDBRefusesLegacyDatabaseWithoutMutation(t *testing.T) {
	t.Run("Should return ErrLegacyDatabase without changing the database file", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		legacy, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open(legacy) error = %v", err)
		}
		if _, err := legacy.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		checksum TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
			t.Fatalf("create legacy schema_migrations error = %v", err)
		}
		if _, err := legacy.ExecContext(ctx, `WITH RECURSIVE versions(version) AS (
		SELECT 1 UNION ALL SELECT version + 1 FROM versions WHERE version < 61
	) INSERT INTO schema_migrations (version, name, checksum, applied_at)
	SELECT version,
		CASE WHEN version = 1 THEN 'create_global_schema' ELSE printf('legacy_%02d', version) END,
		printf('checksum-%02d', version),
		'2026-07-10T00:00:00Z'
	FROM versions`); err != nil {
			t.Fatalf("seed legacy schema_migrations error = %v", err)
		}
		if err := legacy.Close(); err != nil {
			t.Fatalf("Close(legacy) error = %v", err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(before) error = %v", err)
		}

		_, openErr := OpenGlobalDB(ctx, path)
		if !errors.Is(openErr, store.ErrLegacyDatabase) {
			t.Fatalf("OpenGlobalDB(legacy) error = %v, want ErrLegacyDatabase", openErr)
		}
		canonicalPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatalf("EvalSymlinks(legacy path) error = %v", err)
		}
		if !strings.Contains(openErr.Error(), canonicalPath) ||
			!strings.Contains(openErr.Error(), "complete COMPOZY_HOME or workspace .compozy directory") {
			t.Fatalf("OpenGlobalDB(legacy) error = %q, want path and whole-family remediation", openErr)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(after) error = %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Fatal("legacy database bytes changed after refused open")
		}
	})
}

func TestSweepObservabilityDeletesOnlyRowsOlderThanCutoff(t *testing.T) {
	t.Parallel()

	t.Run("Should finish multiple retention batches and preserve the cutoff across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		cutoff := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
		const expiredCount = 1025
		summaries := make([]EventSummary, 0, expiredCount+2)
		for i := range expiredCount {
			summaries = append(summaries, EventSummary{
				ProfileID: store.DefaultProfileID, ID: fmt.Sprintf("expired-%04d", i),
				Type: "settings.changed", Timestamp: cutoff.Add(-time.Nanosecond),
			})
		}
		for _, entry := range []struct {
			id string
			at time.Time
		}{
			{id: "boundary", at: cutoff},
			{id: "fresh", at: cutoff.Add(time.Nanosecond)},
		} {
			summaries = append(summaries, EventSummary{
				ProfileID: store.DefaultProfileID, ID: entry.id, Type: "settings.changed", Timestamp: entry.at,
			})
		}
		if err := db.WriteEventSummaries(ctx, summaries); err != nil {
			t.Fatal(err)
		}
		result, err := db.SweepObservability(ctx, cutoff)
		if err != nil || result.DeletedEventSummaries != expiredCount {
			t.Fatalf("sweep = %#v, %v, want %d expired summaries", result, err, expiredCount)
		}
		path := db.Path()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db = openGlobalDBForTest(t, path)
		remaining, err := db.ListEventSummaries(ctx, EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(remaining) != 2 || !slices.ContainsFunc(remaining, func(summary EventSummary) bool {
			return summary.ID == "boundary" && summary.Timestamp.Equal(cutoff)
		}) || !slices.ContainsFunc(remaining, func(summary EventSummary) bool {
			return summary.ID == "fresh" && summary.Timestamp.Equal(cutoff.Add(time.Nanosecond))
		}) {
			t.Fatalf("remaining summaries = %#v, want only the boundary and fresh summaries", remaining)
		}
		result, err = db.SweepObservability(ctx, cutoff)
		if err != nil || result.DeletedEventSummaries != 0 {
			t.Fatalf("repeated sweep = %#v, %v, want no expired summaries", result, err)
		}
	})

	t.Run("Should avoid waiting for the writer when no observability rows have expired", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		writer, err := db.DB().Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		})
		// Initialize the second reader before measuring contention, including under the race detector.
		if _, err := db.SweepObservability(ctx, time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		sweepCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		result, sweepErr := db.SweepObservability(sweepCtx, time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC))
		if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if sweepErr != nil || result.DeletedEventSummaries != 0 || result.DeletedTokenStats != 0 ||
			result.DeletedPermissionLogs != 0 || result.DeletedTokenUsageDaily != 0 {
			t.Fatalf("empty sweep = %#v, %v", result, sweepErr)
		}
	})

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-retention")

	cutoff := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
	old := cutoff.Add(-time.Nanosecond)
	boundary := cutoff
	fresh := cutoff.Add(time.Nanosecond)

	for _, event := range []EventSummary{
		{ProfileID: store.DefaultProfileID, ID: "sum-old", SessionID: "sess-retention", Type: "agent_message", AgentName: "coder", Timestamp: old},
		{ProfileID: store.DefaultProfileID, ID: "sum-boundary", SessionID: "sess-retention", Type: "agent_message", AgentName: "coder", Timestamp: boundary},
		{ProfileID: store.DefaultProfileID, ID: "sum-fresh", SessionID: "sess-retention", Type: "agent_message", AgentName: "coder", Timestamp: fresh},
	} {
		if err := globalDB.WriteEventSummary(ctx, event); err != nil {
			t.Fatalf("WriteEventSummary(%q) error = %v", event.ID, err)
		}
	}

	for _, update := range []TokenStatsUpdate{
		{SessionID: "sess-retention", AgentName: "coder-old", CostStatus: "unknown", CostSource: "none", Turns: 1, UpdatedAt: old},
		{SessionID: "sess-retention", AgentName: "coder-boundary", CostStatus: "unknown", CostSource: "none", Turns: 1, UpdatedAt: boundary},
		{SessionID: "sess-retention", AgentName: "coder-fresh", CostStatus: "unknown", CostSource: "none", Turns: 1, UpdatedAt: fresh},
	} {
		if err := globalDB.UpdateTokenStats(ctx, update); err != nil {
			t.Fatalf("UpdateTokenStats(%q) error = %v", update.AgentName, err)
		}
	}

	for _, entry := range []PermissionLogEntry{
		{
			ID: "perm-old", SessionID: "sess-retention", AgentName: "coder", Action: "fs/read",
			Resource: "old.md", Decision: "allow", PolicyUsed: "approve-all", Timestamp: old,
		},
		{
			ID: "perm-boundary", SessionID: "sess-retention", AgentName: "coder", Action: "fs/read",
			Resource: "boundary.md", Decision: "allow", PolicyUsed: "approve-all", Timestamp: boundary,
		},
		{
			ID: "perm-fresh", SessionID: "sess-retention", AgentName: "coder", Action: "fs/read",
			Resource: "fresh.md", Decision: "allow", PolicyUsed: "approve-all", Timestamp: fresh,
		},
	} {
		if err := globalDB.WritePermissionLog(ctx, entry); err != nil {
			t.Fatalf("WritePermissionLog(%q) error = %v", entry.ID, err)
		}
	}

	result, err := globalDB.SweepObservability(ctx, cutoff)
	if err != nil {
		t.Fatalf("SweepObservability() error = %v", err)
	}
	if result.DeletedEventSummaries != 1 || result.DeletedTokenStats != 1 || result.DeletedPermissionLogs != 1 {
		t.Fatalf("SweepObservability() = %#v, want one deleted row per observe table", result)
	}
	if !result.CutoffAt.Equal(cutoff) {
		t.Fatalf("SweepObservability().CutoffAt = %s, want %s", result.CutoffAt, cutoff)
	}

	assertEventSummaryIDs(t, globalDB, []string{"sum-boundary", "sum-fresh"})
	assertTokenStatAgents(t, globalDB, []string{"coder-boundary", "coder-fresh"})
	assertPermissionLogIDs(t, globalDB, []string{"perm-boundary", "perm-fresh"})
}

// Invariant: a freshly migrated extension schema retains its exact shape on reopen.
// Owner: global database integration; canonical suite: extension schema lifecycle.
func TestOpenGlobalDBExtensionsSchemaIsIdempotent(t *testing.T) {
	t.Run("Should create the extension schema and preserve it across reopen", func(t *testing.T) {
		t.Parallel()

		first := openFreshTestGlobalDB(t)
		assertExtensionTableColumns(t, first)
		dbPath := first.Path()
		if err := first.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}
		second, err := OpenGlobalDB(testutil.Context(t), dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(second) error = %v", err)
			}
		})
		assertExtensionTableColumns(t, second)
	})
}

func assertExtensionTableColumns(t *testing.T, globalDB *GlobalDB) {
	t.Helper()

	assertTableColumns(t, globalDB.db, "extensions", []string{
		"name",
		"version",
		"source",
		"manifest_path",
		"format",
		"ingest_diagnostics_json",
		"installed_at",
		"provides_json",
		"permissions_json",
		"checksum",
		"lifecycle_token",
		"installation_token",
		"registry_slug",
		"registry_name",
		"remote_version",
		globalDBExtensionProvenanceJSONKey,
	})
	assertTableColumns(t, globalDB.db, "extension_profile_enablement", []string{
		"extension_name",
		"profile_id",
		"enabled",
		"lifecycle_token",
		"supervisor_failure_json",
	})
	assertTableColumns(t, globalDB.db, "extension_profile_lifecycle", []string{
		"extension_name",
		"profile_id",
		"lifecycle_token",
	})
	assertTableColumns(t, globalDB.db, "extension_dev_links", []string{
		"extension_name",
		"workspace_id",
		"origin_path",
		"bundle_generation",
		"linked_at",
		"format",
		"ingest_diagnostics_json",
	})
	assertTableColumns(t, globalDB.db, "extension_env_bindings", []string{
		"extension_name",
		"profile_id",
		"workspace_id",
		"env_name",
		"secret_ref",
		"input_id",
		"active",
		"mcp_server",
		"header_name",
		"kind",
		"created_at",
		"updated_at",
	})
	assertTableColumns(t, globalDB.db, "extension_builtin_tombstones", []string{
		"name",
		"removed_at",
		"removed_by",
	})
}

func TestRepositoryCheckReady(t *testing.T) {
	t.Run("Should accept a valid repository and reject a nil context", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		nilContext := func() context.Context { return nil }
		if err := globalDB.SessionRepo.checkReady(nilContext(), "list sessions"); err == nil {
			t.Fatal("checkReady(nil context) error = nil, want non-nil")
		}
		if err := globalDB.SessionRepo.checkReady(testutil.Context(t), "list sessions"); err != nil {
			t.Fatalf("checkReady(valid) error = %v", err)
		}
	})

	t.Run("Should reject a repository after its database closes", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if err := globalDB.SessionRepo.checkReady(
			testutil.Context(t),
			"list sessions",
		); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("checkReady(after close) error = %v, want ErrClosed", err)
		}
	})
}

func TestGlobalDBRegisterUpdateAndListSessions(t *testing.T) {
	t.Run("Should report pool saturation when the session read deadline expires", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		db.readDB.SetMaxOpenConns(1)
		conn, err := db.readDB.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		})
		const id = "private-session-id"
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err = db.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, ID: id, Limit: 1,
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("ListSessions() error = %v, want deadline exceeded", err)
		}
		message := err.Error()
		for _, field := range []string{"pool_max=1", "pool_in_use_start=1", "budget=", "by_id=true"} {
			if !strings.Contains(message, field) {
				t.Errorf("ListSessions() error = %q, want %q", message, field)
			}
		}
		if strings.Contains(message, id) {
			t.Fatalf("ListSessions() error exposed the query ID: %q", message)
		}
	})

	t.Run("Should retain a retired spec binding until the session leads a swarm", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "legacy-spec", t.TempDir())
		info := sessionInfoForWorkspaceStateIndexTest("old-lead", ws, "stopped", time.Now().UTC())
		info.Annotation = &store.SessionAnnotation{
			Namespace: "spec-cycle",
			Key:       "spec",
			Kind:      "lead",
			Name:      "conductor",
		}
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
		rows, err := db.SessionAnnotationsByIDs(ctx, []string{info.ID})
		if err != nil || rows[info.ID].Annotation != *info.Annotation {
			t.Fatalf("old binding = %+v, %v", rows, err)
		}
		update := store.SessionAnnotationUpdate{
			SessionID:   info.ID,
			WorkspaceID: ws,
			ProfileID:   store.DefaultProfileID,
			Namespace:   "swarm",
			Annotation:  &store.SessionAnnotation{Namespace: "swarm", Key: "sw_example", Kind: "lead", Name: "lead"},
		}
		if err := db.CompareAndSetSessionAnnotation(ctx, update); err != nil {
			t.Fatal(err)
		}
		if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationConflict) {
			t.Fatalf("second claim = %v", err)
		}
		info.ID = "old-builder"
		info.Annotation.Kind = "builder"
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
		update.SessionID = info.ID
		if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationConflict) {
			t.Fatalf("claim builder binding = %v", err)
		}
	})
	t.Run("Should atomically store and filter workspace-scoped annotations", func(t *testing.T) {
		t.Parallel()
		testSessionAnnotationStore(t)
	})

	t.Run("Should retain Global sessions without exposing them in project listings", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "project", t.TempDir())
		createdAt := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
		for _, entry := range []struct{ id, workspaceID string }{
			{id: "sess-global-retained"},
			{id: "sess-project-retained", workspaceID: workspaceID},
		} {
			if err := globalDB.RegisterSession(ctx, new(SessionInfo{
				ID: entry.id, WorkspaceID: entry.workspaceID, ProfileID: store.DefaultProfileID,
				AgentName: "general", Provider: "codex", RuntimeStatus: store.SessionRuntimeUnbound,
				State: "stopped", CreatedAt: createdAt, UpdatedAt: createdAt,
			})); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", entry.id, err)
			}
		}
		path := globalDB.Path()
		if err := globalDB.Close(ctx); err != nil {
			t.Fatalf("Close(before Global session reopen) error = %v", err)
		}
		globalDB = openGlobalDBForTest(t, path)
		sessions, err := globalDB.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil {
			t.Fatalf("ListSessions(Global) error = %v", err)
		}
		if len(sessions) != 2 || !slices.ContainsFunc(sessions, func(info SessionInfo) bool {
			return info.ID == "sess-global-retained" && info.WorkspaceID == "" &&
				info.ProfileID == store.DefaultProfileID
		}) {
			t.Fatalf("Global sessions = %#v, want the retained unscoped session and project session", sessions)
		}
		projectSessions, err := globalDB.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspaceID,
		})
		if err != nil {
			t.Fatalf("ListSessions(project) error = %v", err)
		}
		if len(projectSessions) != 1 || projectSessions[0].ID != "sess-project-retained" {
			t.Fatalf("project sessions = %#v, want only the project-owned session", projectSessions)
		}
	})

	t.Run("Should persist recovery state and preserve workspace-scoped listing", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		createdAt := time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"sess-global-workspace",
			filepath.Join(t.TempDir(), "workspace-global"),
		)
		session := SessionInfo{
			ProfileID:         store.DefaultProfileID,
			ID:                "sess-global",
			Name:              "Alpha",
			AgentName:         "coder",
			Provider:          "claude",
			Model:             "claude-opus-4",
			ReasoningEffort:   "high",
			Speed:             speedpkg.SpeedFast,
			SpeedResolution:   &speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
			RuntimeStatus:     store.SessionRuntimeRecovering,
			RuntimeTransition: store.SessionRuntimeTransitionAutomaticRecovery,
			RuntimeGeneration: 3,
			SessionRuntimeDetails: &store.SessionRuntimeDetails{
				RuntimeRecovery: &store.SessionRuntimeRecovery{
					Attempt:       1,
					MaxAttempts:   3,
					Generation:    4,
					StartedAt:     createdAt,
					LastAttemptAt: createdAt.Add(time.Second),
				},
			},
			SelectedRuntime: &store.SessionRuntimeSelection{
				Provider:        "claude",
				Model:           "claude-fable-5",
				ReasoningEffort: "max",
				Speed:           speedpkg.SpeedFast,
			},
			RuntimeSelectionRevision: 4,
			WorkspaceID:              workspaceID,
			SessionType:              "dream",
			State:                    "active",
			CreatedAt:                createdAt,
			UpdatedAt:                createdAt,
		}

		if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}
		databasePath := globalDB.Path()
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(before recovery reopen) error = %v", err)
		}
		globalDB = openGlobalDBForTest(t, databasePath)

		registered, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			ID:        session.ID,
		})
		if err != nil {
			t.Fatalf("ListSessions(registered recovery) error = %v", err)
		}
		if len(registered) != 1 {
			t.Fatalf("ListSessions(registered recovery) = %#v, want one session", registered)
		}
		registeredRecovery := registered[0].RuntimeRecoveryValue()
		if registered[0].RuntimeGeneration != 3 ||
			registeredRecovery == nil || registeredRecovery.Generation != 4 {
			t.Fatalf("ListSessions(registered recovery) = %#v, want durable generation 3 recovering into 4", registered)
		}

		acpSessionID := "acp-123"
		if err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
			ID:                session.ID,
			State:             "stopped",
			ACPSessionID:      &acpSessionID,
			RuntimeSet:        true,
			Provider:          "codex",
			Model:             "gpt-5.6",
			ReasoningEffort:   "medium",
			Speed:             speedpkg.SpeedNormal,
			RuntimeStatus:     store.SessionRuntimeReady,
			RuntimeTransition: store.SessionRuntimeTransitionProcessReplacement,
			RuntimeGeneration: 4,
			UpdatedAt:         createdAt.Add(2 * time.Minute),
		}); err != nil {
			t.Fatalf("UpdateSessionState() error = %v", err)
		}

		foreignWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"sess-global-foreign-workspace",
			filepath.Join(t.TempDir(), "workspace-global-foreign"),
		)
		if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:         store.DefaultProfileID,
			ID:                "sess-global-foreign",
			AgentName:         "coder",
			Provider:          "foreign-provider",
			Model:             "foreign-model",
			RuntimeStatus:     store.SessionRuntimeReady,
			RuntimeTransition: store.SessionRuntimeTransitionInitialBind,
			WorkspaceID:       foreignWorkspaceID,
			State:             "stopped",
			CreatedAt:         createdAt,
			UpdatedAt:         createdAt,
		})); err != nil {
			t.Fatalf("RegisterSession(foreign) error = %v", err)
		}

		sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			State:       "stopped",
			WorkspaceID: workspaceID,
		})
		if err != nil {
			t.Fatalf("ListSessions() error = %v", err)
		}
		if got, want := len(sessions), 1; got != want {
			t.Fatalf("len(sessions) = %d, want %d", got, want)
		}
		if sessions[0].State != "stopped" {
			t.Fatalf("sessions[0].State = %q, want stopped", sessions[0].State)
		}
		if sessions[0].SessionType != "dream" {
			t.Fatalf("sessions[0].SessionType = %q, want dream", sessions[0].SessionType)
		}
		if sessions[0].WorkspaceID != workspaceID {
			t.Fatalf("sessions[0].WorkspaceID = %q, want %q", sessions[0].WorkspaceID, workspaceID)
		}
		if sessions[0].Provider != "codex" {
			t.Fatalf("sessions[0].Provider = %q, want codex", sessions[0].Provider)
		}
		sessionRecovery := sessions[0].RuntimeRecoveryValue()
		if sessions[0].RuntimeGeneration != 4 || sessionRecovery != nil {
			t.Fatalf(
				"session runtime after recovery = generation %d, recovery %#v; want generation 4 without recovery",
				sessions[0].RuntimeGeneration,
				sessionRecovery,
			)
		}
		if sessions[0].Model != "gpt-5.6" || sessions[0].ReasoningEffort != "medium" ||
			sessions[0].Speed != speedpkg.SpeedNormal || sessions[0].SpeedResolution != nil ||
			sessions[0].RuntimeStatus != store.SessionRuntimeReady ||
			sessions[0].RuntimeTransition != store.SessionRuntimeTransitionProcessReplacement {
			t.Fatalf("sessions[0] runtime projection = %#v", sessions[0])
		}
		if sessions[0].SelectedRuntime == nil || sessions[0].SelectedRuntime.Provider != "claude" ||
			sessions[0].SelectedRuntime.Model != "claude-fable-5" ||
			sessions[0].SelectedRuntime.ReasoningEffort != "max" ||
			sessions[0].SelectedRuntime.Speed != speedpkg.SpeedFast ||
			sessions[0].RuntimeSelectionRevision != 4 {
			t.Fatalf(
				"sessions[0] selected runtime = %#v revision %d, want durable Claude selection at revision 4",
				sessions[0].SelectedRuntime,
				sessions[0].RuntimeSelectionRevision,
			)
		}
		if sessions[0].ACPSessionID == nil || *sessions[0].ACPSessionID != "acp-123" {
			t.Fatalf("sessions[0].ACPSessionID = %#v, want acp-123", sessions[0].ACPSessionID)
		}
	})
}

// UT-023: the annotation writer and both durable catalog reads share the same identity rules.
func testSessionAnnotationStore(t *testing.T) {
	t.Helper()
	ctx, db := t.Context(), openTestGlobalDB(t)
	alpha := registerWorkspaceForGlobalTests(t, db, "annotation-alpha", t.TempDir())
	beta := registerWorkspaceForGlobalTests(t, db, "annotation-beta", t.TempDir())
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	annotation := store.SessionAnnotation{Namespace: "team", Key: " group ", Kind: "member", Name: "worker", Fold: true}
	for _, row := range []struct {
		id, workspace string
		annotation    *store.SessionAnnotation
	}{
		{id: "owner", workspace: alpha, annotation: &annotation},
		{id: "candidate", workspace: alpha},
		{id: "plain", workspace: alpha},
		{id: "other-workspace", workspace: beta, annotation: &annotation},
	} {
		info := sessionInfoForWorkspaceStateIndexTest(row.id, row.workspace, "stopped", at)
		info.Annotation = row.annotation
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
	}
	update := store.SessionAnnotationUpdate{
		SessionID: "candidate", WorkspaceID: alpha, ProfileID: store.DefaultProfileID, Namespace: "team",
		Annotation: &store.SessionAnnotation{Namespace: "team"},
	}
	if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationInvalid) {
		t.Fatalf("partial annotation error = %v", err)
	}
	update.Annotation = &annotation
	if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationConflict) {
		t.Fatalf("duplicate annotation error = %v", err)
	}
	lens := store.ReadScope{ProfileID: store.DefaultProfileID}
	rows, err := db.ListSessions(ctx, SessionListQuery{ReadScope: lens, WorkspaceID: alpha})
	if err != nil || len(rows) != 3 || slices.ContainsFunc(rows, func(row store.SessionInfo) bool {
		return (row.ID == "owner") != (row.Annotation != nil)
	}) {
		t.Fatalf("workspace annotations after refused writes = %+v, %v", rows, err)
	}
	filter := &store.SessionAnnotationFilter{Namespace: annotation.Namespace, Key: annotation.Key}
	page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
		ReadScope: lens, WorkspaceID: alpha, AnnotationFilter: filter, Limit: 1, Sort: sessionCatalogSortRecent,
	})
	if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != "owner" ||
		page.Sessions[0].Annotation == nil || *page.Sessions[0].Annotation != annotation {
		t.Fatalf("annotation catalog page = %+v, %v", page, err)
	}
	rows, err = db.ListSessions(ctx, SessionListQuery{ReadScope: lens, WorkspaceID: beta, AnnotationFilter: filter})
	if err != nil || len(rows) != 1 || rows[0].ID != "other-workspace" {
		t.Fatalf("annotation lookup in other workspace = %+v, %v", rows, err)
	}
	assertSessionAnnotationCAS(t, db, alpha, &annotation)
}

func assertSessionAnnotationCAS(t *testing.T, db *GlobalDB, workspace string, annotation *store.SessionAnnotation) {
	t.Helper()
	ctx := t.Context()
	update := store.SessionAnnotationUpdate{
		SessionID: "owner", WorkspaceID: workspace, ProfileID: store.DefaultProfileID,
		Namespace: "another-extension", ExpectedKey: annotation.Key,
	}
	if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationConflict) {
		t.Fatalf("foreign clear error = %v", err)
	}
	update.Namespace = annotation.Namespace
	update.ExpectedKey = ""
	if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationConflict) {
		t.Fatalf("stale clear error = %v", err)
	}
	update.ExpectedKey = annotation.Key
	if err := db.CompareAndSetSessionAnnotation(ctx, update); err != nil {
		t.Fatal(err)
	}
	update.SessionID, update.ExpectedKey, update.Annotation = "candidate", "", annotation
	if err := db.CompareAndSetSessionAnnotation(ctx, update); err != nil {
		t.Fatal(err)
	}
	entries, err := db.SessionAnnotationsByIDs(ctx, []string{"owner", "candidate"})
	if err != nil || len(entries) != 1 || entries["candidate"].Annotation != *annotation {
		t.Fatalf("annotations after clear and reassign = %+v, %v", entries, err)
	}
	assertSessionAnnotationOutcome(t, db, workspace, annotation.Namespace)
}

func assertSessionAnnotationOutcome(t *testing.T, db *GlobalDB, workspace, namespace string) {
	t.Helper()
	ctx := t.Context()
	finished := store.SessionAnnotation{
		Namespace: namespace, Key: "finished-group", Kind: store.SessionAnnotationKindLead, Name: "lead",
		Outcome: store.SessionAnnotationOutcomePartly, Left: 2,
	}
	update := store.SessionAnnotationUpdate{
		SessionID: "owner", WorkspaceID: workspace, ProfileID: store.DefaultProfileID, Namespace: namespace,
	}
	subordinate, negative, unknown := finished, finished, finished
	subordinate.Kind, negative.Left, unknown.Outcome = "member", -1, "done"
	for _, invalid := range []store.SessionAnnotation{subordinate, negative, unknown} {
		update.Annotation = &invalid
		if err := db.CompareAndSetSessionAnnotation(ctx, update); !errors.Is(err, store.ErrSessionAnnotationInvalid) {
			t.Fatalf("annotation %+v error = %v", invalid, err)
		}
	}
	next := finished
	next.Key, next.Outcome, next.Left = "next-group", "", 0
	for _, want := range []store.SessionAnnotation{finished, next} {
		update.Annotation = &want
		if err := db.CompareAndSetSessionAnnotation(ctx, update); err != nil {
			t.Fatal(err)
		}
		update.ExpectedKey = want.Key
		page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspace, Limit: 1,
			AnnotationFilter: &store.SessionAnnotationFilter{Namespace: namespace, Key: want.Key},
			Sort:             sessionCatalogSortRecent,
		})
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].Annotation == nil ||
			*page.Sessions[0].Annotation != want {
			t.Fatalf("catalog page = %+v, %v, want annotation %+v", page, err, want)
		}
		entries, err := db.SessionAnnotationsByIDs(ctx, []string{"owner"})
		if err != nil || entries["owner"].Annotation != want {
			t.Fatalf("annotation by ID = %+v, %v, want %+v", entries, err, want)
		}
	}
}

func TestGlobalDBRegisterSessionUpsertsProvider(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"provider-upsert-workspace",
		filepath.Join(t.TempDir(), "provider-upsert"),
	)
	createdAt := time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC)

	session := SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-provider-upsert",
		AgentName:     "coder",
		Provider:      "claude",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
	if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
		t.Fatalf("RegisterSession(initial) error = %v", err)
	}

	session.Provider = "codex"
	session.UpdatedAt = createdAt.Add(time.Minute)
	if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
		t.Fatalf("RegisterSession(update) error = %v", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}
	if got, want := sessions[0].Provider, "codex"; got != want {
		t.Fatalf("sessions[0].Provider = %q, want %q", got, want)
	}

	var provider string
	if err := globalDB.db.QueryRowContext(
		testutil.Context(t),
		`SELECT provider FROM sessions WHERE id = ?`,
		session.ID,
	).Scan(&provider); err != nil {
		t.Fatalf("QueryRowContext(provider) error = %v", err)
	}
	if got, want := provider, "codex"; got != want {
		t.Fatalf("stored provider = %q, want %q", got, want)
	}
}

func TestGlobalDBRegisterSessionPersistsStopFields(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		stopReason     store.StopReason
		stopDetail     string
		wantStopReason *string
		wantStopDetail *string
	}{
		{
			name: "empty stop reason stores nulls",
		},
		{
			name:           "valid stop reason stores values",
			stopReason:     store.StopTimeout,
			stopDetail:     "deadline exceeded",
			wantStopReason: stringPointerForTest(string(store.StopTimeout)),
			wantStopDetail: stringPointerForTest("deadline exceeded"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			globalDB := openTestGlobalDB(t)
			workspaceID := registerWorkspaceForGlobalTests(
				t,
				globalDB,
				"persist-stop-workspace-"+strings.ReplaceAll(tc.name, " ", "-"),
				filepath.Join(t.TempDir(), "workspace"),
			)
			session := SessionInfo{
				ProfileID:     store.DefaultProfileID,
				ID:            "sess-" + strings.ReplaceAll(tc.name, " ", "-"),
				AgentName:     "coder",
				RuntimeStatus: store.SessionRuntimeUnbound,
				WorkspaceID:   workspaceID,
				State:         "stopped",
				StopReason:    tc.stopReason,
				StopEscalated: tc.stopReason != "",
				StopDetail:    tc.stopDetail,
				CreatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
				UpdatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
			}

			if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
				t.Fatalf("RegisterSession() error = %v", err)
			}

			gotStopReason, gotStopDetail := queryStoredSessionStopFields(t, globalDB.db, session.ID)
			assertOptionalStringEqual(t, gotStopReason, tc.wantStopReason, "stop_reason")
			assertOptionalStringEqual(t, gotStopDetail, tc.wantStopDetail, "stop_detail")

			sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
				ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			})
			if err != nil {
				t.Fatalf("ListSessions() error = %v", err)
			}
			if got, want := len(sessions), 1; got != want {
				t.Fatalf("len(sessions) = %d, want %d", got, want)
			}
			if sessions[0].StopEscalated != session.StopEscalated {
				t.Fatalf("stop escalation = %t, want %t", sessions[0].StopEscalated, session.StopEscalated)
			}
			if got, want := sessions[0].StopReason, tc.stopReason; got != want {
				t.Fatalf("sessions[0].StopReason = %q, want %q", got, want)
			}
			if got, want := sessions[0].StopDetail, tc.stopDetail; got != want {
				t.Fatalf("sessions[0].StopDetail = %q, want %q", got, want)
			}
		})
	}
}

func TestGlobalDBRegisterSessionDefaultsTypeToUser(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"sess-default-type-workspace",
		filepath.Join(t.TempDir(), "workspace-default-type"),
	)
	session := SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-default-type",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
	}

	if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}
	if got, want := sessions[0].SessionType, defaultSessionType; got != want {
		t.Fatalf("sessions[0].SessionType = %q, want %q", got, want)
	}
}

func TestGlobalDBWorkspaceCRUDAndLookups(t *testing.T) {
	t.Run("Should persist workspace changes and resolve canonical lookups", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		rootParent := t.TempDir()
		rootDir := filepath.Join(rootParent, "workspace-root")
		if err := os.MkdirAll(rootDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(rootDir) error = %v", err)
		}
		symlinkPath := filepath.Join(t.TempDir(), "workspace-link")
		if err := os.Symlink(rootDir, symlinkPath); err != nil {
			t.Fatalf("Symlink() error = %v", err)
		}

		canonicalRoot, err := filepath.EvalSymlinks(symlinkPath)
		if err != nil {
			t.Fatalf("EvalSymlinks() error = %v", err)
		}

		createdAt := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
		ws := compozyworkspace.Workspace{
			ID:             "ws-primary",
			RootDir:        canonicalRoot,
			AdditionalDirs: []string{filepath.Join(rootDir, "a"), "", filepath.Join(rootDir, "b")},
			Name:           "alpha",
			DefaultAgent:   "coder",
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
		}
		if err := globalDB.InsertWorkspace(testutil.Context(t), ws); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}

		byID, err := globalDB.GetWorkspace(testutil.Context(t), ws.ID)
		if err != nil {
			t.Fatalf("GetWorkspace() error = %v", err)
		}
		assertWorkspaceEqual(t, byID, compozyworkspace.Workspace{
			ID:             ws.ID,
			RootDir:        canonicalRoot,
			AdditionalDirs: []string{filepath.Join(rootDir, "a"), filepath.Join(rootDir, "b")},
			Name:           "alpha",
			DefaultAgent:   "coder",
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
		})

		byPath, err := globalDB.GetWorkspaceByPath(testutil.Context(t), canonicalRoot)
		if err != nil {
			t.Fatalf("GetWorkspaceByPath() error = %v", err)
		}
		assertWorkspaceEqual(t, byPath, byID)

		byName, err := globalDB.GetWorkspaceByName(testutil.Context(t), "alpha")
		if err != nil {
			t.Fatalf("GetWorkspaceByName() error = %v", err)
		}
		assertWorkspaceEqual(t, byName, byID)

		updated := byID
		updated.Name = "beta"
		updated.DefaultAgent = "reviewer"
		updated.AdditionalDirs = []string{filepath.Join(rootDir, "tools")}
		updated.UpdatedAt = createdAt.Add(5 * time.Minute)
		if err := globalDB.UpdateWorkspace(testutil.Context(t), updated); err != nil {
			t.Fatalf("UpdateWorkspace() error = %v", err)
		}

		gotUpdated, err := globalDB.GetWorkspace(testutil.Context(t), updated.ID)
		if err != nil {
			t.Fatalf("GetWorkspace(updated) error = %v", err)
		}
		assertWorkspaceEqual(t, gotUpdated, updated)

		if err := globalDB.DeleteWorkspace(testutil.Context(t), updated.ID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		if _, err := globalDB.GetWorkspace(
			testutil.Context(t),
			updated.ID,
		); !errors.Is(
			err,
			compozyworkspace.ErrWorkspaceNotFound,
		) {
			t.Fatalf("GetWorkspace(deleted) error = %v, want ErrWorkspaceNotFound", err)
		}
	})
}

func TestGlobalDBWorkspaceArchive(t *testing.T) {
	t.Run("Should reconcile observed non-stopped metadata without starting archived work", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		id := registerWorkspaceForGlobalTests(t, db, "recovery-project", t.TempDir())
		healthyID := registerWorkspaceForGlobalTests(t, db, "healthy-project", t.TempDir())
		if _, err := db.SetWorkspaceArchived(t.Context(), id, true); err != nil {
			t.Fatal(err)
		}
		rows := []SessionInfo{}
		for i, workspaceID := range []string{id, healthyID} {
			rows = append(rows, SessionInfo{
				ID: fmt.Sprintf("recovered-%d", i), WorkspaceID: workspaceID,
				AgentName: "coder", Provider: "codex", State: "idle",
				RuntimeStatus: store.SessionRuntimeUnbound, ProfileID: store.DefaultProfileID,
				CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})
		}
		if _, err := db.ReconcileSessions(t.Context(), rows); err != nil {
			t.Fatal(err)
		}
		got, err := db.ListSessions(
			t.Context(),
			SessionListQuery{WorkspaceID: id, ReadScope: store.ReadScope{AllProfiles: true}},
		)
		if err != nil || len(got) != 1 || got[0].State != "idle" || got[0].WorkspaceID != id {
			t.Fatalf("recovered row = %#v, %v", got, err)
		}
		if err := db.RegisterSession(t.Context(), &(rows[0])); !errors.Is(err, store.ErrWorkspaceArchived) {
			t.Fatalf("new admission = %v", err)
		}
	})

	t.Run("Should prevent new work and reactivation through automation overlays", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		id := registerWorkspaceForGlobalTests(t, db, "disabled-project", t.TempDir())
		job, err := db.CreateJob(ctx, automationJobForTest(automation.AutomationScopeWorkspace,
			"disabled-job", id, automation.JobSourceConfig))
		if err != nil {
			t.Fatal(err)
		}
		trigger, err := db.CreateTrigger(ctx, automationNonWebhookTriggerForTest(automation.AutomationScopeWorkspace,
			"disabled-trigger", id, automation.JobSourceConfig))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetJobEnabledOverlay(
			ctx,
			JobEnabledOverlay{JobID: job.ID, EnabledOverride: false},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetTriggerEnabledOverlay(
			ctx,
			TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: false},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetWorkspaceArchived(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		checks := map[string]func() error{
			"enable job": func() error {
				_, err := db.SetJobEnabledOverlay(ctx, JobEnabledOverlay{JobID: job.ID, EnabledOverride: true})
				return err
			},
			"enable trigger": func() error {
				_, err := db.SetTriggerEnabledOverlay(
					ctx,
					TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: true},
				)
				return err
			},
			"clear job override":     func() error { return db.DeleteJobEnabledOverlay(ctx, job.ID) },
			"clear trigger override": func() error { return db.DeleteTriggerEnabledOverlay(ctx, trigger.ID) },
			"start loop": func() error {
				run := testLoopRun("archived-loop", time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC), looppkg.StatusQueued)
				run.WorkspaceID = looppkg.WorkspaceID(id)
				_, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow)
				return err
			},
		}
		for name, check := range checks {
			t.Run("Should refuse "+name, func(t *testing.T) {
				if err := check(); !errors.Is(err, store.ErrWorkspaceArchived) {
					t.Fatalf("admission = %v", err)
				}
			})
		}
		// Definition reload retains the disabled overlay even when config says enabled.
		job.Name = "reloaded-job"
		if _, err := db.UpdateJob(ctx, job); err != nil {
			t.Fatalf("reload disabled job: %v", err)
		}
		trigger.Name = "reloaded-trigger"
		if _, err := db.UpdateTrigger(ctx, trigger); err != nil {
			t.Fatalf("reload disabled trigger: %v", err)
		}
		if _, err := db.SetWorkspaceArchived(ctx, id, false); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetJobEnabledOverlay(ctx, JobEnabledOverlay{JobID: job.ID, EnabledOverride: true}); err != nil {
			t.Fatalf("enable after unarchive: %v", err)
		}
		if _, err := db.SetTriggerEnabledOverlay(
			ctx,
			TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: true},
		); err != nil {
			t.Fatalf("enable after unarchive: %v", err)
		}
		if _, err := db.SetJobEnabledOverlay(
			ctx,
			JobEnabledOverlay{JobID: job.ID, EnabledOverride: false},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetTriggerEnabledOverlay(
			ctx,
			TriggerEnabledOverlay{TriggerID: trigger.ID, EnabledOverride: false},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetWorkspaceArchived(ctx, id, true); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteWorkspace(ctx, id); err != nil {
			t.Fatalf("remove archived project with disabled config automations: %v", err)
		}
		if _, err := db.GetJob(ctx, job.ID); !errors.Is(err, automation.ErrJobNotFound) {
			t.Fatalf("job survived removal: %v", err)
		}
		if _, err := db.GetTrigger(ctx, trigger.ID); !errors.Is(err, automation.ErrTriggerNotFound) {
			t.Fatalf("trigger survived removal: %v", err)
		}
	})
	for _, kind := range []string{"loop", "job", "trigger"} {
		t.Run("Should refuse archive with a live "+kind, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			id := registerWorkspaceForGlobalTests(t, db, "busy-project", t.TempDir())
			switch kind {
			case "loop":
				run := testLoopRun(
					"archive-live-loop",
					time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC),
					looppkg.StatusRunning,
				)
				run.WorkspaceID = looppkg.WorkspaceID(id)
				if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
					t.Fatal(err)
				}
			case "job":
				if _, err := db.CreateJob(ctx, automationJobForTest(automation.AutomationScopeWorkspace,
					"archive-live-job", id, automation.JobSourceDynamic)); err != nil {
					t.Fatal(err)
				}
			case "trigger":
				if _, err := db.CreateTrigger(
					ctx,
					automationNonWebhookTriggerForTest(automation.AutomationScopeWorkspace,
						"archive-live-trigger", id, automation.JobSourceDynamic),
				); err != nil {
					t.Fatal(err)
				}
			}
			_, err := db.SetWorkspaceArchived(ctx, id, true)
			busy, ok := errors.AsType[*compozyworkspace.BusyError](err)
			if !ok || len(busy.Blockers) != 1 || busy.Blockers[0].Kind != kind {
				t.Fatalf("missing %s blocker: %v", kind, err)
			}
		})
	}

	t.Run("Should preserve identity and stopped history while refusing new sessions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		id := registerWorkspaceForGlobalTests(t, db, "archive-project", t.TempDir())
		original, err := db.GetWorkspace(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		session := SessionInfo{ID: "archive-history", ProfileID: store.DefaultProfileID,
			AgentName: "coder", WorkspaceID: id, State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt: original.CreatedAt, UpdatedAt: original.UpdatedAt}
		if err := db.RegisterSession(ctx, &(session)); err != nil {
			t.Fatal(err)
		}
		worktree := worktreepkg.Worktree{
			ID: "wt-archive", WorkspaceID: id, Name: "preserved-worktree",
			Branch: "feature/preserved", Path: filepath.Join(t.TempDir(), "preserved-worktree"),
			State: worktreepkg.StateReady, Origin: worktreepkg.OriginManual, SetupState: worktreepkg.SetupNone,
			ProfileID: store.DefaultProfileID, CreatedAt: original.CreatedAt, UpdatedAt: original.UpdatedAt,
		}
		if err := db.Worktrees.Insert(ctx, worktree); err != nil {
			t.Fatal(err)
		}
		assertWorktreePreserved := func() {
			t.Helper()
			loaded, err := db.Worktrees.Get(ctx, id, worktree.ID)
			if err != nil || loaded.ID != worktree.ID || loaded.Path != worktree.Path ||
				loaded.Branch != worktree.Branch || loaded.State != worktree.State {
				t.Fatalf("worktree changed: %#v, %v", loaded, err)
			}
		}
		archived, err := db.SetWorkspaceArchived(ctx, id, true)
		if err != nil {
			t.Fatal(err)
		}
		if archived.ArchivedAt == nil || archived.ID != id || archived.RootDir != original.RootDir {
			t.Fatalf("archive lost identity: %#v", archived)
		}
		assertWorktreePreserved()
		again, err := db.SetWorkspaceArchived(ctx, id, true)
		if err != nil || again.ArchivedAt == nil || !again.ArchivedAt.Equal(*archived.ArchivedAt) {
			t.Fatalf("archive is not idempotent: %#v, %v", again, err)
		}
		session.ID, session.State = "archive-new", "active"
		if err := db.RegisterSession(ctx, &(session)); !errors.Is(err, store.ErrWorkspaceArchived) {
			t.Fatalf("new session error = %v", err)
		}
		if err := db.UpdateSessionState(
			ctx,
			SessionStateUpdate{ID: "archive-history", State: "active"},
		); !errors.Is(err, store.ErrWorkspaceArchived) ||
			strings.Contains(err.Error(), "constraint failed") {
			t.Fatalf("resume error must be typed without SQLite detail: %v", err)
		}
		history, err := db.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: id,
		})
		if err != nil || len(history) != 1 || history[0].ID != "archive-history" {
			t.Fatalf("history changed: %#v, %v", history, err)
		}
		restored, err := db.SetWorkspaceArchived(ctx, id, false)
		if err != nil {
			t.Fatal(err)
		}
		if restored.ArchivedAt != nil || restored.ID != id || restored.Name != original.Name {
			t.Fatalf("restore lost identity: %#v", restored)
		}
		assertWorktreePreserved()
		if err := db.RegisterSession(ctx, &(session)); err != nil {
			t.Fatal(err)
		}
		_, err = db.SetWorkspaceArchived(ctx, id, true)
		busy, ok := errors.AsType[*compozyworkspace.BusyError](err)
		if !ok || len(busy.Blockers) != 1 || busy.Blockers[0].ID != session.ID {
			t.Fatalf("archive did not report active session: %v", err)
		}
		current, err := db.GetWorkspace(ctx, id)
		if err != nil || current.ArchivedAt != nil {
			t.Fatalf("refusal changed workspace: %#v, %v", current, err)
		}
	})
}

func TestGlobalDBDeleteWorkspaceCascadeDeletesStoppedSessions(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"workspace-delete-guard",
		filepath.Join(t.TempDir(), "workspace-delete-guard"),
	)
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-delete-guard",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "stopped",
		CreatedAt:     time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
	})); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}

	if err := globalDB.DeleteWorkspace(testutil.Context(t), workspaceID); err != nil {
		t.Fatalf("DeleteWorkspace() error = %v, want nil", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: workspaceID,
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("ListSessions() = %d sessions, want 0 (cascade delete)", len(sessions))
	}
}

func TestGlobalDBDeleteWorkspaceWithoutSessions(t *testing.T) {
	t.Parallel()

	t.Run("Should retain the complete deletion intent across reopen until finalization", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)
		globalDB := openGlobalDBForTest(t, path)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-durable-deletion-intent",
			filepath.Join(t.TempDir(), "ws-durable-deletion-intent"),
		)
		workspace, err := globalDB.GetWorkspace(ctx, workspaceID)
		if err != nil {
			t.Fatalf("GetWorkspace() error = %v", err)
		}
		if err := globalDB.StageWorkspaceDeletion(ctx, workspaceID); err != nil {
			t.Fatalf("StageWorkspaceDeletion() error = %v", err)
		}
		if _, err := globalDB.GetWorkspace(ctx, workspaceID); !errors.Is(
			err, compozyworkspace.ErrWorkspaceNotFound,
		) {
			t.Fatalf("GetWorkspace(staged) error = %v, want ErrWorkspaceNotFound", err)
		}
		if err := globalDB.Close(ctx); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened := openGlobalDBForTest(t, path)
		intent, err := reopened.GetWorkspaceDeletionIntent(ctx, workspaceID)
		if err != nil {
			t.Fatalf("GetWorkspaceDeletionIntent() error = %v", err)
		}
		if intent.Workspace.ID != workspace.ID || intent.Workspace.RootDir != workspace.RootDir ||
			intent.Workspace.Name != workspace.Name || intent.RequestedAt.IsZero() {
			t.Fatalf("deletion intent = %#v, want complete snapshot %#v", intent, workspace)
		}
		if err := reopened.InsertWorkspace(ctx, workspace); !errors.Is(
			err, compozyworkspace.ErrWorkspaceDeletionPending,
		) {
			t.Fatalf("InsertWorkspace(pending deletion) error = %v, want ErrWorkspaceDeletionPending", err)
		}
		if err := reopened.CompleteWorkspaceDeletion(ctx, workspaceID); err != nil {
			t.Fatalf("CompleteWorkspaceDeletion() error = %v", err)
		}
		if _, err := reopened.GetWorkspaceDeletionIntent(
			ctx, workspaceID,
		); !errors.Is(err, compozyworkspace.ErrWorkspaceDeletionIntentNotFound) {
			t.Fatalf("GetWorkspaceDeletionIntent(completed) error = %v, want not found", err)
		}
	})

	t.Run("Should delete a workspace without sessions", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-no-sessions",
			filepath.Join(t.TempDir(), "ws-no-sessions"),
		)

		if err := globalDB.DeleteWorkspace(testutil.Context(t), workspaceID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v, want nil", err)
		}
		if _, err := globalDB.GetWorkspace(testutil.Context(t), workspaceID); !errors.Is(
			err,
			compozyworkspace.ErrWorkspaceNotFound,
		) {
			t.Fatalf("GetWorkspace(deleted) error = %v, want ErrWorkspaceNotFound", err)
		}
	})

	t.Run("Should delete scoped extension bindings and prevent same ID recovery", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-extension-secret-delete",
			filepath.Join(t.TempDir(), "ws-extension-secret-delete"),
		)
		siblingID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-extension-secret-sibling",
			filepath.Join(t.TempDir(), "ws-extension-secret-sibling"),
		)
		deletedWorkspace, err := globalDB.GetWorkspace(ctx, workspaceID)
		if err != nil {
			t.Fatalf("GetWorkspace(before extension binding delete) error = %v", err)
		}
		bindings := []extensionenv.Binding{
			{
				ExtensionName: "kit", WorkspaceID: workspaceID, EnvName: "API_KEY",
				SecretRef: vault.ExtensionSecretRef("kit", workspaceID, "API_KEY"), Kind: extensionenv.BindingKind,
			},
			{
				ExtensionName: "kit", WorkspaceID: siblingID, EnvName: "API_KEY",
				SecretRef: vault.ExtensionSecretRef("kit", siblingID, "API_KEY"), Kind: extensionenv.BindingKind,
			},
			{
				ExtensionName: "kit", EnvName: "API_KEY",
				SecretRef: vault.ExtensionSecretRef("kit", "", "API_KEY"), Kind: extensionenv.BindingKind,
			},
		}
		for _, binding := range bindings {
			if err := globalDB.PutEnvBinding(ctx, binding); err != nil {
				t.Fatalf("PutEnvBinding(%#v) error = %v", binding, err)
			}
		}

		// Invariant: deleting a scope retires both persisted inputs and sticky MCP overrides.
		// Owner: GlobalDB workspace lifecycle; canonical suite: this scoped deletion case.
		for _, binding := range bindings {
			if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO extension_inputs
				(extension, workspace_id, input_id, type, value_json, updated_at)
				VALUES ('kit', ?, 'region', 'string', '"west"', '2026-09-14T00:00:00Z')`, binding.WorkspaceID); err != nil {
				t.Fatal(err)
			}
			if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO extension_mcp_overrides
				(extension, workspace_id, server, runtime_name, updated_at)
				VALUES ('kit', ?, 'api', 'kit.api', '2026-09-14T00:00:00Z')`, binding.WorkspaceID); err != nil {
				t.Fatal(err)
			}
		}

		transaction, err := globalDB.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := transaction.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
				t.Error(err)
			}
		})
		if _, err := transaction.ExecContext(ctx, "DELETE FROM workspaces WHERE id = ?", workspaceID); err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"extension_inputs", "extension_mcp_overrides"} {
			var count int
			if err := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE workspace_id = ?", workspaceID).
				Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("transaction retained %d scoped %s rows", count, table)
			}
		}
		if err := transaction.Rollback(); err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"extension_inputs", "extension_mcp_overrides"} {
			var count int
			if err := globalDB.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE workspace_id = ?", workspaceID).
				Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Fatalf("rollback restored %d scoped %s rows, want one", count, table)
			}
		}

		if err := globalDB.DeleteWorkspace(ctx, workspaceID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		deleted, err := globalDB.ListEnvBindings(ctx, "kit", "", workspaceID)
		if err != nil || len(deleted) != 0 {
			t.Fatalf("deleted workspace bindings = %#v, %v; want empty", deleted, err)
		}
		for _, preservedWorkspaceID := range []string{"", siblingID} {
			preserved, listErr := globalDB.ListEnvBindings(ctx, "kit", "", preservedWorkspaceID)
			if listErr != nil || len(preserved) != 1 {
				t.Fatalf("preserved bindings for %q = %#v, %v; want one", preservedWorkspaceID, preserved, listErr)
			}
		}
		for _, table := range []string{"extension_inputs", "extension_mcp_overrides"} {
			for _, binding := range bindings {
				want := 1
				if binding.WorkspaceID == workspaceID {
					want = 0
				}
				var count int
				if err := globalDB.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE extension = 'kit' AND workspace_id = ?", binding.WorkspaceID).
					Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != want {
					t.Fatalf("%s rows for workspace %q = %d, want %d", table, binding.WorkspaceID, count, want)
				}
			}
		}

		if err := globalDB.InsertWorkspace(ctx, deletedWorkspace); err != nil {
			t.Fatalf("InsertWorkspace(same ID) error = %v", err)
		}
		reused, err := globalDB.ListEnvBindings(ctx, "kit", "", workspaceID)
		if err != nil || len(reused) != 0 {
			t.Fatalf("reused workspace bindings = %#v, %v; want no recovered secrets", reused, err)
		}
		for _, table := range []string{"extension_inputs", "extension_mcp_overrides"} {
			var count int
			if err := globalDB.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE workspace_id = ?", workspaceID).
				Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("reused workspace recovered %d stale %s rows", count, table)
			}
		}

		if err := globalDB.PutEnvBinding(ctx, bindings[0]); err != nil {
			t.Fatalf("PutEnvBinding(raw cascade fixture) error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, workspaceID); err != nil {
			t.Fatalf("raw workspace delete error = %v", err)
		}
		cascaded, err := globalDB.ListEnvBindings(ctx, "kit", "", workspaceID)
		if err != nil || len(cascaded) != 0 {
			t.Fatalf("raw-delete cascaded bindings = %#v, %v; want empty", cascaded, err)
		}
	})

	t.Run("Should delete only scoped MCP credentials and prevent same ID recovery", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-oauth-delete",
			filepath.Join(t.TempDir(), "ws-oauth-delete"),
		)
		siblingID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-oauth-sibling",
			filepath.Join(t.TempDir(), "ws-oauth-sibling"),
		)
		deletedWorkspace, err := globalDB.GetWorkspace(ctx, workspaceID)
		if err != nil {
			t.Fatalf("GetWorkspace(before delete) error = %v", err)
		}
		targets := []mcpauth.Target{
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: workspaceID, ServerName: "linear"},
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: siblingID, ServerName: "linear"},
			userMCPAuthTarget("linear"),
		}
		issuedAt := time.Date(2026, 7, 16, 18, 0, 0, 0, time.UTC)
		for index, target := range targets {
			if err := globalDB.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target:                target,
				DefinitionFingerprint: testMCPDefinitionFingerprint,
				ClientID:              "client-id",
				AccessToken:           fmt.Sprintf("access-%d", index),
				RefreshToken:          fmt.Sprintf("refresh-%d", index),
				ObtainedAt:            issuedAt,
				UpdatedAt:             issuedAt,
			}); err != nil {
				t.Fatalf("SaveMCPAuthToken(%#v) error = %v", target, err)
			}
		}
		registrations := make([]mcpauth.ClientRegistration, 0, len(targets))
		for _, target := range targets {
			registration := mcpOAuthRegistrationRecord(t, target, issuedAt)
			saved, err := globalDB.SaveMCPAuthRegistration(ctx, registration, mcpOAuthRegistrationSecrets())
			if err != nil {
				t.Fatalf("SaveMCPAuthRegistration(%#v) error = %v", target, err)
			}
			registrations = append(registrations, saved)
		}
		var accessRef, refreshRef string
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT access_token_ref, refresh_token_ref FROM mcp_auth_tokens
			 WHERE scope = ? AND workspace_id = ? AND server_name = ?`,
			string(mcpauth.ScopeWorkspace),
			workspaceID,
			"linear",
		).Scan(&accessRef, &refreshRef); err != nil {
			t.Fatalf("query deleted workspace token refs error = %v", err)
		}

		if err := globalDB.DeleteWorkspace(ctx, workspaceID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		if _, err := globalDB.GetMCPAuthToken(ctx, targets[0]); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("GetMCPAuthToken(deleted workspace) error = %v, want ErrTokenNotFound", err)
		}
		for _, ref := range []string{accessRef, refreshRef} {
			assertVaultRefPresence(ctx, t, globalDB.db, ref, false)
		}
		if _, err := globalDB.GetMCPAuthRegistration(ctx, targets[0]); !errors.Is(
			err,
			mcpauth.ErrRegistrationNotFound,
		) {
			t.Fatalf("GetMCPAuthRegistration(deleted workspace) error = %v, want ErrRegistrationNotFound", err)
		}
		for _, ref := range []string{
			registrations[0].ClientSecretRef,
			registrations[0].RegistrationAccessTokenRef,
		} {
			assertVaultRefPresence(ctx, t, globalDB.db, ref, false)
		}
		for _, target := range targets[1:] {
			if _, err := globalDB.GetMCPAuthToken(ctx, target); err != nil {
				t.Fatalf("GetMCPAuthToken(preserved %#v) error = %v", target, err)
			}
		}
		for _, target := range targets[1:] {
			if _, err := globalDB.GetMCPAuthRegistration(ctx, target); err != nil {
				t.Fatalf("GetMCPAuthRegistration(preserved %#v) error = %v", target, err)
			}
		}

		if err := globalDB.InsertWorkspace(ctx, deletedWorkspace); err != nil {
			t.Fatalf("InsertWorkspace(same ID) error = %v", err)
		}
		if _, err := globalDB.GetMCPAuthToken(ctx, targets[0]); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("GetMCPAuthToken(re-registered workspace) error = %v, want ErrTokenNotFound", err)
		}
	})

	t.Run("Should roll back workspace deletion when MCP secret cleanup fails", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"ws-oauth-rollback",
			filepath.Join(t.TempDir(), "ws-oauth-rollback"),
		)
		target := mcpauth.Target{
			Scope: mcpauth.ScopeWorkspace, WorkspaceID: workspaceID, ServerName: "linear",
		}
		issuedAt := time.Date(2026, 7, 16, 18, 30, 0, 0, time.UTC)
		if err := globalDB.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
			Target:                target,
			DefinitionFingerprint: testMCPDefinitionFingerprint,
			ClientID:              "client-id",
			AccessToken:           "access-token",
			RefreshToken:          "refresh-token",
			ObtainedAt:            issuedAt,
			UpdatedAt:             issuedAt,
		}); err != nil {
			t.Fatalf("SaveMCPAuthToken() error = %v", err)
		}
		registration, err := globalDB.SaveMCPAuthRegistration(
			ctx,
			mcpOAuthRegistrationRecord(t, target, issuedAt),
			mcpOAuthRegistrationSecrets(),
		)
		if err != nil {
			t.Fatalf("SaveMCPAuthRegistration() error = %v", err)
		}
		var accessRef, refreshRef string
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT access_token_ref, refresh_token_ref FROM mcp_auth_tokens
			 WHERE scope = ? AND workspace_id = ? AND server_name = ?`,
			string(mcpauth.ScopeWorkspace),
			workspaceID,
			"linear",
		).Scan(&accessRef, &refreshRef); err != nil {
			t.Fatalf("query rollback token refs error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`CREATE TRIGGER fail_workspace_mcp_dcr_secret_cleanup
			 BEFORE DELETE ON vault_secrets
			 WHEN OLD.kind = 'mcp_oauth_dcr_client_secret'
			 BEGIN
			   SELECT RAISE(ABORT, 'forced MCP DCR secret cleanup failure');
			 END`,
		); err != nil {
			t.Fatalf("create cleanup failure trigger error = %v", err)
		}

		err = globalDB.DeleteWorkspace(ctx, workspaceID)
		if err == nil || !strings.Contains(err.Error(), "forced MCP DCR secret cleanup failure") {
			t.Fatalf("DeleteWorkspace() error = %v, want forced cleanup failure", err)
		}
		if _, err := globalDB.GetWorkspace(ctx, workspaceID); err != nil {
			t.Fatalf("GetWorkspace(after rollback) error = %v", err)
		}
		if _, err := globalDB.GetMCPAuthToken(ctx, target); err != nil {
			t.Fatalf("GetMCPAuthToken(after rollback) error = %v", err)
		}
		if _, err := globalDB.GetMCPAuthRegistration(ctx, target); err != nil {
			t.Fatalf("GetMCPAuthRegistration(after rollback) error = %v", err)
		}
		for _, ref := range []string{accessRef, refreshRef} {
			assertVaultRefPresence(ctx, t, globalDB.db, ref, true)
		}
		for _, ref := range []string{registration.ClientSecretRef, registration.RegistrationAccessTokenRef} {
			assertVaultRefPresence(ctx, t, globalDB.db, ref, true)
		}
	})
}

func TestGlobalDBDeleteWorkspaceRejectsActiveSessions(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"ws-active-sessions",
		filepath.Join(t.TempDir(), "ws-active-sessions"),
	)
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-active-guard",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
	})); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}

	err := globalDB.StageWorkspaceDeletion(testutil.Context(t), workspaceID)
	if !errors.Is(err, compozyworkspace.ErrWorkspaceHasActiveSessions) {
		t.Fatalf("StageWorkspaceDeletion() error = %v, want ErrWorkspaceHasActiveSessions", err)
	}
	if _, err := globalDB.GetWorkspace(testutil.Context(t), workspaceID); err != nil {
		t.Fatalf("GetWorkspace(after rejected stage) error = %v", err)
	}
	if _, err := globalDB.GetWorkspaceDeletionIntent(
		testutil.Context(t), workspaceID,
	); !errors.Is(err, compozyworkspace.ErrWorkspaceDeletionIntentNotFound) {
		t.Fatalf("GetWorkspaceDeletionIntent(after rejected stage) error = %v, want not found", err)
	}
}

func TestGlobalDBWorkspaceConstraintViolations(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	rootA := filepath.Join(t.TempDir(), "root-a")
	rootB := filepath.Join(t.TempDir(), "root-b")
	if err := os.MkdirAll(rootA, 0o755); err != nil {
		t.Fatalf("MkdirAll(rootA) error = %v", err)
	}
	if err := os.MkdirAll(rootB, 0o755); err != nil {
		t.Fatalf("MkdirAll(rootB) error = %v", err)
	}

	base := compozyworkspace.Workspace{
		ID:        "ws-base",
		RootDir:   rootA,
		Name:      "alpha",
		CreatedAt: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
	}
	if err := globalDB.InsertWorkspace(testutil.Context(t), base); err != nil {
		t.Fatalf("InsertWorkspace(base) error = %v", err)
	}

	t.Run("Should preserve an untyped error that only mentions workspace deletion pending", func(t *testing.T) {
		cause := errors.New("remote audit: workspace deletion pending review failed")
		err := mapWorkspaceWriteConstraintError(testutil.Context(t), globalDB.db, base, cause)
		if !errors.Is(err, cause) || errors.Is(err, compozyworkspace.ErrWorkspaceDeletionPending) {
			t.Fatalf("mapWorkspaceWriteConstraintError() = %v, want original untyped error", err)
		}
	})

	tests := []struct {
		name string
		ws   compozyworkspace.Workspace
		want error
	}{
		{
			name: "Should reject a duplicate root directory",
			ws: compozyworkspace.Workspace{
				ID:        "ws-duplicate-root",
				RootDir:   rootA,
				Name:      "beta",
				CreatedAt: base.CreatedAt,
				UpdatedAt: base.UpdatedAt,
			},
			want: compozyworkspace.ErrWorkspacePathTaken,
		},
		{
			name: "Should reject a duplicate name",
			ws: compozyworkspace.Workspace{
				ID:        "ws-duplicate-name",
				RootDir:   rootB,
				Name:      "alpha",
				CreatedAt: base.CreatedAt,
				UpdatedAt: base.UpdatedAt,
			},
			want: compozyworkspace.ErrWorkspaceNameTaken,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := globalDB.InsertWorkspace(testutil.Context(t), tt.ws)
			if !errors.Is(err, tt.want) {
				t.Fatalf("InsertWorkspace() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestGlobalDBWorkspaceNotFoundErrors(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)

	if _, err := globalDB.GetWorkspace(
		testutil.Context(t),
		"ws-missing",
	); !errors.Is(
		err,
		compozyworkspace.ErrWorkspaceNotFound,
	) {
		t.Fatalf("GetWorkspace(missing) error = %v, want ErrWorkspaceNotFound", err)
	}
	if _, err := globalDB.GetWorkspaceByPath(
		testutil.Context(t),
		filepath.Join(t.TempDir(), "missing"),
	); !errors.Is(
		err,
		compozyworkspace.ErrWorkspaceNotFound,
	) {
		t.Fatalf("GetWorkspaceByPath(missing) error = %v, want ErrWorkspaceNotFound", err)
	}
	if _, err := globalDB.GetWorkspaceByName(
		testutil.Context(t),
		"missing",
	); !errors.Is(
		err,
		compozyworkspace.ErrWorkspaceNotFound,
	) {
		t.Fatalf("GetWorkspaceByName(missing) error = %v, want ErrWorkspaceNotFound", err)
	}
	if err := globalDB.UpdateWorkspace(testutil.Context(t), compozyworkspace.Workspace{
		ID:        "ws-missing",
		RootDir:   filepath.Join(t.TempDir(), "missing"),
		Name:      "missing",
		UpdatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
	}); !errors.Is(err, compozyworkspace.ErrWorkspaceNotFound) {
		t.Fatalf("UpdateWorkspace(missing) error = %v, want ErrWorkspaceNotFound", err)
	}
	if err := globalDB.DeleteWorkspace(
		testutil.Context(t),
		"ws-missing",
	); !errors.Is(
		err,
		compozyworkspace.ErrWorkspaceNotFound,
	) {
		t.Fatalf("DeleteWorkspace(missing) error = %v, want ErrWorkspaceNotFound", err)
	}
}

func TestGlobalDBWorkspaceValidationAndDefaulting(t *testing.T) {
	t.Parallel()

	t.Run("Should not persist a workspace when generated ID entropy fails", func(t *testing.T) {
		t.Parallel()

		entropyErr := errors.New("entropy unavailable")
		globalDB := openTestGlobalDB(t)
		globalDB.generateID = func() (string, error) {
			return "", entropyErr
		}
		rootDir := filepath.Join(t.TempDir(), "workspace-entropy-failure")
		if err := os.MkdirAll(rootDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}

		err := globalDB.InsertWorkspace(testutil.Context(t), compozyworkspace.Workspace{
			RootDir: rootDir,
			Name:    "entropy-failure",
		})
		if !errors.Is(err, entropyErr) {
			t.Fatalf("InsertWorkspace() error = %v, want %v", err, entropyErr)
		}
		workspaces, listErr := globalDB.ListWorkspaces(testutil.Context(t))
		if listErr != nil {
			t.Fatalf("ListWorkspaces() error = %v", listErr)
		}
		if len(workspaces) != 0 {
			t.Fatalf("len(workspaces) = %d, want 0", len(workspaces))
		}
	})

	var nilCtx context.Context
	if _, err := OpenGlobalDB(nilCtx, filepath.Join(t.TempDir(), GlobalDatabaseName)); err == nil {
		t.Fatal("OpenGlobalDB(nil) error = nil, want non-nil")
	}

	var nilGlobalDB *GlobalDB
	if got := nilGlobalDB.Path(); got != "" {
		t.Fatalf("(*GlobalDB)(nil).Path() = %q, want empty", got)
	}

	globalDB := openTestGlobalDB(t)
	rootDir := filepath.Join(t.TempDir(), "workspace-defaulted")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	if err := globalDB.InsertWorkspace(testutil.Context(t), compozyworkspace.Workspace{
		RootDir: rootDir,
		Name:    "defaulted",
	}); err != nil {
		t.Fatalf("InsertWorkspace(defaulted) error = %v", err)
	}

	workspaces, err := globalDB.ListWorkspaces(testutil.Context(t))
	if err != nil {
		t.Fatalf("ListWorkspaces() error = %v", err)
	}
	if got, want := len(workspaces), 1; got != want {
		t.Fatalf("len(workspaces) = %d, want %d", got, want)
	}
	if !compozyworkspace.IsWorkspaceID(workspaces[0].ID) {
		t.Fatalf("workspaces[0].ID = %q, want workspace_id ULID", workspaces[0].ID)
	}
	if workspaces[0].CreatedAt.IsZero() || workspaces[0].UpdatedAt.IsZero() {
		t.Fatalf("workspace timestamps = %#v, want non-zero", workspaces[0])
	}

	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "insert missing root",
			run: func() error {
				return globalDB.InsertWorkspace(testutil.Context(t), compozyworkspace.Workspace{Name: "missing-root"})
			},
		},
		{
			name: "insert missing name",
			run: func() error {
				return globalDB.InsertWorkspace(testutil.Context(t), compozyworkspace.Workspace{RootDir: rootDir})
			},
		},
		{
			name: "update missing id",
			run: func() error {
				return globalDB.UpdateWorkspace(
					testutil.Context(t),
					compozyworkspace.Workspace{RootDir: rootDir, Name: "missing-id"},
				)
			},
		},
		{
			name: "delete missing id",
			run: func() error {
				return globalDB.DeleteWorkspace(testutil.Context(t), "")
			},
		},
		{
			name: "get missing id",
			run: func() error {
				_, err := globalDB.GetWorkspace(testutil.Context(t), "")
				return err
			},
		},
		{
			name: "get by missing path",
			run: func() error {
				_, err := globalDB.GetWorkspaceByPath(testutil.Context(t), "")
				return err
			},
		},
		{
			name: "get by missing name",
			run: func() error {
				_, err := globalDB.GetWorkspaceByName(testutil.Context(t), "")
				return err
			},
		},
		{
			name: "list nil context",
			run: func() error {
				var nilCtx context.Context
				_, err := globalDB.ListWorkspaces(nilCtx)
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil {
				t.Fatal("error = nil, want non-nil")
			}
		})
	}
}

func TestGlobalDBListWorkspacesStableOrder(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	first := insertWorkspaceForGlobalTests(t, globalDB, compozyworkspace.Workspace{
		ID:        "ws-zeta",
		RootDir:   filepath.Join(t.TempDir(), "workspace-zeta"),
		Name:      "zeta",
		CreatedAt: time.Date(2026, 4, 3, 10, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 10, 0, 0, 0, time.UTC),
	})
	second := insertWorkspaceForGlobalTests(t, globalDB, compozyworkspace.Workspace{
		ID:        "ws-alpha",
		RootDir:   filepath.Join(t.TempDir(), "workspace-alpha"),
		Name:      "alpha",
		CreatedAt: time.Date(2026, 4, 3, 10, 1, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 10, 1, 0, 0, time.UTC),
	})

	workspaces, err := globalDB.ListWorkspaces(testutil.Context(t))
	if err != nil {
		t.Fatalf("ListWorkspaces() error = %v", err)
	}

	if got, want := len(workspaces), 2; got != want {
		t.Fatalf("len(workspaces) = %d, want %d", got, want)
	}
	assertWorkspaceEqual(t, workspaces[0], second)
	assertWorkspaceEqual(t, workspaces[1], first)
}

func TestGlobalDBRegisterAndListSessionsUseWorkspaceID(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"session-workspace",
		filepath.Join(t.TempDir(), "session-workspace"),
	)

	session := SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-workspace-id",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		Liveness: &store.SessionLivenessMeta{
			SubprocessPID: 77,
			LastUpdateAt:  ptrTime(time.Date(2026, 4, 3, 13, 1, 0, 0, time.UTC)),
			StallState:    store.SessionStallStateDetected,
			StallReason:   store.SessionStallReasonActivityTimeout,
		},
		CreatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
	}
	if err := globalDB.RegisterSession(testutil.Context(t), &(session)); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}
	if got, want := sessions[0].WorkspaceID, workspaceID; got != want {
		t.Fatalf("sessions[0].WorkspaceID = %q, want %q", got, want)
	}
	if sessions[0].Liveness == nil {
		t.Fatal("sessions[0].Liveness = nil, want liveness metadata")
	}
	if got, want := sessions[0].Liveness.SubprocessPID, 77; got != want {
		t.Fatalf("sessions[0].Liveness.SubprocessPID = %d, want %d", got, want)
	}
	if sessions[0].Liveness.LastUpdateAt == nil ||
		!sessions[0].Liveness.LastUpdateAt.Equal(*session.Liveness.LastUpdateAt) {
		t.Fatalf(
			"sessions[0].Liveness.LastUpdateAt = %#v, want %s",
			sessions[0].Liveness.LastUpdateAt,
			session.Liveness.LastUpdateAt,
		)
	}
	if got, want := sessions[0].Liveness.StallState, store.SessionStallStateDetected; got != want {
		t.Fatalf("sessions[0].Liveness.StallState = %q, want %q", got, want)
	}
	if got, want := sessions[0].Liveness.StallReason, store.SessionStallReasonActivityTimeout; got != want {
		t.Fatalf("sessions[0].Liveness.StallReason = %q, want %q", got, want)
	}

	t.Run("Should expose the complete sessions schema", func(t *testing.T) {
		t.Parallel()

		assertTableColumns(
			t,
			globalDB.db,
			"sessions",
			[]string{
				"id",
				"profile_id",
				"name",
				"agent_name",
				"provider",
				"model",
				"reasoning_effort",
				"speed",
				"acp_options_json",
				"speed_resolution_json",
				"runtime_status",
				"runtime_transition",
				"runtime_failure",
				"runtime_generation",
				"runtime_recovery_json",
				"selected_provider",
				"selected_model",
				"selected_reasoning_effort",
				"selected_speed",
				"selected_acp_options_json",
				"runtime_selection_revision",
				"workspace_id",
				"scope",
				"worktree_id",
				"session_type",
				"state",
				"archived_at",
				"acp_session_id",
				"stop_reason",
				"stop_escalated",
				"stop_verification_failed",
				"stop_detail",
				"subprocess_pid",
				"subprocess_started_at",
				"last_update_at",
				"stall_state",
				"stall_reason",
				"activity_json",
				"attached_to",
				"attach_expires_at",
				"transcript_epoch",
				"pending_permission_count",
				"pending_clarify_count",
				"blocker_revision",
				"blocker_ack_revision",
				"attention_revision",
				"last_settled_revision",
				"last_seen_revision",
				"last_seen_at",
				"attention_changed_at",
				"created_at",
				"updated_at",
				"failure_kind",
				"failure_summary",
				"crash_bundle_path",
				"parent_session_id",
				"root_session_id",
				"spawn_depth",
				"spawn_role",
				"ttl_expires_at",
				"auto_stop_on_parent",
				"notify_creator",
				"spawn_budget_json",
				"permission_policy_json",
				"soul_snapshot_id",
				"soul_digest",
				"parent_soul_digest",
				sessionInputGenerationColumn,
				"creation_digest",
				"policy_spec_digest",
				"creation_profile_ref",
				"lineage_kind",
				"origin_message_id",
				"origin_agent_name",
				"effective_workspace_access",
				"branch",
				"ended_early_turn_id",
				"parked_at",
				"park_reason",
				"park_until",
				"later_returned_at",
				"instance_id",
				"initiator_kind",
				"initiator_id",
				"failure_seen_at",
				"pinned_at",
				"pin_position",
				"pending_credential_count",
				"started_by_kind",
				"started_by_computer_id",
				"started_by_name",
				"started_by_session_id",
				"started_by_workspace_id",
				"started_by_profile_id",
				"started_by_title",
				"annotation_namespace",
				"annotation_key",
				"annotation_kind",
				"annotation_name",
				"annotation_fold",
				"annotation_intent",
				"annotation_outcome",
				"annotation_left",
				"stop_actor",
				"stop_seq",
				"open_interruption_state",
				"quota_wait_active",
			},
		)
	})
}

func TestGlobalDBRegisterSessionRejectsStallStateWithoutReason(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"invalid-stall-session",
		filepath.Join(t.TempDir(), "invalid-stall-session"),
	)

	err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-invalid-stall",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		Liveness: &store.SessionLivenessMeta{
			SubprocessPID: 77,
			StallState:    store.SessionStallStateDetected,
		},
		CreatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
	}))
	if err == nil {
		t.Fatal("RegisterSession() error = nil, want invalid stall reason failure")
	}
	if got, want := err.Error(), "store: session stall reason required when stall state is set"; !strings.Contains(
		got,
		want,
	) {
		t.Fatalf("RegisterSession() error = %v, want substring %q", err, want)
	}
}

func TestGlobalDBRegisterSessionRejectsUnmarshalableActivity(t *testing.T) {
	t.Run("Should reject unmarshalable session activity without writing a row", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"invalid-activity-session",
			filepath.Join(t.TempDir(), "invalid-activity-session"),
		)
		unmarshalableTime := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)

		err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-invalid-activity",
			AgentName:     "coder",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			State:         "active",
			Liveness: &store.SessionLivenessMeta{
				Activity: &store.SessionActivityMeta{
					TurnStartedAt: &unmarshalableTime,
				},
			},
			CreatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		}))
		if err == nil {
			t.Fatal("RegisterSession(unmarshalable activity) error = nil, want marshal failure")
		}
		if !strings.Contains(err.Error(), "store: session liveness activity marshal") {
			t.Fatalf("RegisterSession(unmarshalable activity) error = %v, want activity marshal context", err)
		}

		sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil {
			t.Fatalf("ListSessions() error = %v", err)
		}
		if len(sessions) != 0 {
			t.Fatalf("len(sessions) = %d, want failed register to skip write", len(sessions))
		}
	})
}

func TestGlobalDBWriteEventSummary(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-summary")

	if err := globalDB.WriteEventSummary(testutil.Context(t), EventSummary{
		ProfileID:     store.DefaultProfileID,
		SessionID:     "sess-summary",
		Type:          "agent_message",
		AgentName:     "coder",
		RootSessionID: "sess-summary",
		Summary:       "assistant replied",
		Timestamp:     time.Date(2026, 4, 3, 14, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("WriteEventSummary() error = %v", err)
	}

	summaries, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, SessionID: "sess-summary"},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries() error = %v", err)
	}
	if got, want := len(summaries), 1; got != want {
		t.Fatalf("len(summaries) = %d, want %d", got, want)
	}
	if summaries[0].Summary != "assistant replied" {
		t.Fatalf("summaries[0].Summary = %q, want %q", summaries[0].Summary, "assistant replied")
	}
	if got, want := summaries[0].RootSessionID, "sess-summary"; got != want {
		t.Fatalf("summaries[0].RootSessionID = %q, want %q", got, want)
	}
	if got, want := summaries[0].Provider, "claude"; got != want {
		t.Fatalf("summaries[0].Provider = %q, want %q", got, want)
	}
	if got, want := summaries[0].Outcome, "info"; got != want {
		t.Fatalf("summaries[0].Outcome = %q, want %q", got, want)
	}

	providerFiltered, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			Provider:  "claude",
			Component: "session",
		},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(provider component) error = %v", err)
	}
	if got, want := len(providerFiltered), 1; got != want {
		t.Fatalf("len(providerFiltered) = %d, want %d", got, want)
	}

	if err := globalDB.WriteEventSummary(testutil.Context(t), EventSummary{
		ProfileID: store.DefaultProfileID,
		SessionID: "sess-summary",
		Type:      "task.run_failed",
		AgentName: "coder",
		Summary:   "task run failed",
		Timestamp: time.Date(2026, 4, 3, 14, 1, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("WriteEventSummary(failed task run) error = %v", err)
	}
	errorOnly, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			Provider:  "claude",
			Component: "task",
			ErrorOnly: true,
		},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(error only) error = %v", err)
	}
	if got, want := len(errorOnly), 1; got != want {
		t.Fatalf("len(errorOnly) = %d, want %d", got, want)
	}
	if got, want := errorOnly[0].Outcome, "failure"; got != want {
		t.Fatalf("errorOnly[0].Outcome = %q, want %q", got, want)
	}

	for _, testCase := range []struct {
		name    string
		summary EventSummary
	}{
		{
			name: "workspace",
			summary: EventSummary{
				ProfileID: store.DefaultProfileID,
				SessionID: "sess-summary", WorkspaceID: "different-workspace",
				Type: "agent_message", AgentName: "coder", Summary: "invalid workspace",
			},
		},
		{
			name: "provider",
			summary: EventSummary{
				ProfileID: store.DefaultProfileID,
				SessionID: "sess-summary", Provider: "different-provider",
				Type: "agent_message", AgentName: "coder", Summary: "invalid provider",
			},
		},
		{
			name: "worktree",
			summary: EventSummary{
				ProfileID: store.DefaultProfileID,
				SessionID: "sess-summary", EventCorrelation: store.EventCorrelation{WorktreeID: "different-worktree"},
				Type: "agent_message", AgentName: "coder", Summary: "invalid worktree",
			},
		},
	} {
		t.Run("Should reject conflicting session "+testCase.name+" projections", func(t *testing.T) {
			err := globalDB.WriteEventSummary(testutil.Context(t), testCase.summary)
			if err == nil || !strings.Contains(err.Error(), testCase.name) {
				t.Fatalf("WriteEventSummary(conflicting %s) error = %v", testCase.name, err)
			}
		})
	}
}

func TestGlobalDBWriteEventSummariesAtomic(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	timestamp := time.Date(2026, 8, 2, 18, 0, 0, 0, time.UTC)
	err := globalDB.WriteEventSummaries(testutil.Context(t), []EventSummary{
		{
			ProfileID: store.DefaultProfileID,
			ID:        "duplicate-summary",
			Type:      "settings.changed",
			Summary:   "first",
			Timestamp: timestamp,
		},
		{
			ProfileID: store.DefaultProfileID,
			ID:        "duplicate-summary",
			Type:      "settings.changed",
			Summary:   "second",
			Timestamp: timestamp,
		},
	})
	if !isSQLiteUniqueConstraint(err) {
		t.Fatalf("WriteEventSummaries(duplicate id) error = %v, want unique identity constraint", err)
	}
	summaries, listErr := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
	)
	if listErr != nil {
		t.Fatalf("ListEventSummaries() error = %v", listErr)
	}
	if len(summaries) != 0 {
		t.Fatalf("ListEventSummaries() = %#v, want no partial batch writes", summaries)
	}
}

func TestGlobalDBWriteEventSummaryAllowsGlobalEvents(t *testing.T) {
	t.Parallel()

	const skillShadowedBody = "" +
		`{"skill_name":"review","old_source":"workspace","new_source":"agent-local",` +
		`"layer_pair":"agent-local>workspace","shadow_kind":"logical_path",` +
		`"resolution_scope":"agent","agent_name":"reviewer"}`

	tests := []struct {
		name      string
		summary   EventSummary
		wantType  string
		wantAgent string
		wantBody  string
	}{
		{
			name: "Should persist settings changed events with content",
			summary: eventSummaryWithContent(EventSummary{
				ProfileID: store.DefaultProfileID,
				Type:      "settings.changed",
				Summary:   "skills settings changed",
				Timestamp: time.Date(2026, 5, 4, 14, 5, 0, 0, time.UTC),
			}, json.RawMessage(`{"section":"skills","source":"http","operation":"patch"}`)),
			wantType: "settings.changed",
			wantBody: `{"section":"skills","source":"http","operation":"patch"}`,
		},
		{
			name: "Should persist skill shadowed events without a session",
			summary: eventSummaryWithContent(EventSummary{
				ProfileID: store.DefaultProfileID,
				Type:      "skill.shadowed",
				AgentName: "reviewer",
				Summary:   "skill review shadowed workspace with agent-local",
				Timestamp: time.Date(2026, 5, 4, 14, 6, 0, 0, time.UTC),
			}, json.RawMessage(skillShadowedBody)),
			wantType:  "skill.shadowed",
			wantAgent: "reviewer",
			wantBody:  skillShadowedBody,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			globalDB := openTestGlobalDB(t)

			if err := globalDB.WriteEventSummary(testutil.Context(t), tt.summary); err != nil {
				t.Fatalf("WriteEventSummary(global event) error = %v", err)
			}

			summaries, err := globalDB.ListEventSummaries(
				testutil.Context(t),
				EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
			)
			if err != nil {
				t.Fatalf("ListEventSummaries() error = %v", err)
			}
			if got, want := len(summaries), 1; got != want {
				t.Fatalf("len(summaries) = %d, want %d", got, want)
			}
			if got := summaries[0].SessionID; got != "" {
				t.Fatalf("summaries[0].SessionID = %q, want empty for global event", got)
			}
			if got, want := summaries[0].Type, tt.wantType; got != want {
				t.Fatalf("summaries[0].Type = %q, want %q", got, want)
			}
			if got, want := summaries[0].AgentName, tt.wantAgent; got != want {
				t.Fatalf("summaries[0].AgentName = %q, want %q", got, want)
			}
			if got, want := string(
				summaries[0].ContentValue(),
			), tt.wantBody; got != want {
				t.Fatalf("summaries[0].Content = %q, want %q", got, want)
			}
		})
	}
}

func TestGlobalDBUpdateTokenStatsAggregation(t *testing.T) {
	t.Parallel()
	t.Run("Should accumulate cache totals while preserving unreported and explicit zero values", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		registerSessionForGlobalTests(t, db, "sess-cache")
		ctx := testutil.Context(t)
		for i, tc := range []struct {
			read, write         *int64
			wantRead, wantWrite *int64
		}{
			{nil, nil, nil, nil},
			{new(int64(4)), nil, new(int64(4)), nil},
			{nil, new(int64(0)), new(int64(4)), new(int64(0))},
			{new(int64(7)), new(int64(5)), new(int64(11)), new(int64(5))},
		} {
			if err := db.UpdateTokenStats(
				ctx,
				TokenStatsUpdate{
					SessionID:        "sess-cache",
					AgentName:        "coder",
					CacheReadTokens:  tc.read,
					CacheWriteTokens: tc.write,
					CostStatus:       "unknown",
					CostSource:       "none",
					Turns:            1,
				},
			); err != nil {
				t.Fatal(err)
			}
			rows, err := db.ListTokenStats(ctx, TokenStatsQuery{SessionID: "sess-cache"})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || !reflect.DeepEqual(rows[0].CacheReadTokens, tc.wantRead) ||
				!reflect.DeepEqual(rows[0].CacheWriteTokens, tc.wantWrite) ||
				rows[0].TurnCount != int64(i+1) {
				t.Fatalf("step %d rows = %#v", i, rows)
			}
		}
	})

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-stats")

	currency := "USD"
	inputA := int64(10)
	outputA := int64(20)
	totalA := int64(30)
	costA := 1.25
	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:    "sess-stats",
		AgentName:    "coder",
		InputTokens:  &inputA,
		OutputTokens: &outputA,
		TotalTokens:  &totalA,
		CostAmount:   &costA,
		CostCurrency: &currency,
		CostStatus:   "actual",
		CostSource:   "agent_reported",
		Turns:        1,
	}); err != nil {
		t.Fatalf("UpdateTokenStats() error = %v", err)
	}

	outputB := int64(5)
	totalB := int64(5)
	costB := 0.75
	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:    "sess-stats",
		AgentName:    "coder",
		OutputTokens: &outputB,
		TotalTokens:  &totalB,
		CostAmount:   &costB,
		CostCurrency: &currency,
		CostStatus:   "actual",
		CostSource:   "agent_reported",
		Turns:        1,
	}); err != nil {
		t.Fatalf("UpdateTokenStats() error = %v", err)
	}

	stats, err := globalDB.ListTokenStats(testutil.Context(t), TokenStatsQuery{SessionID: "sess-stats"})
	if err != nil {
		t.Fatalf("ListTokenStats() error = %v", err)
	}
	if got, want := len(stats), 1; got != want {
		t.Fatalf("len(stats) = %d, want %d", got, want)
	}
	if stats[0].InputTokens == nil || *stats[0].InputTokens != 10 {
		t.Fatalf("InputTokens = %#v, want 10", stats[0].InputTokens)
	}
	if stats[0].OutputTokens == nil || *stats[0].OutputTokens != 25 {
		t.Fatalf("OutputTokens = %#v, want 25", stats[0].OutputTokens)
	}
	if stats[0].TotalTokens == nil || *stats[0].TotalTokens != 35 {
		t.Fatalf("TotalTokens = %#v, want 35", stats[0].TotalTokens)
	}
	if stats[0].TotalCost == nil || *stats[0].TotalCost != 2.0 {
		t.Fatalf("TotalCost = %#v, want 2.0", stats[0].TotalCost)
	}
	if stats[0].CostCurrency == nil || *stats[0].CostCurrency != "USD" {
		t.Fatalf("CostCurrency = %#v, want USD", stats[0].CostCurrency)
	}
	if stats[0].CostStatus != "actual" || stats[0].CostSource != "agent_reported" {
		t.Fatalf("cost provenance = %q/%q, want actual/agent_reported", stats[0].CostStatus, stats[0].CostSource)
	}
	if stats[0].TurnCount != 2 {
		t.Fatalf("TurnCount = %d, want 2", stats[0].TurnCount)
	}

	outputC := int64(1)
	totalC := int64(1)
	costC := 0.05
	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:    "sess-stats",
		AgentName:    "coder",
		OutputTokens: &outputC,
		TotalTokens:  &totalC,
		CostAmount:   &costC,
		CostCurrency: &currency,
		CostStatus:   "estimated",
		CostSource:   "catalog_config",
		Turns:        1,
	}); err != nil {
		t.Fatalf("UpdateTokenStats(conflicting provenance) error = %v", err)
	}
	stats, err = globalDB.ListTokenStats(testutil.Context(t), TokenStatsQuery{SessionID: "sess-stats"})
	if err != nil {
		t.Fatalf("ListTokenStats(after provenance conflict) error = %v", err)
	}
	if stats[0].TotalTokens == nil || *stats[0].TotalTokens != 36 || stats[0].TurnCount != 3 {
		t.Fatalf("token aggregate after provenance conflict = %#v, want 36 tokens over 3 turns", stats[0])
	}
	if stats[0].TotalCost != nil || stats[0].CostCurrency != nil ||
		stats[0].CostStatus != "unknown" || stats[0].CostSource != "none" {
		t.Fatalf("cost aggregate after provenance conflict = %#v, want fail-closed unknown/none", stats[0])
	}

	registerSessionForGlobalTests(t, globalDB, "sess-stats-overflow")
	oneToken := int64(1)
	maxCost := math.MaxFloat64
	for range 2 {
		if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
			SessionID:    "sess-stats-overflow",
			AgentName:    "coder",
			TotalTokens:  &oneToken,
			CostAmount:   &maxCost,
			CostCurrency: &currency,
			CostStatus:   "actual",
			CostSource:   "agent_reported",
			Turns:        1,
		}); err != nil {
			t.Fatalf("UpdateTokenStats(overflow) error = %v", err)
		}
	}
	overflowStats, err := globalDB.ListTokenStats(
		testutil.Context(t),
		TokenStatsQuery{SessionID: "sess-stats-overflow"},
	)
	if err != nil {
		t.Fatalf("ListTokenStats(after overflow) error = %v", err)
	}
	if len(overflowStats) != 1 || overflowStats[0].TotalTokens == nil ||
		*overflowStats[0].TotalTokens != 2 || overflowStats[0].TurnCount != 2 {
		t.Fatalf("token aggregate after overflow = %#v, want 2 tokens over 2 turns", overflowStats)
	}
	if overflowStats[0].TotalCost != nil || overflowStats[0].CostCurrency != nil ||
		overflowStats[0].CostStatus != "unknown" || overflowStats[0].CostSource != "none" {
		t.Fatalf("cost aggregate after overflow = %#v, want fail-closed unknown/none", overflowStats[0])
	}
}

func TestGlobalDBUpdateTokenStatsKeepsPerAgentRows(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-multi-agent")

	input := int64(10)
	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:   "sess-multi-agent",
		AgentName:   "coder",
		InputTokens: &input,
		CostStatus:  "unknown",
		CostSource:  "none",
	}); err != nil {
		t.Fatalf("UpdateTokenStats(coder) error = %v", err)
	}
	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:   "sess-multi-agent",
		AgentName:   "reviewer",
		InputTokens: &input,
		CostStatus:  "unknown",
		CostSource:  "none",
	}); err != nil {
		t.Fatalf("UpdateTokenStats(reviewer) error = %v", err)
	}

	stats, err := globalDB.ListTokenStats(testutil.Context(t), TokenStatsQuery{SessionID: "sess-multi-agent"})
	if err != nil {
		t.Fatalf("ListTokenStats() error = %v", err)
	}
	if got := len(stats); got != 2 {
		t.Fatalf("len(stats) = %d, want 2", got)
	}

	byAgent := make(map[string]TokenStats, len(stats))
	for _, stat := range stats {
		byAgent[stat.AgentName] = stat
	}
	if _, ok := byAgent["coder"]; !ok {
		t.Fatalf("missing coder stats: %#v", stats)
	}
	if _, ok := byAgent["reviewer"]; !ok {
		t.Fatalf("missing reviewer stats: %#v", stats)
	}
}

func TestGlobalDBUpdateSessionStateReturnsNotFoundForMissingSession(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)

	err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
		ID:    "missing",
		State: "stopped",
	})
	if err == nil || !strings.Contains(err.Error(), `session "missing" not found`) {
		t.Fatalf("UpdateSessionState(missing) error = %v, want missing session error", err)
	}
}

func TestGlobalDBUpdateSessionStateRejectsUnmarshalableActivity(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-update-invalid-activity")
	unmarshalableTime := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)

	err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
		ID:    "sess-update-invalid-activity",
		State: "active",
		Liveness: &store.SessionLivenessMeta{
			Activity: &store.SessionActivityMeta{
				TurnStartedAt: &unmarshalableTime,
			},
		},
	})
	if err == nil {
		t.Fatal("UpdateSessionState(unmarshalable activity) error = nil, want marshal failure")
	}
	if !strings.Contains(err.Error(), "store: build update session state") ||
		!strings.Contains(err.Error(), "store: session liveness activity marshal") {
		t.Fatalf("UpdateSessionState(unmarshalable activity) error = %v, want activity marshal context", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}
	if sessions[0].Liveness != nil && sessions[0].Liveness.Activity != nil {
		t.Fatalf(
			"sessions[0].Liveness.Activity = %#v, want failed update to skip activity write",
			sessions[0].Liveness.Activity,
		)
	}
}

func TestGlobalDBListSessionsWrapsInvalidActivityJSONValidation(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-invalid-activity-json")
	if _, err := globalDB.DB().ExecContext(
		testutil.Context(t),
		`UPDATE sessions SET activity_json = ? WHERE id = ?`,
		`{"idle_seconds":-1}`,
		"sess-invalid-activity-json",
	); err != nil {
		t.Fatalf("update invalid activity_json error = %v", err)
	}

	_, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err == nil {
		t.Fatal("ListSessions(invalid activity_json) error = nil, want validation error")
	}
	if !strings.Contains(err.Error(), "store: validate session activity json") ||
		!strings.Contains(err.Error(), "store: session activity idle seconds must be zero or positive") {
		t.Fatalf("ListSessions(invalid activity_json) error = %v, want validation context", err)
	}
}

func TestGlobalDBUpdateSessionStateHandlesStopFields(t *testing.T) {
	t.Parallel()

	t.Run("Should update columns when stop reason is set", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"update-stop-reason",
			filepath.Join(t.TempDir(), "workspace"),
		)
		if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-update-stop",
			AgentName:     "coder",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			State:         "active",
			CreatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
			UpdatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		})); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}

		stopReason := string(store.StopUserCanceled)
		if err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
			ID:            "sess-update-stop",
			State:         "stopped",
			StopReasonSet: true,
			StopReason:    &stopReason,
			StopDetail:    "requested by user",
			UpdatedAt:     time.Date(2026, 4, 3, 13, 2, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("UpdateSessionState() error = %v", err)
		}

		gotStopReason, gotStopDetail := queryStoredSessionStopFields(t, globalDB.db, "sess-update-stop")
		assertOptionalStringEqual(t, gotStopReason, stringPointerForTest(string(store.StopUserCanceled)), "stop_reason")
		assertOptionalStringEqual(t, gotStopDetail, stringPointerForTest("requested by user"), "stop_detail")
	})

	t.Run("Should leave existing columns unchanged when stop reason is missing", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"preserve-stop-reason",
			filepath.Join(t.TempDir(), "workspace"),
		)
		if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-preserve-stop",
			AgentName:     "coder",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			State:         "stopped",
			StopReason:    store.StopTimeout,
			StopDetail:    "deadline exceeded",
			CreatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
			UpdatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		})); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}

		if err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
			ID:        "sess-preserve-stop",
			State:     "orphaned",
			UpdatedAt: time.Date(2026, 4, 3, 13, 5, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("UpdateSessionState() error = %v", err)
		}

		gotStopReason, gotStopDetail := queryStoredSessionStopFields(t, globalDB.db, "sess-preserve-stop")
		assertOptionalStringEqual(t, gotStopReason, stringPointerForTest(string(store.StopTimeout)), "stop_reason")
		assertOptionalStringEqual(t, gotStopDetail, stringPointerForTest("deadline exceeded"), "stop_detail")
	})

	t.Run("Should clear existing columns when stop reason is explicitly nil", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"clear-stop-reason",
			filepath.Join(t.TempDir(), "workspace"),
		)
		if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-clear-stop",
			AgentName:     "coder",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			State:         "stopped",
			StopReason:    store.StopTimeout,
			StopDetail:    "deadline exceeded",
			CreatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
			UpdatedAt:     time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC),
		})); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}

		if err := globalDB.UpdateSessionState(testutil.Context(t), SessionStateUpdate{
			ID:            "sess-clear-stop",
			State:         "active",
			StopReasonSet: true,
			UpdatedAt:     time.Date(2026, 4, 3, 13, 5, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("UpdateSessionState() error = %v", err)
		}

		gotStopReason, gotStopDetail := queryStoredSessionStopFields(t, globalDB.db, "sess-clear-stop")
		assertOptionalStringEqual(t, gotStopReason, nil, "stop_reason")
		assertOptionalStringEqual(t, gotStopDetail, nil, "stop_detail")
	})
}

func TestGlobalDBWritePermissionLogEntry(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	registerSessionForGlobalTests(t, globalDB, "sess-perm")

	if err := globalDB.WritePermissionLog(testutil.Context(t), PermissionLogEntry{
		SessionID:  "sess-perm",
		AgentName:  "coder",
		Action:     "bash",
		Resource:   "/tmp/project",
		Decision:   "allow",
		PolicyUsed: "approve-reads",
		Timestamp:  time.Date(2026, 4, 3, 15, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("WritePermissionLog() error = %v", err)
	}

	entries, err := globalDB.ListPermissionLog(testutil.Context(t), PermissionLogQuery{SessionID: "sess-perm"})
	if err != nil {
		t.Fatalf("ListPermissionLog() error = %v", err)
	}
	if got, want := len(entries), 1; got != want {
		t.Fatalf("len(entries) = %d, want %d", got, want)
	}
	if entries[0].Decision != "allow" || entries[0].PolicyUsed != "approve-reads" {
		t.Fatalf("entry = %#v, want allow/approve-reads", entries[0])
	}
}

func TestGlobalDBReconcileSessions(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	keepWorkspaceID := registerSessionForGlobalTests(t, globalDB, "sess-keep")
	registerSessionForGlobalTests(t, globalDB, "sess-orphan")

	onDisk := []SessionInfo{
		{
			ID:            "sess-keep",
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   keepWorkspaceID,
			State:         "stopped",
			StopReason:    store.StopCompleted,
			CreatedAt:     time.Date(2026, 4, 3, 16, 0, 0, 0, time.UTC),
			ProfileID:     store.DefaultProfileID,
			UpdatedAt:     time.Date(2026, 4, 3, 16, 0, 0, 0, time.UTC),
		},
		{
			ID:            "sess-new",
			AgentName:     "reviewer",
			Provider:      "codex",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID: registerWorkspaceForGlobalTests(
				t,
				globalDB,
				"sess-new-reconciled-workspace",
				filepath.Join(t.TempDir(), "sess-new"),
			),
			State:      "stopped",
			StopReason: store.StopUserCanceled,
			StopDetail: "requested by API",
			CreatedAt:  time.Date(2026, 4, 3, 16, 0, 0, 0, time.UTC),
			ProfileID:  store.DefaultProfileID,
			UpdatedAt:  time.Date(2026, 4, 3, 16, 0, 0, 0, time.UTC),
		},
	}

	result, err := globalDB.ReconcileSessions(testutil.Context(t), onDisk)
	if err != nil {
		t.Fatalf("ReconcileSessions() error = %v", err)
	}
	slices.Sort(result.Indexed)
	slices.Sort(result.Orphaned)
	if !testutil.EqualStringSlices(result.Indexed, []string{"sess-new"}) {
		t.Fatalf("Indexed = %#v, want %#v", result.Indexed, []string{"sess-new"})
	}
	if !testutil.EqualStringSlices(result.Orphaned, []string{"sess-orphan"}) {
		t.Fatalf("Orphaned = %#v, want %#v", result.Orphaned, []string{"sess-orphan"})
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	stateByID := make(map[string]string, len(sessions))
	stopReasonByID := make(map[string]store.StopReason, len(sessions))
	providerByID := make(map[string]string, len(sessions))
	for _, session := range sessions {
		stateByID[session.ID] = session.State
		stopReasonByID[session.ID] = session.StopReason
		providerByID[session.ID] = session.Provider
	}
	if stateByID["sess-new"] != "stopped" {
		t.Fatalf("stateByID[sess-new] = %q, want stopped", stateByID["sess-new"])
	}
	if stopReasonByID["sess-new"] != store.StopUserCanceled {
		t.Fatalf("stopReasonByID[sess-new] = %q, want %q", stopReasonByID["sess-new"], store.StopUserCanceled)
	}
	if providerByID["sess-new"] != "codex" {
		t.Fatalf("providerByID[sess-new] = %q, want codex", providerByID["sess-new"])
	}
	if stateByID["sess-orphan"] != "orphaned" {
		t.Fatalf("stateByID[sess-orphan] = %q, want orphaned", stateByID["sess-orphan"])
	}
}

func TestGlobalDBReconcileSessionsWithArchivedMissingFolder(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		changes bool
	}{
		{name: "Should preserve missing archived sessions during full reconciliation"},
		{name: "Should preserve missing archived sessions during incremental reconciliation", changes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			db := openTestGlobalDB(t)
			workspaceID := registerSessionForGlobalTests(t, db, "sess-archived-missing")
			registerSessionForGlobalTests(t, db, "sess-unarchived-missing")
			if err := db.UpdateSessionState(ctx, SessionStateUpdate{
				ID: "sess-archived-missing", State: "stopped",
			}); err != nil {
				t.Fatalf("UpdateSessionState() error = %v", err)
			}
			archived, err := db.SetSessionArchived(ctx, workspaceID, "sess-archived-missing", true)
			if err != nil {
				t.Fatalf("SetSessionArchived() error = %v", err)
			}

			for range 2 {
				var result store.ReconcileResult
				if tc.changes {
					var changes store.SessionChangeReconcileResult
					changes, err = db.ReconcileSessionChanges(ctx, nil, nil)
					result = changes.ReconcileResult
				} else {
					result, err = db.ReconcileSessions(ctx, nil)
				}
				if err != nil {
					t.Fatalf("reconcile with missing archived folder: %v", err)
				}
				if len(result.Indexed) != 0 || !slices.Equal(result.Orphaned, []string{"sess-unarchived-missing"}) {
					t.Fatalf("reconcile result = %#v, want only unarchived session orphaned", result)
				}
				rows, err := db.ListSessions(ctx, SessionListQuery{
					ID: archived.ID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
					Archive: store.SessionArchiveInclude,
				})
				if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], archived) {
					t.Fatalf("archived session = %#v, %v; want unchanged %#v", rows, err, archived)
				}
			}

			if err := db.DeleteSession(ctx, archived.ID); err != nil {
				t.Fatalf("DeleteSession(archived missing folder) error = %v", err)
			}
			_, err = db.SessionArchivedAt(ctx, workspaceID, archived.ID)
			if !errors.Is(err, store.ErrSessionNotFound) {
				t.Fatalf("SessionArchivedAt(deleted) error = %v, want ErrSessionNotFound", err)
			}
		})
	}
}

func TestGlobalDBReconcileSessionsSkipsDuplicateIDsAndDefaultsTimestamps(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	reconciledAt := time.Date(2026, 4, 3, 16, 30, 0, 0, time.UTC)
	globalDB.now = func() time.Time {
		return reconciledAt
	}

	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"sess-duplicate-reconciled-workspace",
		filepath.Join(t.TempDir(), "sess-duplicate"),
	)
	onDisk := []SessionInfo{
		{
			ID:            "sess-duplicate",
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			ProfileID:     store.DefaultProfileID,
			State:         "stopped",
		},
		{
			ID:            "sess-duplicate",
			AgentName:     "coder",
			Provider:      "codex",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			ProfileID:     store.DefaultProfileID,
			State:         "orphaned",
		},
	}

	result, err := globalDB.ReconcileSessions(testutil.Context(t), onDisk)
	if err != nil {
		t.Fatalf("ReconcileSessions() error = %v", err)
	}
	if !testutil.EqualStringSlices(result.Indexed, []string{"sess-duplicate"}) {
		t.Fatalf("Indexed = %#v, want %#v", result.Indexed, []string{"sess-duplicate"})
	}
	if len(result.Orphaned) != 0 {
		t.Fatalf("Orphaned = %#v, want empty", result.Orphaned)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}

	got := sessions[0]
	if got.Provider != "claude" {
		t.Fatalf("sessions[0].Provider = %q, want claude from first reconcile entry", got.Provider)
	}
	if got.State != "stopped" {
		t.Fatalf("sessions[0].State = %q, want stopped from first reconcile entry", got.State)
	}
	if !got.CreatedAt.Equal(reconciledAt) {
		t.Fatalf("sessions[0].CreatedAt = %v, want %v", got.CreatedAt, reconciledAt)
	}
	if !got.UpdatedAt.Equal(reconciledAt) {
		t.Fatalf("sessions[0].UpdatedAt = %v, want %v", got.UpdatedAt, reconciledAt)
	}
}

func openTestGlobalDB(t *testing.T) *GlobalDB {
	t.Helper()

	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	copyCurrentSchemaGlobalDBSeed(t, path)
	return openCurrentSchemaGlobalDBForTest(testutil.Context(t), t, path)
}

func openFreshTestGlobalDB(t *testing.T) *GlobalDB {
	t.Helper()

	return openCurrentSchemaGlobalDBForTest(testutil.Context(t), t, filepath.Join(t.TempDir(), GlobalDatabaseName))
}

func openCurrentSchemaGlobalDBForTest(ctx context.Context, t *testing.T, path string) *GlobalDB {
	t.Helper()

	sessionsDir := filepath.Join(filepath.Dir(path), "sessions")
	globalDB, err := OpenGlobalDB(
		ctx,
		path,
		defaultTestDaemonUpgradeAuthority(path),
		WithSessionEventMetadataOpener(sessiondb.NewEventMetadataOpener(sessionsDir)),
	)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return globalDB
}

func openGlobalDBForTest(t *testing.T, path string) *GlobalDB {
	t.Helper()

	if !needsGlobalMigrationUpgradeSlot(t.Context(), t, path) {
		return openCurrentSchemaGlobalDBForTest(testutil.Context(t), t, path)
	}
	sessionsDir := filepath.Join(filepath.Dir(path), "sessions")
	globalDB, err := openGlobalMigrationUpgradeWithSlot(
		t.Context(),
		t,
		path,
		true,
		WithSessionEventMetadataOpener(sessiondb.NewEventMetadataOpener(sessionsDir)),
	)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return globalDB
}

func copyCurrentSchemaGlobalDBSeed(t *testing.T, targetPath string) {
	t.Helper()

	if testGlobalDBCurrentSchemaSeedPath == "" {
		t.Fatal("globaldb current schema seed path is empty")
	}
	for _, suffix := range []string{"", "-wal", "-shm", ".telemetry.db", ".telemetry.db-wal", ".telemetry.db-shm"} {
		sourcePath := testGlobalDBCurrentSchemaSeedPath + suffix
		data, err := os.ReadFile(sourcePath)
		if err != nil {
			if suffix != "" && errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatalf("ReadFile(%q) error = %v", sourcePath, err)
		}
		if err := os.WriteFile(targetPath+suffix, data, 0o600); err != nil {
			t.Fatalf("WriteFile(%q) error = %v", targetPath+suffix, err)
		}
	}
}

func registerSessionForGlobalTests(t *testing.T, globalDB *GlobalDB, sessionID string) string {
	t.Helper()

	now := time.Date(2026, 4, 3, 13, 0, 0, 0, time.UTC)
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		sessionID+"-workspace",
		filepath.Join(t.TempDir(), sessionID),
	)
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ID:            sessionID,
		ProfileID:     store.DefaultProfileID,
		AgentName:     "coder",
		Provider:      "claude",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     now,
		UpdatedAt:     now,
	})); err != nil {
		t.Fatalf("RegisterSession(%q) error = %v", sessionID, err)
	}
	return workspaceID
}

func insertWorkspaceForGlobalTests(
	t *testing.T,
	globalDB *GlobalDB,
	ws compozyworkspace.Workspace,
) compozyworkspace.Workspace {
	t.Helper()

	if strings.TrimSpace(ws.RootDir) == "" {
		t.Fatal("insertWorkspaceForGlobalTests() requires RootDir")
	}
	if err := os.MkdirAll(ws.RootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", ws.RootDir, err)
	}
	if ws.CreatedAt.IsZero() {
		ws.CreatedAt = time.Date(2026, 4, 3, 9, 0, 0, 0, time.UTC)
	}
	if ws.UpdatedAt.IsZero() {
		ws.UpdatedAt = ws.CreatedAt
	}
	if err := globalDB.InsertWorkspace(testutil.Context(t), ws); err != nil {
		t.Fatalf("InsertWorkspace(%q) error = %v", ws.ID, err)
	}
	return ws
}

func registerWorkspaceForGlobalTests(t *testing.T, globalDB *GlobalDB, name string, rootDir string) string {
	t.Helper()

	workspace := insertWorkspaceForGlobalTests(t, globalDB, compozyworkspace.Workspace{
		ID:        "ws-" + strings.ReplaceAll(name, " ", "-"),
		RootDir:   rootDir,
		Name:      name,
		CreatedAt: time.Date(2026, 4, 3, 9, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 4, 3, 9, 0, 0, 0, time.UTC),
	})
	return workspace.ID
}

func assertEventSummaryIDs(t *testing.T, globalDB *GlobalDB, want []string) {
	t.Helper()

	events, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries() error = %v", err)
	}
	got := make([]string, 0, len(events))
	for _, event := range events {
		got = append(got, event.ID)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("event summary ids = %#v, want %#v", got, want)
	}
}

func assertTokenStatAgents(t *testing.T, globalDB *GlobalDB, want []string) {
	t.Helper()

	stats, err := globalDB.ListTokenStats(testutil.Context(t), TokenStatsQuery{})
	if err != nil {
		t.Fatalf("ListTokenStats() error = %v", err)
	}
	got := make([]string, 0, len(stats))
	for _, stat := range stats {
		got = append(got, stat.AgentName)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("token stat agents = %#v, want %#v", got, want)
	}
}

func assertPermissionLogIDs(t *testing.T, globalDB *GlobalDB, want []string) {
	t.Helper()

	entries, err := globalDB.ListPermissionLog(testutil.Context(t), PermissionLogQuery{})
	if err != nil {
		t.Fatalf("ListPermissionLog() error = %v", err)
	}
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.ID)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("permission log ids = %#v, want %#v", got, want)
	}
}

func assertWorkspaceEqual(t *testing.T, got compozyworkspace.Workspace, want compozyworkspace.Workspace) {
	t.Helper()

	if got.ID != want.ID ||
		got.RootDir != want.RootDir ||
		got.Name != want.Name ||
		got.DefaultAgent != want.DefaultAgent ||
		!got.CreatedAt.Equal(want.CreatedAt) ||
		!got.UpdatedAt.Equal(want.UpdatedAt) ||
		!testutil.EqualStringSlices(got.AdditionalDirs, want.AdditionalDirs) {
		t.Fatalf("workspace = %#v, want %#v", got, want)
	}
}

func assertTableColumns(t *testing.T, db *sql.DB, table string, want []string) {
	t.Helper()

	rows, err := db.QueryContext(testutil.Context(t), "PRAGMA table_info("+table+")")
	if err != nil {
		t.Fatalf("QueryContext(table_info %q) error = %v", table, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Fatalf("rows.Close(table_info %q) error = %v", table, closeErr)
		}
	}()

	got := make([]string, 0)
	for rows.Next() {
		var (
			cid        int
			name       string
			columnType string
			notNull    int
			defaultVal sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultVal, &primaryKey); err != nil {
			t.Fatalf("Scan(table_info %q) error = %v", table, err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err(table_info %q) error = %v", table, err)
	}

	if !testutil.EqualStringSlices(got, want) {
		t.Fatalf("columns(%s) = %#v, want %#v", table, got, want)
	}
}

func queryStoredSessionStopFields(t *testing.T, db *sql.DB, sessionID string) (*string, *string) {
	t.Helper()

	var stopReason sql.NullString
	var stopDetail sql.NullString
	if err := db.QueryRowContext(testutil.Context(t), `SELECT stop_reason, stop_detail FROM sessions WHERE id = ?`, sessionID).
		Scan(&stopReason, &stopDetail); err != nil {
		t.Fatalf("QueryRowContext(stop fields %q) error = %v", sessionID, err)
	}
	return store.NullString(stopReason), store.NullString(stopDetail)
}

func assertOptionalStringEqual(t *testing.T, got *string, want *string, field string) {
	t.Helper()

	switch {
	case got == nil && want == nil:
		return
	case got == nil || want == nil:
		t.Fatalf("%s = %#v, want %#v", field, got, want)
	case *got != *want:
		t.Fatalf("%s = %q, want %q", field, *got, *want)
	}
}

func stringPointerForTest(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	return new(value)
}

func ptrTime(value time.Time) *time.Time {
	return new(value.UTC())
}

func assertTablesPresent(t *testing.T, db *sql.DB, want ...string) {
	t.Helper()

	rows, err := db.QueryContext(testutil.Context(t), `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("QueryContext(sqlite_master) error = %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Errorf("rows.Close() error = %v", closeErr)
		}
	}()

	got := make(map[string]struct{})
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr != nil {
			t.Fatalf("rows.Scan() error = %v", scanErr)
		}
		got[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err() = %v", err)
	}

	for _, table := range want {
		if _, ok := got[table]; !ok {
			t.Fatalf("table %q missing from sqlite_master: %#v", table, got)
		}
	}
}

func assertJournalModeWAL(t *testing.T, db *sql.DB) {
	t.Helper()

	var journalMode string
	if err := db.QueryRowContext(testutil.Context(t), `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatalf("QueryRowContext(PRAGMA journal_mode) error = %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("PRAGMA journal_mode = %q, want wal", journalMode)
	}
}

func assertSynchronousNormal(t *testing.T, db *sql.DB) {
	t.Helper()

	var synchronous int
	if err := db.QueryRowContext(testutil.Context(t), `PRAGMA synchronous`).Scan(&synchronous); err != nil {
		t.Fatalf("QueryRowContext(PRAGMA synchronous) error = %v", err)
	}
	if synchronous != 1 {
		t.Fatalf("PRAGMA synchronous = %d, want 1 (NORMAL)", synchronous)
	}
}

func TestPermissionInitiatorSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve unknown defaults and snapshot the session initiator", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		_, id := registerHeartbeatWorkspaceAndSession(t, db, "initiator", "initiator-session")
		var kind, actor string
		if err := db.DB().
			QueryRowContext(t.Context(), `SELECT initiator_kind, initiator_id FROM sessions WHERE id=?`, id).
			Scan(&kind, &actor); err != nil {
			t.Fatal(err)
		}
		if kind != "" || actor != "" {
			t.Fatalf("unknown initiator = %q/%q", kind, actor)
		}
		write := func(key string) {
			t.Helper()
			if err := db.WritePermissionLog(
				t.Context(),
				store.PermissionLogEntry{
					ID:         key,
					SessionID:  id,
					AgentName:  "coder",
					Action:     "execute",
					Resource:   "terminal",
					Decision:   "reject_once",
					PolicyUsed: "interactive",
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		write("unknown-decision")
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE sessions SET initiator_kind='automation', initiator_id='automation-1' WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
		write("automated-decision")
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE sessions SET initiator_kind='human', initiator_id='operator-1' WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ListPermissionLog(t.Context(), store.PermissionLogQuery{SessionID: id, Limit: 10})
		if err != nil || len(rows) != 2 {
			t.Fatalf("permission rows = %#v, %v", rows, err)
		}
		for _, row := range rows {
			if row.ID == "automated-decision" {
				if row.InitiatorKind != "automation" || row.InitiatorID != "automation-1" {
					t.Fatalf("snapshot = %#v", row)
				}
			} else if row.InitiatorKind != "" || row.InitiatorID != "" {
				t.Fatalf("unknown snapshot = %#v", row)
			}
		}
	})
}

func TestPermissionLogUnattended(t *testing.T) {
	t.Parallel()
	t.Run("Should filter persisted initiators before applying the limit", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		_, id := registerHeartbeatWorkspaceAndSession(t, db, "unattended", "unattended-session")
		kinds := []string{"", "human", "app", "agent_session", "automation", "daemon", "extension"}
		for i, kind := range kinds {
			if _, err := db.DB().
				ExecContext(t.Context(), `UPDATE sessions SET initiator_kind=?, initiator_id=? WHERE id=?`, kind, kind, id); err != nil {
				t.Fatal(err)
			}
			if err := db.WritePermissionLog(t.Context(), store.PermissionLogEntry{
				ID: fmt.Sprintf(
					"decision-%d",
					i,
				),
				SessionID:  id,
				AgentName:  "coder",
				Action:     "execute",
				Resource:   "terminal",
				Decision:   "reject_once",
				PolicyUsed: "interactive",
				Timestamp:  time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC),
			}); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.ListPermissionLog(
			t.Context(),
			store.PermissionLogQuery{SessionID: id, Unattended: true, Limit: 3},
		)
		if err != nil || len(rows) != 3 {
			t.Fatalf("unattended rows = %#v, %v", rows, err)
		}
		for i, row := range rows {
			if row.InitiatorKind != kinds[i+4] {
				t.Fatalf("row %d initiator = %q, want %q", i, row.InitiatorKind, kinds[i+4])
			}
		}
		rows, err = db.ListPermissionLog(t.Context(), store.PermissionLogQuery{SessionID: id, Limit: 10})
		if err != nil || len(rows) != len(kinds) {
			t.Fatalf("unfiltered rows = %#v, %v", rows, err)
		}
		rows, err = db.ListPermissionLog(
			t.Context(),
			store.PermissionLogQuery{SessionID: id, Unattended: true, Decision: "allow_once", Limit: 3},
		)
		if err != nil || len(rows) != 0 {
			t.Fatalf("decision-filtered rows = %#v, %v", rows, err)
		}
	})
}

func TestPermissionDailyRollups(t *testing.T) {
	t.Parallel()
	t.Run("Should aggregate the complete scoped population by UTC day agent and decision", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace, id := registerHeartbeatWorkspaceAndSession(t, db, "rollup", "rollup-session")
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for i, kind := range []string{"automation", "daemon", "human", "extension"} {
			if _, err := db.DB().
				ExecContext(t.Context(), `UPDATE sessions SET initiator_kind=? WHERE id=?`, kind, id); err != nil {
				t.Fatal(err)
			}
			if err := db.WritePermissionLog(
				t.Context(),
				store.PermissionLogEntry{
					ID:         fmt.Sprintf("rollup-%d", i),
					SessionID:  id,
					AgentName:  "coder",
					Action:     "execute",
					Resource:   "terminal",
					Decision:   "deny",
					PolicyUsed: "interactive",
					Timestamp:  start.Add(time.Duration(i) * time.Hour),
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		query := store.PermissionRollupQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace,
			Since:       start,
			Until:       start.Add(24 * time.Hour),
		}
		rows, err := db.PermissionDailyRollups(t.Context(), query)
		if err != nil || len(rows) != 1 || rows[0].Count != 4 || rows[0].Day != "2026-01-01" ||
			rows[0].AgentName != "coder" ||
			rows[0].Decision != "deny" {
			t.Fatalf("rollups = %#v, %v", rows, err)
		}
		query.Unattended = true
		rows, err = db.PermissionDailyRollups(t.Context(), query)
		if err != nil || len(rows) != 1 || rows[0].Count != 3 {
			t.Fatalf("unattended rollups = %#v, %v", rows, err)
		}
		entries, err := db.PermissionEntries(
			t.Context(),
			store.PermissionEntriesQuery{PermissionRollupQuery: query, Limit: 2},
		)
		if err != nil || len(entries) != 2 || entries[0].ID != "rollup-3" || entries[0].InitiatorKind != "extension" {
			t.Fatalf("unattended entries = %#v, %v", entries, err)
		}
		foreign, err := db.PermissionEntries(
			t.Context(),
			store.PermissionEntriesQuery{
				ReadScope: store.ReadScope{ProfileID: "other-profile"},
				Since:     start,
				Until:     start.Add(24 * time.Hour),
				Limit:     10,
			},
		)
		if err != nil || len(foreign) != 0 {
			t.Fatalf("foreign entries = %#v, %v", foreign, err)
		}
		query.ReadScope.ProfileID = "other-profile"
		rows, err = db.PermissionDailyRollups(t.Context(), query)
		if err != nil || len(rows) != 0 {
			t.Fatalf("foreign profile rollups = %#v, %v", rows, err)
		}
		query.ReadScope = store.ReadScope{}
		if _, err := db.PermissionDailyRollups(t.Context(), query); err == nil {
			t.Fatal("implicit profile scope accepted")
		}
	})
	t.Run("Should count each decision in its calendar day of the requested zone", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace, id := registerHeartbeatWorkspaceAndSession(t, db, "rollup-zone", "rollup-zone-session")
		for i, at := range []time.Time{
			time.Date(2026, 1, 1, 18, 14, 59, 0, time.UTC),
			time.Date(2026, 1, 1, 18, 15, 0, 0, time.UTC),
			time.Date(2026, 1, 2, 2, 59, 59, 0, time.UTC),
			time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC),
		} {
			if err := db.WritePermissionLog(
				t.Context(),
				store.PermissionLogEntry{
					ID:         fmt.Sprintf("rollup-zone-%d", i),
					SessionID:  id,
					AgentName:  "coder",
					Action:     "execute",
					Resource:   "terminal",
					Decision:   "deny",
					PolicyUsed: "interactive",
					Timestamp:  at,
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			zone          string
			first, second int64
		}{
			{"", 2, 2},
			{"America/Sao_Paulo", 3, 1},
			{"Asia/Kathmandu", 1, 3},
		} {
			query := store.PermissionRollupQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspace,
				Since:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				Until:       time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC),
			}
			if tc.zone != "" {
				loc, err := time.LoadLocation(tc.zone)
				if err != nil {
					t.Fatal(err)
				}
				query.Location = loc
			}
			rows, err := db.PermissionDailyRollups(t.Context(), query)
			if err != nil {
				t.Fatal(err)
			}
			want := []store.PermissionDailyRollup{
				{Day: "2026-01-01", AgentName: "coder", Decision: "deny", Count: tc.first},
				{Day: "2026-01-02", AgentName: "coder", Decision: "deny", Count: tc.second},
			}
			if !slices.Equal(rows, want) {
				t.Fatalf("rollups in %q = %#v, want %#v", tc.zone, rows, want)
			}
		}
	})
}

func withUpgradeTargetVersion(version int64) OpenOption {
	return func(config *openConfig) {
		config.upgradeTargetVersion = version
	}
}

func TestOpenGlobalDBAtHeadFastPath(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve runtime pragmas, rows, and telemetry binding across at-head reopen", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)

		first, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		ws := compozyworkspace.Workspace{
			ID:        "ws-fastpath",
			RootDir:   t.TempDir(),
			Name:      "fastpath",
			CreatedAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
		}
		if err := first.InsertWorkspace(ctx, ws); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened) error = %v", closeErr)
			}
		})

		var journalMode string
		if err := reopened.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
			t.Fatalf("PRAGMA journal_mode error = %v", err)
		}
		if !strings.EqualFold(journalMode, "wal") {
			t.Fatalf("PRAGMA journal_mode = %q, want wal", journalMode)
		}
		assertSQLInt64(ctx, t, reopened.db, `PRAGMA foreign_keys`, 1)
		assertSQLInt64(ctx, t, reopened.db, `PRAGMA synchronous`, 1)
		assertSQLInt64(ctx, t, reopened.db, `PRAGMA wal_autocheckpoint`, 0)

		loaded, err := reopened.GetWorkspace(ctx, ws.ID)
		if err != nil || loaded.ID != ws.ID || loaded.Name != ws.Name {
			t.Fatalf("GetWorkspace(reopened) = %#v, %v; want %q", loaded, err, ws.ID)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if reopened.telemetry == nil {
			t.Fatal("reopened telemetry handle = nil, want open telemetrydb")
		}
	})

	t.Run("Should refuse legacy, ahead, corrupt, and missing-telemetry databases fail-closed", func(t *testing.T) {
		t.Parallel()

		t.Run("Should refuse legacy database without mutating bytes or creating sidecars", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			legacyPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
			seedDB, err := sql.Open(sqliteDriverName, legacyPath)
			if err != nil {
				t.Fatalf("sql.Open(legacy) error = %v", err)
			}
			if _, err := seedDB.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER)`); err != nil {
				if closeErr := seedDB.Close(); closeErr != nil {
					t.Errorf("close legacy seed after error: %v", closeErr)
				}
				t.Fatalf("seed legacy table: %v", err)
			}
			if err := seedDB.Close(); err != nil {
				t.Fatalf("close legacy seed: %v", err)
			}
			beforeBytes, err := os.ReadFile(legacyPath)
			if err != nil {
				t.Fatalf("read legacy file before open: %v", err)
			}
			if _, err := OpenGlobalDB(ctx, legacyPath); !errors.Is(err, store.ErrLegacyDatabase) {
				t.Fatalf("OpenGlobalDB(legacy) error = %v, want ErrLegacyDatabase", err)
			}
			afterBytes, err := os.ReadFile(legacyPath)
			if err != nil {
				t.Fatalf("read legacy file after open: %v", err)
			}
			if !bytes.Equal(beforeBytes, afterBytes) {
				t.Fatal("refused legacy database was mutated on open")
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if _, statErr := os.Stat(legacyPath + suffix); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("refused legacy sidecar %s stat error = %v, want ErrNotExist", suffix, statErr)
				}
			}
		})

		t.Run("Should refuse ahead-of-head database with ErrSchemaAhead", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			aheadPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
			copyCurrentSchemaGlobalDBSeed(t, aheadPath)
			aheadDB, err := sql.Open(sqliteDriverName, aheadPath)
			if err != nil {
				t.Fatalf("sql.Open(ahead) error = %v", err)
			}
			if _, err := aheadDB.ExecContext(
				ctx,
				`INSERT INTO goose_db_version_global (version_id, is_applied) VALUES (999999, 1)`,
			); err != nil {
				if closeErr := aheadDB.Close(); closeErr != nil {
					t.Errorf("close ahead seed after error: %v", closeErr)
				}
				t.Fatalf("seed ahead version: %v", err)
			}
			if err := aheadDB.Close(); err != nil {
				t.Fatalf("close ahead seed: %v", err)
			}
			if _, err := OpenGlobalDB(ctx, aheadPath); !errors.Is(err, store.ErrSchemaAhead) {
				t.Fatalf("OpenGlobalDB(ahead) error = %v, want ErrSchemaAhead", err)
			}
		})

		t.Run("Should refuse corrupt database file with ErrSQLiteCorrupt", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			corruptPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
			if err := os.WriteFile(corruptPath, []byte("not-a-valid-sqlite-header"), 0o600); err != nil {
				t.Fatalf("write corrupt file: %v", err)
			}
			if _, err := OpenGlobalDB(ctx, corruptPath); !errors.Is(err, store.ErrSQLiteCorrupt) {
				t.Fatalf("OpenGlobalDB(corrupt) error = %v, want ErrSQLiteCorrupt", err)
			}
		})

		t.Run(
			"Should refuse at-head database with missing sibling telemetry without recreating it",
			func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				missingTelPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
				copyCurrentSchemaGlobalDBSeed(t, missingTelPath)
				telPath := telemetrydb.Path(missingTelPath)
				for _, suffix := range []string{"", "-wal", "-shm"} {
					if rmErr := os.Remove(telPath + suffix); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
						t.Fatalf("remove telemetry%s: %v", suffix, rmErr)
					}
				}
				if _, err := OpenGlobalDB(ctx, missingTelPath); err == nil ||
					!strings.Contains(err.Error(), "relocated telemetry database is required") {
					t.Fatalf(
						"OpenGlobalDB(missing telemetry) error = %v, want relocated telemetry database is required",
						err,
					)
				}
				if _, statErr := os.Stat(telPath); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("missing telemetry file stat error = %v, want ErrNotExist (must not recreate)", statErr)
				}
			},
		)

		t.Run("Should refuse at-head database with pre-runtime session metadata", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			metaPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
			copyCurrentSchemaGlobalDBSeed(t, metaPath)
			sessionDir := filepath.Join(filepath.Dir(metaPath), "sessions", "sess-legacy")
			if err := os.MkdirAll(sessionDir, 0o755); err != nil {
				t.Fatalf("mkdir session dir: %v", err)
			}
			if err := os.WriteFile(
				store.SessionMetaFile(sessionDir),
				[]byte(`{"id":"sess-legacy"}`),
				0o600,
			); err != nil {
				t.Fatalf("write legacy session metadata: %v", err)
			}
			if _, err := OpenGlobalDB(ctx, metaPath); !errors.Is(err, store.ErrSessionMetadataSchemaBehind) {
				t.Fatalf("OpenGlobalDB(pre-runtime session meta) error = %v, want ErrSessionMetadataSchemaBehind", err)
			}
		})
	})

	t.Run("Should gate at-head fast path and fall back when a fresh database is opened", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		defaultCfg := newOpenConfig(nil)
		targetedCfg := newOpenConfig([]OpenOption{withUpgradeTargetVersion(236)})
		for _, tc := range []struct {
			name     string
			plan     store.MigrationPlanSummary
			copied   bool
			cfg      *openConfig
			wantFast bool
		}{
			{
				name:     "Should allow fast path on an at-head steady-state database",
				plan:     store.MigrationPlanSummary{DatabaseExists: true, Version: 254, HeadVersion: 254, Pending: 0},
				cfg:      defaultCfg,
				wantFast: true,
			},
			{
				name:     "Should reject fast path on an absent fresh database",
				plan:     store.MigrationPlanSummary{DatabaseExists: false, Version: 0, HeadVersion: 254, Pending: 254},
				cfg:      defaultCfg,
				wantFast: false,
			},
			{
				name:     "Should reject fast path when database is behind head",
				plan:     store.MigrationPlanSummary{DatabaseExists: true, Version: 253, HeadVersion: 254, Pending: 1},
				cfg:      defaultCfg,
				wantFast: false,
			},
			{
				name:     "Should reject fast path when database was upgraded via copy",
				plan:     store.MigrationPlanSummary{DatabaseExists: true, Version: 254, HeadVersion: 254, Pending: 0},
				copied:   true,
				cfg:      defaultCfg,
				wantFast: false,
			},
			{
				name:     "Should reject fast path when an explicit target version is configured",
				plan:     store.MigrationPlanSummary{DatabaseExists: true, Version: 254, HeadVersion: 254, Pending: 0},
				cfg:      targetedCfg,
				wantFast: false,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if got := canOpenGlobalSQLiteAtHead(tc.plan, tc.copied, tc.cfg); got != tc.wantFast {
					t.Fatalf("canOpenGlobalSQLiteAtHead(%s) = %t, want %t", tc.name, got, tc.wantFast)
				}
			})
		}

		// Simulating a TOCTOU swap: calling openAtHeadGlobalSQLite on an empty file must signal fallback cleanly.
		freshPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, current, err := openAtHeadGlobalSQLite(ctx, freshPath, filepath.Dir(freshPath), defaultCfg)
		if err != nil || current || db != nil {
			if db != nil {
				if closeErr := db.Close(); closeErr != nil {
					t.Errorf("close unexpected db handle: %v", closeErr)
				}
			}
			t.Fatalf("openAtHeadGlobalSQLite(fresh) = (%v, %t, %v), want (nil, false, nil)", db, current, err)
		}
		bootstrapped, err := OpenGlobalDB(ctx, freshPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(fresh after fallback) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := bootstrapped.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(bootstrapped) error = %v", closeErr)
			}
		})
		status, err := store.Status(ctx, bootstrapped.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(bootstrapped) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})

	t.Run("Should complete pending usage cost repair on an at-head database", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)

		seedDB, err := sql.Open(sqliteDriverName, path)
		if err != nil {
			t.Fatalf("sql.Open(seed) error = %v", err)
		}
		if _, err := seedDB.ExecContext(
			ctx,
			`INSERT INTO usage_cost_repair_state (singleton, pending) VALUES (1, 1)
			 ON CONFLICT(singleton) DO UPDATE SET pending = 1`,
		); err != nil {
			if closeErr := seedDB.Close(); closeErr != nil {
				t.Errorf("close seed after error: %v", closeErr)
			}
			t.Fatalf("mark usage_cost_repair_state pending: %v", err)
		}
		if err := seedDB.Close(); err != nil {
			t.Fatalf("close seed: %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(pending repair) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened) error = %v", closeErr)
			}
		})
		assertSQLInt64(ctx, t, reopened.db, `SELECT pending FROM usage_cost_repair_state WHERE singleton = 1`, 0)
	})
}

func TestTerminalRecordTransitions(t *testing.T) {
	t.Parallel()
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	scope := terminal.RecordScope{WorkspaceID: "ws", ProfileID: store.DefaultProfileID}
	record := func(n int) terminal.Record {
		return terminal.Record{
			ID:          terminal.ID(fmt.Sprintf("term-%012d", n)),
			WorkspaceID: scope.WorkspaceID,
			ProfileID:   scope.ProfileID,
			Run:         1,
			Mode:        terminal.ModePipe,
			OwnerKind:   "operator",
			InstanceID:  "before",
			StartedAt:   now.Add(-time.Hour),
			SeqLimit:    terminal.SequenceBlock,
			LaunchJSON:  `{"argv":["echo"]}`,
		}
	}
	t.Run("Should stop automatic retries after creation without a saved identity [IT-063]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		r := record(1)
		r.Restartable = true
		if err := db.ReserveTerminalRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		if _, err := db.EndTerminalRuns(ctx, r.InstanceID, terminal.DaemonRestarted, now); err != nil {
			t.Fatal(err)
		}
		for i, started := range []bool{false, true} {
			r.Run++
			r.SeqBase, r.SeqLimit = r.SeqLimit, r.SeqLimit+terminal.SequenceBlock
			r.Relaunch = &terminal.RelaunchInfo{State: terminal.RelaunchStarting}
			r.Window = &terminal.RelaunchWindow{Attempts: i + 1, FirstAttempt: now, LostAt: now}
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
			change := terminal.RunChange{Reason: terminal.DidNotStart, ProcessStarted: started, At: now}
			ok, err := db.AdvanceTerminalRun(ctx, r.RunRef, terminal.Launching, terminal.EndedState, change)
			if err != nil || !ok {
				t.Fatalf("failed start transition = %t, %v", ok, err)
			}
			rows, err := db.ListEndedTerminalRecords(ctx, scope)
			if err != nil || len(rows) != 1 || rows[0].Relaunch == nil || rows[0].Window == nil ||
				*rows[0].Window != *r.Window || rows[0].PID != 0 || rows[0].EndReason != terminal.DidNotStart {
				t.Fatalf("failed run = %+v, %v", rows, err)
			}
			want := terminal.RelaunchInfo{State: terminal.RelaunchPending}
			if started {
				want.State, want.Reason = terminal.RelaunchStopped, "previous_process_uncertain"
			}
			if *rows[0].Relaunch != want {
				t.Fatalf("relaunch = %+v, want %+v", rows[0].Relaunch, want)
			}
		}
		r.Run++
		r.SeqBase, r.SeqLimit = r.SeqLimit, r.SeqLimit+terminal.SequenceBlock
		if err := db.ReserveTerminalRun(ctx, r); err == nil {
			t.Fatal("automatic retry replaced an uncertain process")
		}
		r.Relaunch, r.Window = nil, nil
		if err := db.ReserveTerminalRun(ctx, r); err != nil {
			t.Fatalf("manual start: %v", err)
		}
	})
	t.Run("Should keep readiness and refusal results on the matching run [IT-060, IT-062]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		for i, result := range []terminal.RelaunchInfo{
			{State: terminal.RelaunchStopped, Reason: "port_in_use", Process: "server", Port: 5173},
			{State: terminal.RelaunchReady, Port: 5173},
			{State: terminal.RelaunchUnconfirmed, Port: 5173},
		} {
			r := record(i + 1)
			r.Restartable = true
			r.Ready = &terminal.ReadyCheck{Port: result.Port}
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
			if _, err := db.EndTerminalRuns(ctx, r.InstanceID, terminal.DaemonRestarted, now); err != nil {
				t.Fatal(err)
			}
			if result.State != terminal.RelaunchStopped {
				r.Run++
				r.SeqBase, r.SeqLimit = r.SeqLimit, r.SeqLimit+terminal.SequenceBlock
				r.Relaunch = &terminal.RelaunchInfo{State: terminal.RelaunchStarting}
				if err := db.ReserveTerminalRun(ctx, r); err != nil {
					t.Fatal(err)
				}
				start := terminal.RunChange{PID: 42, ProcessStartedAt: now}
				if ok, err := db.AdvanceTerminalRun(
					ctx,
					r.RunRef,
					terminal.Launching,
					terminal.Live,
					start,
				); err != nil ||
					!ok {
					t.Fatalf("activate: %v, %v", ok, err)
				}
			}
			if err := db.UpdateTerminalRelaunch(ctx, r.RunRef, result); err != nil {
				t.Fatal(err)
			}
			active := scope
			active.ID, active.IncludeActive = r.ID, true
			rows, err := db.ListEndedTerminalRecords(ctx, active)
			if err != nil || len(rows) != 1 || rows[0].Relaunch == nil || *rows[0].Relaunch != result {
				t.Fatalf("want %+v, got %+v, %v", result, rows, err)
			}
			if err := db.UpdateTerminalRelaunch(ctx, r.RunRef, result); err == nil {
				t.Fatal("accepted a second decision")
			}
		}
	})
	t.Run("Should settle only inactive terminal items after a crash [IT-063]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		const id = "rst-crash"
		if err := db.OpenRestart(ctx, store.DaemonRestart{ID: id, Kind: "crash"}); err != nil {
			t.Fatal(err)
		}
		for n := 1; n <= 4; n++ {
			r := record(n)
			if err := db.PutRestartItem(ctx, store.DaemonRestartItem{
				RestartID: id, Kind: "terminal", ItemID: string(r.ID), WorkspaceID: r.WorkspaceID,
				ProfileID: r.ProfileID, Outcome: store.RestartItemPending,
			}); err != nil {
				t.Fatal(err)
			}
			if n == 4 {
				continue // Retention removed this record.
			}
			r.Restartable = true
			if n == 1 {
				r.Relaunch = &terminal.RelaunchInfo{State: terminal.RelaunchStarting}
				r.Window = &terminal.RelaunchWindow{Attempts: 3, FirstAttempt: now, LostAt: now}
			}
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.EndTerminalRuns(ctx, "", terminal.DaemonCrashed, now); err != nil {
			t.Fatal(err)
		}
		if err := db.MarkTerminalRestartable(ctx, record(2).RunRef, false); err != nil {
			t.Fatal(err)
		}
		if err := db.MarkRestartReady(ctx, id, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := db.SettleInactiveTerminalRestarts(ctx, id); err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"ended:attempt_limit", "ended:disabled", "pending:", "ended:"} {
			var got string
			err := db.ReadDB().QueryRowContext(ctx, `SELECT outcome || ':' || reason FROM daemon_restart_items
				WHERE restart_id = ? AND kind = 'terminal' AND item_id = ?`, id, record(i+1).ID).Scan(&got)
			if err != nil || got != want {
				t.Fatalf("terminal %d: got %q, want %q, error %v", i+1, got, want, err)
			}
		}
		const settled = `SELECT COUNT(*) FROM daemon_restarts WHERE id = 'rst-crash' AND settled_at <> ''`
		assertSQLInt64(ctx, t, db.ReadDB(), settled, 0)
		if err := db.MarkTerminalRestartable(ctx, record(3).RunRef, false); err != nil {
			t.Fatal(err)
		}
		if err := db.SettleInactiveTerminalRestarts(ctx, id); err != nil {
			t.Fatal(err)
		}
		assertSQLInt64(ctx, t, db.ReadDB(), settled, 1)
	})
	t.Run(
		"Should retain the disabled switch after another run without changing unmarked commands [UT-062]",
		func(t *testing.T) {
			t.Parallel()
			ctx, db := t.Context(), openTestGlobalDB(t)
			r := record(1)
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
			readChoice := func(marked, on bool) {
				t.Helper()
				rows, err := db.ListEndedTerminalRecords(ctx, scope)
				if err != nil || len(rows) != 1 || rows[0].RestartableSet != marked || rows[0].Restartable != on {
					t.Fatalf("mark=%v on=%v: %+v, %v", marked, on, rows, err)
				}
			}
			if _, err := db.EndTerminalRuns(ctx, r.InstanceID, terminal.DaemonRestarted, now); err != nil {
				t.Fatal(err)
			}
			readChoice(false, false)
			for _, on := range []bool{true, false} {
				if err := db.MarkTerminalRestartable(ctx, r.RunRef, on); err != nil {
					t.Fatal(err)
				}
				readChoice(true, on)
			}
			r.Run++
			r.SeqBase, r.SeqLimit = r.SeqLimit, r.SeqLimit+terminal.SequenceBlock
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
			if _, err := db.EndTerminalRuns(
				ctx,
				r.InstanceID,
				terminal.DaemonRestarted,
				now.Add(time.Minute),
			); err != nil {
				t.Fatal(err)
			}
			readChoice(true, false)
		},
	)
	t.Run(
		"Should keep the launch and last output until manual restart resets three failures [UT-063]",
		func(t *testing.T) {
			t.Parallel()
			ctx, db := t.Context(), openTestGlobalDB(t)
			r := record(1)
			r.Restartable = true
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
			if _, err := db.EndTerminalRuns(ctx, r.InstanceID, terminal.DaemonRestarted, now); err != nil {
				t.Fatal(err)
			}
			next := func() {
				t.Helper()
				r.Run++
				r.SeqBase, r.SeqLimit = r.SeqLimit, r.SeqLimit+terminal.SequenceBlock
				if err := db.ReserveTerminalRun(ctx, r); err != nil {
					t.Fatal(err)
				}
				start := terminal.RunChange{PID: 42, ProcessStartedAt: r.StartedAt}
				if ok, err := db.AdvanceTerminalRun(
					ctx,
					r.RunRef,
					terminal.Launching,
					terminal.Live,
					start,
				); !ok ||
					err != nil {
					t.Fatalf("activate: %v, %v", ok, err)
				}
			}
			for attempt, delay := range []time.Duration{0, 6 * time.Second, 37 * time.Second} {
				r.StartedAt = now.Add(delay)
				r.Relaunch = &terminal.RelaunchInfo{State: terminal.RelaunchStarting}
				r.Window = &terminal.RelaunchWindow{Attempts: attempt + 1, FirstAttempt: now, LostAt: now}
				next()
				fail := terminal.RunChange{Reason: terminal.DidNotStart, At: r.StartedAt.Add(time.Second)}
				if ok, err := db.AdvanceTerminalRun(
					ctx,
					r.RunRef,
					terminal.Live,
					terminal.EndedState,
					fail,
				); !ok ||
					err != nil {
					t.Fatalf("fail: %v, %v", ok, err)
				}
				tail := terminal.OutputTail{Bytes: []byte(fmt.Sprintf("failure %d", attempt+1)), Seq: r.SeqBase + 9}
				if err := db.SaveTerminalOutputTail(ctx, r.RunRef, tail); err != nil {
					t.Fatal(err)
				}
				got, err := db.ReadTerminalOutput(ctx, r.RunRef)
				if err != nil || !bytes.Equal(got.Bytes, tail.Bytes) {
					t.Fatalf("tail: %v, %v", got, err)
				}
				raw, err := db.GetTerminalLaunch(ctx, r.RunRef)
				if err != nil || raw != r.LaunchJSON {
					t.Fatalf("launch changed: %v", err)
				}
				rows, err := db.ListEndedTerminalRecords(ctx, scope)
				if err != nil || len(rows) != 1 || rows[0].Window == nil || *rows[0].Window != *r.Window ||
					rows[0].Relaunch == nil {
					t.Fatalf("attempt %d: %+v, %v", attempt+1, rows, err)
				}
				want := terminal.RelaunchInfo{State: terminal.RelaunchPending}
				if attempt == 2 {
					want.State, want.Reason = terminal.RelaunchStopped, "attempt_limit"
				}
				if *rows[0].Relaunch != want {
					t.Fatalf("relaunch: %+v", rows[0].Relaunch)
				}
			}
			r.Window, r.Relaunch = nil, nil
			next()
			active := scope
			active.IncludeActive, active.ID = true, r.ID
			rows, err := db.ListEndedTerminalRecords(ctx, active)
			if err != nil || len(rows) != 1 || rows[0].Window.Attempts != 0 || !rows[0].Window.FirstAttempt.IsZero() ||
				!rows[0].Window.LostAt.IsZero() {
				t.Fatalf("manual start: %+v, %v", rows, err)
			}
		},
	)
	t.Run("Should reserve one successor and fence stale writes and failures [UT-013]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		first := record(1)
		if err := db.ReserveTerminalRun(ctx, first); err != nil {
			t.Fatal(err)
		}
		refs, err := db.EndTerminalRuns(ctx, first.InstanceID, terminal.DaemonRestarted, now)
		if err != nil || len(refs) != 1 {
			t.Fatalf("end=%v, %v", refs, err)
		}
		tail := terminal.OutputTail{Bytes: []byte("first"), Seq: 5}
		if err := db.SaveTerminalOutputTail(ctx, first.RunRef, tail); err != nil {
			t.Fatal(err)
		}
		next := first
		next.Run = 2
		next.SeqBase = first.SeqLimit
		next.SeqLimit += terminal.SequenceBlock
		results := make(chan error, 2)
		for range 2 {
			go func() { results <- db.ReserveTerminalRun(ctx, next) }()
		}
		a, b := <-results, <-results
		if (a == nil) == (b == nil) {
			t.Fatalf("concurrent reservations: %v, %v", a, b)
		}
		if db.DeleteTerminalRecord(ctx, first.RunRef) == nil ||
			db.SaveTerminalOutputTail(ctx, first.RunRef, terminal.OutputTail{}) == nil {
			t.Fatal("stale write succeeded")
		}
		if ok, err := db.AdvanceTerminalRun(
			ctx,
			first.RunRef,
			terminal.Live,
			"",
			terminal.RunChange{},
		); err != nil ||
			ok {
			t.Fatalf("late close = %t, %v", ok, err)
		}
		previous, err := db.ReadTerminalOutput(ctx, first.RunRef)
		if err != nil || string(previous.Bytes) != "first" || previous.Seq != 5 {
			t.Fatalf("previous tail = %+v, %v", previous, err)
		}
		if ok, err := db.AdvanceTerminalRun(
			ctx,
			next.RunRef,
			terminal.Launching,
			terminal.EndedState,
			terminal.RunChange{Reason: terminal.DidNotStart, At: now},
		); !ok ||
			err != nil {
			t.Fatalf("failure = %t, %v", ok, err)
		}
		rows, err := db.ListEndedTerminalRecords(ctx, scope)
		if err != nil || len(rows) != 1 || rows[0].Run != 2 || rows[0].EndReason != terminal.DidNotStart {
			t.Fatalf("records = %#v, %v", rows, err)
		}
		if rows[0].LaunchJSON != "" {
			t.Fatal("catalog loaded launch material")
		}
	})
	t.Run("Should persist the next sequence block and the last output cursor together [UT-015]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		first := record(1)
		first.Cwd = "/work"
		if err := db.ReserveTerminalRun(ctx, first); err != nil {
			t.Fatal(err)
		}
		start := terminal.RunChange{PID: 123, ProcessStartedAt: first.StartedAt}
		if ok, err := db.AdvanceTerminalRun(
			ctx,
			first.RunRef,
			terminal.Launching,
			terminal.Live,
			start,
		); err != nil ||
			!ok {
			t.Fatalf("activate = %t, %v", ok, err)
		}
		grow := terminal.RunChange{SeqLimit: 2 * terminal.SequenceBlock}
		for _, want := range []bool{true, false} {
			ok, err := db.AdvanceTerminalRun(ctx, first.RunRef, terminal.Live, terminal.Live, grow)
			if err != nil || ok != want {
				t.Fatalf("grow = %t, %v, want %t", ok, err, want)
			}
		}
		if _, err := db.EndTerminalRuns(ctx, first.InstanceID, terminal.DaemonRestarted, now); err != nil {
			t.Fatal(err)
		}
		tail := terminal.OutputTail{
			Bytes:   []byte("last"),
			Seq:     terminal.SequenceBlock + 4,
			Clipped: true,
			Cwd:     "/work/src",
		}
		if err := db.SaveTerminalOutputTail(ctx, first.RunRef, tail); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ListEndedTerminalRecords(ctx, scope)
		if err != nil || len(rows) != 1 || rows[0].SeqLimit != grow.SeqLimit || rows[0].Cwd != tail.Cwd ||
			rows[0].OutputState != "saved" || rows[0].OutputRun != first.Run {
			t.Fatalf("ended run = %+v, %v", rows, err)
		}
		got, err := db.ReadTerminalOutput(ctx, first.RunRef)
		if err != nil || got.Seq != tail.Seq || !got.Clipped || string(got.Bytes) != "last" {
			t.Fatalf("saved output = %+v, %v", got, err)
		}
	})
	t.Run("Should retire the oldest and expired records within each workspace [UT-014]", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		for n := range 202 {
			r := record(n)
			if n == 201 {
				r.WorkspaceID = "other"
			}
			if err := db.ReserveTerminalRun(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.EndTerminalRuns(ctx, "", terminal.DaemonCrashed, now); err != nil {
			t.Fatal(err)
		}
		retired, err := db.PruneTerminalRecords(ctx, now.Add(-7*24*time.Hour))
		if err != nil || len(retired) != 1 || retired[0].ID != record(0).ID {
			t.Fatalf("retired = %v, %v", retired, err)
		}
		rows, err := db.ListEndedTerminalRecords(ctx, scope)
		if err != nil || len(rows) != 200 || rows[0].OutputState != "not_saved" {
			t.Fatalf("ended = %d, %v", len(rows), err)
		}
		retired, err = db.PruneTerminalRecords(ctx, now.Add(time.Second))
		if err != nil || len(retired) != 201 {
			t.Fatalf("expired = %d, %v", len(retired), err)
		}
	})
}
