//go:build integration

package session

import (
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// The same database rows drive the manager and the SQL page filter.
func TestRestartCatalogProjection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, WithSessionCatalog(db), WithSessionInputQueueStore(db))
	registerManagerInputQueueWorkspace(t, db, h)
	stamp := store.FormatTimestamp(time.Now())
	query := store.SessionCatalogPageQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: h.workspaceID,
		Sort:        "recent",
		Limit:       50,
	}
	t.Run("Should read 1000 idle sessions without starting a provider or opening history (IT-002)", func(t *testing.T) {
		if _, err := db.DB().
			ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1000)
 INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,session_type,stop_reason,stop_actor,stop_detail,created_at,updated_at)
 SELECT printf('idle-%04d',i),?,'coder',?,'stopped','user','user_canceled','daemon','daemon stopped by user',?,? FROM n`, store.DefaultProfileID, h.workspaceID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		q := query
		q.Badges = []string{string(BadgeIdle)}
		page, err := db.PageSessions(ctx, q)
		if err != nil || page.Total != 1000 || len(page.Sessions) != q.Limit {
			t.Fatalf("idle page = %d of %d, %v", len(page.Sessions), page.Total, err)
		}
		for i := range page.Sessions {
			info := InfoFromCatalog(&page.Sessions[i])
			if BadgeForInfo(info) != BadgeIdle || info.Restart == nil || info.Restart.State != RestartStateIdle {
				t.Fatalf("idle session = %+v", info)
			}
		}
		if len(managerPromptCalls(h)) != 0 || len(h.manager.activeSessions()) != 0 {
			t.Fatal("catalog read started a provider")
		}
	})
	t.Run("Should match Go and SQL on each restart page (IT-001)", func(t *testing.T) {
		for i, tc := range []struct {
			phase string
			want  Badge
		}{{"held", BadgeWaiting}, {"claimed", BadgeWaiting}, {"needs_you", BadgeNeedsAttention}, {"asking", BadgeWaitingForInput}, {"unchecked", BadgeIdle}, {"", BadgeStopped}, {"", BadgeDone}, {"", BadgeFailed}} {
			id := fmt.Sprintf("restart-%d", i)
			reason, actor := "shutdown", "daemon"
			if tc.want == BadgeStopped {
				reason, actor = "user_canceled", "human"
			}
			if _, err := db.DB().
				ExecContext(ctx, `INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,session_type,stop_reason,stop_actor,stop_detail,created_at,updated_at,last_settled_revision,failure_kind)
 VALUES (?,?,'restart-test',?,'stopped','user',?,?,'daemon stopped by user',?,?,?,?)`, id, store.DefaultProfileID, h.workspaceID, reason, actor, stamp, stamp, tc.want == BadgeDone, map[bool]any{true: string(store.FailurePrompt)}[tc.want == BadgeFailed]); err != nil {
				t.Fatal(err)
			}
			if tc.phase != "" {
				if _, err := db.DB().
					ExecContext(ctx, `INSERT INTO session_interruptions(id,session_id,turn_id,workspace_id,profile_id,interrupted_at,state,updated_at)
 VALUES (?,?,?, ?,?,?,?,?)`, "int-"+id, id, "turn-"+id, h.workspaceID, store.DefaultProfileID, stamp, tc.phase, stamp); err != nil {
					t.Fatal(err)
				}
			}
			q := query
			q.AgentName = "restart-test"
			q.Badges = []string{string(tc.want)}
			page, err := db.PageSessions(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for j := range page.Sessions {
				info := InfoFromCatalog(&page.Sessions[j])
				if got := BadgeForInfo(info); got != tc.want {
					t.Fatalf("%s SQL=%s Go=%s", info.ID, tc.want, got)
				}
				found = found || info.ID == id
			}
			if !found {
				t.Fatalf("%s missing from %s page", id, tc.want)
			}
		}
	})
}
