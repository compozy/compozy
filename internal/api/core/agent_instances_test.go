package core_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/apptoken"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/instancemove"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type instanceGoalService struct {
	core.LoopService
	list func(string, int, int) ([]session.GoalSnapshot, error)
}

func (s instanceGoalService) ListInstanceGoals(
	_ context.Context, id string, limit, offset int,
) ([]session.GoalSnapshot, error) {
	return s.list(id, limit, offset)
}

func TestAgentInstanceGoals(t *testing.T) {
	t.Run("Should authorize the instance before reading each bounded page of linked Goals", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		instance := f.adopt(t, "coder")
		f.Engine.GET("/instances/:id/goals", f.Handlers.ListAgentInstanceGoals)
		path := "/instances/" + instance.ID + "/goals"
		read := func(url string, status int) *httptest.ResponseRecorder {
			t.Helper()
			resp := httptest.NewRecorder()
			f.Engine.ServeHTTP(resp, httptest.NewRequestWithContext(t.Context(), http.MethodGet, url, nil))
			if resp.Code != status || resp.Body.Len() == 0 {
				t.Fatalf("GET %s = %d %s", url, resp.Code, resp.Body)
			}
			return resp
		}
		calls := 0
		f.Handlers.Loops = instanceGoalService{
			list: func(id string, limit, offset int) ([]session.GoalSnapshot, error) {
				calls++
				if id != instance.ID || limit != 2 {
					t.Fatalf("Goal query = %q, limit %d", id, limit)
				}
				row := session.GoalSnapshot{
					InstanceID: id, GoalSessionID: "linked", RunID: "run-1", SharedFolder: true,
					LinkState: "settled", Status: "complete", RunStatus: "done",
					Context: session.GoalContextSnapshot{State: "unknown"},
				}
				switch offset {
				case 0:
					return []session.GoalSnapshot{row, {InstanceID: id}}, nil
				case 1:
					row.InstanceID = "foreign"
					return []session.GoalSnapshot{row}, nil
				default:
					return nil, nil
				}
			},
		}
		f.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		request.Header.Set(agentidentity.HeaderSessionID, "sess-peer")
		request.Header.Set(agentidentity.HeaderAgent, "peer")
		denied := httptest.NewRecorder()
		f.Engine.ServeHTTP(denied, request)
		if denied.Code != http.StatusForbidden ||
			!strings.Contains(denied.Body.String(), agentinstance.ErrForbidden.Error()) {
			t.Fatalf("denied Goal read = %d %s", denied.Code, denied.Body)
		}
		read("/instances/absent/goals", http.StatusNotFound)
		for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=bad"} {
			read(path+query, http.StatusUnprocessableEntity)
		}
		if calls != 0 {
			t.Fatal("invalid requests reached the Goal service")
		}
		var page contract.AgentInstanceGoalsResponse
		testutil.DecodeJSONResponse(t, read(path+"?limit=1", http.StatusOK), &page)
		if len(page.Goals) != 1 || page.Goals[0].GoalSessionID != "linked" || !page.Goals[0].SharedFolder ||
			page.NextOffset == nil || *page.NextOffset != 1 {
			t.Fatalf("linked Goals = %#v", page)
		}
		resp := read(path+"?limit=1&offset=1", http.StatusForbidden)
		if strings.Contains(resp.Body.String(), "linked") {
			t.Fatalf("foreign Goal exposed: %s", resp.Body)
		}
		var empty contract.AgentInstanceGoalsResponse
		testutil.DecodeJSONResponse(t, read(path+"?limit=1&offset=2", http.StatusOK), &empty)
		if empty.Goals == nil || len(empty.Goals) != 0 || empty.NextOffset != nil || calls != 3 {
			t.Fatalf("last page = %#v, reads = %d", empty, calls)
		}
	})
}

func TestAgentInstanceReports(t *testing.T) {
	t.Run("Should limit agent reads to the source and rule of a held item", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "content.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		own, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
			AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		held, _, err := repo.HoldContent(ctx, contentscan.Item{
			InstanceID:      own.ID,
			Source:          "mail",
			SourceRef:       "private-key",
			Rule:            "override",
			ContentRedacted: "private-text",
		})
		if err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:                       "caller",
					AgentName:                "coder",
					ProfileID:                own.ProfileID,
					State:                    session.StateActive,
					EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
				}, nil
			}},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
			AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
				return workspaceaccess.Decision{Allowed: true}, nil
			},
		}
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: repo, Authority: agentinstance.Authority{
			Callers: instanceAPIInputs{instance: own},
		}}
		fixture.Engine.GET("/instances/:id/suspicious-content", fixture.Handlers.AgentInstanceSuspiciousContent)
		fixture.Engine.POST(
			"/instances/:id/suspicious-content/:item_id/release",
			fixture.Handlers.AgentInstanceSuspiciousContent,
		)
		path := "/instances/" + own.ID + "/suspicious-content"
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.Header.Set(agentidentity.HeaderSessionID, "caller")
		req.Header.Set(agentidentity.HeaderAgent, "coder")
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, req)
		var list contract.SuspiciousContentListResponse
		decodeJSON(t, response.Body.Bytes(), &list)
		if response.Code != http.StatusOK || len(list.Items) != 1 || list.Items[0].ID != held.ID ||
			list.Items[0].Source != "mail" || list.Items[0].Rule != "override" {
			t.Fatalf("agent metadata: %d %s", response.Code, response.Body)
		}
		for _, field := range []string{"private-", "content_digest", "content_redacted", "source_ref"} {
			if strings.Contains(response.Body.String(), field) {
				t.Fatalf("agent response exposed %q", field)
			}
		}
		for _, header := range []string{agentidentity.HeaderShellSession, agentidentity.HeaderSessionID} {
			req := httptest.NewRequestWithContext(
				ctx,
				http.MethodPost,
				path+"/"+held.ID+"/release",
				strings.NewReader(`{"decision":"dismiss"}`),
			)
			req.Header.Set(header, "caller")
			resp := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(resp, req)
			if resp.Code != http.StatusForbidden || !strings.Contains(resp.Body.String(), "person_only") {
				t.Fatalf("agent decision = %d %s", resp.Code, resp.Body)
			}
		}
	})

	t.Run("Should refuse agent changes to always-ask rules before target lookup", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			fixture.Engine.Handle(method, "/instances/:id/always-ask", fixture.Handlers.AgentInstanceAlwaysAsk)
			req := httptest.NewRequestWithContext(
				t.Context(),
				method,
				"/instances/missing/always-ask",
				strings.NewReader(`{"subject":"command:git push"}`),
			)
			req.Header.Set(agentidentity.HeaderSessionID, "sess-agent")
			resp := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(resp, req)
			if resp.Code != http.StatusForbidden || !strings.Contains(resp.Body.String(), "person_only") {
				t.Fatalf("%s: %d %s", method, resp.Code, resp.Body)
			}
		}
	})
	t.Run("Should page durable reports and reject a cursor from another instance", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instances := db.Instances()
		input := agentinstance.Instance{
			AgentName:         "coder",
			ProfileID:         store.DefaultProfileID,
			CreatedByKind:     "human",
			PermissionCeiling: "{}",
		}
		first, _, err := instances.AdmitCreate(t.Context(), input, 10)
		if err != nil {
			t.Fatal(err)
		}
		input.AgentName = "other"
		other, _, err := instances.AdmitCreate(t.Context(), input, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"occ:first", "occ:second"} {
			if _, err := db.InstanceReports().
				AppendReport(t.Context(), first.ID, agentinstance.ReportInput{SourceKey: key, Kind: "failure", Payload: []byte(`{"reason":"failed","detail":"provider exited"}`)}); err != nil {
				t.Fatal(err)
			}
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     instances,
			Reports:   db.InstanceReports(),
			Authority: agentinstance.Authority{Callers: instances},
		}
		fixture.Engine.GET("/instances/:id/reports", fixture.Handlers.ListAgentInstanceReports)
		read := func(path string) (int, contract.AgentInstanceReportsResponse) {
			t.Helper()
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), "GET", path, nil))
			var body contract.AgentInstanceReportsResponse
			if response.Code == 200 {
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
			}
			if response.Code >= 400 {
				var failure contract.ErrorPayload
				if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
					t.Fatal(err)
				}
				if failure.Error == "" {
					t.Fatalf("missing error body: %s", response.Body.String())
				}
			}
			return response.Code, body
		}
		if _, err := db.InstanceReports().AppendReport(t.Context(), other.ID, agentinstance.ReportInput{
			Kind:      "delivery_unchecked",
			SourceKey: "turn:delivery:origin:t1",
			Payload: []byte(
				`{"reason":"delivery_check","detail":"Delivery not checked","request_id":"request","origin_session_id":"origin","delivery_state":"unchecked"}`,
			),
		}); err != nil {
			t.Fatal(err)
		}
		code, delivery := read("/instances/" + other.ID + "/reports")
		if code != 200 || len(delivery.Reports) != 1 || delivery.Reports[0].RequestID != "request" ||
			delivery.Reports[0].OriginSessionID != "origin" ||
			delivery.Reports[0].DeliveryState != "unchecked" {
			t.Fatalf("delivery: %d %#v", code, delivery)
		}
		if _, err := db.InstanceReports().AppendReport(t.Context(), other.ID, agentinstance.ReportInput{
			Kind: "activity", SourceKey: "turn:delivery:origin:t2",
			Payload: []byte(`{"reason":"delivery_check","detail":"Delivery state: blocked.","delivery_state":"blocked",
 "gap":"Missing test","next_action":"Run TestBilling","evidence":[{"tool":"edit","status":"ok"}]}`),
		}); err != nil {
			t.Fatal(err)
		}
		code, delivery = read("/instances/" + other.ID + "/reports")
		if code != 200 || len(delivery.Reports) != 2 {
			t.Fatalf("delivery: %d %#v", code, delivery)
		}
		blocked := &delivery.Reports[0]
		if blocked.DeliveryState != "blocked" {
			blocked = &delivery.Reports[1]
		}
		if blocked.DeliveryState != "blocked" || blocked.Gap != "Missing test" ||
			blocked.NextAction != "Run TestBilling" ||
			len(blocked.Evidence) != 1 ||
			blocked.Evidence[0].Tool != "edit" ||
			blocked.Evidence[0].Status != "ok" {
			t.Fatalf("blocked delivery = %+v", blocked)
		}
		status, filtered := read("/instances/" + first.ID + "/reports?state=delivered")
		if status != 200 || len(filtered.Reports) != 0 {
			t.Fatalf("delivered filter: %d %#v", status, filtered)
		}
		status, filtered = read("/instances/" + first.ID + "/reports?state=pending")
		if status != 200 || len(filtered.Reports) != 2 {
			t.Fatalf("pending filter: %d %#v", status, filtered)
		}
		status, _ = read("/instances/" + first.ID + "/reports?state=unknown")
		if status != 422 {
			t.Fatalf("invalid state: %d", status)
		}
		status, page := read("/instances/" + first.ID + "/reports?limit=1")
		if status != 200 || len(page.Reports) != 1 || page.NextCursor == "" {
			t.Fatalf("first page: %d %#v", status, page)
		}
		if page.Reports[0].Detail != "provider exited" || page.Reports[0].OccurrenceID != "first" {
			t.Fatalf("payload: %#v", page.Reports[0])
		}
		status, _ = read("/instances/" + first.ID + "/reports?state=pending&cursor=" + page.NextCursor)
		if status != 422 {
			t.Fatalf("changed cursor filter: %d", status)
		}
		status, next := read("/instances/" + first.ID + "/reports?limit=1&cursor=" + page.NextCursor)
		if status != 200 || len(next.Reports) != 1 || next.Reports[0].ID == page.Reports[0].ID ||
			next.NextCursor != "" {
			t.Fatalf("next page: %d %#v", status, next)
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(
				t.Context(),
				"GET",
				"/instances/"+other.ID+"/reports?cursor="+page.NextCursor,
				nil,
			),
		)
		var denial contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &denial); err != nil {
			t.Fatal(err)
		}
		if response.Code != 422 || denial.Error == "" {
			t.Fatalf("cursor denial: %d %#v", response.Code, denial)
		}
	})
}

type instanceReadFailure struct {
	agentinstance.InstanceStore
	err error
}

var _ agentinstance.InstanceStore = instanceReadFailure{}

func (s instanceReadFailure) Get(context.Context, string) (agentinstance.Instance, error) {
	return agentinstance.Instance{}, s.err
}

func TestAgentInstanceErrorResponses(t *testing.T) {
	// UT-086: domain errors cross the HTTP boundary with stable status and code.
	for _, tc := range []struct {
		name    string
		err     error
		status  int
		message string
	}{
		{"Should report forbidden access", agentinstance.ErrForbidden, 403, "An agent can only act on its own instance, within its limits."},
		{"Should report an archived workspace as a conflict", store.ErrWorkspaceArchived, 409, "This workspace is archived."},
		{"Should report workspace denial", agentinstance.ErrWorkspaceAccessDenied, 403, "This agent can't reach that workspace."},
		{"Should report child adoption", agentinstance.ErrSessionNotRoot, 422, "Only root sessions can be adopted."},
		{"Should report mismatched adoption scope", agentinstance.ErrScopeMismatch, 422, "This session can't be adopted by this agent and profile."},
		{"Should report a manually paused instance", agentinstance.ErrPaused, 409, "This agent is paused. Dry runs still work."},
		{"Should report excessive instance depth", agentinstance.ErrDepth, 403, "An instance created by an agent can't create more instances."},
		{"Should report a missing instance", agentinstance.ErrNotFound, 404, "This agent instance was not found."},
		{"Should report a missing definition", agentinstance.ErrDefinitionMissing, 404, "This agent's definition is gone. Reinstall it to resume. Its memory is kept."},
		{"Should report an existing instance", agentinstance.ErrExists, 409, "This agent already runs in that scope."},
		{"Should report an instance still starting", agentinstance.ErrStarting, 409, "This agent is already starting there."},
		{"Should report the active instance cap", agentinstance.ErrLimit, 429, "You have 7 active always-on agents. Pause one or raise `agents.always_on.max_active_instances`."},
		{"Should report an on demand definition", agentinstance.ErrNotAlwaysOn, 422, "This agent is on-demand. Only always-on agents have instances."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				MaxActiveInstances: 7, Store: instanceReadFailure{err: fmt.Errorf("repository: %w", tc.err)},
			}
			fixture.Engine.GET("/instances/:id", fixture.Handlers.GetAgentInstance)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/instances/missing", nil),
			)
			var body contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			wantCode := tc.err.Error()
			if errors.Is(tc.err, store.ErrWorkspaceArchived) {
				wantCode = "workspace_archived"
			}
			if response.Code != tc.status || body.Code != wantCode || body.Error != tc.message {
				t.Fatalf("response: status=%d body=%#v, want status=%d code=%s", response.Code, body, tc.status, tc.err)
			}
		})
	}
}

func TestAgentInstanceDefinitionDeletion(t *testing.T) {
	for _, state := range []string{"starting", "active", "paused", "archived"} {
		t.Run("Should enforce definition deletion for "+state+" instances", func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			instance, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if state == "archived" {
				if _, err := db.Instances().Archive(t.Context(), instance.ID); err != nil {
					t.Fatal(err)
				}
			} else if state != "starting" {
				if _, err := db.DB().
					ExecContext(t.Context(), "UPDATE agent_instances SET state=? WHERE id=?", state, instance.ID); err != nil {
					t.Fatal(err)
				}
			}
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			path := filepath.Join(fixture.HomePaths.AgentsDir, "coder", compozyconfig.AgentDefinitionFileName)
			if _, err := compozyconfig.CreateAgentDefFile(
				path,
				compozyconfig.AgentDefinitionDraft{
					Name:     "coder",
					Provider: "codex",
					Prompt:   "Preserve this definition.",
				},
				false,
			); err != nil {
				t.Fatal(err)
			}
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
			response := performRequest(t, fixture.Engine, "DELETE", "/agents/coder", nil)
			if state == "archived" {
				var body contract.DeleteAgentResponse
				decodeJSON(t, response.Body.Bytes(), &body)
				if response.Code != 200 || body.Name != "coder" {
					t.Fatalf("delete: %d %#v", response.Code, body)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("definition remains: %v", err)
				}
				return
			}
			var body contract.ErrorPayload
			decodeJSON(t, response.Body.Bytes(), &body)
			if response.Code != 409 || body.Code != "agent_has_instances" {
				t.Fatalf("delete: %d %#v", response.Code, body)
			}
			definition, err := compozyconfig.LoadAgentDefFile(path)
			if err != nil || definition.Prompt != "Preserve this definition." {
				t.Fatalf("definition changed: %#v, %v", definition, err)
			}
		})
	}
}

func TestAgentInstanceDeletionPagination(t *testing.T) {
	t.Run("Should reject deletion when the blocking instance is beyond the first page", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for n := range 101 {
			if _, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{AgentName: fmt.Sprintf("agent-%d", n), ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 101); err != nil {
				t.Fatal(err)
			}
		}
		first, err := db.Instances().
			List(t.Context(), agentinstance.ListQuery{ProfileID: store.DefaultProfileID, AllWorkspaces: true, Limit: 100})
		if err != nil || len(first) != 100 {
			t.Fatalf("first page: %d %v", len(first), err)
		}
		last, err := db.Instances().
			List(t.Context(), agentinstance.ListQuery{ProfileID: store.DefaultProfileID, AllWorkspaces: true, Limit: 100, AfterID: first[99].ID})
		if err != nil || len(last) != 1 {
			t.Fatalf("last page: %#v %v", last, err)
		}
		name := last[0].AgentName
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		path := filepath.Join(fixture.HomePaths.AgentsDir, name, compozyconfig.AgentDefinitionFileName)
		if _, err := compozyconfig.CreateAgentDefFile(
			path,
			compozyconfig.AgentDefinitionDraft{Name: name, Provider: "codex", Prompt: "Keep this agent."},
			false,
		); err != nil {
			t.Fatal(err)
		}
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
		response := performRequest(t, fixture.Engine, "DELETE", "/agents/"+name, nil)
		var body contract.ErrorPayload
		decodeJSON(t, response.Body.Bytes(), &body)
		if response.Code != 409 || body.Code != "agent_has_instances" {
			t.Fatalf("delete past first page: %d %#v", response.Code, body)
		}
		if _, err := compozyconfig.LoadAgentDefFile(path); err != nil {
			t.Fatalf("blocked definition was removed: %v", err)
		}
	})
}

type instanceCheckStub struct {
	request heartbeat.CheckRequest
	result  heartbeat.CheckResult
	dry     bool
	id      string
}

var _ core.AgentInstanceChecker = (*instanceCheckStub)(nil)

func (s *instanceCheckStub) CheckWithOptions(
	_ context.Context,
	request heartbeat.CheckRequest,
) (heartbeat.CheckResult, error) {
	s.request = request
	s.id, s.dry = request.InstanceID, request.Mode == heartbeat.CheckModeDryRun
	return s.result, nil
}

