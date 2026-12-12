package globaldb

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func runtimeCatalogFixture(b *testing.B) *GlobalDB {
	b.Helper()
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			b.Error(err)
		}
	})
	if _, err := db.db.ExecContext(ctx, `INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
 VALUES ('ws-perf','/perf-fixture','Catalog','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z');
 WITH RECURSIVE fixture(i) AS (
 SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i < 2047)
 INSERT INTO sessions(id,profile_id,workspace_id,scope,agent_name,provider,state,created_at,updated_at)
 SELECT printf('perf-session-%04d',i), ?, 'ws-perf', 'workspace', 'coder', 'claude',
 CASE WHEN i % 4 = 0 THEN 'active' ELSE 'stopped' END,
 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z' FROM fixture`, store.DefaultProfileID); err != nil {
		b.Fatal(err)
	}
	return db
}

// Exercise first-page totals and the same 50-row read without signal counts.
func BenchmarkRuntimeCatalogPage(b *testing.B) {
	db := runtimeCatalogFixture(b)
	ctx := b.Context()
	if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET archived_at = created_at
 WHERE state = 'stopped' AND rowid % 2 = 0`); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		skipTotal bool
	}{
		{"Counted", false},
		{"RowsOnly", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			query := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-perf", Archive: store.SessionArchiveInclude,
				Limit: 50, Sort: "recent", SkipTotal: tc.skipTotal,
			}
			b.ReportAllocs()
			for b.Loop() {
				page, err := db.PageSessions(ctx, query)
				if err != nil || len(page.Sessions) != query.Limit ||
					page.Sessions[0].ID != "perf-session-2047" || page.Sessions[49].ID != "perf-session-1998" ||
					(!tc.skipTotal && (page.Total != 2048 || page.Working != 0 || page.NeedsYou != 0)) {
					b.Fatalf("page=%d total=%d working=%d needs-you=%d error=%v",
						len(page.Sessions), page.Total, page.Working, page.NeedsYou, err)
				}
			}
		})
	}
}

func BenchmarkRuntimeCatalogFacets(b *testing.B) {
	ctx := b.Context()
	db := runtimeCatalogFixture(b)
	if _, err := db.db.ExecContext(ctx, `WITH RECURSIVE history(i) AS (
 SELECT 0 UNION ALL SELECT i+1 FROM history WHERE i < 31)
 INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at)
 SELECT s.id || '-' || history.i, s.id,
 CASE WHEN history.i = 31 THEN 'queued' ELSE 'sent' END, 'queue', 'Continue the investigation',
 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z'
 FROM sessions s CROSS JOIN history WHERE s.id LIKE 'perf-session-%'`); err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		repos map[string]string
	}{
		{"NoRepository", nil},
		{"WithRepository", map[string]string{"ws-perf": "repo"}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			query := store.SessionCatalogPageQuery{
				ReadScope:      store.ReadScope{ProfileID: store.DefaultProfileID},
				RepositoryKeys: tc.repos, Limit: 50, Sort: "recent",
			}
			b.ReportAllocs()
			for b.Loop() {
				result, err := db.SessionCatalogFacets(ctx, query)
				if err != nil || result.Facets.All != 2048 || result.Facets.Board.Done != 2048 {
					b.Fatalf("facets=%+v error=%v", result.Facets, err)
				}
			}
		})
	}
}
