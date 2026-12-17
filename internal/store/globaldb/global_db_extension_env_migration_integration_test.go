//go:build integration

package globaldb

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestExtensionEnvironmentMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should append portable instance metadata and remote header mapping atomically", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix := globalMigrationPrefixBefore(t, "00065_schema.sql")
		if err := copyGlobalMigrationTemplate(globalMigrationTestContext(t), path, prefix); err != nil {
			t.Fatalf("copy v64 migration fixture: %v", err)
		}
		legacy, err := sql.Open(sqliteDriverName, path)
		if err != nil {
			t.Fatalf("sql.Open(v64 fixture) error = %v", err)
		}
		legacyClosed := false
		t.Cleanup(func() {
			if legacyClosed {
				return
			}
			if closeErr := legacy.Close(); closeErr != nil {
				t.Errorf("Close(v64 fixture cleanup) error = %v", closeErr)
			}
		})
		if err := applyGlobalMigrationPrefix(
			t,
			legacy,
			prefix,
		); err != nil {
			t.Fatalf("Apply(v64 prefix) error = %v", err)
		}
		statements := []string{
			`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			 VALUES ('ws-portable', '/tmp/ws-portable', 'portable',
			 '2026-08-15T12:00:00Z', '2026-08-15T12:00:00Z')`,
			`INSERT INTO extensions (
			 name, version, source, enabled, manifest_path, installed_at,
			 provides_json, permissions_json, checksum, provenance_json
			 ) VALUES (
			 'portable', '1.0.0', 'local', 0, '/tmp/portable/plugin.json',
			 '2026-08-15T12:01:00Z', '[]', '[]', 'checksum-portable', '{}'
			 )`,
			`INSERT INTO extension_dev_links (
			 extension_name, workspace_id, origin_path, bundle_generation, linked_at
			 ) VALUES (
			 'portable', 'ws-portable', '/tmp/portable-dev',
			 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
			 '2026-08-15T12:02:00Z'
			 )`,
			`INSERT INTO extension_env_bindings (
			 extension_name, workspace_id, env_name, secret_ref, kind, created_at, updated_at
			 ) VALUES (
			 'portable', '', 'API_KEY', 'vault:extensions/global/portable/env/API_KEY',
			 'extension_env', '2026-08-15T12:03:00Z', '2026-08-15T12:03:00Z'
			 )`,
			`INSERT INTO extension_env_bindings (
			 extension_name, workspace_id, env_name, secret_ref, kind, created_at, updated_at
			 ) VALUES (
			 'portable', 'ws-portable', 'WS_KEY',
			 'vault:extensions/ws/ws-portable/portable/env/WS_KEY',
			 'extension_env', '2026-08-15T12:04:00Z', '2026-08-15T12:04:00Z'
			 )`,
		}
		for idx, statement := range statements {
			if _, err := legacy.ExecContext(testutil.Context(t), statement); err != nil {
				t.Fatalf("seed v64 statement %d error = %v", idx+1, err)
			}
		}
		if err := legacy.Close(); err != nil {
			t.Fatalf("Close(v64 fixture) error = %v", err)
		}
		legacyClosed = true

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(v64 fixture) error = %v", err)
		}
		closed := false
		t.Cleanup(func() {
			if closed {
				return
			}
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(upgraded v64 fixture cleanup) error = %v", closeErr)
			}
		})
		assertTableHasColumns(t, upgraded.db, "extensions", []string{"format", "ingest_diagnostics_json"})
		assertTableHasColumns(
			t,
			upgraded.db,
			"extension_dev_links",
			[]string{"format", "ingest_diagnostics_json"},
		)
		assertTableHasColumns(t, upgraded.db, "extension_env_bindings", []string{"mcp_server", "header_name"})
		for _, table := range []string{"extensions", "extension_dev_links"} {
			assertTableExcludesColumns(t, upgraded.db, table, []string{
				"network_requirement_digest", "network_confirmed_by", "network_confirmed_at",
			})
		}
		insertBinding := `INSERT INTO extension_env_bindings (
		extension_name, workspace_id, env_name, secret_ref, kind, created_at, updated_at
	) VALUES ('kit', 'ws-1', 'API_KEY', 'vault:extensions/ws/ws-1/kit/env/API_KEY',
	'extension_env', '2026-08-02T12:02:00Z', '2026-08-02T12:02:00Z')`
		if _, err := upgraded.db.ExecContext(testutil.Context(t), insertBinding); err != nil {
			t.Fatalf("insert migrated binding error = %v", err)
		}
		if _, err := upgraded.db.ExecContext(testutil.Context(t), insertBinding); !isSQLitePrimaryKeyConstraint(err) {
			t.Fatalf("duplicate migrated binding error = %v, want composite primary-key constraint", err)
		}
		invalidKindBinding := `INSERT INTO extension_env_bindings (
		extension_name, workspace_id, env_name, secret_ref, kind, created_at, updated_at
	) VALUES ('kit', 'ws-1', 'OTHER_KEY', 'vault:extensions/ws/ws-1/kit/env/OTHER_KEY',
	'other', '2026-08-02T12:03:00Z', '2026-08-02T12:03:00Z')`
		if _, err := upgraded.db.ExecContext(testutil.Context(t), invalidKindBinding); err == nil {
			t.Fatal("invalid migrated binding kind error = nil, want CHECK rejection")
		}
		status, err := store.Status(testutil.Context(t), upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(upgraded fixture) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())

		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(upgraded fixture) error = %v", err)
		}
		closed = true
		reopened, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen upgraded fixture) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened fixture) error = %v", closeErr)
			}
		})
		bindings, err := reopened.ListEnvBindings(testutil.Context(t), "kit", "", "ws-1")
		if err != nil {
			t.Fatalf("ListEnvBindings(reopened) error = %v", err)
		}
		if len(bindings) != 1 || bindings[0].EnvName != "API_KEY" {
			t.Fatalf("reopened bindings = %#v, want preserved API_KEY", bindings)
		}
	})
}
