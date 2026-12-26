//go:build integration

package remotetest

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
)

// Invariant: cached legacy global DB templates clone isolated databases with independent
// telemetry identities that upgrade cleanly through the remaining global migrations.
// Owning layer: remotetest legacy upgrade fixture.
func TestOpenLegacyGlobalDB(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a damaged seed with an intact SQLite header", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		filename := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		db, err := sql.Open("sqlite", filename)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, "CREATE TABLE seed(id INTEGER PRIMARY KEY)")
		if closeErr := db.Close(); closeErr != nil || err != nil {
			t.Fatalf("create seed: %v, close: %v", err, closeErr)
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, readLegacyGlobalTemplate(ctx, filename)) {
			t.Fatal("readLegacyGlobalTemplate rejected a complete seed")
		}
		// Corrupt the root page of the table without changing the file length
		// or the database header on the first page.
		data[len(data)/2] = 0
		if err := os.WriteFile(filename, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if readLegacyGlobalTemplate(ctx, filename) != nil {
			t.Fatal("readLegacyGlobalTemplate accepted a corrupt table")
		}
	})

	t.Run("Should clone isolated legacy databases with unique telemetry identities", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		firstPath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		secondPath := filepath.Join(t.TempDir(), store.GlobalDatabaseName)

		first, err := OpenLegacyGlobalDB(ctx, firstPath)
		if err != nil {
			t.Fatalf("OpenLegacyGlobalDB(first) error = %v", err)
		}
		firstIdentity := readLegacyTelemetryIdentity(t, ctx, firstPath, first)
		if _, err := first.ExecContext(ctx, `INSERT INTO app_metadata(key, value, updated_at)
			VALUES ('test.isolation', 'only-first', '2026-12-15T00:00:00Z')`); err != nil {
			t.Fatalf("insert isolation marker: %v", err)
		}
		if err := first.Close(); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second, err := OpenLegacyGlobalDB(ctx, secondPath)
		if err != nil {
			t.Fatalf("OpenLegacyGlobalDB(second) error = %v", err)
		}
		secondIdentity := readLegacyTelemetryIdentity(t, ctx, secondPath, second)
		var leaked int
		if err := second.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM app_metadata WHERE key = 'test.isolation'`,
		).Scan(&leaked); err != nil {
			t.Fatalf("query isolation marker: %v", err)
		}
		if leaked != 0 {
			t.Fatalf("leaked rows in second legacy DB = %d, want 0", leaked)
		}
		if err := second.Close(); err != nil {
			t.Fatalf("Close(second) error = %v", err)
		}

		if firstIdentity == "" || secondIdentity == "" || firstIdentity == secondIdentity {
			t.Fatalf("telemetry identities = (%q, %q), want distinct non-empty values", firstIdentity, secondIdentity)
		}

		upgradePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Dir(secondPath))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		upgraded, err := globaldb.OpenGlobalDB(
			ctx,
			secondPath,
			globaldb.WithDaemonUpgradeAuthority(upgradePaths),
		)
		if err != nil {
			t.Fatalf("OpenGlobalDB(upgrade) error = %v", err)
		}
		if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}
	})
}

func readLegacyTelemetryIdentity(t *testing.T, ctx context.Context, dbPath string, db *sql.DB) string {
	t.Helper()
	var globalIdentity string
	if err := db.QueryRowContext(
		ctx,
		`SELECT value FROM app_metadata WHERE key = 'store.telemetry_identity'`,
	).Scan(&globalIdentity); err != nil {
		t.Fatalf("read global telemetry identity: %v", err)
	}
	target, err := telemetrydb.Open(ctx, telemetrydb.Path(dbPath))
	if err != nil {
		t.Fatalf("open telemetry db: %v", err)
	}
	defer func() {
		if err := target.Close(context.WithoutCancel(ctx)); err != nil {
			t.Errorf("close telemetry db: %v", err)
		}
	}()
	var telemetryIdentity string
	if err := target.DB().QueryRowContext(
		ctx,
		`SELECT identity FROM telemetry_identity WHERE singleton = 1`,
	).Scan(&telemetryIdentity); err != nil {
		t.Fatalf("read telemetry_identity row: %v", err)
	}
	if globalIdentity != telemetryIdentity {
		t.Fatalf("telemetry identity mismatch: global=%q telemetry=%q", globalIdentity, telemetryIdentity)
	}
	return globalIdentity
}
