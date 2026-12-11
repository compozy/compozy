package session

import (
	"context"
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// Copy unchanged to the baseline to compare identical canceled-request workloads.
func BenchmarkRuntimeCanceledSessionReads(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 1024, 16)
	ctx, cancel := context.WithCancel(b.Context())
	cancel()
	b.Run("Detail", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.Status(ctx, "sess-read-000"); err == nil {
				b.Fatal("canceled detail succeeded")
			}
		}
	})
	b.Run("Inventory", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListAll(ctx); err == nil {
				b.Fatal("canceled inventory succeeded")
			}
		}
	})
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListPage(
				ctx,
				ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: 50},
			); err == nil {
				b.Fatal("canceled page succeeded")
			}
		}
	})
}

func BenchmarkRuntimeCatalogProjection(b *testing.B) {
	tools := make([]string, 256)
	for i := range tools {
		tools[i] = fmt.Sprintf("compozy__tool_%03d", i)
	}
	rows := make([]store.SessionInfo, 100)
	active := make(map[string]*Info, len(rows))
	for i := range rows {
		row := &rows[i]
		row.ID = fmt.Sprintf("session-%d", i)
		row.Name = fmt.Sprintf("Session %d", i)
		row.State = "active"
		row.Lineage = &store.SessionLineage{PermissionPolicy: store.SessionPermissionPolicy{Tools: tools}}
		row.Attention = &store.SessionAttention{LastSettledRevision: int64(i % 2)}
		active[row.ID] = sessionInfoFromCatalog(row)
	}
	for _, sort := range []string{ListSortName, ListSortNavigator, ListSortAttention} {
		b.Run(sort, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for i := range rows {
					if sessionCatalogPosition(&rows[i], sort).ID != rows[i].ID {
						b.Fatal("unexpected sort key")
					}
				}
			}
		})
	}
	b.Run("LiveSignals", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			working, needsYou := signalSessionCatalogMatches(rows, active)
			if working != 0 || needsYou != 0 {
				b.Fatalf("working=%d needsYou=%d", working, needsYou)
			}
		}
	})
}
