package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func seedTaskArchiveTestDB(t *testing.T) (compozyconfig.HomePaths, commandDeps) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	homePaths, err := compozyconfig.ResolveHomePathsFrom(home)
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := globaldb.OpenGlobalDB(t.Context(), homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	const workProfileID = "01J0000000000000000000WORK"
	rawDB := gdb.DB()
	statements := []string{
		`INSERT INTO profiles (id, name, color, icon, state, created_at)
		 VALUES ('` + workProfileID + `', 'work', '#4cb782', 'briefcase', 'active', '2026-12-01T00:00:00Z')`,
		`INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at)
		 VALUES ('ws-alpha', '/tmp/alpha', '[]', 'alpha', 'coder', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO task_retirement_log
		 (subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status)
		 VALUES
		 ('task', 'task-def', '` + store.DefaultProfileID + `', 'ws-alpha',
		  'retired_by_upgrade', 'token compozy_claim_TOPSECRET123456', '2026-12-01T00:00:00Z', 'ready'),
		 ('task_run', 'run-work', '` + workProfileID + `', '',
		  'retired_by_upgrade', 'work profile user task', '2026-12-01T00:00:01Z', 'queued')`,
	}
	for _, stmt := range statements {
		if _, err := rawDB.ExecContext(t.Context(), stmt); err != nil {
			t.Fatalf("seed statement failed: %v", err)
		}
	}
	if err := gdb.Close(t.Context()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	deps := commandDeps{
		resolveHome: func() (compozyconfig.HomePaths, error) { return homePaths, nil },
		getenv:      func(string) string { return "" },
		getwd:       func() (string, error) { return t.TempDir(), nil },
		inspectDaemonLock: func(string) (compozydaemon.LockOwner, error) {
			return compozydaemon.LockOwner{}, nil
		},
		newClient: func(ClientTarget) (DaemonClient, error) {
			return nil, errors.New("offline archive export must not dial daemon")
		},
	}
	return homePaths, deps
}

func TestTasksArchiveExportLanguage(t *testing.T) {
	t.Run("Should localize receipt counts but preserve the destination and TOON values", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct {
			count   int64
			human   string
			machine string
		}{
			{1, "1 registro exportado para active.jsonl", "1"},
			{1234, "1.234 registros exportados para active.jsonl", "1234"},
		} {
			bundle := tasksArchiveExportBundle(tasksArchiveExportReceipt{Path: "active.jsonl", TotalRecords: tc.count})
			if got, err := bundle.human(); err != nil || got != tc.human {
				t.Fatalf("human receipt = %q, %v", got, err)
			}
			if got, err := bundle.toon(); err != nil || !strings.Contains(got, tc.machine) {
				t.Fatalf("TOON receipt = %q, %v", got, err)
			}
		}
	})
	t.Run("Should keep the overwrite flag and path in the refusal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		path := filepath.Join(t.TempDir(), "active.jsonl")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "tasks-archive", "export", "--out", path)
		assertErrorContains(t, err, path+" exists; pass --force to overwrite")
		if got, ok := renderHumanExecutionError(err); !ok || !strings.Contains(got, path+" já existe. Use --force") {
			t.Fatalf("human refusal = %q", got)
		}
	})
}

