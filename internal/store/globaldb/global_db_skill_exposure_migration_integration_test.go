//go:build integration

package globaldb

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestGlobalDBSkillExposureIndexMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve exposure records while dropping the redundant name index", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00091_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open v90 migration prefix error = %v", err)
		}
		if _, err := prefixDB.ExecContext(t.Context(), `
			INSERT INTO skill_exposures (
				skill_name, canonical_dir, target_slug, link_path, link_target,
				owner_scope, workspace_id, created_at, updated_at
			) VALUES ('review', '/skills/review', 'agents', '/agents/review',
				'../../skills/review', 'user', NULL, '2026-08-25T12:00:00Z', '2026-08-25T12:00:00Z')
		`); err != nil {
			t.Fatalf("insert v90 exposure error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close v90 prefix error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("open upgraded database error = %v", err)
		}
		t.Cleanup(func() {
			if err := upgraded.Close(context.Background()); err != nil {
				t.Errorf("Close(upgraded) error = %v", err)
			}
		})
		record, err := upgraded.GetSkillExposureByOwnerTarget(
			t.Context(), "review", store.SkillExposureOwnerUser, "", "agents",
		)
		if err != nil || record.CanonicalDir != "/skills/review" {
			t.Fatalf("upgraded exposure = %#v, error = %v", record, err)
		}
		rows, err := upgraded.DB().QueryContext(t.Context(), `PRAGMA index_list('skill_exposures')`)
		if err != nil {
			t.Fatalf("query skill exposure indexes error = %v", err)
		}
		defer func() {
			if err := rows.Close(); err != nil {
				t.Errorf("Close(index rows) error = %v", err)
			}
		}()
		for rows.Next() {
			var sequence int
			var name string
			var unique int
			var origin string
			var partial int
			if err := rows.Scan(&sequence, &name, &unique, &origin, &partial); err != nil {
				t.Fatalf("scan skill exposure index error = %v", err)
			}
			if name == "idx_skill_exposures_skill_name" {
				t.Fatalf("redundant index remains after migration: %q", name)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate skill exposure indexes error = %v", err)
		}
	})
}
