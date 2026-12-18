package globaldb

import (
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

func catalogMainFixture(t *testing.T) (*GlobalDB, agentinstance.Instance) {
	t.Helper()
	db := openTestGlobalDB(t)
	ws, main := registerHeartbeatWorkspaceAndSession(t, db, "board", "sess-board")
	instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID:         store.DefaultProfileID,
		WorkspaceID:       ws,
		AgentName:         "coder",
		CreatedByKind:     "human",
		PermissionCeiling: "{}",
	}, main, 10)
	if err != nil {
		t.Fatal(err)
	}
	return db, instance
}

func TestSessionCatalogInstanceBoard(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, pause, column, badge            string
		checks, schedule, checking, prompting bool
	}{
		{name: "Should wait for checks", checks: true, column: "waiting", badge: "waiting"},
		{name: "Should wait for an enabled schedule", schedule: true, column: "waiting", badge: "waiting"},
		{name: "Should finish when all sources are off", column: "done", badge: "idle"},
		{name: "Should finish during a manual pause", pause: "manual", checks: true, column: "done", badge: "idle"},
		{name: "Should work while checking", checking: true, column: "working", badge: "running"},
		{name: "Should work during a main prompt", prompting: true, checks: true, column: "working", badge: "running"},
		{name: "Should elevate a daily budget pause above a prompt", pause: "daily_budget", prompting: true, column: "needs_you", badge: "needs-attention"},
		{name: "Should elevate a recovery pause", pause: "daily_budget_recovery", column: "needs_you", badge: "needs-attention"},
		{name: "Should elevate fatigue", pause: "fatigue", column: "needs_you", badge: "needs-attention"},
		{name: "Should elevate unattended work", pause: "unattended", column: "needs_you", badge: "needs-attention"},
		{name: "Should elevate a missing definition", pause: "definition_missing", column: "needs_you", badge: "needs-attention"},
		{name: "Should elevate a changed definition", pause: "definition_not_always_on", column: "needs_you", badge: "needs-attention"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, main := catalogMainFixture(t)
			exec := func(statement string, args ...any) {
				t.Helper()
				if _, err := db.DB().ExecContext(ctx, statement, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(`UPDATE agent_instances SET checks_enabled=?,state=CASE WHEN ?='' THEN 'active' ELSE 'paused' END,
				pause_reason=? WHERE id=?`, tc.checks, tc.pause, tc.pause, main.ID)
			if tc.checking {
				exec("UPDATE agent_instance_wake_state SET occurrence_id='running' WHERE instance_id=?", main.ID)
			}
			if tc.prompting {
				exec(`UPDATE sessions SET activity_json='{"turn_id":"active"}' WHERE id=?`, main.MainSessionID)
			}
			exec(
				`INSERT INTO automation_jobs (id,profile_id,scope,name,agent_name,workspace_id,prompt,schedule,enabled,retry,fire_limit,target_kind,created_at,updated_at)
				VALUES ('watch',?,'workspace','watch','coder',?,'','{}',?,'{}','{}','agent_instance','now','now')`,
				main.ProfileID,
				main.WorkspaceID,
				tc.schedule,
			)
			rows, err := db.Instances().InstanceCatalog(ctx, []string{main.ID}, true)
			if err != nil || len(rows) != 1 {
				t.Fatalf("instance projection: %+v, %v", rows, err)
			}
			item := rows[0]
			if (item.Summary.ActiveSchedulesCount == 1) != tc.schedule ||
				item.Summary.DailyBudgetExceeded != (tc.pause == "daily_budget" || tc.pause == "daily_budget_recovery") {
				t.Fatalf("summary: %+v", item.Summary)
			}
			q := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: main.ProfileID},
				WorkspaceID: main.WorkspaceID,
				Sort:        "attention",
				Limit:       1,
				Archive:     store.SessionArchiveExclude,
				Later:       store.SessionLaterExclude,
				Columns: []string{
					tc.column,
				},
				Badges:          []string{tc.badge},
				InstanceSignals: store.SessionInstanceSignals{item.MainID: item.Signal},
			}
			page, err := db.PageSessions(ctx, q)
			if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != main.MainSessionID ||
				(page.NeedsYou == 1) != (tc.column == "needs_you") || (page.Working == 1) != (tc.column == "working") {
				t.Fatalf("board page: %+v, %v", page, err)
			}
			facets, err := db.SessionCatalogFacets(ctx, q)
			var want store.SessionBoardCounts
			want.Add(tc.column, 1)
			if err != nil || facets.Facets.Board != want || facets.Facets.NeedsYou != page.NeedsYou ||
				facets.Facets.Working != page.Working {
				t.Fatalf("board facets: %+v, %v", facets, err)
			}
			q.InstanceSignals = nil
			q.Columns = []string{"done"}
			q.Badges = []string{"idle"}
			if tc.prompting {
				q.Columns = []string{"working"}
				q.Badges = []string{"running"}
			}
			plain, err := db.PageSessions(ctx, q)
			if err != nil || plain.Total != 1 || plain.NeedsYou != 0 {
				t.Fatalf("ordinary catalog: %+v, %v", plain, err)
			}
		})
	}
}
