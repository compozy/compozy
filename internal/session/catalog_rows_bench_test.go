package session

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessionrows"
)

// Count only the SQL readers that the row snapshot replaces.
type catalogReaderProbe struct {
	*globaldb.GlobalDB
	pages, ancestors, facets int
}

func (p *catalogReaderProbe) PageSessions(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, error) {
	p.pages++
	return p.GlobalDB.PageSessions(ctx, q)
}

func (p *catalogReaderProbe) SessionCatalogAncestors(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
	ids []string,
) ([]store.SessionInfo, error) {
	p.ancestors++
	return p.GlobalDB.SessionCatalogAncestors(ctx, q, ids)
}

func (p *catalogReaderProbe) SessionCatalogFacets(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (store.SessionCatalogFacetResult, error) {
	p.facets++
	return p.GlobalDB.SessionCatalogFacets(ctx, q)
}

func (p *catalogReaderProbe) requireMemory(t testing.TB) {
	t.Helper()
	if p.pages != 0 || p.ancestors != 0 || p.facets != 0 {
		t.Fatalf("SQL read counts for pages, ancestors and facets = %d, %d, %d", p.pages, p.ancestors, p.facets)
	}
}

func warmCatalogReaders(t testing.TB, manager *Manager) (*catalogReaderProbe, *sessionrows.Store) {
	t.Helper()
	db := manager.sessionCatalog.(*globaldb.GlobalDB)
	probe := &catalogReaderProbe{GlobalDB: db}
	manager.sessionCatalog = probe
	rows := sessionrows.New(db.SessionRowsTracker(), db, probe, manager.now)
	if err := rows.Warm(t.Context()); err != nil {
		t.Fatal(err)
	}
	return probe, rows
}

func catalogLiveSession(index, workspaces int) *Session {
	return &Session{
		ID: fmt.Sprintf("sess-read-%03d", index), AgentName: "coder", Provider: "claude",
		WorkspaceID: fmt.Sprintf("ws-read-%02d", index%workspaces), ProfileID: store.DefaultProfileID,
		State: StateActive, RuntimeStatus: store.SessionRuntimeReady,
		CreatedAt: benchmarkSessionTime.Add(time.Duration(index) * time.Minute), UpdatedAt: benchmarkSessionTime,
	}
}

func BenchmarkManagerSessionRows(b *testing.B) {
	const saved, live, workspaces = 5000, 25, 16
	manager := newWorkspaceSessionReadFixture(b, saved, workspaces)
	for i := range live {
		target := catalogLiveSession(i, workspaces)
		manager.sessions[target.ID] = target
	}
	probe, memory := warmCatalogReaders(b, manager)
	query := ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true}
	board := query
	board.Columns = []string{store.SessionBoardDone}
	for _, backend := range []struct {
		name   string
		reader CatalogReads
	}{{"SQL", probe}, {"Memory", memory}} {
		b.Run(backend.name, func(b *testing.B) {
			WithCatalogReads(backend.reader)(manager)
			probe.pages, probe.ancestors, probe.facets = 0, 0, 0
			for _, test := range []struct {
				name  string
				query *ListQuery
			}{{"List", &query}, {"Board", &board}} {
				b.Run(test.name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						page, err := manager.ListPage(b.Context(), *test.query)
						if err != nil || page.Total != saved || !page.HasMore ||
							len(page.Sessions) != DefaultListLimit {
							b.Fatalf(
								"page rows=%d total=%d more=%v error=%v",
								len(page.Sessions),
								page.Total,
								page.HasMore,
								err,
							)
						}
					}
				})
			}
			b.Run("Facets", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					facets, err := manager.CatalogFacets(b.Context(), query)
					if err != nil || facets.Facets.All != saved {
						b.Fatalf("facets total=%d error=%v", facets.Facets.All, err)
					}
				}
			})
			b.Run("Attention", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					summary, err := manager.AttentionSummary(b.Context(), query.ReadScope, nil)
					if err != nil || summary.NeedsYou != 0 || summary.Finished != 0 {
						b.Fatalf("attention=%+v error=%v", summary, err)
					}
				}
			})
			if backend.reader == memory {
				probe.requireMemory(b)
			}
		})
	}
}
