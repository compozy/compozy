package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/observe/attention"
	providerpkg "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/globaldb/schema"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/testutil"
	globalseed "github.com/compozy/compozy/internal/testutil/storeseed/global"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var profileTestStoreSeed *globalseed.Seed

func TestMain(m *testing.M) {
	os.Exit(runProfileTests(m))
}

func runProfileTests(m *testing.M) (code int) {
	seed, err := globalseed.New(context.Background())
	if err != nil {
		reportProfileTestMainError("create store seed: %v", err)
		return 1
	}
	defer func() {
		if err := seed.Close(); err != nil {
			reportProfileTestMainError("close store seed: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()

	profileTestStoreSeed = seed
	return m.Run()
}

func reportProfileTestMainError(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, "profile tests: "+format+"\n", args...); err != nil {
		panic(err)
	}
}

// IT-032. Atlas recreates existing tables with a new_ prefix. Only permanent additions need new fixtures.
func alwaysOnTables(t *testing.T) []string {
	t.Helper()
	create := regexp.MustCompile("^CREATE TABLE `([a-z0-9_]+)`")
	var tables []string
	for version := 293; version <= 309; version++ {
		data, err := schema.Files.ReadFile(fmt.Sprintf("migrations/%05d_schema.sql", version))
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(data)) {
			if m := create.FindStringSubmatch(line); len(m) == 2 && !strings.HasPrefix(m[1], "new_") {
				tables = append(tables, m[1])
			}
		}
	}
	if len(tables) == 0 {
		t.Fatal("The migration inventory is empty.")
	}
	return tables
}

func alwaysOnRows(t *testing.T, db *globaldb.GlobalDB, tables []string) map[string][]int64 {
	t.Helper()
	result := make(map[string][]int64, len(tables))
	for _, table := range tables {
		// Table names come from the embedded migrations and contain only letters, digits and underscores.
		var encoded string
		query := "SELECT json_group_array(rowid ORDER BY rowid) FROM " + table
		if err := db.DB().QueryRowContext(t.Context(), query).Scan(&encoded); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		var ids []int64
		if err := json.Unmarshal([]byte(encoded), &ids); err != nil {
			t.Fatal(err)
		}
		result[table] = ids
	}
	return result
}

func seedAlwaysOnOwners(t *testing.T, db *globaldb.GlobalDB, profile string) {
	t.Helper()
	for _, query := range []string{
		`INSERT INTO native_app_grants(profile_id,workspace_id,agent_name,platform,app_id,display_name,access,created_at)
 VALUES (?1,'ws-first','helper','darwin','com.example.notes','Notes','read',1)`,
		`INSERT INTO agent_instances(id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('instance-'||?1,?1,'helper','paused','human','operator','2026-11-01','2026-11-01')`,
		`INSERT INTO agent_instance_moves
 (move_id,role,instance_id,profile_id,workspace_id,phase,generation,deadline,
 source_computer_id,target_computer_id,decision_token,created_at,updated_at)
 VALUES ('move-'||?1,'target','instance-'||?1,?1,'ws-first','completed',2,1,'source','target','token',1,1)`,
		`INSERT INTO agent_instance_carried_usage
 (instance_id,period,period_key,generation,total_tokens,usd_total,has_unpriced_usage)
 VALUES ('instance-'||?1,'day','2026-11-01',2,15,'0.02',0),('instance-'||?1,'month','2026-11',2,80,NULL,1)`,
		`INSERT INTO agent_instance_goals(id,instance_id,request_key,session_id,objective_digest,state,created_at)
 VALUES ('goal-'||?1,'instance-'||?1,'request','session-'||?1,'digest','settled','2026-11-01')`,
		`INSERT INTO agent_notices(notice_id,instance_id,producer,day,decision,counted,at)
 VALUES ('notice-'||?1,'instance-'||?1,'direct','2026-11-01','sent',1,1)`,
		`INSERT INTO notice_pushes
 (notice_id,collapse_id,instance_id,profile_id,workspace_id,session_id,kind,title,body,urgent,created_at,updated_at)
 VALUES ('notice-'||?1,'session-'||?1,'instance-'||?1,?1,'ws-first','session-'||?1,'direct','','',0,1,1)`,
		`INSERT INTO agent_instance_day_cards
 (instance_id,day,time_zone,anchor_report_id,revision,sections_json,checked_at,updated_at)
 VALUES ('instance-'||?1,'2026-11-01','UTC','report',1,'[]','2026-11-01','2026-11-01')`,
		`INSERT INTO agent_instance_day_card_keys(instance_id,day,key_digest)
 VALUES ('instance-'||?1,'2026-11-01','digest')`,
		`UPDATE agent_instances SET archived_at='2026-11-01' WHERE profile_id=?1`,
		`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,schedule,retry,fire_limit,created_at,updated_at)
 VALUES ('job-'||?1,?1,'global','job-'||?1,'helper','Check','{"mode":"every","interval":"5m"}',
 '{}','{}','2026-11-01','2026-11-01')`,
		`INSERT INTO automation_triggers
 (id,profile_id,scope,name,agent_name,prompt,event,retry,fire_limit,created_at,updated_at)
 VALUES ('trigger-'||?1,?1,'global','trigger-'||?1,'helper','Check','ext.repo.release','{}','{}','2026-11-01','2026-11-01')`,
		`INSERT INTO automation_prechecks(owner_kind,owner_id,ref_digest)
 VALUES ('job','job-'||?1,'digest'),('trigger','trigger-'||?1,'digest')`,
		`INSERT INTO automation_change_effects(job_id,change_key,effect_digest,run_id,tool_id,target,state,at)
 VALUES ('job-'||?1,'change','digest','run','tool','target','sent','2026-11-01')`,
		`INSERT INTO automation_discarded_events
 (id,job_id,trigger_id,delivery_id,rule_index,title,summary,content_digest,routing_json,payload,at)
 VALUES ('d1-'||?1,'job-'||?1,'','d1',0,'a','b','digest','{}',x'00','2026-11-01'),
 ('d2-'||?1,'','trigger-'||?1,'d2',0,'a','b','digest','{}',x'00','2026-11-01')`,
	} {
		if _, err := db.DB().ExecContext(t.Context(), query, profile); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
}

func TestManagerProfileLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should remove autonomy records only for the deleted profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager, db, _ := newTestManager(t)
		created, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO workspaces (id,root_dir,name,created_at,updated_at)
  VALUES ('ws-first','/first','first','2026-01-01','2026-01-01')`); err != nil {
			t.Fatal(err)
		}
		tables := alwaysOnTables(t)
		var retained map[string][]int64
		for _, id := range []string{store.DefaultProfileID, created.ID} {
			seedAlwaysOnOwners(t, db, id)
			for _, statement := range []string{
				`INSERT INTO agent_deliveries(dedupe_key,kind,title,ref,first_at,last_at)
 VALUES ('file:'||?1,'file','a','a','2026-01-01','2026-01-01')`,
				`INSERT INTO agent_delivery_sources(delivery_id,profile_id,workspace_id,agent_name,source_agent,session_id,title,proof,at)
 VALUES ('file:'||?1,?1,'ws-first','helper','helper','session','a','proven','2026-01-01')`,
				`INSERT INTO first_task_runs(id,profile_id,workspace_id,task_id,state,provider,model,idempotency_key,created_at)
     VALUES ('first-'||?1,?1,'ws-first','draft-reply','done','claude','model','key','2026-01-01')`,
				`INSERT INTO request_reminders(profile_id, request_kind, request_id, step, due_at)
				 VALUES (?1, 'credential', 'request-' || ?1, 1, 100)`,
				`INSERT INTO monthly_budget_state(profile_id, scope, month, paused_at)
				 VALUES (?, 'global', '2026-12', 100)`,
				`INSERT INTO agent_memory_extra_sources(profile_id, origin, agent_name, entry_digest, position,
				 import_id, session_id, turn_id, quote, created_at)
				 VALUES (?, 'user', 'helper', 'current', 0, 'batch-one', '', '', '', 100)`,
				`INSERT INTO agent_memory_tidy VALUES (?, 'user', 'helper', 'current', 100)`,
				`INSERT INTO agent_memory_changes(profile_id, origin, agent_name, change_id, created_at, author, kind, state,
 lines_json,archive_json,sources_json) VALUES (?, 'user', 'helper', 'chg_1', 100, 'operator','add','applied','{}','{}','{}')`,
				`INSERT INTO agent_memory_origins(profile_id, origin, agent_name, entry_digest, session_id, turn_id, quote, created_at)
				 VALUES (?, 'user', 'helper', 'current', 'session', 'turn', 'Use Go', 100)`,
				`INSERT INTO agent_memory_removed(profile_id, origin, agent_name, entry_digest, session_id, turn_id, state, removed_at)
				 VALUES (?, 'user', 'helper', 'previous', 'session', 'turn', 'applied', 100)`,
			} {
				if _, err := db.DB().ExecContext(ctx, statement, id); err != nil {
					t.Fatal(err)
				}
			}
			if id == store.DefaultProfileID {
				retained = alwaysOnRows(t, db, tables)
			}
		}
		before := alwaysOnRows(t, db, tables)
		for _, table := range tables {
			if len(retained[table]) == 0 || len(before[table]) != 2*len(retained[table]) {
				t.Fatalf("Seed both profiles in %s before deletion.", table)
			}
		}
		plan, err := manager.PrepareDelete(ctx, created.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, created.Name, plan.Revision); !errors.Is(err, ErrOwnsWork) {
			t.Fatalf("delete with live automation = %v", err)
		}
		for _, query := range []string{
			"DELETE FROM automation_jobs WHERE profile_id=?",
			"DELETE FROM automation_triggers WHERE profile_id=?",
		} {
			if _, err := db.DB().ExecContext(ctx, query, created.ID); err != nil {
				t.Fatal(err)
			}
		}
		plan, err = manager.PrepareDelete(ctx, created.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, created.Name, plan.Revision); err != nil {
			t.Fatal(err)
		}
		after := alwaysOnRows(t, db, tables)
		for _, table := range tables {
			if !slices.Equal(after[table], retained[table]) {
				t.Errorf("%s row IDs = %v, want %v", table, after[table], retained[table])
			}
		}
		for _, query := range []string{
			`SELECT COUNT(*), MIN(profile_id) FROM agent_delivery_sources`,
			`SELECT COUNT(*), substr(MIN(dedupe_key),6) FROM agent_deliveries`,
			`SELECT COUNT(*), MIN(profile_id) FROM first_task_runs`,
			`SELECT COUNT(*), MIN(profile_id) FROM request_reminders`,
			`SELECT COUNT(*), MIN(profile_id) FROM monthly_budget_state`,
			`SELECT COUNT(*), MIN(profile_id) FROM agent_memory_origins`,
			`SELECT COUNT(*), MIN(profile_id) FROM agent_memory_extra_sources`,
			`SELECT COUNT(*), MIN(profile_id) FROM agent_memory_changes`,
			`SELECT COUNT(*), MIN(profile_id) FROM agent_memory_tidy`,
			`SELECT COUNT(*), MIN(profile_id) FROM agent_memory_removed`,
		} {
			var count int
			var owner string
			if err := db.DB().QueryRowContext(ctx, query).Scan(&count, &owner); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			if count != 1 || owner != store.DefaultProfileID {
				t.Fatalf("%s = (%d, %q), want one row for the default profile", query, count, owner)
			}
		}
	})

	t.Run("Should remove the credential token of only the deleted profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager, db, _ := newTestManager(t)
		created, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{created.ID, store.DefaultProfileID} {
			ref, err := vault.CredentialTokenRef(id)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO vault_secrets(ref,encrypted_value,created_at,updated_at)
				VALUES (?, 'fixture-ciphertext','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, ref); err != nil {
				t.Fatal(err)
			}
		}
		plan, err := manager.PrepareDelete(ctx, created.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, created.Name, plan.Revision); err != nil {
			t.Fatal(err)
		}
		records, err := db.ListVaultSecrets(ctx, "vault:credentials/")
		if err != nil || len(records) != 1 ||
			records[0].Ref != "vault:credentials/"+store.DefaultProfileID+"/onepassword" {
			t.Fatal("profile deletion crossed the token boundary")
		}
	})

	t.Run("Should preserve agent session environment references through profile rename and replay", func(t *testing.T) {
		t.Parallel()
		manager, database, home := newTestManager(t)
		if _, err := manager.Create(t.Context(), CreateInput{Name: "dev"}); err != nil {
			t.Fatal(err)
		}
		service, err := vault.NewService(database, vault.NewFileKeyProvider(home.HomeDir, nil))
		if err != nil {
			t.Fatal(err)
		}
		const oldRef = "vault:profiles/dev/providers/codex/token"
		const newRef = "vault:profiles/creative/providers/codex/token"
		if _, err := service.PutSecret(t.Context(), oldRef, "token", "profile-credential"); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(home.ProfilesDir, "dev")
		path := filepath.Join(root, "agents", "example", "AGENT.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		original := "---\n# Keep " + oldRef + "\nname: example\nsession_env:\n  TOKEN: '" + oldRef + "'\nfallback_chain:\n  - provider: codex\n    model: model\n    session_env:\n      TOKEN: {ref: \"" + oldRef + "\", required: true}\n      PLAIN_TOKEN: {note: café, ref: " + oldRef + ", required: true}\n---\n\nPrompt keeps " + oldRef + " unchanged.\n"
		if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		plainPath := filepath.Join(root, "AGENT.md")
		if err := os.WriteFile(plainPath, []byte("---\ninvalid: [\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.PrepareRename(t.Context(), "dev", "creative"); err == nil ||
			!strings.Contains(err.Error(), plainPath) ||
			!strings.Contains(err.Error(), "config: inspect profile references") ||
			!strings.Contains(err.Error(), "yaml:") {
			t.Fatalf("malformed agent must report its path: %v", err)
		}
		if err := os.WriteFile(plainPath, []byte("Prompt without declarations."), 0o600); err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareRename(t.Context(), "dev", "creative")
		if err != nil {
			t.Fatal(err)
		}
		if plan.VaultRefRewrites != 4 {
			t.Fatalf("rewrite preview = %d, want one Vault record and three declarations", plan.VaultRefRewrites)
		}
		if _, err := manager.Rename(
			t.Context(),
			"dev",
			RenameOptions{NewName: "creative", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision},
		); err != nil {
			t.Fatal(err)
		}
		root = filepath.Join(home.ProfilesDir, "creative")
		if err := compozyconfig.RewriteProfileSecretRefs(root, "dev", "creative"); err != nil {
			t.Fatal(err)
		}
		rendered, err := os.ReadFile(filepath.Join(root, "agents", "example", "AGENT.md"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(rendered), newRef) != 3 ||
			!strings.Contains(string(rendered), "PLAIN_TOKEN: {note: café, ref: "+newRef+", required: true}") ||
			!strings.Contains(string(rendered), "# Keep "+oldRef) ||
			!strings.Contains(string(rendered), "Prompt keeps "+oldRef+" unchanged.") {
			t.Fatalf("renamed definition did not preserve declaration/body boundaries: %s", rendered)
		}
		if value, err := service.ResolveRef(t.Context(), newRef); err != nil || value != "profile-credential" {
			t.Fatalf("renamed credential unavailable: %v", err)
		}
	})

	t.Run("Should preserve renamed Lucide icons when reading and editing stored profiles", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		for oldIcon, newIcon := range map[string]string{
			"album":             "square-bookmark",
			"book-marked":       "book-bookmark",
			"building-2":        "building-complex",
			"flip-horizontal-2": "triangles-centerline-dashed-horizontal",
			"flip-vertical-2":   "triangles-centerline-dashed-vertical",
			"music":             "eighth-notes",
			"music-2":           "eighth-note",
			"music-3":           "half-note",
			"music-4":           "sixteenth-notes",
			"trash-2":           "trash",
		} {
			created, err := manager.Create(ctx, CreateInput{Name: oldIcon, Icon: oldIcon})
			if err != nil {
				t.Fatalf("Create(%s): %v", oldIcon, err)
			}
			if created.Icon != newIcon {
				t.Fatalf("Create(%s).Icon = %q, want %q", oldIcon, created.Icon, newIcon)
			}
			if _, err := database.DB().
				ExecContext(ctx, "UPDATE profiles SET icon = ? WHERE id = ?", oldIcon, created.ID); err != nil {
				t.Fatal(err)
			}
			loaded, err := manager.GetByName(ctx, created.Name)
			if err != nil || loaded.Icon != newIcon || loaded.ID != created.ID {
				t.Fatalf("GetByName(%s) = %#v, %v", oldIcon, loaded, err)
			}
			color := "#123abc"
			updated, err := manager.UpdateIdentity(ctx, created.Name, IdentityPatch{Color: &color})
			if err != nil || updated.Icon != newIcon || updated.Color != color || updated.ID != created.ID {
				t.Fatalf("UpdateIdentity(%s) = %#v, %v", oldIcon, updated, err)
			}
		}
	})

	t.Run("Should read one profile with its ownership and credential summary", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "marketing"})
		if err != nil {
			t.Fatalf("Create(marketing) error = %v", err)
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO profile_credential_requirements (
				profile_id, provider, slot, source_extension, declaration_digest, created_at
			) VALUES (?, 'anthropic', 'api_key', 'review-kit', 'digest-review-kit', ?)`,
			created.ID,
			formatTimestamp(time.Now()),
		); err != nil {
			t.Fatalf("insert credential requirement error = %v", err)
		}

		detail, err := manager.GetWithCounts(ctx, "marketing")
		if err != nil {
			t.Fatalf("GetWithCounts(marketing) error = %v", err)
		}
		if detail.ID != created.ID || detail.Name != "marketing" || detail.WorkItems != 0 || !detail.NeedsSetup {
			t.Fatalf("GetWithCounts(marketing) = %#v", detail)
		}
		if len(detail.CredentialRequirements) != 1 ||
			detail.CredentialRequirements[0].Provider != "anthropic" ||
			detail.CredentialRequirements[0].Slot != "api_key" ||
			detail.CredentialRequirements[0].SourceExtension != "review-kit" ||
			!detail.CredentialRequirements[0].Missing {
			t.Fatalf("credential requirements = %#v", detail.CredentialRequirements)
		}
		names, err := manager.ListNames(ctx)
		if err != nil {
			t.Fatalf("ListNames() error = %v", err)
		}
		if !slices.Equal(names, []string{"default", "marketing"}) {
			t.Fatalf("ListNames() = %#v, want default and marketing", names)
		}
	})

	t.Run("Should include extension placements in rename previews and revisions", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
		ctx := testutil.Context(t)
		if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); err != nil {
			t.Fatalf("Create(dev) error = %v", err)
		}
		placements := []PlacementRef{
			{Extension: "z-kit", Resource: "release", ProfileName: "dev"},
			{Extension: "a-kit", Resource: "review", ProfileName: "dev"},
		}
		manager.placements = placementCatalogFunc(func(context.Context, string) ([]PlacementRef, error) {
			return slices.Clone(placements), nil
		})

		plan, err := manager.PrepareRename(ctx, "dev", "engineering")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		want := []PlacementRef{
			{Extension: "a-kit", Resource: "review", ProfileName: "dev"},
			{Extension: "z-kit", Resource: "release", ProfileName: "dev"},
		}
		if !slices.Equal(plan.DormantPlacements, want) {
			t.Fatalf("PrepareRename().DormantPlacements = %#v, want %#v", plan.DormantPlacements, want)
		}

		placements = append(placements, PlacementRef{
			Extension: "new-kit", Resource: "deploy", ProfileName: "dev",
		})
		_, err = manager.Rename(ctx, "dev", RenameOptions{
			NewName: "engineering", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision,
		})
		if !errors.Is(err, ErrPlanStale) {
			t.Fatalf("Rename(changed placements) error = %v, want ErrPlanStale", err)
		}
		if _, err := manager.GetByName(ctx, "dev"); err != nil {
			t.Fatalf("GetByName(dev after stale placement plan) error = %v", err)
		}
	})

	t.Run(
		"Should never recreate a deleted extension-declared profile while its marker exists [IT-052]",
		func(t *testing.T) {
			t.Parallel()

			manager, database, _ := newTestManager(t)
			ctx := testutil.Context(t)
			if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
			VALUES ('growth-kit', '1.0.0', 'user', '/tmp/growth-kit/extension.toml', ?, 'checksum')`,
				formatTimestamp(time.Now()),
			); err != nil {
				t.Fatalf("insert extension error = %v", err)
			}
			created, err := manager.CreateDeclared(ctx, DeclaredInput{
				Extension: "growth-kit",
				Name:      "growth",
				Seed: DeclaredSeed{
					Color: "#5fbf85", Icon: "chart-line",
					Defaults: PersonaDefaults{Agent: "growth-analyst"},
				},
			})
			if err != nil {
				t.Fatalf("CreateDeclared(first) error = %v", err)
			}
			confirmed, err := manager.HasDeclaredCreation(ctx, "growth-kit", created.Name, created.ID)
			if err != nil || !confirmed {
				t.Fatalf("HasDeclaredCreation(created) = %v, %v, want true", confirmed, err)
			}
			plan, err := manager.PrepareDelete(ctx, created.Name)
			if err != nil {
				t.Fatalf("PrepareDelete() error = %v", err)
			}
			if _, err := manager.Delete(ctx, created.Name, plan.Revision); err != nil {
				t.Fatalf("Delete() error = %v", err)
			}
			replayed, err := manager.CreateDeclared(ctx, DeclaredInput{
				Extension: "growth-kit", Name: "growth",
				Seed: DeclaredSeed{Color: "#e0635a", Icon: "flame"},
			})
			if err != nil {
				t.Fatalf("CreateDeclared(replay) error = %v", err)
			}
			if replayed.ID != created.ID || replayed.Name != created.Name {
				t.Fatalf("CreateDeclared(replay) = %#v, want original marker identity %#v", replayed, created)
			}
			var profiles int
			if err := database.DB().QueryRowContext(
				ctx, `SELECT COUNT(*) FROM profiles WHERE name = 'growth'`,
			).Scan(&profiles); err != nil {
				t.Fatalf("count recreated profiles error = %v", err)
			}
			if profiles != 0 {
				t.Fatalf("growth profile count = %d, want 0 after marker-gated replay", profiles)
			}
			if _, err := database.DB().
				ExecContext(ctx, `DELETE FROM extensions WHERE name = 'growth-kit'`); err != nil {
				t.Fatalf("uninstall extension error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
			VALUES ('growth-kit', '2.0.0', 'user', '/tmp/growth-kit/extension.toml', ?, 'checksum-2')`,
				formatTimestamp(time.Now()),
			); err != nil {
				t.Fatalf("reinstall extension error = %v", err)
			}
			fresh, err := manager.CreateDeclared(ctx, DeclaredInput{
				Extension: "growth-kit", Name: "growth",
				Seed: DeclaredSeed{Color: "#e0635a", Icon: "flame"},
			})
			if err != nil {
				t.Fatalf("CreateDeclared(fresh install) error = %v", err)
			}
			if fresh.ID == created.ID || fresh.Color != "#e0635a" || fresh.Icon != "flame" {
				t.Fatalf("CreateDeclared(fresh install) = %#v, want a new seeded profile", fresh)
			}
		},
	)

	t.Run("Should bind an existing profile independently for each extension", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		for _, name := range []string{"kit-a", "kit-b"} {
			if _, err := database.DB().ExecContext(ctx, `
				INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
				VALUES (?, '1.0.0', 'user', ?, ?, 'checksum')`,
				name,
				"/tmp/"+name+"/extension.toml",
				formatTimestamp(time.Now()),
			); err != nil {
				t.Fatalf("insert extension %q error = %v", name, err)
			}
		}
		existing, err := manager.Create(ctx, CreateInput{
			Name: "shared", Color: "#112233", Icon: "briefcase",
		})
		if err != nil {
			t.Fatalf("Create(shared) error = %v", err)
		}
		for _, extensionName := range []string{"kit-a", "kit-b"} {
			bound, bindErr := manager.CreateDeclared(ctx, DeclaredInput{
				Extension: extensionName, Name: "shared",
				Seed: DeclaredSeed{Color: "#e0635a", Icon: "flame"},
			})
			if bindErr != nil {
				t.Fatalf("CreateDeclared(%s bind) error = %v", extensionName, bindErr)
			}
			if bound.ID != existing.ID || bound.Color != existing.Color || bound.Icon != existing.Icon {
				t.Fatalf("CreateDeclared(%s bind) = %#v, want untouched %#v", extensionName, bound, existing)
			}
			confirmed, err := manager.HasDeclaredCreation(ctx, extensionName, bound.Name, bound.ID)
			if err != nil || confirmed {
				t.Fatalf("HasDeclaredCreation(%s bind) = %v, %v, want false", extensionName, confirmed, err)
			}
		}
		var markerCount int
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM extension_profile_markers WHERE profile_name = 'shared'`,
		).Scan(&markerCount); err != nil {
			t.Fatalf("count independent markers error = %v", err)
		}
		if markerCount != 2 {
			t.Fatalf("shared marker count = %d, want 2", markerCount)
		}
	})

	t.Run("Should keep declared creation provenance attached to the original profile identity", func(t *testing.T) {
		t.Parallel()
		manager, database, _ := newTestManager(t)
		ctx := t.Context()
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
			VALUES ('kit', '1.0.0', 'user', '/kit/extension.toml', '2026-10-04T10:00:00Z', 'checksum')`); err != nil {
			t.Fatal(err)
		}
		created, err := manager.CreateDeclared(ctx, DeclaredInput{Extension: "kit", Name: "shared"})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareDelete(ctx, created.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, created.Name, plan.Revision); err != nil {
			t.Fatal(err)
		}
		replacement, err := manager.Create(ctx, CreateInput{Name: created.Name, Color: "#112233", Icon: "briefcase"})
		if err != nil {
			t.Fatal(err)
		}
		bound, err := manager.CreateDeclared(ctx, DeclaredInput{Extension: "kit", Name: created.Name})
		if err != nil {
			t.Fatal(err)
		}
		if bound.ID != replacement.ID || bound.ID == created.ID || bound.Color != replacement.Color {
			t.Fatalf("CreateDeclared(replacement) = %#v, want unchanged replacement %#v", bound, replacement)
		}
		if confirmed, err := manager.HasDeclaredCreation(ctx, "kit", bound.Name, bound.ID); err != nil || confirmed {
			t.Fatalf("HasDeclaredCreation(replacement) = %v, %v, want false", confirmed, err)
		}
	})

	t.Run("Should preserve a declared profile and its requirements across update and uninstall", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
			VALUES ('kit-a', '1.0.0', 'user', '/tmp/kit-a/extension.toml', ?, 'checksum')`,
			formatTimestamp(time.Now()),
		); err != nil {
			t.Fatalf("insert extension kit-a error = %v", err)
		}

		created, err := manager.CreateDeclared(ctx, DeclaredInput{
			Extension: "kit-a", Name: "retained",
			Seed: DeclaredSeed{
				Color: "#5fbf85", Icon: "chart-line",
				Defaults:       PersonaDefaults{Agent: "analyst"},
				CredentialAsks: []CredentialAsk{{Provider: "openai", Slot: "api_key"}},
			},
		})
		if err != nil {
			t.Fatalf("CreateDeclared(retained) error = %v", err)
		}
		replayed, err := manager.CreateDeclared(ctx, DeclaredInput{
			Extension: "kit-a", Name: "retained",
			Seed: DeclaredSeed{
				Color: "#e0635a", Icon: "flame", Defaults: PersonaDefaults{Agent: "mutated"},
			},
		})
		if err != nil {
			t.Fatalf("CreateDeclared(update replay) error = %v", err)
		}
		if replayed.ID != created.ID || replayed.Color != created.Color || replayed.Icon != created.Icon {
			t.Fatalf("CreateDeclared(update replay) = %#v, want unchanged %#v", replayed, created)
		}
		if _, err := database.DB().ExecContext(ctx, `DELETE FROM extensions WHERE name = 'kit-a'`); err != nil {
			t.Fatalf("uninstall kit-a error = %v", err)
		}
		preserved, err := manager.GetByName(ctx, "retained")
		if err != nil {
			t.Fatalf("GetByName(retained after uninstall) error = %v", err)
		}
		var markers, requirements int
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM extension_profile_markers WHERE extension_name = 'kit-a'`,
		).Scan(&markers); err != nil {
			t.Fatalf("count removed markers error = %v", err)
		}
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM profile_credential_requirements WHERE profile_id = ?`,
			created.ID,
		).Scan(&requirements); err != nil {
			t.Fatalf("count preserved requirements error = %v", err)
		}
		if preserved.ID != created.ID || markers != 0 || requirements != 1 {
			t.Fatalf(
				"uninstall state = profile %#v markers %d requirements %d, want profile preserved, 0 markers, 1 requirement",
				preserved,
				markers,
				requirements,
			)
		}
	})

	t.Run("Should enumerate and atomically rewrite only renamed profile vault refs", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		service, err := vault.NewService(
			database,
			vault.NewFileKeyProvider(home.HomeDir, nil),
		)
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		oldRef := "vault:profiles/dev/providers/openai/api_key"
		foreignRef := "vault:profiles/sales/providers/openai/api_key"
		if _, err := service.PutSecret(ctx, oldRef, "api_key", "dev-secret"); err != nil {
			t.Fatalf("PutSecret(dev) error = %v", err)
		}
		if _, err := service.PutSecret(ctx, foreignRef, "api_key", "sales-secret"); err != nil {
			t.Fatalf("PutSecret(sales) error = %v", err)
		}
		now := formatTimestamp(time.Now())
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO extension_env_bindings
			(extension_name, profile_id, workspace_id, env_name, secret_ref, kind, created_at, updated_at)
			VALUES ('growth', ?, '', 'OPENAI_API_KEY', ?, 'extension_env', ?, ?)`,
			created.ID,
			oldRef,
			now,
			now,
		); err != nil {
			t.Fatalf("insert extension profile secret binding error = %v", err)
		}

		automationRef := "vault:profiles/dev/automations/nightly/webhook"
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO automation_triggers (
			id, profile_id, scope, name, agent_name, workspace_id, prompt, event, enabled,
			retry, fire_limit, source, webhook_secret_ref, target_kind, created_at, updated_at
		) VALUES (
			'automation-profile-rename', ?, 'global', 'profile rename', 'default', NULL,
			'run', 'push', 1, '{}', '{}', 'dynamic', ?, 'agent', ?, ?
		)`, created.ID, automationRef, now, now); err != nil {
			t.Fatalf("insert automation profile secret ref error = %v", err)
		}
		mcpOldTarget := mcpauth.Target{
			Scope: mcpauth.ScopeProfile, WorkspaceID: "dev", ServerName: "github",
		}
		if err := database.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
			Target:                mcpOldTarget,
			DefinitionFingerprint: "sha256:" + strings.Repeat("a", 64),
			ClientID:              "profile-rename-client",
			AccessToken:           "github-profile-token",
		}); err != nil {
			t.Fatalf("SaveMCPAuthToken(profile) error = %v", err)
		}
		mcpRefreshRef := "vault:mcp/profile/dev/github/oauth/refresh-token"
		if _, err := service.PutSecret(
			ctx,
			mcpRefreshRef,
			"mcp_oauth_refresh_token",
			"github-refresh-token",
		); err != nil {
			t.Fatalf("PutSecret(MCP refresh) error = %v", err)
		}
		if _, err := database.DB().ExecContext(ctx, `UPDATE mcp_auth_tokens
			SET refresh_token_ref = ?
			WHERE scope = 'profile' AND workspace_id = 'dev' AND server_name = 'github'`,
			mcpRefreshRef,
		); err != nil {
			t.Fatalf("add MCP refresh ref error = %v", err)
		}
		mcpClientSecretRef := "vault:mcp/profile/dev/github/oauth/dcr-client-secret"
		mcpRegistrationTokenRef := "vault:mcp/profile/dev/github/oauth/registration-access-token"
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO mcp_oauth_registrations (
			scope, workspace_id, server_name, definition_fingerprint, resource_url, issuer,
			client_id, client_secret_ref, registration_access_token_ref, registration_client_uri, redirect_uri,
			scopes_json, updated_at
		) VALUES (
			'profile', 'dev', 'github', 'definition', 'https://resource.example',
			'https://issuer.example', 'profile-rename-client', ?, ?,
			'https://issuer.example/register/profile-rename-client', 'http://127.0.0.1/callback', '[]', ?
		)`, mcpClientSecretRef, mcpRegistrationTokenRef, now); err != nil {
			t.Fatalf("insert MCP registration refs error = %v", err)
		}

		beforeRewrites, err := vault.ListProfileRefRewrites(ctx, database.DB(), "dev", "engineering")
		if err != nil {
			t.Fatalf("ListProfileRefRewrites(before rename) error = %v", err)
		}
		locationCounts := make(map[string]int)
		for _, rewrite := range beforeRewrites {
			locationCounts[rewrite.Location]++
		}
		for _, location := range []string{
			"vault_secrets.ref",
			"extension_env_bindings.secret_ref",
			"automation_triggers.webhook_secret_ref",
			"mcp_auth_tokens.access_token_ref",
			"mcp_auth_tokens.refresh_token_ref",
			"mcp_oauth_registrations.client_secret_ref",
			"mcp_oauth_registrations.registration_access_token_ref",
			"mcp_auth_tokens.workspace_id",
			"mcp_oauth_registrations.workspace_id",
		} {
			if locationCounts[location] == 0 {
				t.Fatalf("profile ref rewrite location %q has no fixture", location)
			}
		}

		plan, err := manager.PrepareRename(ctx, "dev", "engineering")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if plan.VaultRefRewrites != len(beforeRewrites) {
			t.Fatalf("PrepareRename().VaultRefRewrites = %d, want %d persisted occurrences",
				plan.VaultRefRewrites, len(beforeRewrites))
		}
		if _, err := manager.Rename(ctx, "dev", RenameOptions{
			NewName: "engineering", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision,
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}

		newRef := "vault:profiles/engineering/providers/openai/api_key"
		value, err := service.ResolveRef(ctx, newRef)
		if err != nil {
			t.Fatalf("ResolveRef(renamed) error = %v", err)
		}
		if value != "dev-secret" {
			t.Fatalf("ResolveRef(renamed) = %q, want dev-secret", value)
		}
		if _, err := service.ResolveRef(ctx, oldRef); !errors.Is(err, vault.ErrSecretNotFound) {
			t.Fatalf("ResolveRef(old) error = %v, want ErrSecretNotFound", err)
		}
		foreignValue, err := service.ResolveRef(ctx, foreignRef)
		if err != nil || foreignValue != "sales-secret" {
			t.Fatalf("ResolveRef(foreign) = %q, %v; want unchanged sales-secret", foreignValue, err)
		}
		var bindingRef string
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT secret_ref FROM extension_env_bindings WHERE extension_name = 'growth' AND profile_id = ?`,
			created.ID,
		).Scan(&bindingRef); err != nil {
			t.Fatalf("read renamed extension binding error = %v", err)
		}
		if bindingRef != newRef {
			t.Fatalf("extension binding ref = %q, want %q", bindingRef, newRef)
		}
		mcpNewTarget := mcpauth.Target{
			Scope: mcpauth.ScopeProfile, WorkspaceID: "engineering", ServerName: "github",
		}
		mcpToken, err := database.GetMCPAuthToken(ctx, mcpNewTarget)
		if err != nil {
			t.Fatalf("GetMCPAuthToken(renamed profile) error = %v", err)
		}
		if mcpToken.AccessToken != "github-profile-token" {
			t.Fatalf("renamed MCP access token = %q, want github-profile-token", mcpToken.AccessToken)
		}
		if _, err := database.GetMCPAuthToken(ctx, mcpOldTarget); !errors.Is(err, mcpauth.ErrTokenNotFound) {
			t.Fatalf("GetMCPAuthToken(old profile) error = %v, want ErrTokenNotFound", err)
		}
		var mcpAccessRef, renamedRefreshRef string
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT access_token_ref, refresh_token_ref FROM mcp_auth_tokens
			 WHERE scope = 'profile' AND workspace_id = 'engineering' AND server_name = 'github'`,
		).Scan(&mcpAccessRef, &renamedRefreshRef); err != nil {
			t.Fatalf("read renamed MCP access ref error = %v", err)
		}
		if want := "vault:mcp/profile/engineering/github/oauth/access-token"; mcpAccessRef != want {
			t.Fatalf("renamed MCP access ref = %q, want %q", mcpAccessRef, want)
		}
		if want := "vault:mcp/profile/engineering/github/oauth/refresh-token"; renamedRefreshRef != want {
			t.Fatalf("renamed MCP refresh ref = %q, want %q", renamedRefreshRef, want)
		}
		oldRewrites, err := vault.ListProfileRefRewrites(ctx, database.DB(), "dev", "engineering")
		if err != nil {
			t.Fatalf("ListProfileRefRewrites(old owner after rename) error = %v", err)
		}
		if len(oldRewrites) != 0 {
			t.Fatalf("old profile ref rewrites after rename = %#v, want none", oldRewrites)
		}
		reverseRewrites, err := vault.ListProfileRefRewrites(ctx, database.DB(), "engineering", "dev")
		if err != nil {
			t.Fatalf("ListProfileRefRewrites(new owner after rename) error = %v", err)
		}
		if len(reverseRewrites) != len(beforeRewrites) {
			t.Fatalf("new profile ref occurrences = %d, want %d", len(reverseRewrites), len(beforeRewrites))
		}
	})

	t.Run("Should roll back profile identity and refs when ciphertext cannot be rebound", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		service, err := vault.NewService(database, vault.NewFileKeyProvider(home.HomeDir, nil))
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		oldRef := "vault:profiles/dev/providers/openai/api_key"
		if _, err := service.PutSecret(ctx, oldRef, "api_key", "dev-secret"); err != nil {
			t.Fatalf("PutSecret(dev) error = %v", err)
		}
		now := formatTimestamp(time.Now())
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO extension_env_bindings (
			extension_name, profile_id, workspace_id, env_name, secret_ref, kind, created_at, updated_at
		) VALUES ('growth', ?, '', 'OPENAI_API_KEY', ?, 'extension_env', ?, ?)`,
			created.ID, oldRef, now, now,
		); err != nil {
			t.Fatalf("insert rollback profile binding error = %v", err)
		}
		if _, err := database.DB().ExecContext(ctx, `UPDATE vault_secrets
			SET encrypted_value = 'invalid-ciphertext' WHERE ref = ?`, oldRef); err != nil {
			t.Fatalf("corrupt rollback ciphertext fixture error = %v", err)
		}
		plan, err := manager.PrepareRename(ctx, "dev", "engineering")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(ctx, "dev", RenameOptions{
			NewName: "engineering", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision,
		}); err == nil {
			t.Fatal("Rename(invalid ciphertext) error = nil, want atomic rollback")
		}
		if _, err := manager.GetByName(ctx, "dev"); err != nil {
			t.Fatalf("GetByName(original after rollback) error = %v", err)
		}
		if _, err := manager.GetByName(ctx, "engineering"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByName(new after rollback) error = %v, want ErrNotFound", err)
		}
		var bindingRef string
		if err := database.DB().QueryRowContext(ctx, `SELECT secret_ref FROM extension_env_bindings
			WHERE extension_name = 'growth' AND profile_id = ?`, created.ID).Scan(&bindingRef); err != nil {
			t.Fatalf("read rollback profile binding error = %v", err)
		}
		if bindingRef != oldRef {
			t.Fatalf("binding ref after rollback = %q, want %q", bindingRef, oldRef)
		}
	})

	t.Run("Should rename and delete only owned MCP profile credentials across all scopes", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := t.Context()
		if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); err != nil {
			t.Fatal(err)
		}
		secrets, err := vault.NewService(database, vault.NewFileKeyProvider(home.HomeDir, nil))
		if err != nil {
			t.Fatal(err)
		}
		targets := []mcpauth.Target{
			{Scope: mcpauth.ScopeProfile, WorkspaceID: "dev", ServerName: "linear"},
			{Scope: mcpauth.ScopeWorkspaceProfile, WorkspaceID: "ws-a@pf:dev", ServerName: "linear"},
			{Owner: "extension:linear", Scope: mcpauth.ScopeProfile, WorkspaceID: "dev", ServerName: "linear"},
			{
				Owner:       "extension:linear",
				Scope:       mcpauth.ScopeWorkspaceProfile,
				WorkspaceID: "ws-b@pf:dev",
				ServerName:  "linear",
			},
		}
		for _, target := range targets {
			if err := database.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target:                target,
				DefinitionFingerprint: "sha256:" + strings.Repeat("a", 64),
				ClientID:              "client",
				Issuer:                "https://issuer.example",
				AccessToken:           "access-secret",
				RefreshToken:          "refresh-secret",
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := database.SaveMCPAuthRegistration(ctx, mcpauth.ClientRegistration{
				Target: target, DefinitionFingerprint: "sha256:" + strings.Repeat("a", 64),
				ResourceURL: "https://resource.example", Issuer: "https://issuer.example", ClientID: "client",
				RedirectURL: "http://127.0.0.1/callback", RegistrationClientURI: "https://issuer.example/client",
			}, mcpauth.RegistrationSecrets{ClientSecret: "dcr-secret", RegistrationAccessToken: "registration-secret"}); err != nil {
				t.Fatal(err)
			}
			prefix, err := vault.MCPSecretOwnerPrefix(target.VaultTarget())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := secrets.PutSecret(
				ctx,
				prefix+"oauth/client-secret",
				"client-secret",
				"configured-secret",
			); err != nil {
				t.Fatal(err)
			}
		}
		rejectedTargets := []mcpauth.Target{
			{Scope: mcpauth.ScopeProfile, WorkspaceID: "dev", ServerName: "github"},
			{
				Owner:       "extension:github",
				Scope:       mcpauth.ScopeWorkspaceProfile,
				WorkspaceID: "ws-c@pf:dev",
				ServerName:  "github",
			},
		}
		noticeIDs := make(map[string]struct{}, len(rejectedTargets))
		for _, target := range rejectedTargets {
			if err := database.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target: target, DefinitionFingerprint: "sha256:" + strings.Repeat("b", 64), ClientID: "client",
				Issuer: "https://issuer.example", AccessToken: "access-secret", RefreshToken: "refresh-secret",
			}); err != nil {
				t.Fatal(err)
			}
			rejection, err := database.RejectMCPAuthGrant(ctx, target, mcpauth.RefreshFailure{
				Class: "invalid_grant", HTTPStatus: 400, OAuthError: "invalid_grant", GrantRejected: true,
				Attempts: 1, OccurredAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
			})
			if err != nil || rejection == nil {
				t.Fatalf("grant rejection = %+v, %v", rejection, err)
			}
			noticeIDs[rejection.ID] = struct{}{}
		}
		foreignRefs := []string{"vault:mcp/shared/client-secret", "vault:mcp/user/linear/oauth/client-secret"}
		foreignTarget := mcpauth.Target{
			Owner:       "extension:linear",
			Scope:       mcpauth.ScopeWorkspaceProfile,
			WorkspaceID: "ws-b@pf:dev-other",
			ServerName:  "linear",
		}
		foreignPrefix, err := vault.MCPSecretOwnerPrefix(foreignTarget.VaultTarget())
		if err != nil {
			t.Fatal(err)
		}
		foreignRefs = append(foreignRefs, foreignPrefix+"oauth/client-secret")
		for _, ref := range foreignRefs {
			if _, err := secrets.PutSecret(ctx, ref, "client-secret", "foreign-secret"); err != nil {
				t.Fatal(err)
			}
		}
		plan, err := manager.PrepareRename(ctx, "dev", "engineering")
		if err != nil {
			t.Fatal(err)
		}
		if plan.VaultRefRewrites != 46 {
			t.Fatalf("rename inventory = %d, want all 46 ref and target occurrences", plan.VaultRefRewrites)
		}
		if _, err := manager.Rename(
			ctx,
			"dev",
			RenameOptions{NewName: "engineering", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision},
		); err != nil {
			t.Fatal(err)
		}
		for _, oldTarget := range targets {
			target := oldTarget
			target.WorkspaceID = strings.TrimSuffix(target.WorkspaceID, "dev") + "engineering"
			token, err := database.GetMCPAuthToken(ctx, target)
			if err != nil || token.AccessToken != "access-secret" || token.RefreshToken != "refresh-secret" {
				t.Fatalf("renamed token = %#v, %v", token, err)
			}
			if _, err := database.GetMCPAuthToken(ctx, oldTarget); !errors.Is(err, mcpauth.ErrTokenNotFound) {
				t.Fatalf("old token = %v", err)
			}
			registration, err := database.GetMCPAuthRegistration(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			newPrefix, err := vault.MCPSecretOwnerPrefix(target.VaultTarget())
			if err != nil {
				t.Fatal(err)
			}
			if registration.ClientSecretRef != newPrefix+"oauth/dcr-client-secret" ||
				registration.RegistrationAccessTokenRef != newPrefix+"oauth/registration-access-token" {
				t.Fatalf("registration refs not renamed: %#v", registration)
			}
			oldPrefix, err := vault.MCPSecretOwnerPrefix(oldTarget.VaultTarget())
			if err != nil {
				t.Fatal(err)
			}
			for suffix, want := range map[string]string{"oauth/client-secret": "configured-secret", "oauth/dcr-client-secret": "dcr-secret", "oauth/registration-access-token": "registration-secret"} {
				value, err := secrets.ResolveRef(ctx, newPrefix+suffix)
				if err != nil || value != want {
					t.Fatalf("renamed secret %q = %q, %v", suffix, value, err)
				}
				if _, err := secrets.ResolveRef(ctx, oldPrefix+suffix); !errors.Is(err, vault.ErrSecretNotFound) {
					t.Fatalf("old secret still exists: %v", err)
				}
			}
		}
		for _, oldTarget := range rejectedTargets {
			target := oldTarget
			target.WorkspaceID = strings.TrimSuffix(target.WorkspaceID, "dev") + "engineering"
			if failure, err := database.GetMCPAuthGrantFailure(ctx, target); err != nil || failure == nil {
				t.Fatalf("renamed grant rejection = %+v, %v", failure, err)
			}
			if failure, err := database.GetMCPAuthGrantFailure(ctx, oldTarget); err != nil || failure != nil {
				t.Fatalf("old grant rejection = %+v, %v", failure, err)
			}
		}
		notices, err := database.ListMCPAuthGrantNotices(ctx)
		if err != nil || len(notices) != len(noticeIDs) {
			t.Fatalf("renamed notices = %+v, %v", notices, err)
		}
		for _, notice := range notices {
			if _, ok := noticeIDs[notice.ID]; !ok || !strings.HasSuffix(notice.Target.WorkspaceID, "engineering") {
				t.Fatalf("notice lost its identity or owner through rename: %+v", notice)
			}
		}
		deletePlan, err := manager.PrepareDelete(ctx, "engineering")
		if err != nil {
			t.Fatal(err)
		}
		if deletePlan.Removed.CredentialOverrides != 20 {
			t.Fatalf("delete inventory = %#v, want all 20 owned secrets", deletePlan.Removed)
		}
		if _, err := manager.Delete(ctx, "engineering", deletePlan.Revision); err != nil {
			t.Fatal(err)
		}
		for _, oldTarget := range targets {
			target := oldTarget
			target.WorkspaceID = strings.TrimSuffix(target.WorkspaceID, "dev") + "engineering"
			if _, err := database.GetMCPAuthToken(ctx, target); !errors.Is(err, mcpauth.ErrTokenNotFound) {
				t.Fatalf("deleted token = %v", err)
			}
			if _, err := database.GetMCPAuthRegistration(
				ctx,
				target,
			); !errors.Is(
				err,
				mcpauth.ErrRegistrationNotFound,
			) {
				t.Fatalf("deleted registration = %v", err)
			}
			prefix, err := vault.MCPSecretOwnerPrefix(target.VaultTarget())
			if err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{"oauth/access-token", "oauth/refresh-token", "oauth/client-secret", "oauth/dcr-client-secret", "oauth/registration-access-token"} {
				if _, err := secrets.ResolveRef(ctx, prefix+suffix); !errors.Is(err, vault.ErrSecretNotFound) {
					t.Fatalf("owned credential remains: %q, %v", prefix+suffix, err)
				}
			}
		}
		for _, ref := range foreignRefs {
			value, err := secrets.ResolveRef(ctx, ref)
			if err != nil || value != "foreign-secret" {
				t.Fatalf("protected secret = %q, %v", value, err)
			}
		}
	})

	t.Run(
		"Should keep configured MCP credentials usable after profile rename and finalizer replay",
		func(t *testing.T) {
			t.Parallel()
			manager, database, home := newTestManager(t)
			ctx := t.Context()
			if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); err != nil {
				t.Fatal(err)
			}
			service, err := vault.NewService(database, vault.NewFileKeyProvider(home.HomeDir, nil))
			if err != nil {
				t.Fatal(err)
			}
			oldRef := "vault:mcp/profile/dev/remote/oauth/client-secret"
			sharedRef := "vault:mcp/shared/client"
			for _, ref := range []string{oldRef, sharedRef} {
				if _, err := service.PutSecret(ctx, ref, "mcp_oauth_client_secret", "stored-client"); err != nil {
					t.Fatal(err)
				}
			}
			oldDir := filepath.Join(home.ProfilesDir, "dev")
			jsonConfig := fmt.Sprintf(`{
  "note": "preserve spacing",
  %q: "keep this key",
  "mcpServers": {"remote": {"transport":"http","url":"https://example.com/mcp",
    "auth":{"registration":"pre_registered","issuer_url":"https://example.com","client_id":"app","client_secret_ref":%q}}}
}
`, oldRef, oldRef)
			tomlConfig := fmt.Sprintf(`# Preserve this comment: %s
[[mcp_servers]]
name = "remote"
transport = "http"
url = "https://example.com/mcp"
auth = { registration = "pre_registered", issuer_url = "https://example.com", client_id = "app", client_secret_ref = '%s' }
`, oldRef, oldRef)
			for name, content := range map[string]string{compozyconfig.MCPJSONName: jsonConfig, compozyconfig.ConfigName: tomlConfig} {
				if err := os.WriteFile(filepath.Join(oldDir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			workspaceRoot := t.TempDir()
			if err := database.InsertWorkspace(
				ctx,
				workspacepkg.Workspace{ID: "ws-ref", Name: "Refs", RootDir: workspaceRoot},
			); err != nil {
				t.Fatal(err)
			}
			workspacePrefix, err := vault.MCPSecretOwnerPrefix(
				vault.MCPSecretTarget{
					Scope:       vault.MCPWorkspaceProfileScope,
					WorkspaceID: "ws-ref@pf:dev",
					ServerName:  "remote",
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			workspaceRef := workspacePrefix + "oauth/client-secret"
			if _, err := service.PutSecret(ctx, workspaceRef, "mcp_oauth_client_secret", "stored-client"); err != nil {
				t.Fatal(err)
			}
			workspaceProfileDir := filepath.Join(workspaceRoot, ".compozy", "profiles", "dev")
			if err := os.MkdirAll(workspaceProfileDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(
				filepath.Join(workspaceProfileDir, compozyconfig.MCPJSONName),
				[]byte(strings.ReplaceAll(jsonConfig, oldRef, workspaceRef)),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			plan, err := manager.PrepareRename(ctx, "dev", "creative")
			if err != nil {
				t.Fatal(err)
			}
			if plan.VaultRefRewrites != 4 {
				t.Fatalf(
					"preview references = %d, want two Vault rows and two personal config values",
					plan.VaultRefRewrites,
				)
			}
			result, err := manager.Rename(
				ctx,
				"dev",
				RenameOptions{NewName: "creative", Repos: RepoChoice{All: true}, PlanRevision: plan.Revision},
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.RepoResults) != 1 || !result.RepoResults[0].Renamed || result.RepoResults[0].Reason != "" {
				t.Fatalf("repository rename = %#v", result.RepoResults)
			}
			workspaceServers, err := compozyconfig.LoadMCPServersJSONFile(
				filepath.Join(workspaceRoot, ".compozy", "profiles", "creative", compozyconfig.MCPJSONName),
			)
			if err != nil || len(workspaceServers) != 1 {
				t.Fatalf("load renamed workspace profile: %v", err)
			}
			workspaceNewRef := workspaceServers[0].Auth.ClientSecretRef
			if _, err := vault.NormalizeMCPClientSecretRef(
				workspaceNewRef,
				vault.MCPSecretTarget{
					Scope:       vault.MCPWorkspaceProfileScope,
					WorkspaceID: "ws-ref@pf:creative",
					ServerName:  "remote",
				},
			); err != nil {
				t.Fatal(err)
			}
			if value, err := service.ResolveRef(ctx, workspaceNewRef); err != nil || value != "stored-client" {
				t.Fatalf("workspace credential resolution: %v", err)
			}
			newDir := filepath.Join(home.ProfilesDir, "creative")
			servers, err := compozyconfig.LoadMCPServersJSONFile(filepath.Join(newDir, compozyconfig.MCPJSONName))
			if err != nil {
				t.Fatal(err)
			}
			var cfg compozyconfig.Config
			if err := compozyconfig.ApplyConfigOverlayFile(
				filepath.Join(newDir, compozyconfig.ConfigName),
				&cfg,
			); err != nil {
				t.Fatal(err)
			}
			if len(servers) != 1 || len(cfg.MCPServers) != 1 {
				t.Fatal("renamed server missing from configured sources")
			}
			for _, server := range []compozyconfig.MCPServer{servers[0], cfg.MCPServers[0]} {
				if server.Auth.ClientSecretRef != "vault:mcp/profile/creative/remote/oauth/client-secret" {
					t.Fatalf("renamed auth = %#v", server.Auth)
				}
				value, err := service.ResolveRef(ctx, server.Auth.ClientSecretRef)
				if err != nil || value != "stored-client" {
					t.Fatalf("renamed credential resolution error = %v", err)
				}
			}
			for name, marker := range map[string]string{compozyconfig.MCPJSONName: fmt.Sprintf("%q: \"keep this key\"", oldRef), compozyconfig.ConfigName: "# Preserve this comment: " + oldRef} {
				before, err := os.ReadFile(filepath.Join(newDir, name))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(before), marker) {
					t.Fatalf("unrelated content changed in %s", name)
				}
				if err := manager.executeStep(
					ctx,
					"",
					lifecycleStep{Action: stepRenameProfile, PathOld: oldDir, PathNew: newDir},
				); err != nil {
					t.Fatal(err)
				}
				after, err := os.ReadFile(filepath.Join(newDir, name))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(after, before) {
					t.Fatalf("finalizer replay changed %s", name)
				}
			}
			if value, err := service.ResolveRef(ctx, sharedRef); err != nil || value != "stored-client" {
				t.Fatalf("shared credential changed: %v", err)
			}
		},
	)

	t.Run("Should preserve identity through update and rename", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{
			Name: "marketing", Color: "#FF7F3A", Icon: "megaphone",
			Activate: &Lens{Kind: SelectionLensGlobal},
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if len(created.ID) != 26 || created.State != StateActive || created.Color != "#ff7f3a" {
			t.Fatalf("Create() = %#v, want active persisted identity with ULID", created)
		}
		seedMCPAuthProfileLifecycleRows(ctx, t, database, "marketing")
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "marketing")); err != nil {
			t.Fatalf("created profile directory error = %v", err)
		}

		emoji := "🚀"
		updated, err := manager.UpdateIdentity(ctx, created.Name, IdentityPatch{Emoji: &emoji})
		if err != nil {
			t.Fatalf("UpdateIdentity() error = %v", err)
		}
		if updated.Emoji != emoji || updated.Icon != "" || updated.ID != created.ID {
			t.Fatalf("UpdateIdentity() = %#v, want emoji replacement and stable id", updated)
		}

		renamePlan, err := manager.PrepareRename(ctx, "marketing", "growth")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(ctx, "marketing", RenameOptions{
			NewName: "growth", Repos: RepoChoice{None: true}, PlanRevision: renamePlan.Revision,
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		renamed, err := manager.GetByName(ctx, "growth")
		if err != nil {
			t.Fatalf("GetByName(renamed) error = %v", err)
		}
		if renamed.ID != created.ID {
			t.Fatalf("renamed ID = %q, want %q", renamed.ID, created.ID)
		}
		identities, err := manager.ListIdentities(ctx)
		if err != nil {
			t.Fatalf("ListIdentities() error = %v", err)
		}
		identityIndex := slices.IndexFunc(identities, func(item Profile) bool { return item.ID == created.ID })
		if identityIndex < 0 || identities[identityIndex] != renamed {
			t.Fatalf("ListIdentities() = %#v, want renamed identity %#v", identities, renamed)
		}
		assertMCPAuthProfileLifecycleRows(ctx, t, database, "marketing", 0)
		assertMCPAuthProfileLifecycleRows(ctx, t, database, "growth", 4)
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "growth")); err != nil {
			t.Fatalf("renamed profile directory error = %v", err)
		}
	})

	t.Run("Should retain desktop partitions through archive and unarchive", func(t *testing.T) {
		t.Parallel()

		desktops := &fakeDesktopPartitions{byProfile: map[string]int{}}
		manager, _, _ := newTestManagerWithDesktops(t, desktops)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{
			Name: "growth", Activate: &Lens{Kind: SelectionLensGlobal},
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}

		// Desks this profile owns before it is archived. Archiving is a pause, not a
		// removal: the arrangement has to survive it untouched (US-026.EC-1).
		desktops.byProfile[created.ID] = 2

		archivePlan, err := manager.PrepareArchive(ctx, "growth")
		if err != nil {
			t.Fatalf("PrepareArchive() error = %v", err)
		}
		if _, err := manager.Archive(ctx, "growth", archivePlan.Revision); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		if _, err := manager.Archive(ctx, "growth", archivePlan.Revision); err != nil {
			t.Fatalf("Archive(idempotent) error = %v", err)
		}
		fallback, err := manager.Resolve(ctx, ResolveInput{Lens: Lens{Kind: SelectionLensGlobal}})
		if err != nil {
			t.Fatalf("Resolve(archived remembered) error = %v", err)
		}
		if fallback.Profile.Name != "default" || fallback.Note != ResolutionNoteArchivedRememberedFallback {
			t.Fatalf("Resolve(archived remembered) = %#v", fallback)
		}

		unarchived, err := manager.Unarchive(ctx, "growth")
		if err != nil {
			t.Fatalf("Unarchive() error = %v", err)
		}
		if unarchived.Profile.State != StateActive {
			t.Fatalf("Unarchive().Profile.State = %q, want active", unarchived.Profile.State)
		}
		idempotentUnarchive, err := manager.Unarchive(ctx, "growth")
		if err != nil {
			t.Fatalf("Unarchive(idempotent) error = %v", err)
		}
		if len(idempotentUnarchive.PausedAutomations) != 0 {
			t.Fatalf(
				"Unarchive(idempotent).PausedAutomations = %v, want no historical archive actions",
				idempotentUnarchive.PausedAutomations,
			)
		}
		if len(desktops.purged) != 0 {
			t.Fatalf("purged desktop partitions = %v, want none across archive and unarchive", desktops.purged)
		}
		retained, err := desktops.CountDesktopPartitions(ctx, created.ID)
		if err != nil {
			t.Fatalf("CountDesktopPartitions(after unarchive) error = %v", err)
		}
		if retained != 2 {
			t.Fatalf("desktop partitions after unarchive = %d, want 2 retained", retained)
		}
	})

	t.Run("Should delete the browser catalog and preserve pending Chromium and Electron cleanup", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m, database, _ := newTestManager(t)
		p, err := m.Create(ctx, CreateInput{Name: "browser-owner"})
		if err != nil {
			t.Fatal(err)
		}
		db := database.DB()
		if _, err := db.ExecContext(ctx, `INSERT INTO vault_secrets(ref,encrypted_value,created_at,updated_at)
			VALUES ('vault:browser/shared','sealed','2026-11-01','2026-11-01')`); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			`INSERT INTO browser_profiles(profile_id,id,name,kind,partition_hash,created_at,updated_at) VALUES(?,'qa','QA','persistent','hash',1,1)`,
			`INSERT INTO browser_profile_retirements VALUES(?,'retired',1,2)`,
			`INSERT INTO browser_recent_urls VALUES(?,'https://example.test','Title','qa',1)`,
			`INSERT INTO browser_profile_resets VALUES(?,'ws_a',1)`,
			`INSERT INTO pending_headless_profile_purges VALUES(?,'retired')`,
			`INSERT INTO pending_desktop_partition_purges
				(purge_id,partition,profile_id,workspace_id,profile_gen,status,requested_at)
				VALUES('retire','jar',?,'',1,'pending',1)`,
			`INSERT INTO vault_browser_policies VALUES(?,'vault:browser/shared','[]',1,1)`,
			`INSERT INTO browser_login_imports(profile_id,created_at,updated_at) VALUES(?,1,1)`,
			`INSERT INTO browser_login_import_sites(profile_id,browser_profile,runtime,site,status,updated_at)
				VALUES(?,'qa','desktop','one.test','imported',1)`,
			`INSERT INTO browser_login_records
				(profile_id,browser_profile,site,sealed,revision,fingerprint,profile_gen,updated_at)
				VALUES(?,'qa','one.test',x'01','r1',x'02',1,1)`,
		} {
			if _, err := db.ExecContext(ctx, q, p.ID); err != nil {
				t.Fatal(err)
			}
		}
		plan, err := m.PrepareDelete(ctx, p.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Delete(ctx, p.Name, plan.Revision); err != nil {
			t.Fatal(err)
		}
		var n int
		err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
			SELECT profile_id FROM browser_profiles UNION ALL SELECT profile_id FROM browser_recent_urls
			UNION ALL SELECT profile_id FROM browser_profile_retirements UNION ALL SELECT profile_id FROM browser_profile_resets
			UNION ALL SELECT profile_id FROM vault_browser_policies
			UNION ALL SELECT profile_id FROM browser_login_imports
			UNION ALL SELECT profile_id FROM browser_login_import_sites
			UNION ALL SELECT profile_id FROM browser_login_records
		) WHERE profile_id=?`, p.ID).Scan(&n)
		if err != nil || n != 0 {
			t.Fatalf("orphaned browser records=%d, error=%v", n, err)
		}
		const pending = `SELECT COUNT(*) FROM pending_headless_profile_purges WHERE profile_id=? AND id='retired'`
		if err := db.QueryRowContext(ctx, pending, p.ID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("pending Chromium cleanup=%d, error=%v", n, err)
		}
		const desktop = `SELECT COUNT(*) FROM pending_desktop_partition_purges
			WHERE profile_id=? AND purge_id='retire' AND status='pending'`
		if err := db.QueryRowContext(ctx, desktop, p.ID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("pending Electron cleanup=%d, error=%v", n, err)
		}
	})

	t.Run("Should preview and sweep the complete delete catalog", func(t *testing.T) {
		t.Parallel()

		desktops := &fakeDesktopPartitions{byProfile: map[string]int{}}
		var removedIndex string
		manager, database, home := newTestManagerWithOptions(
			t,
			WithDesktopPartitionCatalog(desktops),
			WithMemoryIndexRemover(func(_ context.Context, id string) error { removedIndex = id; return nil }),
		)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{
			Name: "growth", Activate: &Lens{Kind: SelectionLensGlobal},
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if _, err := database.DB().
			ExecContext(ctx, `INSERT INTO heartbeat_source_script_approvals VALUES (?, '/definition', 'poll', 'hash', '2026-11-03', 'cli')`, created.ID); err != nil {
			t.Fatal(err)
		}
		memoryDir := filepath.Join(home.HomeDir, "agent-memory", created.ID, "user", "coder")
		if err := os.MkdirAll(memoryDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(memoryDir, "MEMORY.md"), []byte("retained note"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO agent_instances
		(id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at,archived_at)
		VALUES ('profile-instance',?,'coder','paused','human','operator','2026-11-01','2026-11-01','2026-11-01')`, created.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().
			ExecContext(ctx, `UPDATE agent_instances SET archived_at = NULL WHERE id = 'profile-instance'`); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO notice_pushes
 (notice_id,collapse_id,instance_id,profile_id,workspace_id,session_id,kind,title,body,urgent,created_at,updated_at)
 VALUES ('profile-notice','s','profile-instance',?,'','s','direct','','',0,1,1)`, created.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO agent_notices
 (notice_id,instance_id,producer,day,decision,counted,at) VALUES
 ('profile-notice','profile-instance','direct','2026-11-01','sent',1,1)`); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO agent_instance_day_cards
 (instance_id,day,time_zone,anchor_report_id,revision,sections_json,checked_at,updated_at)
 VALUES ('profile-instance','2027-01-01','UTC','report',1,'[]','2027-01-01','2027-01-01')`); err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `INSERT INTO agent_instance_day_card_keys
 (instance_id,day,key_digest) VALUES ('profile-instance','2027-01-01','digest')`); err != nil {
			t.Fatal(err)
		}
		blockedPlan, err := manager.PrepareDelete(ctx, "growth")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, "growth", blockedPlan.Revision); !errors.Is(err, ErrOwnsWork) {
			t.Fatalf("live instance deletion error = %v", err)
		}
		if _, err := database.DB().
			ExecContext(ctx, `UPDATE agent_instances SET archived_at = '2026-11-01' WHERE id = 'profile-instance'`); err != nil {
			t.Fatal(err)
		}
		desktops.byProfile[created.ID] = 2
		seedMCPAuthProfileLifecycleRows(ctx, t, database, "growth")
		// Notification history belongs to the deleted profile, not to source work.
		receiptScope := attention.Scope{
			ProfileID:  created.ID,
			ActorKind:  "human",
			ActorID:    "operator",
			Population: "bell",
		}
		snapshot, _, err := database.CaptureAttentionSnapshot(ctx, receiptScope, []string{"notification"})
		if err != nil {
			t.Fatalf("CaptureAttentionSnapshot() error = %v", err)
		}
		if err := database.AcknowledgeAttentionSnapshot(ctx, receiptScope, snapshot, ""); err != nil {
			t.Fatalf("AcknowledgeAttentionSnapshot() error = %v", err)
		}

		profileDir := filepath.Join(home.ProfilesDir, "growth")
		if err := os.WriteFile(
			filepath.Join(profileDir, compozyconfig.ConfigName),
			[]byte("[persona]\nagent = \"coder\"\nprovider = \"codex\"\n"),
			0o600,
		); err != nil {
			t.Fatalf("write profile config fixture error = %v", err)
		}
		if err := os.WriteFile(
			filepath.Join(profileDir, compozyconfig.MCPJSONName),
			[]byte(`{"mcpServers":{"github":{"command":"github-mcp"},"linear":{"command":"linear-mcp"}}}`),
			0o600,
		); err != nil {
			t.Fatalf("write profile MCP fixture error = %v", err)
		}
		vaultService, err := vault.NewService(database, vault.NewFileKeyProvider(home.HomeDir, nil))
		if err != nil {
			t.Fatalf("vault.NewService() error = %v", err)
		}
		credentialRefs := []string{
			"vault:profiles/growth/providers/openai/api_key",
			"vault:mcp/profile/growth/github/access_token",
		}
		for _, ref := range credentialRefs {
			if _, err := vaultService.PutSecret(ctx, ref, "api_key", "secret"); err != nil {
				t.Fatalf("PutSecret(%q) error = %v", ref, err)
			}
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO profile_credential_requirements
				(profile_id, provider, slot, source_extension, declaration_digest, created_at)
			VALUES (?, 'anthropic', 'api_key', 'growth-kit', 'declaration-digest', '2026-08-22T00:00:00Z')`,
			created.ID,
		); err != nil {
			t.Fatalf("seed profile credential requirement error = %v", err)
		}
		if err := database.WriteEventSummary(ctx, store.EventSummary{
			ID: "evt-profile-growth", ProfileID: created.ID, Type: "settings.changed",
			Timestamp: time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("seed profile event summary error = %v", err)
		}

		// Both arrangements are part of the enumerated removal catalog and must be
		// gone after the delete (US-006).
		// Invariant: profile deletion removes input/override rows by profile ID without crossing other cells.
		// Owner: profile lifecycle; canonical suite: manager_test.go.
		sibling, err := manager.Create(ctx, CreateInput{Name: "control"})
		if err != nil {
			t.Fatal(err)
		}
		siblingMemory := filepath.Join(home.HomeDir, "agent-memory", sibling.ID, "user", "coder", "MEMORY.md")
		if err := os.MkdirAll(filepath.Dir(siblingMemory), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(siblingMemory, []byte("sibling note"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := database.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID: "ws-loop-delete", Name: "loop-delete", RootDir: t.TempDir(),
		}); err != nil {
			t.Fatal(err)
		}
		for _, profileID := range []string{created.ID, sibling.ID, ""} {
			for _, statement := range []string{
				`INSERT INTO loop_config (workspace_id, profile_id, loop_name, iteration_cap)
				 VALUES ('ws-loop-delete', ?, 'delivery', 7)`,
				`INSERT INTO loop_ui_annotations (workspace_id, profile_id, loop_name, node_id, x, y)
				 VALUES ('ws-loop-delete', ?, 'delivery', 'draft', 1, 2)`,
				`INSERT INTO loop_admission_claims
				 (workspace_id, profile_id, loop_name, source_key, event_key, loop_run_id, claimed_at, expires_at)
				 VALUES ('ws-loop-delete', ?, 'delivery', 'source', 'event', 'missing', '2026-11-06', '2026-11-07')`,
			} {
				if _, err := database.DB().ExecContext(ctx, statement, profileID); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO extension_inputs
				(extension, profile, input_id, type, value_json, updated_at)
				VALUES ('profile-kit', ?, 'region', 'string', '"west"', '2026-09-14T00:00:00Z')`, profileID); err != nil {
				t.Fatal(err)
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO extension_mcp_overrides
				(extension, profile, server, runtime_name, updated_at)
				VALUES ('profile-kit', ?, 'api', 'profile-kit.api', '2026-09-14T00:00:00Z')`, profileID); err != nil {
				t.Fatal(err)
			}
		}
		for _, pair := range []struct{ id, profileID string }{
			{id: "arch-task-growth", profileID: created.ID},
			{id: "arch-task-sibling", profileID: sibling.ID},
		} {
			if _, err := database.DB().ExecContext(ctx, `
				INSERT INTO archived_tasks
				(id, profile_id, scope, workspace_id, title, status,
				 created_by_kind, created_by_ref, origin_kind, origin_ref, created_at, updated_at)
				VALUES (?, ?, 'global', NULL, 'Archived task', 'completed',
				 'human', 'operator', 'cli', 'test', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z')`,
				pair.id, pair.profileID,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := database.DB().ExecContext(ctx, `
				INSERT INTO task_retirement_log
				(subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status)
				VALUES ('task', ?, ?, '', 'retired_by_upgrade', 'upgrade', '2026-11-01T00:00:00Z', 'ready')`,
				pair.id, pair.profileID,
			); err != nil {
				t.Fatal(err)
			}
		}

		deletePlan, err := manager.PrepareDelete(ctx, "growth")
		if err != nil {
			t.Fatalf("PrepareDelete() error = %v", err)
		}
		if deletePlan.Removed.ConfigKeys != 2 || deletePlan.Removed.MCPServers != 2 ||
			deletePlan.Removed.CredentialOverrides != 3 || deletePlan.Removed.DesktopPartitions != 2 ||
			deletePlan.Removed.EventSummaries != 1 || deletePlan.Removed.ArchivedTaskRecords != 2 {
			t.Fatalf(
				"PrepareDelete().Removed = %#v, want config=2 MCP=2 credentials=3 desktops=2 events=1 archivedTasks=2",
				deletePlan.Removed,
			)
		}
		if deletePlan.Removed.AgentInstances != 1 || deletePlan.Removed.AgentMemoryFiles != 1 {
			t.Fatalf("missing instance/memory inventory: %+v", deletePlan.Removed)
		}
		deleted, err := manager.Delete(ctx, "growth", deletePlan.Revision)
		if err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		var remaining int
		if err := database.DB().QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM notice_pushes WHERE instance_id='profile-instance') +
 (SELECT count(*) FROM agent_notices WHERE instance_id='profile-instance') +
 (SELECT count(*) FROM agent_instance_day_cards WHERE instance_id='profile-instance') +
 (SELECT count(*) FROM agent_instance_day_card_keys WHERE instance_id='profile-instance')`).Scan(&remaining); err != nil || remaining != 0 {
			t.Fatalf("notice and day card rows after profile deletion = %d, %v", remaining, err)
		}
		var approvals int
		if err := database.DB().
			QueryRowContext(ctx, `SELECT count(*) FROM heartbeat_source_script_approvals WHERE profile_id = ?`, created.ID).
			Scan(&approvals); err != nil ||
			approvals != 0 {
			t.Fatalf("approvals=%d err=%v", approvals, err)
		}
		if removedIndex != created.ID {
			t.Fatalf("removed memory index = %q", removedIndex)
		}
		if _, err := os.Stat(memoryDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("profile memory remains: %v", err)
		}
		if content, err := os.ReadFile(siblingMemory); err != nil || string(content) != "sibling note" {
			t.Fatalf("sibling memory changed: %q, %v", content, err)
		}
		if deleted.SweptSelections != 1 {
			t.Fatalf("Delete().SweptSelections = %d, want 1", deleted.SweptSelections)
		}
		if deleted.Removed != deletePlan.Removed {
			t.Fatalf("Delete().Removed = %#v, want preview %#v", deleted.Removed, deletePlan.Removed)
		}
		if _, err := os.Stat(profileDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deleted profile directory error = %v, want not exist", err)
		}
		for _, ref := range credentialRefs {
			if _, err := vaultService.ResolveRef(ctx, ref); !errors.Is(err, vault.ErrSecretNotFound) {
				t.Fatalf("ResolveRef(%q) error = %v, want ErrSecretNotFound", ref, err)
			}
		}
		if _, err := manager.GetByName(ctx, "growth"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByName(deleted) error = %v, want ErrNotFound", err)
		}

		for _, table := range []string{"attention_acknowledgements", "attention_snapshots"} {
			var count int
			if err := database.DB().
				QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE profile_id = ?", created.ID).
				Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("%s retained %d rows after profile deletion", table, count)
			}
		}
		for _, table := range []string{"loop_config", "loop_ui_annotations", "loop_admission_claims"} {
			for _, profileID := range []string{created.ID, sibling.ID, ""} {
				want := 1
				if profileID == created.ID {
					want = 0
				}
				var count int
				if err := database.DB().
					QueryRowContext(
						ctx,
						"SELECT COUNT(*) FROM "+table+" WHERE workspace_id = 'ws-loop-delete' AND profile_id = ?",
						profileID,
					).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != want {
					t.Fatalf("%s profile %q retained %d rows, want %d", table, profileID, count, want)
				}
			}
		}
		for _, table := range []string{"archived_tasks", "task_retirement_log"} {
			for _, profileID := range []string{created.ID, sibling.ID} {
				want := 1
				if profileID == created.ID {
					want = 0
				}
				var count int
				if err := database.DB().
					QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE profile_id = ?", profileID).
					Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != want {
					t.Fatalf("%s profile %q retained %d rows, want %d", table, profileID, count, want)
				}
			}
		}
		for _, table := range []string{"extension_inputs", "extension_mcp_overrides"} {
			for _, profileID := range []string{created.ID, sibling.ID, ""} {
				want := 1
				if profileID == created.ID {
					want = 0
				}
				var count int
				if err := database.DB().
					QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE extension = 'profile-kit' AND profile = ?", profileID).
					Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != want {
					t.Fatalf("%s rows for profile %q = %d, want %d", table, profileID, count, want)
				}
			}
		}

		var eventSummaries int
		if err := database.ReadDB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM event_summaries WHERE profile_id = ?`,
			created.ID,
		).Scan(&eventSummaries); err != nil {
			t.Fatalf("count removed profile event summaries error = %v", err)
		}
		if eventSummaries != 0 {
			t.Fatalf("removed profile event summaries = %d, want 0", eventSummaries)
		}
		var selections int
		if err := database.DB().
			QueryRowContext(ctx, `SELECT COUNT(*) FROM profile_selections WHERE profile_id = ?`, created.ID).
			Scan(&selections); err != nil {
			t.Fatalf("count swept selections error = %v", err)
		}
		if selections != 0 {
			t.Fatalf("selection rows = %d, want 0", selections)
		}
		var requirements int
		if err := database.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM profile_credential_requirements WHERE profile_id = ?`,
			created.ID,
		).Scan(&requirements); err != nil {
			t.Fatalf("count credential requirements error = %v", err)
		}
		if requirements != 0 {
			t.Fatalf("profile credential requirement rows = %d, want 0", requirements)
		}
		assertMCPAuthProfileLifecycleRows(ctx, t, database, "growth", 0)
		if !slices.Contains(desktops.purged, created.ID) {
			t.Fatalf("purged desktop partitions = %v, want profile %q", desktops.purged, created.ID)
		}
		if remaining := desktops.byProfile[created.ID]; remaining != 0 {
			t.Fatalf("desktop partitions after delete = %d, want 0", remaining)
		}
		if _, err := manager.Create(ctx, CreateInput{Name: "growth"}); err != nil {
			t.Fatalf("Create(freed name) error = %v", err)
		}
	})

	t.Run("Should record lifecycle events with snake_case payload keys", func(t *testing.T) {
		t.Parallel()

		recorder := &recordingEventRecorder{}
		manager := newTestManagerWithRecorder(t, recorder)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{
			Name: "marketing", Color: "#ff7f3a", Icon: "megaphone",
			Activate: &Lens{Kind: SelectionLensGlobal},
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		names := recorder.names()
		if !slices.Contains(names, "profile.created") || !slices.Contains(names, "profile.selection_changed") {
			t.Fatalf("recorded events = %v, want profile.created and profile.selection_changed", names)
		}

		selection, ok := recorder.find("profile.selection_changed")
		if !ok {
			t.Fatalf("recorded events = %v, want profile.selection_changed", names)
		}
		// The marshaled form is what reaches clients as the `content` field of a
		// log event, so the wire keys are the contract — not the Go field names.
		payload, err := json.Marshal(selection)
		if err != nil {
			t.Fatalf("Marshal(event) error = %v", err)
		}
		var wire map[string]string
		if err := json.Unmarshal(payload, &wire); err != nil {
			t.Fatalf("Unmarshal(event) error = %v", err)
		}
		if wire["name"] != "profile.selection_changed" {
			t.Fatalf("event name = %q, want %q", wire["name"], "profile.selection_changed")
		}
		if wire["profile_id"] != created.ID {
			t.Fatalf("event profile_id = %q, want %q", wire["profile_id"], created.ID)
		}
		if wire["profile_name"] != "marketing" {
			t.Fatalf("event profile_name = %q, want %q", wire["profile_name"], "marketing")
		}
		renamePlan, err := manager.PrepareRename(ctx, "marketing", "growth")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		if _, err := manager.Rename(ctx, "marketing", RenameOptions{
			NewName: "growth", Repos: RepoChoice{None: true}, PlanRevision: renamePlan.Revision,
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		renamed, ok := recorder.find("profile.renamed")
		if !ok {
			t.Fatalf("recorded events = %v, want profile.renamed", recorder.names())
		}
		if renamed.ProfileName != "growth" || renamed.PreviousProfileName != "marketing" {
			t.Fatalf("rename event = %#v, want growth with previous name marketing", renamed)
		}
		// An empty error must not reach the wire at all — clients branch on presence.
		if _, present := wire["error"]; present {
			t.Fatalf("event payload = %v, want no error key when the event succeeded", wire)
		}
		for key := range wire {
			if strings.ToLower(key) != key {
				t.Fatalf("event payload key %q is not snake_case: %v", key, wire)
			}
		}
	})

	t.Run("Should reject invalid reserved duplicate and conflicting identity inputs", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
		ctx := testutil.Context(t)
		t.Run("Should reject nil contexts at public planning boundaries", func(t *testing.T) {
			t.Parallel()

			if _, err := manager.PrepareRename(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				"dev",
				"engineering",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("PrepareRename(nil) error = %v, want context validation", err)
			}
			if _, err := manager.PrepareArchive(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				"dev",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("PrepareArchive(nil) error = %v, want context validation", err)
			}
			if _, err := manager.PrepareDelete(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				"dev",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("PrepareDelete(nil) error = %v, want context validation", err)
			}
			if _, _, err := manager.selections.Get(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				SelectionLensGlobal,
				"",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("SelectionStore.Get(nil) error = %v, want context validation", err)
			}
			if _, err := manager.Archive(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				"dev",
				"revision",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("Archive(nil) error = %v, want context validation", err)
			}
			if _, err := manager.Delete(
				nil, //nolint:staticcheck // Intentionally verifies the public nil-context guard.
				"dev",
				"revision",
			); err == nil ||
				!strings.Contains(err.Error(), "context is required") {
				t.Fatalf("Delete(nil) error = %v, want context validation", err)
			}
		})
		for _, name := range []string{"Marketing", "mkt space", "-x", strings.Repeat("a", 33)} {
			t.Run("Should reject invalid name "+name, func(t *testing.T) {
				t.Parallel()

				if _, err := manager.Create(ctx, CreateInput{Name: name}); !errors.Is(err, ErrNameInvalid) {
					t.Fatalf("Create(%q) error = %v, want ErrNameInvalid", name, err)
				}
			})
		}
		for _, name := range []string{"default", "all", "global"} {
			t.Run("Should reject reserved name "+name, func(t *testing.T) {
				t.Parallel()

				if _, err := manager.Create(ctx, CreateInput{Name: name}); !errors.Is(err, ErrNameReserved) {
					t.Fatalf("Create(%q) error = %v, want ErrNameReserved", name, err)
				}
			})
		}
		t.Run("Should reject conflicting icon and emoji", func(t *testing.T) {
			if _, err := manager.Create(
				ctx,
				CreateInput{Name: "dev", Icon: "code", Emoji: "🧑‍💻"},
			); !errors.Is(
				err,
				ErrInvalidInput,
			) {
				t.Fatalf("Create(conflicting symbol) error = %v, want ErrInvalidInput", err)
			}
		})
		t.Run("Should reject an icon outside the Lucide catalog", func(t *testing.T) {
			if _, err := manager.Create(
				ctx,
				CreateInput{Name: "ops", Icon: "not-a-lucide-icon"},
			); !errors.Is(
				err,
				ErrInvalidInput,
			) {
				t.Fatalf("Create(unknown icon) error = %v, want ErrInvalidInput", err)
			}
		})
		t.Run("Should reject a malformed emoji", func(t *testing.T) {
			if _, err := manager.Create(
				ctx,
				CreateInput{Name: "fun", Emoji: strings.Repeat("🦊", 20)},
			); !errors.Is(
				err,
				ErrInvalidInput,
			) {
				t.Fatalf("Create(oversized emoji) error = %v, want ErrInvalidInput", err)
			}
		})
		t.Run("Should reject duplicate profile names", func(t *testing.T) {
			if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); err != nil {
				t.Fatalf("Create(dev) error = %v", err)
			}
			if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); !errors.Is(err, ErrNameTaken) {
				t.Fatalf("Create(duplicate) error = %v, want ErrNameTaken", err)
			}
		})
		t.Run("Should reject invalid identity colors", func(t *testing.T) {
			if _, err := manager.Create(ctx, CreateInput{Name: "designer"}); err != nil {
				t.Fatalf("Create(designer) error = %v", err)
			}
			invalidColor := "red"
			if _, err := manager.UpdateIdentity(
				ctx,
				"designer",
				IdentityPatch{Color: &invalidColor},
			); !errors.Is(
				err,
				ErrInvalidInput,
			) {
				t.Fatalf("UpdateIdentity(invalid color) error = %v, want ErrInvalidInput", err)
			}
		})
		t.Run("Should reject permanent profile archive", func(t *testing.T) {
			if _, err := manager.PrepareArchive(ctx, "default"); !errors.Is(err, ErrPermanent) {
				t.Fatalf("PrepareArchive(default) error = %v, want ErrPermanent", err)
			}
		})
	})

	t.Run("Should reject stale plans without committing", func(t *testing.T) {
		t.Parallel()

		manager, _, home := newTestManager(t)
		ctx := testutil.Context(t)
		if _, err := manager.Create(ctx, CreateInput{Name: "dev"}); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		plan, err := manager.PrepareRename(ctx, "dev", "engineering")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}
		changed := filepath.Join(home.ProfilesDir, "dev", "changed.txt")
		if err := os.WriteFile(changed, []byte("revision changed"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		_, err = manager.Rename(ctx, "dev", RenameOptions{
			NewName: "engineering", Repos: RepoChoice{None: true}, PlanRevision: plan.Revision,
		})
		if !errors.Is(err, ErrPlanStale) {
			t.Fatalf("Rename(stale plan) error = %v, want ErrPlanStale", err)
		}
		if _, err := manager.GetByName(ctx, "dev"); err != nil {
			t.Fatalf("GetByName(dev after stale plan) error = %v", err)
		}
	})
}

func seedMCPAuthProfileLifecycleRows(
	ctx context.Context,
	t *testing.T,
	database *globaldb.GlobalDB,
	profileName string,
) {
	t.Helper()
	now := "2026-08-22T00:00:00Z"
	for _, target := range []struct {
		scope string
		id    string
	}{
		{scope: "profile", id: profileName},
		{scope: "workspace_profile", id: "ws-lifecycle@pf:" + profileName},
	} {
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO mcp_auth_tokens
				(scope, workspace_id, server_name, definition_fingerprint, issuer, client_id,
				 scopes_json, access_token_ref, obtained_at, updated_at)
			VALUES (?, ?, 'github', 'definition', 'https://issuer.example', 'client', '[]',
			        'vault:mcp/token', ?, ?)`, target.scope, target.id, now, now); err != nil {
			t.Fatalf("seed MCP auth token for %s/%s error = %v", target.scope, target.id, err)
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO mcp_oauth_registrations
				(scope, workspace_id, server_name, definition_fingerprint, resource_url, issuer,
				 client_id, redirect_uri, scopes_json, updated_at)
			VALUES (?, ?, 'github', 'definition', 'https://resource.example', 'https://issuer.example',
			        'client', 'http://127.0.0.1/callback', '[]', ?)`, target.scope, target.id, now); err != nil {
			t.Fatalf("seed MCP OAuth registration for %s/%s error = %v", target.scope, target.id, err)
		}
	}
}

func assertMCPAuthProfileLifecycleRows(
	ctx context.Context,
	t *testing.T,
	database *globaldb.GlobalDB,
	profileName string,
	want int,
) {
	t.Helper()
	var got int
	if err := database.DB().QueryRowContext(ctx, `
		SELECT
			(SELECT COUNT(*) FROM mcp_auth_tokens
			 WHERE (scope = 'profile' AND workspace_id = ?)
			    OR (scope = 'workspace_profile' AND workspace_id LIKE ?)) +
			(SELECT COUNT(*) FROM mcp_oauth_registrations
			 WHERE (scope = 'profile' AND workspace_id = ?)
			    OR (scope = 'workspace_profile' AND workspace_id LIKE ?))`,
		profileName,
		"%@pf:"+profileName,
		profileName,
		"%@pf:"+profileName,
	).Scan(&got); err != nil {
		t.Fatalf("count MCP auth lifecycle rows for %q error = %v", profileName, err)
	}
	if got != want {
		t.Fatalf("MCP auth lifecycle rows for %q = %d, want %d", profileName, got, want)
	}
}

type placementCatalogFunc func(context.Context, string) ([]PlacementRef, error)

func (f placementCatalogFunc) PlacementsForProfile(
	ctx context.Context,
	profile string,
) ([]PlacementRef, error) {
	return f(ctx, profile)
}

func TestManagerSelectionResolutionAndAvailability(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve flag env remembered default and session in priority order", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
		ctx := testutil.Context(t)
		dev, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatalf("Create(dev) error = %v", err)
		}
		marketing, err := manager.Create(ctx, CreateInput{Name: "marketing"})
		if err != nil {
			t.Fatalf("Create(marketing) error = %v", err)
		}
		lens := Lens{Kind: SelectionLensGlobal}
		unset, err := manager.Resolve(ctx, ResolveInput{Lens: lens})
		if err != nil || unset.Profile.Name != "default" || unset.Source != ResolutionSourceDefault {
			t.Fatalf("Resolve(no choice) = %#v, %v; want the default profile", unset, err)
		}
		if err := manager.PutSelection(
			ctx,
			Selection{Lens: lens.Kind, ProfileID: marketing.ID},
		); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}

		cases := []struct {
			name string
			in   ResolveInput
			want string
			src  ResolutionSource
		}{
			{
				name: "flag",
				in:   ResolveInput{Flag: "dev", Env: "marketing", Lens: lens},
				want: "dev",
				src:  ResolutionSourceFlag,
			},
			{name: "env", in: ResolveInput{Env: "dev", Lens: lens}, want: "dev", src: ResolutionSourceEnv},
			{name: "remembered", in: ResolveInput{Lens: lens}, want: "marketing", src: ResolutionSourceRemembered},
			{
				name: "session",
				in:   ResolveInput{Flag: "dev", Env: "dev", SessionProfileID: dev.ID, Lens: lens},
				want: "dev",
				src:  ResolutionSourceSession,
			},
		}
		for _, testCase := range cases {
			t.Run("Should resolve "+testCase.name, func(t *testing.T) {
				t.Parallel()

				got, err := manager.Resolve(ctx, testCase.in)
				if err != nil {
					t.Fatalf("Resolve() error = %v", err)
				}
				if got.Profile.Name != testCase.want || got.Source != testCase.src {
					t.Fatalf("Resolve() = %#v, want name %q source %q", got, testCase.want, testCase.src)
				}
			})
		}
		if _, err := manager.Resolve(
			ctx,
			ResolveInput{Flag: "marketing", SessionProfileID: dev.ID, Lens: lens},
		); !errors.Is(
			err,
			ErrSessionConflict,
		) {
			t.Fatalf("Resolve(session conflict) error = %v, want ErrSessionConflict", err)
		}
		if _, err := manager.Resolve(ctx, ResolveInput{Flag: "missing", Lens: lens}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Resolve(missing flag) error = %v, want ErrNotFound", err)
		}
		if err := manager.PutSelection(
			ctx,
			Selection{Lens: SelectionLensGlobal, ProfileID: "@all"},
		); !errors.Is(
			err,
			ErrInvalidInput,
		) {
			t.Fatalf("PutSelection(@all) error = %v, want ErrInvalidInput", err)
		}
	})

	t.Run("Should ignore a stored workspace choice and refuse a new one", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		marketing, err := manager.Create(ctx, CreateInput{Name: "marketing"})
		if err != nil {
			t.Fatalf("Create(marketing) error = %v", err)
		}
		if _, err := database.DB().ExecContext(
			ctx,
			`INSERT INTO profile_selections (lens, workspace_id, profile_id, updated_at)
			 VALUES ('workspace', 'ws-1', ?, ?)`,
			marketing.ID,
			formatTimestamp(manager.now()),
		); err != nil {
			t.Fatalf("insert stored workspace choice error = %v", err)
		}
		if selections, err := manager.ListSelections(ctx); err != nil || len(selections) != 0 {
			t.Fatalf("ListSelections() = %#v, %v; want no choice", selections, err)
		}

		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLens("workspace"), WorkspaceID: "ws-1", ProfileID: marketing.ID,
		}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("PutSelection(workspace) error = %v, want ErrInvalidInput", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: marketing.ID,
		}); err != nil {
			t.Fatalf("PutSelection(global) error = %v", err)
		}
		selections, err := manager.ListSelections(ctx)
		if err != nil {
			t.Fatalf("ListSelections(after global write) error = %v", err)
		}
		if len(selections) != 1 || selections[0].Lens != SelectionLensGlobal ||
			selections[0].ProfileID != marketing.ID {
			t.Fatalf("ListSelections(after global write) = %#v, want only the Global choice", selections)
		}
	})

	t.Run("Should make pending and failed lifecycle owners unavailable until done", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		dev, err := manager.Create(ctx, CreateInput{Name: "dev"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		insertLifecycleOperation(ctx, t, database, "op_availability", dev.ID, "rename", "dev", "engineering", "failed")
		if _, err := manager.Resolve(
			ctx,
			ResolveInput{Flag: "dev", Lens: Lens{Kind: SelectionLensGlobal}},
		); !errors.Is(
			err,
			ErrUnavailable,
		) {
			t.Fatalf("Resolve(unavailable) error = %v, want ErrUnavailable", err)
		}
		if err := manager.PutSelection(
			ctx,
			Selection{Lens: SelectionLensGlobal, ProfileID: dev.ID},
		); !errors.Is(
			err,
			ErrUnavailable,
		) {
			t.Fatalf("PutSelection(unavailable) error = %v, want ErrUnavailable", err)
		}
		patch := IdentityPatch{Color: new("#527b67")}
		if _, err := manager.UpdateIdentity(ctx, dev.Name, patch); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("UpdateIdentity(unavailable) error = %v, want ErrUnavailable", err)
		}
		unchanged, err := getProfileByName(ctx, database.DB(), dev.Name)
		if err != nil {
			t.Fatalf("read reserved profile: %v", err)
		}
		if unchanged.Color != dev.Color {
			t.Fatalf("reserved profile color = %q, want unchanged %q", unchanged.Color, dev.Color)
		}
		resolver, err := workspacepkg.NewResolver(
			database,
			workspacepkg.WithHomePaths(manager.home),
			workspacepkg.WithProfileAvailabilityChecker(manager),
		)
		if err != nil {
			t.Fatalf("workspace.NewResolver() error = %v", err)
		}
		if _, err := resolver.ResolveForProfile(ctx, "missing-workspace", dev.Name); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("ResolveForProfile(unavailable) error = %v, want ErrUnavailable", err)
		}
		preStarter := providerpkg.NewPreStarter()
		preStarter.SetProfileAvailabilityChecker(manager)
		report := preStarter.PreStart(ctx, compozyconfig.ProviderConfig{}, &providerpkg.ProbeEnv{
			PreStartScope: providerpkg.PreStartScope{ProfileID: dev.ID},
		})
		if !errors.Is(report.Cause, ErrUnavailable) {
			t.Fatalf("PreStart(unavailable).Cause = %v, want ErrUnavailable", report.Cause)
		}
		if _, err := database.DB().
			ExecContext(ctx, `UPDATE profile_lifecycle_ops SET status = 'done', completed_at = ? WHERE id = ?`, formatTimestamp(time.Now()), "op_availability"); err != nil {
			t.Fatalf("complete lifecycle operation error = %v", err)
		}
		if _, err := manager.Resolve(
			ctx,
			ResolveInput{Flag: "dev", Lens: Lens{Kind: SelectionLensGlobal}},
		); err != nil {
			t.Fatalf("Resolve(done operation) error = %v", err)
		}
		updated, err := manager.UpdateIdentity(ctx, dev.Name, patch)
		if err != nil {
			t.Fatalf("UpdateIdentity(done operation) error = %v", err)
		}
		if updated.Color != *patch.Color {
			t.Fatalf("recovered profile color = %q, want %q", updated.Color, *patch.Color)
		}
	})
}

func TestManagerRecoveryAndReservation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, stepStatus string
		wantCalls        int
	}{
		{"Should recover pending User artifact deletion after the profile row is gone", "pending", 1},
		{"Should skip completed User artifact cleanup in an active recovery operation", "done", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager, db, home := newTestManager(t)
			artifactStore, err := tools.OpenFilesystemToolArtifactStore(t.Context(), home.ToolArtifactsDir,
				tools.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1024, MaxAge: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			profileID := strings.Repeat("T", 26)
			scope := workspaceaccess.ScopeTarget("", profileID)
			ref, err := artifactStore.Put(t.Context(), scope, []byte("interrupted deletion"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.stepStatus == "done" {
				if err := artifactStore.RemoveUserArtifacts(t.Context(), profileID); err != nil {
					t.Fatal(err)
				}
			}
			remover := &userArtifactRemovalProbe{store: artifactStore, fail: tc.stepStatus == "done"}
			manager.userArtifacts = remover
			insertLifecycleOperation(t.Context(), t, db, "op_artifacts", profileID, "delete", "gone", "", "applied")
			if _, err := db.DB().ExecContext(t.Context(),
				`INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at)
     VALUES ('op_artifacts', 0, ?, ?, ?)`, stepRemoveUserToolArtifacts, tc.stepStatus, formatTimestamp(time.Now())); err != nil {
				t.Fatal(err)
			}
			if err := manager.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if remover.calls != tc.wantCalls {
				t.Fatalf("recovery cleanup calls = %d, want %d", remover.calls, tc.wantCalls)
			}
			var status string
			if err := db.ReadDB().
				QueryRowContext(t.Context(), `SELECT status FROM profile_lifecycle_ops WHERE id = 'op_artifacts'`).
				Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status != opStatusDone {
				t.Fatalf("recovered operation status = %q", status)
			}
			if err := manager.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if remover.calls != tc.wantCalls {
				t.Fatalf("repeated recovery cleanup calls = %d, want %d", remover.calls, tc.wantCalls)
			}
			if _, err := artifactStore.ReadPage(
				t.Context(),
				scope,
				ref.URI,
				0,
				0,
			); !errors.Is(
				err,
				tools.ErrToolArtifactNotFound,
			) {
				t.Fatalf("recovered artifact error = %v", err)
			}
		})
	}

	t.Run("Should retry User artifact cleanup and preserve other owners during profile deletion", func(t *testing.T) {
		t.Parallel()
		manager, db, home := newTestManager(t)
		artifactStore, err := tools.OpenFilesystemToolArtifactStore(t.Context(), home.ToolArtifactsDir,
			tools.ToolArtifactRetention{MaxCount: 10, MaxBytes: 1024, MaxAge: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		remover := &userArtifactRemovalProbe{store: artifactStore, fail: true}
		manager.userArtifacts = remover
		journal := &userJournalRemovalProbe{}
		manager.userJournal = journal
		profile, err := manager.Create(t.Context(), CreateInput{Name: "artifact-owner"})
		if err != nil {
			t.Fatal(err)
		}
		owners := []workspaceaccess.TargetRef{
			workspaceaccess.ScopeTarget("", profile.ID),
			workspaceaccess.ScopeTarget("", "other-profile"),
			workspaceaccess.ScopeTarget("workspace-a", profile.ID),
		}
		refs := make([]tools.ArtifactRef, len(owners))
		for i, owner := range owners {
			refs[i], err = artifactStore.Put(t.Context(), owner, []byte(fmt.Sprintf("artifact-%d", i)))
			if err != nil {
				t.Fatal(err)
			}
		}
		plan, err := manager.PrepareDelete(t.Context(), profile.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(t.Context(), profile.Name, plan.Revision); err == nil {
			t.Fatal("profile deletion must retain a retryable cleanup failure")
		}
		var opID, status string
		if err := db.ReadDB().QueryRowContext(t.Context(),
			`SELECT id, status FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'delete'`, profile.ID).
			Scan(&opID, &status); err != nil {
			t.Fatal(err)
		}
		if status != opStatusFailed {
			t.Fatalf("delete status = %q, want failed", status)
		}
		if _, err := artifactStore.ReadPage(t.Context(), owners[0], refs[0].URI, 0, 0); err != nil {
			t.Fatal(err)
		}
		var completed int
		if err := db.ReadDB().QueryRowContext(t.Context(),
			`SELECT count(*) FROM profile_lifecycle_op_steps WHERE op_id = ? AND seq < 4 AND status = 'done'`, opID).
			Scan(&completed); err != nil {
			t.Fatal(err)
		}
		if completed != 4 || journal.calls != 1 {
			t.Fatalf("completed earlier steps = %d, journal calls = %d", completed, journal.calls)
		}
		remover.fail = false
		retried, err := manager.RetryOp(t.Context(), opID)
		if err != nil {
			t.Fatal(err)
		}
		if retried.Status != opStatusDone || remover.calls != 2 || journal.calls != 1 {
			t.Fatalf(
				"retry status = %q, artifact calls = %d, journal calls = %d",
				retried.Status,
				remover.calls,
				journal.calls,
			)
		}
		if err := manager.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := manager.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := artifactStore.ReadPage(
			t.Context(),
			owners[0],
			refs[0].URI,
			0,
			0,
		); !errors.Is(
			err,
			tools.ErrToolArtifactNotFound,
		) {
			t.Fatalf("deleted profile artifact error = %v", err)
		}
		for i := 1; i < len(owners); i++ {
			if _, err := artifactStore.ReadPage(t.Context(), owners[i], refs[i].URI, 0, 0); err != nil {
				t.Fatalf("foreign artifact removed: %v", err)
			}
		}
		if remover.calls != 2 || journal.calls != 1 {
			t.Fatalf("cleanup calls = %d, want failure then one successful retry", remover.calls)
		}
	})

	t.Run("Should accept new telemetry but reject changed files after the delete preview", func(t *testing.T) {
		t.Parallel()
		manager, db, _ := newTestManager(t)
		ctx := t.Context()
		profile, err := manager.Create(ctx, CreateInput{Name: "telemetry-race"})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareDelete(ctx, profile.Name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.WriteEventSummary(ctx, store.EventSummary{
			ID: "after-preview", ProfileID: profile.ID, Type: "settings.changed", Timestamp: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		updated, err := manager.PrepareDelete(ctx, profile.Name)
		if err != nil || updated.Removed.EventSummaries != plan.Removed.EventSummaries+1 ||
			updated.Revision != plan.Revision {
			t.Fatalf("telemetry changed the plan revision: plan = %+v, updated = %+v, err = %v", plan, updated, err)
		}
		dir := filepath.Join(manager.profileDir(profile.Name), "agents")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "new.md"), []byte("agent"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, profile.Name, plan.Revision); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("delete after file change = %v", err)
		}
		current, err := manager.PrepareDelete(ctx, profile.Name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.WriteEventSummary(ctx, store.EventSummary{
			ID: "after-final-preview", ProfileID: profile.ID, Type: "settings.changed", Timestamp: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		result, err := manager.Delete(ctx, profile.Name, current.Revision)
		if err != nil || result.Removed.EventSummaries != current.Removed.EventSummaries+1 {
			t.Fatalf("delete = %+v, err = %v", result, err)
		}
	})
	t.Run("Should retry telemetry removal before completing profile deletion", func(t *testing.T) {
		t.Parallel()
		manager, db, home := newTestManager(t)
		ctx := t.Context()
		profile, err := manager.Create(ctx, CreateInput{Name: "telemetry-owner"})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.WriteEventSummary(ctx, store.EventSummary{
			ID: "profile-telemetry", ProfileID: profile.ID, Type: "settings.changed", Timestamp: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		telemetry, err := store.OpenSQLiteDatabase(ctx, telemetrydb.Path(home.DatabaseFile), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := telemetry.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := telemetry.ExecContext(ctx, `CREATE TRIGGER fail_profile_purge
			BEFORE DELETE ON event_summaries BEGIN SELECT RAISE(ABORT, 'purge failed'); END`); err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareDelete(ctx, profile.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(ctx, profile.Name, plan.Revision); err == nil {
			t.Fatal("expected telemetry removal failure")
		}
		var opID, status string
		if err := db.ReadDB().QueryRowContext(ctx,
			`SELECT id, status FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'delete'`,
			profile.ID).Scan(&opID, &status); err != nil {
			t.Fatal(err)
		}
		if status != opStatusFailed {
			t.Fatalf("delete status = %q, want retryable failure", status)
		}
		var visible int
		if err := db.ReadDB().QueryRowContext(ctx,
			`SELECT count(*) FROM event_summaries WHERE profile_id = ?`, profile.ID).Scan(&visible); err != nil {
			t.Fatal(err)
		}
		if visible != 0 {
			t.Fatalf("deleted profile exposes %d summaries", visible)
		}
		if _, err := telemetry.ExecContext(ctx, "DROP TRIGGER fail_profile_purge"); err != nil {
			t.Fatal(err)
		}
		op, err := manager.RetryOp(ctx, opID)
		if err != nil {
			t.Fatal(err)
		}
		if op.Status != opStatusDone {
			t.Fatalf("retried delete status = %q, want done", op.Status)
		}
		var remaining int
		if err := telemetry.QueryRowContext(ctx,
			`SELECT count(*) FROM event_summaries WHERE profile_id = ?`, profile.ID).Scan(&remaining); err != nil {
			t.Fatal(err)
		}
		if remaining != 0 {
			t.Fatalf("completed delete retained %d summaries", remaining)
		}
		if err := manager.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should retry the journal removal before completing profile deletion", func(t *testing.T) {
		t.Parallel()
		manager, db, _ := newTestManager(t)
		remover := &userJournalRemovalProbe{fail: true}
		manager.userJournal = remover
		profile, err := manager.Create(t.Context(), CreateInput{Name: "journal-owner"})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareDelete(t.Context(), profile.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Delete(t.Context(), profile.Name, plan.Revision); err == nil {
			t.Fatal("expected journal removal failure")
		}
		remover.fail = false
		var opID string
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'delete'", profile.ID).
			Scan(&opID); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.RetryOp(t.Context(), opID); err != nil {
			t.Fatal(err)
		}
		if err := manager.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := manager.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if remover.calls != 2 || remover.profileID != profile.ID {
			t.Fatalf("removal = %+v", remover)
		}
		var pending int
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM profile_lifecycle_op_steps WHERE action = 'remove_user_journal' AND status != 'done'").
			Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if pending != 0 {
			t.Fatalf("pending journal steps: %d", pending)
		}
	})

	t.Run("Should resume a delete that still owes its desktop purge", func(t *testing.T) {
		t.Parallel()

		desktops := &fakeDesktopPartitions{byProfile: map[string]int{}}
		manager, database, home := newTestManagerWithDesktops(t, desktops)
		ctx := testutil.Context(t)
		profileID := strings.Repeat("D", 26)
		desktops.byProfile[profileID] = 2
		now := formatTimestamp(time.Now())
		// The catalog row is already gone: this is the crash window between a delete's
		// apply commit and its forward-only finalize, which boot has to close.
		insertLifecycleOperation(ctx, t, database, "op_delete", profileID, "delete", "doomed", "", "applied")
		path := filepath.Join(home.ProfilesDir, "doomed")
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("seed profile directory error = %v", err)
		}
		if _, err := database.DB().
			ExecContext(ctx, `INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, path_old, status, updated_at) VALUES ('op_delete', 0, 'remove_profile', ?, 'pending', ?)`, path, now); err != nil {
			t.Fatalf("insert remove_profile step error = %v", err)
		}
		if _, err := database.DB().
			ExecContext(ctx, `INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, status, updated_at) VALUES ('op_delete', 1, 'remove_desktop_partitions', 'pending', ?)`, now); err != nil {
			t.Fatalf("insert remove_desktop_partitions step error = %v", err)
		}

		if err := manager.Recover(ctx); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}
		if err := manager.Recover(ctx); err != nil {
			t.Fatalf("Recover(idempotent) error = %v", err)
		}

		if !slices.Contains(desktops.purged, profileID) {
			t.Fatalf("purged desktop partitions = %v, want profile %q", desktops.purged, profileID)
		}
		if remaining := desktops.byProfile[profileID]; remaining != 0 {
			t.Fatalf("desktop partitions after recovery = %d, want 0", remaining)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("recovered profile directory error = %v, want not exist", err)
		}
		var status string
		if err := database.DB().
			QueryRowContext(ctx, `SELECT status FROM profile_lifecycle_ops WHERE id = 'op_delete'`).
			Scan(&status); err != nil {
			t.Fatalf("read delete recovery status error = %v", err)
		}
		if status != opStatusDone {
			t.Fatalf("delete recovery status = %q, want %q", status, opStatusDone)
		}
	})

	t.Run("Should converge an applied filesystem step exactly once", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
		ctx := testutil.Context(t)
		profileID := strings.Repeat("R", 26)
		now := formatTimestamp(time.Now())
		if _, err := database.DB().
			ExecContext(ctx, `INSERT INTO profiles (id, name, color, icon, state, created_at) VALUES (?, 'recovered', '#8e8eb5', 'circle', 'active', ?)`, profileID, now); err != nil {
			t.Fatalf("insert recovery profile error = %v", err)
		}
		insertLifecycleOperation(ctx, t, database, "op_recovery", profileID, "create", "", "recovered", "applied")
		path := filepath.Join(home.ProfilesDir, "recovered")
		if _, err := database.DB().
			ExecContext(ctx, `INSERT INTO profile_lifecycle_op_steps (op_id, seq, action, path_new, status, updated_at) VALUES ('op_recovery', 0, 'mkdir_profile', ?, 'pending', ?)`, path, now); err != nil {
			t.Fatalf("insert recovery step error = %v", err)
		}
		if err := manager.Recover(ctx); err != nil {
			t.Fatalf("Recover() error = %v", err)
		}
		if err := manager.Recover(ctx); err != nil {
			t.Fatalf("Recover(idempotent) error = %v", err)
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Fatalf("recovered path stat = %#v, %v", info, err)
		}
		var status string
		if err := database.DB().
			QueryRowContext(ctx, `SELECT status FROM profile_lifecycle_ops WHERE id = 'op_recovery'`).
			Scan(&status); err != nil {
			t.Fatalf("read recovery status error = %v", err)
		}
		if status != opStatusDone {
			t.Fatalf("recovery status = %q, want %q", status, opStatusDone)
		}
	})

	t.Run(
		"Should recover declared defaults from the journal and retain setup requirements [IT-085]",
		func(t *testing.T) {
			t.Parallel()

			manager, database, home := newTestManager(t)
			ctx := testutil.Context(t)
			const (
				profileID = "01JPROFILEGROWTH0000000000"
				opID      = "op_declared_seed"
			)
			now := formatTimestamp(time.Now())
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO profiles (
			id, name, color, icon, state, created_at
		) VALUES (?, 'growth', '#5fbf85', 'chart-line', 'active', ?)`, profileID, now); err != nil {
				t.Fatalf("insert declared recovery profile error = %v", err)
			}
			insertLifecycleOperation(ctx, t, database, opID, profileID, "create", "", "growth", opStatusApplied)
			accepted := DeclaredSeed{
				Color: "#5fbf85", Icon: "chart-line",
				Defaults:       PersonaDefaults{Agent: "growth-analyst"},
				CredentialAsks: []CredentialAsk{{Provider: "openai", Slot: "api_key"}},
			}
			encoded, err := json.Marshal(accepted)
			if err != nil {
				t.Fatalf("json.Marshal(accepted seed) error = %v", err)
			}
			digest, err := fingerprint(json.RawMessage(encoded))
			if err != nil {
				t.Fatalf("fingerprint(accepted seed) error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO profile_lifecycle_op_seed (
			op_id, color, icon, default_agent, declaration_digest
		) VALUES (?, ?, ?, ?, ?)`, opID, accepted.Color, accepted.Icon, accepted.Defaults.Agent, digest); err != nil {
				t.Fatalf("insert declared seed snapshot error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO profile_lifecycle_op_credential_asks (
			op_id, provider, slot
		) VALUES (?, 'openai', 'api_key')`, opID); err != nil {
				t.Fatalf("insert declared credential ask error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO profile_credential_requirements (
			profile_id, provider, slot, source_extension, declaration_digest, created_at
		) VALUES (?, 'openai', 'api_key', 'growth-kit', ?, ?)`, profileID, digest, now); err != nil {
				t.Fatalf("insert durable credential requirement error = %v", err)
			}
			profilePath := filepath.Join(home.ProfilesDir, "growth")
			if err := os.MkdirAll(profilePath, 0o700); err != nil {
				t.Fatalf("MkdirAll(profile path) error = %v", err)
			}
			if _, err := database.DB().ExecContext(ctx, `INSERT INTO profile_lifecycle_op_steps
			(op_id, seq, action, path_new, status, updated_at) VALUES
			(?, 0, 'mkdir_profile', ?, 'done', ?),
			(?, 1, 'write_declared_seed', ?, 'pending', ?)`,
				opID, profilePath, now, opID, profilePath, now,
			); err != nil {
				t.Fatalf("insert declared recovery steps error = %v", err)
			}

			accepted.Defaults.Agent = "mutated-after-crash"
			if err := manager.Recover(ctx); err != nil {
				t.Fatalf("Recover(declared seed) error = %v", err)
			}
			effective, err := compozyconfig.LoadForHome(home, compozyconfig.WithProfile("growth"))
			if err != nil {
				t.Fatalf("LoadForHome(growth) error = %v", err)
			}
			if effective.Defaults.Agent != "growth-analyst" {
				t.Fatalf("recovered defaults.agent = %q, want journaled value", effective.Defaults.Agent)
			}
			var storedDigest string
			if err := database.DB().QueryRowContext(
				ctx, `SELECT declaration_digest FROM profile_lifecycle_op_seed WHERE op_id = ?`, opID,
			).Scan(&storedDigest); err != nil {
				t.Fatalf("read declaration digest error = %v", err)
			}
			if storedDigest != digest {
				t.Fatalf("declaration digest = %q, want %q", storedDigest, digest)
			}

			insertLifecycleOperation(
				ctx,
				t,
				database,
				"op_z_retained",
				profileID,
				"archive",
				"growth",
				"growth",
				opStatusDone,
			)
			if err := manager.pruneDoneOperations(ctx, 1); err != nil {
				t.Fatalf("pruneDoneOperations() error = %v", err)
			}
			var opCount, requirementCount int
			if err := database.DB().QueryRowContext(
				ctx, `SELECT COUNT(*) FROM profile_lifecycle_ops WHERE id = ?`, opID,
			).Scan(&opCount); err != nil {
				t.Fatalf("count pruned operation error = %v", err)
			}
			if err := database.DB().QueryRowContext(
				ctx, `SELECT COUNT(*) FROM profile_credential_requirements WHERE profile_id = ?`, profileID,
			).Scan(&requirementCount); err != nil {
				t.Fatalf("count retained requirements error = %v", err)
			}
			if opCount != 0 || requirementCount != 1 {
				t.Fatalf("retention counts operation=%d requirement=%d, want 0/1", opCount, requirementCount)
			}
		},
	)

	t.Run("Should allow exactly one concurrent creator for a name", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
		ctx := testutil.Context(t)
		start := make(chan struct{})
		errs := make([]error, 2)
		var wait sync.WaitGroup
		wait.Add(2)
		for index := range errs {
			go func() {
				defer wait.Done()
				<-start
				_, errs[index] = manager.Create(ctx, CreateInput{Name: "racing"})
			}()
		}
		close(start)
		wait.Wait()
		successes, conflicts := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrNameTaken):
				conflicts++
			default:
				t.Fatalf("Create(racing) error = %v", err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("concurrent creates successes=%d conflicts=%d, want 1/1", successes, conflicts)
		}
	})
}

func newTestManager(t *testing.T) (*Manager, *globaldb.GlobalDB, compozyconfig.HomePaths) {
	return newTestManagerWithOptions(t)
}

func newTestManagerWithDesktops(
	t *testing.T,
	desktops DesktopPartitionCatalog,
) (*Manager, *globaldb.GlobalDB, compozyconfig.HomePaths) {
	return newTestManagerWithOptions(t, WithDesktopPartitionCatalog(desktops))
}

func newTestManagerWithOptions(
	t *testing.T,
	options ...Option,
) (*Manager, *globaldb.GlobalDB, compozyconfig.HomePaths) {
	t.Helper()

	home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := profileTestStoreSeed.Clone(home.DatabaseFile); err != nil {
		t.Fatalf("Clone(store seed) error = %v", err)
	}
	database, err := globaldb.OpenGlobalDB(testutil.Context(t), home.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	managerOptions := []Option{WithStore(database), WithHomePaths(home)}
	managerOptions = append(managerOptions, options...)
	manager, err := NewManager(managerOptions...)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	return manager, database, home
}

// fakeDesktopPartitions stands in for the daemon's per-profile window managers.
// Desktops live in the client-state store rather than the catalog database, so the
// domain reaches them through this seam: the count feeds the delete preview and the
// purge is the journaled finalize step.
type fakeDesktopPartitions struct {
	mu        sync.Mutex
	byProfile map[string]int
	purged    []string
}

func (f *fakeDesktopPartitions) CountDesktopPartitions(_ context.Context, profileID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byProfile[profileID], nil
}

func (f *fakeDesktopPartitions) PurgeDesktopPartitions(_ context.Context, profileID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.byProfile, profileID)
	f.purged = append(f.purged, profileID)
	return nil
}

// recordingEventRecorder captures emitted lifecycle events so tests can assert
// the event payload handed to the recorder seam.
type recordingEventRecorder struct {
	mu     sync.Mutex
	events []Event
}

func (r *recordingEventRecorder) RecordProfileEvent(event Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recordingEventRecorder) names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := make([]string, 0, len(r.events))
	for _, event := range r.events {
		names = append(names, event.Name)
	}
	return names
}

func (r *recordingEventRecorder) find(name string) (Event, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, event := range r.events {
		if event.Name == name {
			return event, true
		}
	}
	return Event{}, false
}

func newTestManagerWithRecorder(t *testing.T, recorder EventRecorder) *Manager {
	manager, _, _ := newTestManagerWithOptions(t, WithEventRecorder(recorder))
	return manager
}

func insertLifecycleOperation(
	ctx context.Context,
	t *testing.T,
	database *globaldb.GlobalDB,
	opID, profileID, kind, oldName, newName, status string,
) {
	t.Helper()

	now := formatTimestamp(time.Now())
	completedAt := any(nil)
	if status == opStatusDone {
		completedAt = now
	}
	if _, err := database.DB().ExecContext(ctx, `
		INSERT INTO profile_lifecycle_ops
		(id, kind, profile_id, old_name, new_name, plan_revision, status, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), 'test-revision', ?, ?, ?, ?)`,
		opID, kind, profileID, oldName, newName, status, now, now, completedAt,
	); err != nil {
		t.Fatalf("insert lifecycle operation %q error = %v", opID, err)
	}
}

type userJournalRemovalProbe struct {
	fail      bool
	calls     int
	profileID string
}

func (p *userJournalRemovalProbe) RemoveUserJournal(_ context.Context, profileID string) error {
	p.calls++
	p.profileID = profileID
	if p.fail {
		return errors.New("journal unavailable")
	}
	return nil
}

type userArtifactRemovalProbe struct {
	store *tools.FilesystemToolArtifactStore
	fail  bool
	calls int
}

func (p *userArtifactRemovalProbe) RemoveUserArtifacts(ctx context.Context, profileID string) error {
	p.calls++
	if p.fail {
		return errors.New("artifact storage unavailable")
	}
	return p.store.RemoveUserArtifacts(ctx, profileID)
}

func TestManagerLoopExecutionArchiveAndCounts(t *testing.T) {
	t.Parallel()

	t.Run("Should count loop runs and executions and freeze queued executions via profile state", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "loops"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		const ts = "2026-11-02T10:00:00Z"
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json)
			VALUES ('lr-profile-1', ?, '', 'nightly', 'running', ?, '{}')`,
			created.ID, ts,
		); err != nil {
			t.Fatalf("insert loop_runs error = %v", err)
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO loop_executions
			(id, profile_id, workspace_id, loop_run_id, kind, generation, node_id, item_index, cell_epoch,
			 status, origin_kind, origin_ref, queued_at)
			VALUES ('exec-queued', ?, '', 'lr-profile-1', 'worker', 1, 'build', 0, 1,
			 'queued', 'daemon', 'loop', ?)`,
			created.ID, ts,
		); err != nil {
			t.Fatalf("insert queued loop_execution error = %v", err)
		}

		detail, err := manager.GetWithCounts(ctx, "loops")
		if err != nil {
			t.Fatalf("GetWithCounts() error = %v", err)
		}
		if detail.WorkItems != 2 {
			t.Fatalf("GetWithCounts().WorkItems = %d, want 2 (loop_run + loop_execution)", detail.WorkItems)
		}

		archivePlan, err := manager.PrepareArchive(ctx, "loops")
		if err != nil {
			t.Fatalf("PrepareArchive() error = %v", err)
		}
		if archivePlan.LeasedRuns != 0 || archivePlan.QueuedRunsToFreeze != 1 {
			t.Fatalf("PrepareArchive() = %+v, want leased=0 queued=1", archivePlan)
		}

		archived, err := manager.Archive(ctx, "loops", archivePlan.Revision)
		if err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		if archived.FrozenQueuedRuns != 1 {
			t.Fatalf("Archive().FrozenQueuedRuns = %d, want 1", archived.FrozenQueuedRuns)
		}
		var execStatus string
		if err := database.DB().QueryRowContext(
			ctx, `SELECT status FROM loop_executions WHERE id = 'exec-queued'`,
		).Scan(&execStatus); err != nil {
			t.Fatalf("read queued execution status error = %v", err)
		}
		if execStatus != "queued" {
			t.Fatalf("execution status after archive = %q, want queued", execStatus)
		}

		if _, err := manager.Unarchive(ctx, "loops"); err != nil {
			t.Fatalf("Unarchive() error = %v", err)
		}
		var coordinators int
		if err := database.DB().QueryRowContext(ctx, `
			SELECT COUNT(*) FROM loop_executions WHERE loop_run_id = 'lr-profile-1'
			AND kind = 'coordinator' AND status = 'queued'`).Scan(&coordinators); err != nil || coordinators != 1 {
			t.Fatalf("queued coordinators after unarchive = %d, %v, want one before restart", coordinators, err)
		}
	})

	t.Run("Should keep the committed activation and retry failed Loop recovery once per run", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		manager, database, _ := newTestManagerWithOptions(t, WithLogger(logger))
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "retry-loops"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json)
			VALUES ('lr-retry', ?, '', 'daily', 'running', '2026-11-02T10:00:00Z', '{}')`, created.ID,
		); err != nil {
			t.Fatal(err)
		}
		plan, err := manager.PrepareArchive(ctx, created.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.Archive(ctx, created.Name, plan.Revision); err != nil {
			t.Fatal(err)
		}
		// Fail the entire recovery transaction. An ABORT would only reject one candidate.
		if _, err := database.DB().ExecContext(ctx, `
			CREATE TRIGGER fail_recovery BEFORE INSERT ON loop_executions
			WHEN NEW.loop_run_id = 'lr-retry' BEGIN SELECT RAISE(ROLLBACK, 'recovery unavailable'); END`); err != nil {
			t.Fatal(err)
		}
		result, err := manager.Unarchive(ctx, created.Name)
		if err != nil || result.Profile.State != StateActive || result.Profile.ID != created.ID {
			t.Fatalf("Unarchive() = %+v, %v, want the active profile", result, err)
		}
		if !strings.Contains(logs.String(), "recovery unavailable") || !strings.Contains(logs.String(), created.ID) {
			t.Fatalf("missing recovery warning for the active profile in %s", logs.String())
		}
		if _, err := database.DB().ExecContext(ctx, "DROP TRIGGER fail_recovery"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := manager.Unarchive(ctx, created.Name); err != nil {
				t.Fatal(err)
			}
		}
		var activations, coordinators int
		if err := database.DB().QueryRowContext(ctx, `
			SELECT (SELECT COUNT(*) FROM profile_lifecycle_ops WHERE profile_id = ? AND kind = 'unarchive' AND status = 'done'),
			       (SELECT COUNT(*) FROM loop_executions WHERE loop_run_id = 'lr-retry' AND kind = 'coordinator')`,
			created.ID,
		).Scan(&activations, &coordinators); err != nil || activations != 1 || coordinators != 1 {
			t.Fatalf("unarchives = %d, coordinators = %d, error = %v, want one of each", activations, coordinators, err)
		}
	})

	t.Run("Should block archiving while a loop execution holds an active lease", func(t *testing.T) {
		t.Parallel()

		manager, database, _ := newTestManager(t)
		ctx := testutil.Context(t)
		created, err := manager.Create(ctx, CreateInput{Name: "leased"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		const ts = "2026-11-02T10:00:00Z"
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json)
			VALUES ('lr-profile-leased', ?, '', 'nightly', 'running', ?, '{}')`,
			created.ID, ts,
		); err != nil {
			t.Fatalf("insert loop_runs error = %v", err)
		}
		if _, err := database.DB().ExecContext(ctx, `
			INSERT INTO loop_executions
			(id, profile_id, workspace_id, loop_run_id, kind, status, origin_kind, origin_ref, queued_at)
			VALUES ('exec-running', ?, '', 'lr-profile-leased', 'coordinator', 'running', 'daemon', 'loop', ?)`,
			created.ID, ts,
		); err != nil {
			t.Fatalf("insert running loop_execution error = %v", err)
		}

		plan, err := manager.PrepareArchive(ctx, "leased")
		if err != nil {
			t.Fatalf("PrepareArchive() error = %v", err)
		}
		if plan.LeasedRuns != 1 {
			t.Fatalf("PrepareArchive().LeasedRuns = %d, want 1", plan.LeasedRuns)
		}
		if _, err := manager.Archive(ctx, "leased", plan.Revision); !errors.Is(err, ErrOwnsWork) {
			t.Fatalf("Archive(leased) error = %v, want ErrOwnsWork", err)
		}
	})
}

func TestSessionLabelProfileRemoval(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should invalidate a deletion plan on rename and remove only the selected profile catalog",
		func(t *testing.T) {
			t.Parallel()
			m, db, _ := newTestManager(t)
			ctx := t.Context()
			p, err := m.Create(ctx, CreateInput{Name: "label-owner"})
			if err != nil {
				t.Fatal(err)
			}
			create := store.SessionLabelEdit{Op: "create_label", ExpectedRevision: "c0", Name: new("Release")}
			original, err := db.EditLabelCatalog(ctx, store.DefaultProfileID, create)
			if err != nil {
				t.Fatal(err)
			}
			other, err := db.EditLabelCatalog(ctx, p.ID, create)
			if err != nil || other.Label.ID == original.Label.ID {
				t.Fatalf("other %+v %v", other, err)
			}
			plan, err := m.PrepareDelete(ctx, p.Name)
			if err != nil || plan.Removed.SessionLabels != 1 {
				t.Fatalf("plan %+v %v", plan, err)
			}
			if _, err := db.EditLabelCatalog(
				ctx,
				p.ID,
				store.SessionLabelEdit{
					Op:               "update_label",
					ExpectedRevision: other.Revision,
					LabelID:          other.Label.ID,
					Name:             new("Shipping"),
				},
			); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Delete(ctx, p.Name, plan.Revision); err == nil {
				t.Fatal("stale deletion succeeded")
			}
			current, err := m.PrepareDelete(ctx, p.Name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Delete(ctx, p.Name, current.Revision); err != nil {
				t.Fatal(err)
			}
			var remaining int
			if err := db.DB().
				QueryRowContext(ctx, "SELECT COUNT(*) FROM session_labels WHERE profile_id=?", p.ID).
				Scan(&remaining); err != nil ||
				remaining != 0 {
				t.Fatalf("orphan labels %d %v", remaining, err)
			}
			catalog, err := db.ReadLabelCatalog(ctx, store.DefaultProfileID, false, 0, "")
			if err != nil || len(catalog.Labels) != 1 || catalog.Labels[0].ID != original.Label.ID {
				t.Fatalf("surviving catalog %+v %v", catalog, err)
			}
		},
	)
}
