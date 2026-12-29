//go:build integration

package session

import (
	"reflect"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestCatalogRowsManagerParity(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve decorated pages and cursors for a mixed live and durable catalog", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 10, 1)
		db := manager.sessionCatalog.(*globaldb.GlobalDB)
		execSessionListFixture(ctx, t, db, `UPDATE sessions SET parent_session_id='sess-read-000',
 root_session_id='sess-read-000', lineage_kind='provenance',spawn_depth=1 WHERE id='sess-read-009';
 UPDATE sessions SET parent_session_id='missing',root_session_id='missing',
 lineage_kind='provenance',spawn_depth=1 WHERE id='sess-read-008';
 INSERT INTO session_replacements VALUES ('sess-read-001','sess-read-002');
 UPDATE sessions SET initiator_kind='automation', initiator_id='job' WHERE id='sess-read-007';
 INSERT INTO automation_runs(id,job_id,session_id,status) VALUES ('run','job','sess-read-007','running')`)
		if _, err := db.PinSession(ctx, "ws-read-00", "sess-read-000"); err != nil {
			t.Fatal(err)
		}
		target := catalogLiveSession(7, 1)
		target.InitiatorKind, target.InitiatorID = "automation", "job"
		manager.sessions[target.ID] = target
		parent := catalogLiveSession(0, 1)
		manager.sessions[parent.ID] = parent
		sql, memory := warmCatalogReaders(t, manager)
		base := ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws-read-00",
			IncludeAncestors: true, AncestorScope: AncestorScopeThread, Limit: 2, ExcludeAutomation: true,
		}
		for _, sort := range []string{
			ListSortRecent, ListSortCreated, ListSortNavigator, ListSortAttention,
			ListSortName, ListSortManual, ListSortLastActivity, ListSortPinned,
		} {
			q := base
			q.Sort = sort
			if sort == ListSortPinned {
				q.Pinned = PinnedOnly
			}
			WithCatalogReads(sql)(manager)
			var want []ListPage
			var ids []string
			sql.pages, sql.ancestors, sql.facets = 0, 0, 0
			for {
				page, err := manager.ListPage(ctx, q)
				if err != nil || len(want) > 10 {
					t.Fatalf("SQL %s page %d: %v", sort, len(want), err)
				}
				want = append(want, page)
				ids = append(ids, sessionListFixtureIDs(page.Sessions)...)
				if !page.HasMore {
					break
				}
				q.Cursor = page.NextCursor
			}
			wantFacets, err := manager.CatalogFacets(ctx, q)
			if err != nil || sql.pages == 0 || sql.facets == 0 || sort != ListSortPinned && sql.ancestors == 0 {
				t.Fatalf("SQL %s reader counts=%d/%d/%d error=%v", sort, sql.pages, sql.ancestors, sql.facets, err)
			}
			if !slices.Contains(ids, "sess-read-009") || slices.Contains(ids, "sess-read-001") ||
				slices.Contains(ids, target.ID) || sort != ListSortPinned && !slices.Contains(ids, "sess-read-008") {
				t.Fatalf("unexpected %s sessions %v", sort, ids)
			}
			WithCatalogReads(memory)(manager)
			sql.pages, sql.ancestors, sql.facets = 0, 0, 0
			q.Cursor = ""
			for i := range want {
				got, err := manager.ListPage(ctx, q)
				if err != nil || !reflect.DeepEqual(got, want[i]) {
					t.Fatalf("memory %s page %d=%+v want %+v error=%v", sort, i, got, want[i], err)
				}
				q.Cursor = got.NextCursor
			}
			gotFacets, err := manager.CatalogFacets(ctx, q)
			if err != nil || !reflect.DeepEqual(gotFacets, wantFacets) {
				t.Fatalf("memory %s facets=%+v want %+v error=%v", sort, gotFacets, wantFacets, err)
			}
			sql.requireMemory(t)
		}
	})
}
