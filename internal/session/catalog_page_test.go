package session

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestCatalogInstanceOverlay(t *testing.T) {
	t.Parallel()
	for _, live := range []bool{false, true} {
		name := "Should rank a durable main before the first page cut"
		if live {
			name = "Should rank a live main before the first page cut"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			manager := newWorkspaceSessionReadFixture(t, 4, 1)
			db := manager.sessionCatalog.(*globaldb.GlobalDB)
			const main = "sess-read-000"
			const workspace = "ws-read-00"
			target := &Session{
				ID:          main,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspace,
				AgentName:   "coder",
				Provider:    "claude",
				State:       StateActive,
				CreatedAt:   benchmarkSessionTime,
				UpdatedAt:   benchmarkSessionTime.Add(-time.Hour),
			}
			execSessionListFixture(
				ctx,
				t,
				db,
				"UPDATE sessions SET state='active',updated_at=? WHERE id=?",
				store.FormatTimestamp(target.UpdatedAt),
				main,
			)
			instance, err := db.Instances().
				Adopt(ctx, agentinstance.Instance{ProfileID: target.ProfileID, WorkspaceID: workspace,
					AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}"}, main, 10)
			if err != nil {
				t.Fatal(err)
			}
			if live {
				manager.sessions[main] = target
			}
			q := ListQuery{
				ReadScope:   store.ReadScope{ProfileID: target.ProfileID},
				WorkspaceID: workspace,
				Limit:       1,
				Sort:        ListSortAttention,
			}
			read := func(q ListQuery) ListPage {
				t.Helper()
				page, err := manager.ListPage(ctx, q)
				if err != nil {
					t.Fatal(err)
				}
				return page
			}
			refresh := func() {
				t.Helper()
				items, err := db.Instances().InstanceCatalog(ctx, []string{instance.ID}, false)
				if err != nil || len(items) != 1 {
					t.Fatalf("instance signals: %+v, %v", items, err)
				}
				q.InstanceSignals = store.SessionInstanceSignals{main: items[0].Signal}
			}
			refresh()
			if before := read(q); before.Total != 4 || len(before.Sessions) != 1 || before.Sessions[0].ID == main {
				t.Fatalf("quiet main should start beyond page one: %+v", before)
			}
			execSessionListFixture(
				ctx,
				t,
				db,
				`INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at,picks_tracked)
				VALUES ('report',?,'occ:check','proposal','{"proposals":[{}]}',?,1)`,
				instance.ID,
				store.FormatTimestamp(benchmarkSessionTime),
			)
			refresh()
			for _, labels := range []*store.LabelQuery{nil, {Include: true, View: "rows"}} {
				q.Labels = labels
				first := read(q)
				if first.Total != 4 || first.NextCursor == "" || len(first.Sessions) != 1 ||
					first.Sessions[0].ID != main ||
					first.Sessions[0].InstanceID != instance.ID ||
					BadgeForInfo(first.Sessions[0]) != BadgeNeedsAttention ||
					first.Sessions[0].BoardColumn != BoardNeedsYou ||
					first.NeedsYou == nil ||
					*first.NeedsYou != 1 {
					t.Fatalf("first page: %+v", first)
				}
				next := q
				next.Cursor = first.NextCursor
				second := read(next)
				if len(second.Sessions) != 1 || second.Sessions[0].ID == main || second.Total != 4 {
					t.Fatalf("second page: %+v", second)
				}
				next.InstanceCaller = "another-session"
				if _, err := manager.ListPage(ctx, next); !errors.Is(err, ErrListCursorInvalid) {
					t.Fatalf("cross-caller cursor: %v", err)
				}
				narrow := q
				narrow.AttentionOnly = true
				narrow.Columns = []string{string(BoardNeedsYou)}
				narrow.Badges = []Badge{BadgeNeedsAttention}
				if hits := read(narrow); hits.Total != 1 ||
					!slices.Equal(sessionListFixtureIDs(hits.Sessions), []string{main}) {
					t.Fatalf("attention page: %+v", hits)
				}
				facets, err := manager.CatalogFacets(ctx, narrow)
				if err != nil || facets.Facets.NeedsYou != 1 || facets.Facets.Board.NeedsYou != 1 ||
					facets.Facets.All != 4 {
					t.Fatalf("facets: %+v, %v", facets, err)
				}
				narrow.InstanceSignals = nil
				if hits := read(narrow); hits.Total != 0 || len(hits.Sessions) != 0 {
					t.Fatalf("unauthorized hits: %+v", hits)
				}
				facets, err = manager.CatalogFacets(ctx, narrow)
				if err != nil || facets.Facets.NeedsYou != 0 || facets.Facets.Board.NeedsYou != 0 {
					t.Fatalf("unauthorized facets: %+v, %v", facets, err)
				}
			}
			q.Labels = nil
			execSessionListFixture(ctx, t, db, "UPDATE agent_instance_reports SET picks_tracked=0")
			checkColumn := func(column BoardColumn) {
				t.Helper()
				refresh()
				filter := q
				filter.State = string(StateActive)
				filter.Columns = []string{string(column)}
				page := read(filter)
				if page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != main ||
					page.Sessions[0].BoardColumn != column {
					t.Fatalf("expected %s: %+v", column, page)
				}
				facets, err := manager.CatalogFacets(ctx, filter)
				var want store.SessionBoardCounts
				want.Add(string(column), 1)
				if err != nil || facets.Facets.Board != want {
					t.Fatalf("expected %s facets: %+v, %v", column, facets, err)
				}
			}
			checkColumn(BoardWaiting)
			if live {
				target.currentTurnID = "turn"
				checkColumn(BoardWorking)
				target.currentTurnID = ""
			}
			execSessionListFixture(ctx, t, db, "UPDATE agent_instances SET state='paused',pause_reason='manual'")
			checkColumn(BoardDone)
			execSessionListFixture(ctx, t, db, "UPDATE agent_instances SET pause_reason='unattended'")
			checkColumn(BoardNeedsYou)
			execSessionListFixture(
				ctx,
				t,
				db,
				"UPDATE agent_instances SET state='active',pause_reason='',checks_enabled=0",
			)
			checkColumn(BoardDone)
			execSessionListFixture(ctx, t, db, `INSERT INTO agent_skill_reviews
				(id,instance_id,profile_id,workspace_id,agent_name,skill_name,digest,state,draft_path,created_at)
				VALUES ('review',?,?,?,'coder','review','digest','pending','draft',?)`,
				instance.ID, instance.ProfileID, workspace, store.FormatTimestamp(benchmarkSessionTime))
			checkColumn(BoardNeedsYou)
			execSessionListFixture(ctx, t, db, "UPDATE agent_skill_reviews SET state='rejected'")
			checkColumn(BoardDone)
			execSessionListFixture(ctx, t, db, `INSERT INTO agent_instance_reports
				(id,instance_id,source_key,kind,payload,state,created_at)
				VALUES ('failure',?,'occ:failed','failure','{}','delivered',?)`,
				instance.ID, store.FormatTimestamp(benchmarkSessionTime))
			checkColumn(BoardNeedsYou)
			if _, err := db.Instances().
				MarkSeen(ctx, instance.ID, agentinstance.LocalOperator, benchmarkSessionTime); err != nil {
				t.Fatal(err)
			}
			checkColumn(BoardDone)
			execSessionListFixture(
				ctx,
				t,
				db,
				"UPDATE sessions SET parent_session_id=?,lineage_kind='provenance' WHERE id='sess-read-001'",
				main,
			)
			execSessionListFixture(
				ctx,
				t,
				db,
				`INSERT INTO session_pending_interactions(interaction_id,session_id,kind,provider_request_id,status,created_at)
				VALUES ('approval','sess-read-001','permission','provider','orphaned',?)`,
				store.FormatTimestamp(benchmarkSessionTime),
			)
			refresh()
			q.Columns = []string{string(BoardNeedsYou)}
			q.HideChildren = true
			if got := read(q); !slices.Equal(sessionListFixtureIDs(got.Sessions), []string{main}) {
				t.Fatalf("orphaned approval: %+v", got)
			}
		})
	}
}

