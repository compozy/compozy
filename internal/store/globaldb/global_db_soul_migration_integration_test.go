//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestAuthoringProfileMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve authoring bodies and references across profile ownership migration", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00172_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		statements := []string{
			`INSERT INTO profiles (id,name,color,icon,created_at) VALUES ('11111111111111111111111111','marketing','blue','briefcase','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_soul_revisions (id,workspace_id,agent_name,source_path,action,body,created_at) VALUES ('old-marketing','','coder','.compozy/profiles/marketing/agents/coder/SOUL.md','put','Marketing body','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_soul_snapshots (id,workspace_id,agent_name,source_path,digest,body,created_at) VALUES ('old-soul','','coder','agents/coder/SOUL.md','soul-digest','Soul body','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_soul_revisions (id,workspace_id,agent_name,source_path,action,new_digest,body,created_at) VALUES ('old-soul-revision','','coder','agents/coder/SOUL.md','put','soul-digest','Soul body','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_heartbeat_snapshots (id,workspace_id,agent_name,source_path,digest,config_digest,body,frontmatter_json,resolved_json,diagnostics_json,created_at) VALUES ('old-heartbeat','','coder','agents/coder/HEARTBEAT.md','heartbeat-digest','config-digest','Heartbeat body','{}','{}','[]','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_heartbeat_revisions (id,workspace_id,agent_name,source_path,operation,new_digest,new_snapshot_id,body,actor_kind,actor_id,created_at) VALUES ('old-heartbeat-revision','','coder','agents/coder/HEARTBEAT.md','write','heartbeat-digest','old-heartbeat','Heartbeat body','user','operator','2026-11-01T00:00:00Z')`,
		}
		for _, statement := range statements {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range []struct{ table, id, body string }{
				{"agent_soul_snapshots", "old-soul", "Soul body"},
				{"agent_soul_revisions", "old-soul-revision", "Soul body"},
				{"agent_heartbeat_snapshots", "old-heartbeat", "Heartbeat body"},
				{"agent_heartbeat_revisions", "old-heartbeat-revision", "Heartbeat body"},
			} {
				var profile, body string
				if err := upgraded.DB().
					QueryRowContext(ctx, "SELECT profile_id,body FROM "+row.table+" WHERE id=?", row.id).
					Scan(&profile, &body); err != nil {
					t.Fatal(err)
				}
				if profile != store.DefaultProfileID || body != row.body {
					t.Fatalf("preserved %s: profile=%q body=%q", row.id, profile, body)
				}
			}
			var namedProfile, namedBody string
			if err := upgraded.DB().
				QueryRowContext(ctx, "SELECT profile_id,body FROM agent_soul_revisions WHERE id='old-marketing'").
				Scan(&namedProfile, &namedBody); err != nil {
				t.Fatal(err)
			}
			if namedProfile != "11111111111111111111111111" || namedBody != "Marketing body" {
				t.Fatalf("named profile history=%q body=%q", namedProfile, namedBody)
			}
			var snapshot string
			if err := upgraded.DB().
				QueryRowContext(ctx, "SELECT new_snapshot_id FROM agent_heartbeat_revisions WHERE id='old-heartbeat-revision'").
				Scan(&snapshot); err != nil {
				t.Fatal(err)
			}
			if snapshot != "old-heartbeat" {
				t.Fatalf("snapshot reference = %q", snapshot)
			}
			status, err := store.Status(ctx, upgraded.DB(), MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}