func TestAgentInstanceCheck(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		result     heartbeat.CheckResult
		status     int
		dry        bool
	}{
		{name: "Should default to run", body: `{}`, result: heartbeat.CheckResult{OccurrenceID: "run"}, status: 202},
		{name: "Should accept explicit run", body: `{"mode":"run"}`, result: heartbeat.CheckResult{OccurrenceID: "run"}, status: 202},
		{name: "Should normalize explicit dry runs", body: `{"mode":"dry_run"}`, result: heartbeat.CheckResult{Gate: "would_run"}, status: 200, dry: true},
		{name: "Should admit a bound preview", body: `{"mode":"read_preview","instruction":"Verify A","required_reads":[{"id":"thread","tool":"mcp__fixture__read","expected_args":{"threadId":"A"}}]}`, result: heartbeat.CheckResult{OccurrenceID: "preview", State: "running", Preview: true}, status: 202},
		{name: "Should return a budget gate", body: `{"mode":"read_preview"}`, result: heartbeat.CheckResult{Gate: "daily_budget_paused"}, status: 200},
		{name: "Should reject conflicting modes", body: `{"mode":"read_preview","dry_run":true}`, status: 422},
		{name: "Should reject unknown modes", body: `{"mode":"preview"}`, status: 422},
		{name: "Should reject instructions without preview", body: `{"instruction":""}`, status: 422},
		{name: "Should reject read rules on dry runs", body: `{"mode":"dry_run","required_reads":[]}`, status: 422},
		{name: "Should reject broad selectors", body: `{"mode":"read_preview","required_reads":[{"id":"a","tool":"*"}]}`, status: 422},
		{name: "Should reject duplicate IDs", body: `{"mode":"read_preview","required_reads":[{"id":"a","tool":"mcp__fixture__*"},{"id":"a","tool":"mcp__fixture__read"}]}`, status: 422},
		{name: "Should reject nested arguments", body: `{"mode":"read_preview","required_reads":[{"id":"a","tool":"mcp__fixture__read","expected_args":{"threadId":{}}}]}`, status: 422},
		{name: "Should return an admitted occurrence", body: `{"dry_run":false}`, result: heartbeat.CheckResult{OccurrenceID: "instance_check-test"}, status: 202},
		{name: "Should return a gate without an occurrence", body: `{"dry_run":false}`, result: heartbeat.CheckResult{Gate: "no_slot"}, status: 200},
		{name: "Should forward dry runs and return their gate", body: `{"dry_run":true}`, result: heartbeat.CheckResult{Gate: "would_run"}, status: 200, dry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "check.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			instance, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
			if err != nil {
				t.Fatal(err)
			}
			checker := &instanceCheckStub{result: tc.result}
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Store:     db.Instances(),
				Checks:    checker,
				Authority: agentinstance.Authority{Callers: db.Instances()},
			}
			fixture.Engine.POST("/instances/:id/check", fixture.Handlers.CheckAgentInstance)
			response := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				"POST",
				"/instances/"+instance.ID+"/check",
				strings.NewReader(tc.body),
			)
			req.Header.Set("Content-Type", "application/json")
			fixture.Engine.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if tc.status == 422 {
				if checker.id != "" {
					t.Fatal("invalid request reached the checker")
				}
				return
			}
			if tc.result.Preview &&
				(checker.request.Mode != heartbeat.CheckModeReadPreview || !checker.request.CallerIsOp ||
					checker.request.Instruction != "Verify A" || len(checker.request.RequiredReads) != 1 ||
					checker.request.RequiredReads[0].ExpectedArgs["threadId"] != "A") {
				t.Fatalf("request=%+v", checker.request)
			}
			var body contract.AgentInstanceCheckResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.State != tc.result.State || body.Preview != tc.result.Preview || body.Gate != tc.result.Gate ||
				body.OccurrenceID != tc.result.OccurrenceID ||
				checker.id != instance.ID ||
				checker.dry != tc.dry {
				t.Fatalf("response=%+v call=%+v", body, checker)
			}
		})
	}
}

func TestAgentInstanceCheckAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body    string
		foreign, deny bool
		status        int
	}{
		{"implicit operator run", `{}`, false, false, 403},
		{"explicit operator run", `{"mode":"run"}`, false, false, 403},
		{"legacy dry run", `{"dry_run":true}`, false, false, 200},
		{"explicit dry run", `{"mode":"dry_run"}`, false, false, 200},
		{"owned preview", `{"mode":"read_preview"}`, false, false, 200},
		{"foreign preview", `{"mode":"read_preview"}`, true, false, 403},
		{"unreachable preview", `{"mode":"read_preview"}`, false, true, 403},
	} {
		t.Run("Should authorize "+tc.name+" for an HTTP agent [IT-003]", func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "authority.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			own, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
			if err != nil {
				t.Fatal(err)
			}
			id := own.ID
			if tc.foreign {
				own.ID = "foreign"
			}
			checker := &instanceCheckStub{result: heartbeat.CheckResult{Gate: "no_slot"}}
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						ID:                       "caller",
						AgentName:                "coder",
						ProfileID:                store.DefaultProfileID,
						State:                    session.StateActive,
						EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
					}, nil
				}},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(_ context.Context, r workspaceaccess.Request) (workspaceaccess.Decision, error) {
					if (tc.status == 200 || tc.deny) && !r.ReadOnly {
						t.Error("preview requires read access")
					}
					return workspaceaccess.Decision{Allowed: !tc.deny}, nil
				},
			}
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Store:     db.Instances(),
				Checks:    checker,
				Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: own}},
			}
			fixture.Engine.POST("/instances/:id/check", fixture.Handlers.CheckAgentInstance)
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/instances/"+id+"/check",
				strings.NewReader(tc.body),
			)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set(agentidentity.HeaderSessionID, "caller")
			req.Header.Set(agentidentity.HeaderAgent, "coder")
			rec := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(rec, req)
			if rec.Code != tc.status || (checker.id != "") != (tc.status == 200) || checker.request.CallerIsOp {
				t.Fatalf("status %d %s %+v", rec.Code, rec.Body, checker)
			}
		})
	}
}
func TestAgentInstanceCheckSettings(t *testing.T) {
	t.Run("Should reject a missing checks setting before mutation", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.PATCH("/instances/:id", fixture.Handlers.UpdateAgentInstance)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), "PATCH", "/instances/unknown", strings.NewReader(`{}`)),
		)
		var body contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != 422 || body.Error != "Specify exactly one instance setting." {
			t.Fatalf("response=%d %s", response.Code, response.Body.String())
		}
	})
}

func TestAgentInstanceDailyBudgetSettings(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "budget-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close agent instance budget DB: %v", err)
		}
	})
	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		AgentName: "coder", ProfileID: store.DefaultProfileID,
		CreatedByKind: "human", PermissionCeiling: "{}",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Store: db.Instances(), Authority: agentinstance.Authority{Callers: db.Instances()},
	}
	fixture.Engine.PATCH("/instances/:id", fixture.Handlers.UpdateAgentInstance)
	fixture.Engine.GET("/instances/:id", fixture.Handlers.GetAgentInstance)
	url := "/instances/" + instance.ID
	for _, tc := range []struct {
		name, body string
		wantStatus int
		wantTokens *int64
		wantUSD    *float64
	}{
		{"reject both mutations", `{"checks_enabled":false,"daily_budget":{"tokens":100}}`, 422, nil, nil},
		{"reject invalid cap", `{"daily_budget":{"tokens":-1}}`, 422, nil, nil},
		{"set both caps", `{"daily_budget":{"tokens":100,"usd":1.25}}`, 200, new(int64(100)), new(float64(1.25))},
		{"reject typo without clearing caps", `{"daily_budget":{"token":100}}`, 422, new(int64(100)), new(float64(1.25))},
		{"reject misplaced cap without clearing caps", `{"daily_budget":{},"usd":1.25}`, 422,
			new(int64(100)), new(float64(1.25))},
		{"clear USD but keep tokens", `{"daily_budget":{"tokens":0}}`, 200, new(int64(0)), nil},
		{"clear all caps", `{"daily_budget":{}}`, 200, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := performRequest(t, fixture.Engine, "PATCH", url, []byte(tc.body))
			if resp.Code != tc.wantStatus {
				t.Fatalf("PATCH status=%d body=%s", resp.Code, resp.Body.String())
			}
			get := performRequest(t, fixture.Engine, "GET", url, nil)
			if get.Code != 200 {
				t.Fatalf("GET status=%d body=%s", get.Code, get.Body.String())
			}
			var payload contract.AgentInstanceResponse
			decodeJSON(t, get.Body.Bytes(), &payload)
			if strings.Contains(get.Body.String(), `"Tokens"`) || strings.Contains(get.Body.String(), `"USD"`) {
				t.Fatalf("noncanonical daily budget JSON keys: %s", get.Body.String())
			}
			limits := payload.Instance.DailyBudget
			if limits == nil {
				if tc.wantTokens != nil || tc.wantUSD != nil {
					t.Fatal("configured budget missing from GET")
				}
				return
			}
			if (tc.wantTokens == nil) != (limits.Tokens == nil) ||
				(tc.wantUSD == nil) != (limits.USD == nil) ||
				(tc.wantTokens != nil && *tc.wantTokens != *limits.Tokens) ||
				(tc.wantUSD != nil && *tc.wantUSD != *limits.USD) {
				t.Fatalf("limits=%+v, want tokens=%v usd=%v", limits, tc.wantTokens, tc.wantUSD)
			}
		})
	}
	t.Run("Should replace monthly limits independently and reject invalid edits", func(t *testing.T) {
		for _, tc := range []struct {
			body       string
			status     int
			wantUSD    float64
			wantTokens int64
		}{
			{`{"monthly_budget":{"tokens":200,"usd":12.3456}}`, 200, 12.3456, 200},
			{`{"monthly_budget":{"tokens":-1}}`, 422, 12.3456, 200},
			{`{"monthly_budget":{"token":1}}`, 422, 12.3456, 200},
			{`{"monthly_budget":{},"daily_budget":{}}`, 422, 12.3456, 200},
			{`{"monthly_budget":{"usd":5}}`, 200, 5, 0},
			{`{"monthly_budget":{"tokens":0,"usd":0}}`, 200, 0, 0},
		} {
			response := performRequest(t, fixture.Engine, "PATCH", url, []byte(tc.body))
			if response.Code != tc.status {
				t.Fatalf("PATCH %s: %d %s", tc.body, response.Code, response.Body)
			}
			get := performRequest(t, fixture.Engine, "GET", url, nil)
			var got contract.AgentInstanceResponse
			decodeJSON(t, get.Body.Bytes(), &got)
			if get.Code != 200 || got.Instance.DailyBudget != nil {
				t.Fatalf("GET %d %s", get.Code, get.Body)
			}
			monthly := got.Instance.MonthlyBudget
			if tc.wantUSD == 0 && monthly != nil ||
				tc.wantUSD != 0 &&
					(monthly == nil || monthly.Tokens != tc.wantTokens || monthly.USD != tc.wantUSD || monthly.Month == "") {
				t.Fatalf("%s returned %+v", tc.body, monthly)
			}
		}
	})

	t.Run("Should wake only the resumed monthly budget scope after commit", func(t *testing.T) {
		const mainID = "monthly-resume"
		if err := db.RegisterSession(
			ctx,
			&store.SessionInfo{
				ID:            mainID,
				ProfileID:     instance.ProfileID,
				AgentName:     instance.AgentName,
				Provider:      "codex",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
			},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Instances().BindMain(ctx, instance.ID, mainID); err != nil {
			t.Fatal(err)
		}
		fixture.Engine.POST("/instances/:id/resume", fixture.Handlers.ResumeAgentInstance)
		fixture.Engine.POST("/monthly-budget/resume", fixture.Handlers.ResumeGlobalMonthlyBudget)
		var wakes []string
		fixture.Handlers.AgentInstances.AfterMonthlyResume = func(ctx context.Context, profile, scope string) error {
			status, err := db.Instances().MonthlyBudget(ctx, profile, scope)
			if err != nil || status.Paused || !status.Resumed || profile != instance.ProfileID {
				t.Fatalf("resume status=%+v error=%v", status, err)
			}
			wakes = append(wakes, scope)
			return nil
		}
		for _, scope := range []string{instance.ID, agentinstance.GlobalBudgetScope} {
			now := time.Now()
			if _, err := db.DB().
				ExecContext(ctx, "INSERT INTO monthly_budget_state(profile_id,scope,month,paused_at) VALUES(?,?,?,?)", instance.ProfileID, scope, agentinstance.BudgetMonth(now), now.UnixMicro()); err != nil {
				t.Fatal(err)
			}
			route := url + "/resume"
			if scope == agentinstance.GlobalBudgetScope {
				route = "/monthly-budget/resume"
			}
			response := performRequest(t, fixture.Engine, "POST", route, nil)
			if response.Code != http.StatusOK {
				t.Fatalf("resume=%d %s", response.Code, response.Body)
			}
		}
		if len(wakes) != 2 || wakes[0] != instance.ID || wakes[1] != agentinstance.GlobalBudgetScope {
			t.Fatalf("wakes=%v", wakes)
		}
	})
	t.Run("Should keep paired app credentials from replacing operator limits", func(t *testing.T) {
		request := httptest.NewRequestWithContext(t.Context(), "PATCH", url,
			strings.NewReader(`{"daily_budget":{"tokens":0}}`))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(core.ContextWithAppToken(request.Context(), apptoken.Token{}))
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		var failure contract.ErrorPayload
		decodeJSON(t, response.Body.Bytes(), &failure)
		if response.Code != http.StatusForbidden || failure.Error == "" {
			t.Fatalf("paired app budget update status=%d response=%s", response.Code, response.Body.String())
		}
	})
	fixture.Handlers.AgentInstances.WithDailyBudgetUpdate = func(context.Context, string, bool, func(context.Context) error) error {
		return errors.New("ledger requires recovery")
	}
	blocked := performRequest(t, fixture.Engine, "PATCH", url,
		[]byte(`{"daily_budget":{"tokens":250}}`))
	if blocked.Code != http.StatusInternalServerError {
		t.Fatalf("unsafe budget enable status=%d body=%s", blocked.Code, blocked.Body.String())
	}
	limits, err := db.Instances().DailyBudgetLimits(ctx, instance.ID)
	if err != nil || limits.Tokens != nil || limits.USD != nil {
		t.Fatalf("failed pre-enable reconciliation altered limits: %+v err=%v", limits, err)
	}
	fixture.Handlers.AgentInstances.WithDailyBudgetUpdate = nil
	t.Run(
		"Should keep usage errors local while preserving successful mutations and instance reads",
		func(t *testing.T) {
			now := time.Now()
			fixture.Handlers.AgentInstances.Clock = func() time.Time { return now }
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_daily_budget_usage
			(instance_id, profile_id, day, total_tokens, has_unpriced_usage, invalid)
			VALUES (?, ?, ?, 0, 0, 1)`, instance.ID, instance.ProfileID, store.LocalDay(now)); err != nil {
				t.Fatal(err)
			}
			peer, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
				AgentName: "peer", ProfileID: instance.ProfileID,
				CreatedByKind: "human", PermissionCeiling: "{}",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			for _, method := range []string{"PATCH", "GET"} {
				var body []byte
				if method == "PATCH" {
					body = []byte(`{"daily_budget":{"tokens":250}}`)
				}
				response := performRequest(t, fixture.Engine, method, url, body)
				var payload contract.AgentInstanceResponse
				decodeJSON(t, response.Body.Bytes(), &payload)
				configured := payload.Instance.DailyBudget
				if response.Code != 200 || configured == nil || configured.Tokens == nil ||
					*configured.Tokens != 250 || payload.Instance.DailyBudgetUsage != nil {
					t.Fatalf("%s status=%d response=%s", method, response.Code, response.Body.String())
				}
			}
			page, err := fixture.Handlers.AgentInstances.ListPage(
				ctx,
				agentinstance.ListQuery{
					ProfileID: instance.ProfileID,
					Limit:     10,
				},
				workspaceaccess.ActorRef{Operator: true},
			)
			if err != nil || len(page.Instances) != 2 {
				t.Fatalf("instance page=%+v err=%v", page, err)
			}
			for i := range page.Instances {
				item := &page.Instances[i]
				if item.ID == peer.ID && item.DailyBudget != nil {
					t.Fatalf("peer unexpectedly acquired a budget: %+v", item)
				}
			}
		},
	)
	t.Run("Should return committed caps even when the instance projection cannot reload", func(t *testing.T) {
		api := fixture.Handlers.AgentInstances
		api.ReadPayload = func(context.Context, agentinstance.Instance) (contract.AgentInstancePayload, error) {
			return contract.AgentInstancePayload{}, errors.New("instance projection unavailable")
		}
		t.Cleanup(func() { api.ReadPayload = nil })
		response := performRequest(t, fixture.Engine, "PATCH", url, []byte(`{"daily_budget":{"tokens":125}}`))
		var payload contract.AgentInstanceResponse
		decodeJSON(t, response.Body.Bytes(), &payload)
		configured := payload.Instance.DailyBudget
		if response.Code != http.StatusOK || payload.Instance.ID != instance.ID ||
			configured == nil || configured.Tokens == nil || *configured.Tokens != 125 ||
			payload.Instance.DailyBudgetUsage != nil || payload.Instance.Sources == nil ||
			payload.Instance.ResolvedAppearance == nil {
			t.Fatalf("budget update status=%d body=%s", response.Code, response.Body.String())
		}
		persisted, err := db.Instances().DailyBudgetLimits(ctx, instance.ID)
		if err != nil || persisted.Tokens == nil || *persisted.Tokens != 125 {
			t.Fatalf("persisted caps=%+v err=%v, want 125 tokens", persisted, err)
		}
	})
}

// Invariant: PATCH /agent-instances/:id changes exactly one setting. Only an operator turns skill auto-approve on (an agent gets
// skill_auto_approve_operator_only, an app token the budget path's agent_instance_forbidden), while the
// instance's own agent and app tokens may turn it off.
// Owning layer: api/core instance handler on real SQLite.
func TestAgentInstanceSkillAutoApproveSettings(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "auto-approve-api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close agent instance auto-approve DB: %v", err)
		}
	})
	admit := func(name string) agentinstance.Instance {
		instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
			AgentName: name, ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		return instance
	}
	own, other := admit("coder"), admit("peer")
	fixture := newHandlerFixture(t,
		&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
			return &session.Info{
				ID: "caller", AgentName: "coder", ProfileID: store.DefaultProfileID, State: session.StateActive,
				EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
			}, nil
		}},
		testutil.StubObserver{}, testutil.StubWorkspaceService{})
	fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
		AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
			return workspaceaccess.Decision{Allowed: true}, nil
		},
	}
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Store: db.Instances(), Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: own}},
		CheckSettings: instanceCheckSettingsRepo{db.Instances()},
	}
	fixture.Engine.PATCH("/instances/:id", fixture.Handlers.UpdateAgentInstance)
	fixture.Engine.GET("/instances/:id", fixture.Handlers.GetAgentInstance)
	patch := func(t *testing.T, id, mode, body string) (*httptest.ResponseRecorder, contract.ErrorPayload) {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), "PATCH", "/instances/"+id, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		switch mode {
		case "agent":
			request.Header.Set(agentidentity.HeaderSessionID, "caller")
			request.Header.Set(agentidentity.HeaderAgent, "coder")
		case "shell":
			request.Header.Set(agentidentity.HeaderShellSession, "caller")
		case "app":
			request = request.WithContext(core.ContextWithAppToken(request.Context(), apptoken.Token{}))
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		var failure contract.ErrorPayload
		if response.Code != http.StatusOK {
			decodeJSON(t, response.Body.Bytes(), &failure)
		}
		return response, failure
	}
	stored := func(t *testing.T, id string) agentinstance.Instance {
		t.Helper()
		instance, err := db.Instances().Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return instance
	}

	t.Run("Should reserve per-instance automation switches for the operator", func(t *testing.T) {
		if !own.FollowUpsEnabled || !own.AutoMemoryEnabled {
			t.Fatal("new instance automation was off")
		}
		for _, name := range []string{"follow_ups_enabled", "auto_memory_enabled"} {
			body := fmt.Sprintf(`{%q:false}`, name)
			for _, actor := range []string{"agent", "shell", "app"} {
				response, failure := patch(t, own.ID, actor, body)
				if response.Code != http.StatusForbidden || failure.Code != "person_only" {
					t.Fatalf("%s %s = %d %s", actor, name, response.Code, response.Body.String())
				}
			}
			response, _ := patch(t, own.ID, "operator", body)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"`+name+`":false`) {
				t.Fatalf("%s: %d %s", name, response.Code, response.Body.String())
			}
			current := stored(t, own.ID)
			if current.FollowUpsEnabled || current.AutoMemoryEnabled != (name == "follow_ups_enabled") {
				t.Fatalf("switches %+v", current)
			}
		}
		if peer := stored(t, other.ID); !peer.AutoMemoryEnabled || !peer.FollowUpsEnabled {
			t.Fatal("changed another instance")
		}
	})
	t.Run("Should refuse the own agent turning auto-approve on [UT-029]", func(t *testing.T) {
		response, failure := patch(t, own.ID, "agent", `{"skill_auto_approve":true}`)
		if response.Code != http.StatusForbidden || failure.Code != "skill_auto_approve_operator_only" ||
			failure.Error != "only an operator can turn on skill auto-approve" {
			t.Fatalf("agent on status=%d body=%s", response.Code, response.Body.String())
		}
		if stored(t, own.ID).SkillAutoApprove {
			t.Fatal("an agent turned skill auto-approve on")
		}
	})

	t.Run("Should refuse an app token turning auto-approve on like a budget change [UT-089]", func(t *testing.T) {
		response, failure := patch(t, own.ID, "app", `{"skill_auto_approve":true}`)
		budget, budgetFailure := patch(t, own.ID, "app", `{"daily_budget":{"tokens":0}}`)
		if response.Code != http.StatusForbidden || failure.Code != "agent_instance_forbidden" ||
			failure.Error != "An agent can only act on its own instance, within its limits." ||
			budget.Code != response.Code || budgetFailure.Code != failure.Code || budgetFailure.Error != failure.Error {
			t.Fatalf("app on status=%d body=%s; budget status=%d body=%s",
				response.Code, response.Body.String(), budget.Code, budget.Body.String())
		}
		if stored(t, own.ID).SkillAutoApprove {
			t.Fatal("an app token turned skill auto-approve on")
		}
		if on, _ := patch(t, own.ID, "operator", `{"skill_auto_approve":true}`); on.Code != http.StatusOK ||
			!stored(t, own.ID).SkillAutoApprove {
			t.Fatalf("operator on status=%d body=%s", on.Code, on.Body.String())
		}
		if off, _ := patch(t, own.ID, "app", `{"skill_auto_approve":false}`); off.Code != http.StatusOK ||
			stored(t, own.ID).SkillAutoApprove {
			t.Fatalf("app off status=%d body=%s", off.Code, off.Body.String())
		}
	})

	t.Run("Should let an operator turn it on and the own agent turn it off [IT-005 UT-028]", func(t *testing.T) {
		on, _ := patch(t, own.ID, "operator", `{"skill_auto_approve":true}`)
		var payload contract.AgentInstanceResponse
		decodeJSON(t, on.Body.Bytes(), &payload)
		if on.Code != http.StatusOK || !payload.Instance.SkillAutoApprove {
			t.Fatalf("operator on status=%d body=%s", on.Code, on.Body.String())
		}
		get := performRequest(t, fixture.Engine, "GET", "/instances/"+own.ID, nil)
		if !strings.Contains(get.Body.String(), `"skill_auto_approve":true`) {
			t.Fatalf("GET after on = %s", get.Body.String())
		}
		off, _ := patch(t, own.ID, "agent", `{"skill_auto_approve":false}`)
		if off.Code != http.StatusOK || stored(t, own.ID).SkillAutoApprove {
			t.Fatalf("own agent off status=%d body=%s", off.Code, off.Body.String())
		}
	})

	t.Run("Should require exactly one field and keep each field on its own setter [UT-087]", func(t *testing.T) {
		const message = "Specify exactly one instance setting."
		for _, body := range []string{
			`{}`,
			`{"checks_enabled":false,"skill_auto_approve":true}`,
			`{"follow_ups_enabled":false,"auto_memory_enabled":true}`,
			`{"daily_budget":{"tokens":5},"skill_auto_approve":true}`,
			`{"checks_enabled":false,"daily_budget":{"tokens":5},"skill_auto_approve":true}`,
		} {
			response, failure := patch(t, own.ID, "operator", body)
			if response.Code != http.StatusUnprocessableEntity || failure.Code != "" || failure.Error != message {
				t.Fatalf("PATCH %s status=%d body=%s", body, response.Code, response.Body.String())
			}
			current := stored(t, own.ID)
			if current.SkillAutoApprove || current.ChecksEnabled != own.ChecksEnabled {
				t.Fatalf("rejected PATCH %s changed the instance: %+v", body, current)
			}
		}
		if limits, err := db.Instances().DailyBudgetLimits(ctx, own.ID); err != nil || limits.Tokens != nil {
			t.Fatalf("rejected PATCH set a budget: %+v %v", limits, err)
		}
		if response, _ := patch(t, own.ID, "operator", `{"checks_enabled":false}`); response.Code != http.StatusOK ||
			stored(t, own.ID).ChecksEnabled || stored(t, own.ID).SkillAutoApprove {
			t.Fatalf("checks PATCH status=%d body=%s", response.Code, response.Body.String())
		}
		if response, _ := patch(
			t,
			own.ID,
			"operator",
			`{"daily_budget":{"tokens":5}}`,
		); response.Code != http.StatusOK ||
			stored(t, own.ID).SkillAutoApprove {
			t.Fatalf("budget PATCH status=%d body=%s", response.Code, response.Body.String())
		}
		for _, caller := range []string{"agent", "shell"} {
			response, failure := patch(t, other.ID, caller, `{"skill_auto_approve":false}`)
			if response.Code != http.StatusForbidden || failure.Code != "agent_instance_forbidden" {
				t.Fatalf("other instance off from %s status=%d body=%s", caller, response.Code, response.Body.String())
			}
		}
	})
}

