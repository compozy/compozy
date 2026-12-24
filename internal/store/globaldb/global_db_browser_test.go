package globaldb

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestGlobalDBBrowserPolicies(t *testing.T) {
	t.Parallel()

	t.Run("Should scope policies to a profile and secret until secret deletion", func(t *testing.T) {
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
		for _, owner := range []string{"p1", "p2"} {
			err := q.UpsertVaultBrowserPolicy(ctx, sqlcgen.UpsertVaultBrowserPolicyParams{
				ProfileID: owner, Ref: ref,
				AllowedOriginsJson: `["https://first.example"]`, CreatedAt: 1, UpdatedAt: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		update := sqlcgen.UpsertVaultBrowserPolicyParams{
			ProfileID: "p1", Ref: ref,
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
			key := sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, Ref: ref}
			if _, err := q.GetVaultBrowserPolicy(ctx, key); err != nil {
				t.Fatalf("policy for %s after workspace deletion: %v", profile, err)
			}
		}
		key := sqlcgen.GetVaultBrowserPolicyParams{ProfileID: "p1", Ref: ref}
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

	t.Run("Should merge only string origins per profile across projects and User", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		db, err := openGlobalMigrationPrefixDatabase(
			t,
			filepath.Join(t.TempDir(), GlobalDatabaseName),
			globalMigrationPrefixBefore(t, "00263_schema.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		_, err = db.ExecContext(ctx, `INSERT INTO vault_secrets(ref,encrypted_value,created_at,updated_at)
			VALUES('vault:browser/test','sealed','2026-12-01','2026-12-01');
			INSERT INTO vault_browser_policies VALUES
			('p','one','vault:browser/test','["https://z.test","https://a.test"]',3,7),
			('p','two','vault:browser/test','["https://a.test"]',1,4),
			('p','@user','vault:browser/test','["https://u.test"]',2,9),
			('p','three','vault:browser/test','{"other":"https://ignored.test"}',4,5),
			('q','one','vault:browser/test','true',2,3)`)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyGlobalMigrationUpgradeWithSlots(
			ctx,
			t,
			db,
			MigrationStream(),
			globalMigrationTestTimeout,
			globalMigrationTestUpgradeSlots,
		); err != nil {
			t.Fatal(err)
		}
		q := sqlcgen.New(db)
		for profile, want := range map[string]string{"p": `["https://a.test","https://u.test","https://z.test"]`, "q": "[]"} {
			p, err := q.GetVaultBrowserPolicy(
				ctx,
				sqlcgen.GetVaultBrowserPolicyParams{ProfileID: profile, Ref: "vault:browser/test"},
			)
			if err != nil || p.AllowedOriginsJson != want || profile == "p" && (p.CreatedAt != 1 || p.UpdatedAt != 9) {
				t.Fatalf("policy=%+v err=%v", p, err)
			}
		}
	})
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

func TestBrowserCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should remove only the selected profile's certificate exceptions on clear and deletion", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		catalog := BrowserCatalog{DB: openTestGlobalDB(t).DB()}
		key := browserdata.CertificateKey{
			ProfileID:      "p",
			BrowserProfile: "qa",
			Origin:         "https://localhost",
			Fingerprint:    "AA",
			ErrorCode:      "net::ERR_CERT_AUTHORITY_INVALID",
		}
		other := key
		other.BrowserProfile = "dev"
		for _, k := range []browserdata.CertificateKey{key, other} {
			p := BrowserProfile{
				ProfileID:     k.ProfileID,
				ID:            k.BrowserProfile,
				Name:          k.BrowserProfile,
				PartitionHash: "fixture-" + k.BrowserProfile,
			}
			if err := catalog.InsertBrowserProfile(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if err := catalog.AddBrowserCertificateTrust(ctx, other, 1); err != nil {
			t.Fatal(err)
		}
		for i, remove := range []bool{false, true} {
			gen := int64(i + 1)
			if err := catalog.AddBrowserCertificateTrust(ctx, key, gen); err != nil {
				t.Fatal(err)
			}
			if ok, err := catalog.HasBrowserCertificateTrust(ctx, key); !ok || err != nil {
				t.Fatalf("before clear = %v, %v", ok, err)
			}
			p := BrowserProfile{ProfileID: key.ProfileID, ID: key.BrowserProfile, ProfileGen: gen}
			if err := catalog.ClearBrowserProfile(ctx, p, remove, nil); err != nil {
				t.Fatal(err)
			}
			if err := catalog.AddBrowserCertificateTrust(ctx, key, gen); !errors.Is(err, ErrBrowserProfileConflict) {
				t.Fatalf("late decision = %v", err)
			}
			if ok, err := catalog.HasBrowserCertificateTrust(ctx, key); ok || err != nil {
				t.Fatalf("after clear = %v, %v", ok, err)
			}
			if ok, err := catalog.HasBrowserCertificateTrust(ctx, other); !ok || err != nil {
				t.Fatalf("other profile = %v, %v", ok, err)
			}
		}
	})
	t.Run("Should preserve profile ownership and discard stale visits across a clear", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		catalog := BrowserCatalog{DB: openTestGlobalDB(t).DB()}
		p := BrowserProfile{ProfileID: "p", ID: "qa", Name: "QA", PartitionHash: "fixture", ProfileGen: 1}
		if err := catalog.InsertBrowserProfile(ctx, p); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.DB.ExecContext(
			ctx,
			"UPDATE browser_profiles SET profile_id='q'",
		); err == nil ||
			!strings.Contains(err.Error(), "profile_owner_immutable") {
			t.Fatal("changed profile owner")
		}
		for i := range 34 {
			v := BrowserVisit{URL: fmt.Sprintf("https://example.test/%d", i), Title: "visit", VisitedAt: int64(i)}
			if err := catalog.RecordVisit(ctx, "p", "qa", 1, v); err != nil {
				t.Fatal(err)
			}
		}
		if err := catalog.RecordVisit(
			ctx,
			"p",
			"qa",
			1,
			BrowserVisit{URL: "https://example.test/33", Title: "older", VisitedAt: 1},
		); err != nil {
			t.Fatal(err)
		}
		rows, err := catalog.Visits(ctx, "p")
		if err != nil || len(rows) != 32 || rows[0].Title != "visit" || rows[31].VisitedAt != 2 {
			t.Fatalf("visits=%v err=%v", rows, err)
		}
		if err := catalog.SaveBrowserCheckpoint(ctx, "p", "qa", 1, 2, []byte("sealed"), "desktop"); err != nil {
			t.Fatal(err)
		}
		if err := catalog.ClearBrowserProfile(ctx, p, false, nil); !errors.Is(err, ErrBrowserProfileConflict) {
			t.Fatalf("stale clear = %v", err)
		}
		if pending, err := catalog.HasHeadlessPurge(ctx, p.ProfileID, p.ID); err != nil || pending {
			t.Fatalf("stale clear scheduled cleanup = %t, error = %v", pending, err)
		}
		p.ProfileGen = 2
		if err := catalog.ClearBrowserProfile(ctx, p, false, nil); err != nil {
			t.Fatal(err)
		}
		got, err := catalog.GetBrowserProfile(ctx, "p", "qa")
		if err != nil || got.ProfileGen != 3 || len(got.CookieSyncBlob) > 0 || got.RequestedRuntime != "" {
			t.Fatalf("clear=%+v err=%v", got, err)
		}
		late := BrowserVisit{URL: "https://late.test", Title: "stale", VisitedAt: 35}
		if err := catalog.RecordVisit(ctx, "p", "qa", 2, late); err != nil {
			t.Fatal(err)
		}
		if rows, err = catalog.Visits(ctx, "p"); err != nil || len(rows) != 0 {
			t.Fatalf("visits after clear=%v err=%v", rows, err)
		}
	})
}
