//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBDeadEntityMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve dead marks without inventing a reason code on upgrade", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00256_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		key := store.DeadEntityKey{
			ProfileID: store.DefaultProfileID, WorkspaceID: registerPrefixWorkspace(t, prior, "dead-code", t.TempDir()),
			Kind: store.DeadEntityKindMCPSidecar, EntityID: "docs",
		}
		at := deadEntityTestTime()
		insertPrefixRow(t, prior, "dead_entities", map[string]any{
			"profile_id": key.ProfileID, "workspace_id": key.WorkspaceID, "kind": string(key.Kind),
			"entity_id": key.EntityID, "reason": "login required", "marked_at": store.FormatTimestamp(at),
		})
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		ctx := testutil.Context(t)
		old, found, err := db.FindDeadEntity(ctx, key)
		if err != nil || !found || old.ReasonCode != "" || old.Reason != "login required" || !old.MarkedAt.Equal(at) {
			t.Fatalf("upgraded mark = %+v, %t, %v", old, found, err)
		}
		old.ReasonCode = "mcp_unreachable"
		markDeadEntityForTest(t, db, old)
		marks, err := db.ListDeadEntities(ctx, store.ReadScope{AllProfiles: true}, key.WorkspaceID)
		if err != nil || len(marks) != 1 || marks[0].ReasonCode != old.ReasonCode || marks[0].Reason != old.Reason {
			t.Fatalf("refreshed marks = %+v, %v", marks, err)
		}
	})

	t.Run("Should preserve workspace ownership through the dead-entity upgrade", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, previousDeadEntityMigrationStream(t))
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(v15 prefix) error = %v", err)
		}
		workspaceID := registerPrefixWorkspace(t, prefixDB, "dead-entity-upgrade", t.TempDir())
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		globalDB, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(v16 upgrade) error = %v", err)
		}
		ctx := testutil.Context(t)
		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceID,
			Kind:        store.DeadEntityKindMCPSidecar,
			EntityID:    "upgrade-sidecar",
			Reason:      "post-upgrade mark",
			ReasonCode:  "mcp_unreachable",
			MarkedAt:    deadEntityTestTime(),
		})
		if err := globalDB.Close(ctx); err != nil {
			t.Fatalf("GlobalDB.Close(upgrade) error = %v", err)
		}

		reopened, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		ctx = testutil.Context(t)
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("reopened.Close() error = %v", err)
			}
		})
		entity, found, err := reopened.FindDeadEntity(
			ctx,
			store.DeadEntityKey{ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID,
				Kind: store.DeadEntityKindMCPSidecar, EntityID: "upgrade-sidecar"},
		)
		if err != nil {
			t.Fatalf("FindDeadEntity(reopen) error = %v", err)
		}
		if !found || entity.Reason != "post-upgrade mark" || entity.ReasonCode != "mcp_unreachable" {
			t.Fatalf("FindDeadEntity(reopen) = %#v, %t, want durable mark", entity, found)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(latest) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func previousDeadEntityMigrationStream(t *testing.T) store.MigrationStream {
	t.Helper()

	return globalMigrationPrefix(t,
		"00001_baseline.sql",
		"00002_schema.sql",
		"00003_schema.sql",
		"00004_schema.sql",
		"00005_schema.sql",
		"00006_schema.sql",
		"00007_schema.sql",
		"00008_network_participation.sql",
		"00009_automation_network_participation.sql",
		"00010_network_participation_hardening.sql",
		"00011_schema.sql",
		"00012_schema.sql",
		"00013_network_subscription_hard_cut.sql",
		"00014_network_task_status_projections.sql",
		"00015_schema.sql",
	)
}
