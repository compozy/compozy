package globaldb

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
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
	b.Run("EmptyLoopExecutionPage", func(b *testing.B) {
		ctx := b.Context()
		db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				b.Error(err)
			}
		})
		query := execution.Query{
			Scope: execution.Scope{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-empty",
			},
			Limit: 50,
		}
		b.ReportAllocs()
		for b.Loop() {
			page, err := db.ListLoopExecutions(ctx, query)
			if err != nil || page.Page.Total != 0 || page.Executions == nil ||
				len(page.Executions) != 0 || page.Page.Limit != query.Limit {
				b.Fatalf("empty loop execution page = %+v, error = %v", page, err)
			}
		}
	})
}
