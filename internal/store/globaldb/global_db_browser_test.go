package globaldb

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"reflect"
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
	t.Run("Should keep each browser profile and its checkpoint across the login import upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00267_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Errorf("close migration database: %v", err)
			}
		})
		if _, err := db.ExecContext(ctx, `INSERT INTO browser_profiles
			(profile_id, id, name, kind, partition_hash, profile_gen, cookie_sync_blob, cookie_synced_at,
			requested_runtime, runtime_switched_at, cleared_at, created_at, updated_at) VALUES
			('p', 'qa', 'QA', 'persistent', 'hash-qa', 4, x'00ff10', 5, 'desktop', 6, 7, 8, 9),
			('p', 'compozy_agents', 'Agents', 'persistent', 'hash-agents', 1, NULL, NULL, '', 0, 0, 1, 2),
			('q', 'qa', 'QA', 'persistent', 'hash-other', 2, x'aa', 3, 'headless', 0, 0, 1, 2)`); err != nil {
			t.Fatal(err)
		}
		read := func() []sqlcgen.BrowserProfile {
			t.Helper()
			var rows []sqlcgen.BrowserProfile
			for _, owner := range []string{"p", "q"} {
				owned, err := sqlcgen.New(db).ListBrowserProfiles(ctx, owner)
				if err != nil {
					t.Fatal(err)
				}
				rows = append(rows, owned...)
			}
			return rows
		}
		before := read()
		if err := applyGlobalMigrationUpgradeWithSlots(
			ctx, t, db, MigrationStream(), globalMigrationTestTimeout, globalMigrationTestUpgradeSlots,
		); err != nil {
			t.Fatal(err)
		}
		if after := read(); len(after) != 3 || !reflect.DeepEqual(after, before) {
			t.Fatalf("browser profiles changed in the upgrade: got %+v, want %+v", after, before)
		}
		logins := BrowserLogins{DB: db, ReadDB: db}
		row, err := logins.LoginImport(ctx, "p")
		empty := browserdata.LoginImport{ProfileID: "p", State: browserdata.LoginImportNone}
		if err != nil || !reflect.DeepEqual(row, empty) {
			t.Fatalf("import after the upgrade = %+v, error = %v", row, err)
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

// testLogins is everything that the store has for one CompozyOS profile.
type testLogins struct {
	Import browserdata.LoginImport
	Rows   map[string]browserdata.LoginRows
}

func (l testLogins) status(browserProfile string) map[string]browserdata.LoginSiteStatus {
	out := make(map[string]browserdata.LoginSiteStatus)
	for _, site := range l.Rows[browserProfile].Sites {
		out[string(site.Runtime)+" "+site.Site] = site.Status
	}
	return out
}

func newTestBrowserLogins(t *testing.T, owners ...string) (*BrowserLogins, *BrowserCatalog) {
	t.Helper()
	g := openTestGlobalDB(t)
	catalog := &BrowserCatalog{DB: g.DB()}
	for _, owner := range owners {
		for _, id := range []string{"qa", "compozy_agents"} {
			if err := catalog.InsertBrowserProfile(t.Context(), BrowserProfile{
				ProfileID: owner, ID: id, Name: id, PartitionHash: owner + "-" + id,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &BrowserLogins{DB: g.DB(), ReadDB: g.ReadDB()}, catalog
}

func testLoginSite(
	browserProfile string,
	runtime browserdata.LoginRuntime,
	site string,
	status browserdata.LoginSiteStatus,
) browserdata.LoginSite {
	return browserdata.LoginSite{BrowserProfile: browserProfile, Runtime: runtime, Site: site, Status: status}
}

// importTestLogins starts an active sync of the site one.test and gives each site a record with the revision r1.
func importTestLogins(t *testing.T, logins *BrowserLogins, owner string, sites ...browserdata.LoginSite) {
	t.Helper()
	targets := []string{"qa", "compozy_agents"}
	err := logins.UpdateLogins(t.Context(), owner, targets, func(
		state browserdata.LoginState,
	) (browserdata.LoginUpdate, error) {
		row := state.Import
		row.State, row.KeepInSync, row.Sites = browserdata.LoginImportActive, true, []string{"one.test"}
		update := browserdata.LoginUpdate{Import: &row, Profiles: make(map[string]browserdata.LoginWrites)}
		for _, site := range sites {
			writes := update.Profiles[site.BrowserProfile]
			writes.Generation = state.Profiles[site.BrowserProfile].Generation
			writes.PutSites = append(writes.PutSites, site)
			if !slices.ContainsFunc(writes.PutRecords, func(r browserdata.LoginRecordWrite) bool {
				return r.Site == site.Site
			}) {
				writes.PutRecords = append(writes.PutRecords, browserdata.LoginRecordWrite{
					Site: site.Site, Revision: "r1", Sealed: []byte("sealed"),
					Fingerprint: []byte("state-1"), SourceProfile: "Default",
				})
			}
			update.Profiles[site.BrowserProfile] = writes
		}
		return update, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readTestLogins(t *testing.T, logins *BrowserLogins, owner string) testLogins {
	t.Helper()
	row, err := logins.LoginImport(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	out := testLogins{Import: row, Rows: make(map[string]browserdata.LoginRows)}
	for _, id := range []string{"qa", "compozy_agents"} {
		rows, err := logins.Logins(t.Context(), owner, id)
		if err != nil {
			t.Fatal(err)
		}
		out.Rows[id] = rows
	}
	return out
}

func TestBrowserLogins(t *testing.T) {
	t.Parallel()
	const (
		desktop  = browserdata.LoginRuntimeDesktop
		headless = browserdata.LoginRuntimeHeadless
		waiting  = browserdata.LoginSiteWaiting
		applying = browserdata.LoginSiteApplying
		imported = browserdata.LoginSiteImported
		kept     = browserdata.LoginSiteKept
		excluded = browserdata.LoginSiteExcluded
		removing = browserdata.LoginSiteRemoving
	)

	t.Run("Should change the import and each browser profile together or not at all", func(t *testing.T) {
		t.Parallel()
		logins, _ := newTestBrowserLogins(t, "p")
		importTestLogins(t, logins, "p",
			testLoginSite("qa", desktop, "one.test", waiting),
			testLoginSite("qa", headless, "one.test", imported),
			testLoginSite("compozy_agents", headless, "one.test", waiting),
		)
		before := readTestLogins(t, logins, "p")
		update := func(agentsRevision string) error {
			return logins.UpdateLogins(t.Context(), "p", nil, func(
				state browserdata.LoginState,
			) (browserdata.LoginUpdate, error) {
				row := state.Import
				row.LastSyncedAt = 9
				write := func(expected string) browserdata.LoginWrites {
					return browserdata.LoginWrites{Generation: 1, PutRecords: []browserdata.LoginRecordWrite{{
						Site: "one.test", Expected: expected, Revision: "r2", Sealed: []byte("newer"),
					}}}
				}
				return browserdata.LoginUpdate{Import: &row, Profiles: map[string]browserdata.LoginWrites{
					"qa": write("r1"), "compozy_agents": write(agentsRevision),
				}}, nil
			})
		}
		if err := update("older"); !errors.Is(err, browserdata.ErrLoginRevisionConflict) {
			t.Fatalf("update with one stale revision = %v", err)
		}
		if after := readTestLogins(t, logins, "p"); !reflect.DeepEqual(after, before) {
			t.Fatalf("a rejected update changed the logins: got %+v, want %+v", after, before)
		}
		if err := update("r1"); err != nil {
			t.Fatal(err)
		}
		after := readTestLogins(t, logins, "p")
		if after.Import.LastSyncedAt != 9 || after.Import.UpdatedAt <= before.Import.UpdatedAt {
			t.Fatalf("import after the update = %+v", after.Import)
		}
		for id, rows := range after.Rows {
			if len(rows.Records) != 1 || rows.Records[0].Revision != "r2" ||
				string(rows.Records[0].Sealed) != "newer" ||
				string(rows.Records[0].Fingerprint) != "state-1" || rows.Records[0].SourceProfile != "Default" {
				t.Fatalf("records of %s = %+v", id, rows.Records)
			}
		}
		if err := logins.UpdateLogins(t.Context(), "p", []string{"qa"}, func(
			browserdata.LoginState,
		) (browserdata.LoginUpdate, error) {
			return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{"qa": {
				Generation: 1, PutSites: []browserdata.LoginSite{testLoginSite("qa", desktop, "old.test", removing)},
			}}}, nil
		}); err != nil {
			t.Fatal(err)
		}
		// One jar can wait for a new login and still have a removed one.
		counts, err := logins.LoginCounts(t.Context(), "p")
		if err != nil || counts.Sites != 1 || !slices.Equal(counts.Pending, []browserdata.LoginJar{
			{BrowserProfile: "compozy_agents", Runtime: headless}, {BrowserProfile: "qa", Runtime: desktop},
		}) || !slices.Equal(counts.Removing, []browserdata.LoginJar{{BrowserProfile: "qa", Runtime: desktop}}) {
			t.Fatalf("counts = %+v, error = %v", counts, err)
		}
	})

	t.Run("Should reject a stale or foreign update and change nothing", func(t *testing.T) {
		t.Parallel()
		canceled := errors.New("the sync is off")
		record := browserdata.LoginRecordWrite{
			Site: "one.test", Expected: "r1", Revision: "r2", Sealed: []byte("newer"),
		}
		for _, tc := range []struct {
			name   string
			change func(browserdata.LoginImport) (browserdata.LoginUpdate, error)
			want   error
		}{
			{"Should reject a lease that holds no revision", func(
				browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				write := record
				write.Expected = ""
				return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{
					"qa": {Generation: 1, PutRecords: []browserdata.LoginRecordWrite{write}},
				}}, nil
			}, browserdata.ErrLoginRevisionConflict},
			{"Should reject an earlier generation of the browser profile", func(
				browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{
					"qa": {Generation: 7, PutRecords: []browserdata.LoginRecordWrite{record}},
				}}, nil
			}, browserdata.ErrBrowserProfileConflict},
			{"Should reject a browser profile that the transaction did not read", func(
				browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				return browserdata.LoginUpdate{Profiles: map[string]browserdata.LoginWrites{
					"compozy_agents": {Generation: 1},
				}}, nil
			}, browserdata.ErrBrowserProfileConflict},
			{"Should reject an import that changed after the read", func(
				row browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				row.UpdatedAt--
				return browserdata.LoginUpdate{Import: &row, Profiles: map[string]browserdata.LoginWrites{
					"qa": {Generation: 1, PutRecords: []browserdata.LoginRecordWrite{record}},
				}}, nil
			}, browserdata.ErrLoginImportConflict},
			{"Should reject the import of another CompozyOS profile", func(
				row browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				row.ProfileID = "q"
				return browserdata.LoginUpdate{Import: &row}, nil
			}, browserdata.ErrLoginImportConflict},
			{"Should reject a change that the caller canceled", func(
				browserdata.LoginImport,
			) (browserdata.LoginUpdate, error) {
				return browserdata.LoginUpdate{}, canceled
			}, canceled},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				logins, _ := newTestBrowserLogins(t, "p", "q")
				importTestLogins(t, logins, "p", testLoginSite("qa", desktop, "one.test", imported))
				before := readTestLogins(t, logins, "p")
				err := logins.UpdateLogins(t.Context(), "p", []string{"qa"}, func(
					state browserdata.LoginState,
				) (browserdata.LoginUpdate, error) {
					return tc.change(state.Import)
				})
				if !errors.Is(err, tc.want) {
					t.Fatalf("update = %v, want %v", err, tc.want)
				}
				if after := readTestLogins(t, logins, "p"); !reflect.DeepEqual(after, before) {
					t.Fatalf("a rejected update changed the logins: got %+v, want %+v", after, before)
				}
			})
		}
	})

	t.Run("Should save an import only over the version that the caller read", func(t *testing.T) {
		t.Parallel()
		logins, _ := newTestBrowserLogins(t, "p")
		row := browserdata.LoginImport{
			ProfileID: "p", Source: "chrome", SourceProfile: "Profile 1", State: browserdata.LoginImportActive,
			KeepInSync: true, Sites: []string{"one.test", "two.test"},
		}
		first, err := logins.SaveLoginImport(t.Context(), row)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := logins.SaveLoginImport(t.Context(), row); !errors.Is(err, browserdata.ErrLoginImportConflict) {
			t.Fatalf("second first import = %v", err)
		}
		off := first
		off.KeepInSync, off.State = false, browserdata.LoginImportImported
		stored, err := logins.SaveLoginImport(t.Context(), off)
		if err != nil || stored.UpdatedAt <= first.UpdatedAt || stored.KeepInSync || stored.Source != "chrome" ||
			!slices.Equal(stored.Sites, row.Sites) {
			t.Fatalf("saved import = %+v, error = %v", stored, err)
		}
		all := stored
		all.AllSites = true
		if _, err := logins.SaveLoginImport(t.Context(), all); err == nil {
			t.Fatal("saved an import of all sites with a site list")
		}
		all.Sites = nil
		if all, err = logins.SaveLoginImport(t.Context(), all); err != nil || !all.AllSites || all.Sites != nil {
			t.Fatalf("import of all sites = %+v, error = %v", all, err)
		}
		if _, err := logins.SaveLoginImport(t.Context(), first); !errors.Is(err, browserdata.ErrLoginImportConflict) {
			t.Fatalf("save from before the sync ended = %v", err)
		}
		if active, err := logins.ActiveLoginImports(t.Context()); err != nil || len(active) != 0 {
			t.Fatalf("active imports = %+v, error = %v", active, err)
		}
	})

	t.Run("Should keep a record only while a jar uses it", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name              string
			desktop, headless browserdata.LoginSiteStatus
			record            bool
			keptCount         int64
		}{
			{"Should keep it for a waiting jar", waiting, kept, true, 1},
			{"Should keep it for an applying jar", excluded, applying, true, 0},
			{"Should keep it for an imported jar", imported, excluded, true, 0},
			{"Should keep it for a jar that removes the login", kept, removing, true, 1},
			{"Should delete it when both jars have a login of the operator", kept, kept, false, 1},
			{"Should delete it when both jars left the import", excluded, excluded, false, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				logins, _ := newTestBrowserLogins(t, "p")
				importTestLogins(t, logins, "p",
					testLoginSite("qa", desktop, "one.test", tc.desktop),
					testLoginSite("qa", headless, "one.test", tc.headless),
				)
				got := readTestLogins(t, logins, "p")
				if stored := len(got.Rows["qa"].Records) == 1; stored != tc.record {
					t.Fatalf("record exists = %t, want %t", stored, tc.record)
				}
				if got.Import.KeptCount != tc.keptCount {
					t.Fatalf("kept sites = %d, want %d", got.Import.KeptCount, tc.keptCount)
				}
			})
		}
	})

	t.Run("Should give a removal the import and each browser profile with rows", func(t *testing.T) {
		t.Parallel()
		logins, _ := newTestBrowserLogins(t, "p", "q")
		importTestLogins(t, logins, "p",
			testLoginSite("qa", desktop, "one.test", imported),
			testLoginSite("qa", headless, "two.test", waiting),
		)
		importTestLogins(t, logins, "q", testLoginSite("qa", desktop, "one.test", imported))
		other := readTestLogins(t, logins, "q")
		remove := func() []string {
			t.Helper()
			var seen []string
			err := logins.UpdateLogins(t.Context(), "p", nil, func(
				state browserdata.LoginState,
			) (browserdata.LoginUpdate, error) {
				seen = slices.Sorted(maps.Keys(state.Profiles))
				row := state.Import
				row.State, row.KeepInSync = browserdata.LoginImportNone, false
				update := browserdata.LoginUpdate{Import: &row, Profiles: make(map[string]browserdata.LoginWrites)}
				for id, rows := range state.Profiles {
					writes := browserdata.LoginWrites{Generation: rows.Generation}
					for _, record := range rows.Records {
						writes.DropRecords = append(writes.DropRecords, record.Site)
					}
					for _, site := range rows.Sites {
						if site.Status == imported {
							site.Status = removing
							writes.PutSites = append(writes.PutSites, site)
						} else {
							writes.DropSites = append(writes.DropSites, site)
						}
					}
					update.Profiles[id] = writes
				}
				return update, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return seen
		}
		if seen := remove(); !slices.Equal(seen, []string{"qa"}) {
			t.Fatalf("browser profiles of the removal = %v", seen)
		}
		got := readTestLogins(t, logins, "p")
		if got.Import.State != browserdata.LoginImportNone || len(got.Rows["qa"].Records) != 0 ||
			!maps.Equal(got.status("qa"), map[string]browserdata.LoginSiteStatus{"desktop one.test": removing}) {
			t.Fatalf("logins after the removal = %+v", got)
		}
		// The jar finished its step, so the last removal finds no rows and still receives the import.
		if seen := remove(); !slices.Equal(seen, []string{"qa"}) {
			t.Fatalf("browser profiles of the second removal = %v", seen)
		}
		if seen := remove(); len(seen) != 0 {
			t.Fatalf("browser profiles with no rows = %v", seen)
		}
		if after := readTestLogins(t, logins, "q"); !reflect.DeepEqual(after, other) {
			t.Fatalf("the removal changed another CompozyOS profile: got %+v, want %+v", after, other)
		}
	})

	t.Run("Should move the records with the generation of a runtime switch", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		logins, catalog := newTestBrowserLogins(t, "p")
		importTestLogins(t, logins, "p",
			testLoginSite("qa", desktop, "one.test", imported),
			testLoginSite("compozy_agents", headless, "one.test", imported),
		)
		before := readTestLogins(t, logins, "p")
		if err := catalog.SaveBrowserCheckpoint(ctx, "p", "qa", 1, 2, []byte("sealed"), "headless"); err != nil {
			t.Fatal(err)
		}
		moved := readTestLogins(t, logins, "p")
		if rows := moved.Rows["qa"]; rows.Generation != 2 || len(rows.Records) != 1 ||
			rows.Records[0].Generation != 2 || rows.Records[0].Revision != "r1" {
			t.Fatalf("logins after the switch = %+v", rows)
		}
		if !reflect.DeepEqual(moved.Rows["compozy_agents"], before.Rows["compozy_agents"]) {
			t.Fatalf("the switch changed another browser profile: %+v", moved.Rows["compozy_agents"])
		}
		err := catalog.SaveBrowserCheckpoint(ctx, "p", "qa", 1, 3, []byte("late"), "desktop")
		if !errors.Is(err, ErrBrowserProfileConflict) {
			t.Fatalf("late switch = %v", err)
		}
		if after := readTestLogins(t, logins, "p"); !reflect.DeepEqual(after, moved) {
			t.Fatalf("a late switch changed the logins: got %+v, want %+v", after, moved)
		}
	})

	t.Run("Should drop the logins of a cleared browser profile and end the sync", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			remove bool
		}{
			{"Should drop them in a clear", false},
			{"Should drop them in a deletion", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				logins, catalog := newTestBrowserLogins(t, "p", "q")
				for _, owner := range []string{"p", "q"} {
					importTestLogins(t, logins, owner,
						testLoginSite("qa", desktop, "one.test", kept),
						testLoginSite("qa", headless, "one.test", waiting),
						testLoginSite("compozy_agents", headless, "one.test", imported),
					)
				}
				before, other := readTestLogins(t, logins, "p"), readTestLogins(t, logins, "q")
				profile := BrowserProfile{ProfileID: "p", ID: "qa", ProfileGen: 1}
				if err := catalog.ClearBrowserProfile(ctx, profile, tc.remove, nil); err != nil {
					t.Fatal(err)
				}
				var rows int
				if err := logins.DB.QueryRowContext(ctx, `SELECT count(*) FROM (
					SELECT profile_id, browser_profile FROM browser_login_import_sites
					UNION ALL SELECT profile_id, browser_profile FROM browser_login_records
				) WHERE profile_id = 'p' AND browser_profile = 'qa'`).Scan(&rows); err != nil || rows != 0 {
					t.Fatalf("rows of the cleared browser profile = %d, error = %v", rows, err)
				}
				agents, err := logins.Logins(ctx, "p", "compozy_agents")
				if err != nil || !reflect.DeepEqual(agents, before.Rows["compozy_agents"]) {
					t.Fatalf("logins of the other browser profile = %+v, error = %v", agents, err)
				}
				row, err := logins.LoginImport(ctx, "p")
				if err != nil || row.State != browserdata.LoginImportImported || row.KeepInSync ||
					row.KeptCount != 0 || row.UpdatedAt <= before.Import.UpdatedAt ||
					!slices.Equal(row.Sites, []string{"one.test"}) {
					t.Fatalf("import after the clear = %+v, error = %v", row, err)
				}
				if after := readTestLogins(t, logins, "q"); !reflect.DeepEqual(after, other) {
					t.Fatalf("the clear changed another CompozyOS profile: got %+v, want %+v", after, other)
				}
			})
		}
	})

	t.Run("Should delete each record after a lost key and keep the desktop logins", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		logins, _ := newTestBrowserLogins(t, "p", "q", "empty")
		importTestLogins(t, logins, "p",
			testLoginSite("qa", desktop, "one.test", applying),
			testLoginSite("qa", headless, "one.test", imported),
			testLoginSite("qa", desktop, "two.test", waiting),
			testLoginSite("qa", headless, "two.test", removing),
			testLoginSite("qa", desktop, "three.test", kept),
			testLoginSite("compozy_agents", headless, "one.test", applying),
		)
		importTestLogins(t, logins, "q", testLoginSite("qa", desktop, "one.test", imported))
		importTestLogins(t, logins, "empty")
		untouched := readTestLogins(t, logins, "empty")

		owners, err := logins.LoseLoginRecords(ctx)
		if err != nil || !slices.Equal(owners, []string{"p", "q"}) {
			t.Fatalf("owners = %v, error = %v", owners, err)
		}
		if found, err := logins.HasLoginRecords(ctx); err != nil || found {
			t.Fatalf("records exist = %t, error = %v", found, err)
		}
		lost := readTestLogins(t, logins, "p")
		if got := lost.status("qa"); !maps.Equal(got, map[string]browserdata.LoginSiteStatus{
			"desktop one.test": imported, "headless one.test": removing,
			"headless two.test": removing, "desktop three.test": kept,
		}) {
			t.Fatalf("sites after the lost key = %v", got)
		}
		if got := lost.status("compozy_agents"); !maps.Equal(got, map[string]browserdata.LoginSiteStatus{
			"headless one.test": removing,
		}) {
			t.Fatalf("Agents sites after the lost key = %v", got)
		}
		for owner, row := range map[string]browserdata.LoginImport{
			"p": lost.Import, "q": readTestLogins(t, logins, "q").Import,
		} {
			if row.State != browserdata.LoginImportPaused || row.PausedReason != browserdata.LoginPausedKeyLost ||
				!slices.Equal(row.Sites, []string{"one.test"}) {
				t.Fatalf("import of %s = %+v", owner, row)
			}
		}
		if after := readTestLogins(t, logins, "empty"); !reflect.DeepEqual(after, untouched) {
			t.Fatalf("import with no record = %+v, want %+v", after, untouched)
		}
		if owners, err = logins.LoseLoginRecords(ctx); err != nil || len(owners) != 0 {
			t.Fatalf("second deletion = %v, error = %v", owners, err)
		}
	})
}
