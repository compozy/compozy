package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/extensionmcp"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

const testMCPDefinitionFingerprint = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// Invariant: OAuth tokens, registrations, and secrets are isolated by owner through save, reopen, and logout.
// Owner: globaldb Vault persistence. Canonical suite: global_db_mcp_auth_test.go.
func TestMCPAuthOwnerIsolation(t *testing.T) {
	t.Parallel()
	// Invariant: sticky names need no writer; new allocations wait and leave no state on cancellation.
	// Owner: extension MCP persistence; canonical suite: TestMCPAuthOwnerIsolation.
	t.Run(
		"Should retain sticky MCP names and cancel new allocations while another writer holds the database",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			sticky := extensionmcp.Target{Extension: "github", ProfileID: store.DefaultProfileID, ServerName: "github"}
			if _, err := db.ExtensionMCP.Reserve(ctx, sticky, "", nil); err != nil {
				t.Fatal(err)
			}
			db.DB().SetMaxOpenConns(2)
			writer, err := db.DB().Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			locked := false
			t.Cleanup(func() {
				if locked {
					if _, err := writer.ExecContext(context.Background(), "ROLLBACK"); err != nil {
						t.Error(err)
					}
				}
				if err := writer.Close(); err != nil {
					t.Error(err)
				}
			})
			if _, err := db.DB().ExecContext(ctx, "PRAGMA busy_timeout = 1"); err != nil {
				t.Fatal(err)
			}
			if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			locked = true
			waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
			defer cancel()
			retained, err := db.ExtensionMCP.Reserve(waitCtx, sticky, "", nil)
			if err != nil || retained.RuntimeName != sticky.ServerName {
				t.Fatalf("sticky allocation needed another writer: %#v, %v", retained, err)
			}
			target := extensionmcp.Target{Extension: "linear", ProfileID: store.DefaultProfileID, ServerName: "linear"}
			allocated, err := db.ExtensionMCP.Reserve(waitCtx, target, "", nil)
			if !errors.Is(err, context.DeadlineExceeded) || allocated.RuntimeName != "" ||
				!allocated.UpdatedAt.IsZero() {
				t.Fatalf("contended allocation = %#v, %v; want empty record and deadline exceeded", allocated, err)
			}
			if _, err := writer.ExecContext(ctx, "ROLLBACK"); err != nil {
				t.Fatal(err)
			}
			locked = false
			records, err := db.ExtensionMCP.ListAll(ctx)
			if err != nil || len(records) != 1 || records[0].Target != sticky {
				t.Fatalf("canceled allocation persisted = %#v, %v", records, err)
			}
			allocated, err = db.ExtensionMCP.Reserve(ctx, target, "", nil)
			if err != nil || allocated.RuntimeName != target.ServerName {
				t.Fatalf("allocation after writer release = %#v, %v", allocated, err)
			}
		},
	)
	// Invariant: scoped allocations are sticky and override edits cannot rename another definition.
	// Owner: extension MCP persistence; canonical suite: global_db_mcp_auth_test.go, IT-021.
	t.Run("Should persist collision-free names and isolated overrides across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		target := extensionmcp.Target{Extension: "github", ProfileID: store.DefaultProfileID, ServerName: "github"}
		allocated, err := db.ExtensionMCP.Reserve(ctx, target, "", []string{"github", "github.github"})
		if err != nil || allocated.RuntimeName != "github.github.2" {
			t.Fatalf("allocation=%#v: %v", allocated, err)
		}
		if err := db.ExtensionMCP.Update(
			ctx,
			target,
			extensionmcp.Override{Env: map[string]string{"REGION": "eu"}, URL: "https://example.com/override"},
		); err != nil {
			t.Fatal(err)
		}
		other := target
		other.Extension = "other"
		if _, err := db.ExtensionMCP.Reserve(
			ctx,
			other,
			allocated.RuntimeName,
			nil,
		); !errors.Is(
			err,
			extensionmcp.ErrNameTaken,
		) {
			t.Fatalf("explicit duplicate accepted: %v", err)
		}
		second, err := db.ExtensionMCP.Reserve(ctx, other, "", nil)
		if err != nil || second.RuntimeName != "github" {
			t.Fatalf("free plain name not selected: %#v %v", second, err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err = OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		retained, err := db.ExtensionMCP.Reserve(ctx, target, "", nil)
		if err != nil || retained.RuntimeName != allocated.RuntimeName || retained.Env["REGION"] != "eu" ||
			retained.URL != "https://example.com/override" {
			t.Fatalf("allocation/override changed on reopen: %#v %v", retained, err)
		}
		if _, err := db.ExtensionMCP.Reserve(
			ctx,
			target,
			"",
			[]string{retained.RuntimeName},
		); !errors.Is(
			err,
			extensionmcp.ErrNameTaken,
		) {
			t.Fatalf("manual collision did not fail: %v", err)
		}
		if err := db.ExtensionMCP.DeleteInstance(ctx, other.Extension, other.ProfileID, other.WorkspaceID); err != nil {
			t.Fatal(err)
		}
		sticky, err := db.ExtensionMCP.Reserve(ctx, target, "", nil)
		if err != nil || sticky.RuntimeName != allocated.RuntimeName {
			t.Fatalf("removing competitor renamed allocation: %v", err)
		}
		workspace := target
		workspace.WorkspaceID = "workspace-a"
		isolated, err := db.ExtensionMCP.Reserve(ctx, workspace, "", nil)
		if err != nil || isolated.RuntimeName != "github" || len(isolated.Env) != 0 {
			t.Fatalf("scope leaked override/allocation: %#v %v", isolated, err)
		}
		// Invariant: committed removal releases all profile projections, preserving workspace instances.
		named := target
		named.ProfileID = "named-profile"
		if _, err := db.ExtensionMCP.Reserve(ctx, named, "", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, `CREATE TRIGGER fail_mcp_retirement BEFORE DELETE ON extension_mcp_overrides WHEN OLD.profile = 'named-profile' BEGIN SELECT RAISE(ABORT, 'retirement failure'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.ExtensionMCP.DeleteWorkspace(ctx, target.Extension, ""); err == nil {
			t.Fatal("retirement fault ignored")
		}
		rows, err := db.ExtensionMCP.ListAll(ctx)
		if err != nil || len(rows) != 3 {
			t.Fatalf("partial retirement: %#v %v", rows, err)
		}
		// Invariant: failed-install allocation cleanup is atomic across exact targets.
		// Owner: SQLite allocation persistence; canonical suite: TestMCPAuthOwnerIsolation.
		if err := db.ExtensionMCP.DeleteTargets(ctx, []extensionmcp.Target{target, named}); err == nil {
			t.Fatal("batch retirement fault ignored")
		}
		rows, err = db.ExtensionMCP.ListAll(ctx)
		if err != nil || len(rows) != 3 {
			t.Fatalf("partial batch retirement: %#v %v", rows, err)
		}
		if _, err := db.DB().ExecContext(ctx, `DROP TRIGGER fail_mcp_retirement`); err != nil {
			t.Fatal(err)
		}
		if err := db.ExtensionMCP.DeleteWorkspace(ctx, target.Extension, ""); err != nil {
			t.Fatal(err)
		}
		rows, err = db.ExtensionMCP.ListAll(ctx)
		if err != nil || len(rows) != 1 || rows[0].WorkspaceID != workspace.WorkspaceID {
			t.Fatalf("retirement crossed workspace: %#v %v", rows, err)
		}
		if _, err := db.ExtensionMCP.Reserve(ctx, other, allocated.RuntimeName, nil); err != nil {
			t.Fatalf("committed removal did not release name: %v", err)
		}
	})
	t.Run(
		"Should keep equal server names independent for manual and extension owners in every scope [IT-021]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			db, err := OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			var targets []mcpauth.Target
			issuedAt := time.Now().UTC()
			for _, cell := range []mcpauth.Target{
				{Scope: mcpauth.ScopeUser, ServerName: "github"},
				{Scope: mcpauth.ScopeProfile, WorkspaceID: "marketing", ServerName: "github"},
				{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-a", ServerName: "github"},
				{Scope: mcpauth.ScopeWorkspaceProfile, WorkspaceID: "workspace-a@pf:marketing", ServerName: "github"},
			} {
				for _, owner := range []string{"manual", "extension:github", "extension:other"} {
					target := cell
					target.Owner = owner
					targets = append(targets, target)
					token := mcpAuthorizationTokenRecord(target, issuedAt)
					token.AccessToken = string(target.Scope) + ":" + owner
					if err := db.SaveMCPAuthToken(ctx, token); err != nil {
						t.Fatal(err)
					}
					registration := mcpOAuthRegistrationRecord(t, target, issuedAt)
					registration.ClientID = owner
					secrets := mcpOAuthRegistrationSecrets()
					secrets.ClientSecret = token.AccessToken
					if _, err := db.SaveMCPAuthRegistration(ctx, registration, secrets); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db, err = OpenGlobalDB(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			secretVault, err := db.vaultService()
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				token, err := db.GetMCPAuthToken(ctx, target)
				if err != nil || token.Target != target || token.AccessToken != string(target.Scope)+":"+target.Owner {
					t.Fatalf("owner token isolation failed for %v: %v", target, err)
				}
				registration, err := db.GetMCPAuthRegistration(ctx, target)
				if err != nil || registration.Target != target || registration.ClientID != target.Owner {
					t.Fatalf("owner registration isolation failed for %v: %v", target, err)
				}
				secret, err := secretVault.ResolveRef(ctx, registration.ClientSecretRef)
				if err != nil || secret != token.AccessToken {
					t.Fatalf("owner registration secret isolation failed for %v: %v", target, err)
				}
				if target.Owner == "extension:github" {
					if err := db.DeleteMCPAuthorizationState(ctx, target); err != nil {
						t.Fatal(err)
					}
					for _, ref := range mcpAuthorizationSecretRefs(t, target, registration) {
						assertVaultRefPresence(ctx, t, db.db, ref, false)
					}
				}
			}
			for _, target := range targets {
				_, tokenErr := db.GetMCPAuthToken(ctx, target)
				_, registrationErr := db.GetMCPAuthRegistration(ctx, target)
				if target.Owner == "extension:github" {
					if !errors.Is(tokenErr, mcpauth.ErrTokenNotFound) ||
						!errors.Is(registrationErr, mcpauth.ErrRegistrationNotFound) {
						t.Fatalf("logout retained authorization for %v", target)
					}
				} else if tokenErr != nil || registrationErr != nil {
					t.Fatalf("logout removed another owner's state: %v, %v", tokenErr, registrationErr)
				}
			}
		},
	)
}

func TestMCPAuthTokenStorePersistsAcrossReopenWithPrivatePermissions(t *testing.T) {
	t.Parallel()

	t.Run("Should persist encrypted scoped tokens across reopen with private permissions", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("os.Stat(%q) error = %v", path, err)
		}
		if got := info.Mode().Perm() & 0o077; got != 0 {
			t.Fatalf("global db permissions = %#o, want no group/other bits", info.Mode().Perm())
		}

		expiresAt := time.Date(2026, 4, 25, 14, 0, 0, 0, time.UTC)
		if err := db.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
			Target:                userMCPAuthTarget("linear"),
			DefinitionFingerprint: testMCPDefinitionFingerprint,
			Issuer:                "https://issuer.example",
			ClientID:              "client",
			Scopes:                []string{"read", "write"},
			RequestedScopes:       []string{"read", "write", "admin"},
			AccessToken:           "access-token",
			RefreshToken:          "refresh-token",
			TokenType:             "Bearer",
			ExpiresAt:             expiresAt,
			ObtainedAt:            expiresAt.Add(-time.Hour),
			UpdatedAt:             expiresAt.Add(-time.Minute),
		}); err != nil {
			t.Fatalf("SaveMCPAuthToken() error = %v", err)
		}
		var rawAccessToken, rawRefreshToken string
		if err := db.db.QueryRowContext(
			ctx,
			`SELECT access_token_ref, refresh_token_ref FROM mcp_auth_tokens
		 WHERE scope = ? AND workspace_id = ? AND server_name = ?`,
			"user",
			"",
			"linear",
		).Scan(&rawAccessToken, &rawRefreshToken); err != nil {
			t.Fatalf("query raw token row error = %v", err)
		}
		for label, raw := range map[string]string{"access": rawAccessToken, "refresh": rawRefreshToken} {
			plaintext := label + "-token"
			if raw == plaintext {
				t.Fatalf("raw %s token = %q, want vault ref without plaintext token material", label, raw)
			}
			if !strings.HasPrefix(raw, "vault:mcp/") {
				t.Fatalf("raw %s token = %q, want vault:mcp ref", label, raw)
			}
		}
		if got, want := rawAccessToken, "vault:mcp/user/linear/oauth/access-token"; got != want {
			t.Fatalf("raw access token ref = %q, want %q", got, want)
		}
		if got, want := rawRefreshToken, "vault:mcp/user/linear/oauth/refresh-token"; got != want {
			t.Fatalf("raw refresh token ref = %q, want %q", got, want)
		}
		var encryptedValue string
		if err := db.db.QueryRowContext(
			ctx,
			`SELECT encrypted_value FROM vault_secrets WHERE ref = ?`,
			rawAccessToken,
		).Scan(&encryptedValue); err != nil {
			t.Fatalf("query vault access token error = %v", err)
		}
		if strings.Contains(encryptedValue, "access-token") {
			t.Fatalf("vault encrypted access token = %q, want no plaintext token material", encryptedValue)
		}
		if _, err := os.Stat(path + ".mcp-auth.key"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.Stat(legacy MCP auth key) error = %v, want not exists", err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})

		token, err := reopened.GetMCPAuthToken(ctx, userMCPAuthTarget("linear"))
		if err != nil {
			t.Fatalf("GetMCPAuthToken() error = %v", err)
		}
		if token.AccessToken != "access-token" || token.RefreshToken != "refresh-token" {
			t.Fatalf("token = %#v, want persisted token material", token)
		}
		if len(token.Scopes) != 2 || token.Scopes[0] != "read" || token.Scopes[1] != "write" {
			t.Fatalf("token scopes = %#v", token.Scopes)
		}
		if !slices.Equal(token.RequestedScopes, []string{"read", "write", "admin"}) {
			t.Fatalf("token requested scopes = %#v, want the login request preserved", token.RequestedScopes)
		}
		if !token.ExpiresAt.Equal(expiresAt) {
			t.Fatalf("token expires_at = %s, want %s", token.ExpiresAt, expiresAt)
		}
		replacement := mcpauth.TokenRecord{
			Target: userMCPAuthTarget("linear"), DefinitionFingerprint: testMCPDefinitionFingerprint,
			ClientID:    "client",
			AccessToken: "replacement-access-token",
			ObtainedAt:  expiresAt,
			UpdatedAt:   expiresAt,
		}
		if err := reopened.SaveMCPAuthToken(ctx, replacement); err != nil {
			t.Fatalf("SaveMCPAuthToken(without refresh) error = %v", err)
		}
		replaced, err := reopened.GetMCPAuthToken(ctx, replacement.Target)
		if err != nil {
			t.Fatalf("GetMCPAuthToken(replaced) error = %v", err)
		}
		if replaced.AccessToken != replacement.AccessToken || replaced.RefreshToken != "" {
			t.Fatalf("replaced token = %#v, want new access token without refresh token", replaced)
		}
		if err := reopened.Close(ctx); err != nil {
			t.Fatalf("Close(after rotation) error = %v", err)
		}

		reopenedAfterRotation, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(after rotation) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopenedAfterRotation.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened after rotation) error = %v", err)
			}
		})
		replaced, err = reopenedAfterRotation.GetMCPAuthToken(ctx, replacement.Target)
		if err != nil {
			t.Fatalf("GetMCPAuthToken(after rotation reopen) error = %v", err)
		}
		if replaced.AccessToken != replacement.AccessToken || replaced.RefreshToken != "" {
			t.Fatalf("reopened rotated token = %#v, want new access token without refresh token", replaced)
		}
		assertVaultRefPresence(ctx, t, reopenedAfterRotation.db, rawRefreshToken, false)

		if err := reopenedAfterRotation.DeleteMCPAuthToken(ctx, userMCPAuthTarget("linear")); err != nil {
			t.Fatalf("DeleteMCPAuthToken() error = %v", err)
		}
		if _, err := reopenedAfterRotation.GetMCPAuthToken(
			ctx,
			userMCPAuthTarget("linear"),
		); !errors.Is(
			err,
			mcpauth.ErrTokenNotFound,
		) {
			t.Fatalf("GetMCPAuthToken(deleted) error = %v, want ErrTokenNotFound", err)
		}
	})
}

// The Vault store owns exactly one durable occurrence per removed grant and its mute decision.
func TestMCPAuthGrantRejectionPersistence(t *testing.T) {
	t.Parallel()

	t.Run("Should retain the rejection identity across reopen and omit a muted replacement grant", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if db != nil {
				if err := db.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			}
		})
		workspaceID := registerWorkspaceForGlobalTests(t, db, "oauth-notice", t.TempDir())
		token := mcpAuthTokenAtomicityRecord("linear", "fixture-access", "fixture-refresh")
		token.Target.Scope, token.Target.WorkspaceID = mcpauth.ScopeWorkspace, workspaceID
		failure := mcpauth.RefreshFailure{Class: "invalid_grant", HTTPStatus: 400, OAuthError: "invalid_grant",
			GrantRejected: true, Attempts: 1, OccurredAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
		if err := db.SaveMCPAuthToken(ctx, token); err != nil {
			t.Fatal(err)
		}
		notice, err := db.RejectMCPAuthGrant(ctx, token.Target, failure)
		if err != nil || notice == nil || !notice.Notify {
			t.Fatalf("initial grant rejection = %+v, %v", notice, err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err = OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if duplicate, err := db.RejectMCPAuthGrant(ctx, token.Target, failure); err != nil || duplicate != nil {
			t.Fatalf("reopened store created a duplicate: %+v, %v", duplicate, err)
		}
		if notices, err := db.ListMCPAuthGrantNotices(
			ctx,
		); err != nil || len(notices) != 1 ||
			notices[0].ID != notice.ID {
			t.Fatalf("reopened store lost the occurrence: %+v, %v", notices, err)
		}
		if _, err := db.GetMCPAuthToken(ctx, token.Target); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("ended token read = %v, want token not found", err)
		}
		if err := db.SaveMCPAuthToken(ctx, token); err != nil {
			t.Fatal(err)
		}
		if notices, err := db.ListMCPAuthGrantNotices(ctx); err != nil || len(notices) != 0 {
			t.Fatalf("replacement token left a notice: %+v, %v", notices, err)
		}
		if err := db.ReplaceAttentionWorkspaceMutes(ctx, store.DefaultProfileID, []string{workspaceID}); err != nil {
			t.Fatal(err)
		}
		muted, err := db.RejectMCPAuthGrant(ctx, token.Target, failure)
		if err != nil || muted == nil || muted.ID == notice.ID || muted.Notify {
			t.Fatalf("muted grant rejection = %+v, %v", muted, err)
		}
		if notices, err := db.ListMCPAuthGrantNotices(ctx); err != nil || len(notices) != 0 {
			t.Fatalf("muted grant appeared in the bell: %+v, %v", notices, err)
		}
		if stored, err := db.GetMCPAuthGrantFailure(ctx, token.Target.Normalize()); err != nil || stored == nil ||
			!stored.GrantRejected || stored.OAuthError != "invalid_grant" {
			t.Fatalf("muting the notice lost the OAuth status: %+v, %v", stored, err)
		}
	})

	t.Run("Should keep a profile notice that ends while its profile is archived", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		profileID := "01ARZ3NDEKTSV4RRFFQ69G5FAW"
		now := store.FormatTimestamp(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))
		if _, err := db.db.ExecContext(ctx, `INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, 'marketing', '#8E8EB5', 'circle', 'active', ?)`, profileID, now); err != nil {
			t.Fatal(err)
		}
		token := mcpAuthTokenAtomicityRecord("linear", "fixture-access", "fixture-refresh")
		token.Target.Scope, token.Target.WorkspaceID = mcpauth.ScopeProfile, "marketing"
		if err := db.SaveMCPAuthToken(ctx, token); err != nil {
			t.Fatal(err)
		}
		setState := func(state, archivedAt any) {
			t.Helper()
			if _, err := db.db.ExecContext(ctx, `UPDATE profiles SET state = ?, archived_at = ? WHERE id = ?`,
				state, archivedAt, profileID); err != nil {
				t.Fatal(err)
			}
		}
		setState("archived", now)
		notice, err := db.RejectMCPAuthGrant(ctx, token.Target, mcpauth.RefreshFailure{
			Class: "invalid_grant", HTTPStatus: 400, OAuthError: "invalid_grant", GrantRejected: true,
			Attempts: 1, OccurredAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		})
		if err != nil || notice == nil || notice.ProfileID != profileID || !notice.Notify {
			t.Fatalf("archived profile grant rejection = %+v, %v", notice, err)
		}
		if notices, err := db.ListMCPAuthGrantNotices(ctx); err != nil || len(notices) != 0 {
			t.Fatalf("archived profile notice appeared in the bell: %+v, %v", notices, err)
		}
		setState("active", nil)
		if notices, err := db.ListMCPAuthGrantNotices(ctx); err != nil || len(notices) != 1 ||
			notices[0].ID != notice.ID {
			t.Fatalf("unarchived profile lost its notice: %+v, %v", notices, err)
		}
	})
}

func TestMCPAuthTokenStoreRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		token mcpauth.TokenRecord
	}{
		{
			name: "Should reject a missing access token",
			token: mcpauth.TokenRecord{
				Target: userMCPAuthTarget("linear"), DefinitionFingerprint: testMCPDefinitionFingerprint,
				ClientID: "client",
			},
		},
		{
			name: "Should reject a missing client ID",
			token: mcpauth.TokenRecord{
				Target: userMCPAuthTarget("linear"), DefinitionFingerprint: testMCPDefinitionFingerprint,
				AccessToken: "access-token",
			},
		},
		{
			name: "Should reject a missing definition fingerprint",
			token: mcpauth.TokenRecord{
				Target: userMCPAuthTarget("linear"), ClientID: "client", AccessToken: "access-token",
			},
		},
		{
			name: "Should reject an ambiguous target",
			token: mcpauth.TokenRecord{
				Target: mcpauth.Target{
					Scope: mcpauth.ScopeUser, WorkspaceID: "workspace-a", ServerName: "linear",
				},
				DefinitionFingerprint: testMCPDefinitionFingerprint,
				ClientID:              "client",
				AccessToken:           "access-token",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			db := openTestGlobalDB(t)
			if err := db.SaveMCPAuthToken(ctx, tc.token); err == nil {
				t.Fatal("SaveMCPAuthToken() error = nil, want invalid token failure")
			}
		})
	}

	t.Run("Should validate read and delete targets", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		invalid := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, ServerName: "linear"}
		if _, err := db.GetMCPAuthToken(ctx, invalid); err == nil {
			t.Fatal("GetMCPAuthToken(invalid target) error = nil, want validation failure")
		}
		if err := db.DeleteMCPAuthToken(ctx, invalid); err == nil {
			t.Fatal("DeleteMCPAuthToken(invalid target) error = nil, want validation failure")
		}
		if err := db.DeleteMCPAuthToken(ctx, userMCPAuthTarget("missing")); err != nil {
			t.Fatalf("DeleteMCPAuthToken(missing target) error = %v, want idempotent success", err)
		}
	})
}

func TestMCPAuthTokenStoreIsolatesSameNamedScopedCredentials(t *testing.T) {
	t.Parallel()

	t.Run("Should isolate same-named credentials across user and workspace scopes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		issuedAt := time.Date(2026, 7, 13, 15, 0, 0, 0, time.UTC)
		targets := []mcpauth.Target{
			userMCPAuthTarget("linear"),
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-a", ServerName: "linear"},
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace/b", ServerName: "linear"},
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-a", ServerName: "QA OAuth MCP"},
		}
		for index, target := range targets {
			if err := db.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target:                target,
				DefinitionFingerprint: testMCPDefinitionFingerprint,
				ClientID:              "client-id",
				AccessToken:           fmt.Sprintf("access-token-%d", index),
				RefreshToken:          fmt.Sprintf("refresh-token-%d", index),
				TokenType:             "Bearer",
				ObtainedAt:            issuedAt,
				UpdatedAt:             issuedAt,
			}); err != nil {
				t.Fatalf("SaveMCPAuthToken(%#v) error = %v", target, err)
			}
		}

		for index, target := range targets {
			token, err := db.GetMCPAuthToken(ctx, target)
			if err != nil {
				t.Fatalf("GetMCPAuthToken(%#v) error = %v", target, err)
			}
			if got, want := token.AccessToken, fmt.Sprintf("access-token-%d", index); got != want {
				t.Fatalf("GetMCPAuthToken(%#v).AccessToken = %q, want %q", target, got, want)
			}
			var accessRef string
			if err := db.db.QueryRowContext(
				ctx,
				`SELECT access_token_ref FROM mcp_auth_tokens
			 WHERE scope = ? AND workspace_id = ? AND server_name = ?`,
				string(target.Scope),
				target.WorkspaceID,
				target.ServerName,
			).Scan(&accessRef); err != nil {
				t.Fatalf("query access ref for %#v error = %v", target, err)
			}
			prefix, err := vault.MCPSecretOwnerPrefix(
				vault.MCPSecretTarget{
					Scope:       string(target.Scope),
					WorkspaceID: target.WorkspaceID,
					ServerName:  target.ServerName,
				},
			)
			if err != nil {
				t.Fatalf("MCPSecretOwnerPrefix(%#v) error = %v", target, err)
			}
			if got, want := accessRef, prefix+"oauth/access-token"; got != want {
				t.Fatalf("access ref for %#v = %q, want %q", target, got, want)
			}
		}

		listed, err := db.ListMCPAuthTokens(ctx)
		if err != nil {
			t.Fatalf("ListMCPAuthTokens() error = %v", err)
		}
		if len(listed) != len(targets) {
			t.Fatalf("ListMCPAuthTokens() count = %d, want %d", len(listed), len(targets))
		}
		listedByTarget := make(map[string]mcpauth.TokenRecord, len(listed))
		for _, token := range listed {
			key, err := token.Target.Key()
			if err != nil {
				t.Fatalf("listed target %#v is invalid: %v", token.Target, err)
			}
			listedByTarget[key] = token
		}
		for index, target := range targets {
			key, err := target.Key()
			if err != nil {
				t.Fatalf("target %#v is invalid: %v", target, err)
			}
			token, ok := listedByTarget[key]
			if !ok {
				t.Fatalf("ListMCPAuthTokens() omitted target %#v", target)
			}
			if got, want := token.AccessToken, fmt.Sprintf("access-token-%d", index); got != want {
				t.Fatalf("listed token for %#v = %q, want %q", target, got, want)
			}
		}

		if err := db.DeleteMCPAuthToken(ctx, targets[1]); err != nil {
			t.Fatalf("DeleteMCPAuthToken(workspace-a) error = %v", err)
		}
		if _, err := db.GetMCPAuthToken(ctx, targets[1]); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("GetMCPAuthToken(deleted workspace-a) error = %v, want ErrTokenNotFound", err)
		}
		for _, target := range []mcpauth.Target{targets[0], targets[2]} {
			if _, err := db.GetMCPAuthToken(ctx, target); err != nil {
				t.Fatalf("GetMCPAuthToken(preserved %#v) error = %v", target, err)
			}
		}
	})
}

func TestMCPOAuthRegistrationStorePersistsTargetScopedDCRState(t *testing.T) {
	t.Parallel()

	t.Run("Should persist DCR registration metadata and delete only its target secrets", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		issuedAt := time.Date(2026, 7, 30, 15, 0, 0, 0, time.UTC)
		target := mcpauth.Target{
			Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-dcr", ServerName: "linear",
		}
		registration := mcpOAuthRegistrationRecord(t, target, issuedAt)
		saved, err := db.SaveMCPAuthRegistration(ctx, registration, mcpOAuthRegistrationSecrets())
		if err != nil {
			t.Fatalf("SaveMCPAuthRegistration() error = %v", err)
		}
		stored, err := db.GetMCPAuthRegistration(ctx, target)
		if err != nil {
			t.Fatalf("GetMCPAuthRegistration() error = %v", err)
		}
		if stored.ClientID != saved.ClientID || stored.ResourceURL != saved.ResourceURL {
			t.Fatalf("stored registration = %#v, want persisted client and resource identity", stored)
		}
		if stored.TokenEndpointAuthMethod != saved.TokenEndpointAuthMethod {
			t.Fatalf(
				"stored token endpoint auth method = %q, want %q",
				stored.TokenEndpointAuthMethod,
				saved.TokenEndpointAuthMethod,
			)
		}
		if stored.ClientSecretRef != saved.ClientSecretRef ||
			stored.RegistrationAccessTokenRef != saved.RegistrationAccessTokenRef {
			t.Fatalf("stored registration refs = %#v, want DCR vault refs", stored)
		}
		if !stored.ClientIDIssuedAt.Equal(saved.ClientIDIssuedAt) ||
			!stored.ClientSecretExpiresAt.Equal(saved.ClientSecretExpiresAt) {
			t.Fatalf("stored registration times = %#v, want issued and expiry times", stored)
		}

		if err := db.DeleteMCPAuthRegistration(ctx, target); err != nil {
			t.Fatalf("DeleteMCPAuthRegistration() error = %v", err)
		}
		if _, err := db.GetMCPAuthRegistration(ctx, target); !errors.Is(err, mcpauth.ErrRegistrationNotFound) {
			t.Fatalf("GetMCPAuthRegistration(deleted) error = %v, want ErrRegistrationNotFound", err)
		}
		for _, ref := range []string{saved.ClientSecretRef, saved.RegistrationAccessTokenRef} {
			assertVaultRefPresence(ctx, t, db.db, ref, false)
		}
	})

	t.Run("Should persist empty registration scopes as a JSON array", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		registration := mcpOAuthRegistrationRecord(
			t,
			userMCPAuthTarget("empty-scopes"),
			time.Date(2026, 7, 30, 15, 15, 0, 0, time.UTC),
		)
		registration.Scopes = nil
		saved, err := db.SaveMCPAuthRegistration(ctx, registration, mcpOAuthRegistrationSecrets())
		if err != nil {
			t.Fatalf("SaveMCPAuthRegistration(empty scopes) error = %v", err)
		}
		if saved.Scopes == nil || len(saved.Scopes) != 0 {
			t.Fatalf("SaveMCPAuthRegistration(empty scopes).Scopes = %#v, want non-nil empty slice", saved.Scopes)
		}
		var scopesJSON string
		if err := db.db.QueryRowContext(
			ctx,
			`SELECT scopes_json FROM mcp_oauth_registrations
			 WHERE scope = ? AND workspace_id = ? AND server_name = ?`,
			string(saved.Target.Scope),
			saved.Target.WorkspaceID,
			saved.Target.ServerName,
		).Scan(&scopesJSON); err != nil {
			t.Fatalf("query persisted registration scopes error = %v", err)
		}
		if scopesJSON != `[]` {
			t.Fatalf("persisted scopes_json = %q, want []", scopesJSON)
		}
	})

	t.Run("Should reject a registration access token without its management URI", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		registration := mcpOAuthRegistrationRecord(
			t,
			userMCPAuthTarget("linear"),
			time.Date(2026, 7, 30, 15, 30, 0, 0, time.UTC),
		)
		registration.RegistrationClientURI = ""

		if _, err := db.SaveMCPAuthRegistration(ctx, registration, mcpOAuthRegistrationSecrets()); err == nil {
			t.Fatal("SaveMCPAuthRegistration() error = nil, want access token and URI validation failure")
		} else if !strings.Contains(err.Error(), "access token and client URI must be set together") {
			t.Fatalf("SaveMCPAuthRegistration() error = %v, want paired management credential validation", err)
		}
	})

	t.Run("Should delete full authorization state only for its exact target", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		issuedAt := time.Date(2026, 7, 30, 16, 0, 0, 0, time.UTC)
		targets := []mcpauth.Target{
			userMCPAuthTarget("linear"),
			{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "workspace-authorization", ServerName: "linear"},
		}
		registrations := make([]mcpauth.ClientRegistration, 0, len(targets))
		for _, target := range targets {
			if err := db.SaveMCPAuthToken(ctx, mcpAuthorizationTokenRecord(target, issuedAt)); err != nil {
				t.Fatalf("SaveMCPAuthToken(%#v) error = %v", target, err)
			}
			registration, err := db.SaveMCPAuthRegistration(
				ctx,
				mcpOAuthRegistrationRecord(t, target, issuedAt),
				mcpOAuthRegistrationSecrets(),
			)
			if err != nil {
				t.Fatalf("SaveMCPAuthRegistration(%#v) error = %v", target, err)
			}
			registrations = append(registrations, registration)
		}

		if err := db.DeleteMCPAuthorizationState(ctx, targets[0]); err != nil {
			t.Fatalf("DeleteMCPAuthorizationState(user) error = %v", err)
		}
		if err := db.DeleteMCPAuthorizationState(ctx, targets[0]); err != nil {
			t.Fatalf("DeleteMCPAuthorizationState(user retry) error = %v", err)
		}
		if _, err := db.GetMCPAuthToken(ctx, targets[0]); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("GetMCPAuthToken(deleted user) error = %v, want ErrTokenNotFound", err)
		}
		if _, err := db.GetMCPAuthRegistration(ctx, targets[0]); !errors.Is(err, mcpauth.ErrRegistrationNotFound) {
			t.Fatalf("GetMCPAuthRegistration(deleted user) error = %v, want ErrRegistrationNotFound", err)
		}
		for _, ref := range mcpAuthorizationSecretRefs(t, targets[0], registrations[0]) {
			assertVaultRefPresence(ctx, t, db.db, ref, false)
		}
		if _, err := db.GetMCPAuthToken(ctx, targets[1]); err != nil {
			t.Fatalf("GetMCPAuthToken(preserved workspace) error = %v", err)
		}
		if _, err := db.GetMCPAuthRegistration(ctx, targets[1]); err != nil {
			t.Fatalf("GetMCPAuthRegistration(preserved workspace) error = %v", err)
		}
		for _, ref := range mcpAuthorizationSecretRefs(t, targets[1], registrations[1]) {
			assertVaultRefPresence(ctx, t, db.db, ref, true)
		}
	})
}

func TestMCPAuthTokenScopeMigration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should backfill both OAuth owners as manual without changing credential rows or vault bytes [IT-016]",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
			prefix := globalMigrationPrefixBefore(t, "00113_schema.sql")
			if err := copyGlobalMigrationTemplate(path, prefix); err != nil {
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
		if err := copyGlobalMigrationTemplate(databasePath, prefixStream); err != nil {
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
		if err := copyGlobalMigrationTemplate(databasePath, prefix); err != nil {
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
		if err := copyGlobalMigrationTemplate(databasePath, prefix); err != nil {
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

func assertVaultRefPresence(ctx context.Context, t *testing.T, db *sql.DB, ref string, want bool) {
	t.Helper()
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vault_secrets WHERE ref = ?`, ref).
		Scan(&count); err != nil {
		t.Fatalf("count vault ref %q error = %v", ref, err)
	}
	if got := count == 1; got != want {
		t.Fatalf("vault ref %q presence = %t, want %t", ref, got, want)
	}
}

func userMCPAuthTarget(serverName string) mcpauth.Target {
	return mcpauth.Target{Scope: mcpauth.ScopeUser, ServerName: serverName}
}

func mcpOAuthRegistrationRecord(
	t *testing.T,
	target mcpauth.Target,
	issuedAt time.Time,
) mcpauth.ClientRegistration {
	t.Helper()
	return mcpauth.ClientRegistration{
		Target:                  target,
		DefinitionFingerprint:   testMCPDefinitionFingerprint,
		ResourceURL:             "https://mcp.example/resource",
		Issuer:                  "https://issuer.example",
		ClientID:                "dcr-client",
		TokenEndpointAuthMethod: "client_secret_basic",
		RegistrationClientURI:   "https://issuer.example/register/dcr-client",
		ClientIDIssuedAt:        issuedAt,
		ClientSecretExpiresAt:   issuedAt.Add(time.Hour),
		RedirectURL:             "http://127.0.0.1:8787/callback",
		Scopes:                  []string{"read", "write"},
		UpdatedAt:               issuedAt,
	}
}

func mcpOAuthRegistrationSecrets() mcpauth.RegistrationSecrets {
	return mcpauth.RegistrationSecrets{
		ClientSecret:            "client-secret",
		RegistrationAccessToken: "registration-access-token",
	}
}

func mcpAuthorizationTokenRecord(target mcpauth.Target, issuedAt time.Time) mcpauth.TokenRecord {
	return mcpauth.TokenRecord{
		Target:                target,
		DefinitionFingerprint: testMCPDefinitionFingerprint,
		Issuer:                "https://issuer.example",
		ClientID:              "dcr-client",
		AccessToken:           "access-token",
		RefreshToken:          "refresh-token",
		ObtainedAt:            issuedAt,
		UpdatedAt:             issuedAt,
	}
}

func mcpAuthorizationSecretRefs(
	t *testing.T,
	target mcpauth.Target,
	registration mcpauth.ClientRegistration,
) []string {
	t.Helper()
	prefix, err := vault.MCPSecretOwnerPrefix(target.VaultTarget())
	if err != nil {
		t.Fatalf("MCPSecretOwnerPrefix(%#v) error = %v", target, err)
	}
	return []string{
		prefix + "oauth/access-token",
		prefix + "oauth/refresh-token",
		registration.ClientSecretRef,
		registration.RegistrationAccessTokenRef,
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

// Invariant: approvals survive reopen and a same-name definition in another file
// cannot overwrite them. Owner: globaldb MCP persistence; canonical auth storage suite.
func TestMCPApprovalSourceIsolationAndReopen(t *testing.T) {
	t.Parallel()
	t.Run("Should retain independent source keys and update one approval", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspaceID := "ws_1111111111111111"
		if err := db.InsertWorkspace(
			t.Context(),
			compozyworkspace.Workspace{ID: workspaceID, RootDir: t.TempDir(), Name: "approval"},
		); err != nil {
			t.Fatal(err)
		}
		first := store.MCPApproval{
			ID:               "mcpa-one",
			ProfileID:        store.DefaultProfileID,
			WorkspaceID:      workspaceID,
			ServerName:       "sentry",
			SourceID:         ".compozy/mcp.json",
			DefinitionDigest: "first",
			ApprovedAt:       time.Now().UTC(),
		}
		second := first
		second.ID = "mcpa-two"
		second.SourceID = ".compozy/agents/worker/mcp.json"
		second.DefinitionDigest = "second"
		for _, approval := range []store.MCPApproval{first, second} {
			if err := db.PutMCPServerApproval(t.Context(), approval); err != nil {
				t.Fatal(err)
			}
		}
		first.ID = "mcpa-update"
		first.DefinitionDigest = "updated"
		if err := db.PutMCPServerApproval(t.Context(), first); err != nil {
			t.Fatal(err)
		}
		path := db.Path()
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenGlobalDB(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		rows, err := reopened.ListMCPServerApprovals(t.Context(), store.DefaultProfileID, workspaceID)
		if err != nil || len(rows) != 2 {
			t.Fatalf("reopened approvals=%+v %v", rows, err)
		}
		for _, row := range rows {
			if row.SourceID == first.SourceID && row.DefinitionDigest != "updated" ||
				row.SourceID == second.SourceID && row.DefinitionDigest != "second" {
				t.Fatalf("source overwrite=%+v", row)
			}
		}
		if err := reopened.DeleteMCPServerApproval(
			t.Context(),
			store.DefaultProfileID,
			workspaceID,
			first.ServerName,
			first.SourceID,
		); err != nil {
			t.Fatal(err)
		}
		rows, err = reopened.ListMCPServerApprovals(t.Context(), store.DefaultProfileID, workspaceID)
		if err != nil || len(rows) != 1 || rows[0].SourceID != second.SourceID {
			t.Fatalf("source-specific revoke=%+v %v", rows, err)
		}
	})
}
