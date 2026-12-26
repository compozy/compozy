package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type quietHoursStatus struct{ heartbeatStatusSpy }

var _ heartbeat.StatusService = (*quietHoursStatus)(nil)

func (*quietHoursStatus) Inspect(_ context.Context, req heartbeat.InspectRequest) (heartbeat.InspectResult, error) {
	if req.Target.AgentName == "missing-definition" {
		return heartbeat.InspectResult{}, heartbeat.ErrAuthoringAgentNotFound
	}
	return heartbeat.InspectResult{Policy: heartbeat.ResolvedPolicy{Preferences: heartbeat.Preferences{
		ActiveHours: []heartbeat.TimeWindow{{Start: "09:00", End: "17:00"}},
	}}}, nil
}

func testQuietAgentHours(t *testing.T) {
	t.Helper()
	t.Run(
		"Should preserve agents with missing definitions or workspaces and still return healthy hours",
		func(t *testing.T) {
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
			for _, name := range []string{"healthy", "missing-definition", "missing-workspace"} {
				if err := db.InsertWorkspace(
					t.Context(),
					workspacepkg.Workspace{ID: name, Name: name, RootDir: t.TempDir()},
				); err != nil {
					t.Fatal(err)
				}
				_, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
					AgentName:         name,
					WorkspaceID:       name,
					ProfileID:         store.DefaultProfileID,
					CreatedByKind:     "human",
					PermissionCeiling: "{}",
				}, 10)
				if err != nil {
					t.Fatal(err)
				}
			}
			root := t.TempDir()
			storeFailure := errors.New("synthetic workspace store failure")
			var resolveError error
			resolveCalls := 0
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{
					ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
						resolveCalls++
						if resolveError != nil {
							return workspacepkg.ResolvedWorkspace{}, resolveError
						}
						if ref == "missing-workspace" {
							return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
						}
						return workspacepkg.ResolvedWorkspace{ID: ref, RootDir: root}, nil
					},
					GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
						if ref == "unreadable" {
							return workspacepkg.Workspace{}, errors.New("read /other-workspace/identity: denied")
						}
						return workspacepkg.Workspace{ID: ref, RootMissing: true}, nil
					},
				},
			)
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Store:     db.Instances(),
				Authority: agentinstance.Authority{Callers: db.Instances()},
			}
			fixture.Handlers.HeartbeatStatus = &quietHoursStatus{}
			fixture.Engine.GET("/quiet", fixture.Handlers.ListAgentInstanceQuietCheckIns)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), "GET", "/quiet", nil))
			var result contract.QuietCheckInsResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(result.Agents) != 3 {
				t.Fatalf("quiet: %d %s", response.Code, response.Body.String())
			}
			for _, agent := range result.Agents {
				expected := 0
				if agent.AgentName == "healthy" {
					expected = 1
				}
				if len(agent.ActiveHours) != expected {
					t.Fatalf("hours: %#v", agent)
				}
			}
			resolveError = workspacepkg.ErrWorkspaceRootMissing
			response = httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/quiet?workspace=healthy", nil),
			)
			result = contract.QuietCheckInsResponse{}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(result.Agents) != 1 || result.Agents[0].WorkspaceID != "healthy" {
				t.Fatalf("missing root: %d %s", response.Code, response.Body.String())
			}
			resolveCalls = 0
			response = httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/quiet?workspace=without-agents", nil),
			)
			result = contract.QuietCheckInsResponse{}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(result.Agents) != 0 || resolveCalls != 0 {
				t.Fatalf("filter: %d %s, %d runtime resolutions", response.Code, response.Body.String(), resolveCalls)
			}
			response = httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(t.Context(), "GET", "/quiet?workspace=unreadable", nil),
			)
			if response.Code != 422 || !strings.Contains(response.Body.String(), "unreadable") ||
				strings.Contains(response.Body.String(), "other-workspace") {
				t.Fatalf("unreadable workspace: %d %s", response.Code, response.Body.String())
			}
			resolveError = storeFailure
			response = httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), "GET", "/quiet", nil))
			if response.Code != 500 || response.Body.Len() == 0 {
				t.Fatalf("store failure: %d %s", response.Code, response.Body.String())
			}
		},
	)
}
