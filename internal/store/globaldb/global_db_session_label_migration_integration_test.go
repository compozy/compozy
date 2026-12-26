//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestSessionLabelUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve prior session organization across migration and reopen", func(t *testing.T) {
		t.Parallel()
		seedCtx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00255_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, stmt := range []string{
			`INSERT INTO sessions(id,profile_id,scope,workspace_id,agent_name,state,created_at,updated_at)
 SELECT value,?1,'global','','coder','stopped','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z' FROM json_each('["old","root","child"]')`,
			`UPDATE sessions SET pin_position=-3,pinned_at=created_at WHERE profile_id=?1 AND id='root'`,
			`UPDATE sessions SET archived_at=updated_at WHERE profile_id=?1 AND id='old'`,
			`UPDATE sessions SET lineage_kind='spawn',spawn_role='subagent',parent_session_id='root',root_session_id='root',spawn_depth=1 WHERE profile_id=?1 AND id='child'`,
			`INSERT INTO session_replacements SELECT 'old',id FROM sessions WHERE profile_id=?1 AND id='root'`,
			`INSERT INTO session_folders VALUES('f',?1,'','Work',0,'2026-01-01','2026-01-01')`,
			`INSERT INTO session_placements VALUES('root',?1,'','f',0,'2026-01-01')`,
		} {
			if _, err := prior.ExecContext(seedCtx, stmt, store.DefaultProfileID); err != nil {
				t.Fatal(err)
			}
		}
		snapshot := func(ctx context.Context, db *sql.DB) string {
			t.Helper()
			var v string
			if err := db.QueryRowContext(ctx, `SELECT json_group_array(json_array(s.id,p.name,s.created_at,s.updated_at,s.archived_at,s.pin_position,s.pinned_at,s.parent_session_id,s.spawn_role,s.lineage_kind,r.child_session_id,f.name,l.position) ORDER BY s.id) FROM sessions s JOIN profiles p ON p.id=s.profile_id LEFT JOIN session_replacements r ON r.source_session_id=s.id LEFT JOIN session_placements l ON s.id=l.session_id LEFT JOIN session_folders f ON f.id=l.folder_id`).
				Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		before := snapshot(seedCtx, prior)
		if err := bindGlobalMigrationFixtureTelemetry(seedCtx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		owner := store.LabelOwner{ProfileID: store.DefaultProfileID, SessionID: "root"}
		id := ""
		db := openGlobalDBForTest(t, path)
		// One verification deadline covers all snapshots and both reopens after slot admission and upgrade.
		ctx := globalMigrationTestContext(t)
		for i := range 3 {
			if i > 0 {
				db = openGlobalDBForTest(t, path)
			}
			if got := snapshot(ctx, db.DB()); got != before {
				t.Fatalf("migration changed prior data %s -> %s", before, got)
			}
			result, err := db.RootLabels(ctx, owner)
			if err != nil {
				t.Fatal(err)
			}
			if i < 2 && (result.Revision != "r0" || result.CatalogRevision != "c0" || len(result.LabelIDs) != 0) {
				t.Fatalf("unexpected upgrade %+v", result)
			}
			if i == 1 {
				label, err := db.EditLabelCatalog(
					ctx,
					owner.ProfileID,
					store.SessionLabelEdit{Op: "create_label", ExpectedRevision: "c0", Name: new("Release")},
				)
				if err != nil {
					t.Fatal(err)
				}
				id = label.Label.ID
				if _, err := db.ChangeRootLabels(
					ctx,
					owner,
					store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: label.Revision, Add: []string{id}},
				); err != nil {
					t.Fatal(err)
				}
			}
			if i == 2 && (!slices.Equal(result.LabelIDs, []string{id}) || result.Revision != "r1") {
				t.Fatalf("reopen %+v", result)
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}
