// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
)

// Invariant: each request counts one time under its registered route, also when its handler panics.
func TestCloudRequestObservation(t *testing.T) {
	t.Parallel()
	const route = "GET /v1/observed/{id}"
	serve := func(t *testing.T, handler http.HandlerFunc) (*httptest.ResponseRecorder, *observe.Metrics, any) {
		t.Helper()
		metrics := observe.NewMetrics()
		router := NewRouter(&slowEndpointStore{}, &SigningKeys{},
			func() bool { return true }, func() bool { return false }, time.Now)
		router.Observe(metrics, nil)
		router.Routes().HandleFunc(route, handler)
		reply := httptest.NewRecorder()
		var recovered any
		func() {
			defer func() { recovered = recover() }()
			router.ServeHTTP(reply,
				httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/observed/private-id", http.NoBody))
		}()
		return reply, metrics, recovered
	}
	expectCount := func(t *testing.T, metrics *observe.Metrics, name string, labels observe.Labels, want float64) {
		t.Helper()
		var got float64
		for _, sample := range metrics.Samples() {
			if sample.Name == name && maps.Equal(sample.Labels, labels) {
				got = sample.Value
			}
		}
		if got != want {
			t.Errorf("%s%v = %v, want %v", name, labels, got, want)
		}
	}

	t.Run("Should count a request once under its route pattern", func(t *testing.T) {
		t.Parallel()
		reply, metrics, recovered := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte("conflict"))
		})
		if reply.Code != http.StatusConflict || recovered != nil {
			t.Fatalf("response = %d, panic %v", reply.Code, recovered)
		}
		expectCount(t, metrics, "cloud_http_requests_total", observe.Labels{"route": route, "status_class": "4xx"}, 1)
		expectCount(t, metrics, "cloud_http_requests_total", observe.Labels{"route": route, "status_class": "2xx"}, 0)
		expectCount(t, metrics, "cloud_http_response_seconds_count", nil, 1)
	})

	t.Run("Should answer 500 when a handler panics before its response", func(t *testing.T) {
		t.Parallel()
		reply, metrics, recovered := serve(t, func(http.ResponseWriter, *http.Request) { panic("private value") })
		if reply.Code != http.StatusInternalServerError || recovered != nil ||
			strings.Contains(reply.Body.String(), "private") {
			t.Fatalf("response = %d %s, panic %v", reply.Code, reply.Body, recovered)
		}
		expectCount(t, metrics, "cloud_request_panics_total", nil, 1)
		expectCount(t, metrics, "cloud_http_requests_total", observe.Labels{"route": route, "status_class": "5xx"}, 1)
	})

	t.Run("Should break the connection when a handler panics inside its response", func(t *testing.T) {
		t.Parallel()
		reply, metrics, recovered := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("first part"))
			panic("private value")
		})
		if reply.Body.String() != "first part" || recovered != http.ErrAbortHandler {
			t.Fatalf("response = %s, panic %v, want an aborted handler", reply.Body, recovered)
		}
		expectCount(t, metrics, "cloud_request_panics_total", nil, 1)
		expectCount(t, metrics, "cloud_http_requests_total", observe.Labels{"route": route, "status_class": "2xx"}, 1)
	})
}
