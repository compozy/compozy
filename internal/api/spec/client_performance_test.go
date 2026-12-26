package spec

import (
	"slices"
	"testing"
)

func TestClientPerformanceContract(t *testing.T) {
	t.Parallel()
	t.Run("Should expose one bounded local HTTP operation with closed sample schemas", func(t *testing.T) {
		t.Parallel()
		const path = "/api/client-performance"
		op := operationSpecFor(t, Operations(), path, httpMethodPost)
		if op.OperationID != "recordClientPerformance" || op.AppAccess != AppAccessDenied ||
			!slices.Equal(op.Transports, []Transport{TransportHTTP}) {
			t.Fatalf("client performance access = %+v", op)
		}
		operation := operationFor(t, sharedSpecDocument(t), path, httpMethodPost)
		for _, status := range []int{204, 400, 401, 403, 413, 429} {
			assertResponseStatus(t, operation, status)
		}
		request := jsonRequestSchema(t, operation)
		if request.MinProps != 1 || request.MaxProps == nil || *request.MaxProps != 1 {
			t.Fatal("expected one sample family")
		}
		for key, limit := range map[string]uint64{"timings": 8, "processes": 64} {
			batch := propertySchema(t, request, key)
			if batch.MinItems != 1 || batch.MaxItems == nil || *batch.MaxItems != limit {
				t.Fatalf("invalid batch limit for %s", key)
			}
			sample := batch.Items.Value
			if sample.AdditionalProperties.Has == nil || *sample.AdditionalProperties.Has {
				t.Fatalf("unexpected fields allowed on %s", key)
			}
			if key == "timings" {
				assertRequired(t, sample, "kind", "route", "source", "duration_ms", "script_ms", "layout_ms")
				if !slices.Contains(propertySchema(t, sample, "route").Enum, any("/session/$id")) {
					t.Fatal("missing static session pattern")
				}
			} else {
				assertRequired(t, sample, "process_type", "cpu_percent", "memory_bytes")
				if !slices.Contains(propertySchema(t, sample, "process_type").Enum, any("renderer")) {
					t.Fatal("missing renderer")
				}
			}
		}
	})
}
