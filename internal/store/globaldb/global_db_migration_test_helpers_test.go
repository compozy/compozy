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
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err := copyGlobalMigrationTemplate(path, stream); err != nil {
			return nil, err
		}
	}

	return store.OpenSQLiteDatabase(
		globalMigrationTestContext(t),
		path,
		func(ctx context.Context, db *sql.DB) error {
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

func openGlobalMigrationUpgrade(t *testing.T, path string) (*GlobalDB, error) {
	return openGlobalMigrationUpgradeWithOptions(t, path)
}

func openGlobalMigrationUpgradeWithOptions(
	t *testing.T,
	path string,
	options ...OpenOption,
) (*GlobalDB, error) {
	t.Helper()
	globalMigrationTestUpgradeSlots <- struct{}{}
	defer func() { <-globalMigrationTestUpgradeSlots }()

	merged := make([]OpenOption, 0, len(options)+1)
	merged = append(merged, defaultTestDaemonUpgradeAuthority(path))
	merged = append(merged, options...)
	return OpenGlobalDB(globalMigrationTestContext(t), path, merged...)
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
