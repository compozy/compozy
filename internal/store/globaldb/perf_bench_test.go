package globaldb

import (
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/store"
	taskpkg "github.com/compozy/compozy/internal/task"
)

// The paired daemon workload runs these same reads against both revisions.
func BenchmarkScopedCatalogReads(b *testing.B) {
	b.Run("StoredLineage", func(b *testing.B) {
		tools := make([]string, 256)
		for i := range tools {
			tools[i] = fmt.Sprintf("compozy__tool_%03d", i)
		}
		policy, err := store.EncodeSessionPermissionPolicy(store.SessionPermissionPolicy{Tools: tools})
		if err != nil {
			b.Fatal(err)
		}
		row := sessionInfoRow{sessionType: "user", permissionPolicyJSON: policy}
		b.ReportAllocs()
		for b.Loop() {
			lineage, err := scanSessionLineage("bench-session", &row)
			if err != nil || len(lineage.PermissionPolicy.Tools) != len(tools) {
				b.Fatalf("scanSessionLineage() = %+v, %v", lineage, err)
			}
		}
	})

	b.Run("SessionRelations", func(b *testing.B) {
		db, _ := sessionWorkFamilyFixture(b)
		const root = "family-0000"
		query := store.SessionCatalogRelationsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-family", SessionIDs: []string{root}, ParentIDs: []string{root},
		}
		b.ReportAllocs()
		for b.Loop() {
			result, err := db.SessionCatalogRelations(b.Context(), query)
			if err != nil || result.Children[root].Total() != 2 || result.ParentTitles[root] != "Family member 0" {
				b.Fatalf("session relations = %+v, error = %v", result, err)
			}
		}
	})
	b.Run("EmptyTaskPage", func(b *testing.B) {
		db := benchmarkTaskCatalogHistoryDB(b)
		query := taskpkg.CatalogQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			Scope:     taskpkg.CatalogScopeWorkspace, WorkspaceID: "ws-empty", Limit: 50,
		}
		b.ReportAllocs()
		for b.Loop() {
			page, err := db.ListTaskCatalog(b.Context(), query)
			if err != nil || page.Total != 0 || page.Tasks == nil || len(page.Tasks) != 0 || page.Limit != query.Limit {
				b.Fatalf("empty task page = %+v, error = %v", page, err)
			}
		}
	})
}
