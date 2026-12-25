//go:build integration

package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestInstanceReportsRecoveryAckMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve report recovery acknowledgement across migration and reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00171_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		_, seedErr := prefix.ExecContext(ctx, `INSERT INTO agent_instances
   (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
   VALUES ('recovery-instance',?,'coder','active','human','operator','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`, store.DefaultProfileID)
		if seedErr == nil {
			_, seedErr = prefix.ExecContext(ctx, `INSERT INTO agent_instance_reports
    (id,instance_id,source_key,kind,payload,state,created_at)
    VALUES ('recovery-report','recovery-instance','occ:recovery','failure','{"reason":"uncertain"}','indeterminate','2026-11-01T00:00:00Z')`)
		}
		if err := errors.Join(seedErr, prefix.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		var payload string
		var noted int
		readErr := upgraded.DB().
			QueryRowContext(ctx, "SELECT payload,recovery_noted FROM agent_instance_reports WHERE id='recovery-report'").
			Scan(&payload, &noted)
		if readErr != nil || payload != `{"reason":"uncertain"}` || noted != 0 {
			t.Errorf("migrated payload=%q noted=%d error=%v", payload, noted, readErr)
		}
		ackErr := upgraded.MarkIndeterminateReportNoted(ctx, "recovery-report")
		if err := errors.Join(ackErr, upgraded.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := reopened.DB().
			QueryRowContext(ctx, "SELECT recovery_noted FROM agent_instance_reports WHERE id='recovery-report'").
			Scan(&noted); err != nil ||
			noted != 1 {
			t.Fatalf("reopened acknowledgement=%d error=%v", noted, err)
		}
	})
}
