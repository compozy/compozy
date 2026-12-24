package core_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func testQuietCheckInReads(t *testing.T) {
	t.Helper()
	testQuietAgentHours(t)
	t.Run(
		"Should return current idle agents and model source failures independently of quiet filters",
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
			var instances []agentinstance.Instance
			for _, name := range []string{"paused", "disabled", "no-history"} {
				instance, _, err := db.Instances().
					AdmitCreate(t.Context(), agentinstance.Instance{AgentName: name, ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
				if err != nil {
					t.Fatal(err)
				}
				instances = append(instances, instance)
			}
			if _, err := db.DB().
				ExecContext(t.Context(), "UPDATE agent_instances SET state='paused' WHERE id=?", instances[0].ID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(t.Context(), "UPDATE agent_instances SET checks_enabled=0 WHERE id=?", instances[1].ID); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
   (id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at,sources_asked)
   VALUES ('model-check','','paused',?,'timer','quiet','quiet',?,?,1)`, instances[0].ID, store.FormatTimestamp(now), store.FormatTimestamp(now.Add(time.Hour))); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_source_outcomes
   (check_id,instance_id,source_id,polled,result,error_code,last_success_at,created_at,expires_at)
   VALUES ('model-check',?,'alarms',0,'failing','source_timeout',?,?,?)`, instances[0].ID, store.FormatTimestamp(now.Add(-time.Hour)), store.FormatTimestamp(now), store.FormatTimestamp(now.Add(time.Hour))); err != nil {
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
				Authority: agentinstance.Authority{Callers: db.Instances()},
			}
			fixture.Engine.GET("/instances/quiet-check-ins", fixture.Handlers.ListAgentInstanceQuietCheckIns)
			fixture.Engine.GET("/instances/:id/check-ins", fixture.Handlers.ListAgentInstanceCheckIns)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(
					t.Context(),
					"GET",
					"/instances/quiet-check-ins?reason=nothing_found",
					nil,
				),
			)
			var result contract.QuietCheckInsResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(result.Agents) != 3 || len(result.Groups) != 0 ||
				len(result.SourceFailures) != 1 ||
				result.RecordedTotal != 1 ||
				result.CalledModelTotal != 1 ||
				result.SourceFailures[0].CalledModelCount != 1 {
				t.Fatalf("quiet read: %d %s", response.Code, response.Body.String())
			}
			agents := map[string]contract.QuietCheckAgent{}
			for _, agent := range result.Agents {
				agents[agent.AgentInstanceID] = agent
			}
			if agents[instances[0].ID].State != "paused" || agents[instances[1].ID].ChecksEnabled {
				t.Fatalf("current agent state: %#v", result.Agents)
			}
			if name := agents[instances[0].ID].ProfileName; name != "default" {
				t.Fatalf("owning profile = %q, want default", name)
			}
			response = httptest.NewRecorder()
			fixture.Engine.ServeHTTP(
				response,
				httptest.NewRequestWithContext(
					t.Context(),
					"GET",
					"/instances/"+instances[0].ID+"/check-ins?failed_source=alarms&evidence=recorded",
					nil,
				),
			)
			var checks contract.AgentInstanceCheckInsResponse
			if err := json.Unmarshal(response.Body.Bytes(), &checks); err != nil {
				t.Fatal(err)
			}
			if response.Code != 200 || len(checks.CheckIns) != 1 || !checks.CheckIns[0].CalledModel ||
				checks.CheckIns[0].Sources[0].LastSuccessAt == "" {
				t.Fatalf("filtered checks: %d %s", response.Code, response.Body.String())
			}
			for _, query := range []string{"quiet_reason=invalid", "evidence=invalid", "since=invalid", "since=2026-12-02T00:00:00Z&until=2026-12-01T00:00:00Z"} {
				response := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(
					response,
					httptest.NewRequestWithContext(
						t.Context(),
						"GET",
						"/instances/"+instances[0].ID+"/check-ins?"+query,
						nil,
					),
				)
				if response.Code != 422 || response.Body.Len() == 0 {
					t.Fatalf("validation: %d %s", response.Code, response.Body.String())
				}
			}
		},
	)
}