// The idle main has no session-level attention. Its instance can still own a child approval.
type idleMainManager struct {
	laterHandlerSessionManager
}

func (m *idleMainManager) MarkAttentionSeenWithOptions(
	ctx context.Context,
	id string,
	opts session.AttentionSeenOptions,
) (*session.Info, error) {
	info, err := m.MarkAttentionSeen(ctx, id)
	if err == nil && opts.CheckMain != nil {
		err = opts.CheckMain(info)
	}
	return info, err
}

func TestAgentInstanceAway(t *testing.T) {
	t.Run("Should exempt deadlines and access failures during a hold [UT-010]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		now := time.Date(2026, 11, 12, 15, 0, 0, 0, time.UTC)
		clock := func() time.Time { return now }
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "pace.db"), globaldb.WithClock(clock))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		start := instance.CreatedAt.Add(-time.Hour).UnixMicro()
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_proposal_outcomes
		(report_id,proposal_index,instance_id,kind,outcome,at) VALUES
		('first',0,?1,'source/mail','seen',?2), ('first',0,?1,'source/mail','dismissed',?2+1),
		('second',0,?1,'source/mail','seen',?2+2), ('second',0,?1,'source/mail','dismissed',?2+3)`,
			instance.ID, start); err != nil {
			t.Fatal(err)
		}
		api := &core.AgentInstanceAPI{Store: repo, Reports: db.InstanceReports(), Clock: clock}
		appendReport := func(key, body string) agentinstance.Report {
			t.Helper()
			row, err := api.Reports.AppendReport(ctx, instance.ID, agentinstance.ReportInput{
				SourceKey: "occ:" + key, Kind: "proposal", Payload: []byte(body),
			})
			if err != nil {
				t.Fatal(err)
			}
			return row
		}
		first := appendReport("held", `{"proposals":[{"title":"A","body":"A","item_keys":["source:mail:1"]}]}`)
		now = now.Add(time.Minute)
		mixed := appendReport("mixed", `{"proposals":[
		{"title":"B","body":"B","kind":"source/mail"},
		{"title":"Due","body":"Due","kind":"source/mail","item_keys":["source:follow_ups:due"]},
		{"title":"Login","body":"Login","kind":"source/mail","item_keys":["source:mail:failing:login_expired"]}]}`)
		for _, tc := range []struct {
			report   agentinstance.Report
			decision string
		}{
			{first, agentinstance.NoticeHeldKind}, {mixed, agentinstance.NoticeSent},
		} {
			notice, err := repo.Notice(ctx, instance.ID, "report:"+tc.report.ID)
			if err != nil || notice.Decision != tc.decision || notice.Counted {
				t.Fatalf("notice %+v: %v", notice, err)
			}
		}
		away, err := api.Away(ctx, instance.ID)
		if err != nil || len(away.Reports) != 1 || away.Reports[0].ID != mixed.ID ||
			len(away.Reports[0].Proposals) != 3 || away.Reports[0].Proposals[0].HeldUntil == nil ||
			away.Reports[0].Proposals[2].HeldUntil != nil ||
			away.Reports[0].Proposals[1].HeldUntil != nil {
			t.Fatalf("mixed report lost original proposal indices: %+v %v", away, err)
		}
		page, err := api.ReportsPage(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
		if err != nil || len(page.Reports) != 2 || page.Reports[0].Proposals[0].HeldUntil == nil {
			t.Fatalf("history did not preserve held report: %+v %v", page, err)
		}
		if _, err := repo.MarkSeen(ctx, instance.ID, agentinstance.LocalOperator, mixed.CreatedAt); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Minute)
		if err := repo.ReleaseProposalKind(ctx, instance.ID, "source/mail"); err != nil {
			t.Fatal(err)
		}
		away, err = api.Away(ctx, instance.ID)
		if err != nil || len(away.Reports) != 2 {
			t.Fatalf("released reports %+v %v", away, err)
		}
		key := away.Reports[0].Proposals[0].GroupKey
		if key == "" || away.Reports[1].Proposals[0].GroupKey != key ||
			away.Reports[1].Proposals[1].GroupKey != "" ||
			away.Reports[1].Proposals[2].GroupKey != "" {
			t.Fatalf("released group = %+v", away.Reports)
		}
	})
	t.Run("Should require explicit acknowledgement for an approval on a child of an idle main", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "approval.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for _, id := range []string{"main", "child"} {
			if err := db.RegisterSession(ctx, &store.SessionInfo{
				ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder", Provider: "codex",
				State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
			}); err != nil {
				t.Fatal(err)
			}
		}
		instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human",
		}, "main", 10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET parent_session_id='main',lineage_kind='spawn' WHERE id='child'"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: "approval", SessionID: "child", Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "approval", CreatedAt: instance.CreatedAt,
		}); err != nil {
			t.Fatal(err)
		}
		api := &core.AgentInstanceAPI{
			Store: db.Instances(), Clock: func() time.Time { return instance.CreatedAt.Add(time.Minute) },
		}
		manager := &idleMainManager{}
		manager.seenFn = func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, InstanceID: instance.ID, ProfileID: instance.ProfileID,
				WorkspaceID: instance.WorkspaceID, AgentName: instance.AgentName, State: session.StateActive}, nil
		}
		_, err = core.MarkSessionOccurrence(ctx, manager, api, "main", session.AttentionSeenOptions{})
		if refusal, ok := errors.AsType[*session.AttentionRequiresActionError](
			err,
		); !ok ||
			refusal.Blocker != session.AttentionBlockerPendingPermission {
			t.Fatalf("implicit mark: %v", err)
		}
		for _, dryRun := range []bool{true, false} {
			var result session.AttentionSeenResult
			_, err = core.MarkSessionOccurrence(ctx, manager, api, "main", session.AttentionSeenOptions{
				AcknowledgeBlockers: true, DryRun: dryRun, Result: &result,
			})
			if err != nil || !result.Marked || !result.Acknowledged {
				t.Fatalf("mark with preview=%t: %+v, %v", dryRun, result, err)
			}
			if visible, err := db.Instances().NeedsAttention(ctx, instance.ID); err != nil || visible != dryRun {
				t.Fatalf("preview=%t, attention=%t, %v", dryRun, visible, err)
			}
		}
		if a, err := db.GetSessionAttention(ctx, "child"); err != nil || a.PendingPermissionCount != 1 {
			t.Fatalf("child approval changed: %+v, %v", a, err)
		}
	})
	t.Run("Should keep reads passive and hide seen reports after marking", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "away.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().
			AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{SourceKey: "turn:away-report", Kind: "failure", Payload: []byte(`{"reason":"failed","detail":"provider exited"}`)})
		if err != nil {
			t.Fatal(err)
		}
		for id, result := range map[string]string{"event-quiet": "quiet", "event-skipped": "skipped"} {
			_, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at) VALUES (?,'','coder',?,'timer',?,'digest_empty',?,'2099-01-01T00:00:00Z')`, id, instance.ID, result, store.FormatTimestamp(report.CreatedAt))
			if err != nil {
				t.Fatal(err)
			}
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Reports:   db.InstanceReports(),
			Authority: agentinstance.Authority{Callers: db.Instances()},
		}
		at := report.CreatedAt.Add(time.Second)
		fixture.Handlers.Now = func() time.Time { return at }
		other, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "other", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 105 {
			id, result, timestamp := instance.ID, "quiet", at
			if i == 102 {
				timestamp = at.Add(time.Second)
			}
			if i == 103 {
				id = other.ID
			}
			if i == 104 {
				result = "failed"
			}
			if _, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at) VALUES (?,'','coder',?,'timer',?,'quiet',?,?)`, fmt.Sprintf("quiet-%03d", i), id, result, store.FormatTimestamp(timestamp), store.FormatTimestamp(at.Add(time.Hour))); err != nil {
				t.Fatal(err)
			}
		}
		updates := 0
		fixture.Handlers.AgentInstances.AfterSeen = func(_ context.Context, got agentinstance.Instance, _ []store.SessionAttentionCommit) {
			if got.ID != instance.ID {
				t.Errorf("updated instance=%q", got.ID)
			}
			updates++
		}
		fixture.Engine.GET("/instances/:id/away", fixture.Handlers.GetAgentInstanceAway)
		fixture.Engine.POST("/instances/:id/away", fixture.Handlers.MarkAgentInstanceSeen)
		denied := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/instances/"+instance.ID+"/away", nil)
		request.Header.Set("X-Compozy-Shell-Session", "caller")
		fixture.Engine.ServeHTTP(denied, request)
		if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "person_only") ||
			updates != 0 {
			t.Fatalf("agent mark seen: %d %s, updates=%d", denied.Code, denied.Body, updates)
		}
		visible, err := db.InstanceReports().AppendReport(t.Context(), other.ID, agentinstance.ReportInput{
			SourceKey: "occ:visible",
			Kind:      "proposal",
			Payload:   []byte(`{"proposals":[{"title":"Review","body":"Evidence","item_keys":["source:mail:1"]}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		impression := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			impression,
			httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/instances/"+other.ID+"/away",
				strings.NewReader(`{"items":[{"report_id":"`+visible.ID+`","proposal_index":0}]}`),
			),
		)
		seen, err := db.Instances().LastSeen(t.Context(), other.ID, agentinstance.LocalOperator)
		if err != nil || seen != nil || updates != 0 || impression.Code != http.StatusOK {
			t.Fatalf("impression=%s seen=%v updates=%d error=%v", impression.Body, seen, updates, err)
		}
		kinds, err := db.Instances().ProposalKinds(t.Context(), other.ID)
		if err != nil || len(kinds) != 1 || kinds[0].Seen != 1 {
			t.Fatalf("proposal impressions=%+v error=%v", kinds, err)
		}
		for _, method := range []string{"GET", "POST", "GET"} {
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), method, "/instances/"+instance.ID+"/away", nil),
			)
			if response.Code != 200 {
				t.Fatalf("%s: %d %s", method, response.Code, response.Body.String())
			}
			var body contract.AgentInstanceAwayResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if method == "GET" && body.LastSeenAt == nil {
				if body.QuietCheckIns != 104 || len(body.Reports) != 1 || body.Reports[0].ID != report.ID {
					t.Fatalf("unseen body = %+v", body)
				}
				seen, err := db.Instances().LastSeen(t.Context(), instance.ID, agentinstance.LocalOperator)
				if err != nil || seen != nil {
					t.Fatalf("GET changed seen: %v %v", seen, err)
				}
			} else {
				if method == "GET" && body.QuietCheckIns != 1 {
					t.Fatalf("quiet after seen=%d", body.QuietCheckIns)
				}
				if body.LastSeenAt == nil || !body.LastSeenAt.Equal(at) || len(body.Reports) != 0 {
					t.Fatalf("seen body = %+v", body)
				}
			}
		}
		if updates != 1 {
			t.Fatalf("catalog updates=%d", updates)
		}
		if attention, err := db.Instances().NeedsAttention(t.Context(), instance.ID); err != nil || attention {
			t.Fatalf("attention after HTTP acknowledgement=%v, %v", attention, err)
		}
		// Marking the main uses the instance receipt even if the session itself is idle.
		api := fixture.Handlers.AgentInstances
		api.Clock = func() time.Time { return at.Add(2 * time.Second) }
		api.ReadCatalog = func(_ context.Context, ids []string, _ bool) ([]store.SessionInstanceProjection, error) {
			if len(ids) != 1 || ids[0] != instance.ID {
				t.Fatalf("instance lookup: %v", ids)
			}
			return []store.SessionInstanceProjection{{MainID: "main", Signal: store.SessionInstanceSignal{
				InstanceID:  instance.ID,
				ProfileID:   instance.ProfileID,
				AgentName:   instance.AgentName,
				WorkspaceID: instance.WorkspaceID,
				Column:      store.SessionBoardNeedsYou,
				ReportAt:    new(at),
			}}}, nil
		}
		manager := &laterHandlerSessionManager{seenFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID:          id,
				InstanceID:  instance.ID,
				ProfileID:   instance.ProfileID,
				AgentName:   instance.AgentName,
				WorkspaceID: instance.WorkspaceID,
				State:       session.StateActive,
			}, nil
		}}
		var result session.AttentionSeenResult
		if _, err := core.MarkSessionOccurrence(
			t.Context(),
			manager,
			api,
			"main",
			session.AttentionSeenOptions{Result: &result},
		); err != nil || !result.Marked ||
			updates != 2 {
			t.Fatalf("main acknowledgement %+v, updates %d, %v", result, updates, err)
		}
		if seen, err := db.Instances().
			LastSeen(t.Context(), instance.ID, agentinstance.LocalOperator); err != nil || seen == nil ||
			!seen.Equal(api.Clock()) {
			t.Fatalf("main seen at %v, %v", seen, err)
		}
	})
}

