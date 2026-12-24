package core_test

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: history endpoints use the same typed validation and absence boundary as detail.
// Owner: core API; suite: TestCaseRoutes.
func TestCaseHistoryRoutes(t *testing.T) {
	t.Parallel()
	t.Run("Should end an open stream without a body when access is lost", func(t *testing.T) {
		t.Parallel()
		fixture := caseRouteFixture(t)
		// Opening the stream resolves the caller twice; every later lookup fails.
		var lookups atomic.Int32
		fixture.Handlers.Sessions = &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				if lookups.Add(1) > 2 {
					return nil, session.ErrSessionNotFound
				}
				return &session.Info{
					ID: id, AgentName: "coder", WorkspaceID: "workspace", ProfileID: store.DefaultProfileID,
					State: session.StateActive,
				}, nil
			},
		}
		server := httptest.NewServer(fixture.Engine)
		t.Cleanup(server.Close)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/cases/stream", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set(agentidentity.HeaderSessionID, "sess-agent")
		request.Header.Set(agentidentity.HeaderAgent, "coder")
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		reader := bufio.NewReader(response.Body)
		if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, "ready") {
			t.Fatalf("first line=%q err=%v", line, err)
		}
		// A change that the session could read makes the stream ask for access again before the frame.
		db, ok := fixture.Handlers.SessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatalf("SessionCatalog = %T", fixture.Handlers.SessionCatalog)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE cases SET workspace_id = 'workspace', revision = revision + 1"); err != nil {
			t.Fatal(err)
		}
		rest, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("stream stayed open after access was lost: %v", err)
		}
		if response.StatusCode != http.StatusOK || strings.Contains(string(rest), "{") {
			t.Fatalf("status=%d body=%q", response.StatusCode, rest)
		}
	})
	for _, tc := range []struct {
		name, path, code, field string
		status                  int
	}{
		{"Should require a step", "/api/cases/case-visible/attempts", "case_filter_invalid", "step_id", 422},
		{"Should reject an unknown step", "/api/cases/case-visible/attempts?step_id=missing", "case_not_found", "", 404},
		{"Should reject malformed attempt cursors", "/api/cases/case-visible/attempts?step_id=missing&cursor=bad", "case_cursor_invalid", "", 422},
		{"Should reject unknown event kinds", "/api/cases/case-visible/events?kind=impossible", "case_filter_invalid", "kind", 422},
		{"Should reject invalid event direction", "/api/cases/case-visible/events?from=middle", "case_filter_invalid", "from", 422},
		{"Should reject oversized pages", "/api/cases/case-visible/events?limit=101", "case_filter_invalid", "limit", 422},
		{"Should hide missing case events", "/api/cases/absent/events", "case_not_found", "", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := caseRouteFixture(t)
			response := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, http.NoBody)
			fixture.Engine.ServeHTTP(response, request)
			var body contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.status || body.Code != tc.code || body.Field != tc.field {
				t.Fatalf("status=%d payload=%+v", response.Code, body)
			}
		})
	}
	t.Run("Should return an empty chronological event envelope", func(t *testing.T) {
		t.Parallel()
		fixture := caseRouteFixture(t)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(
				t.Context(), http.MethodGet, "/api/cases/case-visible/events?from=end", http.NoBody,
			),
		)
		var page cases.EventsPage
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || page.Events == nil || page.Total != 0 || page.TotalUnfiltered != 0 {
			t.Fatalf("status=%d page=%+v", response.Code, page)
		}
	})
}