func TestCatalogInstanceActivity(t *testing.T) {
	t.Run(
		"Should keep the activity cursor stable through a quiet ambient check and advance it on a briefing",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			manager := newWorkspaceSessionReadFixture(t, 2, 1)
			db := manager.sessionCatalog.(*globaldb.GlobalDB)
			const main = "sess-read-000"
			const workspace = "ws-read-00"
			now := benchmarkSessionTime.Add(time.Hour)
			repo := db.Instances()
			instance, err := repo.Adopt(
				ctx,
				agentinstance.Instance{
					ProfileID:         store.DefaultProfileID,
					WorkspaceID:       workspace,
					AgentName:         "coder",
					CreatedByKind:     "human",
					PermissionCeiling: "{}",
				},
				main,
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			initial := store.FormatTimestamp(benchmarkSessionTime.Add(-time.Hour))
			execSessionListFixture(
				ctx,
				t,
				db,
				"UPDATE sessions SET state='active',last_update_at=? WHERE id=?",
				initial,
				main,
			)
			read := func() ListPage {
				t.Helper()
				items, err := repo.InstanceCatalog(ctx, []string{instance.ID}, false)
				if err != nil || len(items) != 1 {
					t.Fatalf("signals: %+v, %v", items, err)
				}
				page, err := manager.ListPage(
					ctx,
					ListQuery{
						ReadScope:       store.ReadScope{ProfileID: instance.ProfileID},
						WorkspaceID:     workspace,
						Limit:           1,
						Sort:            ListSortLastActivity,
						InstanceSignals: store.SessionInstanceSignals{main: items[0].Signal},
					},
				)
				if err != nil || len(page.Sessions) != 1 || page.NextCursor == "" {
					t.Fatalf("activity: %+v, %v", page, err)
				}
				return page
			}
			before := read()
			admitted, err := repo.Admit(
				ctx,
				heartbeat.AdmitRequest{
					InstanceID:    instance.ID,
					OccurrenceID:  "ambient",
					Now:           now,
					NextWakeAt:    now.Add(time.Hour),
					MaxConcurrent: 1,
				},
			)
			if err != nil || !admitted {
				t.Fatalf("admit: %v, %v", admitted, err)
			}
			running, err := repo.InstanceCatalog(ctx, []string{instance.ID}, true)
			if err != nil || len(running) != 1 || running[0].Summary.LastCheckStatus != "running" ||
				running[0].Summary.LastCheckAt == nil || !running[0].Summary.LastCheckAt.Equal(now) ||
				running[0].Signal.Column != store.SessionBoardWorking {
				t.Fatalf("running summary: %+v, %v", running, err)
			}
			result, err := repo.Finish(
				ctx,
				&heartbeat.FinishRequest{
					InstanceID:   instance.ID,
					OccurrenceID: "ambient",
					Source:       "timer",
					Result:       "quiet",
					Reason:       "quiet",
					Now:          now.Add(time.Minute),
					NextWakeAt:   now.Add(time.Hour),
					ExpiresAt:    now.Add(24 * time.Hour),
				},
			)
			if err != nil || !result.Changed {
				t.Fatalf("finish: %+v, %v", result, err)
			}
			var stamp string
			err = db.DB().QueryRowContext(ctx, "SELECT last_update_at FROM sessions WHERE id=?", main).Scan(&stamp)
			if err != nil || stamp != initial {
				t.Fatalf("quiet check changed activity from %s to %s: %v", initial, stamp, err)
			}
			if after := read(); after.NextCursor != before.NextCursor || after.Sessions[0].ID == main {
				t.Fatalf("quiet check changed order: %+v", after)
			}
			items, err := repo.InstanceCatalog(ctx, []string{instance.ID}, true)
			if err != nil || len(items) != 1 || items[0].Summary.LastCheckStatus != "quiet" ||
				items[0].Summary.LastCheckAt == nil ||
				items[0].Summary.NextWakeAt == nil {
				t.Fatalf("quiet summary: %+v, %v", items, err)
			}
			execSessionListFixture(
				ctx,
				t,
				db,
				`INSERT INTO agent_instance_reports (id,instance_id,source_key,kind,payload,created_at)
			VALUES ('news',?,'briefing','activity','{"reason":"scheduled_briefing"}',?)`,
				instance.ID,
				store.FormatTimestamp(now.Add(2*time.Minute)),
			)
			if reported := read(); reported.Sessions[0].ID != main || reported.NextCursor == before.NextCursor {
				t.Fatalf("briefing did not advance activity: %+v", reported)
			}
		},
	)
}

