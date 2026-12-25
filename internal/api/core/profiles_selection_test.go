package core_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/gin-gonic/gin"
)

func (sessionProfileServiceStub) ListSelections(context.Context) ([]profilepkg.Selection, error) {
	return []profilepkg.Selection{{
		Lens: profilepkg.SelectionLensGlobal, ProfileID: "profile-marketing",
	}}, nil
}

type noSelectionProfileServiceStub struct {
	sessionProfileServiceStub
}

func (noSelectionProfileServiceStub) ListSelections(context.Context) ([]profilepkg.Selection, error) {
	return nil, nil
}

func TestGetProfileSelectionsReturnsOneStableShape(t *testing.T) {
	t.Parallel()

	t.Run("Should return arrays for the full map and the global lens", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name     string
			service  core.ProfileService
			path     string
			wantNote string
		}{
			{
				name: "full selection map", service: sessionProfileServiceStub{},
				path: "/profiles/selection", wantNote: "archived_remembered_fallback",
			},
			{
				name: "archived remembered global lens", service: sessionProfileServiceStub{},
				path: "/profiles/selection?scope=global", wantNote: "archived_remembered_fallback",
			},
			{
				name: "unstored global lens", service: noSelectionProfileServiceStub{},
				path: "/profiles/selection?scope=global",
			},
		}
		for _, test := range tests {
			t.Run("Should return an array for "+test.name, func(t *testing.T) {
				t.Parallel()

				handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Profiles: test.service})
				engine := gin.New()
				engine.GET("/profiles/selection", handlers.GetProfileSelections)

				response := performRequest(t, engine, http.MethodGet, test.path, nil)
				if response.Code != http.StatusOK {
					t.Fatalf(
						"GET %s status = %d, want %d; body=%s",
						test.path,
						response.Code,
						http.StatusOK,
						response.Body.String(),
					)
				}
				var payload []contract.ProfileSelection
				decodeJSON(t, response.Body.Bytes(), &payload)
				if len(payload) != 1 || payload[0].Scope != contract.ProfileSelectionScopeGlobal ||
					payload[0].Profile != "default" {
					t.Fatalf("GET %s payload = %#v, want one global/default selection", test.path, payload)
				}
				if payload[0].Note != test.wantNote {
					t.Fatalf("GET %s note = %q, want %q", test.path, payload[0].Note, test.wantNote)
				}
			})
		}
	})

	t.Run("Should refuse the retired workspace lens", func(t *testing.T) {
		t.Parallel()

		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Profiles: sessionProfileServiceStub{}})
		engine := gin.New()
		engine.GET("/profiles/selection", handlers.GetProfileSelections)

		response := performRequest(
			t, engine, http.MethodGet, "/profiles/selection?scope=workspace&workspace_id=ws-1", nil,
		)
		assertRetiredWorkspaceLens(t, response)
	})
}

// assertRetiredWorkspaceLens proves that the answer names the scope to use.
func assertRetiredWorkspaceLens(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()

	body := response.Body.String()
	if response.Code != http.StatusBadRequest || !strings.Contains(body, "profile_input_invalid") ||
		!strings.Contains(body, "global") {
		t.Fatalf("response = %d %s, want 400 profile_input_invalid with the global scope", response.Code, body)
	}
}

type selectionWriteProfileServiceStub struct {
	core.ProfileService
}

func (selectionWriteProfileServiceStub) GetByName(_ context.Context, name string) (profilepkg.Profile, error) {
	return profilepkg.Profile{ID: "profile-" + name, Name: name, State: profilepkg.StateActive}, nil
}

func (selectionWriteProfileServiceStub) PutSelection(_ context.Context, selection profilepkg.Selection) error {
	return profilepkg.Lens{Kind: selection.Lens, WorkspaceID: selection.WorkspaceID}.Validate()
}

func TestPutProfileSelectionAcceptsOnlyTheGlobalLens(t *testing.T) {
	t.Parallel()

	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Profiles: selectionWriteProfileServiceStub{}})
	engine := gin.New()
	engine.PUT("/profiles/selection", handlers.PutProfileSelection)

	t.Run("Should store the global lens", func(t *testing.T) {
		t.Parallel()

		response := performRequest(
			t, engine, http.MethodPut, "/profiles/selection", []byte(`{"scope":"global","profile":"marketing"}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("PUT status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
	})

	t.Run("Should refuse the retired workspace lens", func(t *testing.T) {
		t.Parallel()

		response := performRequest(
			t, engine, http.MethodPut, "/profiles/selection",
			[]byte(`{"scope":"workspace","workspace_id":"ws-1","profile":"marketing"}`),
		)
		assertRetiredWorkspaceLens(t, response)
	})
}
