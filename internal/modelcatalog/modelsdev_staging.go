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
		vertexFamilies: families, previousFamilies: s.vertexFamilies, providerIDs: ids, providerMap: s.providerMap}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache != nil && s.cache.payload != nil {
		next.cache = &modelsDevCache{expiresAt: s.cache.expiresAt, refreshedAt: s.cache.refreshedAt,
			payload: s.cache.payload, rows: next.parsePayload(s.cache.payload, s.cache.refreshedAt)}
	}
	return next, true
}

func (s *ModelsDevSource) filterFallbackRows(rows []ModelRow) []ModelRow {
	if s.previousFamilies == nil {
		return rows
	}
	result := make([]ModelRow, 0, len(rows))
	for _, row := range rows {
		if _, exists := s.providerIDs[row.ProviderID]; exists &&
			s.previousFamilies[row.ProviderID] == s.vertexFamilies[row.ProviderID] {
			result = append(result, row)
		}
	}
	return result
}