func TestCatalogCredentialAttentionAfterCrash(t *testing.T) {
	t.Parallel()
	for _, order := range []string{ListSortAttention, ListSortNavigator} {
		t.Run("Should keep a pending request after failure dismissal across pages in "+order, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			manager := newWorkspaceSessionReadFixture(t, 2, 1)
			db := manager.sessionCatalog.(*globaldb.GlobalDB)
			const crashed = "sess-read-000"
			execSessionListFixture(
				ctx,
				t,
				db,
				`UPDATE sessions SET stop_reason='shutdown',pending_credential_count=1,attention_changed_at=? WHERE workspace_id=?`,
				store.FormatTimestamp(benchmarkSessionTime),
				"ws-read-00",
			)
			execSessionListFixture(
				ctx,
				t,
				db,
				`UPDATE sessions SET stop_reason='agent_crashed',failure_kind='process_exit',attention_changed_at=? WHERE id=?`,
				store.FormatTimestamp(benchmarkSessionTime.Add(time.Minute)),
				crashed,
			)
			q := ListQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-read-00",
				Sort:        order,
				Limit:       1,
			}
			read := func(want string, badge Badge) string {
				t.Helper()
				p, err := manager.ListPage(ctx, q)
				if err != nil || len(p.Sessions) != 1 || p.Sessions[0].ID != want ||
					BadgeForInfo(p.Sessions[0]) != badge {
					t.Fatalf("want %s with %s, got %+v, %v", want, badge, p, err)
				}
				return p.NextCursor
			}
			read(crashed, BadgeFailed)
			execSessionListFixture(
				ctx,
				t,
				db,
				"UPDATE sessions SET failure_seen_at=? WHERE id=?",
				store.FormatTimestamp(benchmarkSessionTime.Add(2*time.Minute)),
				crashed,
			)
			q.Cursor = read(crashed, BadgeWaitingForAuth)
			if q.Cursor == "" {
				t.Fatal("missing next cursor")
			}
			if read("sess-read-001", BadgeWaitingForAuth) != "" {
				t.Fatal("extra page")
			}
		})
	}
}
