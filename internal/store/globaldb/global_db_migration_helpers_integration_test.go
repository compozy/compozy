//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func applyGlobalMigrationUpgrade(
	ctx context.Context,
	t *testing.T,
	db *sql.DB,
	stream store.MigrationStream,
	timeout time.Duration,
) error {
	t.Helper()
	return applyGlobalMigrationUpgradeWithSlots(
		ctx,
		t,
		db,
		stream,
		timeout,
		globalMigrationTestUpgradeSlots,
	)
}

// applyGlobalMigrationPrefix advances a seeded fixture across a short prefix
// stream. Full-stream upgrades to head must use applyGlobalMigrationUpgrade so
// they participate in globalMigrationTestUpgradeSlots.
func applyGlobalMigrationPrefix(
	t *testing.T,
	db *sql.DB,
	stream store.MigrationStream,
) error {
	t.Helper()

	return store.Apply(globalMigrationTestContext(t), db, stream)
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
