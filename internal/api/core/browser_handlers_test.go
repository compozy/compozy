package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/browser"
	"github.com/gin-gonic/gin"
)

type browserHandlerStub struct {
	BrowserService
	actor browser.Actor
}

func (s *browserHandlerStub) Execute(_ context.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	s.actor = a
	return browser.TabSnapshot{TabID: id}, nil
}

func TestBrowserHandlers(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce app access with and without an Origin header", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi"})
		stub := new(browserHandlerStub)
		h.Browser = stub
		router := gin.New()
		for _, op := range []string{"get", "control", "evaluate", "install", "vault-put", "login-resolve", "profile-import", "runtime", "annotation-start", "relay-ticket"} {
			router.POST("/workspaces/:workspace_id/browsers/:tab_id/"+op, h.BrowserOperation(op))
		}
		for _, origin := range []string{"", "https://client.example"} {
			for _, op := range []string{"get", "control", "evaluate", "install", "vault-put", "login-resolve", "profile-import", "runtime", "annotation-start", "relay-ticket"} {
				stub.actor = browser.Actor{}
				ctx := ContextWithAppToken(t.Context(), apptoken.Token{ID: "app-1"})
				req := httptest.NewRequestWithContext(ctx, "POST", "/workspaces/ws/browsers/tab/"+op, http.NoBody)
				req.Header.Set("Origin", origin)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if op == "get" {
					if rec.Code != 200 || !stub.actor.AppAllowed || stub.actor.Kind != browser.ActorApp ||
						stub.actor.IsOperator {
						t.Fatalf("app get = %d %+v", rec.Code, stub.actor)
					}
				} else if rec.Code != 403 || stub.actor.ID != "" || op == "install" && !strings.Contains(rec.Body.String(), "browser_operator_only") {
					t.Fatalf("%s = %d %s", op, rec.Code, rec.Body)
				}
			}
		}
	})
	t.Run("Should reject foreign stream origins before upgrade or ticket consumption", func(t *testing.T) {
		t.Parallel()
		h := NewBaseHandlers(&BaseHandlerConfig{TransportName: "httpapi"})
		h.Browser = new(browserHandlerStub)
		router := gin.New()
		router.GET("/stream", h.StreamBrowser)
		req := httptest.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1/stream", http.NoBody)
		req.Header.Set("Origin", "https://untrusted.example")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatalf("upgrade = %d", rec.Code)
		}
	})
}