func TestAgentInstanceAllProfilesLens(t *testing.T) {
	t.Run(
		"Should read another profile's instance under all profiles but refuse to write through it",
		func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "lens.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			// The fixture acts as default; the instance belongs to another profile.
			foreign := "uuuuuuuuuuuuuuuuuuuuuuuuuu"
			if _, err := db.DB().ExecContext(
				t.Context(),
				`INSERT INTO profiles(id,name,color,icon,state,created_at) VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', ?)`,
				foreign, store.FormatTimestamp(time.Now()),
			); err != nil {
				t.Fatal(err)
			}
			instance, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: foreign, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
			if err != nil {
				t.Fatal(err)
			}
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Store:     db.Instances(),
				Reports:   db.InstanceReports(),
				Authority: agentinstance.Authority{Callers: db.Instances()},
			}
			fixture.Engine.GET("/instances/:id/away", fixture.Handlers.GetAgentInstanceAway)
			fixture.Engine.POST("/instances/:id/away", fixture.Handlers.MarkAgentInstanceSeen)
			root := "/instances/:id/reports/:report_id/"
			fixture.Engine.POST(root+"pick", fixture.Handlers.PickAgentInstanceProposal)
			fixture.Engine.POST(root+"dismiss", fixture.Handlers.DismissAgentInstanceProposal)
			fixture.Engine.POST(root+"snooze", fixture.Handlers.SnoozeAgentInstanceProposal)
			fixture.Engine.POST(root+"unsnooze", fixture.Handlers.UnsnoozeAgentInstanceProposal)
			for _, verb := range []string{"pick", "dismiss", "snooze", "unsnooze"} {
				res := performRequest(
					t,
					fixture.Engine,
					"POST",
					"/instances/"+instance.ID+"/reports/missing/"+verb,
					[]byte(`{"proposal":0}`),
				)
				if res.Code != 404 || !strings.Contains(res.Body.String(), "agent_instance_not_found") {
					t.Fatalf("foreign %s: %d %s", verb, res.Code, res.Body)
				}
			}
			serve := func(method, query string) *httptest.ResponseRecorder {
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
					t.Context(), method, "/instances/"+instance.ID+"/away"+query, nil,
				))
				return response
			}
			if response := serve("GET", ""); response.Code != 404 {
				t.Fatalf("scoped read: %d %s, want the foreign instance hidden", response.Code, response.Body.String())
			}
			if response := serve("GET", "?all_profiles=true"); response.Code != 200 {
				t.Fatalf("aggregate read: %d %s", response.Code, response.Body.String())
			}
			response := serve("POST", "?all_profiles=true")
			if response.Code != 400 ||
				!strings.Contains(response.Body.String(), "all_profiles is only available for reads") {
				t.Fatalf(
					"aggregate write: %d %s, want the read-only lens refusal",
					response.Code,
					response.Body.String(),
				)
			}
			seen, err := db.Instances().LastSeen(t.Context(), instance.ID, agentinstance.LocalOperator)
			if err != nil || seen != nil {
				t.Fatalf("refused write changed seen: %v %v", seen, err)
			}
		},
	)
}

// Activity authorization belongs to the HTTP read boundary; aggregation uses real SQLite.
type activityReachPolicy struct{}

var _ workspaceaccess.Policy = activityReachPolicy{}

func (activityReachPolicy) Authorize(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
	return workspaceaccess.Decision{
		Allowed: req.Target.Kind == workspaceaccess.TargetAggregate || req.Target.WorkspaceID == "allowed",
		Source:  workspaceaccess.SourceAgentGrant,
	}, nil
}

func TestAgentInstanceActivityReach(t *testing.T) {
	t.Run("Should preserve internal error masking and reject invalid workspace input", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"list", "label", "invalid", "resolve"} {
			t.Run("Should classify "+kind+" failure", func(t *testing.T) {
				t.Parallel()
				db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "errors.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := db.Close(context.Background()); err != nil {
						t.Error(err)
					}
				})
				fixture := newHandlerFixture(
					t,
					&testutil.StubSessionManager{},
					testutil.StubObserver{},
					testutil.StubWorkspaceService{
						ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
							if kind == "list" {
								return nil, errors.New("private catalog cause")
							}
							return []workspacepkg.Workspace{{ID: "allowed"}}, nil
						},
						ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
							if kind == "invalid" {
								return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
							}
							return workspacepkg.ResolvedWorkspace{}, errors.New("private resolve cause")
						},
					},
				)
				fixture.Handlers.MaskInternalErrors = true
				fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
				fixture.Engine.GET("/activity/:name", fixture.Handlers.GetAgentActivity)
				fixture.Engine.POST("/activity", fixture.Handlers.BatchAgentActivity)
				workspace := "allowed"
				want := 500
				if kind == "invalid" || kind == "resolve" {
					workspace = "missing"
				}
				if kind == "invalid" {
					want = 422
				}
				for _, method := range []string{"GET", "POST"} {
					target := "/activity/coder?workspace=" + workspace
					body := ""
					if method == "POST" {
						target = "/activity"
						body = `{"items":[{"name":"coder","workspaces":["` + workspace + `"]}]}`
					}
					request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
					request.Header.Set("Content-Type", "application/json")
					response := httptest.NewRecorder()
					fixture.Engine.ServeHTTP(response, request)
					if response.Code != want {
						t.Fatalf("%s %s status=%d body=%s", kind, method, response.Code, response.Body.String())
					}
					if want == 500 &&
						(!strings.Contains(response.Body.String(), "Internal Server Error") || strings.Contains(response.Body.String(), "private")) {
						t.Fatalf("unmasked failure: %s", response.Body.String())
					}
					if want == 422 && !strings.Contains(response.Body.String(), "invalid activity request") {
						t.Fatalf("invalid input body=%s", response.Body.String())
					}
				}
			})
		}
	})

	t.Run("Should serve sparse activity from mixed telemetry events", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "sparse.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.DB().ExecContext(ctx, "ATTACH DATABASE ? AS seed", db.Path()+".telemetry.db"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, `WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<100)
          INSERT INTO seed.event_summaries(id,profile_id,workspace_id,agent_name,type,timestamp,content_json)
          SELECT 'unit-'||x, ?, '', CASE WHEN x<=10 THEN 'sparse' ELSE 'busy' END, 'thought', '2026-11-01T12:00:00Z', '{"text":"retained telemetry payload"}' FROM n`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, "DETACH DATABASE seed"); err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
		fixture.Handlers.Now = func() time.Time { return time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC) }
		fixture.Engine.GET("/api/agents/:name/activity", fixture.Handlers.GetAgentActivity)
		fixture.Engine.POST("/api/agents/activity", fixture.Handlers.BatchAgentActivity)

		request := httptest.NewRequestWithContext(ctx, "GET", "/api/agents/sparse/activity", nil)
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		if response.Code != 200 {
			t.Fatalf("read status=%d body=%s", response.Code, response.Body.String())
		}
		var result agentinstance.Activity
		decodeJSON(t, response.Body.Bytes(), &result)
		if len(result.BusyByHour) != 1 || result.BusyByHour[0].Events != 10 {
			t.Fatalf("sparse activity=%+v", result)
		}

		batchReq := httptest.NewRequestWithContext(
			ctx,
			"POST",
			"/api/agents/activity",
			strings.NewReader(
				`{"days":14,"items":[{"name":"sparse","workspaces":["@user"]},{"name":"quiet-a","workspaces":["@user"]}]}`,
			),
		)
		batchReq.Header.Set("Content-Type", "application/json")
		batchResp := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(batchResp, batchReq)
		if batchResp.Code != 200 {
			t.Fatalf("team batch status=%d body=%s", batchResp.Code, batchResp.Body.String())
		}
	})

	t.Run(
		"Should isolate activity by caller profile and authorized workspace and return empty arrays",
		func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "activity.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.Local)
			foreign := "uuuuuuuuuuuuuuuuuuuuuuuuuu"
			if _, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO profiles(id,name,color,icon,state,created_at) VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', ?)`, foreign, store.FormatTimestamp(now)); err != nil {
				t.Fatal(err)
			}
			for _, row := range []struct {
				profile, workspace string
				tokens             int64
			}{
				{store.DefaultProfileID, "allowed", 10}, {store.DefaultProfileID, "denied", 20}, {foreign, "allowed", 40}, {store.DefaultProfileID, "", 80},
			} {
				if err := db.UpsertTokenUsageDaily(
					t.Context(),
					store.TokenUsageDailyUpdate{
						ProfileID:   row.profile,
						WorkspaceID: row.workspace,
						AgentName:   "coder",
						Day:         store.LocalDay(now),
						TotalTokens: &row.tokens,
						CostStatus:  store.TokenCostStatusIncluded,
						CostSource:  store.TokenCostSourceNone,
					},
				); err != nil {
					t.Fatal(err)
				}
			}
			lists, resolves := 0, 0

			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						ID:                       "caller",
						AgentName:                "coder",
						ProfileID:                store.DefaultProfileID,
						WorkspaceID:              "allowed",
						State:                    session.StateActive,
						EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
					}, nil
				}},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{
					ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
						lists++
						return []workspacepkg.Workspace{{ID: "allowed"}, {ID: "denied"}}, nil
					},
					ResolveFn: func(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
						resolves++
						return workspacepkg.ResolvedWorkspace{ID: id, Name: id}, nil
					},
				},
			)
			fixture.Handlers.Now = func() time.Time { return now }
			fixture.Handlers.WorkspaceAccess = activityReachPolicy{}
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{Store: db.Instances()}
			fixture.Engine.GET("/activity/:name", fixture.Handlers.GetAgentActivity)
			fixture.Engine.POST("/activity", fixture.Handlers.BatchAgentActivity)
			for _, body := range []string{
				`{"days":30,"items":[{"name":"coder","workspaces":["allowed","denied","@user"]},{"name":"coder","workspaces":["denied"]},{"name":"empty","workspaces":["allowed"]}]}`,
			} {
				req := httptest.NewRequestWithContext(t.Context(), "POST", "/activity", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, req)
				var got contract.AgentActivityBatchResponse
				if response.Code != 200 {
					t.Fatalf("batch status=%d body=%s", response.Code, response.Body.String())
				}
				decodeJSON(t, response.Body.Bytes(), &got)
				if len(got.Activities) != 3 || len(got.Activities[0].CostByProject) != 1 ||
					got.Activities[0].CostByProject[0].Tokens != 10 ||
					len(got.Activities[1].CostByProject) != 0 ||
					len(got.Activities[2].CostByProject) != 0 {
					t.Fatalf("batch reach leak: %+v", got)
				}
			}

			if lists != 1 || resolves != 1 {
				t.Fatalf("batch repeated workspace reads: lists=%d resolves=%d", lists, resolves)
			}

			// Invariant: an explicit workspace restricts the already-authorized activity set.
			for _, tc := range []struct {
				name, query  string
				wantActivity bool
			}{
				{"coder", "", true}, {"empty", "", false},
				{"coder", "?workspace=allowed", true}, {"coder", "?workspace=denied", false},
			} {
				req := httptest.NewRequestWithContext(t.Context(), "GET", "/activity/"+tc.name+tc.query, nil)
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, req)
				var body agentinstance.Activity
				if response.Code != 200 {
					t.Fatalf("activity status=%d body=%s", response.Code, response.Body.String())
				}
				decodeJSON(t, response.Body.Bytes(), &body)
				if body.ReportsByDay == nil || body.BusyByHour == nil || body.CostByProject == nil {
					t.Fatalf("null arrays: %+v", body)
				}
				if tc.wantActivity {
					if len(body.CostByProject) != 1 || body.CostByProject[0].Tokens != 10 ||
						body.CostByProject[0].WorkspaceID != "allowed" {
						t.Fatalf("scope leak: %+v", body)
					}
				} else if len(body.CostByProject) != 0 || len(body.ReportsByDay) != 0 || len(body.BusyByHour) != 0 {
					t.Fatalf("invented activity: %+v", body)
				}
			}
		},
	)
}

func TestAgentInstanceReadFacets(t *testing.T) {
	// Invariant: authorized instance reads expose durable spend and held-input counts.
	// Owning layer/canonical suite: instance API projection, TestAgentInstanceReadFacets.
	t.Run("Should expose unattended turns and held wakes", func(t *testing.T) {
		t.Parallel()
		api := core.AgentInstanceAPI{
			UnattendedTurnLimit: 300,
			WakeState: func(context.Context, string) (heartbeat.InstanceWakeState, error) {
				return heartbeat.InstanceWakeState{UnattendedTurns: 300}, nil
			},
			HeldWakes: func(context.Context, string) (int64, error) { return 7, nil },
		}
		payload, err := api.Payload(t.Context(), agentinstance.Instance{ID: "paused", State: "paused"})
		if err != nil || payload.UnattendedTurns != 300 || payload.UnattendedTurnLimit != 300 ||
			payload.HeldWakes != 7 {
			t.Fatalf("spend projection = %+v, %v", payload, err)
		}
	})
	// Invariant: authorized rows fill pages and only a visible successor creates a cursor.
	// Owner: instance API projection; canonical suite: TestAgentInstanceReadFacets.
	t.Run("Should page after authorization and omit a full terminal cursor", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "pages.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for _, name := range []string{"one", "two", "three"} {
			if _, _, err := db.Instances().
				AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: name, PermissionCeiling: "{}", CreatedByKind: "human"}, 10); err != nil {
				t.Fatal(err)
			}
		}
		query := agentinstance.ListQuery{ProfileID: store.DefaultProfileID, Limit: 3}
		rows, err := db.Instances().List(t.Context(), query)
		if err != nil {
			t.Fatal(err)
		}
		api := core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: rows[2]}},
		}
		operator, err := api.ListPage(t.Context(), query, workspaceaccess.ActorRef{Operator: true})
		if err != nil || len(operator.Instances) != 3 || operator.NextCursor != "" {
			t.Fatalf("operator=%+v error=%v", operator, err)
		}
		query.Limit = 1
		caller, err := api.ListPage(
			t.Context(),
			query,
			workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: "caller"},
		)
		if err != nil || len(caller.Instances) != 1 || caller.Instances[0].ID != rows[2].ID || caller.NextCursor != "" {
			t.Fatalf("caller=%+v error=%v", caller, err)
		}
	})
	t.Run("Should resolve Global instance mains for session facet exclusions", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "facets.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		const foreignProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if _, err := db.DB().ExecContext(
			t.Context(),
			`INSERT INTO profiles (id, name, color, icon, state, created_at) VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', ?)`,
			foreignProfile,
			store.FormatTimestamp(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)),
		); err != nil {
			t.Fatal(err)
		}
		var callerInstance agentinstance.Instance
		for _, seed := range []struct{ name, profileID string }{
			{"attention", store.DefaultProfileID},
			{"quiet", store.DefaultProfileID},
			{"foreign", foreignProfile},
		} {
			instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
				ProfileID: seed.profileID, AgentName: seed.name, PermissionCeiling: "{}", CreatedByKind: "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if seed.name == "quiet" {
				callerInstance = instance
			}
			if err := db.RegisterSession(t.Context(), new(store.SessionInfo{
				ProfileID: seed.profileID, ID: "main-" + seed.name,
				AgentName: seed.name, Provider: "claude", RuntimeStatus: store.SessionRuntimeUnbound,
				State: "active",
			})); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().ExecContext(t.Context(),
				`UPDATE agent_instances SET main_session_id=?,
				 state=CASE WHEN agent_name='attention' THEN 'paused' ELSE 'active' END,
				 pause_reason=CASE WHEN agent_name='attention' THEN 'fatigue' ELSE '' END WHERE id=?`, "main-"+seed.name, instance.ID); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			name        string
			query       string
			flag        bool
			archived    bool
			agentCaller bool
			wantMainIDs []string
			attention   int
		}{
			{
				name: "Should exclude Global mains in User scope", query: "workspace_id=@user",
				flag: true, wantMainIDs: []string{"main-attention", "main-quiet"}, attention: 1,
			},
			{
				name: "Should exclude Global mains in All projects", query: "all_workspaces=true",
				flag: true, wantMainIDs: []string{"main-attention", "main-quiet"}, attention: 1,
			},
			{
				name:  "Should count only instances matched by the repeatable agent facet",
				query: "all_workspaces=true&agents=quiet", flag: true,
				wantMainIDs: []string{"main-attention", "main-quiet"},
			},
			{
				name:  "Should count only instances outside the negated agent facet",
				query: "all_workspaces=true&agents=quiet&agents_match=is_not", flag: true,
				wantMainIDs: []string{"main-attention", "main-quiet"}, attention: 1,
			},
			{
				name:  "Should exclude Global mains in an explicit User aggregate",
				query: "all_workspaces=true&workspace_ids=@user", flag: true,
				wantMainIDs: []string{"main-attention", "main-quiet"}, attention: 1,
			},
			{
				name:  "Should exclude Global mains when All projects omits archived projects",
				query: "all_workspaces=true", flag: true, archived: true,
				wantMainIDs: []string{"main-attention", "main-quiet"}, attention: 1,
			},
			{
				name:  "Should keep Global instances outside a project-only aggregate",
				query: "all_workspaces=true&workspace_ids=ws-project", flag: true,
			},
			{
				name:  "Should preserve the default aggregate when the flag is omitted",
				query: "all_workspaces=true", attention: 1,
			},
			{
				name:  "Should preserve the narrowed aggregate when exclusion is false",
				query: "all_workspaces=true&workspace_ids=@user&exclude_instance_main=false",
			},
			{
				name:        "Should exclude in-scope mains even when a granted agent cannot list their instances",
				query:       "all_workspaces=true&all_profiles=true",
				flag:        true,
				agentCaller: true,
				wantMainIDs: []string{"main-attention", "main-foreign", "main-quiet"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				workspaces := testutil.StubWorkspaceService{}
				if tc.archived {
					workspaces.ListFn = func(context.Context) ([]workspacepkg.Workspace, error) {
						return []workspacepkg.Workspace{{ID: "ws-archived", ArchivedAt: new(time.Time{})}}, nil
					}
				}
				fixture := newHandlerFixture(t, &testutil.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						return &session.Info{
							ID: id, AgentName: callerInstance.AgentName, ProfileID: callerInstance.ProfileID,
							State: session.StateActive, EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
						}, nil
					},
					ListPageFn: func(_ context.Context, q session.ListQuery) (session.ListPage, error) {
						mainIDs := slices.Sorted(slices.Values(q.InstanceMainIDs))
						if !q.ExcludeInstanceMain || !slices.Equal(mainIDs, tc.wantMainIDs) {
							t.Fatalf("listed main exclusions: %+v", q)
						}
						return session.ListPage{Limit: 1}, nil
					},
					CatalogFacetsFn: func(_ context.Context, q session.ListQuery) (store.SessionCatalogFacetResult, error) {
						mainIDs := slices.Sorted(slices.Values(q.InstanceMainIDs))
						if q.ExcludeInstanceMain != tc.flag || !slices.Equal(mainIDs, tc.wantMainIDs) {
							t.Fatalf("facet main exclusions: %+v", q)
						}
						return store.SessionCatalogFacetResult{Facets: store.SessionCatalogFacets{All: 7}}, nil
					},
				}, testutil.StubObserver{}, workspaces)
				fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
					Store:     db.Instances(),
					Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: callerInstance}},
					ReadPayload: func(context.Context, agentinstance.Instance) (contract.AgentInstancePayload, error) {
						t.Fatal("facets hydrated the full instance payload")
						return contract.AgentInstancePayload{}, nil
					},
					ReadCatalog: db.Instances().InstanceCatalog,
				}
				if tc.agentCaller {
					fixture.Handlers.Profiles = &workspaceHintProfileServiceStub{
						ProfileService: sessionProfileServiceStub{},
						profiles: []profilepkg.WithCounts{
							{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
							{ID: foreignProfile, Name: "foreign", State: profilepkg.StateActive},
						},
					}
					fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
						AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
							return workspaceaccess.Decision{
								Allowed: true,
								Source:  workspaceaccess.SourceAgentGrant,
							}, nil
						},
					}
				}
				fixture.Engine.GET("/facets", fixture.Handlers.ListSessionFacets)
				fixture.Engine.GET("/list", fixture.Handlers.ListSessions)
				read := func(path string) *httptest.ResponseRecorder {
					t.Helper()
					request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
					if tc.agentCaller {
						request.Header.Set(agentidentity.HeaderSessionID, "main-quiet")
						request.Header.Set(agentidentity.HeaderAgent, callerInstance.AgentName)
					}
					response := httptest.NewRecorder()
					fixture.Engine.ServeHTTP(response, request)
					return response
				}
				query := tc.query
				if tc.flag {
					query += "&exclude_instance_main=true"
					readCatalog := fixture.Handlers.AgentInstances.ReadCatalog
					fixture.Handlers.AgentInstances.ReadCatalog = func(context.Context, []string, bool) ([]store.SessionInstanceProjection, error) {
						return nil, errors.New("instance attention unavailable")
					}
					listed := read("/list?" + query)
					fixture.Handlers.AgentInstances.ReadCatalog = readCatalog
					var page contract.SessionCatalogResponse
					decodeJSON(t, listed.Body.Bytes(), &page)
					if listed.Code != http.StatusOK || page.Page.Limit != 1 {
						t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
					}
				}
				response := read("/facets?" + query)
				var body contract.SessionCatalogFacetsResponse
				decodeJSON(t, response.Body.Bytes(), &body)
				if response.Code != http.StatusOK || body.Facets.All != 7 ||
					body.Facets.InstancesNeedingAttention != tc.attention ||
					len(body.ByWorkspace) != tc.attention || len(body.ByProfile) != tc.attention {
					t.Fatalf("facets: %d %+v", response.Code, body)
				}
				if tc.attention > 0 &&
					(body.ByWorkspace[0].WorkspaceID != "" ||
						body.ByWorkspace[0].Facets.InstancesNeedingAttention != 1 ||
						body.ByProfile[0].ProfileID != store.DefaultProfileID ||
						body.ByProfile[0].Facets.InstancesNeedingAttention != 1) {
					t.Fatalf("instance attention groups: %+v", body)
				}
			})
		}
	})
}

