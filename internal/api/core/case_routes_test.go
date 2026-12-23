package core

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/stretchr/testify/require"
)

func caseRouteFixture(t *testing.T) handlerFixture {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "cases.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })
	_, err = db.DB().
		ExecContext(t.Context(), `INSERT INTO cases(id,profile_id,origin_kind,title,opened_at,updated_at) VALUES (?,?,?,?,?,?)`, "case-visible", store.DefaultProfileID, "synthetic", "Visible alert", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z")
	require.NoError(t, err)
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.SessionCatalog = db
	RegisterCaseRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
	return fixture
}

func TestCaseRoutes(t *testing.T) {
	t.Parallel()
	t.Run("Should share list and detail payloads through the core handlers", func(t *testing.T) {
		t.Parallel()
		fixture := caseRouteFixture(t)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/cases?stage=all&q=Visible", nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var page cases.Page
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		require.Equal(t, 1, page.Total)
		require.Len(t, page.Cases, 1)
		response = httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequest(http.MethodGet, "/api/cases/case-visible?attempt_id=absent", nil),
		)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var value cases.Case
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &value))
		require.Equal(t, page.Cases[0].ID, value.ID)
		require.Equal(t, "Visible alert", value.Title)
		require.False(t, value.Worked)
	})
	for _, test := range []struct {
		name, path, code, field string
		status                  int
	}{
		{"Should reject an unknown state", "/api/cases?state=impossible", "case_filter_invalid", "state", 422},
		{"Should reject an invalid date", "/api/cases?since=yesterday", "case_filter_invalid", "since", 422},
		{"Should reject zero as an explicit page size", "/api/cases?limit=0", "case_filter_invalid", "limit", 422},
		{"Should reject a malformed cursor", "/api/cases?cursor=invalid", "case_cursor_invalid", "", 422},
		{"Should return the typed absence error", "/api/cases/missing", "case_not_found", "", 404},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := caseRouteFixture(t)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, nil))
			require.Equal(t, test.status, response.Code, response.Body.String())
			var payload contract.ErrorPayload
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
			require.Equal(t, test.code, payload.Code)
			require.Equal(t, test.field, payload.Field)
		})
	}
}
