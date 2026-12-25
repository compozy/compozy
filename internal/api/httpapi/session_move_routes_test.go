package httpapi

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/sessionmove"
)

// UT-128 and UT-097. Agent and app-token checks precede any coordinator access.
func TestLocalComputerMovePrincipals(t *testing.T) {
	for _, tc := range []struct {
		name      string
		authorize func(*http.Request) *http.Request
		code      string
		status    int
	}{
		{"Should refuse an agent", func(r *http.Request) *http.Request {
			r.Header.Set(agentidentity.HeaderSessionID, "sess_agent")
			r.Header.Set(agentidentity.HeaderAgent, "fixture")
			return r
		}, "move_operator_only", http.StatusForbidden},
		{"Should refuse an app token", func(r *http.Request) *http.Request {
			return r.WithContext(core.ContextWithAppToken(r.Context(), apptoken.Token{}))
		}, "move_operator_only", http.StatusForbidden},
		{"Should admit the local operator to the coordinator", func(r *http.Request) *http.Request { return r },
			"move_target_not_admitting", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			router := gin.New()
			handlers := &core.BaseHandlers{}
			core.RegisterSessionMoveRoutes(router.Group("/api/session-moves"), handlers)
			core.RegisterSessionReleaseRoutes(router.Group("/api"), handlers)
			router.POST("/api/tools/:id/invoke", handlers.InvokeTool)
			paths := []string{
				"/api/session-moves",
				"/api/session-moves/mv_fixture/cancel",
				"/api/sessions/sess_fixture/release-checkout",
				"/api/session-moves/mv_fixture/confirm",
				"/api/session-moves/requests/mvr_fixture/dismiss",
			}
			invoke := func(path, body string) {
				t.Helper()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
				response := httptest.NewRecorder()
				router.ServeHTTP(response, tc.authorize(req))
				var failure sessionmove.ErrorResponse
				if err := json.Unmarshal(
					response.Body.Bytes(),
					&failure,
				); err != nil || response.Code != tc.status ||
					failure.Code != tc.code {
					t.Fatalf("%s = %d %s, want %d %s", path, response.Code, response.Body, tc.status, tc.code)
				}
			}
			for _, path := range paths {
				invoke(path, "{}")
			}
			if tc.code == "move_operator_only" {
				for _, operation := range []string{"start", "cancel", "release_checkout", "confirm"} {
					id := "compozy__session_computer_move_" + operation
					invoke("/api/tools/"+id+"/invoke", "{}")
					invoke("/api/tools/compozy__tool_call/invoke", `{"input":{"tool_id":"`+id+`"}}`)
				}
			}
		})
	}
}
