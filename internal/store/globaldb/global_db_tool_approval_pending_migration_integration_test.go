//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestGlobalDBToolApprovalPendingMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should upgrade 00077 to 00078 and preserve pending state across reopen [IT-020]", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00078_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open 00077 prefix error = %v", err)
		}
		workspaceID := registerPrefixWorkspace(t, prefixDB, "approval-00078", t.TempDir())
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(00078 upgrade) error = %v", err)
		}
		ctx := toolspkg.WithApprovalProfile(testutil.Context(t), store.DefaultProfileID)
		assertTableHasColumns(t, upgraded.db, "tool_approval_pending", []string{
			"approval_id", "workspace_id", "invocation_id", "approval_status",
			"execution_status", "resume_fence", "expires_at",
		})
		now := approvalGrantTestTime()
		created, err := upgraded.CreateApproval(
			ctx,
			"apr_upgrade",
			pendingApprovalTestRequest(workspaceID, "invocation-upgrade", now.Add(time.Minute)),
			now,
		)
		if err != nil {
			t.Fatalf("CreateApproval(upgraded) error = %v", err)
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		reopened, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		status, err := reopened.GetApproval(
			toolspkg.WithApprovalProfile(testutil.Context(t), store.DefaultProfileID),
			created.ApprovalID,
		)
		if err != nil || status.InvocationID != "invocation-upgrade" ||
			status.ApprovalStatus != toolspkg.ApprovalPending {
			t.Fatalf("GetApproval(reopened) = %#v, error = %v", status, err)
		}
		migrationStatus, err := store.Status(testutil.Context(t), reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened) error = %v", err)
		}
		assertCompleteMigrationStream(t, migrationStatus, MigrationStream())
	})
}