func TestAgentInstanceCheckIns(t *testing.T) {
	testQuietCheckInReads(t)
	t.Run("Should return check-ins, a next cursor and one occurrence with proposals", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"event-a", "event-b"} {
			_, err := db.DB().
				ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,instance_id,source,result,reason,detail,created_at,expires_at) VALUES (?,'','coder',?,'timer','skipped','quiet','Bounded audit detail','2026-11-01T00:00:00Z','2026-11-02T00:00:00Z')`, id, instance.ID)
			if err != nil {
				t.Fatal(err)
			}
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: db.Instances()},
		}
		fixture.Engine.GET("/instances/:id/check-ins", fixture.Handlers.ListAgentInstanceCheckIns)
		cursor := ""
		for _, want := range []string{"event-b", "event-a"} {
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(
					t.Context(),
					"GET",
					"/instances/"+instance.ID+"/check-ins?limit=1&cursor="+cursor,
					nil,
				),
			)
			var body contract.AgentInstanceCheckInsResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(body.CheckIns) != 1 || body.CheckIns[0].ID != want ||
				body.CheckIns[0].Detail != "Bounded audit detail" {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
			cursor = body.NextCursor
		}
		if cursor != "" {
			t.Fatalf("terminal cursor = %s", cursor)
		}
		if _, err := db.DB().ExecContext(
			t.Context(),
			`UPDATE agent_heartbeat_wake_events SET occurrence_id='occ-b' WHERE id='event-b'`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(
			t.Context(),
			`INSERT INTO agent_instance_reports (id,instance_id,source_key,kind,payload,created_at) VALUES ('arpt-b',?,'occ:occ-b','proposal','{"proposals":[{"title":"a"},{"title":"b"}]}','2026-11-01T00:00:00Z')`,
			instance.ID,
		); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(
				t.Context(),
				"GET",
				"/instances/"+instance.ID+"/check-ins?occurrence=occ-b",
				nil,
			),
		)
		var body contract.AgentInstanceCheckInsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || len(body.CheckIns) != 1 || body.CheckIns[0].ID != "event-b" ||
			body.CheckIns[0].Proposals.Waiting != 2 {
			t.Fatalf("occurrence response = %d %s", response.Code, response.Body.String())
		}
	})
}

func TestAgentInstanceCheckProjection(t *testing.T) {
	t.Run("Should expose persisted check state and profile capacity across reads and updates", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "projection.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(
			t.Context(),
			agentinstance.Instance{
				AgentName:         "coder",
				ProfileID:         store.DefaultProfileID,
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			7,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := repo.AdmitCreate(
			t.Context(),
			agentinstance.Instance{
				AgentName:         "other",
				ProfileID:         store.DefaultProfileID,
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			7,
		); err != nil {
			t.Fatal(err)
		}
		const last = "2026-11-01T12:00:00Z"
		const next = "2026-11-01T13:00:00Z"
		if _, err := db.DB().
			ExecContext(t.Context(), `UPDATE agent_instance_wake_state SET last_wake_at=?, next_wake_at=?, quiet_streak=3, failure_streak=2 WHERE instance_id=?`, last, next, instance.ID); err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Service: &agentinstance.Service{}, Store: repo, WakeState: repo.WakeState, CountActive: repo.CountActive,
			MaxActiveInstances: 7, FatigueLimit: 4, CheckSettings: instanceCheckSettingsRepo{repo},
		}
		fixture.Engine.GET("/instances", fixture.Handlers.ListAgentInstances)
		fixture.Engine.GET("/instances/:id", fixture.Handlers.GetAgentInstance)
		fixture.Engine.PATCH("/instances/:id", fixture.Handlers.UpdateAgentInstance)
		assertPayload := func(payload *contract.AgentInstancePayload, enabled bool) {
			t.Helper()
			if payload.ID != instance.ID || payload.ChecksEnabled != enabled || payload.LastWakeAt != last ||
				payload.NextWakeAt != next ||
				payload.QuietStreak != 3 ||
				payload.FailureStreak != 2 ||
				payload.FatigueLimit != 4 {
				t.Fatalf("unexpected check projection: %+v", payload)
			}
		}
		response := performRequest(t, fixture.Engine, "GET", "/instances?agent=coder&state=starting&limit=1", nil)
		if response.Code != 200 {
			t.Fatalf("list: %d %s", response.Code, response.Body.String())
		}
		var list contract.AgentInstanceListResponse
		decodeJSON(t, response.Body.Bytes(), &list)
		if len(list.Instances) != 1 || list.ActiveCount != 2 || list.MaxActiveInstances != 7 {
			t.Fatalf("filtered capacity: %+v", list)
		}
		assertPayload(&list.Instances[0], true)
		for _, method := range []string{"GET", "PATCH", "GET"} {
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(
					t.Context(),
					method,
					"/instances/"+instance.ID,
					strings.NewReader(`{"checks_enabled":false}`),
				),
			)
			if response.Code != 200 {
				t.Fatalf("%s: %d %s", method, response.Code, response.Body.String())
			}
			var body contract.AgentInstanceResponse
			decodeJSON(t, response.Body.Bytes(), &body)
			current, err := repo.Get(t.Context(), instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			assertPayload(&body.Instance, current.ChecksEnabled)
		}
		current, err := repo.Get(t.Context(), instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.ChecksEnabled {
			t.Fatal("checks remained enabled after PATCH")
		}
		fixture.Handlers.AgentInstances.ReadPayload = func(_ context.Context, i agentinstance.Instance) (contract.AgentInstancePayload, error) {
			payload := core.AgentInstancePayload(i)
			payload.Provider = "gemini"
			return payload, nil
		}
		for _, code := range []string{"triage_unsupported", "triage_config_unavailable", "incomplete_read", "quiet"} {
			fixture.Handlers.AgentInstances.WakeState = func(context.Context, string) (heartbeat.InstanceWakeState, error) {
				return heartbeat.InstanceWakeState{LatestTriageReason: code, LastReason: "quiet_window"}, nil
			}
			rec := performRequest(t, fixture.Engine, http.MethodGet, "/instances/"+instance.ID, nil)
			var response contract.AgentInstanceResponse
			decodeJSON(t, rec.Body.Bytes(), &response)
			got := response.Instance.TriageRemediation
			if rec.Code != 200 {
				t.Fatalf("diagnostics %d %s", rec.Code, rec.Body)
			}
			if code == "quiet" || code == "incomplete_read" {
				if got != nil {
					t.Fatalf("stale remediation %+v", got)
				}
			} else if got == nil || got.Code != code || got.CurrentProvider != "gemini" || !slices.Equal(got.SuggestedProviders, []string{"claude", "codex", "opencode"}) {
				t.Fatalf("remediation %+v", got)
			}
		}
	})
}

type instanceCheckSettingsRepo struct{ repo *globaldb.InstanceRepo }

var _ core.AgentInstanceCheckSettings = instanceCheckSettingsRepo{}

func (r instanceCheckSettingsRepo) SetChecks(
	ctx context.Context,
	id string,
	enabled bool,
) (agentinstance.Instance, error) {
	return r.repo.SetChecks(ctx, id, enabled, time.Hour)
}

func TestAgentInstanceApprovalAdmission(t *testing.T) {
	for _, mode := range []string{"operator", "approve-all", "approve-reads", "deny-all"} {
		t.Run("Should enforce instance approval for "+mode, func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "approval.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			repo := db.Instances()
			instance, _, err := repo.AdmitCreate(
				t.Context(),
				agentinstance.Instance{
					AgentName:         "coder",
					ProfileID:         store.DefaultProfileID,
					CreatedByKind:     "human",
					PermissionCeiling: "{}",
				},
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			boundary := instanceAPIInputs{instance: instance}
			service, err := agentinstance.NewService(
				agentinstance.WithStore(repo),
				agentinstance.WithAdmission(boundary),
				agentinstance.WithMainSessions(boundary),
				agentinstance.WithActiveLimit(10),
			)
			if err != nil {
				t.Fatal(err)
			}
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						ID:                   "caller",
						AgentName:            "coder",
						ProfileID:            store.DefaultProfileID,
						State:                session.StateActive,
						EffectivePermissions: mode,
					}, nil
				}},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Service:   service,
				Store:     repo,
				Authority: agentinstance.Authority{Callers: boundary},
			}
			fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
					return workspaceaccess.Decision{Allowed: true}, nil
				},
			}
			fixture.Engine.POST("/instances", fixture.Handlers.CreateAgentInstance)
			fixture.Engine.DELETE("/instances/:id", fixture.Handlers.ArchiveAgentInstance)
			fixture.Engine.POST("/instances/:id/unarchive", fixture.Handlers.UnarchiveAgentInstance)
			allowed := mode == "operator" || mode == "approve-all"
			for _, operation := range []string{"create", "archive", "unarchive"} {
				method, path := "POST", "/instances"
				switch operation {
				case "archive":
					method, path = "DELETE", path+"/"+instance.ID
				case "unarchive":
					path += "/" + instance.ID + "/unarchive"
				}
				req := httptest.NewRequestWithContext(
					t.Context(),
					method,
					path,
					strings.NewReader(`{"agent":"coder","workspace":"@user"}`),
				)
				if mode != "operator" {
					req.Header.Set(agentidentity.HeaderSessionID, "caller")
					req.Header.Set(agentidentity.HeaderAgent, "coder")
				}
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, req)
				switch {
				case !allowed:
					var body contract.ErrorPayload
					decodeJSON(t, response.Body.Bytes(), &body)
					if response.Code != 403 || body.Code != "tool_approval_required" ||
						!strings.Contains(body.Error, "compozy__agent_instance_"+operation) {
						t.Fatalf("denial: %d %s", response.Code, response.Body.String())
					}
				case operation == "create":
					var body contract.ErrorPayload
					decodeJSON(t, response.Body.Bytes(), &body)
					if response.Code != 422 || body.Code != agentinstance.ErrNotAlwaysOn.Error() {
						t.Fatalf("definition admission: %d %s", response.Code, response.Body.String())
					}
				case operation == "unarchive":
					var body contract.AgentInstanceResponse
					decodeJSON(t, response.Body.Bytes(), &body)
					if response.Code != http.StatusOK || body.Instance.ID != instance.ID ||
						body.Instance.State != "active" {
						t.Fatalf("unarchive: %d %s", response.Code, response.Body.String())
					}
				case response.Code != 204:
					t.Fatalf("archive: %d %s", response.Code, response.Body.String())
				default:
					archived, err := repo.Get(t.Context(), instance.ID)
					if err != nil || archived.ArchivedAt == nil {
						t.Fatalf("archive state: %+v, %v", archived, err)
					}
				}
			}
			current, err := repo.Get(t.Context(), instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.ArchivedAt != nil || (!allowed && current.State != instance.State) {
				t.Fatalf("unexpected instance state: %+v", current)
			}
			if mode != "operator" {
				return
			}
			restore := func() *httptest.ResponseRecorder {
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
					"/instances/"+instance.ID+"/unarchive", nil))
				return response
			}
			repeated := restore()
			var restored contract.AgentInstanceResponse
			decodeJSON(t, repeated.Body.Bytes(), &restored)
			if repeated.Code != http.StatusOK || restored.Instance.ID != instance.ID ||
				restored.Instance.State != "active" {
				t.Fatalf("repeat unarchive: %d %s", repeated.Code, repeated.Body.String())
			}
			if _, err := repo.Archive(t.Context(), instance.ID); err != nil {
				t.Fatal(err)
			}
			if _, created, err := repo.AdmitCreate(t.Context(), instance, 10); err != nil || !created {
				t.Fatalf("replacement: created=%v err=%v", created, err)
			}
			conflict := restore()
			var payload contract.ErrorPayload
			decodeJSON(t, conflict.Body.Bytes(), &payload)
			if conflict.Code != http.StatusConflict || payload.Code != "agent_instance_conflict" {
				t.Fatalf("restore with replacement: %d %s", conflict.Code, conflict.Body.String())
			}
		})
	}
}

type instanceAPIInputs struct {
	db *globaldb.GlobalDB
	agentinstance.Admission
	instance agentinstance.Instance
}

func (i instanceAPIInputs) ResolveCreate(
	_ context.Context,
	req agentinstance.CreateRequest,
) (agentinstance.Instance, error) {
	if i.db != nil {
		return agentinstance.Instance{
			AgentName:         req.Agent,
			ProfileID:         req.Profile,
			WorkspaceID:       req.Workspace,
			PermissionCeiling: "{}",
			CreatedByKind:     "human",
		}, nil
	}
	return agentinstance.Instance{}, agentinstance.ErrNotAlwaysOn
}
func (instanceAPIInputs) ValidateResume(context.Context, agentinstance.Instance) error { return nil }

func (i instanceAPIInputs) Start(ctx context.Context, req agentinstance.StartMainSession) (string, error) {
	if i.db != nil {
		info := store.SessionInfo{
			ID:            "sess-api-created-main",
			ProfileID:     req.Instance.ProfileID,
			AgentName:     req.Instance.AgentName,
			State:         "starting",
			RuntimeStatus: store.SessionRuntimeUnbound,
			SessionType:   "user",
		}
		_, err := i.db.RegisterInstanceSession(ctx, &(info), req.Instance.ID, nil)
		return info.ID, err
	}
	return "", errors.New("unexpected session start")
}
func (i instanceAPIInputs) Stop(context.Context, string) error {
	return errors.New("unexpected session stop")
}
func (i instanceAPIInputs) CheckMain(context.Context, string) error { return nil }
func (i instanceAPIInputs) InstanceCaller(context.Context, string) (agentinstance.Caller, error) {
	return agentinstance.Caller{
		InstanceID: i.instance.ID,
		AgentName:  i.instance.AgentName,
		ProfileID:  i.instance.ProfileID,
	}, nil
}

func (i instanceAPIInputs) OriginatingInstanceID(context.Context, string) (string, error) {
	return i.instance.ID, nil
}

var _ agentinstance.Admission = instanceAPIInputs{}
var _ agentinstance.MainSessionStarter = instanceAPIInputs{}
var _ agentinstance.CallerReader = instanceAPIInputs{}

func TestAgentInstanceCreateResult(t *testing.T) {
	t.Run("Should distinguish new creation from an idempotent repeat", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "create.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		boundary := instanceAPIInputs{db: db}
		service, err := agentinstance.NewService(
			agentinstance.WithStore(db.Instances()),
			agentinstance.WithAdmission(boundary),
			agentinstance.WithMainSessions(boundary),
			agentinstance.WithActiveLimit(1),
		)
		if err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Service:   service,
			Store:     db.Instances(),
			WakeState: db.Instances().WakeState,
		}
		fixture.Engine.POST("/instances", fixture.Handlers.CreateAgentInstance)
		id := ""
		for attempt, status := range []int{201, 200} {
			response := performRequest(
				t,
				fixture.Engine,
				"POST",
				"/instances",
				[]byte(`{"agent":"coder","workspace":"@user"}`),
			)
			if response.Code != status {
				t.Fatalf("create: %d %s", response.Code, response.Body.String())
			}
			var body contract.AgentInstanceResponse
			decodeJSON(t, response.Body.Bytes(), &body)
			if body.Instance.Created != (attempt == 0) || body.Instance.MainSessionID != "sess-api-created-main" ||
				body.Instance.State != "active" {
				t.Fatalf("create response: %+v", body)
			}
			if attempt == 0 {
				id = body.Instance.ID
			} else if body.Instance.ID != id {
				t.Fatalf("repeat changed identity: %s / %s", id, body.Instance.ID)
			}
			var envelope map[string]map[string]any
			decodeJSON(t, response.Body.Bytes(), &envelope)
			if _, exists := envelope["instance"]["created"]; !exists {
				t.Fatal("created flag omitted")
			}
		}
		var count int
		if err := db.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM sessions").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("main sessions = %d", count)
		}
	})
}

// Invariant: the read of the agent switch gives the named choices of an agent and no other part of its
// definition, because a remote device without the settings permission can call it.
// Owning layer/canonical suite: agent and instance API projection, TestSessionAgentChoices.
func TestSessionAgentChoices(t *testing.T) {
	const private = "sentinel-private"
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "choices.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	instances := make(map[string]agentinstance.Instance)
	for _, name := range []string{"reviewer", "scribe"} {
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: name, PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		instances[name] = instance
	}
	if err := db.RegisterSession(t.Context(), new(store.SessionInfo{
		ProfileID: store.DefaultProfileID, ID: "main-reviewer", AgentName: "reviewer", Provider: "codex",
		RuntimeStatus: store.SessionRuntimeUnbound, State: "active",
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(t.Context(),
		`UPDATE agent_instances SET main_session_id='main-reviewer' WHERE id=?`, instances["reviewer"].ID); err != nil {
		t.Fatal(err)
	}
	env := compozyconfig.SessionEnv{"GH_TOKEN": {Ref: "env:SENTINEL_PRIVATE"}}
	newEngine := func(t *testing.T) http.Handler {
		t.Helper()
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID: id, AgentName: "scribe", ProfileID: store.DefaultProfileID, State: session.StateActive,
				}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.AgentCatalog = stubAgentCatalog{agents: []compozyconfig.AgentDef{
			{Name: "scribe", Provider: "codex", Model: "gpt-5", Prompt: private},
			{
				Name: "reviewer", DisplayName: "Reviewer", Kind: compozyconfig.AgentKindAlwaysOn,
				Provider: "codex", Model: "gpt-5", ReasoningEffort: "high",
				Description: private, Prompt: private, SourcePath: "/" + private + "/AGENT.md",
				Command: "codex --profile " + private, SessionEnv: env,
				Permissions:     string(compozyconfig.PermissionModeApproveReads),
				PermissionRules: []compozyconfig.PermissionRule{{Path: private + "/**", Decision: "deny"}},
				MCPServers:      []compozyconfig.MCPServer{{Name: private, Command: private}},
				FallbackChain: []compozyconfig.RoleFallback{{
					Provider: "claude", Model: "claude-opus", ReasoningEffort: "medium", Speed: "fast",
					Command: "claude --profile " + private, SessionEnv: env,
				}},
			},
		}}
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: instances["scribe"]}},
		}
		fixture.Engine.GET("/sessions/agent-choices", fixture.Handlers.ListSessionAgentChoices)
		return fixture.Engine
	}

	t.Run("Should give the agents, their routes and the always-on mains", func(t *testing.T) {
		t.Parallel()
		response := performRequest(t, newEngine(t), http.MethodGet, "/sessions/agent-choices", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("choices: %d %s", response.Code, response.Body.String())
		}
		var body contract.SessionAgentChoicesResponse
		decodeJSON(t, response.Body.Bytes(), &body)
		if len(body.Agents) != 2 || body.Agents[0].Name != "reviewer" || body.Agents[1].Name != "scribe" {
			t.Fatalf("agents = %+v", body.Agents)
		}
		reviewer := body.Agents[0]
		if reviewer.Label != "Reviewer" || reviewer.Kind != compozyconfig.AgentKindAlwaysOn ||
			len(reviewer.Appearance) == 0 || reviewer.Provider != "codex" || reviewer.Model != "gpt-5" ||
			reviewer.ReasoningEffort != "high" {
			t.Fatalf("reviewer = %+v", reviewer)
		}
		if want := []contract.SessionAgentRoute{{
			Provider: "claude", Model: "claude-opus", ReasoningEffort: "medium", Speed: "fast",
		}}; !slices.Equal(reviewer.FallbackChain, want) {
			t.Fatalf("routes = %+v, want %+v", reviewer.FallbackChain, want)
		}
		mains := make(map[string]contract.SessionAgentInstanceChoice)
		for _, instance := range body.Instances {
			mains[instance.AgentName] = instance
		}
		if len(body.Instances) != 2 || mains["reviewer"].ID != instances["reviewer"].ID ||
			mains["reviewer"].MainSessionID != "main-reviewer" || mains["scribe"].ID != instances["scribe"].ID ||
			mains["scribe"].MainSessionID != "" {
			t.Fatalf("instances = %+v", body.Instances)
		}
	})

	t.Run("Should leave out instructions, environment, MCP servers and permission data", func(t *testing.T) {
		t.Parallel()
		engine := newEngine(t)
		management := performRequest(t, engine, http.MethodGet, "/agents", nil)
		if management.Code != http.StatusOK || !strings.Contains(management.Body.String(), private) {
			t.Fatalf("the management read has no private part to leave out: %d", management.Code)
		}
		response := performRequest(t, engine, http.MethodGet, "/sessions/agent-choices", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("choices: %d %s", response.Code, response.Body.String())
		}
		// The environment reference spells the same marker in upper case with an underscore.
		raw := strings.ToLower(strings.ReplaceAll(response.Body.String(), "_", "-"))
		if strings.Contains(raw, private) {
			t.Fatalf("the choices carry a private part of the definition: %s", response.Body.String())
		}
		var body struct {
			Agents    []map[string]any `json:"agents"`
			Instances []map[string]any `json:"instances"`
		}
		decodeJSON(t, response.Body.Bytes(), &body)
		if len(body.Agents) != 2 || len(body.Instances) != 2 {
			t.Fatalf("choices = %+v", body)
		}
		allow := func(kind string, row map[string]any, fields ...string) {
			t.Helper()
			for field := range row {
				if !slices.Contains(fields, field) {
					t.Errorf("%s gives the field %q to a device without the settings permission", kind, field)
				}
			}
		}
		for _, agent := range body.Agents {
			allow("agent", agent, "name", "label", "kind", "appearance", "provider", "model",
				"reasoning_effort", "speed", "fallback_chain")
			routes, _ := agent["fallback_chain"].([]any)
			for _, route := range routes {
				row, ok := route.(map[string]any)
				if !ok {
					t.Fatalf("route = %+v", route)
				}
				allow("route", row, "provider", "model", "reasoning_effort", "speed")
			}
		}
		for _, instance := range body.Instances {
			allow("instance", instance, "id", "agent_name", "main_session_id")
		}
	})

	t.Run("Should give an agent caller only the instance that it owns", func(t *testing.T) {
		t.Parallel()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/sessions/agent-choices", nil)
		request.Header.Set(agentidentity.HeaderSessionID, "caller")
		request.Header.Set(agentidentity.HeaderAgent, "scribe")
		response := httptest.NewRecorder()
		newEngine(t).ServeHTTP(response, request)
		var body contract.SessionAgentChoicesResponse
		decodeJSON(t, response.Body.Bytes(), &body)
		if response.Code != http.StatusOK || len(body.Instances) != 1 ||
			body.Instances[0].ID != instances["scribe"].ID {
			t.Fatalf("caller choices: %d %s", response.Code, response.Body.String())
		}
	})
}

// Invariant: the instance read chooses the earliest timed wake and preserves untimed monitors.
func TestAgentInstanceNextWake(t *testing.T) {
	for _, tc := range []struct{ name, monitorAt, checkAt, want, reason string }{
		{"Should prefer an earlier timer", "2026-11-03T10:00:00Z", "2026-11-03T11:00:00Z", "timer", ""},
		{"Should prefer an earlier check", "2026-11-03T12:00:00Z", "2026-11-03T11:00:00Z", "check", ""},
		{"Should preserve an untimed monitor without a check", "", "", "timer", ""},
		{"Should explain a deferred configuration rejection", "", "2026-11-03T11:00:00Z", "check", heartbeat.ReasonTriageConfigUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := core.AgentInstanceAPI{
				ReadPayload: func(context.Context, agentinstance.Instance) (contract.AgentInstancePayload, error) {
					return contract.AgentInstancePayload{
						NextWake: &contract.AgentInstanceNextWake{
							Kind:        "timer",
							At:          tc.monitorAt,
							Description: "follow up",
						},
					}, nil
				},
				WakeState: func(context.Context, string) (heartbeat.InstanceWakeState, error) {
					return heartbeat.InstanceWakeState{NextWakeAt: tc.checkAt, LastReason: tc.reason}, nil
				},
			}
			payload, err := api.Payload(t.Context(), agentinstance.Instance{State: "active", ChecksEnabled: true})
			if err != nil {
				t.Fatal(err)
			}
			if tc.reason != "" &&
				(payload.NextWake == nil || !strings.Contains(payload.NextWake.Description, "agent_instance_check")) {
				t.Fatalf("missing manual recovery: %+v", payload.NextWake)
			}
			if payload.NextWake == nil || payload.NextWake.Kind != tc.want {
				t.Fatalf("next wake = %+v", payload.NextWake)
			}
		})
	}
}

type failingInstanceOwners struct{}

func (failingInstanceOwners) ListIdentities(context.Context) ([]profilepkg.Profile, error) {
	return nil, errors.New("profile store unavailable")
}

// Invariant: the owner label is best-effort; a failed profile lookup never fails the payload of
// a committed mutation or a read. Owning layer: shared core payload hydration.
func TestAgentInstancePayloadShouldKeepTheRowWhenTheOwnerLabelLookupFails(t *testing.T) {
	t.Parallel()
	api := core.AgentInstanceAPI{Profiles: failingInstanceOwners{}}
	payload, err := api.Payload(
		t.Context(),
		agentinstance.Instance{ID: "ainst-a", ProfileID: "profile-b", State: "paused"},
	)
	if err != nil {
		t.Fatalf("payload error = %v, want the committed row", err)
	}
	if payload.ID != "ainst-a" || payload.ProfileID != "profile-b" || payload.ProfileName != "" {
		t.Fatalf("payload = %+v, want the row without an owner label", payload)
	}
}

// Invariant: review pages are scoped before pagination; only operators can decide exact contents.
// Owning layer: shared HTTP/UDS core; canonical suite: TestAgentSkillReviews.
func TestAgentSkillReviews(t *testing.T) {
	t.Run("Should bind pages to their scope and require operator decisions [UT-045]", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "reviews.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(
			t.Context(),
			agentinstance.Instance{
				AgentName:         "coder",
				ProfileID:         store.DefaultProfileID,
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			10,
		)
		if err != nil {
			t.Fatal(err)
		}
		boundary := instanceAPIInputs{instance: instance}
		authority := agentinstance.Authority{Callers: boundary}
		scanRoot := filepath.Join(t.TempDir(), "skills")
		service := &agentinstance.SkillProposalService{
			Store:     db.SkillReviews(),
			Evidence:  skillEvidenceInProfile{},
			Authority: authority,
			DraftRoot: t.TempDir(),
			ScanRoots: []string{scanRoot},
		}
		lesson := agentinstance.SkillLesson{
			Cue:        "Tagging a release",
			Lesson:     "Check that CHANGELOG.md has the new version before tagging.",
			Evidence:   "Session sess-4f1c failed at the release job.",
			Confidence: "high",
		}
		var reviews []agentinstance.SkillReview
		for _, name := range []string{"first", "second"} {
			result, err := service.Propose(
				t.Context(),
				workspaceaccess.ActorRef{Operator: true},
				instance,
				scanRoot,
				agentinstance.SkillProposalInput{
					Name:        name,
					Description: "Review changes",
					Body:        "Read the diff.",
					Files: []agentinstance.SkillDraftFile{
						{Path: "scripts/read.sh", Content: "echo reviewed"},
					},
					Lesson:             lesson,
					EvidenceSessionIDs: []string{"sess-4f1c0b2a9d3e4f51", "sess-9a2e7c1d0b4f3a62"},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			reviews = append(reviews, result.Review)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:                   "caller",
					AgentName:            "coder",
					ProfileID:            store.DefaultProfileID,
					State:                session.StateActive,
					EffectivePermissions: "approve-all",
				}, nil
			}},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		// targetErr makes SkillTarget fail while set.
		var targetErr atomic.Pointer[error]
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:          repo,
			Authority:      authority,
			SkillProposals: service,
			SkillTarget: func(context.Context, agentinstance.Instance) (string, []string, error) {
				if err := targetErr.Load(); err != nil {
					return "", nil, *err
				}
				return scanRoot, []string{scanRoot}, nil
			},
		}
		fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
			AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
				return workspaceaccess.Decision{Allowed: true}, nil
			},
		}
		fixture.Engine.GET("/reviews", fixture.Handlers.ListAgentSkillReviews)
		fixture.Engine.GET("/reviews/:id", fixture.Handlers.GetAgentSkillReview)
		fixture.Engine.POST("/reviews/:id/approve", fixture.Handlers.ApproveAgentSkillReview)
		fixture.Engine.POST("/reviews/:id/reject", fixture.Handlers.RejectAgentSkillReview)
		fixture.Engine.POST("/reviews/:id/revert", fixture.Handlers.RevertAgentSkillReview)
		request := func(method, path, body string, agent bool) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
			if agent {
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
			}
			recorder := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(recorder, req)
			return recorder
		}
		first := request("GET", "/reviews?limit=1", "", true)
		if first.Code != 200 {
			t.Fatal(first.Code, first.Body.String())
		}
		var page contract.AgentSkillReviewsResponse
		decodeJSON(t, first.Body.Bytes(), &page)
		if len(page.Reviews) != 1 || page.NextCursor == "" || len(page.Reviews[0].Files) != 0 ||
			page.Reviews[0].RunsAutomatically.Scripts != 1 {
			t.Fatalf("first page: %+v", page)
		}
		next := request("GET", "/reviews?limit=1&cursor="+page.NextCursor, "", true)
		var second contract.AgentSkillReviewsResponse
		decodeJSON(t, next.Body.Bytes(), &second)
		if next.Code != 200 || len(second.Reviews) != 1 || second.Reviews[0].ID == page.Reviews[0].ID ||
			second.NextCursor != "" {
			t.Fatalf("next page: %d %+v", next.Code, second)
		}
		// IT-017: a cursor is bound to every filter it was issued for.
		for _, filter := range []string{"state=pending", "kind=edit", "decided_via=operator"} {
			mismatch := request("GET", "/reviews?"+filter+"&cursor="+page.NextCursor, "", true)
			var failure contract.ErrorPayload
			decodeJSON(t, mismatch.Body.Bytes(), &failure)
			if mismatch.Code != 422 || failure.Code != "invalid_cursor" {
				t.Fatalf("changed filter %s: %d %s", filter, mismatch.Code, mismatch.Body.String())
			}
		}
		// The review detail returns the lesson and the evidence sessions.
		detail := request("GET", "/reviews/"+reviews[0].ID, "", true)
		var shown contract.AgentSkillReviewResponse
		decodeJSON(t, detail.Body.Bytes(), &shown)
		if detail.Code != 200 || shown.Review.Kind != "new" || shown.Review.Lesson == nil ||
			*shown.Review.Lesson != (contract.AgentSkillLesson{
				Cue: lesson.Cue, Lesson: lesson.Lesson, Evidence: lesson.Evidence, Confidence: "high",
			}) || strings.Join(shown.Review.EvidenceSessionIDs, ",") != "sess-4f1c0b2a9d3e4f51,sess-9a2e7c1d0b4f3a62" {
			t.Fatalf("lesson detail: %d %s", detail.Code, detail.Body.String())
		}
		for _, action := range []string{"approve", "reject", "revert"} {
			denial := request("POST", "/reviews/"+reviews[0].ID+"/"+action, `{"digest":"`+reviews[0].Digest+`"}`, true)
			var failure contract.ErrorPayload
			decodeJSON(t, denial.Body.Bytes(), &failure)
			if denial.Code != 403 || failure.Code != "skill_review_operator_only" {
				t.Fatalf("agent decision: %d %+v", denial.Code, failure)
			}
		}
		stale := request("POST", "/reviews/"+reviews[0].ID+"/approve", `{"digest":"old"}`, false)
		if stale.Code != 409 {
			t.Fatalf("stale: %d %s", stale.Code, stale.Body.String())
		}
		accepted := request("POST", "/reviews/"+reviews[0].ID+"/approve", `{"digest":"`+reviews[0].Digest+`"}`, false)
		var decision contract.AgentSkillReviewResponse
		decodeJSON(t, accepted.Body.Bytes(), &decision)
		if accepted.Code != 200 || decision.Review.State != "approved" || len(decision.Review.Files) != 2 ||
			decision.Review.DecidedVia != "operator" {
			t.Fatalf("approval: %d %+v", accepted.Code, decision)
		}
		installed, err := os.ReadFile(filepath.Join(scanRoot, "first", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if string(installed) != decision.Review.Files[0].Content {
			t.Fatal("installed bytes differ from review")
		}

		// An edit review details its changes and base; IT-004: approving it after the installed
		// skill changed on disk is refused with base_stale, nothing installed, and Reject still works.
		const hiddenValue = "fixture-only-secret-value"
		installed = append(installed, "\nAuthorization: Bearer "+hiddenValue+"\n"...)
		if err := os.WriteFile(filepath.Join(scanRoot, "first", "SKILL.md"), installed, 0o600); err != nil {
			t.Fatal(err)
		}
		edit, err := service.Propose(t.Context(), workspaceaccess.ActorRef{Operator: true}, instance, scanRoot,
			agentinstance.SkillProposalInput{
				Name: "first", Description: "Review changes", Body: "Read the diff twice.",
				Mode: agentinstance.SkillProposalEdit, Lesson: lesson,
				EvidenceSessionIDs: []string{"sess-4f1c0b2a9d3e4f51"},
			})
		if err != nil {
			t.Fatal(err)
		}
		editDetail := request("GET", "/reviews/"+edit.Review.ID, "", true)
		var editShown contract.AgentSkillReviewResponse
		decodeJSON(t, editDetail.Body.Bytes(), &editShown)
		if editDetail.Code != 200 || editShown.Review.Kind != "edit" || editShown.Review.BaseDigest == "" ||
			len(editShown.Review.Changes) != 2 || editShown.Review.Changes[0] != (contract.AgentSkillFileChange{
			Path: "SKILL.md", Change: "modified",
		}) || editShown.Review.Changes[1].Change != "unchanged" || len(editShown.Review.BaseFiles) != 2 ||
			editShown.Review.BaseRunsAutomatically == nil || editShown.Review.BaseRunsAutomatically.Scripts != 1 ||
			editShown.Review.RunsAutomatically.Scripts != 1 {
			t.Fatalf("edit detail: %d %s", editDetail.Code, editDetail.Body.String())
		}
		baseFile := editShown.Review.BaseFiles[0]
		if baseFile.Path != "SKILL.md" || !baseFile.Redacted || !strings.Contains(baseFile.Content, "[REDACTED]") ||
			strings.Contains(editDetail.Body.String(), hiddenValue) || editShown.Review.BaseFiles[1].Redacted {
			t.Fatal("edit detail did not flag and mask only the redacted base file")
		}
		if err := os.WriteFile(filepath.Join(scanRoot, "first", "notes.md"), []byte("operator"), 0o600); err != nil {
			t.Fatal(err)
		}
		editDigest := `{"digest":"` + edit.Review.Digest + `"}`
		staleBase := request("POST", "/reviews/"+edit.Review.ID+"/approve", editDigest, false)
		var staleBaseFailure contract.ErrorPayload
		decodeJSON(t, staleBase.Body.Bytes(), &staleBaseFailure)
		if staleBase.Code != 409 || staleBaseFailure.Code != "skill_review_base_stale" {
			t.Fatalf("stale base approval: %d %s", staleBase.Code, staleBase.Body.String())
		}
		kept, err := os.ReadFile(filepath.Join(scanRoot, "first", "SKILL.md"))
		if err != nil || !bytes.Equal(kept, installed) {
			t.Fatalf("stale edit changed the skill: %v", err)
		}
		rejectEdit := request("POST", "/reviews/"+edit.Review.ID+"/reject", editDigest, false)
		if rejectEdit.Code != 200 {
			t.Fatalf("reject stale edit: %d %s", rejectEdit.Code, rejectEdit.Body.String())
		}
		// A base snapshot that no longer verifies is reported with base_files present and empty.
		if err := os.WriteFile(filepath.Join(edit.Review.SnapshotPath, "SKILL.md"), []byte("tampered"),
			0o600); err != nil {
			t.Fatal(err)
		}
		tampered := request("GET", "/reviews/"+edit.Review.ID, "", true)
		if tampered.Code != 200 || !strings.Contains(tampered.Body.String(), `"base_files":[]`) ||
			!strings.Contains(tampered.Body.String(), `"problem":"skill_review_snapshot_invalid"`) ||
			strings.Contains(tampered.Body.String(), `"changes"`) {
			t.Fatalf("tampered snapshot detail: %d %s", tampered.Code, tampered.Body.String())
		}

		// A draft whose digest still matches but cannot be installed is invalid, not stale, and
		// stays rejectable.
		mismatched, err := agentinstance.PrepareSkillDraft("renamed", "Review changes", "Read the diff.", nil)
		if err != nil {
			t.Fatal(err)
		}
		draftPath, draftDigest, err := agentinstance.WriteSkillDraft(t.TempDir(), []string{scanRoot}, mismatched)
		if err != nil {
			t.Fatal(err)
		}
		invalid, _, err := db.SkillReviews().CreateReview(t.Context(), agentinstance.SkillReview{
			ID:          "skr-invalid",
			InstanceID:  instance.ID,
			ProfileID:   instance.ProfileID,
			WorkspaceID: instance.WorkspaceID,
			AgentName:   instance.AgentName,
			SkillName:   "expected",
			Digest:      draftDigest,
			DraftPath:   draftPath,
		}, agentinstance.ReportInput{
			SourceKey: "skill_review:skr-invalid",
			Kind:      agentinstance.ReportKindProposal,
			Payload:   []byte(`{"skill_review_id":"skr-invalid","proposals":[{"title":"Review","body":"Review it."}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		uninstallable := request("POST", "/reviews/"+invalid.ID+"/approve", `{"digest":"`+invalid.Digest+`"}`, false)
		var invalidFailure contract.ErrorPayload
		decodeJSON(t, uninstallable.Body.Bytes(), &invalidFailure)
		if uninstallable.Code != 422 || invalidFailure.Code != "skill_review_invalid" {
			t.Fatalf("uninstallable approval: %d %+v", uninstallable.Code, invalidFailure)
		}
		if _, err := os.Stat(filepath.Join(scanRoot, "expected")); !os.IsNotExist(err) {
			t.Fatalf("uninstallable draft installed: %v", err)
		}
		// A target lookup failure refuses the rejection: without the install log a committed approval
		// whose projection is pending cannot be told apart. An instance with no target still rejects.
		lookupFailure := fmt.Errorf("resolve skill target: %w", store.ErrWorkspaceArchived)
		targetErr.Store(&lookupFailure)
		approvedPath := "/reviews/" + reviews[0].ID
		revertDigest := `{"digest":"` + reviews[0].Digest + `"}`
		unavailableDetail := request("GET", approvedPath, "", false)
		var unavailableReview contract.AgentSkillReviewResponse
		decodeJSON(t, unavailableDetail.Body.Bytes(), &unavailableReview)
		if unavailableDetail.Code != http.StatusOK || unavailableReview.Review.State != "approved" ||
			unavailableReview.Review.Revert != nil {
			t.Fatalf(
				"review with unknown revert eligibility: %d %s",
				unavailableDetail.Code,
				unavailableDetail.Body.String(),
			)
		}
		unavailableRevert := request("POST", approvedPath+"/revert", revertDigest, false)
		var revertFailure contract.AgentSkillRevertConflictPayload
		decodeJSON(t, unavailableRevert.Body.Bytes(), &revertFailure)
		if unavailableRevert.Code != http.StatusConflict || revertFailure.Code != "workspace_archived" ||
			revertFailure.Reason != "" {
			t.Fatalf(
				"revert with a failed target lookup: %d %s",
				unavailableRevert.Code,
				unavailableRevert.Body.String(),
			)
		}
		unresolved := request("POST", "/reviews/"+invalid.ID+"/reject", `{"digest":"`+invalid.Digest+`"}`, false)
		var unresolvedFailure contract.ErrorPayload
		decodeJSON(t, unresolved.Body.Bytes(), &unresolvedFailure)
		if unresolved.Code != http.StatusConflict || unresolvedFailure.Code != "workspace_archived" {
			t.Fatalf("reject without a resolvable target: %d %s", unresolved.Code, unresolved.Body.String())
		}
		if pending, err := db.SkillReviews().GetReview(t.Context(), invalid.ID); err != nil ||
			pending.State != agentinstance.SkillReviewPending {
			t.Fatalf("review after a refused rejection = %+v, %v", pending, err)
		}
		noTarget := agentinstance.ErrSkillReviewNoTarget
		targetErr.Store(&noTarget)
		missingTargetRevert := request("POST", approvedPath+"/revert", revertDigest, false)
		revertFailure = contract.AgentSkillRevertConflictPayload{}
		decodeJSON(t, missingTargetRevert.Body.Bytes(), &revertFailure)
		if missingTargetRevert.Code != http.StatusConflict || revertFailure.Code != "skill_review_revert_conflict" ||
			revertFailure.Reason != agentinstance.SkillRevertTargetUnavailable {
			t.Fatalf("revert without a target: %d %s", missingTargetRevert.Code, missingTargetRevert.Body.String())
		}
		rejected := request("POST", "/reviews/"+invalid.ID+"/reject", `{"digest":"`+invalid.Digest+`"}`, false)
		if rejected.Code != 200 {
			t.Fatalf("reject uninstallable: %d %s", rejected.Code, rejected.Body.String())
		}
		targetErr.Store(nil)

		// UT-081 over HTTP: a `new` review whose name was created meanwhile is refused unchanged.
		existing := filepath.Join(scanRoot, "second")
		if err := os.MkdirAll(existing, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(existing, "SKILL.md"), []byte("operator skill"), 0o600); err != nil {
			t.Fatal(err)
		}
		taken := request("POST", "/reviews/"+reviews[1].ID+"/approve", `{"digest":"`+reviews[1].Digest+`"}`, false)
		var takenFailure contract.ErrorPayload
		decodeJSON(t, taken.Body.Bytes(), &takenFailure)
		if taken.Code != 409 || takenFailure.Code != "skill_review_target_exists" {
			t.Fatalf("approval over an existing skill: %d %+v", taken.Code, takenFailure)
		}
		kept, err = os.ReadFile(filepath.Join(existing, "SKILL.md"))
		if err != nil || string(kept) != "operator skill" {
			t.Fatalf("existing skill changed: %q %v", kept, err)
		}

		// Stored draft bytes that no longer verify still read as a review, marked invalid, and reject.
		if err := os.WriteFile(reviews[1].DraftPath, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		listed := request("GET", "/reviews?state=pending", "", true)
		var pending contract.AgentSkillReviewsResponse
		decodeJSON(t, listed.Body.Bytes(), &pending)
		if listed.Code != 200 || len(pending.Reviews) != 1 || pending.Reviews[0].Problem != "skill_review_invalid" {
			t.Fatalf("list with a damaged draft: %d %+v", listed.Code, pending)
		}
		read := request("GET", "/reviews/"+reviews[1].ID, "", true)
		var damaged contract.AgentSkillReviewResponse
		decodeJSON(t, read.Body.Bytes(), &damaged)
		if read.Code != 200 || damaged.Review.Problem != "skill_review_invalid" || len(damaged.Review.Files) != 0 {
			t.Fatalf("read damaged draft: %d %+v", read.Code, damaged)
		}
		dropped := request("POST", "/reviews/"+reviews[1].ID+"/reject", `{"digest":"`+reviews[1].Digest+`"}`, false)
		var droppedReview contract.AgentSkillReviewResponse
		decodeJSON(t, dropped.Body.Bytes(), &droppedReview)
		if dropped.Code != 200 || droppedReview.Review.State != "rejected" {
			t.Fatalf("reject damaged draft: %d %s", dropped.Code, dropped.Body.String())
		}
		durable := request("GET", "/reviews/"+reviews[1].ID, "", true)
		var settled contract.AgentSkillReviewResponse
		decodeJSON(t, durable.Body.Bytes(), &settled)
		if durable.Code != 200 || settled.Review.State != "rejected" {
			t.Fatalf("damaged draft rejection not durable: %d %+v", durable.Code, settled)
		}

		// A review without a lesson reads with no lesson and an empty evidence list.
		legacy := request("GET", "/reviews/"+invalid.ID, "", true)
		var legacyReview contract.AgentSkillReviewResponse
		decodeJSON(t, legacy.Body.Bytes(), &legacyReview)
		if legacy.Code != 200 || legacyReview.Review.Lesson != nil || legacyReview.Review.EvidenceSessionIDs == nil ||
			len(legacyReview.Review.EvidenceSessionIDs) != 0 || legacyReview.Review.Kind != "new" {
			t.Fatalf("legacy review: %d %s", legacy.Code, legacy.Body.String())
		}

		// A deleted draft reads and rejects the same way.
		deletedResult, err := service.Propose(
			t.Context(),
			workspaceaccess.ActorRef{Operator: true},
			instance,
			scanRoot,
			agentinstance.SkillProposalInput{
				Name: "third", Description: "Review changes", Body: "Read the diff.",
				Lesson: lesson, EvidenceSessionIDs: []string{"sess-4f1c0b2a9d3e4f51"},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		deleted := deletedResult.Review
		if err := os.Remove(deleted.DraftPath); err != nil {
			t.Fatal(err)
		}
		missing := request("GET", "/reviews/"+deleted.ID, "", true)
		var missingReview contract.AgentSkillReviewResponse
		decodeJSON(t, missing.Body.Bytes(), &missingReview)
		if missing.Code != 200 || missingReview.Review.Problem != "skill_review_invalid" {
			t.Fatalf("read deleted draft: %d %s", missing.Code, missing.Body.String())
		}
		gone := request("POST", "/reviews/"+deleted.ID+"/reject", `{"digest":"`+deleted.Digest+`"}`, false)
		var goneReview contract.AgentSkillReviewResponse
		decodeJSON(t, gone.Body.Bytes(), &goneReview)
		if gone.Code != 200 || goneReview.Review.State != "rejected" {
			t.Fatalf("reject deleted draft: %d %s", gone.Code, gone.Body.String())
		}
		retried := request("POST", "/reviews/"+deleted.ID+"/reject", `{"digest":"`+deleted.Digest+`"}`, false)
		if retried.Code != 409 {
			t.Fatalf("a repeated reject must report the settled state: %d %s", retried.Code, retried.Body.String())
		}

		// IT-009: decided_via pages with its own cursor and never mixes operator decisions in.
		for _, id := range []string{"skr-auto-1", "skr-auto-2", "skr-auto-3"} {
			if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_skill_reviews
 (id,instance_id,profile_id,workspace_id,agent_name,skill_name,digest,state,draft_path,created_at,decided_at,decided_by,decided_via)
 VALUES (?,?,?,?,'coder',?,'sha256:auto','approved','/missing','2026-11-05T10:00:00.000000000Z','2026-11-05T10:00:00.000000000Z','auto-approve','auto_approve')`,
				id, instance.ID, instance.ProfileID, instance.WorkspaceID, id); err != nil {
				t.Fatal(err)
			}
		}
		var autoIDs []string
		cursor := ""
		for range 4 {
			path := "/reviews?decided_via=auto_approve&limit=2"
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			listed := request("GET", path, "", false)
			var autoPage contract.AgentSkillReviewsResponse
			decodeJSON(t, listed.Body.Bytes(), &autoPage)
			if listed.Code != 200 {
				t.Fatalf("auto-approve page: %d %s", listed.Code, listed.Body.String())
			}
			for _, review := range autoPage.Reviews {
				if review.DecidedVia != "auto_approve" {
					t.Fatalf("decided_via filter leaked %+v", review)
				}
				autoIDs = append(autoIDs, review.ID)
			}
			if cursor = autoPage.NextCursor; cursor == "" {
				break
			}
		}
		if strings.Join(autoIDs, ",") != "skr-auto-1,skr-auto-2,skr-auto-3" {
			t.Fatalf("auto-approve pages = %v", autoIDs)
		}
	})
}

// skillEvidenceInProfile accepts every evidence session as owned by the default profile.
type skillEvidenceInProfile struct{}

func (skillEvidenceInProfile) SessionScope(context.Context, string) (string, string, error) {
	return store.DefaultProfileID, "", nil
}

// Invariant UT-064: inaccessible peers never occupy pages or expose private instance details.
func TestAgentInstancePeers(t *testing.T) {
	t.Run("Should filter before pagination and bind cursors to caller and scope", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "peers.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for _, id := range []string{"allowed", "denied", "empty"} {
			now := time.Now()
			if err := db.InsertWorkspace(
				t.Context(),
				workspacepkg.Workspace{
					ID:        id,
					Name:      id,
					RootDir:   filepath.Join(t.TempDir(), id),
					CreatedAt: now,
					UpdatedAt: now,
				},
			); err != nil {
				t.Fatal(err)
			}
		}

		repo := db.Instances()
		var withheldIDs []string
		for i, workspace := range []string{"denied", "allowed", "denied", "allowed"} {
			instance, _, err := repo.AdmitCreate(
				t.Context(),
				agentinstance.Instance{
					ProfileID:         store.DefaultProfileID,
					WorkspaceID:       workspace,
					AgentName:         fmt.Sprintf("agent-%d", i),
					PermissionCeiling: "{}",
					CreatedByKind:     "human",
				},
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			if workspace == "denied" {
				withheldIDs = append(withheldIDs, instance.ID)
			}
		}
		api := &core.AgentInstanceAPI{
			Store: repo,
			Authority: agentinstance.Authority{
				Callers: instanceAPIInputs{
					instance: agentinstance.Instance{ID: "caller-instance", ProfileID: store.DefaultProfileID},
				},
			},
		}
		actor := workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorAgentSession,
			SessionID:   "caller",
			WorkspaceID: "allowed",
		}
		query := agentinstance.ListQuery{ProfileID: store.DefaultProfileID, AllWorkspaces: true, Limit: 1}
		first, err := api.PeersPage(t.Context(), query, actor, activityReachPolicy{}, "")
		if err != nil || len(first.Peers) != 1 || first.Peers[0].Scope != "allowed" || first.NextCursor == "" ||
			len(first.Instances) != 0 || first.PeersNote != "" {
			t.Fatalf("first peers: %+v %v", first, err)
		}
		raw, err := json.Marshal(first.Peers[0])
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if len(fields) != 4 || fields["name"] == nil || fields["description"] == nil ||
			fields["scope"] == nil ||
			fields["state"] == nil {
			t.Fatalf("private peer fields: %s", raw)
		}
		t.Run(
			"Should distinguish a filtered workspace from an empty one without exposing hidden peers",
			func(t *testing.T) {
				t.Parallel()
				for _, tc := range []struct {
					name, workspace, agent, state, callerWorkspace string
					wantNote                                       bool
				}{
					{name: "Should report when access hides every candidate", workspace: "denied", callerWorkspace: "denied", wantNote: true},
					{name: "Should keep a genuinely empty workspace empty", workspace: "empty", callerWorkspace: "empty"},
					{name: "Should conceal a targeted workspace", workspace: "denied", callerWorkspace: "allowed"},
					{name: "Should conceal a targeted agent", workspace: "denied", callerWorkspace: "denied", agent: "agent-0"},
					{name: "Should conceal a targeted state", workspace: "denied", callerWorkspace: "denied", state: "active"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						t.Parallel()
						query := agentinstance.ListQuery{
							ProfileID: store.DefaultProfileID, WorkspaceID: tc.workspace,
							Limit: 1, AgentName: tc.agent, State: tc.state,
						}
						actor := workspaceaccess.ActorRef{
							Kind:        workspaceaccess.ActorAgentSession,
							SessionID:   "caller",
							WorkspaceID: tc.callerWorkspace,
						}
						page, err := api.PeersPage(t.Context(), query, actor, activityReachPolicy{}, "")
						if err != nil || len(page.Peers) != 0 || len(page.Instances) != 0 || page.NextCursor != "" {
							t.Fatalf("empty peers: %+v %v", page, err)
						}
						body, err := json.Marshal(page)
						if err != nil {
							t.Fatal(err)
						}
						var envelope map[string]any
						if err := json.Unmarshal(body, &envelope); err != nil {
							t.Fatal(err)
						}
						if note, present := envelope["peers_note"]; present != tc.wantNote ||
							(tc.wantNote && note != "Access restrictions hid every peer candidate.") {
							t.Fatalf("unexpected peers diagnostic: %s", body)
						}
						for _, secret := range append([]string{"agent-0", "agent-2", "denied"}, withheldIDs...) {
							if strings.Contains(string(body), secret) {
								t.Fatalf("peer result exposes %q: %s", secret, body)
							}
						}
					})
				}
			},
		)
		query.AfterID = first.NextCursor
		next, err := api.PeersPage(t.Context(), query, actor, activityReachPolicy{}, "")
		if err != nil || len(next.Peers) != 1 || next.Peers[0].Name == first.Peers[0].Name || next.NextCursor != "" {
			t.Fatalf("next peers: %+v %v", next, err)
		}
		query.State = "paused"
		if _, err := api.PeersPage(t.Context(), query, actor, activityReachPolicy{}, ""); err == nil {
			t.Fatal("cursor crossed filters")
		}
		query.State = ""
		actor.SessionID = "another"
		if _, err := api.PeersPage(t.Context(), query, actor, activityReachPolicy{}, ""); err == nil {
			t.Fatal("cursor crossed callers")
		}
	})
}

type instanceProfileOwners []profilepkg.Profile

func (owners instanceProfileOwners) ListIdentities(context.Context) ([]profilepkg.Profile, error) {
	return owners, nil
}

func TestAgentInstanceAllProfilesReads(t *testing.T) {
	// Invariant: all_profiles is one owner-labeled read on instance lists and details, and a
	// typed selection conflict on reads that belong to one profile.
	// Owning layer/canonical suite: instance HTTP handlers, TestAgentInstanceAllProfilesReads.
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "all-profiles.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	foreign := "ffffffffffffffffffffffffff"
	if _, err := db.DB().ExecContext(t.Context(),
		`INSERT INTO profiles(id,name,color,icon,state,created_at) VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', ?)`,
		foreign, store.FormatTimestamp(time.Now())); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for profileID, agent := range map[string]string{store.DefaultProfileID: "own", foreign: "theirs"} {
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			ProfileID: profileID, AgentName: agent, PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		ids[agent] = instance.ID
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Service:            &agentinstance.Service{},
		Store:              db.Instances(),
		CountActive:        db.Instances().CountActive,
		MaxActiveInstances: 3,
		SkillProposals:     &agentinstance.SkillProposalService{},
		Profiles: instanceProfileOwners{
			{ID: store.DefaultProfileID, Name: "default"}, {ID: foreign, Name: "foreign"},
		},
	}
	fixture.Engine.GET("/api/agent-instances", fixture.Handlers.ListAgentInstances)
	fixture.Engine.GET("/api/agent-instances/:id", fixture.Handlers.GetAgentInstance)
	fixture.Engine.GET("/api/agents/:name/activity", fixture.Handlers.GetAgentActivity)
	fixture.Engine.GET("/api/agent-skill-reviews", fixture.Handlers.ListAgentSkillReviews)

	t.Run("Should list every profile's instances with their owner labels", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			"GET",
			"/api/agent-instances?all_workspaces=true&all_profiles=true",
			nil,
		)
		var body contract.AgentInstanceListResponse
		decodeJSON(t, response.Body.Bytes(), &body)
		owners := map[string]string{}
		for i := range body.Instances {
			instance := &body.Instances[i]
			owners[instance.AgentName] = instance.ProfileName
		}
		// The cap applies per profile, so the aggregate counts every owner's active slots.
		if response.Code != 200 || len(body.Instances) != 2 || body.ActiveCount != 2 || owners["own"] != "default" ||
			owners["theirs"] != "foreign" {
			t.Fatalf("aggregate list = %d %+v", response.Code, body)
		}
		scoped := performRequest(t, fixture.Engine, "GET", "/api/agent-instances?all_workspaces=true", nil)
		decodeJSON(t, scoped.Body.Bytes(), &body)
		if scoped.Code != 200 || len(body.Instances) != 1 || body.ActiveCount != 1 ||
			body.Instances[0].ProfileName != "default" {
			t.Fatalf("scoped list = %d %+v", scoped.Code, body)
		}
	})
	t.Run("Should read another profile's instance detail with its owner label", func(t *testing.T) {
		response := performRequest(
			t,
			fixture.Engine,
			"GET",
			"/api/agent-instances/"+ids["theirs"]+"?all_profiles=true",
			nil,
		)
		var body contract.AgentInstanceResponse
		decodeJSON(t, response.Body.Bytes(), &body)
		if response.Code != 200 || body.Instance.ProfileID != foreign || body.Instance.ProfileName != "foreign" {
			t.Fatalf("aggregate detail = %d %s", response.Code, response.Body.String())
		}
	})
	t.Run("Should refuse all_profiles on single-profile reads with the typed conflict", func(t *testing.T) {
		for _, path := range []string{
			"/api/agents/own/activity?all_profiles=true",
			"/api/agent-skill-reviews?all_profiles=true",
		} {
			response := performRequest(t, fixture.Engine, "GET", path, nil)
			if response.Code != 400 ||
				!strings.Contains(response.Body.String(), `"code":"profile_selection_conflict"`) {
				t.Fatalf("%s = %d %s, want typed 400", path, response.Code, response.Body.String())
			}
		}
	})
}

type failingSourceStatuses struct{ instanceCheckStub }

func (*failingSourceStatuses) SourceStatuses(context.Context, string) ([]heartbeat.HeartbeatSourceStatus, error) {
	return nil, errors.New("source store unavailable")
}

func TestAgentInstanceSourceStatuses(t *testing.T) {
	t.Run("Should preserve an instance payload when source statuses fail", func(t *testing.T) {
		t.Parallel()
		api := core.AgentInstanceAPI{Checks: &failingSourceStatuses{}}
		payload, err := api.Payload(t.Context(), agentinstance.Instance{ID: "instance", State: "paused"})
		if err != nil || payload.ID != "instance" || len(payload.Sources) != 0 {
			t.Fatalf("payload=%+v err=%v", payload, err)
		}
	})
}

func TestProposalPickOperatorBoundary(t *testing.T) {
	t.Run("Should return a committed pick when postcommit effects fail", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(
			t.Context(),
			new(
				store.SessionInfo{
					ID:            "pick-main",
					ProfileID:     store.DefaultProfileID,
					AgentName:     "coder",
					Provider:      "codex",
					State:         "active",
					RuntimeStatus: store.SessionRuntimeUnbound,
				},
			),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE agent_instances SET state='active',main_session_id='pick-main' WHERE id=?", instance.ID); err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().
			AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{SourceKey: "occ:pick-postcommit", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Review this","body":"Evidence","item_keys":[]}]}`)})
		if err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:      db.Instances(),
			QueueCap:   10,
			AfterPicks: func(context.Context, string, []agentinstance.Pick) error { return errors.New("release failed") },
		}
		fixture.Engine.POST("/instances/:id/reports/:report_id/pick", fixture.Handlers.PickAgentInstanceProposal)
		response := performRequest(
			t,
			fixture.Engine,
			"POST",
			"/instances/"+instance.ID+"/reports/"+report.ID+"/pick",
			[]byte(`{"proposal":0}`),
		)
		var result contract.AgentInstancePickResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if response.Code != 200 || result.Pick.ReportID != report.ID || result.Pick.QueueEntryID == "" {
			t.Fatalf("pick=%d %s", response.Code, response.Body)
		}
		entry, err := db.GetSessionInputQueueEntry(t.Context(), "pick-main", result.Pick.QueueEntryID)
		if err != nil || entry.Status != "queued" {
			t.Fatalf("committed queue=%+v %v", entry, err)
		}
	})

	t.Run("Should reject agent credentials before target lookup [IT-009]", func(t *testing.T) {
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.POST("/instances/:id/reports/:report_id/pick", fixture.Handlers.PickAgentInstanceProposal)
		req := httptest.NewRequestWithContext(
			t.Context(),
			"POST",
			"/instances/missing/reports/missing/pick",
			strings.NewReader(`{"proposal":0}`),
		)
		req.Header.Set(agentidentity.HeaderSessionID, "sess-agent")
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, req)
		var failure contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
			t.Fatal(err)
		}
		if failure.Code != "proposal_pick_operator_only" {
			t.Fatalf("failure=%+v", failure)
		}
		if response.Code != 403 || !strings.Contains(response.Body.String(), "proposal_pick_operator_only") {
			t.Fatalf("status=%d body=%s", response.Code, response.Body)
		}
	})
}

// Shared HTTP and UDS handlers own the status codes, envelopes and profile boundary.
func TestAgentInstanceProposalDispositions(t *testing.T) {
	t.Parallel()
	t.Run("Should project operator decisions on reports and away with stable conflict codes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		db, err := globaldb.OpenGlobalDB(
			ctx,
			filepath.Join(t.TempDir(), "proposals.db"),
			globaldb.WithClock(func() time.Time { return now }),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().
			AppendReport(ctx, instance.ID, agentinstance.ReportInput{SourceKey: "occ:action", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Review","body":"Evidence","item_keys":[]}]}`)})
		if err != nil {
			t.Fatal(err)
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		h := fixture.Handlers
		changes := 0
		h.AgentInstances = &core.AgentInstanceAPI{
			Store:   db.Instances(),
			Reports: db.InstanceReports(),
			AfterDisposition: func(changed agentinstance.Instance) {
				if changed.ID != instance.ID {
					t.Errorf("changed instance=%s", changed.ID)
				}
				changes++
			},
		}
		root := "/instances/:id/reports/:report_id/"
		fixture.Engine.POST(root+"dismiss", h.DismissAgentInstanceProposal)
		fixture.Engine.POST(root+"snooze", h.SnoozeAgentInstanceProposal)
		fixture.Engine.POST(root+"unsnooze", h.UnsnoozeAgentInstanceProposal)
		fixture.Engine.POST(root+"pick", h.PickAgentInstanceProposal)
		fixture.Engine.GET("/instances/:id/reports", h.ListAgentInstanceReports)
		fixture.Engine.GET("/instances/:id/away", h.GetAgentInstanceAway)
		base := "/instances/" + instance.ID + "/reports/" + report.ID + "/"
		post := func(verb, body string, status int, want string) []byte {
			t.Helper()
			response := performRequest(t, fixture.Engine, "POST", base+verb, []byte(body))
			if response.Code != status || !strings.Contains(response.Body.String(), want) {
				t.Fatalf("%s: got %d %s, want %d %s", verb, response.Code, response.Body, status, want)
			}
			return response.Body.Bytes()
		}
		const one = `{"proposal":0}`
		const snooze = `{"proposal":0,"until":"2026-12-02T02:00:00+02:00"}`
		for _, body := range []string{one, `{"proposal":0,"until":"invalid"}`, `{"proposal":0,"until":"2026-12-01T00:00:00Z"}`, `{"proposal":0,"until":"2027-04-01T00:00:00Z"}`} {
			post("snooze", body, 422, "invalid_snooze_time")
		}
		for _, body := range []string{`{}`, `{"proposal":-1}`, `{"proposal":1}`} {
			post("dismiss", body, 422, "proposal_out_of_range")
		}
		data := post("snooze", snooze, 200, "snoozed_until")
		var result contract.AgentInstanceDispositionResponse
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		d := result.Disposition
		if d.InstanceID != instance.ID || d.ReportID != report.ID || d.ProposalIndex != 0 || d.Actor != "operator" ||
			!d.UpdatedAt.Equal(now) ||
			d.State != "snoozed" ||
			d.SnoozedUntil == nil ||
			!d.SnoozedUntil.Equal(now.Add(24*time.Hour)) {
			t.Fatalf("snooze=%+v", d)
		}
		for _, surface := range []string{"reports", "away"} {
			res := performRequest(t, fixture.Engine, "GET", "/instances/"+instance.ID+"/"+surface, nil)
			var body contract.AgentInstanceReportsResponse
			if err := json.Unmarshal(
				res.Body.Bytes(),
				&body,
			); err != nil || res.Code != 200 || len(body.Reports) != 1 || !body.Reports[0].PicksTracked || len(body.Reports[0].Dispositions) != 1 || body.Reports[0].Dispositions[0].State != "snoozed" ||
				len(body.Reports[0].Picks) != 0 {
				t.Fatalf("%s: %d %s, %v", surface, res.Code, res.Body, err)
			}
		}
		post("unsnooze", one, 200, `"cleared":true`)
		post("unsnooze", one, 200, `"cleared":false`)
		if raw := post("dismiss", one, 200, `"state":"dismissed"`); bytes.Contains(raw, []byte("snoozed_until")) {
			t.Fatalf("dismissal=%s", raw)
		}
		post("pick", one, 409, "proposal_already_dismissed")
		post("snooze", snooze, 409, "proposal_already_dismissed")
		if changes != 3 {
			t.Fatalf("published %d changes", changes)
		}
	})
}

func TestAgentInstanceShellWithoutSession(t *testing.T) {
	// Invariant: a local shell marker that names no session, such as a check-in source script with only
	// COMPOZY_AGENT, reads instances and stays refused for each change. The marker of an ended session and
	// partial credentials stay refused, also for reads.
	// Owning layer/canonical suite: instance HTTP handlers in agent_instances_test.go.
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "shell-script.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "triage", PermissionCeiling: "{}", CreatedByKind: "human",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id != "sess-ended" {
				return nil, session.ErrSessionNotFound
			}
			return &session.Info{
				ID: id, AgentName: "triage", ProfileID: store.DefaultProfileID, State: session.StateStopped,
			}, nil
		}},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Service:            &agentinstance.Service{},
		Store:              db.Instances(),
		CountActive:        db.Instances().CountActive,
		MaxActiveInstances: 3,
		SkillProposals:     &agentinstance.SkillProposalService{},
		Authority:          agentinstance.Authority{Callers: db.Instances()},
		Profiles:           instanceProfileOwners{{ID: store.DefaultProfileID, Name: "default"}},
	}
	fixture.Engine.GET("/api/agent-instances", fixture.Handlers.ListAgentInstances)
	fixture.Engine.GET("/api/agent-instances/:id", fixture.Handlers.GetAgentInstance)
	fixture.Engine.POST("/api/agent-instances/:id/pause", fixture.Handlers.PauseAgentInstance)
	fixture.Engine.POST("/api/agent-instances/:id/resume", fixture.Handlers.ResumeAgentInstance)
	serve := func(t *testing.T, method, path string, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		return response
	}
	script := map[string]string{agentidentity.HeaderShellSession: "triage"}

	t.Run("Should let a source script read instances", func(t *testing.T) {
		list := serve(t, http.MethodGet, "/api/agent-instances?all_workspaces=true", script)
		var body contract.AgentInstanceListResponse
		decodeJSON(t, list.Body.Bytes(), &body)
		if list.Code != http.StatusOK || len(body.Instances) != 1 || body.Instances[0].ID != instance.ID {
			t.Fatalf("list = %d %s", list.Code, list.Body.String())
		}
		detail := serve(t, http.MethodGet, "/api/agent-instances/"+instance.ID, script)
		if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), instance.ID) {
			t.Fatalf("detail = %d %s", detail.Code, detail.Body.String())
		}
	})
	t.Run("Should refuse a change from a source script", func(t *testing.T) {
		for _, verb := range []string{"pause", "resume"} {
			response := serve(t, http.MethodPost, "/api/agent-instances/"+instance.ID+"/"+verb, script)
			if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "person_only") {
				t.Fatalf("%s = %d %s", verb, response.Code, response.Body.String())
			}
		}
		stored, err := db.Instances().Get(t.Context(), instance.ID)
		if err != nil || stored.State != instance.State || stored.PauseReason != instance.PauseReason {
			t.Fatalf("instance changed: %+v %v", stored, err)
		}
	})
	t.Run("Should refuse a read from the shell of an ended session", func(t *testing.T) {
		ended := map[string]string{agentidentity.HeaderShellSession: "sess-ended"}
		for _, path := range []string{"/api/agent-instances?all_workspaces=true", "/api/agent-instances/" + instance.ID} {
			response := serve(t, http.MethodGet, path, ended)
			if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "person_only") {
				t.Fatalf("%s = %d %s", path, response.Code, response.Body.String())
			}
		}
	})
	t.Run("Should refuse partial credentials", func(t *testing.T) {
		response := serve(t, http.MethodGet, "/api/agent-instances", map[string]string{
			agentidentity.HeaderAgent: "triage", agentidentity.HeaderShellSession: "triage",
		})
		if response.Code == http.StatusOK || !strings.Contains(response.Body.String(), "identity_required") {
			t.Fatalf("partial credentials = %d %s", response.Code, response.Body.String())
		}
	})
}

func TestAgentInstanceMoveAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should restrict move decisions and hide the journal secrets [IT-017]", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		a := f.adopt(t, "coder")
		repo := f.db.Instances()
		moves := instancemove.New(t.Context(), instancemove.Options{Store: repo})
		t.Cleanup(moves.Close)
		f.Handlers.AgentInstances.Moves = moves
		f.Handlers.RegisterInstanceMoves(f.Engine.Group("/api"))
		ctx := t.Context()
		j := &instancemove.Journal{
			MoveID:     "im_access",
			InstanceID: a.ID,
			Generation: 1,
			Source: instancemove.Endpoint{
				ProfileID:   a.ProfileID,
				WorkspaceID: a.WorkspaceID,
				ComputerID:  "local",
			},
			Target:       instancemove.Endpoint{ComputerID: "target"},
			Phase:        instancemove.Freeze,
			Role:         instancemove.Source,
			Attempt:      1,
			Timeout:      time.Minute,
			Token:        "private-decision-reference",
			Preparation:  "private-preparation",
			Confirmation: "private-confirmation",
		}
		if err := repo.InsertMove(ctx, j); err != nil {
			t.Fatal(err)
		}
		const path = "/api/agent-instance-moves/im_access"
		request := func(method, url, header string, want int) {
			t.Helper()
			req := httptest.NewRequestWithContext(ctx, method, url, nil)
			if header != "" {
				req.Header.Set(header, "sess-peer")
			}
			resp := httptest.NewRecorder()
			f.Engine.ServeHTTP(resp, req)
			if strings.Contains(resp.Body.String(), "private-") {
				t.Fatal("the response disclosed a move secret")
			}
			if resp.Code != want {
				t.Fatalf("%s %s returned HTTP %d", method, url, resp.Code)
			}
		}
		request(http.MethodGet, path, "", http.StatusOK)
		start := "/api/agent-instances/" + a.ID + "/computer-move"
		for _, url := range []string{path + "/restore-here", path + "/cancel", start} {
			for _, header := range []string{
				agentidentity.HeaderShellSession, agentidentity.HeaderSessionID, agentidentity.HeaderAgent,
			} {
				request(http.MethodPost, url, header, http.StatusForbidden)
			}
		}
		j.Source.WorkspaceID = "another-project"
		if err := repo.SaveMove(ctx, j); err != nil {
			t.Fatal(err)
		}
		request(http.MethodGet, path, "", http.StatusNotFound)
	})
}
