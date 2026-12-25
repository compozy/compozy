//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestMCPAuthTokenScopeMigration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should backfill both OAuth owners as manual without changing credential rows or vault bytes [IT-016]",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			prefix := globalMigrationPrefixBefore(t, "00113_schema.sql")
			if err := copyGlobalMigrationTemplate(globalMigrationTestContext(t), path, prefix); err != nil {
				t.Fatalf("copy v112 migration fixture: %v", err)
			}
			previous, err := sql.Open(sqliteDriverName, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := previous.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := applyGlobalMigrationPrefix(
				t,
				previous,
				prefix,
			); err != nil {
				t.Fatal(err)
			}
			ctx := testutil.Context(t)
			queries := seedMCPOwnerMigrationFixture(t, previous)
			before := make([]string, len(queries))
			for i, query := range queries {
				if err := previous.QueryRowContext(ctx, query).Scan(&before[i]); err != nil {
					t.Fatal(err)
				}
			}
			if err := previous.Close(); err != nil {
				t.Fatal(err)
			}
			migrated, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = testutil.Context(t)
			t.Cleanup(func() {
				if err := migrated.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			for i, query := range queries {
				var after string
				if err := migrated.db.QueryRowContext(ctx, query).Scan(&after); err != nil || after != before[i] {
					t.Fatalf("migration changed preserved credential projection %d: %v", i, err)
				}
			}
			for _, table := range []string{"mcp_auth_tokens", "mcp_oauth_registrations"} {
				var owner string
				if err := migrated.db.QueryRowContext(ctx, "SELECT owner FROM "+table).
					Scan(&owner); err != nil ||
					owner != "manual" {
					t.Fatalf("migration owner for %s = %q: %v", table, owner, err)
				}
			}
		},
	)
	t.Run("Should hard-cut name-only tokens while preserving scoped marketplace secrets", func(t *testing.T) {
		t.Parallel()

		databasePath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		prefixStream := globalMigrationPrefix(t, "00001_baseline.sql", "00002_schema.sql")
		if err := copyGlobalMigrationTemplate(globalMigrationTestContext(t), databasePath, prefixStream); err != nil {
			t.Fatalf("copy v2 migration fixture: %v", err)
		}
		legacyDB, err := sql.Open(sqliteDriverName, databasePath)
		if err != nil {
			t.Fatalf("sql.Open(legacy) error = %v", err)
		}
		if err := applyGlobalMigrationPrefix(t, legacyDB, prefixStream); err != nil {
			closeErr := legacyDB.Close()
			t.Fatalf("Apply(global v2) error = %v; close error = %v", err, closeErr)
		}
		ctx := testutil.Context(t)
		status, err := store.Status(ctx, legacyDB, prefixStream)
		if err != nil {
			closeErr := legacyDB.Close()
			t.Fatalf("Status(global v2) error = %v; close error = %v", err, closeErr)
		}
		if status.Version != 2 || status.AppliedCount != 2 {
			closeErr := legacyDB.Close()
			t.Fatalf(
				"Status(global v2) = %#v, want version 2 with 2 applied migrations; close error = %v",
				status,
				closeErr,
			)
		}

		legacyAccessRef := "vault:mcp/linear/oauth/access-token"
		legacyRefreshRef := "vault:mcp/linear/oauth/refresh-token"
		nestedLegacyAccessRef := "vault:mcp/team/linear/oauth/access-token"
		nestedLegacyRefreshRef := "vault:mcp/team/linear/oauth/refresh-token"
		preservedSeedRefs := []string{
			"vault:mcp/linear/env/api-token",
			"vault:mcp/global/linear/oauth/client-secret",
			"vault:mcp/ws/workspace-a/linear/oauth/client-secret",
		}
		preservedRefs := []string{
			"vault:mcp/linear/env/api-token",
			"vault:mcp/user/linear/oauth/client-secret",
			"vault:mcp/ws/workspace-a/linear/oauth/client-secret",
		}
		if _, err := legacyDB.ExecContext(
			ctx,
			`INSERT INTO mcp_auth_tokens (
				server_name, issuer, client_id, scopes_json, access_token_ref, refresh_token_ref,
				token_type, expires_at, obtained_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
			"linear", "https://issuer.example", "client", `["read"]`, legacyAccessRef, legacyRefreshRef,
			"Bearer", "2026-07-13T12:00:00Z", "2026-07-13T12:00:00Z",
		); err != nil {
			closeErr := legacyDB.Close()
			t.Fatalf("seed name-only token error = %v; close error = %v", err, closeErr)
		}
		if _, err := legacyDB.ExecContext(
			ctx,
			`INSERT INTO mcp_auth_tokens (
				server_name, issuer, client_id, scopes_json, access_token_ref, refresh_token_ref,
				token_type, expires_at, obtained_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
			"team/linear", "https://issuer.example", "client", `[]`, nestedLegacyAccessRef,
			nestedLegacyRefreshRef, "Bearer", "2026-07-13T12:00:00Z", "2026-07-13T12:00:00Z",
		); err != nil {
			closeErr := legacyDB.Close()
			t.Fatalf("seed nested name-only token error = %v; close error = %v", err, closeErr)
		}
		legacyTokenRefs := []string{
			legacyAccessRef,
			legacyRefreshRef,
			nestedLegacyAccessRef,
			nestedLegacyRefreshRef,
		}
		for _, ref := range append(legacyTokenRefs, preservedSeedRefs...) {
			if _, err := legacyDB.ExecContext(
				ctx,
				`INSERT INTO vault_secrets (ref, kind, encrypted_value, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?)`,
				ref, "mcp-oauth", "encrypted", "2026-07-13T12:00:00Z", "2026-07-13T12:00:00Z",
			); err != nil {
				closeErr := legacyDB.Close()
				t.Fatalf("seed vault ref %q error = %v; close error = %v", ref, err, closeErr)
			}
		}
		if err := legacyDB.Close(); err != nil {
			t.Fatalf("Close(legacy) error = %v", err)
		}

		migrated, err := openGlobalMigrationUpgrade(t, databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(full-stream migration) error = %v", err)
		}
		ctx = testutil.Context(t)
		migratedStatus, err := store.Status(ctx, migrated.db, MigrationStream())
		if err != nil {
			closeErr := migrated.Close(ctx)
			t.Fatalf("Status(global after migration) error = %v; close error = %v", err, closeErr)
		}
		assertCompleteMigrationStream(t, migratedStatus, MigrationStream())
		assertMCPAuthRowCount(ctx, t, migrated.db, 0)
		for _, ref := range legacyTokenRefs {
			assertVaultRefPresence(ctx, t, migrated.db, ref, false)
		}
		for _, ref := range preservedRefs {
			assertVaultRefPresence(ctx, t, migrated.db, ref, true)
		}
		if err := migrated.Close(ctx); err != nil {
			t.Fatalf("Close(migrated) error = %v", err)
		}

		reopened, err := OpenGlobalDB(testutil.Context(t), databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen v3) error = %v", err)
		}
		ctx = testutil.Context(t)
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		reopenedStatus, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened v3) error = %v", err)
		}
		if reopenedStatus != migratedStatus {
			t.Fatalf("Status(reopened v3) = %#v, want %#v", reopenedStatus, migratedStatus)
		}
		assertMCPAuthRowCount(ctx, t, reopened.db, 0)
		for _, ref := range preservedRefs {
			assertVaultRefPresence(ctx, t, reopened.db, ref, true)
		}
	})

	t.Run("Should preserve durable token rows while marking pre-fingerprint credentials unbound", func(t *testing.T) {
		t.Parallel()

		databasePath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		prefix := globalMigrationPrefix(
			t,
			"00001_baseline.sql",
			"00002_schema.sql",
			"00003_schema.sql",
			"00004_schema.sql",
			"00005_schema.sql",
		)
		if err := copyGlobalMigrationTemplate(globalMigrationTestContext(t), databasePath, prefix); err != nil {
			t.Fatalf("copy v5 migration fixture: %v", err)
		}
		previousDB, err := sql.Open(sqliteDriverName, databasePath)
		if err != nil {
			t.Fatalf("sql.Open(previous) error = %v", err)
		}
		if err := applyGlobalMigrationPrefix(t, previousDB, prefix); err != nil {
			closeErr := previousDB.Close()
			t.Fatalf("Apply(global v5) error = %v; close error = %v", err, closeErr)
		}
		ctx := testutil.Context(t)
		if _, err := previousDB.ExecContext(
			ctx,
			`INSERT INTO mcp_auth_tokens (
				scope, workspace_id, server_name, issuer, client_id, scopes_json,
				access_token_ref, refresh_token_ref, token_type, expires_at, obtained_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
			"global",
			"",
			"linear",
			"https://issuer.example",
			"client-id",
			`["read"]`,
			"vault:mcp/global/linear/oauth/access-token",
			"",
			"Bearer",
			"2026-07-16T12:00:00Z",
			"2026-07-16T12:00:00Z",
		); err != nil {
			closeErr := previousDB.Close()
			t.Fatalf("seed global v5 token row error = %v; close error = %v", err, closeErr)
		}
		if _, err := previousDB.ExecContext(
			ctx,
			`INSERT INTO vault_secrets (ref, kind, encrypted_value, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			"vault:mcp/global/linear/oauth/access-token",
			"mcp-oauth",
			"encrypted",
			"2026-07-16T12:00:00Z",
			"2026-07-16T12:00:00Z",
		); err != nil {
			closeErr := previousDB.Close()
			t.Fatalf("seed global v5 token secret error = %v; close error = %v", err, closeErr)
		}
		if err := previousDB.Close(); err != nil {
			t.Fatalf("Close(previous) error = %v", err)
		}

		migrated, err := openGlobalMigrationUpgrade(t, databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(migrate latest) error = %v", err)
		}
		ctx = testutil.Context(t)
		assertUnboundMCPAuthMigrationRow(ctx, t, migrated.db)
		status, err := store.Status(ctx, migrated.db, MigrationStream())
		if err != nil {
			closeErr := migrated.Close(ctx)
			t.Fatalf("Status(global latest) error = %v; close error = %v", err, closeErr)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := migrated.Close(ctx); err != nil {
			t.Fatalf("Close(migrated) error = %v", err)
		}

		reopened, err := OpenGlobalDB(testutil.Context(t), databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen latest) error = %v", err)
		}
		ctx = testutil.Context(t)
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		assertUnboundMCPAuthMigrationRow(ctx, t, reopened.db)
	})

	t.Run("Should preserve DCR registration rows when adding token endpoint auth method", func(t *testing.T) {
		t.Parallel()

		databasePath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		prefix := globalMigrationPrefixBefore(t, "00033_schema.sql")
		if err := copyGlobalMigrationTemplate(globalMigrationTestContext(t), databasePath, prefix); err != nil {
			t.Fatalf("copy v32 migration fixture: %v", err)
		}
		previousDB, err := sql.Open(sqliteDriverName, databasePath)
		if err != nil {
			t.Fatalf("sql.Open(previous) error = %v", err)
		}
		if err := applyGlobalMigrationPrefix(t, previousDB, prefix); err != nil {
			closeErr := previousDB.Close()
			t.Fatalf("Apply(global v32) error = %v; close error = %v", err, closeErr)
		}
		ctx := testutil.Context(t)
		if _, err := previousDB.ExecContext(
			ctx,
			`INSERT INTO mcp_oauth_registrations (
				scope, workspace_id, server_name, definition_fingerprint, resource_url,
				issuer, client_id, redirect_uri, scopes_json, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"global",
			"",
			"linear",
			testMCPDefinitionFingerprint,
			"https://mcp.example/resource",
			"https://issuer.example",
			"dcr-client",
			"http://127.0.0.1:8787/callback",
			`["read"]`,
			"2026-07-30T15:00:00Z",
		); err != nil {
			closeErr := previousDB.Close()
			t.Fatalf("seed global v32 registration error = %v; close error = %v", err, closeErr)
		}
		if err := previousDB.Close(); err != nil {
			t.Fatalf("Close(previous) error = %v", err)
		}

		migrated, err := openGlobalMigrationUpgrade(t, databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(migrate v33) error = %v", err)
		}
		ctx = testutil.Context(t)
		stored, err := migrated.GetMCPAuthRegistration(ctx, userMCPAuthTarget("linear"))
		if err != nil {
			closeErr := migrated.Close(ctx)
			t.Fatalf("GetMCPAuthRegistration(migrated) error = %v; close error = %v", err, closeErr)
		}
		if stored.ClientID != "dcr-client" || stored.TokenEndpointAuthMethod != "" {
			closeErr := migrated.Close(ctx)
			t.Fatalf(
				"migrated registration = %#v, want preserved client and empty method; close error = %v",
				stored,
				closeErr,
			)
		}
		if err := migrated.Close(ctx); err != nil {
			t.Fatalf("Close(migrated) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, databasePath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen v33) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		ctx = testutil.Context(t)
		stored, err = reopened.GetMCPAuthRegistration(ctx, userMCPAuthTarget("linear"))
		if err != nil {
			t.Fatalf("GetMCPAuthRegistration(reopened) error = %v", err)
		}
		if stored.ClientID != "dcr-client" || stored.TokenEndpointAuthMethod != "" {
			t.Fatalf("reopened registration = %#v, want preserved client and empty method", stored)
		}
	})
}

func assertUnboundMCPAuthMigrationRow(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	var fingerprint, accessRef string
	if err := db.QueryRowContext(
		ctx,
		`SELECT definition_fingerprint, access_token_ref
		 FROM mcp_auth_tokens
		 WHERE scope = 'user' AND workspace_id = '' AND server_name = 'linear'`,
	).Scan(&fingerprint, &accessRef); err != nil {
		t.Fatalf("query migrated MCP auth token error = %v", err)
	}
	if fingerprint != "" {
		t.Fatalf("migrated definition fingerprint = %q, want unbound empty value", fingerprint)
	}
	if accessRef != "vault:mcp/user/linear/oauth/access-token" {
		t.Fatalf("migrated access token ref = %q, want user-owned ref", accessRef)
	}
	assertVaultRefPresence(ctx, t, db, accessRef, true)
}

func assertMCPAuthRowCount(ctx context.Context, t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mcp_auth_tokens`).Scan(&got); err != nil {
		t.Fatalf("count mcp_auth_tokens error = %v", err)
	}
	if got != want {
		t.Fatalf("mcp_auth_tokens count = %d, want %d", got, want)
	}
}

func seedMCPOwnerMigrationFixture(t *testing.T, previous *sql.DB) []string {
	t.Helper()
	ctx := testutil.Context(t)
	const prefix = "vault:mcp/user/github/oauth/"
	const timestamp = "2026-09-12T12:00:00Z"
	for _, suffix := range []string{"access-token", "refresh-token", "dcr-client-secret", "registration-access-token"} {
		if _, err := previous.ExecContext(
			ctx,
			`INSERT INTO vault_secrets(ref, kind, encrypted_value, created_at, updated_at)
		VALUES (?, 'mcp-oauth', ?, ?, ?)`,
			prefix+suffix,
			"ciphertext:"+suffix,
			timestamp,
			timestamp,
		); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := previous.ExecContext(ctx, `INSERT INTO mcp_auth_tokens(
	scope, workspace_id, server_name, definition_fingerprint, issuer, client_id, scopes_json,
	access_token_ref, refresh_token_ref, token_type, expires_at, obtained_at, updated_at
) VALUES ('user', '', 'github', ?, 'https://issuer.example', 'preserved-client', '["read"]', ?, ?,
	'Bearer', ?, ?, ?)`, testMCPDefinitionFingerprint, prefix+"access-token", prefix+"refresh-token",
		timestamp, timestamp, timestamp); err != nil {
		t.Fatal(err)
	}
	if _, err := previous.ExecContext(
		ctx,
		`INSERT INTO mcp_oauth_registrations(
	scope, workspace_id, server_name, definition_fingerprint, resource_url, issuer, client_id,
	token_endpoint_auth_method, client_secret_ref, registration_access_token_ref, registration_client_uri,
	client_id_issued_at, client_secret_expires_at, redirect_uri, scopes_json, updated_at
) VALUES ('user', '', 'github', ?, 'https://mcp.example', 'https://issuer.example', 'preserved-client',
	'client_secret_basic', ?, ?, 'https://issuer.example/register/client', ?, ?,
	'http://127.0.0.1:8787/callback', '["read"]', ?)`,
		testMCPDefinitionFingerprint,
		prefix+"dcr-client-secret",
		prefix+"registration-access-token",
		timestamp,
		timestamp,
		timestamp,
	); err != nil {
		t.Fatal(err)
	}
	queries := []string{
		`SELECT json_array(scope, workspace_id, server_name, definition_fingerprint, issuer, client_id, scopes_json,
		access_token_ref, refresh_token_ref, token_type, expires_at, obtained_at, updated_at) FROM mcp_auth_tokens`,
		`SELECT json_array(scope, workspace_id, server_name, definition_fingerprint, resource_url, issuer, client_id,
		token_endpoint_auth_method, client_secret_ref, registration_access_token_ref, registration_client_uri,
		client_id_issued_at, client_secret_expires_at, redirect_uri, scopes_json, updated_at) FROM mcp_oauth_registrations`,
		`SELECT json_group_array(json_array(ref, kind, encrypted_value, created_at, updated_at))
		FROM (SELECT * FROM vault_secrets ORDER BY ref)`,
	}
	return queries
}
