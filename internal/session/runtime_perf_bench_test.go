package session

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// Exercise warm, file-backed status and full inventory reads on the same durable population.
func BenchmarkRuntimeInventory(b *testing.B) {
	const (
		total      = 640
		active     = 32
		workspaces = 8
	)
	manager := newWorkspaceSessionReadFixture(b, total, workspaces)
	for i := range active {
		id := fmt.Sprintf("sess-read-%03d", i)
		manager.sessions[id] = &Session{
			ID: id, State: StateActive, ProfileID: store.DefaultProfileID,
			WorkspaceID: fmt.Sprintf("ws-read-%02d", i%workspaces),
		}
	}
	ctx := b.Context()
	if infos, err := manager.ListAll(ctx); err != nil || len(infos) != total {
		b.Fatalf("warm inventory = %d, %v", len(infos), err)
	}
	b.Run("Status", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := manager.StatusSummary(ctx)
			if err != nil || got.Total != total || got.Active != active ||
				got.ByStatus[string(StateStopped)] != total-active {
				b.Fatalf("status = %+v, %v", got, err)
			}
		}
	})
	b.Run("ListAll", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			infos, err := manager.ListAll(ctx)
			if err != nil || len(infos) != total {
				b.Fatalf("inventory = %d, %v", len(infos), err)
			}
		}
	})
}

// Copy unchanged to the baseline to compare identical canceled-request workloads.
func BenchmarkRuntimeCanceledSessionReads(b *testing.B) {
	manager := newWorkspaceSessionReadFixture(b, 1024, 16)
	ctx, cancel := context.WithCancel(b.Context())
	cancel()
	b.Run("Detail", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.Status(ctx, "sess-read-000"); !errors.Is(err, context.Canceled) {
				b.Fatalf("Status() error = %v, want context.Canceled", err)
			}
		}
	})
	b.Run("Inventory", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListAll(ctx); !errors.Is(err, context.Canceled) {
				b.Fatalf("ListAll() error = %v, want context.Canceled", err)
			}
		}
	})
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := manager.ListPage(
				ctx,
				ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, Limit: 50},
			); !errors.Is(err, context.Canceled) {
				b.Fatalf("ListPage() error = %v, want context.Canceled", err)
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
