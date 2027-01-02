package httpapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type phoneDayCards struct {
	agentinstance.InstanceStore
	profileID string
	revision  int64
}

func (r *phoneDayCards) Get(_ context.Context, id string) (agentinstance.Instance, error) {
	return agentinstance.Instance{ID: id, ProfileID: r.profileID}, nil
}

func (*phoneDayCards) CurrentDay(context.Context, string) (string, error) {
	return "2027-01-02", nil
}

func (r *phoneDayCards) ListDayCards(_ context.Context, id string, _ int) ([]agentinstance.DayCard, error) {
	return []agentinstance.DayCard{{InstanceID: id, Day: "2027-01-01", TimeZone: "Local", Revision: r.revision}}, nil
}

func testMobileOperationGate(t *testing.T) {
	t.Helper()
	t.Run("Should refuse every route outside the mobile operation set for a phone", func(t *testing.T) {
		t.Parallel()
		// IT-030. Safety Invariant 3: a new route without a mobile decision fails this walk.
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		registered := make(map[string]bool)
		for _, route := range router.Routes() {
			registered[route.Method+" "+route.Path] = true
			if _, admitted := remotehost.MobileOperationFor(route.Method, route.Path); admitted {
				if strings.HasPrefix(route.Path, "/api/agent-instance-moves/") ||
					strings.HasPrefix(route.Path, "/api/agent-instances/:id/computer-move") {
					t.Fatalf("phone admitted to an agent move: %s", route.Path)
				}
				continue
			}
			path := remoteRouteFixturePath(route.Path)
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, httptest.NewRequestWithContext(phone, route.Method, path, http.NoBody))
			var payload contract.ErrorPayload
			if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil ||
				reply.Code != http.StatusForbidden || payload.Code != "operation_not_allowed_for_device_kind" {
				t.Fatalf("phone %s %s = HTTP %d %s, want 403 operation_not_allowed_for_device_kind",
					route.Method, route.Path, reply.Code, reply.Body)
			}
		}
		for _, op := range remotehost.MobileOperations {
			if !registered[op.Method+" "+op.Route] {
				t.Fatalf("mobile operation %s %s is not registered on the remote router", op.Method, op.Route)
			}
		}
	})

	t.Run("Should accept a notice receipt only with session scope on a linked phone or desktop", func(t *testing.T) {
		t.Parallel()
		const path = "/api/workspaces/ws-workspace/sessions/sess/notices/seen"
		const body = `{"notice_id":"report:one"}`
		manager := &stubSessionManager{}
		manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
			info := newSessionInfo(id)
			if id == "outside" {
				info.WorkspaceID = "another-workspace"
			}
			return info, nil
		}
		var calls int
		manager.Attention.NoticeSeenFn = func(_ context.Context, sessionID, noticeID string) error {
			if sessionID != "sess" || noticeID != "report:one" {
				t.Fatal(sessionID, noticeID)
			}
			calls++
			return nil
		}
		router := newRemoteOperatorRouter(newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t)), false)
		post := func(ctx context.Context, route string, want int) {
			t.Helper()
			response := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, route, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(response, req)
			if response.Code != want {
				t.Fatalf("receipt %s: %d %s, want %d", route, response.Code, response.Body, want)
			}
		}
		for _, ctx := range []context.Context{
			apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions),
			apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions),
		} {
			post(ctx, path, http.StatusNoContent)
			post(ctx, strings.Replace(path, "/sess/", "/outside/", 1), http.StatusNotFound)
			principal, ok := remotehost.PrincipalFromContext(ctx)
			if !ok {
				t.Fatal("missing device principal")
			}
			delete(principal.Scopes, remoteproto.ScopeSessions)
			post(ctx, path, http.StatusForbidden)
		}
		if calls != 2 {
			t.Fatalf("received %d receipts, want 2", calls)
		}
	})

	t.Run("Should admit only scoped phone reads of the current day card [IT-033]", func(t *testing.T) {
		t.Parallel()
		cards := &phoneDayCards{profileID: store.DefaultProfileID}
		handlers := newHandlers(nil)
		handlers.AgentInstances = &core.AgentInstanceAPI{Store: cards}
		router := newRemoteOperatorRouter(handlers, false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		read := func(query string) *httptest.ResponseRecorder {
			t.Helper()
			response := httptest.NewRecorder()
			router.ServeHTTP(
				response,
				httptest.NewRequestWithContext(phone, http.MethodGet, "/api/agent-instances/a/day-cards"+query, nil),
			)
			return response
		}
		checkCard := func(query string, revision int64) {
			t.Helper()
			cards.revision = revision
			res := read(query)
			var result contract.AgentInstanceDayCardsResponse
			err := json.Unmarshal(res.Body.Bytes(), &result)
			if err != nil || res.Code != http.StatusOK || len(result.DayCards) != 1 ||
				result.Today != "2027-01-02" || result.DayCards[0].TimeZone != "Local" ||
				result.DayCards[0].Revision != revision || result.DayCards[0].InstanceID != "a" {
				t.Fatalf("day card %d: %d %s (%v)", revision, res.Code, res.Body, err)
			}
		}
		checkCard("?limit=1", 1)
		checkCard("?limit=1", 2)
		cards.profileID = "profile-work"
		if res := read("?limit=1"); res.Code != http.StatusNotFound {
			t.Fatalf("foreign day card without all_profiles: %d %s", res.Code, res.Body)
		}
		checkCard("?limit=1&all_profiles=true", 3)
		for _, tc := range []struct{ query, code string }{
			{"?unknown=true", "field_not_allowed_for_device_kind"},
			{"", "remote_scope_denied"},
		} {
			if tc.query == "" {
				principal, ok := remotehost.PrincipalFromContext(phone)
				if !ok {
					t.Fatal("missing phone principal")
				}
				delete(principal.Scopes, remoteproto.ScopeSessions)
			}
			res := read(tc.query)
			var problem contract.ErrorPayload
			if err := json.Unmarshal(
				res.Body.Bytes(),
				&problem,
			); err != nil || res.Code != http.StatusForbidden ||
				problem.Code != tc.code {
				t.Fatalf("expected %s, got %d %s (%v)", tc.code, res.Code, res.Body, err)
			}
		}
	})

	// The remote boundary removes agent credentials. Exercise the same route on the local router.
	t.Run("Should refuse another profile's day card to an agent without access [IT-033]", func(t *testing.T) {
		caller := newSessionInfo("sess-reader")
		handlers := newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t))
		handlers.WorkspaceAccess = apitestutil.StubWorkspaceAccessPolicy{}
		handlers.AgentInstances = &core.AgentInstanceAPI{Store: &phoneDayCards{profileID: "profile-work"}}
		headers := map[string]string{
			agentidentity.HeaderSessionID: caller.ID,
			agentidentity.HeaderAgent:     caller.AgentName,
		}
		const path = "/api/agent-instances/a/day-cards?limit=1&all_profiles=true"
		res := performRequestWithHeaders(t, newTestRouter(t, handlers), http.MethodGet, path, nil, headers)
		var problem contract.ProfileErrorPayload
		decodeJSONResponse(t, res, &problem)
		if res.Code != http.StatusBadRequest || problem.Error.Code != "profile_selection_conflict" {
			t.Fatalf("agent day card read: %d %s", res.Code, res.Body)
		}
	})

	t.Run("Should pass the query and the body of a phone request to the mobile gate", func(t *testing.T) {
		t.Parallel()
		router := newRemoteOperatorRouter(newHandlers(nil), false)
		phone := apitestutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions)
		const path = "/api/workspaces/ws/sessions/sess"
		for _, refused := range []struct{ method, path, body, field string }{
			{http.MethodPatch, "/api/settings/always-on", `{"config":{"inspection":[]}}`, "config.inspection"},
			{http.MethodPatch, "/api/settings/always-on", `{"config":{"monthly_token_limit":0}}`, "config.monthly_token_limit"},
			{http.MethodPost, path + "/notices/seen", `{"notice_id":"a","all_profiles":true}`, "all_profiles"},
			{http.MethodGet, path + "/changes?reveal=true", "", "reveal"},
			{http.MethodPut, path + "/runtime", `{"runtime":{"acp_options":[]}}`, "runtime.acp_options"},
		} {
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, httptest.NewRequestWithContext(
				phone, refused.method, refused.path, strings.NewReader(refused.body),
			))
			var payload contract.ErrorPayload
			if err := json.Unmarshal(reply.Body.Bytes(), &payload); err != nil ||
				reply.Code != http.StatusForbidden || payload.Code != "field_not_allowed_for_device_kind" ||
				payload.Field != refused.field {
				t.Fatalf("phone %s %s = HTTP %d %s, want 403 for the field %s",
					refused.method, refused.path, reply.Code, reply.Body, refused.field)
			}
		}
	})
}
