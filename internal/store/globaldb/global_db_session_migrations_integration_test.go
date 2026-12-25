//go:build integration

package globaldb

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/compozy/compozy/internal/store"
	globalschema "github.com/compozy/compozy/internal/store/globaldb/schema"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBSessionCascadeMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should upgrade the immutable bridge prefix before cascading session history", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, sessionCascadeMigrationPrefix(t))
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(v2 prefix) error = %v", err)
		}
		prefixGlobalDB := &GlobalDB{
			db: prefixDB, readDB: prefixDB,
			path: path,
			now: func() time.Time {
				return time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
			},
		}
		prefixGlobalDB.initializeRepositories(&openConfig{})
		targetID := "sess-v2-upgrade-target"
		survivorID := "sess-v2-upgrade-survivor"
		seedSessionDeletePrefixRows(t, prefixGlobalDB, targetID)
		seedSessionDeletePrefixRows(t, prefixGlobalDB, survivorID)
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		globalDB, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(full-stream upgrade) error = %v", err)
		}
		ctx := testutil.Context(t)
		t.Cleanup(func() {
			if err := globalDB.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(upgraded global DB) error = %v", err)
			}
		})

		assertSessionDeleteRowCounts(t, globalDB, targetID, 1, 1, 1)
		assertSessionDeleteRowCounts(t, globalDB, survivorID, 1, 1, 1)
		assertSessionDeleteForeignKeysCascade(t, globalDB.db)
		status, err := store.Status(ctx, globalDB.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(upgraded global DB) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())

		if err := globalDB.DeleteSession(ctx, targetID); err != nil {
			t.Fatalf("DeleteSession(upgraded target) error = %v", err)
		}
		assertSessionDeleteRowCounts(t, globalDB, targetID, 0, 0, 0)
		assertSessionDeleteRowCounts(t, globalDB, survivorID, 1, 1, 1)
	})
}

func TestGlobalDBUserFolderMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve project folder placements while admitting User folders", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		raw, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00147_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		workspace := registerPrefixWorkspace(t, raw, "preserved", t.TempDir())
		scope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspace}
		if _, err := raw.ExecContext(ctx, `INSERT INTO sessions
(id, profile_id, name, agent_name, workspace_id, session_type, state, created_at, updated_at)
VALUES ('sess-preserved', ?, 'Preserved', 'coder', ?, 'user', 'stopped', '2026-10-17', '2026-10-17')`, store.DefaultProfileID, workspace); err != nil {
			t.Fatal(err)
		}
		const folderIDBeforeUpgrade = "folder-preserved"
		if _, err := raw.ExecContext(ctx, `INSERT INTO session_folders
			(id, profile_id, workspace_id, name, position, created_at, updated_at)
			VALUES (?, ?, ?, 'Preserved', 0, '2026-10-17', '2026-10-17')`,
			folderIDBeforeUpgrade, scope.ProfileID, scope.WorkspaceID); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, `INSERT INTO session_placements
			(session_id, profile_id, workspace_id, folder_id, position, updated_at)
			VALUES ('sess-preserved', ?, ?, ?, 0, '2026-10-17')`, scope.ProfileID, workspace, folderIDBeforeUpgrade); err != nil {
			t.Fatal(err)
		}
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var folderID string
		if err := upgraded.db.QueryRowContext(ctx, `SELECT folder_id FROM session_placements WHERE session_id='sess-preserved'`).
			Scan(&folderID); err != nil {
			t.Fatal(err)
		}
		if folderID != folderIDBeforeUpgrade {
			t.Fatalf("placement=%q", folderID)
		}
		createLayoutFolder(
			ctx,
			t,
			upgraded,
			store.SessionLayoutScope{ProfileID: store.DefaultProfileID},
			"folder-user-new",
			"User",
		)
	})
}

