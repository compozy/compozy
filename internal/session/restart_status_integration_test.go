//go:build integration

package session

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// The same database rows drive the manager and the SQL page filter.
func TestRestartCatalogProjection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openManagerInputQueueStore(t)
	var historyReads atomic.Int64
	h := newHarness(t, WithSessionCatalog(db), WithSessionInputQueueStore(db),
		WithQueryStore(func(_ context.Context, owner store.SessionDBOwner, _ string) (EventReadCloser, error) {
			historyReads.Add(1)
			return nil, fmt.Errorf("unexpected session history read for %s", owner.SessionID)
		}))
	registerManagerInputQueueWorkspace(t, db, h)
	stamp := store.FormatTimestamp(time.Now())
	query := store.SessionCatalogPageQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: h.workspaceID,
		Sort:        "recent",
		Limit:       50,
	}
	t.Run("Should read 1000 idle sessions without starting a provider or opening history (IT-002)", func(t *testing.T) {
		now := time.Now().UTC()
		for i := 1; i <= 1000; i++ {
			id := fmt.Sprintf("idle-%04d", i)
			dir := filepath.Join(h.homePaths.SessionsDir, id)
			meta := store.SessionMeta{
				ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
				AgentName: "coder", Provider: "claude", SessionType: string(SessionTypeUser),
				State: string(StateStopped), RuntimeStatus: store.SessionRuntimeReady,
				StopReason: new(store.StopUserCanceled), StopActor: stopActorDaemon, StopDetail: daemonStoppedDetail,
				CreatedAt: now, UpdatedAt: now,
			}
			if err := store.WriteSessionMeta(store.SessionMetaFile(dir), &meta); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.DB().
			ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1000)
 INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,session_type,stop_reason,stop_actor,stop_detail,created_at,updated_at)
 SELECT printf('idle-%04d',i),?,'coder',?,'stopped','user','user_canceled','daemon','daemon stopped by user',?,? FROM n`, store.DefaultProfileID, h.workspaceID, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
			t.Fatal(err)
		}
		summary, err := h.manager.StatusSummary(ctx)
		if err != nil || summary.ByBadge[string(BadgeIdle)] != 1000 {
			t.Fatalf("status after boot = %+v, %v", summary, err)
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
		h.driver.mu.Lock()
		starts := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if starts != 0 || historyReads.Load() != 0 || len(h.manager.activeSessions()) != 0 {
			t.Fatalf("provider starts = %d, history reads = %d", starts, historyReads.Load())
		}
	})
	t.Run("Should match Go and SQL on each restart page (IT-001)", func(t *testing.T) {
		for i, tc := range []struct {
			phase                                  string
			want                                   Badge
			quota                                  int
			daemonStop, archived, parked, returned bool
		}{
			{phase: "held", want: BadgeWaiting}, {phase: "claimed", want: BadgeWaiting},
			{phase: "needs_you", want: BadgeNeedsAttention}, {phase: "asking", want: BadgeWaitingForInput},
			{phase: "unchecked", want: BadgeIdle}, {want: BadgeStopped}, {want: BadgeDone}, {want: BadgeFailed},
			{phase: "needs_you", want: BadgeWaiting, quota: 1},
			{phase: "needs_you", want: BadgeNeedsAttention, quota: quotaGateMaxRefusals},
			{daemonStop: true, want: BadgeDone},
			{phase: "asking", archived: true, want: BadgeIdle},
			{phase: "needs_you", parked: true, want: BadgeIdle},
			{returned: true, want: BadgeNeedsAttention},
			{quota: 1, returned: true, want: BadgeNeedsAttention},
		} {
			id := fmt.Sprintf("restart-%d", i)
			reason, actor := "shutdown", "daemon"
			if tc.daemonStop {
				reason = "user_canceled"
			} else if tc.want == BadgeStopped {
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
			if tc.quota != 0 {
				now := time.Now().UTC()
				_, created, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
					ID: "inq-" + id, SessionID: id, Text: "Resume work", Now: now,
					QuotaWait: &store.SessionInputQuotaWait{
						Mode: store.SessionInputQuotaWaitModeReplay, Provider: "claude", SourceTurnID: "turn-" + id,
						WaitStartedAt: now, RefusedAt: now, Attempt: tc.quota,
					},
				})
				if err != nil || !created {
					t.Fatalf("quota wait = %t, %v", created, err)
				}
			}
			execSessionListFixture(ctx, t, db, `UPDATE sessions SET
 archived_at = CASE WHEN ? THEN updated_at END, parked_at = CASE WHEN ? THEN updated_at END,
 later_returned_at = CASE WHEN ? THEN updated_at END WHERE id = ?`, tc.archived, tc.parked, tc.returned, id)
			q := query
			q.Archive, q.Later = ArchiveInclude, LaterInclude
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
				if info.ID != id {
					continue
				}
				found = true
				row := &page.Sessions[j]
				if got := sessionCatalogBadge(row); got != tc.want {
					t.Fatalf("%s cursor badge = %s, want %s", id, got, tc.want)
				}
				assertRestartCatalogCursor(t, db, q, row)
			}
			if !found {
				t.Fatalf("%s missing from %s page", id, tc.want)
			}
		}
	})
}

// Moving only the timestamp must cross the SQL boundary in the same rank or band.
func assertRestartCatalogCursor(
	t *testing.T,
	db store.SessionCatalogPager,
	q store.SessionCatalogPageQuery,
	row *store.SessionInfo,
) {
	t.Helper()
	for _, sort := range []string{ListSortAttention, ListSortNavigator} {
		q.Sort = sort
		position := sessionCatalogPosition(row, sort)
		q.After = &position
		for _, before := range []bool{false, true} {
			if before {
				position.PrimaryAt = position.PrimaryAt.Add(time.Second)
			}
			page, err := db.PageSessions(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			found := slices.ContainsFunc(page.Sessions, func(r store.SessionInfo) bool { return r.ID == row.ID })
			if found != before {
				t.Fatalf("%s %s cursor disagrees with SQL at %+v", row.ID, sort, position)
			}
		}
	}
}
