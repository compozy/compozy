package components

import (
	"maps"
	"slices"
	"strings"
	"time"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/store"
)

var renderDurationBounds = [...]float64{5, 10, 25, 50, 100, 250, 500, 1000, 2000, 3000, 5000}

type RenderDurationHistogram struct {
	Bounds       [len(renderDurationBounds)]float64    `json:"bounds_ms"`
	BucketCounts [len(renderDurationBounds) + 1]uint64 `json:"bucket_counts"`
	Count        uint64                                `json:"count"`
	Sum          float64                               `json:"sum_ms"`
}

type renderMetrics struct {
	statuses map[string]uint64
	duration RenderDurationHistogram
}

func (s *Service) recordRender(
	key extensionpkg.InstanceKey, render extensionpkg.ComponentContext, record *store.ComponentRecord, code string,
	duration time.Duration,
) {
	status := store.ComponentOK
	if code != "" {
		status = store.ComponentError
	}
	ms := float64(duration) / float64(time.Millisecond)
	s.logger.InfoContext(s.ctx, "component.render",
		"session_id", render.SessionID, "workspace_id", render.Workspace, "component_id", record.ComponentID,
		"origin", render.Origin, "duration_ms", ms, "status", status, "error_code", code, "bytes", len(record.Block))

	scope := metricScope(key.ProfileID, strings.TrimSpace(render.Workspace))
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	if s.metrics.renders == nil {
		s.metrics.renders = make(map[componentMetricScope]*renderMetrics)
	}
	current := s.metrics.renders[scope]
	if current == nil {
		current = &renderMetrics{statuses: make(map[string]uint64)}
		s.metrics.renders[scope] = current
	}
	bucket, _ := slices.BinarySearch(renderDurationBounds[:], ms)
	current.duration.BucketCounts[bucket]++
	current.duration.Count++
	current.duration.Sum += ms
	current.statuses[status]++
}

func (s *Service) RenderMetrics(profileID, workspaceID string) (map[string]uint64, RenderDurationHistogram) {
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	current := s.metrics.renders[metricScope(profileID, strings.TrimSpace(workspaceID))]
	if current == nil {
		return map[string]uint64{}, RenderDurationHistogram{Bounds: renderDurationBounds}
	}
	duration := current.duration
	duration.Bounds = renderDurationBounds
	return maps.Clone(current.statuses), duration
}
