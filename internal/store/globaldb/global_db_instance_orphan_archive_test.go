package globaldb

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

// TestArchiveInstanceWithOrphanedMainSession covers an always-on instance whose main
// session lost its directory.
//
// Invariant: an orphaned row is terminal, so the instance archives with it. The
// doctor tells the operator to rotate or archive the instance; an archive that
// refuses the row leaves the operator with no way out.
// Owner: store instance lifecycle; canonical suite: global_db_instance_lifecycle_test.go.
func TestArchiveInstanceWithOrphanedMainSession(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db := openGlobalDBForTest(t, filepath.Join(t.TempDir(), "compozy.db"))
	now := store.FormatTimestamp(time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))

	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "writer", CreatedByKind: "human",
		PermissionCeiling: "{}",
	}, 10)
	if err != nil {
		t.Fatalf("AdmitCreate() error = %v", err)
	}
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO sessions
	(id, profile_id, scope, agent_name, workspace_id, instance_id, session_type, state, created_at, updated_at)
	VALUES ('orphan-main', ?, 'global', 'writer', '', ?, 'user', 'orphaned', ?, ?)`,
		store.DefaultProfileID, instance.ID, now, now); err != nil {
		t.Fatalf("insert orphaned main session: %v", err)
	}
	if _, err := db.DB().ExecContext(ctx,
		`UPDATE agent_instances SET main_session_id = 'orphan-main' WHERE id = ?`, instance.ID); err != nil {
		t.Fatalf("attach orphaned main session: %v", err)
	}

	if _, err := db.Instances().Archive(ctx, instance.ID); err != nil {
		t.Fatalf("Archive() error = %v, want the orphaned main session archived with the instance", err)
	}
	var archivedAt *string
	if err := db.DB().QueryRowContext(ctx,
		`SELECT archived_at FROM sessions WHERE id = 'orphan-main'`).Scan(&archivedAt); err != nil {
		t.Fatalf("read archived_at: %v", err)
	}
	if archivedAt == nil {
		t.Fatal("the orphaned main session was not archived with the instance")
	}
}
