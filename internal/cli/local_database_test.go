package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/storagereport"
	"github.com/compozy/compozy/internal/testutil"
)

func TestOpenLocalGlobalDatabaseMigrationErrors(t *testing.T) {
	t.Run("Should preserve structured legacy errors for every direct-open surface", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		seedLegacyCLIDatabase(t, path)
		canonicalPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatalf("EvalSymlinks(legacy database) error = %v", err)
		}

		for _, surface := range []string{"provider auth", "extension"} {
			t.Run("Should return "+surface+" refusal", func(t *testing.T) {
				t.Parallel()

				_, err := openLocalGlobalDatabase(ctx, path, surface)
				if !errors.Is(err, store.ErrLegacyDatabase) {
					t.Fatalf("openLocalGlobalDatabase(%s) error = %v, want ErrLegacyDatabase", surface, err)
				}

				openErr, openErrMatched := errors.AsType[*localDatabaseOpenError](err)
				if !openErrMatched {
					t.Fatalf("openLocalGlobalDatabase(%s) error type = %T, want *localDatabaseOpenError", surface, err)
				}
				if openErr.Surface != surface || openErr.Path != canonicalPath {
					t.Fatalf("structured error = %#v, want surface %q path %q", openErr, surface, canonicalPath)
				}
				if !strings.Contains(err.Error(), canonicalPath) ||
					!strings.Contains(err.Error(), "complete COMPOZY_HOME or workspace .compozy directory") {
					t.Fatalf(
						"openLocalGlobalDatabase(%s) error = %q, want path and whole-family remediation",
						surface,
						err,
					)
				}
			})
		}
	})

	t.Run("Should preserve structured ahead-schema errors and remediation", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := globaldb.OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(seed ahead) error = %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO goose_db_version_global (version_id, is_applied) VALUES (999, 1)`,
		); err != nil {
			t.Fatalf("insert ahead migration version error = %v", err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatalf("GlobalDB.Close(seed ahead) error = %v", err)
		}

		_, err = openLocalGlobalDatabase(ctx, path, "provider auth")
		if !errors.Is(err, store.ErrSchemaAhead) {
			t.Fatalf("openLocalGlobalDatabase(ahead) error = %v, want ErrSchemaAhead", err)
		}
		if _, ok := errors.AsType[*localDatabaseOpenError](err); !ok {
			t.Fatalf("openLocalGlobalDatabase(ahead) error type = %T, want *localDatabaseOpenError", err)
		}
		if !strings.Contains(err.Error(), "install a newer CompozyOS binary") ||
			!strings.Contains(err.Error(), "complete COMPOZY_HOME or workspace .compozy directory") {
			t.Fatalf("openLocalGlobalDatabase(ahead) error = %q, want deterministic remediation", err)
		}
	})
}

// This test mutates COMPOZY_HOME and the process-wide slog default, so its cases must stay serial.
func TestExecuteContextLocalDatabaseMigrationErrors(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		surface       string
		prepareConfig bool
	}{
		{
			name:          "provider auth",
			args:          []string{"provider", "auth", "status", "claude", "--no-probe", "-o", "json"},
			surface:       "provider auth",
			prepareConfig: true,
		},
		{name: "extension", args: []string{"extension", "list", "-o", "json"}, surface: "extension"},
	}
	states := []struct {
		name string
		code string
		seed func(t *testing.T, path string)
	}{
		{
			name: "legacy database",
			code: diagnosticcontract.CodeLegacyDatabase,
			seed: seedLegacyCLIDatabase,
		},
		{
			name: "ahead database",
			code: diagnosticcontract.CodeSchemaAhead,
			seed: seedAheadCLIDatabase,
		},
	}

	for _, state := range states {
		for _, tt := range tests {
			t.Run("Should emit one JSON envelope for "+tt.name+" against a "+state.name, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("COMPOZY_HOME", home)
				if tt.prepareConfig {
					writeLocalDatabaseProviderConfig(t, home)
				}
				databasePath := filepath.Join(home, store.GlobalDatabaseName)
				state.seed(t, databasePath)
				canonicalPath, err := filepath.EvalSymlinks(databasePath)
				if err != nil {
					t.Fatalf("EvalSymlinks(database) error = %v", err)
				}

				var stdout bytes.Buffer
				var stderr bytes.Buffer
				previousLogger := slog.Default()
				slog.SetDefault(slog.New(slog.NewTextHandler(&stderr, nil)))
				t.Cleanup(func() {
					slog.SetDefault(previousLogger)
				})

				if exitCode := ExecuteContext(testutil.Context(t), tt.args, &stdout, &stderr); exitCode == 0 {
					t.Fatalf("ExecuteContext(%s) exit code = 0, want non-zero", tt.name)
				}
				if stdout.Len() != 0 {
					t.Fatalf("ExecuteContext(%s) stdout = %q, want empty", tt.name, stdout.String())
				}
				var payload contract.ErrorPayload
				if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &payload); err != nil {
					t.Fatalf("json.Unmarshal(%s stderr) error = %v; stderr = %q", tt.name, err, stderr.String())
				}
				if payload.Diagnostic == nil || payload.Diagnostic.Code != state.code {
					t.Fatalf(
						"ExecuteContext(%s) diagnostic = %#v, want code %q",
						tt.name,
						payload.Diagnostic,
						state.code,
					)
				}
				if got := payload.Diagnostic.Evidence["surface"]; got != tt.surface {
					t.Fatalf("ExecuteContext(%s) surface = %#v, want %q", tt.name, got, tt.surface)
				}
				reportedPath, ok := payload.Diagnostic.Evidence["offending_path"].(string)
				if !ok {
					t.Fatalf(
						"ExecuteContext(%s) path = %#v, want a string",
						tt.name,
						payload.Diagnostic.Evidence["offending_path"],
					)
				}
				resolvedPath, err := filepath.EvalSymlinks(reportedPath)
				if err != nil {
					t.Fatalf("EvalSymlinks(reported path) error = %v", err)
				}
				if got := resolvedPath; got != canonicalPath {
					t.Fatalf("ExecuteContext(%s) path = %#v, want %q", tt.name, got, canonicalPath)
				}
				if !strings.Contains(
					payload.Diagnostic.Message,
					"complete COMPOZY_HOME or workspace .compozy directory",
				) {
					t.Fatalf(
						"ExecuteContext(%s) message = %q, want whole-family remediation",
						tt.name,
						payload.Diagnostic.Message,
					)
				}
			})
		}
	}
}

func TestLocalDatabaseLanguage(t *testing.T) {
	t.Run("Should preserve the legacy table and path in the localized recovery instructions", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		seedLegacyCLIDatabase(t, path)
		_, err := openLocalGlobalDatabase(testutil.Context(t), path, "provider auth")
		failure, ok := errors.AsType[*localDatabaseOpenError](err)
		if !ok || !errors.Is(err, store.ErrLegacyDatabase) {
			t.Fatalf("legacy refusal = %v", err)
		}
		got, rendered := renderHumanExecutionError(err)
		if !rendered || !strings.Contains(got, "autenticação do provedor") ||
			!strings.Contains(got, failure.Path) || !strings.Contains(got, "tabela antiga schema_migrations") ||
			!strings.Contains(got, "todo o diretório COMPOZY_HOME") {
			t.Fatalf("human refusal = %q", got)
		}
		payload := failure.errorPayload()
		if payload.Diagnostic == nil || payload.Diagnostic.Code != diagnosticcontract.CodeLegacyDatabase ||
			!strings.Contains(payload.Diagnostic.Message, "contains legacy table schema_migrations") {
			t.Fatalf("machine refusal = %#v", payload.Diagnostic)
		}
	})
	t.Run("Should keep upgrade codes and operating system errors verbatim", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := &localDatabaseOpenError{Surface: "extension", Path: "database.db", Err: &store.SQLiteUpgradeError{
			Code: store.SQLiteUpgradeInProgress, Path: "database.db", Step: "preflight", Cause: errors.New("active"),
		}}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "database_upgrade_in_progress em database.db (preflight)") ||
			!strings.HasSuffix(got, "Seus dados permanecem intactos: active") {
			t.Fatalf("human refusal = %q", got)
		}
	})
}

func seedLegacyCLIDatabase(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open(legacy) error = %v", err)
	}
	if _, err := db.ExecContext(testutil.Context(t), `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		checksum TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create legacy schema_migrations error = %v", err)
	}
	if _, err := db.ExecContext(testutil.Context(t), `WITH RECURSIVE versions(version) AS (
		SELECT 1 UNION ALL SELECT version + 1 FROM versions WHERE version < 61
	) INSERT INTO schema_migrations (version, name, checksum, applied_at)
	SELECT version, printf('legacy_%02d', version), printf('checksum-%02d', version), '2026-07-10T00:00:00Z'
	FROM versions`); err != nil {
		t.Fatalf("seed legacy schema_migrations error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close(legacy) error = %v", err)
	}
}

