//go:build integration

package core_test

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestAgentInstanceSparseActivityScaleIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should serve sparse activity from a million telemetry events without cancellations", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "million.db"))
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
		started := time.Now()
		if _, err := db.DB().
			ExecContext(ctx, `WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<1000000)
          INSERT INTO seed.event_summaries(id,profile_id,workspace_id,agent_name,type,timestamp,content_json)
          SELECT 'load-'||x, ?, '', CASE WHEN x<=10 THEN 'sparse' ELSE 'busy' END, 'thought', '2026-11-01T12:00:00Z', '{"text":"retained telemetry payload"}' FROM n`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, "DETACH DATABASE seed"); err != nil {
			t.Fatal(err)
		}
		t.Logf("seeded 1000000 events in %s", time.Since(started))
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
		samples := make([]time.Duration, 100)
		for i := range samples {
			request := httptest.NewRequestWithContext(ctx, "GET", "/api/agents/sparse/activity", nil)
			response := httptest.NewRecorder()
			started := time.Now()
			fixture.Engine.ServeHTTP(response, request)
			samples[i] = time.Since(started)
			if response.Code != 200 {
				t.Fatalf("read %d status=%d body=%s", i, response.Code, response.Body.String())
			}
			var result agentinstance.Activity
			decodeJSON(t, response.Body.Bytes(), &result)
			if len(result.BusyByHour) != 1 || result.BusyByHour[0].Events != 10 {
				t.Fatalf("sparse activity=%+v", result)
			}
		}
		slices.Sort(samples)
		if samples[94] >= 100*time.Millisecond {
			t.Fatalf("sparse activity p95=%s, want below 100ms", samples[94])
		}
		t.Logf(
			"GET /api/agents/sparse/activity: n=100 p50=%s p95=%s max=%s status499=0",
			samples[49],
			samples[94],
			samples[99],
		)
		for range 20 {
			request := httptest.NewRequestWithContext(
				ctx,
				"POST",
				"/api/agents/activity",
				strings.NewReader(
					`{"days":14,"items":[{"name":"sparse","workspaces":["@user"]},{"name":"quiet-a","workspaces":["@user"]},{"name":"quiet-b","workspaces":["@user"]},{"name":"quiet-c","workspaces":["@user"]}]}`,
				),
			)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, request)
			if response.Code != 200 {
				t.Fatalf("team batch status=%d body=%s", response.Code, response.Body.String())
			}
		}
	})
}
