//go:build integration

package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

func TestSkillReviewRepoMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should migrate every review losslessly and keep legacy rows approvable [IT-012 IT-003]", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00220_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		_, seedErr := prefix.ExecContext(ctx, `INSERT INTO agent_skill_reviews
 (id,instance_id,profile_id,workspace_id,agent_name,skill_name,digest,state,draft_path,source_session_id,decided_by,created_at,decided_at)
 VALUES
 ('skr-pending','inst','prof','ws','coder','pending-skill','sha256:p','pending','/drafts/p','sess-p','','2026-11-01T00:00:00Z',NULL),
 ('skr-approved','inst','prof','ws','coder','approved-skill','sha256:a','approved','/drafts/a',NULL,'operator:prof','2026-11-01T00:01:00Z','2026-11-02T00:00:00Z'),
 ('skr-rejected','inst','prof','','coder','rejected-skill','sha256:r','rejected','/drafts/r','sess-r','operator:prof','2026-11-01T00:02:00Z','2026-11-02T00:01:00Z')`)
		if seedErr == nil {
			// The prefix already records telemetry relocation; seed its required destination exactly as the
			// other post-relocation migration fixtures do.
			seedErr = bindGlobalMigrationFixtureTelemetry(ctx, prefix, path)
		}
		if err := errors.Join(seedErr, prefix.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// t.Context is already canceled when cleanups run.
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		rows, err := upgraded.DB().
			QueryContext(ctx, `SELECT id,instance_id,profile_id,workspace_id,agent_name,skill_name,
 digest,state,draft_path,COALESCE(source_session_id,''),decided_by,created_at,COALESCE(decided_at,''),kind,decided_via,
 lesson,evidence_session_ids,base_digest FROM agent_skill_reviews ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var cols [18]string
			dest := make([]any, len(cols))
			for i := range cols {
				dest[i] = &cols[i]
			}
			if err := rows.Scan(dest...); err != nil {
				t.Fatal(err)
			}
			got = append(got, strings.Join(cols[:], "|"))
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"skr-approved|inst|prof|ws|coder|approved-skill|sha256:a|approved|/drafts/a||operator:prof|" +
				"2026-11-01T00:01:00Z|2026-11-02T00:00:00Z|new|operator|{}|[]|",
			"skr-pending|inst|prof|ws|coder|pending-skill|sha256:p|pending|/drafts/p|sess-p||" +
				"2026-11-01T00:00:00Z||new||{}|[]|",
			"skr-rejected|inst|prof||coder|rejected-skill|sha256:r|rejected|/drafts/r|sess-r|operator:prof|" +
				"2026-11-01T00:02:00Z|2026-11-02T00:01:00Z|new|operator|{}|[]|",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("migrated rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		repo := upgraded.SkillReviews()
		legacy, err := repo.GetReview(ctx, "skr-pending")
		if err != nil || legacy.Kind != agentinstance.SkillProposalNew || legacy.Lesson.Recorded() ||
			len(legacy.EvidenceSessionIDs) != 0 {
			t.Fatalf("legacy review = %+v, %v", legacy, err)
		}
		marker := agentinstance.SkillInstallMarker{
			ReviewID: "skr-pending", DecidedVia: "operator", DecidedBy: "operator:prof", InstalledDigest: "sha256:t",
		}
		if err := repo.ProjectApproval(ctx, marker, "sha256:t", nil, time.Now()); err != nil {
			t.Fatalf("approve legacy review: %v", err)
		}
		approved, err := repo.GetReview(ctx, "skr-pending")
		if err != nil || approved.State != "approved" || approved.DecidedVia != "operator" {
			t.Fatalf("approved legacy review = %+v, %v", approved, err)
		}
	})
}

func TestSkillReviewRepoAutoApproveMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should read instances created before the auto-approve migration as off [IT-005]", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00234_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		const columns = `id,profile_id,agent_name,workspace_id,state,pause_reason,grant_ceiling,permission_ceiling,
 checks_enabled,depth,created_by_kind,created_by_id,created_at,updated_at`
		_, seedErr := prefix.ExecContext(ctx, `INSERT INTO agent_instances (`+columns+`) VALUES
 ('inst-old',?,'coder','','paused','manual','','{}',0,0,'human','operator','2026-11-01T00:00:00Z','2026-11-02T00:00:00Z')`,
			store.DefaultProfileID)
		if seedErr == nil {
			seedErr = bindGlobalMigrationFixtureTelemetry(ctx, prefix, path)
		}
		if err := errors.Join(seedErr, prefix.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// t.Context is already canceled when cleanups run.
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		var row string
		var autoApprove int
		err = upgraded.DB().QueryRowContext(ctx, `SELECT id||'|'||profile_id||'|'||agent_name||'|'||state||'|'||
 pause_reason||'|'||checks_enabled||'|'||created_at||'|'||updated_at, skill_auto_approve FROM agent_instances
 WHERE id='inst-old'`).Scan(&row, &autoApprove)
		want := "inst-old|" + store.DefaultProfileID + "|coder|paused|manual|0|2026-11-01T00:00:00Z|2026-11-02T00:00:00Z"
		if err != nil || row != want || autoApprove != 0 {
			t.Fatalf(
				"migrated instance = %q auto=%d, %v; want %q with skill auto-approve off",
				row,
				autoApprove,
				err,
				want,
			)
		}
	})
}
