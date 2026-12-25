package modelcatalog

import (
	"maps"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// CloneWithProviders stages routing and reprojects cached enrichment without mutating readers.
func (s *ModelsDevSource) CloneWithProviders(
	providers map[string]compozyconfig.ProviderConfig,
) (*ModelsDevSource, bool) {
	families, ids := modelsDevProviderRoutes(providers)
	if maps.Equal(families, s.vertexFamilies) && maps.Equal(ids, s.providerIDs) {
		return s, false
	}
	next := &ModelsDevSource{endpoint: s.endpoint, enabled: s.enabled, ttl: s.ttl, timeout: s.timeout, client: s.client,
		vertexFamilies: families, providerIDs: ids, providerMap: s.providerMap}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache != nil && s.cache.payload != nil {
		next.cache = &modelsDevCache{expiresAt: s.cache.expiresAt, refreshedAt: s.cache.refreshedAt,
			payload: s.cache.payload, rows: next.parsePayload(s.cache.payload, s.cache.refreshedAt)}
	}
	return next, true
}

func (s *ModelsDevSource) filterFallbackRows(rows []ModelRow) []ModelRow {
	result := make([]ModelRow, 0, len(rows))
	for _, row := range rows {
		if s.compatibleRow(row) {
			result = append(result, row)
		}
	}
	return result
}

// The empty route identifies direct enrichment, including rows written before Vertex support.
func (s *ModelsDevSource) compatibleRow(row ModelRow) bool {
	_, exists := s.providerIDs[row.ProviderID]
	return exists && row.EnrichmentRoute == s.vertexFamilies[row.ProviderID]
}

func (s *CatalogService) compatibleEnrichment(rows []ModelRow) []ModelRow {
	s.sourcesMu.RLock()
	dev, ok := s.sourceByID[SourceIDModelsDev].(*ModelsDevSource)
	s.sourcesMu.RUnlock()
	if !ok {
		return rows
	}
	for i, row := range rows {
		if row.SourceID == SourceIDModelsDev && !dev.compatibleRow(row) {
			result := make([]ModelRow, i, len(rows)-1)
			copy(result, rows[:i])
			for _, other := range rows[i+1:] {
				if other.SourceID != SourceIDModelsDev || dev.compatibleRow(other) {
					result = append(result, other)
				}
			}
			return result
		}
	}
	return rows
}

func enrichmentSource(source Source) *ModelsDevSource {
	if snapshot, ok := source.(*sourceRefreshSnapshot); ok {
		source = snapshot.Source
	}
	dev, ok := source.(*ModelsDevSource)
	if !ok {
		return nil
	}
	return dev
}

func compatibleEnrichmentStatus(source Source, status SourceStatus) bool {
	dev := enrichmentSource(source)
	return dev == nil ||
		dev.compatibleRow(ModelRow{ProviderID: status.ProviderID, EnrichmentRoute: status.EnrichmentRoute})
}

func invalidateMismatchedEnrichment(statuses []SourceStatus, sources map[string]Source) {
	for i, status := range statuses {
		if !compatibleEnrichmentStatus(sources[status.SourceID], status) {
			statuses[i] = SourceStatus{
				SourceID:     status.SourceID,
				SourceKind:   status.SourceKind,
				ProviderID:   status.ProviderID,
				Priority:     status.Priority,
				RefreshState: RefreshStateIdle,
				Stale:        true,
			}
		}
	}
}
