package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/store"
)

func TestObserveOverviewHandler(t *testing.T) {
	t.Parallel()

	t.Run("Should return the mapped overview payload", func(t *testing.T) {
		t.Parallel()

		var captured observe.OverviewQuery
		observer := testutil.StubObserver{
			QueryObserveOverviewFn: func(_ context.Context, query observe.OverviewQuery) (observe.OverviewView, error) {
				captured = query
				return observe.OverviewView{
					GeneratedAt: time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC),
					Attention: observe.OverviewAttention{
						Total:  2,
						ByKind: map[string]int{"approval": 1, "failure": 1},
						Items: []observe.OverviewAttentionItem{{
							Kind:        "failure",
							Title:       "Deploy docs site",
							LoopRunID:   "run-1",
							ExecutionID: "exec-1",
							WorkspaceID: "ws-home",
							OccurredAt:  time.Date(2026, 7, 23, 10, 0, 0, 0, time.UTC),
							Actions:     []string{"open"},
						}},
					},
					Today:  observe.OverviewToday{RunsCompleted: 5, RunsFailed: 1, SessionsFinished: 3},
					Usage:  observe.OverviewUsage{},
					System: observe.OverviewSystem{RetentionDays: 7},
				}, nil
			},
		}
		fixture := newHandlerFixture(
			t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{},
		)

		request := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/observe/overview?usage_window=7", http.NoBody,
		)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)

		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", response.Code, response.Body.String())
		}
		if captured.UsageWindowDays != 7 || captured.AllWorkspaces {
			t.Fatalf("observer query = %+v, want window 7 with single-scope default", captured)
		}

		var decoded contract.ObserveOverviewResponse
		if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Overview.SchemaVersion != contract.ObserveOverviewSchemaVersion {
			t.Fatalf(
				"schema_version = %q, want %q",
				decoded.Overview.SchemaVersion, contract.ObserveOverviewSchemaVersion,
			)
		}
		if decoded.Overview.Attention.Total != 2 || len(decoded.Overview.Attention.Items) != 1 ||
			decoded.Overview.Attention.Items[0].WorkspaceID != "ws-home" {
			t.Fatalf("attention = %+v, want mapped items with their owning workspace", decoded.Overview.Attention)
		}
		if decoded.Overview.Today.RunsCompleted != 5 || decoded.Overview.System.RetentionDays != 7 {
			t.Fatalf("payload = %+v, want mapped today and system blocks", decoded.Overview)
		}
	})

	t.Run("Should reject an invalid usage window with 422", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t, &testutil.StubSessionManager{}, testutil.StubObserver{}, testutil.StubWorkspaceService{},
		)

		request := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/observe/overview?usage_window=13", http.NoBody,
		)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)

		if response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422; body = %s", response.Code, response.Body.String())
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if !strings.Contains(payload.Error, "usage_window must be 7, 30, or 90") {
			t.Fatalf("error payload = %+v, want usage_window validation message", payload)
		}
	})
}

func TestObserveOverviewAllWorkspaces(t *testing.T) {
	t.Parallel()
	t.Run("Should select every task only with explicit all workspaces", func(t *testing.T) {
		t.Parallel()
		var captured observe.OverviewQuery
		observer := testutil.StubObserver{
			QueryObserveOverviewFn: func(_ context.Context, q observe.OverviewQuery) (observe.OverviewView, error) {
				captured = q
				return observe.OverviewView{}, nil
			},
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
		for _, tc := range []struct {
			suffix string
			want   bool
		}{{"", false}, {"?all_workspaces=false", false}, {"?all_workspaces=true", true}} {
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/observe/overview"+tc.suffix, nil),
			)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "overview") ||
				captured.AllWorkspaces != tc.want {
				t.Fatalf("response=%d %s query=%+v", response.Code, response.Body.String(), captured)
			}
		}
	})
}

func TestPermissionRollupHandler(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve profile and unattended filters in daily totals", func(t *testing.T) {
		t.Parallel()
		observer := testutil.StubObserver{
			QueryPermissionDailyRollupsFn: func(_ context.Context, q store.PermissionRollupQuery) ([]store.PermissionDailyRollup, error) {
				if !q.Unattended || q.AgentName != "coder" || q.ReadScope.ProfileID != store.DefaultProfileID ||
					q.Since.IsZero() ||
					!q.Until.After(q.Since) {
					t.Fatalf("query = %#v", q)
				}
				return []store.PermissionDailyRollup{
					{Day: "2026-01-01", AgentName: "coder", Decision: "deny", Count: 3},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(
				t.Context(),
				"GET",
				"/permissions/rollup?days=7&agent=coder&unattended=true",
				nil,
			),
		)
		var payload contract.PermissionRollupResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || len(payload.Rollups) != 1 || payload.Rollups[0].Count != 3 {
			t.Fatalf("response = %d %s", response.Code, response.Body.String())
		}
	})
	t.Run("Should list entries under the same scope and filters", func(t *testing.T) {
		t.Parallel()
		observer := testutil.StubObserver{
			QueryPermissionEntriesFn: func(_ context.Context, q store.PermissionEntriesQuery) ([]store.PermissionLogEntry, error) {
				if !q.Unattended || q.ReadScope.ProfileID != store.DefaultProfileID || q.Limit != 1000 ||
					q.Since.IsZero() {
					t.Fatalf("query = %#v", q)
				}
				return []store.PermissionLogEntry{
					{ID: "p1", AgentName: "coder", Decision: "allow", InitiatorKind: "daemon"},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), "GET", "/permissions?days=14&unattended=true", nil),
		)
		var payload contract.PermissionEntriesResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || len(payload.Entries) != 1 || payload.Entries[0].InitiatorKind != "daemon" {
			t.Fatalf("response = %d %s", response.Code, response.Body.String())
		}
	})
	for _, tc := range []struct {
		name  string
		query string
		zone  string
		since time.Time
	}{
		{
			"Should read UTC days without a time zone", "days=7", "UTC",
			time.Date(2026, 3, 28, 0, 0, 0, 0, time.UTC),
		},
		{
			"Should read the days of the requested time zone", "days=7&tz=Pacific%2FKiritimati", "Pacific/Kiritimati",
			time.Date(2026, 3, 28, 10, 0, 0, 0, time.UTC),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var rollup, entries store.PermissionRollupQuery
			observer := testutil.StubObserver{
				QueryPermissionDailyRollupsFn: func(_ context.Context, q store.PermissionRollupQuery) ([]store.PermissionDailyRollup, error) {
					rollup = q
					return nil, nil
				},
				QueryPermissionEntriesFn: func(_ context.Context, q store.PermissionEntriesQuery) ([]store.PermissionLogEntry, error) {
					entries = q.PermissionRollupQuery
					return nil, nil
				},
			}
			fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
			for _, path := range []string{"/permissions/rollup?", "/permissions?"} {
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(
					response,
					httptest.NewRequestWithContext(t.Context(), "GET", path+tc.query, nil),
				)
				if response.Code != http.StatusOK {
					t.Fatalf("response = %d %s", response.Code, response.Body.String())
				}
			}
			for _, q := range []store.PermissionRollupQuery{rollup, entries} {
				if !q.Since.Equal(tc.since) || q.Location.String() != tc.zone {
					t.Fatalf("query = %#v, want since %v in %s", q, tc.since, tc.zone)
				}
			}
		})
	}
	for _, query := range []string{"days=0", "days=91", "days=bad", "unattended=bad", "tz=Mars%2FBase", "tz=Local"} {
		t.Run("Should reject invalid query "+query, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/permissions/rollup?"+query, nil),
			)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "error") {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}
}