func seedSessionDeletePrefixRows(t *testing.T, globalDB *GlobalDB, sessionID string) {
	t.Helper()

	ctx := testutil.Context(t)
	now := store.FormatTimestamp(time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC))
	workspaceID := sessionID + "-workspace"
	if _, err := globalDB.db.ExecContext(
		ctx,
		`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		workspaceID,
		filepath.Join(t.TempDir(), sessionID),
		workspaceID,
		now,
		now,
	); err != nil {
		t.Fatalf("seed v2 workspace %q: %v", workspaceID, err)
	}
	if _, err := globalDB.db.ExecContext(
		ctx,
		`INSERT INTO sessions (
			id, agent_name, provider, workspace_id, state, created_at, updated_at
		 ) VALUES (?, 'coder', 'claude', ?, 'active', ?, ?)`,
		sessionID,
		workspaceID,
		now,
		now,
	); err != nil {
		t.Fatalf("seed v2 session %q: %v", sessionID, err)
	}
	if _, err := globalDB.db.ExecContext(
		ctx,
		`INSERT INTO token_stats (
			id, session_id, agent_name, input_tokens, turn_count, updated_at
		 ) VALUES (?, ?, 'coder', 7, 1, ?)`,
		"token-"+sessionID,
		sessionID,
		now,
	); err != nil {
		t.Fatalf("seed v2 token stats for %q: %v", sessionID, err)
	}
	if _, err := globalDB.db.ExecContext(
		ctx,
		`INSERT INTO permission_log (
			id, session_id, agent_name, action, resource, decision, policy_used, timestamp
		 ) VALUES (?, ?, 'coder', 'fs/read', 'README.md', 'allow', 'approve-reads', ?)`,
		"perm-"+sessionID,
		sessionID,
		now,
	); err != nil {
		t.Fatalf("seed v2 permission log for %q: %v", sessionID, err)
	}
}

func sessionCascadeMigrationPrefix(t *testing.T) store.MigrationStream {
	t.Helper()

	const v2AtlasSum = "h1:/3U/DcBvQv8MKlUUznXHiKwlNS7ZWCwZR0CNPIs6UHw=\n" +
		"00001_baseline.sql h1:S/Hl9w8PyqMpsW5NP7g/7u/VnQI84pVFJZUUBi0MMy0=\n" +
		"00002_schema.sql h1:PBK6FCjEVDmfxcoY4whqvHExe4llHojr9bZjNymgtHw=\n"
	files := fstest.MapFS{
		"atlas.sum": &fstest.MapFile{Data: []byte(v2AtlasSum)},
	}
	for _, name := range []string{"00001_baseline.sql", "00002_schema.sql"} {
		data, err := fs.ReadFile(globalschema.Files, "migrations/"+name)
		if err != nil {
			t.Fatalf("read global migration prefix %q: %v", name, err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	stream := MigrationStream()
	stream.FS = files
	stream.Dir = "."
	return stream
}

func assertSessionDeleteForeignKeysCascade(t *testing.T, db *sql.DB) {
	t.Helper()

	var foreignKeysEnabled int
	if err := db.QueryRowContext(testutil.Context(t), `PRAGMA foreign_keys`).Scan(&foreignKeysEnabled); err != nil {
		t.Fatalf("query foreign_keys error = %v", err)
	}
	if foreignKeysEnabled != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeysEnabled)
	}
	for _, table := range []string{"permission_log", "token_stats"} {
		var onDelete string
		if err := db.QueryRowContext(
			testutil.Context(t),
			`SELECT on_delete
			 FROM pragma_foreign_key_list(?)
			 WHERE "table" = 'sessions' AND "from" = 'session_id'`,
			table,
		).Scan(&onDelete); err != nil {
			t.Fatalf("query %s session foreign key error = %v", table, err)
		}
		if onDelete != "CASCADE" {
			t.Fatalf("%s session foreign key on_delete = %q, want CASCADE", table, onDelete)
		}
	}
}

func TestSidePromotionMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve v1 receipts and leave promotion metadata unset", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		raw, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00261_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = raw.ExecContext(ctx, `INSERT INTO session_derivations
 (workspace_id,idempotency_key,profile_id,request_fingerprint,source_session_id,child_session_id,kind,outcome_json,created_at)
 VALUES ('ws','key','default','hash','main','child','side','{}','2026-12-18T00:00:00Z')`)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := raw.Close(); err != nil {
				t.Errorf("close migration database: %v", err)
			}
		})
		// The prefix fixture has no relocated telemetry database, so upgrade the
		// raw stream like the other prefix migration tests instead of OpenGlobalDB.
		err = applyGlobalMigrationUpgradeWithSlots(
			ctx, t, raw, MigrationStream(), globalMigrationTestTimeout, globalMigrationTestUpgradeSlots,
		)
		if err != nil {
			t.Fatal(err)
		}
		var source, kind string
		var at, parent sql.NullString
		var generation sql.NullInt64
		err = raw.QueryRowContext(ctx, `SELECT source_session_id,kind,promoted_at,promoted_from_parent_id,promoted_generation
 FROM session_derivations WHERE child_session_id='child'`).
			Scan(&source, &kind, &at, &parent, &generation)
		if err != nil || source != "main" || kind != "side" || at.Valid || parent.Valid || generation.Valid {
			t.Fatalf("upgraded receipt = %q %q %v %v %v, %v", source, kind, at, parent, generation, err)
		}
	})
}