func seedAheadCLIDatabase(t *testing.T, path string) {
	t.Helper()
	ctx := testutil.Context(t)
	db, err := globaldb.OpenGlobalDB(ctx, path)
	if err != nil {
		t.Fatalf("OpenGlobalDB(ahead seed) error = %v", err)
	}
	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO goose_db_version_global (version_id, is_applied) VALUES (999, 1)`,
	); err != nil {
		t.Fatalf("insert ahead migration version error = %v", err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatalf("GlobalDB.Close(ahead seed) error = %v", err)
	}
}

func writeLocalDatabaseProviderConfig(t *testing.T, home string) {
	t.Helper()
	contents := []byte(`[providers.claude]
auth_mode = "bound_secret"

[[providers.claude.credential_slots]]
name = "api_key"
target_env = "ANTHROPIC_KEY"
secret_ref = "vault:providers/claude/api-key"
kind = "api_key"
required = true
`)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), contents, 0o600); err != nil {
		t.Fatalf("WriteFile(provider config) error = %v", err)
	}
}

func TestDaemonStorage(t *testing.T) {
	t.Run("Should show totals before the eight largest file details", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		db := storagereport.Database{Kind: "session", Files: 10, Samples: make([]storagereport.Sample, 10)}
		db.Totals.Content = []storagereport.Content{{Type: "agent_message", Rows: 12, Bytes: 20}}
		text := formatStorageReport(storagereport.Report{Databases: []storagereport.Database{db}})
		if !strings.Contains(text, "omitted 2") || strings.Count(text, "free pages") != 8 ||
			!strings.Contains(text, "agent_message") ||
			strings.Index(text, "agent_message") > strings.Index(text, "File 1") {
			t.Fatalf("unexpected details: %s", text)
		}
	})

	for _, tc := range []struct{ name, lang, title string }{
		{"Should report local storage in English", "en", "Database storage"},
		{"Should report local storage in Portuguese", cliPortuguese, "Armazenamento dos bancos de dados"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.lang)
			deps := newTestDeps(t, &stubClient{})
			paths, err := deps.resolveHome()
			if err != nil {
				t.Fatal(err)
			}
			db, err := store.OpenSQLiteDatabase(t.Context(), paths.DatabaseFile, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})
			if _, err := db.ExecContext(t.Context(), `CREATE TABLE workspaces (id TEXT PRIMARY KEY)`); err != nil {
				t.Fatal(err)
			}
			human, _, err := executeRootCommand(t, deps, "daemon", "storage")
			if err != nil || !strings.Contains(human, tc.title) || !strings.Contains(human, "workspaces") ||
				strings.Contains(human, paths.HomeDir) {
				t.Fatalf("human = %q, error = %v", human, err)
			}
			detailed, progress, err := executeRootCommand(t, deps, "daemon", "storage", "--full", "--kind", "core")
			if err != nil || !strings.Contains(progress, "core") || !strings.Contains(detailed, "workspaces") ||
				strings.Contains(detailed, "telemetry") {
				t.Fatalf("full output = %q, progress = %q, error = %v", detailed, progress, err)
			}
			if _, _, err := executeRootCommand(t, deps, "daemon", "storage", "--kind", "core"); err == nil {
				t.Fatal("expected --kind to require --full")
			}
			_, jsonProgress, err := executeRootCommand(t, deps, "daemon", "storage", "--full", "-o", "json")
			if err != nil || jsonProgress != "" {
				t.Fatalf("json progress = %q, error = %v", jsonProgress, err)
			}
			output, _, err := executeRootCommand(t, deps, "daemon", "storage", "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			var report struct {
				Databases []struct {
					Kind  string
					Files int
				}
			}
			if err := json.Unmarshal([]byte(output), &report); err != nil {
				t.Fatal(err)
			}
			if len(report.Databases) != 5 || report.Databases[0].Kind != "core" || report.Databases[0].Files != 1 ||
				strings.Contains(output, paths.HomeDir) {
				t.Fatalf("storage = %s", output)
			}
		})
	}
}
