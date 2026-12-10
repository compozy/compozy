package components

import (
	"cmp"
	"maps"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type componentMetrics struct {
	mu      sync.Mutex
	counts  map[componentMetricScope]map[string]map[string]uint64
	renders map[componentMetricScope]*renderMetrics
}

type componentMetricScope struct{ profile, workspace string }

func metricScope(profileID, workspaceID string) componentMetricScope {
	profileID = cmp.Or(profileID, store.DefaultProfileID)
	if workspaceID == workspaceaccess.UserSelector {
		workspaceID = ""
	}
	return componentMetricScope{profileID, workspaceID}
}

func (s *Service) countAction(info *session.Info, kind transcriptblock.ActionKind, outcome string) {
	scope := metricScope(info.ProfileID, strings.TrimSpace(info.WorkspaceID))
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	if s.metrics.counts == nil {
		s.metrics.counts = make(map[componentMetricScope]map[string]map[string]uint64)
	}
	kinds := s.metrics.counts[scope]
	if kinds == nil {
		kinds = make(map[string]map[string]uint64)
		s.metrics.counts[scope] = kinds
	}
	results := kinds[string(kind)]
	if results == nil {
		results = make(map[string]uint64)
		kinds[string(kind)] = results
	}
	results[outcome]++
}

func (s *Service) ActionCounts(profileID, workspaceID string) map[string]map[string]uint64 {
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	current := s.metrics.counts[metricScope(profileID, strings.TrimSpace(workspaceID))]
	counts := make(map[string]map[string]uint64, len(current))
	for kind, results := range current {
		counts[kind] = maps.Clone(results)
	}
	return counts
}
