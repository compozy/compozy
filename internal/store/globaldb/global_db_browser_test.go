package globaldb

import (
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestGlobalDBBrowserPolicies(t *testing.T) {
	t.Parallel()

	t.Run("Should scope policies to a profile, workspace and secret until secret deletion", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		g := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, g, "browser", t.TempDir())
		db := g.DB()
		q := sqlcgen.New(db)
		const ref = "vault:browser/example.org/login"
		if _, err := db.ExecContext(ctx, `INSERT INTO vault_secrets (ref, encrypted_value, created_at, updated_at)
			VALUES (?, 'sealed', '2026-12-01', '2026-12-01')`, ref); err != nil {
			t.Fatal(err)
		}
		for _, owner := range []struct{ profile, workspace string }{{"p1", ws}, {"p2", ws}, {"p1", "ws2"}} {
			err := q.UpsertVaultBrowserPolicy(ctx, sqlcgen.UpsertVaultBrowserPolicyParams{
				ProfileID: owner.profile, WorkspaceID: owner.workspace, Ref: ref,
				AllowedOriginsJson: `["https://first.example"]`, CreatedAt: 1, UpdatedAt: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		update := sqlcgen.UpsertVaultBrowserPolicyParams{
			ProfileID: "p1", WorkspaceID: "ws2", Ref: ref,
			AllowedOriginsJson: `["https://second.example"]`, CreatedAt: 2, UpdatedAt: 2,
		}
		invalid := update
		invalid.AllowedOriginsJson = "["
		if err := q.UpsertVaultBrowserPolicy(ctx, invalid); err == nil {
			t.Fatal("accepted invalid origins JSON")
		}
		if err := q.UpsertVaultBrowserPolicy(ctx, update); err != nil {
			t.Fatal(err)
		}
		if err := g.DeleteWorkspace(ctx, ws); err != nil {
			t.Fatal(err)
		}
		for _, profile := range []string{"p1", "p2"} {
			key := sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, WorkspaceID: ws, Ref: ref}
			if _, err := q.GetVaultBrowserPolicy(ctx, key); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("policy for %s after workspace deletion: %v", profile, err)
			}
		}
		key := sqlcgen.GetVaultBrowserPolicyParams{ProfileID: "p1", WorkspaceID: "ws2", Ref: ref}
		got, err := q.GetVaultBrowserPolicy(ctx, key)
		if err != nil || got.CreatedAt != 1 || got.UpdatedAt != 2 ||
			got.AllowedOriginsJson != update.AllowedOriginsJson {
			t.Fatalf("surviving policy = %+v, error = %v", got, err)
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM vault_secrets WHERE ref = ?", ref); err != nil {
			t.Fatal(err)
		}
		if _, err := q.GetVaultBrowserPolicy(ctx, key); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("policy after secret deletion: %v", err)
		}
		if err := q.UpsertVaultBrowserPolicy(ctx, update); err == nil {
			t.Fatal("created a policy for a deleted secret")
		}
	})
}