// IT-019/IT-020/IT-021: offline JSONL export, filtering, 0600 mode, redaction, and --force guard.
func TestTasksArchiveExportCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should export redacted JSONL offline with 0600 permissions", func(t *testing.T) {
		t.Parallel()
		_, deps := seedTaskArchiveTestDB(t)
		outPath := filepath.Join(t.TempDir(), "archive.jsonl")

		stdout, _, err := executeRootCommand(
			t, deps, "tasks-archive", "export", "--all-profiles", "--out", outPath, "-o", "json",
		)
		if err != nil {
			t.Fatalf("tasks-archive export error = %v", err)
		}
		var receipt tasksArchiveExportReceipt
		if err := json.Unmarshal([]byte(stdout), &receipt); err != nil {
			t.Fatalf("decode receipt: %v", err)
		}
		if receipt.Path != outPath || receipt.TotalRecords != 2 {
			t.Fatalf("receipt = %#v, want 2 records at %s", receipt, outPath)
		}
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("file mode = %v, want 0600", info.Mode())
		}
		data, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, "compozy_claim_TOPSECRET123456") {
			t.Fatalf("archive export leaked raw claim token:\n%s", text)
		}
		if !strings.Contains(text, "compozy_claim_[REDACTED]") {
			t.Fatalf("archive export missing redacted token marker:\n%s", text)
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if len(lines) != 2 {
			t.Fatalf("JSONL line count = %d, want 2", len(lines))
		}
		var first globaldb.TaskArchiveRecord
		if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
			t.Fatalf("decode first JSONL line: %v", err)
		}
		if first.Record != globaldb.TaskArchiveRecordRetirement ||
			first.SchemaVersion != globaldb.TaskArchiveSchemaVersion {
			t.Fatalf("first record = %#v", first)
		}
	})

	t.Run("Should stream JSONL to stdout and filter by profile and workspace", func(t *testing.T) {
		t.Parallel()
		_, deps := seedTaskArchiveTestDB(t)

		stdout, _, err := executeRootCommand(
			t, deps, "tasks-archive", "export", "--profile", "work", "--workspace", "@user", "--out", "-",
		)
		if err != nil {
			t.Fatalf("tasks-archive export stdout error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], `"run-work"`) {
			t.Fatalf("stdout lines = %#v, want only run-work", lines)
		}

		wsOut, _, err := executeRootCommand(
			t, deps, "tasks-archive", "export", "--workspace", "alpha", "--out", "-",
		)
		if err != nil {
			t.Fatalf("tasks-archive export workspace filter error = %v", err)
		}
		wsLines := strings.Split(strings.TrimSpace(wsOut), "\n")
		if len(wsLines) != 1 || !strings.Contains(wsLines[0], `"task-def"`) {
			t.Fatalf("workspace stdout lines = %#v, want only task-def", wsLines)
		}
	})

	t.Run("Should refuse to overwrite an existing file without --force and overwrite with --force", func(t *testing.T) {
		t.Parallel()
		_, deps := seedTaskArchiveTestDB(t)
		outPath := filepath.Join(t.TempDir(), "existing.jsonl")
		if err := os.WriteFile(outPath, []byte("keep-original\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps, "tasks-archive", "export", "--out", outPath,
		)
		if exitCode != 1 || !strings.Contains(stderr, "pass --force to overwrite") {
			t.Fatalf("exit=%d stderr=%q, want overwrite refusal", exitCode, stderr)
		}
		stillOriginal, err := os.ReadFile(outPath)
		if err != nil || string(stillOriginal) != "keep-original\n" {
			t.Fatalf("existing file changed: %q, %v", stillOriginal, err)
		}

		stdout, _, err := executeRootCommand(
			t, deps, "tasks-archive", "export", "--out", outPath, "--force",
		)
		if err != nil {
			t.Fatalf("export --force error = %v", err)
		}
		if !strings.Contains(stdout, "Exported 1 records to "+outPath) {
			t.Fatalf("export --force stdout = %q", stdout)
		}
		overwritten, err := os.ReadFile(outPath)
		if err != nil || !strings.Contains(string(overwritten), `"task-def"`) {
			t.Fatalf("overwritten file = %q, %v", overwritten, err)
		}
	})

	t.Run("Should reject conflicting --profile and --all-profiles flags", func(t *testing.T) {
		t.Parallel()
		_, deps := seedTaskArchiveTestDB(t)
		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps, "tasks-archive", "export", "--profile", "work", "--all-profiles", "--out", "-",
		)
		if exitCode != 1 || !strings.Contains(stderr, "cannot be used together") {
			t.Fatalf("exit=%d stderr=%q", exitCode, stderr)
		}
	})
}

// IT-033: pre-upgrade databases are refused without mutating the database file.
func TestTasksArchiveExportRefusesPreUpgradeDatabase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		lockHeld bool
		wantCode string
	}{
		{name: "Should return database_upgrade_pending when daemon is stopped", wantCode: store.SQLiteUpgradePending},
		{
			name:     "Should return database_upgrade_in_progress when daemon lock is held",
			lockHeld: true,
			wantCode: store.SQLiteUpgradeInProgress,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := filepath.Join(t.TempDir(), "home")
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			homePaths, err := compozyconfig.ResolveHomePathsFrom(home)
			if err != nil {
				t.Fatal(err)
			}
			db, err := store.OpenSQLiteDatabase(t.Context(), homePaths.DatabaseFile, nil)
			if err != nil {
				t.Fatalf("OpenSQLiteDatabase() error = %v", err)
			}
			_, execErr := db.ExecContext(t.Context(), `
				CREATE TABLE goose_db_version_global (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					version_id INTEGER NOT NULL,
					is_applied INTEGER NOT NULL,
					tstamp TIMESTAMP DEFAULT (datetime('now'))
				);
				INSERT INTO goose_db_version_global (version_id, is_applied) VALUES (0, 1), (236, 1);
			`)
			if closeErr := errors.Join(execErr, db.Close()); closeErr != nil {
				t.Fatalf("seed pre-upgrade db: %v", closeErr)
			}
			beforeInfo, err := os.Stat(homePaths.DatabaseFile)
			if err != nil {
				t.Fatal(err)
			}

			deps := commandDeps{
				resolveHome: func() (compozyconfig.HomePaths, error) { return homePaths, nil },
				getenv:      func(string) string { return "" },
				inspectDaemonLock: func(string) (compozydaemon.LockOwner, error) {
					return compozydaemon.LockOwner{Held: tc.lockHeld, PID: 42}, nil
				},
			}
			_, _, stderr := executeRootCommandWithExit(
				t, deps, "tasks-archive", "export", "--out", "-", "-o", "json",
			)
			if !strings.Contains(stderr, tc.wantCode) {
				t.Fatalf("stderr = %q, want %s", stderr, tc.wantCode)
			}
			afterInfo, err := os.Stat(homePaths.DatabaseFile)
			if err != nil {
				t.Fatal(err)
			}
			if beforeInfo.Size() != afterInfo.Size() {
				t.Fatalf("database size changed from %d to %d", beforeInfo.Size(), afterInfo.Size())
			}
		})
	}
}
