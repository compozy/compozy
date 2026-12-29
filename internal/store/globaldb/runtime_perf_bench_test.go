package globaldb

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func BenchmarkRuntimeLabelCatalogPage(b *testing.B) {
	db := runtimeCatalogFixture(b)
	ctx := b.Context()
	for _, active := range []int{10, 20, 50} {
		b.Run(fmt.Sprintf("Active%d", active), func(b *testing.B) {
			q := store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-perf",
				Limit: 50, Sort: "recent", Labels: &store.LabelQuery{Include: true},
				Overlay: &store.SessionCatalogOverlay{},
			}
			stamp := store.FormatTimestamp(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
			for i := range active {
				id := fmt.Sprintf("perf-session-%04d", i*4)
				q.ExcludeIDs = append(q.ExcludeIDs, id)
				q.Overlay.LabelLive = append(q.Overlay.LabelLive, store.LabelLiveRow{
					ID: id, Profile: store.DefaultProfileID, Workspace: q.WorkspaceID, Match: true,
					Badge: "running", Created: stamp, Primary: stamp, Secondary: stamp,
				})
			}
			b.ReportAllocs()
			for b.Loop() {
				page, err := db.PageSessions(ctx, q)
				if err != nil || len(page.Sessions) != 50 || page.Total != 2048 ||
					page.Working != active || page.Labels.Next == nil {
					b.Fatalf("rows=%d total=%d working=%d error=%v", len(page.Sessions), page.Total, page.Working, err)
				}
			}
		})
	}
}

// Cover both live human history and agent history left by a queue clear.
func BenchmarkRuntimeSessionInputSummary(b *testing.B) {
	for _, tc := range []struct {
		name       string
		origin     string
		generation int64
	}{
		{"CurrentHuman", "human", 0},
		{"ClearedAgent", "agent", 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			db := runtimeCatalogFixture(b)
			ctx := b.Context()
			const id = "perf-session-0001"
			if _, err := db.db.ExecContext(
				ctx,
				"UPDATE sessions SET input_generation = ? WHERE id = ?",
				tc.generation,
				id,
			); err != nil {
				b.Fatal(err)
			}
			_, err := db.db.ExecContext(ctx, `INSERT INTO session_input_queue
 (id,session_id,status,mode,origin_class,session_generation,steer_delivery,text,enqueued_at,updated_at)
 SELECT id, ?1, 'sent', 'steer', CASE WHEN id = ?1 THEN 'agent' ELSE ?2 END,
        CASE WHEN id = ?1 THEN ?3 ELSE 0 END,
        'pending_injection', 'text', created_at, updated_at FROM sessions`, id, tc.origin, tc.generation)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				got, err := db.SessionInputQueueSummary(ctx, id)
				if err != nil || got.SessionID != id || got.Generation != tc.generation ||
					got.PendingActive != 1 || got.PendingSteer != 1 || got.PendingLeased != 0 {
					b.Fatalf("summary = %+v, error = %v", got, err)
				}
			}
		})
	}
}

func BenchmarkRuntimeAttentionSummary(b *testing.B) {
	db := runtimeCatalogFixture(b)
	ctx := b.Context()
	if _, err := db.db.ExecContext(
		ctx,
		"UPDATE sessions SET pending_permission_count = 1 WHERE id = 'perf-session-0001'",
	); err != nil {
		b.Fatal(err)
	}
	query := store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, Limit: 50, Sort: "recent",
		Overlay: &store.SessionCatalogOverlay{WorkingSignals: store.SessionInstanceSignals{}},
	}
	b.ReportAllocs()
	for b.Loop() {
		got, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || got.Facets.NeedsYou != 1 || got.Facets.Finished != 0 || len(got.WorkingProfiles) != 0 {
			b.Fatalf("summary = %+v, error = %v", got, err)
		}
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

// Home repeats this read while it is open. The ledger does not change between two iterations.
func BenchmarkRuntimeOverviewPoll(b *testing.B) {
	const rows = 8000
	ctx := b.Context()
	db := runtimeCatalogFixture(b)
	since := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	summaries := make([]store.EventSummary, rows)
	for i := range summaries {
		eventType := "agent.message"
		if i%4 == 0 {
			eventType = "hook.dispatch.complete"
		}
		summaries[i] = store.EventSummary{
			ID: fmt.Sprintf("overview-%05d", i), ProfileID: store.DefaultProfileID,
			SessionID: "perf-session-0000", WorkspaceID: "ws-perf", Type: eventType, AgentName: "coder",
			Outcome: "success", Summary: "event", Timestamp: since.Add(time.Duration(i) * 2 * time.Minute),
		}
	}
	if err := db.WriteEventSummaries(ctx, summaries); err != nil {
		b.Fatal(err)
	}
	query := store.OverviewSinceQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, Since: since}
	b.ReportAllocs()
	for b.Loop() {
		buckets, err := db.CountEventsByHourWeekday(ctx, query)
		if err != nil {
			b.Fatal(err)
		}
		events := 0
		for _, bucket := range buckets {
			events += bucket.Events
		}
		hooks, err := db.CountHookDispatchesSince(ctx, query)
		if err != nil || events != rows || hooks.Runs != rows/4 {
			b.Fatalf("events=%d hooks=%+v error=%v", events, hooks, err)
		}
	}
}

// The prompt gate and each catalog event resolve the owning instance of one session.
func BenchmarkRuntimeSessionLineage(b *testing.B) {
	ctx := b.Context()
	db := runtimeCatalogFixture(b)
	policy := `{"tools":["` + strings.Repeat("x", 8192) + `"]}`
	if _, err := db.db.ExecContext(ctx,
		"UPDATE sessions SET permission_policy_json = ? WHERE id = 'perf-session-0000'", policy,
	); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if id, err := db.SessionLineageInstanceID(ctx, "perf-session-0000"); err != nil || id != "" {
			b.Fatalf("lineage=%q error=%v", id, err)
		}
	}
}

// One archive reads its thread inside the write transaction, so the cost must not follow the workspace.
func BenchmarkRuntimeSessionTree(b *testing.B) {
	ctx := b.Context()
	db := runtimeCatalogFixture(b)
	if _, err := db.db.ExecContext(ctx, `UPDATE sessions
 SET parent_session_id = printf('perf-session-%04d', rowid - 2),
 root_session_id = printf('perf-session-%04d', rowid - 1 - (rowid - 1) % 4),
 lineage_kind = 'spawn', spawn_depth = (rowid - 1) % 4
 WHERE (rowid - 1) % 4 <> 0`); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		descendants, err := db.ListProjectedSessionDescendants(ctx, "ws-perf", "perf-session-1024")
		if err != nil || len(descendants) != 3 || descendants[2].ID != "perf-session-1027" {
			b.Fatalf("descendants=%d error=%v", len(descendants), err)
		}
	}
}