func TestGlobalDBDesktopPartitionPurges(t *testing.T) {
	t.Parallel()

	t.Run("Should reject purge generations outside the SQLite integer range", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		purges := BrowserPurges{DB: openTestGlobalDB(t).DB()}
		row := DesktopPartitionPurge{
			ID: "purge", Partition: "partition", WorkspaceID: "ws", ProfileID: "profile", Generation: math.MaxInt64,
		}
		if err := purges.Enqueue(ctx, row); err != nil {
			t.Fatal(err)
		}
		row.ID = "overflow"
		row.Generation++
		if err := purges.Enqueue(ctx, row); err == nil {
			t.Fatal("accepted an overflowing generation")
		}
		if err := purges.Stage(ctx, []DesktopPartitionPurge{row}); err == nil {
			t.Fatal("staged an overflowing generation")
		}
		pending, err := purges.Pending(ctx)
		if err != nil || len(pending) != 1 || pending[0].Generation != math.MaxInt64 {
			t.Fatalf("pending purges = %+v, error = %v", pending, err)
		}
	})

	t.Run("Should expose only committed purges and acknowledge each purge once", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		g := openTestGlobalDB(t)
		remove := registerWorkspaceForGlobalTests(t, g, "remove", t.TempDir())
		q := sqlcgen.New(g.DB())
		for _, ws := range []string{"keep", remove} {
			err := q.StageDesktopPartitionPurge(ctx, sqlcgen.StageDesktopPartitionPurgeParams{
				PurgeID: "id-" + ws, Partition: "persist:" + ws, ProfileID: "p1",
				WorkspaceID: ws, ProfileGen: 7, RequestedAt: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		ack := sqlcgen.AcknowledgeDesktopPartitionPurgeParams{
			PurgeID: "id-" + remove, AcknowledgedAt: sql.NullInt64{Int64: 3, Valid: true},
		}
		if n, err := q.AcknowledgeDesktopPartitionPurge(ctx, ack); err != nil || n != 0 {
			t.Fatalf("staged acknowledgments = %d, error = %v", n, err)
		}
		if rows, err := q.ListPendingDesktopPartitionPurges(ctx); err != nil || len(rows) != 0 {
			t.Fatalf("visible staged purges = %+v, error = %v", rows, err)
		}
		if err := g.StageWorkspaceDeletion(ctx, remove); err != nil {
			t.Fatal(err)
		}
		if n, err := q.PromoteStagedDesktopPartitionPurges(ctx, remove); err != nil || n != 1 {
			t.Fatalf("promoted = %d, error = %v", n, err)
		}
		if n, err := q.DiscardStagedDesktopPartitionPurges(ctx, remove); err != nil || n != 0 {
			t.Fatalf("discarded pending = %d, error = %v", n, err)
		}
		if ws, err := q.ListStagedDesktopPurgeWorkspaces(ctx); err != nil || !slices.Equal(ws, []string{"keep"}) {
			t.Fatalf("staged workspaces = %v, error = %v", ws, err)
		}
		if n, err := q.DiscardStagedDesktopPartitionPurges(ctx, "keep"); err != nil || n != 1 {
			t.Fatalf("discarded staged = %d, error = %v", n, err)
		}
		rows, err := q.ListPendingDesktopPartitionPurges(ctx)
		if err != nil || len(rows) != 1 || rows[0].PurgeID != ack.PurgeID || rows[0].ProfileGen != 7 {
			t.Fatalf("pending = %+v, error = %v", rows, err)
		}
		for _, want := range []int64{1, 0} {
			if n, err := q.AcknowledgeDesktopPartitionPurge(ctx, ack); err != nil || n != want {
				t.Fatalf("acknowledged = %d, want %d, error = %v", n, want, err)
			}
		}
		if n, err := q.PruneAcknowledgedDesktopPartitionPurges(ctx, 3); err != nil || n != 0 {
			t.Fatalf("pruned at cutoff = %d, error = %v", n, err)
		}
		if n, err := q.PruneAcknowledgedDesktopPartitionPurges(ctx, 4); err != nil || n != 1 {
			t.Fatalf("pruned before cutoff = %d, error = %v", n, err)
		}
		if pending, err := q.HasPendingDesktopPartitionPurge(ctx, "persist:"+remove); err != nil || pending {
			t.Fatalf("pending after acknowledgment = %t, error = %v", pending, err)
		}
	})
}

func TestGlobalDBBrowserMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should retain monitors and queue rowids across the browser upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00262_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Errorf("close migration database: %v", err)
			}
		})
		seed := func(query string, args ...any) {
			t.Helper()
			if _, err := db.ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		const now = "2026-12-01T00:00:00Z"
		seed(`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			VALUES ('ws', '/workspace', 'demo', ?, ?)`, now, now)
		seed(`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			VALUES ('sess', ?, 'coder', 'ws', 'active', ?, ?)`, store.DefaultProfileID, now, now)
		seed(`INSERT INTO session_prompt_admissions (id, workspace_id, session_id, message_id, idempotency_key,
			operation, fingerprint_version, request_fingerprint, state, turn_id, event_id, created_at, updated_at)
			VALUES ('adm','ws','sess','msg','idem','prompt','v1','hash','reserved','turn','evt',?,?)`, now, now)
		seed(`INSERT INTO session_input_queue (rowid, id, session_id, prompt_admission_id, status, mode, text,
			enqueued_at, updated_at, goal_input_batch_max_rowid)
			VALUES (42, 'queue', 'sess', 'adm', 'queued', 'queue', 'hello', ?, ?, 42)`, now, now)
		seed(`INSERT INTO session_monitors (id, session_id, workspace_id, profile_id, kind, description, status,
			created_at, deadline_at, version, terminal_id, owner_binding)
			VALUES ('mon','sess','ws',?,'terminal','old','active',?,?,7,'term','owner')`, store.DefaultProfileID, now, now)

		err = applyGlobalMigrationUpgradeWithSlots(
			ctx, t, db, MigrationStream(), globalMigrationTestTimeout, globalMigrationTestUpgradeSlots,
		)
		if err != nil {
			t.Fatal(err)
		}
		var rowID, cutoff int64
		var queued, admitted string
		err = db.QueryRowContext(ctx, `SELECT q.rowid, q.goal_input_batch_max_rowid,
			q.browser_annotations_json, a.browser_annotations_json FROM session_input_queue q
			JOIN session_prompt_admissions a ON q.prompt_admission_id = a.id WHERE q.id = 'queue'`).
			Scan(&rowID, &cutoff, &queued, &admitted)
		if err != nil || rowID != 42 || cutoff != 42 || queued != "[]" || admitted != "[]" {
			t.Fatalf("queue = %d/%d, annotations = %q/%q, error = %v", rowID, cutoff, queued, admitted, err)
		}
		q := sqlcgen.New(db)
		monitors, err := q.ListSessionMonitors(ctx)
		if err != nil || len(monitors) != 1 {
			t.Fatalf("monitors = %+v, error = %v", monitors, err)
		}
		old := monitors[0]
		if old.ID != "mon" || old.Kind != "terminal" || old.TerminalID != "term" || old.OwnerBinding != "owner" ||
			old.Version != 7 || old.BrowserTabID != "" || old.StatusMin != 0 {
			t.Fatalf("upgraded monitor = %+v", old)
		}
		_, err = q.UpsertSessionMonitor(ctx, sqlcgen.UpsertSessionMonitorParams{
			ID: "web", SessionID: "sess", WorkspaceID: "ws", ProfileID: store.DefaultProfileID,
			Kind: "browser", Status: "active", BrowserTabID: "brw_a", StatusMin: 400, Version: 1,
			CreatedAt: now, DeadlineAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		monitors, err = q.ListSessionMonitors(ctx)
		if err != nil || len(monitors) != 2 || monitors[1].BrowserTabID != "brw_a" || monitors[1].StatusMin != 400 {
			t.Fatalf("browser monitors = %+v, error = %v", monitors, err)
		}
	})
}
