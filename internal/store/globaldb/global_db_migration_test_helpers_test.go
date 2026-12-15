package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

const globalMigrationTestTimeout = 5 * time.Minute

var globalMigrationTestPrefixMu sync.Mutex
var globalMigrationTestUpgradeSlots = make(chan struct{}, 2)

func globalMigrationTestContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), globalMigrationTestTimeout)
	t.Cleanup(cancel)
	return ctx
}

func openGlobalMigrationPrefixDatabase(
	t *testing.T,
	path string,
	stream store.MigrationStream,
) (*sql.DB, error) {
	t.Helper()
	globalMigrationTestPrefixMu.Lock()
	defer globalMigrationTestPrefixMu.Unlock()
	copiedTemplate := false
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := copyGlobalMigrationTemplate(path, stream); err != nil {
			return nil, err
		}
		copiedTemplate = true
	}

	return store.OpenSQLiteDatabase(
		globalMigrationTestContext(t),
		path,
		func(ctx context.Context, db *sql.DB) error {
			if copiedTemplate {
				return store.RequireCurrent(ctx, db, stream)
			}
			return store.Apply(ctx, db, stream)
		},
	)
}

func applyGlobalMigrationPrefix(
	t *testing.T,
	db *sql.DB,
	stream store.MigrationStream,
) error {
	t.Helper()
	globalMigrationTestPrefixMu.Lock()
	defer globalMigrationTestPrefixMu.Unlock()

	return store.Apply(globalMigrationTestContext(t), db, stream)
}

func defaultTestDaemonUpgradeAuthority(path string) OpenOption {
	homeDir := filepath.Dir(path)
	paths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
	if err != nil {
		paths = compozyconfig.HomePaths{
			HomeDir:           homeDir,
			DatabaseFile:      path,
			UpgradeDir:        filepath.Join(homeDir, "upgrade"),
			BackupsDir:        filepath.Join(homeDir, "backups"),
			UpgradeStatusFile: filepath.Join(homeDir, "upgrade", "status.json"),
			SessionsDir:       filepath.Join(homeDir, "sessions"),
		}
	}
	return WithDaemonUpgradeAuthority(paths)
}

func needsGlobalMigrationUpgradeSlot(t *testing.T, path string) bool {
	t.Helper()
	// Probe strictly read-only via store.PlanMigrationsAtPath (never the mutable
	// test hook var) so empty fresh DBs, at-head reopens, and preflight refusal
	// cases do not occupy or block behind heavy migration upgrade slots.
	plan, err := store.PlanMigrationsAtPath(t.Context(), path, MigrationStream())
	if err != nil {
		return false
	}
	return plan.DatabaseExists && plan.Version > 0 && plan.Version < plan.HeadVersion
}

func acquireGlobalMigrationUpgradeSlot(
	ctx context.Context,
	slots chan struct{},
	needsSlot bool,
) (func(), error) {
	if !needsSlot {
		return func() {}, nil
	}
	select {
	case slots <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() {
				<-slots
			})
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func openGlobalMigrationUpgrade(t *testing.T, path string) (*GlobalDB, error) {
	return openGlobalMigrationUpgradeWithOptions(t, path)
}

func openGlobalMigrationUpgradeWithOptions(
	t *testing.T,
	path string,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	return openGlobalMigrationUpgradeWithSlot(
		t,
		path,
		needsGlobalMigrationUpgradeSlot(t, path),
		options...,
	)
}

func openGlobalMigrationUpgradeWithSlot(
	t *testing.T,
	path string,
	needsSlot bool,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	release, err := acquireGlobalMigrationUpgradeSlot(
		t.Context(),
		globalMigrationTestUpgradeSlots,
		needsSlot,
	)
	if err != nil {
		return nil, err
	}
	defer release()

	merged := make([]OpenOption, 0, len(options)+1)
	merged = append(merged, defaultTestDaemonUpgradeAuthority(path))
	merged = append(merged, options...)
	return OpenGlobalDB(globalMigrationTestContext(t), path, merged...)
}

func reopenGlobalMigrationDB(
	t *testing.T,
	path string,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	merged := make([]OpenOption, 0, len(options)+1)
	merged = append(merged, defaultTestDaemonUpgradeAuthority(path))
	merged = append(merged, options...)
	return OpenGlobalDB(globalMigrationTestContext(t), path, merged...)
}

func TestGlobalMigrationUpgradeSlotHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should bypass upgrade slots for absent, at-head, and invalid databases", func(t *testing.T) {
		t.Parallel()

		absentPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if needsGlobalMigrationUpgradeSlot(t, absentPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(absent) = true, want false")
		}

		currentPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, currentPath)
		if needsGlobalMigrationUpgradeSlot(t, currentPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(at-head) = true, want false")
		}

		invalidPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if err := os.WriteFile(invalidPath, []byte("not-a-sqlite-database"), 0o600); err != nil {
			t.Fatalf("write invalid database: %v", err)
		}
		if needsGlobalMigrationUpgradeSlot(t, invalidPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(invalid) = true, want false")
		}

		historicalPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		if err := copyGlobalMigrationTemplate(
			historicalPath,
			globalMigrationPrefixBefore(t, "00248_schema.sql"),
		); err != nil {
			t.Fatalf("copy historical prefix template: %v", err)
		}
		if !needsGlobalMigrationUpgradeSlot(t, historicalPath) {
			t.Fatal("needsGlobalMigrationUpgradeSlot(historical) = false, want true")
		}

		fullSlots := make(chan struct{}, 2)
		fullSlots <- struct{}{}
		fullSlots <- struct{}{}
		release, err := acquireGlobalMigrationUpgradeSlot(t.Context(), fullSlots, false)
		if err != nil {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(needsSlot=false) error = %v", err)
		}
		release()
		if got := len(fullSlots); got != 2 {
			t.Fatalf("occupied slots after bypass release = %d, want 2", got)
		}
	})

	t.Run("Should acquire, release, and respect cancellation when an upgrade slot is required", func(t *testing.T) {
		t.Parallel()

		slots := make(chan struct{}, 1)
		release, err := acquireGlobalMigrationUpgradeSlot(t.Context(), slots, true)
		if err != nil {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(available) error = %v", err)
		}
		if got := len(slots); got != 1 {
			t.Fatalf("occupied slots after acquire = %d, want 1", got)
		}

		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := acquireGlobalMigrationUpgradeSlot(canceledCtx, slots, true); !errors.Is(err, context.Canceled) {
			t.Fatalf("acquireGlobalMigrationUpgradeSlot(canceled) error = %v, want context.Canceled", err)
		}

		release()
		release()
		if got := len(slots); got != 0 {
			t.Fatalf("occupied slots after idempotent release = %d, want 0", got)
		}
	})
}

func assertGlobalMigrationIntegrity(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
		t.Fatal(err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check = %q, want ok", integrity)
	}
	assertNoForeignKeyViolations(ctx, t, db)
}

func bindGlobalMigrationFixtureTelemetry(ctx context.Context, db *sql.DB, path string) error {
	telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
	if err != nil {
		return err
	}
	return errors.Join(bindTelemetryDestination(ctx, db, telemetry.DB()), telemetry.Close(ctx))
}
