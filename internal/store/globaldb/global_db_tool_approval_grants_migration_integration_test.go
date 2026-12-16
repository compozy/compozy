//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestGlobalDBToolApprovalGrantMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve durable grants through the head upgrade", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, previousApprovalGrantMigrationStream(t))
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(v16 prefix) error = %v", err)
		}
		workspaceID := registerPrefixWorkspace(t, prefixDB, "approval-upgrade", t.TempDir())
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		globalDB, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(v17 upgrade) error = %v", err)
		}
		ctx := testutil.Context(t)
		created := putApprovalGrantForTest(t, globalDB, toolspkg.ApprovalGrant{
			ApprovalGrantKey: approvalGrantTestKey(workspaceID, "codex", approvalGrantDigest("upgrade")),
			Decision:         toolspkg.ApprovalGrantAllow,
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
		listed, err := reopened.ListApprovalGrants(
			ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, workspaceID,
		)
		if err != nil {
			t.Fatalf("ListApprovalGrants(reopen) error = %v", err)
		}
		if len(listed) != 1 || listed[0].ID != created.ID {
			t.Fatalf("ListApprovalGrants(reopen) = %#v, want durable grant", listed)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(latest) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func previousApprovalGrantMigrationStream(t *testing.T) store.MigrationStream {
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
		"00016_schema.sql",
	)
}
