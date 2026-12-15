//go:build integration

package main

import (
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

var runtimeDatabaseSuffixes = []string{
	"",
	"-wal",
	"-shm",
	".telemetry.db",
	".telemetry.db-wal",
	".telemetry.db-shm",
}

func TestRuntimeDatabaseSeeder(t *testing.T) {
	t.Parallel()

	t.Run("Should reject missing output flag", func(t *testing.T) {
		t.Parallel()

		err := run(testutil.Context(t), nil)
		if err == nil || !strings.Contains(err.Error(), "--output") {
			t.Fatalf("run(nil) error = %v, want error naming --output", err)
		}
	})

	t.Run("Should seed independent writable global and telemetry databases", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		templatePath := filepath.Join(t.TempDir(), "compozy.db")
		if err := run(ctx, []string{"--output", templatePath}); err != nil {
			t.Fatalf("run(--output) error = %v", err)
		}
		for _, required := range []string{templatePath, templatePath + ".telemetry.db"} {
			if _, err := os.Stat(required); err != nil {
				t.Fatalf("expected seeded file %q: %v", required, err)
			}
		}
		// Inspect the seeded databases read-only before any globaldb.OpenGlobalDB call
		// so missing migrations or default rows fail even though OpenGlobalDB migrates on open.
		assertSeededDatabasesReadOnly(t, templatePath)

		firstPath := filepath.Join(t.TempDir(), "compozy.db")
		secondPath := filepath.Join(t.TempDir(), "compozy.db")
		laterPath := filepath.Join(t.TempDir(), "compozy.db")

		if err := copyDatabaseFamilyExclusive(templatePath, firstPath); err != nil {
			t.Fatalf("copy first database: %v", err)
		}
		if err := copyDatabaseFamilyExclusive(templatePath, secondPath); err != nil {
			t.Fatalf("copy second database: %v", err)
		}

		firstDB := openSeededGlobalDB(t, firstPath)
		initial, err := firstDB.GetSchedulerPause(ctx)
		if err != nil {
			t.Fatalf("first GetSchedulerPause() error = %v", err)
		}
		if initial.Paused {
			t.Fatalf("initial first.Paused = true, want false")
		}
		if _, err := firstDB.SetSchedulerPaused(ctx, "test", "isolation"); err != nil {
			t.Fatalf("first SetSchedulerPaused() error = %v", err)
		}
		paused, err := firstDB.GetSchedulerPause(ctx)
		if err != nil {
			t.Fatalf("paused first GetSchedulerPause() error = %v", err)
		}
		if !paused.Paused {
			t.Fatalf("paused first.Paused = false, want true")
		}

		if err := copyDatabaseFamilyExclusive(templatePath, laterPath); err != nil {
			t.Fatalf("copy later database: %v", err)
		}
		for _, candidate := range []string{secondPath, laterPath} {
			db := openSeededGlobalDB(t, candidate)
			state, err := db.GetSchedulerPause(ctx)
			if err != nil {
				t.Fatalf("GetSchedulerPause(%q) error = %v", candidate, err)
			}
			if state.Paused {
				t.Fatalf("GetSchedulerPause(%q).Paused = true, want false", candidate)
			}
		}

		if err := copyDatabaseFamilyExclusive(templatePath, firstPath); !errors.Is(err, os.ErrExist) {
			t.Fatalf("overwrite first database error = %v, want os.ErrExist", err)
		}
		stillPaused, err := firstDB.GetSchedulerPause(ctx)
		if err != nil {
			t.Fatalf("recheck first GetSchedulerPause() error = %v", err)
		}
		if !stillPaused.Paused {
			t.Fatalf("recheck first.Paused = false, want true")
		}
	})
}

func assertSeededDatabasesReadOnly(t *testing.T, basePath string) {
	t.Helper()

	ctx := testutil.Context(t)
	assertReadOnlySQLite(t, basePath, func(db *sql.DB) {
		var paused int
		if err := db.QueryRowContext(ctx, "SELECT paused FROM scheduler_pause WHERE id = 1").Scan(&paused); err != nil {
			t.Fatalf("read-only query scheduler_pause on %q: %v", basePath, err)
		}
		if paused != 0 {
			t.Fatalf("read-only scheduler_pause.paused on %q = %d, want 0", basePath, paused)
		}
	})

	telemetryPath := basePath + ".telemetry.db"
	assertReadOnlySQLite(t, telemetryPath, func(db *sql.DB) {
		var appliedVersion int64
		if err := db.QueryRowContext(
			ctx,
			"SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version_telemetry WHERE is_applied = 1",
		).Scan(&appliedVersion); err != nil {
			t.Fatalf("read-only query goose_db_version_telemetry on %q: %v", telemetryPath, err)
		}
		if appliedVersion <= 0 {
			t.Fatalf("read-only goose_db_version_telemetry version on %q = %d, want > 0", telemetryPath, appliedVersion)
		}
	})
}

func assertReadOnlySQLite(t *testing.T, path string, check func(*sql.DB)) {
	t.Helper()

	uri := url.URL{Scheme: "file", Path: store.SqliteFilePath(path), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatalf("sql.Open(read-only %q) error = %v", path, err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("Close(read-only %q) error = %v", path, err)
		}
	}()
	check(db)
}

func openSeededGlobalDB(t *testing.T, path string) *globaldb.GlobalDB {
	t.Helper()

	db, err := globaldb.OpenGlobalDB(testutil.Context(t), path)
	if err != nil {
		t.Fatalf("OpenGlobalDB(%q) error = %v", path, err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close(%q) error = %v", path, err)
		}
	})
	return db
}

func copyDatabaseFamilyExclusive(sourceBase, targetBase string) error {
	for _, suffix := range runtimeDatabaseSuffixes {
		err := copyFileExclusive(sourceBase+suffix, targetBase+suffix)
		if err != nil {
			if (strings.HasSuffix(suffix, "-wal") || strings.HasSuffix(suffix, "-shm")) &&
				errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
	}
	return nil
}

func copyFileExclusive(sourcePath, targetPath string) (err error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := source.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	target, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := target.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	if _, err = io.Copy(target, source); err != nil {
		return err
	}
	return nil
}
