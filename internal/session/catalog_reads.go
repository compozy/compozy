package session

import (
	"context"
	"log/slog"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

// CatalogReads serves the projections that do not require a write or live-session metadata.
type CatalogReads interface {
	store.SessionCatalogPager
	store.SessionCatalogFacetReader
	store.SessionCatalogAncestorReader
}

func WithCatalogReads(reads CatalogReads) Option {
	return func(m *Manager) { m.catalogReads = reads }
}

// Catalogs can implement only a subset of readers. Preserve their individual capability checks.
func (m *Manager) catalogReadSource() any {
	if m.catalogReads != nil {
		return m.catalogReads
	}
	return m.sessionCatalog
}

func (m *Manager) SessionRowsMemory() (count, bytes int64) {
	if reader, ok := m.catalogReads.(interface{ SessionRowsMemory() (int64, int64) }); ok {
		return reader.SessionRowsMemory()
	}
	return 0, 0
}

type catalogWorker struct {
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (m *Manager) startCatalogReads(ctx context.Context) {
	reader, ok := m.catalogReads.(interface {
		RunSessionRows(context.Context, *slog.Logger)
	})
	if !ok {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	m.catalogWorker.cancel = cancel
	m.catalogWorker.wg.Go(func() { reader.RunSessionRows(runCtx, m.logger) })
}

func (w *catalogWorker) stop() {
	if w.cancel != nil {
		w.cancel()
		w.wg.Wait()
	}
}
