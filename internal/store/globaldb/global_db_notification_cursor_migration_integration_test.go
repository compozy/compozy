//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBNotificationCursorScopedMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should discard ambiguous legacy cursor progress during scoped migration", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		legacyDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00039_schema.sql"),
		)
		if err != nil {
			t.Fatalf("openGlobalMigrationPrefixDatabase() error = %v", err)
		}
		seedCtx := testutil.Context(t)
		if _, err := legacyDB.ExecContext(
			seedCtx,
			`INSERT INTO notification_cursors (
				consumer_id, stream_name, subject_id, last_sequence, last_delivery_id,
				last_delivered_at, last_error, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			"preset:terminal:#ops:incident",
			"task.run_completed",
			"global:evt:terminal",
			7,
			"notif:sub-1:7",
			store.FormatTimestamp(notificationCursorTestTime()),
			"",
			store.FormatTimestamp(notificationCursorTestTime()),
		); err != nil {
			t.Fatalf("seed legacy notification cursor error = %v", err)
		}
		if err := legacyDB.Close(); err != nil {
			t.Fatalf("legacyDB.Close() error = %v", err)
		}

		globalDB, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("openGlobalMigrationUpgrade() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := globalDB.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("GlobalDB.Close() error = %v", closeErr)
			}
		})
		queryCtx := testutil.Context(t)
		var count int
		if err := globalDB.db.QueryRowContext(queryCtx, `SELECT COUNT(*) FROM notification_cursors`).
			Scan(&count); err != nil {
			t.Fatalf("count scoped notification cursors error = %v", err)
		}
		if count != 0 {
			t.Fatalf("migrated notification cursor count = %d, want hard-dropped legacy progress", count)
		}
	})
}
