package core_test

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func caseRouteFixture(t *testing.T) handlerFixture {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "cases.db"))
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("db.Close error = %v, want nil", err)
		}
	})
	_, err = db.DB().
		ExecContext(t.Context(), `INSERT INTO cases(id,profile_id,origin_kind,title,opened_at,updated_at) VALUES (?,?,?,?,?,?)`, "case-visible", store.DefaultProfileID, "synthetic", "Visible alert", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.SessionCatalog = db
	core.RegisterCaseRoutes(fixture.Engine.Group("/api"), fixture.Handlers)
	return fixture
}

func TestCaseRoutes(t *testing.T) {
	t.Parallel()
	t.Run("Should name the agent and the source of a bad key in the doctor report", func(t *testing.T) {
		t.Parallel()
		fixture := caseRouteFixture(t)
		db, ok := fixture.Handlers.SessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatalf("SessionCatalog = %T", fixture.Handlers.SessionCatalog)
		}
		for _, statement := range []string{
			`INSERT INTO agent_instances(id,profile_id,agent_name,state,permission_ceiling,created_by_kind,created_by_id,created_at,updated_at)
				VALUES ('inst-triage','` + store.DefaultProfileID + `','Triage','active','{}','human','operator',
				'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
			`INSERT INTO agent_instance_source_states(instance_id,source_id,ref_digest,last_error_detail,updated_at)
				VALUES ('inst-triage','alerts','digest','["case_key_invalid"]','2026-01-01T00:00:00Z')`,
		} {
			if _, err := db.DB().ExecContext(t.Context(), statement); err != nil {
				t.Fatal(err)
			}
		}
		fixture.Engine.GET("/api/doctor", fixture.Handlers.GetDoctor)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/doctor", http.NoBody),
		)
		if want := "Sources that send an invalid case_key: Triage/alerts (profile default)."; !strings.Contains(
			response.Body.String(), want,
		) {
			t.Fatalf("doctor = %s, want %q", response.Body.String(), want)
		}
		if want := `"source_warnings":[{"agent":"Triage","code":"case_key_invalid","profile":"default","source":"alerts"}]`; !strings.Contains(
			response.Body.String(),
			want,
		) {
			t.Fatalf("doctor = %s, want the evidence %s", response.Body.String(), want)
		}
	})
	t.Run("Should share list and detail payloads through the core handlers", func(t *testing.T) {
		t.Parallel()
		fixture := caseRouteFixture(t)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/cases?stage=all&q=Visible", http.NoBody),
		)
		if actual := response.Code; actual != http.StatusOK {
			t.Fatalf("response.Code = %#v, want %#v; response = %s", actual, http.StatusOK, response.Body.String())
		}
		var page cases.Page
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatalf("json.Unmarshal error = %v, want nil", err)
		}
		if actual := page.Total; actual != 1 {
			t.Fatalf("page.Total = %#v, want %#v", actual, 1)
		}
		if actual := len(page.Cases); actual != 1 {
			t.Fatalf("len(page.Cases) = %d, want %d", actual, 1)
		}
		response = httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/api/cases/case-visible?attempt_id=absent",
				http.NoBody,
			),
		)
		if actual := response.Code; actual != http.StatusOK {
			t.Fatalf("response.Code = %#v, want %#v; response = %s", actual, http.StatusOK, response.Body.String())
		}
		var value cases.Case
		if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
			t.Fatalf("json.Unmarshal error = %v, want nil", err)
		}
		if actual := value.ID; actual != page.Cases[0].ID {
			t.Fatalf("value.ID = %#v, want %#v", actual, page.Cases[0].ID)
		}
		if actual := value.Title; actual != "Visible alert" {
			t.Fatalf("value.Title = %#v, want %#v", actual, "Visible alert")
		}
		if actual := value.Worked; actual {
			t.Fatalf("value.Worked = %v, want false", actual)
		}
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
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, test.path, http.NoBody)
			fixture.Engine.ServeHTTP(response, request)
			if actual := response.Code; actual != test.status {
				t.Fatalf("response.Code = %#v, want %#v; response = %s", actual, test.status, response.Body.String())
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal error = %v, want nil", err)
			}
			if actual := payload.Code; actual != test.code {
				t.Fatalf("payload.Code = %#v, want %#v", actual, test.code)
			}
			if actual := payload.Field; actual != test.field {
				t.Fatalf("payload.Field = %#v, want %#v", actual, test.field)
			}
		})
	}
}
