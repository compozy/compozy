package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/mobilepush"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

const (
	sessionCatalogRecentIndex   = "idx_sessions_catalog_recent"
	sessionCatalogActivityIndex = "idx_sessions_catalog_activity"
)

func TestListSessionsWorkspaceStateIndex(t *testing.T) {
	t.Parallel()

	t.Run("Should return independent session snapshots across nullable catalog fields", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "snapshots", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for i, id := range []string{"first", "middle", "last"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, at)
			info.UpdatedAt = at.Add(time.Duration(i) * time.Minute)
			if id != "middle" {
				acpID := "acp-" + id
				info.ACPSessionID = &acpID
				info.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: "failure-" + id}
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		query := store.SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace,
		}
		for range 2 {
			rows, err := db.ListSessions(ctx, query)
			if err != nil || len(rows) != 3 {
				t.Fatalf("ListSessions returned %d rows, %v", len(rows), err)
			}
			for i := range rows {
				row := &rows[i]
				if row.ID == "middle" {
					if row.ACPSessionID != nil || row.Failure != nil {
						t.Fatalf("unexpected values on middle row: %v, %+v", row.ACPSessionID, row.Failure)
					}
					continue
				}
				if row.ACPSessionID == nil || *row.ACPSessionID != "acp-"+row.ID ||
					row.Failure == nil || row.Failure.Summary != "failure-"+row.ID {
					t.Fatalf("wrong values on %s: %v, %+v", row.ID, row.ACPSessionID, row.Failure)
				}
				*row.ACPSessionID = "changed"
				row.Failure.Summary = "changed"
			}
		}
	})

	t.Run("Should use the covering recent catalog index for workspace and state filters", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		alphaWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-alpha",
			filepath.Join(t.TempDir(), "workspace-alpha"),
		)
		betaWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-beta",
			filepath.Join(t.TempDir(), "workspace-beta"),
		)
		baseAt := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
		for _, sessionInfo := range []store.SessionInfo{
			sessionInfoForWorkspaceStateIndexTest("sess-alpha-active", alphaWorkspaceID, globalDBSessionStateActive, baseAt),
			sessionInfoForWorkspaceStateIndexTest("sess-alpha-stopped", alphaWorkspaceID, globalDBSessionStateStopped, baseAt),
			sessionInfoForWorkspaceStateIndexTest("sess-beta-active", betaWorkspaceID, globalDBSessionStateActive, baseAt),
		} {
			if err := globalDB.RegisterSession(ctx, &(sessionInfo)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", sessionInfo.ID, err)
			}
		}

		plan := explainQueryPlan(
			t,
			globalDB.db,
			`SELECT id FROM sessions WHERE state = ? AND workspace_id = ? ORDER BY updated_at DESC, created_at DESC, id DESC`,
			globalDBSessionStateActive,
			alphaWorkspaceID,
		)
		if !strings.Contains(plan, sessionCatalogRecentIndex) {
			t.Fatalf("EXPLAIN QUERY PLAN detail = %q, want %s", plan, sessionCatalogRecentIndex)
		}
		assertIndexAbsent(t, globalDB.db, "idx_sessions_workspace_state")

		sessions, err := globalDB.ListSessions(ctx, store.SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			State:       globalDBSessionStateActive,
			WorkspaceID: alphaWorkspaceID,
		})
		if err != nil {
			t.Fatalf("ListSessions(workspace/state) error = %v", err)
		}
		got := sessionIDsForWorkspaceStateIndexTest(sessions)
		want := []string{"sess-alpha-active"}
		if !slices.Equal(got, want) {
			t.Fatalf("ListSessions(workspace/state) ids = %#v, want %#v", got, want)
		}
	})
}

func TestPageSessionsVisibilityExclusion(t *testing.T) {
	t.Run("Should filter the full search population by badge before the result limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "search", filepath.Join(t.TempDir(), "workspace"))
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for index := range 52 {
			info := sessionInfoForWorkspaceStateIndexTest(
				fmt.Sprintf("needle-%02d", index), workspace, "active", now.Add(time.Duration(index)*time.Hour),
			)
			if index == 0 {
				info.State = "starting"
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		population, err := db.SearchableSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspace,
			Sort: "attention", Limit: 50, Badges: []string{"running"}, Search: "needle",
			InstanceSignals: store.SessionInstanceSignals{"other": {
				InstanceID: "other", ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
				AgentName: "coder", Column: "working",
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		var matches []string
		for _, row := range population.Sessions {
			if row.Permitted {
				matches = append(matches, row.ID)
				if !row.TitleMatch {
					t.Fatalf("missing title match for %q", row.ID)
				}
			}
		}
		if len(population.Sessions) != 52 || !slices.Equal(matches, []string{"needle-00"}) {
			t.Fatalf(
				"population = %d, permitted = %v, want the oldest of 52 sessions",
				len(population.Sessions),
				matches,
			)
		}
	})

	// Invariant: replacements are the only rows counted and paged for a switched conversation.
	// Owner: store catalog population. Suite: TestPageSessionsVisibilityExclusion.
	t.Run("Should exclude replaced sources from pages and facets", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "replace-board", filepath.Join(t.TempDir(), "workspace"))
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for index, id := range []string{"child", "source"} {
			info := sessionInfoForWorkspaceStateIndexTest(
				id,
				workspace,
				globalDBSessionStateStopped,
				now.Add(time.Duration(index)*time.Hour),
			)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `INSERT INTO session_replacements VALUES ('source', 'child')`); err != nil {
			t.Fatal(err)
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace, Limit: 1, Sort: "recent", Columns: []string{"done"},
		}
		page, err := db.PageSessions(ctx, query)
		if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != "child" {
			t.Fatalf("PageSessions() = %+v, %v, want one child", page, err)
		}
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 1 || facets.Facets.Board.Done != 1 {
			t.Fatalf("SessionCatalogFacets() = %+v, %v, want one done child", facets, err)
		}
	})

	t.Run("Should exclude durable instance mains from all session facets", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, db, "instance-board", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"instance-main", "instance-child"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, globalDBSessionStateStopped, at)
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Limit:       10,
			Sort:        "recent",
		}
		before, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		query.ExcludeIDs = []string{"instance-main"}
		after, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if before.Facets.All != 2 || before.Facets.Board.Done != 2 || after.Facets.All != 1 ||
			after.Facets.Board.Done != 1 || len(after.ByWorkspace) != 1 || len(after.ByProfile) != 1 ||
			after.ByWorkspace[0].Facets != after.Facets || after.ByProfile[0].Facets != after.Facets {
			t.Fatalf("before=%+v after=%+v", before, after)
		}
		query.ExcludeIDs = append(query.ExcludeIDs, "instance-child")
		empty, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || empty.Facets != (store.SessionCatalogFacets{}) ||
			len(empty.ByWorkspace) != 0 || len(empty.ByProfile) != 0 {
			t.Fatalf("empty facets = %+v, %v", empty, err)
		}
		if _, err := db.ParkSession(
			ctx,
			store.SessionLaterPark{WorkspaceID: workspaceID, SessionID: "instance-main"},
		); err != nil {
			t.Fatal(err)
		}
		parked, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || parked.Later != 0 {
			t.Fatalf("excluded Later count = %d, %v", parked.Later, err)
		}
		query.ExcludeIDs = nil
		parked, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || parked.Later != 1 {
			t.Fatalf("unfiltered Later count = %d, %v", parked.Later, err)
		}

		// A non-main root session of the same always-on agent stays visible under HideChildren,
		// while depth-1 spawned children of the excluded instance main stay hidden.
		childOfMain := sessionInfoForWorkspaceStateIndexTest(
			"child-of-main", workspaceID, globalDBSessionStateStopped, at,
		)
		childOfMain.Lineage = &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			ParentSessionID: "instance-main",
			RootSessionID:   "instance-main",
			SpawnDepth:      1,
		}
		if err := db.RegisterSession(ctx, &childOfMain); err != nil {
			t.Fatal(err)
		}
		page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:    store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:  workspaceID,
			Limit:        10,
			Sort:         "recent",
			HideChildren: true,
			ExcludeIDs:   []string{"instance-main"},
		})
		if err != nil {
			t.Fatal(err)
		}
		var pageIDs []string
		for _, row := range page.Sessions {
			pageIDs = append(pageIDs, row.ID)
		}
		if !slices.Contains(pageIDs, "instance-child") ||
			slices.Contains(pageIDs, "child-of-main") ||
			slices.Contains(pageIDs, "instance-main") {
			t.Fatalf("PageSessions(HideChildren+ExcludeIDs) = %v", pageIDs)
		}
	})

	t.Run("Should resolve live main ownership and durable kind counts in one snapshot", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace, oldMain := registerHeartbeatWorkspaceAndSession(t, db, "rotation", "old-main")
		at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		replacement := sessionInfoForWorkspaceStateIndexTest("new-main", workspace, globalDBSessionStateStopped, at)
		if err := db.RegisterSession(ctx, &replacement); err != nil {
			t.Fatal(err)
		}
		instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, oldMain, 10)
		if err != nil {
			t.Fatal(err)
		}

		// The facet clock is read between the overlay ownership and durable count queries.
		// Rotate the committed main at that boundary without modifying the shared database clock.
		rotated := false
		repo := &SessionRepo{repoBase: newRepoBase(db.db, db.readDB, func() time.Time {
			if !rotated {
				rotated = true
				if _, err := db.db.ExecContext(
					ctx, "UPDATE agent_instances SET main_session_id=? WHERE id=?", replacement.ID, instance.ID,
				); err != nil {
					t.Fatal(err)
				}
			}
			return at
		}, &db.closed)}
		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace,
			Limit:       10,
			Overlay:     &store.SessionCatalogOverlay{FacetIDs: []string{oldMain}},
			Facets:      &store.SessionListFacets{Kinds: []string{store.SessionKindAlwaysOn}},
		}
		first, err := repo.SessionCatalogFacets(ctx, query)
		if err != nil || first.Facets.All != 0 || first.OverlayMains[oldMain].WorkspaceID != workspace {
			t.Fatalf("facets during rotation = %+v, %v, want only the previous live main", first, err)
		}
		next, err := repo.SessionCatalogFacets(ctx, query)
		if err != nil || next.Facets.All != 1 || len(next.OverlayMains) != 0 {
			t.Fatalf("facets after rotation = %+v, %v, want only the new durable main", next, err)
		}
	})

	t.Run("Should hide settled automation families from pages and every count", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			db,
			"automation-catalog",
			filepath.Join(t.TempDir(), "workspace"),
		)
		base := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
		seed := func(id, root, lineage, state, failure string) {
			t.Helper()
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, state, base)
			info.SessionType = "system"
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET initiator_kind = 'automation', initiator_id = 'job-1',
 root_session_id = NULLIF(?, ''), parent_session_id = NULLIF(?, ''), lineage_kind = ?,
 origin_agent_name = CASE WHEN ? = 'fork' THEN 'coder' ELSE '' END,
 spawn_depth = CASE WHEN ? = '' THEN 0 ELSE 1 END, failure_kind = NULLIF(?, '') WHERE id = ?`,
				root,
				root,
				lineage,
				lineage,
				root,
				failure,
				id,
			); err != nil {
				t.Fatal(err)
			}
		}
		run := func(sessionID, status, taskID string) {
			t.Helper()
			if _, err := db.db.ExecContext(ctx, `INSERT INTO automation_runs (id, job_id, session_id, task_id, status)
 VALUES (?, 'job-1', ?, NULLIF(?, ''), ?)`, "run-"+sessionID, sessionID, taskID, status); err != nil {
				t.Fatal(err)
			}
		}
		for _, hidden := range []struct{ id, status string }{
			{"hidden-completed", "completed"},
			{"hidden-canceled", "canceled"},
			{"hidden-finishing", "running"},
			{"hidden-parent", "completed"},
			{"fork-source", "completed"},
		} {
			seed(hidden.id, "", "", globalDBSessionStateStopped, "")
			run(hidden.id, hidden.status, "")
		}
		seed("hidden-child", "hidden-parent", "spawn", globalDBSessionStateStopped, "")
		seed("visible-fork", "fork-source", "fork", globalDBSessionStateStopped, "")
		seed("visible-failed", "", "", globalDBSessionStateStopped, "prompt_failure")
		run("visible-failed", "failed", "")
		seed("visible-failed-run", "", "", globalDBSessionStateStopped, "")
		run("visible-failed-run", "failed", "")
		seed("visible-running", "", "", globalDBSessionStateActive, "")
		run("visible-running", "running", "")
		seed("visible-waiting", "", "", globalDBSessionStateActive, "")
		run("visible-waiting", "completed", "")
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE sessions SET pending_clarify_count = 1 WHERE id = 'visible-waiting'`,
		); err != nil {
			t.Fatal(err)
		}
		seed("visible-prompted", "", "", globalDBSessionStateStopped, "")
		run("visible-prompted", "completed", "")
		if _, err := db.db.ExecContext(ctx, `INSERT INTO session_prompt_admissions (id, workspace_id, session_id,
 message_id, idempotency_key, operation, fingerprint_version, request_fingerprint, state, turn_id, event_id,
 created_at, updated_at, human_ingress)
 VALUES ('admission', ?, 'visible-prompted', 'message', 'key', 'prompt', 'v1', 'fingerprint', 'completed',
 'turn', 'event', '2026-11-02T12:00:00Z', '2026-11-02T12:00:00Z', 1)`, workspaceID); err != nil {
			t.Fatal(err)
		}
		seed("visible-parent", "", "", globalDBSessionStateActive, "")
		run("visible-parent", "running", "")
		seed("visible-child", "visible-parent", "spawn", globalDBSessionStateStopped, "")
		seed("visible-failed-parent", "", "", globalDBSessionStateStopped, "")
		run("visible-failed-parent", "completed", "")
		seed("visible-failed-child", "visible-failed-parent", "spawn", globalDBSessionStateStopped, "prompt_failure")
		seed("visible-task", "", "", globalDBSessionStateStopped, "")
		run("visible-task", "delegated", "task-1")
		seed("visible-loop", "", "", globalDBSessionStateStopped, "")
		user := sessionInfoForWorkspaceStateIndexTest("visible-user", workspaceID, globalDBSessionStateStopped, base)
		if err := db.RegisterSession(ctx, &(user)); err != nil {
			t.Fatal(err)
		}
		const visible = 13

		query := store.SessionCatalogPageQuery{
			ReadScope:                 store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:               workspaceID,
			Limit:                     5,
			Sort:                      "recent",
			ExcludeFinishedAutomation: true,
		}
		listed := make([]string, 0, visible)
		for {
			page, err := db.PageSessions(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != visible {
				t.Fatalf("total = %d, want %d", page.Total, visible)
			}
			listed = append(listed, sessionIDsFromInfos(page.Sessions)...)
			if len(page.Sessions) < query.Limit {
				break
			}
			last := page.Sessions[len(page.Sessions)-1]
			query.After = &store.SessionCatalogPosition{
				AttentionRank: store.SessionCatalogAttentionRankNone,
				PrimaryAt:     last.UpdatedAt,
				SecondaryAt:   last.CreatedAt,
				CreatedAt:     last.CreatedAt,
				ID:            last.ID,
			}
		}
		if len(listed) != visible {
			t.Fatalf("listed = %v", listed)
		}
		for _, id := range listed {
			if !strings.HasPrefix(id, "visible-") {
				t.Fatalf("%s leaked into the default page: %v", id, listed)
			}
		}
		query.After = nil

		board := query
		board.Columns = []string{store.SessionBoardDone}
		page, err := db.PageSessions(ctx, board)
		if err != nil {
			t.Fatal(err)
		}
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.All != visible || facets.ByWorkspace[0].Facets.All != visible ||
			facets.ByProfile[0].Facets.All != visible || facets.Facets.Board.Done != page.Total {
			t.Fatalf("facets = %+v, board total = %d", facets, page.Total)
		}

		aggregate := query
		aggregate.WorkspaceID = ""
		page, err = db.PageSessions(ctx, aggregate)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != visible {
			t.Fatalf("All projects total = %d, want %d", page.Total, visible)
		}

		complete := query
		complete.ExcludeFinishedAutomation = false
		page, err = db.PageSessions(ctx, complete)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != visible+6 {
			t.Fatalf("complete total = %d, want every session", page.Total)
		}

		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE sessions SET parked_at = '2026-11-02T12:00:00Z' WHERE id = 'hidden-completed'`,
		); err != nil {
			t.Fatal(err)
		}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Later != 1 {
			t.Fatalf("later = %d, want the shelf's parked run", facets.Later)
		}
	})

	t.Run("Should hide every unprompted automation run family from pages, counts and live rows", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			db,
			"automation-hidden",
			filepath.Join(t.TempDir(), "workspace"),
		)
		for _, statement := range []string{
			`INSERT INTO automation_jobs (id, profile_id, scope, name, agent_name, prompt, retry, fire_limit,
 created_at, updated_at) VALUES ('job-1', ?, 'global', 'triage', 'coder', 'run', '{}', '{}',
 '2026-11-07T00:00:00Z', '2026-11-07T00:00:00Z')`,
			`INSERT INTO automation_triggers (id, profile_id, scope, name, agent_name, prompt, event, retry,
 fire_limit, created_at, updated_at) VALUES ('trg-1', ?, 'global', 'review', 'coder', 'run', 'session.stopped',
 '{}', '{}', '2026-11-07T00:00:00Z', '2026-11-07T00:00:00Z')`,
		} {
			if _, err := db.db.ExecContext(ctx, statement, store.DefaultProfileID); err != nil {
				t.Fatal(err)
			}
		}
		base := time.Date(2026, 11, 7, 16, 0, 0, 0, time.UTC)
		seed := func(id, initiator, root, lineage, state, failure string) {
			t.Helper()
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, state, base)
			info.SessionType = "system"
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET initiator_kind = 'automation', initiator_id = ?,
 root_session_id = NULLIF(?, ''), parent_session_id = NULLIF(?, ''), lineage_kind = ?,
 origin_agent_name = CASE WHEN ? = 'fork' THEN 'coder' ELSE '' END,
 spawn_depth = CASE WHEN ? = '' THEN 0 ELSE 1 END, failure_kind = NULLIF(?, '') WHERE id = ?`,
				initiator,
				root,
				root,
				lineage,
				lineage,
				root,
				failure,
				id,
			); err != nil {
				t.Fatal(err)
			}
		}
		run := func(sessionID, status string) {
			t.Helper()
			if _, err := db.db.ExecContext(ctx, `INSERT INTO automation_runs (id, job_id, session_id, status)
 VALUES (?, 'job-gone', ?, ?)`, "run-"+sessionID, sessionID, status); err != nil {
				t.Fatal(err)
			}
		}
		// The dispatcher records the run's session link only after the session row exists.
		seed("hidden-starting", "job-1", "", "", globalDBSessionStateActive, "")
		seed("hidden-child", "job-1", "hidden-starting", "spawn", globalDBSessionStateActive, "")
		seed("hidden-trigger", "trg-1", "", "", globalDBSessionStateActive, "")
		seed("hidden-failed", "job-1", "", "", globalDBSessionStateStopped, "prompt_failure")
		seed("hidden-waiting", "job-1", "", "", globalDBSessionStateActive, "")
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE sessions SET pending_clarify_count = 1 WHERE id = 'hidden-waiting'`,
		); err != nil {
			t.Fatal(err)
		}
		seed("hidden-deleted-job", "job-gone", "", "", globalDBSessionStateStopped, "")
		run("hidden-deleted-job", "completed")
		prompt := func(sessionID string) {
			t.Helper()
			if _, err := db.db.ExecContext(ctx, `INSERT INTO session_prompt_admissions (id, workspace_id, session_id,
 message_id, idempotency_key, operation, fingerprint_version, request_fingerprint, state, turn_id, event_id,
 created_at, updated_at, human_ingress)
 VALUES (?, ?, ?, 'message', ?, 'prompt', 'v1', 'fingerprint', 'completed',
 'turn', 'event', '2026-11-07T16:00:00Z', '2026-11-07T16:00:00Z', 1)`,
				"admission-"+sessionID, workspaceID, sessionID, "key-"+sessionID); err != nil {
				t.Fatal(err)
			}
		}
		seed("visible-prompted", "job-1", "", "", globalDBSessionStateStopped, "")
		prompt("visible-prompted")
		// A prompt on a child makes the whole family the operator's work.
		seed("visible-prompted-family", "job-1", "", "", globalDBSessionStateActive, "")
		seed("visible-prompted-child", "job-1", "visible-prompted-family", "spawn", globalDBSessionStateStopped, "")
		prompt("visible-prompted-child")
		// A prompt on a fork keeps the fork's source family hidden.
		seed("hidden-fork-source", "job-1", "", "", globalDBSessionStateStopped, "")
		seed("visible-prompted-fork", "job-1", "hidden-fork-source", "fork", globalDBSessionStateStopped, "")
		prompt("visible-prompted-fork")
		seed("visible-fork", "job-1", "hidden-starting", "fork", globalDBSessionStateStopped, "")
		seed("visible-task", "task-1", "", "", globalDBSessionStateActive, "")
		seed("visible-loop", "looprun-1", "", "", globalDBSessionStateActive, "")
		user := sessionInfoForWorkspaceStateIndexTest("visible-user", workspaceID, globalDBSessionStateActive, base)
		if err := db.RegisterSession(ctx, &(user)); err != nil {
			t.Fatal(err)
		}
		const visible, hidden = 8, 7

		query := store.SessionCatalogPageQuery{
			ReadScope:         store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:       workspaceID,
			Limit:             20,
			Sort:              "recent",
			ExcludeAutomation: true,
		}
		page, err := db.PageSessions(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		listed := sessionIDsFromInfos(page.Sessions)
		if page.Total != visible || len(listed) != visible {
			t.Fatalf("total = %d listed = %v, want %d visible sessions", page.Total, listed, visible)
		}
		for _, id := range listed {
			if !strings.HasPrefix(id, "visible-") {
				t.Fatalf("%s leaked into the default page: %v", id, listed)
			}
		}
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.All != visible || facets.Facets.Idle != 4 || facets.Facets.NeedsYou != 0 ||
			facets.ByWorkspace[0].Facets.All != visible || facets.ByProfile[0].Facets.All != visible {
			t.Fatalf("facets = %+v", facets.Facets)
		}
		aggregate := query
		aggregate.WorkspaceID = ""
		if page, err = db.PageSessions(ctx, aggregate); err != nil {
			t.Fatal(err)
		}
		if page.Total != visible {
			t.Fatalf("All projects total = %d, want %d", page.Total, visible)
		}
		complete := query
		complete.ExcludeAutomation = false
		if page, err = db.PageSessions(ctx, complete); err != nil {
			t.Fatal(err)
		}
		if page.Total != visible+hidden {
			t.Fatalf("complete total = %d, want every session", page.Total)
		}

		// A start registers its live session before the catalog saves the row.
		candidates := []store.SessionAutomationRunCandidate{
			{ID: "hidden-starting", InitiatorID: "job-1"},
			{ID: "hidden-child", InitiatorID: "job-1"},
			{ID: "visible-prompted", InitiatorID: "job-1"},
			{ID: "visible-prompted-child", InitiatorID: "job-1", FamilyRootID: "visible-prompted-family"},
			{ID: "visible-prompted-family", InitiatorID: "job-1"},
			{ID: "visible-prompted-fork", InitiatorID: "job-1"},
			{ID: "hidden-fork-source", InitiatorID: "job-1"},
			{ID: "visible-task", InitiatorID: "task-1"},
			{ID: "unsaved-job-run", InitiatorID: "job-1"},
			{ID: "unsaved-trigger-run", InitiatorID: "trg-1"},
			{ID: "unsaved-task-session", InitiatorID: "task-1"},
			{ID: "unsaved-unknown"},
			{ID: "unsaved-hidden-child", InitiatorID: "job-1", FamilyRootID: "hidden-starting"},
			{ID: "unsaved-prompted-child", InitiatorID: "job-1", FamilyRootID: "visible-prompted-family"},
		}
		live, err := db.AutomationRunSessionIDs(ctx, candidates)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(live)
		want := []string{
			"hidden-child", "hidden-fork-source", "hidden-starting",
			"unsaved-hidden-child", "unsaved-job-run", "unsaved-trigger-run",
		}
		if !slices.Equal(live, want) {
			t.Fatalf("live automation rows = %v, want %v", live, want)
		}
	})

	t.Parallel()

	t.Run("Should hide persisted verdict-only judges while preserving actionable system sessions", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "system-audit", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"user", "automation", "judge"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, base)
			info.SessionType = "system"
			if id == "user" {
				info.SessionType = "user"
			}
			if id != "judge" {
				if err := db.RegisterSession(ctx, &(info)); err != nil {
					t.Fatal(err)
				}
				continue
			}
			profile := store.SessionCreationProfile{
				Version:     store.SessionCreationProfileVersion,
				AgentName:   "judge",
				Provider:    "mock",
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspace,
				CWD:         t.TempDir(),
				RuntimeMode: "verdict-only",
			}
			ref, err := db.PutSessionCreationProfile(ctx, profile)
			if err != nil {
				t.Fatal(err)
			}
			policy, err := profile.PolicySpecDigest()
			if err != nil {
				t.Fatal(err)
			}
			digest, err := profile.CreationDigest(
				store.SessionCreationOptions{SessionID: id, SessionType: info.SessionType},
			)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.RegisterSessionWithCreationIdentity(ctx, &(info), store.SessionCreationIdentity{
				CreationProfileRef: ref, PolicySpecDigest: policy, CreationDigest: digest,
			}); err != nil {
				t.Fatal(err)
			}
		}
		query := store.SessionCatalogPageQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace, Sort: sessionCatalogSortRecent, Limit: 1, ExcludeVerdictOnly: true}
		page, err := db.PageSessions(ctx, query)
		if err != nil || page.Total != 2 || len(page.Sessions) != 1 || page.Sessions[0].ID == "judge" {
			t.Fatalf("page = %#v, %v", page, err)
		}
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 2 {
			t.Fatalf("facets = %#v, %v", facets, err)
		}
		query.ExcludeVerdictOnly = false
		query.SessionType = "system"
		query.Limit = 10
		page, err = db.PageSessions(ctx, query)
		if err != nil || page.Total != 2 || len(page.Sessions) != 2 {
			t.Fatalf("audit = %#v, %v", page, err)
		}
		if !slices.ContainsFunc(
			page.Sessions,
			func(info store.SessionInfo) bool {
				return info.ID == "judge" && info.VerdictOnly
			},
		) {
			t.Fatalf("missing typed judge = %#v", page)
		}
	})

	t.Run("Should keep actionable stopped sessions without board joins in attention summaries", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "attention", t.TempDir())
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"permission", "credential", "clarify", "returned", "failed", "main", "quiet", "parked"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, ws, globalDBSessionStateStopped, at)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET
 pending_permission_count = (id = 'permission'), pending_credential_count = (id = 'credential'),
 pending_clarify_count = (id IN ('clarify', 'parked')), parked_at = CASE WHEN id = 'parked' THEN updated_at END,
 later_returned_at = CASE WHEN id = 'returned' THEN updated_at END,
 failure_kind = CASE WHEN id = 'failed' THEN ? END, instance_id = CASE WHEN id = 'main' THEN 'inst' END`,
			string(store.FailureProcess)); err != nil {
			t.Fatal(err)
		}
		query := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: ws,
			Archive: store.SessionArchiveExclude, Later: store.SessionLaterExclude, Sort: sessionCatalogSortRecent,
			RepositoryKeys: map[string]string{ws: "example.com/a/b"}, Limit: 1,
		}
		full, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || full.Facets.NeedsYou != 5 || full.Facets.Board.Total() != 7 || full.Later != 1 {
			t.Fatalf("catalog facets = %+v, %v", full, err)
		}
		query.Overlay = &store.SessionCatalogOverlay{WorkingSignals: store.SessionInstanceSignals{"main": {
			InstanceID: "inst", ProfileID: store.DefaultProfileID, WorkspaceID: ws,
			AgentName: "coder", Column: store.SessionBoardWorking,
		}}}
		summary, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || summary.Facets.NeedsYou != full.Facets.NeedsYou ||
			summary.Facets.Finished != full.Facets.Finished || !summary.WorkingProfiles[store.DefaultProfileID] {
			t.Fatalf("attention facets = %+v, %v", summary, err)
		}
		selection, args, err := sessionBadgeFacetSelection(query, nil)
		if err != nil {
			t.Fatal(err)
		}
		plan := explainQueryPlan(t, db.db, selection+" GROUP BY workspace_id,profile_id,4,5", args...)
		for _, table := range []string{"board_worktree", "board_status", "board_pr", "session_input_queue", "session_work_links"} {
			if strings.Contains(plan, table) {
				t.Fatalf("attention plan reads %s: %s", table, plan)
			}
		}
	})

	t.Run("Should count all scoped terminal approvals without excluding live durable records", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "terminal-count", filepath.Join(t.TempDir(), "workspace"))
		foreignWorkspace := registerWorkspaceForGlobalTests(
			t,
			db,
			"terminal-foreign",
			filepath.Join(t.TempDir(), "foreign"),
		)
		base := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
		const foreignProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO profiles (id,name,color,icon,state,created_at) VALUES (?, 'foreign','#8E8EB5','circle','active',?)`,
			foreignProfile,
			store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		for index := range 115 {
			id := fmt.Sprintf("terminal-count-%03d", index)
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateActive, base)
			if index == 111 {
				info.State = globalDBSessionStateStopped
			}
			if index == 110 {
				info.WorkspaceID = foreignWorkspace
			}
			if index == 112 {
				info.SessionType = "dream"
			}
			if index == 113 {
				info.ProfileID = foreignProfile
			}
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			tool := "compozy__terminal_write"
			if index == 114 {
				tool = "compozyXterminal_write"
			}
			if _, err := db.CreatePendingInteraction(
				ctx,
				store.PendingInteractionCreate{
					InteractionID:     id + "-approval",
					SessionID:         id,
					Kind:              "permission",
					ProviderRequestID: id,
					Payload:           store.PendingInteractionPayload{ToolID: tool},
					CreatedAt:         base,
				},
			); err != nil {
				t.Fatal(err)
			}
			if index == 111 {
				if _, err := db.SetSessionArchived(ctx, workspace, id, true); err != nil {
					t.Fatal(err)
				}
			}
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:           store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:         workspace,
			Archive:             store.SessionArchiveExclude,
			Limit:               1,
			Sort:                sessionCatalogSortRecent,
			ExcludeSessionTypes: []string{"dream"},
			Overlay:             &store.SessionCatalogOverlay{FacetIDs: []string{"terminal-count-000"}},
		}
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 110 || len(facets.ByWorkspace) != 1 ||
			facets.ByWorkspace[0].Facets.TerminalApprovals != 110 {
			t.Fatalf("scoped approval facets=%#v error=%v", facets, err)
		}
		// The shared summary must retain the same exact workspace/profile population.
		if len(facets.TerminalApprovals) != 1 || facets.TerminalApprovals[0] != (store.TerminalApprovalCount{
			WorkspaceID: workspace, ProfileID: store.DefaultProfileID, Count: 110,
		}) {
			t.Fatalf("scoped terminal approval groups = %#v", facets.TerminalApprovals)
		}
		summaryQuery := query
		summaryQuery.Overlay = &store.SessionCatalogOverlay{
			FacetIDs: query.Overlay.FacetIDs, WorkingSignals: store.SessionInstanceSignals{},
		}
		summary, err := db.SessionCatalogFacets(ctx, summaryQuery)
		if err != nil || !slices.Equal(summary.TerminalApprovals, facets.TerminalApprovals) ||
			summary.Facets.NeedsYou != facets.Facets.NeedsYou || summary.Facets.Finished != facets.Facets.Finished {
			t.Fatalf("attention counts = %+v, %v, want full catalog counts %+v", summary, err, facets)
		}
		query.ExcludeIDs = []string{"terminal-count-000"}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 109 ||
			len(facets.ByWorkspace) != 1 || facets.ByWorkspace[0].Facets.TerminalApprovals != 109 ||
			len(facets.ByProfile) != 1 || facets.ByProfile[0].Facets.TerminalApprovals != 109 {
			t.Fatalf("facets with a population exclusion = %+v, %v", facets, err)
		}
		query.ExcludeIDs = nil
		if _, err := db.TransitionPendingInteraction(
			ctx,
			store.PendingInteractionTransition{
				InteractionID: "terminal-count-001-approval",
				Status:        store.PendingInteractionStatusResolved,
				Resolution:    "allow",
				ResolvedBy:    "operator",
				At:            base.Add(time.Minute),
			},
		); err != nil {
			t.Fatal(err)
		}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 109 {
			t.Fatalf("resolved approval facets=%#v error=%v", facets, err)
		}
		if _, err := db.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: "terminal-count-002-approval",
			Status:        store.PendingInteractionStatusOrphaned,
			At:            base.Add(2 * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 108 {
			t.Fatalf("orphaned approval facets=%#v error=%v", facets, err)
		}
		query.Overlay = nil
		where, args, err := sessionCatalogPageFilters(query, store.FormatTimestamp(base))
		if err != nil {
			t.Fatal(err)
		}
		plan := explainQueryPlan(t, db.db, sessionTerminalApprovalFacetStatement(where), args...)
		if !strings.Contains(plan, "uq_session_pending_interactions_active_provider_request") {
			t.Fatalf("terminal approval query plan = %s, want the active interaction index", plan)
		}
		query.ReadScope = store.ReadScope{ProfileID: foreignProfile}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 1 {
			t.Fatalf("foreign profile facets=%#v error=%v", facets, err)
		}
		query.ReadScope = store.ReadScope{AllProfiles: true}
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 109 {
			t.Fatalf("all profile facets=%#v error=%v", facets, err)
		}
		query.WorkspaceID = ""
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 110 || len(facets.ByWorkspace) != 2 {
			t.Fatalf("all workspace facets=%#v error=%v", facets, err)
		}
		if len(facets.TerminalApprovals) != 3 {
			t.Fatalf(
				"terminal approval intersections = %#v, want three workspace/profile groups",
				facets.TerminalApprovals,
			)
		}
		query.WorkspaceID = registerWorkspaceForGlobalTests(t, db, "terminal-empty", t.TempDir())
		facets, err = db.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.TerminalApprovals != 0 || len(facets.ByWorkspace) != 0 {
			t.Fatalf("empty workspace facets=%#v error=%v", facets, err)
		}
	})

	t.Run("Should search visible titles and preserve scoped metadata facets", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"facet-search",
			filepath.Join(t.TempDir(), "facet-search"),
		)
		base := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
		for _, tc := range []struct{ id, name, agent, state string }{
			{"session-identity", "session-identity", "coder", globalDBSessionStateStopped},
			{"session-title", "Árvore ΟΣ", "coder", globalDBSessionStateActive},
			{"session-agent", "Équipe İ", "Équipe İ", globalDBSessionStateStopped},
		} {
			info := sessionInfoForWorkspaceStateIndexTest(tc.id, workspaceID, tc.state, base)
			info.Name = tc.name
			info.AgentName = tc.agent
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:        store.ReadScope{AllProfiles: true},
			WorkspaceID:      workspaceID,
			Archive:          store.SessionArchiveExclude,
			Sort:             sessionCatalogSortRecent,
			Limit:            1,
			SkipTotal:        true,
			SearchTitleAgent: true,
			Search:           "New session",
		}
		page, err := globalDB.PageSessions(ctx, query)
		if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID == "session-title" {
			t.Fatalf("visible fallback page=%#v error=%v", page, err)
		}
		query.Limit = 10
		for _, match := range []struct {
			query string
			ids   []string
		}{
			{"árvore", []string{"session-title"}},
			{"équipe", []string{"session-agent"}},
			{"ος", []string{"session-title"}},
			{"ΟΣ", []string{"session-title"}},
			// A dotted i folds to i, which is also in the fallback title.
			{"i̇", []string{"session-identity", "session-agent"}},
			{"İ", []string{"session-identity", "session-agent"}},
		} {
			query.Search = match.query
			page, err = globalDB.PageSessions(ctx, query)
			if err != nil || !slices.Equal(sessionIDsForWorkspaceStateIndexTest(page.Sessions), match.ids) {
				t.Fatalf("Unicode visible search %q page=%#v error=%v", match.query, page, err)
			}
		}
		query.Search = "session-identity"
		page, err = globalDB.PageSessions(ctx, query)
		if err != nil || len(page.Sessions) != 0 {
			t.Fatalf("hidden identity search=%#v error=%v", page, err)
		}
		query.SearchTitleAgent = false
		page, err = globalDB.PageSessions(ctx, query)
		if err != nil || len(page.Sessions) != 1 {
			t.Fatalf("legacy identity search=%#v error=%v", page, err)
		}
		if _, err := globalDB.SetSessionArchived(ctx, workspaceID, "session-agent", true); err != nil {
			t.Fatal(err)
		}
		query.Archive = store.SessionArchiveExclude
		facets, err := globalDB.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 2 || facets.Facets.Idle != 1 {
			t.Fatalf("scoped facets=%#v error=%v", facets, err)
		}
		query.Archive = store.SessionArchiveOnly
		facets, err = globalDB.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 1 {
			t.Fatalf("archive facets=%#v error=%v", facets, err)
		}
		query.ReadScope = store.ReadScope{ProfileID: "other-profile"}
		facets, err = globalDB.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 0 {
			t.Fatalf("foreign profile facets=%#v error=%v", facets, err)
		}
	})

	// Invariant: each search word matches in any field, and no query loses a session that it matched as one string.
	t.Run("Should match search words across fields and keep every earlier match", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "word-search", t.TempDir())
		const repo = "example.com/owner/repo"
		const agentName = "Opus"
		titles := map[string]string{
			"word-flaky":   "Playwright flaky no CI",
			"word-accent":  "Migração do banco ΟΣ",
			"word-marks":   `Deploy 100% of a_b *.go "merge queue" (fix: agent:maestro) C:\tmp\x`,
			"word-similar": "Deploy 100 of aXb main.go merge a queue",
		}
		for id, title := range titles {
			info := sessionInfoForWorkspaceStateIndexTest(
				id, workspaceID, globalDBSessionStateStopped, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
			)
			info.Name, info.AgentName = title, agentName
			if err := globalDB.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		if err := globalDB.SaveSessionWorkLink(ctx, store.SessionWorkLink{
			SessionID: "word-accent", WorkspaceID: workspaceID, Repository: repo,
			Branch: "feat/Índice", PRNumber: 731, Provenance: "user",
		}, false); err != nil {
			t.Fatal(err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx, "UPDATE sessions SET branch='fix/own-branch' WHERE id='word-flaky'",
		); err != nil {
			t.Fatal(err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state,pr_number) VALUES (?,?,'fix/own-branch','open',902)",
			workspaceID,
			repo,
		); err != nil {
			t.Fatal(err)
		}
		search := func(text string) []string {
			t.Helper()
			page, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
				ReadScope:        store.ReadScope{AllProfiles: true},
				WorkspaceID:      workspaceID,
				Sort:             sessionCatalogSortRecent,
				Limit:            10,
				SearchTitleAgent: true,
				Search:           text,
				RepositoryKeys:   map[string]string{workspaceID: repo},
			})
			if err != nil {
				t.Fatalf("PageSessions(%q) error = %v", text, err)
			}
			ids := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
			if page.Total != len(ids) {
				t.Fatalf("PageSessions(%q) total = %d, want %d", text, page.Total, len(ids))
			}
			slices.Sort(ids)
			return ids
		}
		for _, tc := range []struct {
			search string
			want   []string
		}{
			{"flaky playwright", []string{"word-flaky"}},
			{"migracao", []string{"word-accent"}},
			{"opus banco indice 731", []string{"word-accent"}},
			{"#731 ος", []string{"word-accent"}},
			{"own-branch #902 opus", []string{"word-flaky"}},
			{"731 flaky", nil},
			{"#", nil},
			{`"flaky no ci"`, []string{"word-flaky"}},
			{`"ci flaky"`, nil},
			{`"merge queue"`, []string{"word-marks"}},
			{"merge queue", []string{"word-marks", "word-similar"}},
			{"100%", []string{"word-marks"}},
			{"a_b", []string{"word-marks"}},
			{"*.go", []string{"word-marks"}},
			{"agent:opus", nil},
			{strings.Repeat("deploy ", 2000) + "aXb", []string{"word-similar"}},
		} {
			if got := search(tc.search); !slices.Equal(got, tc.want) {
				t.Errorf("search %q = %v, want %v", tc.search, got, tc.want)
			}
		}
		for _, text := range []string{
			"flaky no", "MIGRAÇÃO DO", "ς", "οσ", "100% of", "a_b *.go", `"merge queue"`, `go "merge`, `queue" (fix:`,
			`"`, "fix: agent:maestro", "agent:maestro", `c:\TMP`, `\`, "%", "_", "*", "(", ")", "merge a queue", "op",
		} {
			var earlier []string
			for id, title := range titles {
				lowered := store.LowerSessionCatalogSearchText(text)
				if slices.ContainsFunc([]string{title, agentName}, func(field string) bool {
					return strings.Contains(store.LowerSessionCatalogSearchText(field), lowered)
				}) {
					earlier = append(earlier, id)
				}
			}
			got := search(text)
			for _, id := range earlier {
				if !slices.Contains(got, id) {
					t.Errorf("search %q = %v, lost earlier match %s", text, got, id)
				}
			}
		}
	})

	t.Run("Should keep archive state workspace scoped and outside lifecycle state", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-archive",
			filepath.Join(t.TempDir(), "workspace-session-archive"),
		)
		foreignWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-archive-foreign",
			filepath.Join(t.TempDir(), "workspace-session-archive-foreign"),
		)
		baseAt := time.Date(2026, 8, 4, 20, 0, 0, 0, time.UTC)
		globalDB.now = func() time.Time { return baseAt.Add(time.Minute) }
		stopped := sessionInfoForWorkspaceStateIndexTest(
			"sess-archive",
			workspaceID,
			globalDBSessionStateStopped,
			baseAt,
		)
		active := sessionInfoForWorkspaceStateIndexTest(
			"sess-live",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		for _, info := range []store.SessionInfo{stopped, active} {
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", info.ID, err)
			}
		}

		archived, err := globalDB.SetSessionArchived(ctx, workspaceID, stopped.ID, true)
		if err != nil {
			t.Fatalf("SetSessionArchived() error = %v", err)
		}
		if archived.ArchivedAt == nil || archived.State != globalDBSessionStateStopped {
			t.Fatalf("SetSessionArchived() = %#v, want archived stopped session", archived)
		}
		idempotent, err := globalDB.SetSessionArchived(ctx, workspaceID, stopped.ID, true)
		if err != nil || idempotent.ArchivedAt == nil || !idempotent.ArchivedAt.Equal(*archived.ArchivedAt) {
			t.Fatalf("SetSessionArchived(idempotent) = %#v, %v, want stable timestamp", idempotent, err)
		}
		if _, err := globalDB.SetSessionArchived(ctx, foreignWorkspaceID, stopped.ID, false); !errors.Is(
			err,
			store.ErrSessionNotFound,
		) {
			t.Fatalf("SetSessionArchived(foreign workspace) error = %v, want ErrSessionNotFound", err)
		}
		if _, err := globalDB.SetSessionArchived(ctx, workspaceID, active.ID, true); !errors.Is(
			err,
			store.ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("SetSessionArchived(active) error = %v, want ErrSessionArchiveRequiresStopped", err)
		}
		if err := globalDB.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID: stopped.ID, State: globalDBSessionStateActive, UpdatedAt: baseAt.Add(2 * time.Minute),
		}); !errors.Is(err, store.ErrSessionArchived) {
			t.Fatalf("UpdateSessionState(archived) error = %v, want ErrSessionArchived", err)
		}

		for _, testCase := range []struct {
			name    string
			archive store.SessionArchiveFilter
			want    []string
		}{
			{name: "exclude", archive: store.SessionArchiveExclude, want: []string{active.ID}},
			{name: "only", archive: store.SessionArchiveOnly, want: []string{stopped.ID}},
			{name: "include", archive: store.SessionArchiveInclude, want: []string{stopped.ID, active.ID}},
		} {
			page, pageErr := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceID,
				Archive:     testCase.archive,
				Sort:        sessionCatalogSortRecent,
				Limit:       10,
			})
			if pageErr != nil {
				t.Fatalf("PageSessions(%s) error = %v", testCase.name, pageErr)
			}
			got := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
			if !slices.Equal(got, testCase.want) || page.Total != len(testCase.want) {
				t.Fatalf("PageSessions(%s) = %#v total=%d, want %#v", testCase.name, got, page.Total, testCase.want)
			}
		}

		restored, err := globalDB.SetSessionArchived(ctx, workspaceID, stopped.ID, false)
		if err != nil || restored.ArchivedAt != nil {
			t.Fatalf("SetSessionArchived(false) = %#v, %v, want restored session", restored, err)
		}
	})

	t.Run("Should park stopped sessions in Later, hide them by default, and return due ones once", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-later",
			filepath.Join(t.TempDir(), "workspace-session-later"),
		)
		baseAt := time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)
		globalDB.now = func() time.Time { return baseAt.Add(time.Minute) }
		parked := sessionInfoForWorkspaceStateIndexTest("sess-later", workspaceID, globalDBSessionStateStopped, baseAt)
		active := sessionInfoForWorkspaceStateIndexTest("sess-live", workspaceID, globalDBSessionStateActive, baseAt)
		for _, info := range []store.SessionInfo{parked, active} {
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", info.ID, err)
			}
		}
		returnAt := baseAt.Add(time.Hour)
		info, err := globalDB.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: parked.ID, Reason: "revisit after billing", ReturnAt: &returnAt,
		})
		if err != nil {
			t.Fatalf("ParkSession() error = %v", err)
		}
		parkedLater := info.LaterState()
		if parkedLater == nil || parkedLater.Reason != "revisit after billing" || parkedLater.ReturnAt == nil ||
			!parkedLater.ReturnAt.Equal(returnAt) || parkedLater.PendingMessages != 0 {
			t.Fatalf("ParkSession() later = %#v, want reason and return time", parkedLater)
		}
		if _, err := globalDB.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: active.ID,
		}); !errors.Is(err, store.ErrSessionLaterRequiresStopped) {
			t.Fatalf("ParkSession(active) error = %v, want ErrSessionLaterRequiresStopped", err)
		}
		if err := globalDB.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID: parked.ID, State: globalDBSessionStateActive, UpdatedAt: baseAt.Add(2 * time.Minute),
		}); !errors.Is(err, store.ErrSessionInLater) {
			t.Fatalf("UpdateSessionState(parked) error = %v, want ErrSessionInLater", err)
		}
		if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO session_input_queue
			(id, session_id, status, mode, text, origin_class, enqueued_at, updated_at)
			VALUES ('inq-later', ?, 'queued', 'queue', 'ping', 'agent', ?, ?)`,
			parked.ID, formatTimestamp(baseAt), formatTimestamp(baseAt)); err != nil {
			t.Fatalf("insert queued agent message error = %v", err)
		}

		for _, testCase := range []struct {
			name  string
			later store.SessionLaterFilter
			want  []string
		}{
			{name: "exclude", later: store.SessionLaterExclude, want: []string{active.ID}},
			{name: "only", later: store.SessionLaterOnly, want: []string{parked.ID}},
			{name: "include", later: store.SessionLaterInclude, want: []string{parked.ID, active.ID}},
		} {
			page, pageErr := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceID,
				Later:       testCase.later,
				Sort:        sessionCatalogSortRecent,
				Limit:       10,
			})
			if pageErr != nil {
				t.Fatalf("PageSessions(%s) error = %v", testCase.name, pageErr)
			}
			got := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
			if !slices.Equal(got, testCase.want) || page.Total != len(testCase.want) {
				t.Fatalf("PageSessions(%s) = %#v total=%d, want %#v", testCase.name, got, page.Total, testCase.want)
			}
			if testCase.later == store.SessionLaterOnly && page.Sessions[0].LaterState().PendingMessages != 1 {
				t.Fatalf("PageSessions(only) pending = %d, want 1", page.Sessions[0].LaterState().PendingMessages)
			}
			// Every facets read reports the scope's parked count, so the Later toggle
			// needs no second facets request beside the active one.
			facets, facetsErr := globalDB.SessionCatalogFacets(ctx, store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceID,
				Later:       testCase.later,
				Sort:        sessionCatalogSortRecent,
				Limit:       10,
			})
			if facetsErr != nil || facets.Later != 1 || facets.Facets.All != len(testCase.want) {
				t.Fatalf("SessionCatalogFacets(%s) later=%d all=%d, %v; want later=1 all=%d",
					testCase.name, facets.Later, facets.Facets.All, facetsErr, len(testCase.want))
			}
		}

		// A clear advances the input generation; rows from the old generation are never delivered.
		if _, err := globalDB.db.ExecContext(
			ctx, "UPDATE sessions SET input_generation = input_generation + 1 WHERE id = ?", parked.ID,
		); err != nil {
			t.Fatalf("advance input generation error = %v", err)
		}
		if later, _, err := globalDB.SessionLaterState(ctx, workspaceID, parked.ID); err != nil ||
			later == nil || later.PendingMessages != 0 {
			t.Fatalf("SessionLaterState(after clear) = %#v, %v, want no pending messages", later, err)
		}
		if err := globalDB.ReturnLaterSession(ctx, workspaceID, parked.ID, baseAt.Add(30*time.Minute)); err == nil {
			t.Fatal("ReturnLaterSession(before due) error = nil, want a refusal")
		}
		returned, err := globalDB.ReturnDueLaterSessions(ctx, baseAt.Add(30*time.Minute), 10)
		if err != nil || len(returned) != 0 {
			t.Fatalf("ReturnDueLaterSessions(before return) = %#v, %v, want none", returned, err)
		}
		returned, err = globalDB.ReturnDueLaterSessions(ctx, returnAt, 10)
		if err != nil || len(returned) != 1 || returned[0].SessionID != parked.ID ||
			returned[0].Reason != "revisit after billing" {
			t.Fatalf("ReturnDueLaterSessions(at return) = %#v, %v, want the parked session", returned, err)
		}
		again, err := globalDB.ReturnDueLaterSessions(ctx, returnAt.Add(time.Hour), 10)
		if err != nil || len(again) != 0 {
			t.Fatalf("ReturnDueLaterSessions(repeat) = %#v, %v, want no second return", again, err)
		}
		later, returnedAt, err := globalDB.SessionLaterState(ctx, workspaceID, parked.ID)
		if err != nil || later != nil || returnedAt == nil || !returnedAt.Equal(returnAt) {
			t.Fatalf(
				"SessionLaterState(returned) = %#v, %v, %v, want unparked with return mark",
				later,
				returnedAt,
				err,
			)
		}
		needsYou, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:     store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:   workspaceID,
			AttentionOnly: true,
			Sort:          sessionCatalogSortAttention,
			Limit:         10,
		})
		if err != nil || !slices.Equal(sessionIDsForWorkspaceStateIndexTest(needsYou.Sessions), []string{parked.ID}) {
			t.Fatalf("PageSessions(attention) = %#v, %v, want the session back from Later", needsYou.Sessions, err)
		}
		cleared, err := globalDB.ClearLaterReturn(ctx, parked.ID)
		if err != nil || !cleared {
			t.Fatalf("ClearLaterReturn() = %v, %v, want cleared", cleared, err)
		}

		first, err := globalDB.ParkSession(ctx, store.SessionLaterPark{WorkspaceID: workspaceID, SessionID: parked.ID})
		if err != nil {
			t.Fatalf("ParkSession(again) error = %v", err)
		}
		globalDB.now = func() time.Time { return baseAt.Add(3 * time.Hour) }
		if _, err := globalDB.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: parked.ID, Reason: "newer park",
		}); err != nil {
			t.Fatalf("ParkSession(newer) error = %v", err)
		}
		undone, err := globalDB.UnparkSessionParkedAt(ctx, workspaceID, parked.ID, first.LaterState().ParkedAt)
		if err != nil || undone {
			t.Fatalf("UnparkSessionParkedAt(stale park) = %v, %v, want the newer park kept", undone, err)
		}
		archived, err := globalDB.SetSessionArchived(ctx, workspaceID, parked.ID, true)
		if err != nil || archived.ArchivedAt == nil || archived.LaterState() != nil {
			t.Fatalf("SetSessionArchived(parked) = %#v, %v, want archived without Later", archived, err)
		}
		if _, err := globalDB.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: parked.ID,
		}); !errors.Is(err, store.ErrSessionArchived) {
			t.Fatalf("ParkSession(archived) error = %v, want ErrSessionArchived", err)
		}
	})

	t.Run("Should split pinned sessions into their own ordered read without touching activity", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-pinned",
			filepath.Join(t.TempDir(), "workspace-session-pinned"),
		)
		otherWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-pinned-other",
			filepath.Join(t.TempDir(), "workspace-session-pinned-other"),
		)
		baseAt := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
		ids := []string{"sess-pin-a", "sess-pin-b", "sess-pin-c", "sess-pin-d"}
		for _, id := range ids {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, globalDBSessionStateStopped, baseAt)
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", id, err)
			}
		}
		// Pin c, then a, then b: each new pin takes the top, whatever the activity order.
		for index, id := range []string{"sess-pin-c", "sess-pin-a", "sess-pin-b"} {
			globalDB.now = func() time.Time { return baseAt.Add(time.Duration(index+1) * time.Hour) }
			pinned, err := globalDB.PinSession(ctx, workspaceID, id)
			if err != nil || pinned.PinnedAt == nil {
				t.Fatalf("PinSession(%q) = %#v, %v, want a pin", id, pinned.PinnedAt, err)
			}
			if !pinned.UpdatedAt.Equal(baseAt.Add(time.Duration(len(id)) * time.Second)) {
				t.Fatalf("PinSession(%q) updated_at = %v, want activity untouched", id, pinned.UpdatedAt)
			}
		}
		globalDB.now = func() time.Time { return baseAt.Add(10 * time.Hour) }
		again, err := globalDB.PinSession(ctx, workspaceID, "sess-pin-c")
		if err != nil || again.PinnedAt == nil || !again.PinnedAt.Equal(baseAt.Add(time.Hour)) {
			t.Fatalf("PinSession(again) = %#v, %v, want the first pin time kept", again.PinnedAt, err)
		}

		for _, testCase := range []struct {
			name   string
			pinned store.SessionPinnedFilter
			want   int
		}{
			{name: "exclude", pinned: store.SessionPinnedExclude, want: 1},
			{name: "only", pinned: store.SessionPinnedOnly, want: 3},
			{name: "include", pinned: store.SessionPinnedInclude, want: 4},
		} {
			query := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceID,
				Pinned:      testCase.pinned,
				Sort:        sessionCatalogSortRecent,
				Limit:       10,
			}
			page, pageErr := globalDB.PageSessions(ctx, query)
			if pageErr != nil || len(page.Sessions) != testCase.want || page.Total != testCase.want {
				t.Fatalf("PageSessions(%s) = %d rows total=%d, %v; want %d",
					testCase.name, len(page.Sessions), page.Total, pageErr, testCase.want)
			}
			facets, facetsErr := globalDB.SessionCatalogFacets(ctx, query)
			if facetsErr != nil || facets.Facets.All != testCase.want {
				t.Fatalf("SessionCatalogFacets(%s) all=%d, %v; want %d",
					testCase.name, facets.Facets.All, facetsErr, testCase.want)
			}
		}

		pinnedQuery := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Pinned:      store.SessionPinnedOnly,
			Sort:        sessionCatalogSortPinned,
			Limit:       2,
		}
		first, err := globalDB.PageSessions(ctx, pinnedQuery)
		if err != nil || len(first.Sessions) != 2 || first.Total != 3 || len(first.PinnedRootIDs) != 3 {
			t.Fatalf("PageSessions(pinned first) = %#v total=%d, %v, want two of three pins",
				first.Sessions, first.Total, err)
		}
		anchor := first.Sessions[1]
		if anchor.PinScope == nil || anchor.PinScope.RootID != anchor.ID {
			t.Fatalf("pinned row scope = %#v, want the pin as its own root", anchor.PinScope)
		}
		pinnedQuery.After = &store.SessionCatalogPosition{
			PinPosition:   new(anchor.PinScope.Position),
			PinRootID:     anchor.PinScope.RootID,
			AttentionRank: store.SessionCatalogAttentionRankNone,
			PrimaryAt:     anchor.UpdatedAt,
			SecondaryAt:   anchor.UpdatedAt,
			CreatedAt:     anchor.CreatedAt,
			ID:            anchor.ID,
		}
		second, err := globalDB.PageSessions(ctx, pinnedQuery)
		if err != nil {
			t.Fatalf("PageSessions(pinned second) error = %v", err)
		}
		got := append(sessionIDsForWorkspaceStateIndexTest(first.Sessions),
			sessionIDsForWorkspaceStateIndexTest(second.Sessions)...)
		if want := []string{"sess-pin-b", "sess-pin-a", "sess-pin-c"}; !slices.Equal(got, want) {
			t.Fatalf("pinned order = %#v, want %#v", got, want)
		}
		// A reorder of some pins moves them among their own slots; the others keep theirs.
		layout := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID}
		if err := globalDB.ReorderPinnedSessions(ctx, layout, []string{"sess-pin-c", "sess-pin-b"}); err != nil {
			t.Fatalf("ReorderPinnedSessions() error = %v", err)
		}
		pinnedQuery.After, pinnedQuery.Limit = nil, 10
		reordered, err := globalDB.PageSessions(ctx, pinnedQuery)
		if got, want := sessionIDsForWorkspaceStateIndexTest(reordered.Sessions),
			[]string{"sess-pin-c", "sess-pin-a", "sess-pin-b"}; err != nil || !slices.Equal(got, want) {
			t.Fatalf("pinned order after reorder = %#v, %v, want %#v", got, err, want)
		}
		if err := globalDB.ReorderPinnedSessions(ctx, layout, []string{"sess-pin-d"}); !errors.Is(
			err, store.ErrSessionLayoutConflict,
		) {
			t.Fatalf("ReorderPinnedSessions(unpinned) error = %v, want ErrSessionLayoutConflict", err)
		}
		if err := globalDB.ReorderPinnedSessions(ctx, store.SessionLayoutScope{
			ProfileID: store.DefaultProfileID, WorkspaceID: otherWorkspaceID,
		}, []string{"sess-pin-a"}); !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("ReorderPinnedSessions(other workspace) error = %v, want ErrSessionNotFound", err)
		}
		pinnedQuery.Limit = 2
		pinnedQuery.Pinned = store.SessionPinnedInclude
		pinnedQuery.After = nil
		if _, err := globalDB.PageSessions(ctx, pinnedQuery); err == nil ||
			!strings.Contains(err.Error(), "pinned sort requires the pinned=only filter") {
			t.Fatalf("PageSessions(sort pinned without only) error = %v, want the pinned=only refusal", err)
		}

		if _, err := globalDB.PinSession(
			ctx,
			otherWorkspaceID,
			"sess-pin-d",
		); !errors.Is(
			err,
			store.ErrSessionNotFound,
		) {
			t.Fatalf("PinSession(other workspace) error = %v, want ErrSessionNotFound", err)
		}
		unpinned, changed, err := globalDB.UnpinSession(ctx, workspaceID, "sess-pin-a")
		if err != nil || !changed || unpinned.PinnedAt != nil {
			t.Fatalf("UnpinSession() = %#v, %v, %v, want unpinned", unpinned.PinnedAt, changed, err)
		}
		pins, err := globalDB.SessionPinnedAt(ctx, ids)
		if err != nil || len(pins) != 2 || !pins["sess-pin-b"].Equal(baseAt.Add(3*time.Hour)) {
			t.Fatalf("SessionPinnedAt() = %#v, %v, want b and c pinned", pins, err)
		}
		// Unpinning a session that is not pinned changes nothing and says so.
		if again, changed, err := globalDB.UnpinSession(ctx, workspaceID, "sess-pin-a"); err != nil ||
			changed || again.PinnedAt != nil {
			t.Fatalf("UnpinSession(unpinned) = %#v, %v, %v, want a no-op", again.PinnedAt, changed, err)
		}

		// A pin outlives archive and Later, and the Later count covers pinned sessions
		// even in a read that leaves them out.
		if _, err := globalDB.SetSessionArchived(ctx, workspaceID, "sess-pin-b", true); err != nil {
			t.Fatalf("SetSessionArchived(archive) error = %v", err)
		}
		if _, err := globalDB.SetSessionArchived(ctx, workspaceID, "sess-pin-b", false); err != nil {
			t.Fatalf("SetSessionArchived(unarchive) error = %v", err)
		}
		if _, err := globalDB.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: "sess-pin-c",
		}); err != nil {
			t.Fatalf("ParkSession() error = %v", err)
		}
		pins, err = globalDB.SessionPinnedAt(ctx, ids)
		if err != nil || !pins["sess-pin-b"].Equal(baseAt.Add(3*time.Hour)) ||
			!pins["sess-pin-c"].Equal(baseAt.Add(time.Hour)) {
			t.Fatalf("SessionPinnedAt(after archive and Later) = %#v, %v, want both pins kept", pins, err)
		}
		facets, err := globalDB.SessionCatalogFacets(ctx, store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Pinned:      store.SessionPinnedExclude,
			Sort:        sessionCatalogSortRecent,
			Limit:       10,
		})
		if err != nil || facets.Later != 1 {
			t.Fatalf("SessionCatalogFacets(pinned exclude) later=%d, %v; want the pinned parked session",
				facets.Later, err)
		}
	})

	// Invariant: a replacement pin carries descendants while their lifecycle parent remains the source.
	// Owner: store pin scopes. Suite: TestPageSessionsVisibilityExclusion.
	t.Run("Should carry an original child under the replacement pin and restore it on delete", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "pin-replacement", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"conductor", "replacement", "worker"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, at)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		execArchiveStoppedFixture(
			ctx,
			t,
			db,
			`UPDATE sessions SET parent_session_id='conductor', root_session_id='conductor', spawn_depth=1, lineage_kind='provenance' WHERE id='worker'`,
		)
		execArchiveStoppedFixture(
			ctx,
			t,
			db,
			`UPDATE sessions SET parent_session_id='conductor', root_session_id='conductor', spawn_depth=1, lineage_kind='continue', origin_agent_name='coder' WHERE id='replacement'`,
		)
		for _, id := range []string{"conductor", "replacement"} {
			if _, err := db.PinSession(ctx, workspace, id); err != nil {
				t.Fatal(err)
			}
		}
		execArchiveStoppedFixture(ctx, t, db,
			`INSERT INTO session_replacements VALUES ('conductor', 'replacement')`)
		check := func(root string) {
			t.Helper()
			scopes, err := db.SessionPinScopes(ctx, []string{"worker"})
			if err != nil || scopes["worker"].RootID != root {
				t.Fatalf("worker pin scope = %+v, %v, want %s", scopes, err, root)
			}
		}
		check("replacement")
		// The pin and placement mutation owner must reject the frozen ID atomically.
		_, _, unpinErr := db.UnpinSession(ctx, workspace, "conductor")
		scope := store.SessionLayoutScope{WorkspaceID: workspace, ProfileID: store.DefaultProfileID}
		moveErr := db.MoveSession(ctx, scope, "conductor", "")
		reorderErr := db.ReorderSessions(ctx, scope, "", []string{"conductor"})
		pinOrderErr := db.ReorderPinnedSessions(ctx, scope, []string{"conductor", "replacement"})
		for _, err := range []error{unpinErr, moveErr, reorderErr, pinOrderErr} {
			refusal, ok := errors.AsType[*store.SessionReplacedError](err)
			if !ok || refusal.SuccessorID != "replacement" {
				t.Fatalf("frozen placement mutation = %v, want replacement refusal", err)
			}
		}
		if err := db.DeleteSession(ctx, "replacement"); err != nil {
			t.Fatal(err)
		}
		check("conductor")
	})

	t.Run("Should carry a pinned session's subtree into Pinned and back on unpin", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "pin-subtree", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
		db.now = func() time.Time { return base.Add(time.Minute) }
		// A conductor's child continued twice; a fork of the child and its continuation; a
		// continuation of the conductor itself; and an unrelated top-level session.
		lineage := map[string][2]string{
			"worker":      {"conductor", string(store.LineageKindProvenance)},
			"worker-2":    {"worker", string(store.LineageKindContinue)},
			"worker-3":    {"worker-2", string(store.LineageKindContinue)},
			"helper":      {"worker", string(store.LineageKindSpawn)},
			"conductor-2": {"conductor", string(store.LineageKindContinue)},
			"worker-fork": {"worker", string(store.LineageKindFork)},
			"fork-2":      {"worker-fork", string(store.LineageKindContinue)},
		}
		ids := []string{
			"conductor", "worker", "worker-2", "worker-3", "helper", "conductor-2", "worker-fork", "fork-2", "other",
		}
		for i, id := range ids {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, base)
			info.UpdatedAt = base.Add(time.Duration(i) * time.Second)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
			relation, ok := lineage[id]
			if !ok {
				continue
			}
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET parent_session_id=?, lineage_kind=?, root_session_id='conductor', spawn_depth=1,
 origin_agent_name=CASE WHEN ? IN ('fork','continue') THEN 'coder' ELSE '' END WHERE id=?`,
				relation[0], relation[1], relation[1], id,
			); err != nil {
				t.Fatal(err)
			}
		}
		read := func(pinned store.SessionPinnedFilter, sort string) ([]string, int) {
			t.Helper()
			query := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspace,
				Archive:     store.SessionArchiveExclude,
				Pinned:      pinned,
				Sort:        sort,
				Limit:       20,
			}
			page, err := db.PageSessions(ctx, query)
			if err != nil {
				t.Fatalf("PageSessions(%s) error = %v", pinned, err)
			}
			facets, err := db.SessionCatalogFacets(ctx, query)
			if err != nil {
				t.Fatalf("SessionCatalogFacets(%s) error = %v", pinned, err)
			}
			got := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
			if sort != sessionCatalogSortPinned && facets.Facets.All != len(got) {
				t.Fatalf(
					"SessionCatalogFacets(%s) all = %d, want the %d listed rows",
					pinned,
					facets.Facets.All,
					len(got),
				)
			}
			return got, page.Total
		}
		// The inner pin is carried by the outer one, so it lists once, under its root.
		for _, id := range []string{"worker-2", "conductor"} {
			if _, err := db.PinSession(ctx, workspace, id); err != nil {
				t.Fatalf("PinSession(%s) error = %v", id, err)
			}
		}
		// The conductor starts with the oldest activity but leads its pinned subtree.
		carried := []string{"conductor", "helper", "worker-3", "worker-2", "worker"}
		pinned, total := read(store.SessionPinnedOnly, sessionCatalogSortPinned)
		if total != 1 || !slices.Equal(pinned, carried) {
			t.Fatalf("pinned page = %#v total=%d, want %#v total=1", pinned, total, carried)
		}
		rest, _ := read(store.SessionPinnedExclude, sessionCatalogSortRecent)
		if want := []string{"other", "fork-2", "worker-fork", "conductor-2"}; !slices.Equal(rest, want) {
			t.Fatalf("unpinned rows = %#v, want %#v (forks and continuations of the pin stay)", rest, want)
		}
		scopes, err := db.SessionPinScopes(ctx, ids)
		if err != nil || len(scopes) != len(carried) || scopes["worker-3"].RootID != "conductor" {
			t.Fatalf("SessionPinScopes() = %#v, %v, want the subtree under the conductor", scopes, err)
		}

		// A page counts pins, not rows: with a limit of one, the first page holds the conductor's
		// whole subtree and the next holds the other pin, with no row on both.
		if _, err := db.PinSession(ctx, workspace, "other"); err != nil {
			t.Fatal(err)
		}
		pageQuery := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace,
			Pinned:      store.SessionPinnedOnly,
			Sort:        sessionCatalogSortPinned,
			Limit:       1,
		}
		firstPage, err := db.PageSessions(ctx, pageQuery)
		if got := sessionIDsForWorkspaceStateIndexTest(firstPage.Sessions); err != nil || firstPage.Total != 2 ||
			!slices.Equal(got, []string{"other"}) {
			t.Fatalf("pinned first page = %#v total=%d, %v, want the newest pin alone", got, firstPage.Total, err)
		}
		last := firstPage.Sessions[len(firstPage.Sessions)-1]
		pageQuery.After = &store.SessionCatalogPosition{
			PinPosition:   new(last.PinScope.Position),
			PinRootID:     last.PinScope.RootID,
			AttentionRank: store.SessionCatalogAttentionRankNone,
			PrimaryAt:     last.UpdatedAt,
			SecondaryAt:   last.UpdatedAt,
			CreatedAt:     last.CreatedAt,
			ID:            last.ID,
		}
		secondPage, err := db.PageSessions(ctx, pageQuery)
		second := sessionIDsForWorkspaceStateIndexTest(secondPage.Sessions)
		if err != nil || secondPage.Total != 2 || !slices.Equal(second, carried) {
			t.Fatalf("pinned second page = %#v total=%d, %v, want %#v total=2", second, secondPage.Total, err, carried)
		}
		// With the conductor first, the cursor taken from its last carried row still anchors the
		// pin, so the next page is the other pin alone.
		layout := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspace}
		if err := db.ReorderPinnedSessions(ctx, layout, []string{"conductor", "other"}); err != nil {
			t.Fatalf("ReorderPinnedSessions() error = %v", err)
		}
		pageQuery.After = nil
		firstPage, err = db.PageSessions(ctx, pageQuery)
		first := sessionIDsForWorkspaceStateIndexTest(firstPage.Sessions)
		if err != nil || !slices.Equal(first, carried) {
			t.Fatalf("reordered first page = %#v, %v, want %#v", first, err, carried)
		}
		last = firstPage.Sessions[len(firstPage.Sessions)-1]
		if last.ID == "conductor" || last.PinScope == nil || last.PinScope.RootID != "conductor" {
			t.Fatalf("last row = %s scope %#v, want a carried row under the conductor", last.ID, last.PinScope)
		}
		pageQuery.After = &store.SessionCatalogPosition{
			PinPosition:   new(last.PinScope.Position),
			PinRootID:     last.PinScope.RootID,
			AttentionRank: store.SessionCatalogAttentionRankNone,
			PrimaryAt:     last.UpdatedAt,
			SecondaryAt:   last.UpdatedAt,
			CreatedAt:     last.CreatedAt,
			ID:            last.ID,
		}
		secondPage, err = db.PageSessions(ctx, pageQuery)
		if got := sessionIDsForWorkspaceStateIndexTest(secondPage.Sessions); err != nil ||
			!slices.Equal(got, []string{"other"}) {
			t.Fatalf("page after a carried-row cursor = %#v, %v, want the other pin alone", got, err)
		}
		if _, _, err := db.UnpinSession(ctx, workspace, "other"); err != nil {
			t.Fatal(err)
		}

		// A child spawned into another project stays in that project's list: a pin carries only
		// within its own workspace, where Pinned can show it above the child.
		remoteWorkspace := registerWorkspaceForGlobalTests(
			t, db, "pin-subtree-remote", filepath.Join(t.TempDir(), "remote"),
		)
		if err := db.RegisterSession(ctx, new(sessionInfoForWorkspaceStateIndexTest(
			"remote-helper", remoteWorkspace, globalDBSessionStateStopped, base,
		))); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET parent_session_id='conductor',
 root_session_id='conductor', spawn_depth=1, lineage_kind='spawn' WHERE id='remote-helper'`); err != nil {
			t.Fatal(err)
		}
		remote, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: remoteWorkspace,
			Pinned:      store.SessionPinnedExclude,
			Sort:        sessionCatalogSortRecent,
			Limit:       20,
		})
		if got := sessionIDsForWorkspaceStateIndexTest(remote.Sessions); err != nil ||
			!slices.Equal(got, []string{"remote-helper"}) {
			t.Fatalf("remote unpinned rows = %#v, %v, want the cross-project child listed in place", got, err)
		}

		// An archived pin stays pinned but carries nothing: a list without it gets its subtree back,
		// and a pin inside that subtree takes its own slot.
		if _, err := db.SetSessionArchived(ctx, workspace, "conductor", true); err != nil {
			t.Fatal(err)
		}
		if pinned, total = read(store.SessionPinnedOnly, sessionCatalogSortPinned); total != 1 ||
			!slices.Equal(pinned, []string{"worker-2"}) {
			t.Fatalf("pinned page with the root archived = %#v total=%d, want only the inner pin", pinned, total)
		}
		if rest, _ := read(store.SessionPinnedExclude, sessionCatalogSortRecent); !slices.Contains(rest, "worker") ||
			!slices.Contains(rest, "helper") {
			t.Fatalf("unpinned rows with the root archived = %#v, want its subtree back in place", rest)
		}
		if _, err := db.SetSessionArchived(ctx, workspace, "conductor", false); err != nil {
			t.Fatal(err)
		}

		// Unpinning the root hands the inner pin its own slot and returns the rest in place; a
		// continuation of a pin stands beside it, so worker-3 returns to the conductor's thread.
		if _, _, err := db.UnpinSession(ctx, workspace, "conductor"); err != nil {
			t.Fatal(err)
		}
		pinned, total = read(store.SessionPinnedOnly, sessionCatalogSortPinned)
		if want := []string{"worker-2"}; total != 1 || !slices.Equal(pinned, want) {
			t.Fatalf("pinned page after unpin = %#v total=%d, want %#v", pinned, total, want)
		}
		// Restoring the conductor advanced its timestamp, so it leads the recent list too.
		want := []string{"conductor", "other", "fork-2", "worker-fork", "conductor-2", "helper", "worker-3", "worker"}
		if rest, _ := read(store.SessionPinnedExclude, sessionCatalogSortRecent); !slices.Equal(rest, want) {
			t.Fatalf("unpinned rows after unpinning the conductor = %#v, want %#v", rest, want)
		}
		if _, _, err := db.UnpinSession(ctx, workspace, "worker-2"); err != nil {
			t.Fatal(err)
		}
		want = []string{
			"conductor", "other", "fork-2", "worker-fork", "conductor-2", "helper", "worker-3", "worker-2", "worker",
		}
		if rest, _ := read(store.SessionPinnedExclude, sessionCatalogSortRecent); !slices.Equal(rest, want) {
			t.Fatalf("unpinned rows after every unpin = %#v, want %#v", rest, want)
		}
	})

	t.Run("Should pin and reorder a live instance main but keep subagents with their parent", func(t *testing.T) {
		t.Parallel()

		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		if _, err := db.PinSession(
			t.Context(),
			workspace,
			"child",
		); !errors.Is(
			err,
			store.ErrSubagentPinFollowsParent,
		) {
			t.Fatalf("PinSession(subagent) error = %v, want ErrSubagentPinFollowsParent", err)
		}
		makeInstanceMainForCleanupTest(t, db, workspace, parent, now)
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "other-main", "", "", now)
		if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET state='active' WHERE id=?", parent); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{parent, "other-main"} {
			if info, err := db.PinSession(ctx, workspace, id); err != nil || info.PinnedAt == nil {
				t.Fatalf("pin %s: %+v, %v", id, info, err)
			}
		}
		scope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspace}
		ids := []string{parent, "other-main"}
		if err := db.ReorderPinnedSessions(ctx, scope, ids); err != nil {
			t.Fatal(err)
		}
		var top string
		if err := db.DB().QueryRowContext(ctx,
			"SELECT id FROM sessions WHERE pinned_at IS NOT NULL ORDER BY pin_position LIMIT 1",
		).Scan(&top); err != nil || top != parent {
			t.Fatalf("first pin = %q, %v, want %s", top, err, parent)
		}
		park := store.SessionLaterPark{WorkspaceID: workspace, SessionID: parent}
		if _, err := db.ParkSession(ctx, park); !errors.Is(err, store.ErrSessionLaterInstanceMain) {
			t.Fatalf("ParkSession(main) = %v", err)
		}
		if _, changed, err := db.UnpinSession(ctx, workspace, parent); err != nil || !changed {
			t.Fatalf("unpin main: %v, %v", changed, err)
		}
		if pins, err := db.SessionPinnedAt(ctx, []string{"child", parent}); err != nil || len(pins) != 0 {
			t.Fatalf("SessionPinnedAt() = %#v, %v, want no pins", pins, err)
		}
	})

	t.Run("Should preserve normal sessions with null spawn roles", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-visible-sessions",
			filepath.Join(t.TempDir(), "workspace-visible-sessions"),
		)
		baseAt := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
		normal := sessionInfoForWorkspaceStateIndexTest(
			"sess-normal",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		normal.SessionType = "user"
		internal := sessionInfoForWorkspaceStateIndexTest(
			"sess-memory",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		internal.Lineage = &store.SessionLineage{SpawnRole: "memory-extractor"}
		system := sessionInfoForWorkspaceStateIndexTest(
			"sess-system",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		system.SessionType = "system"
		dream := sessionInfoForWorkspaceStateIndexTest(
			"sess-dream",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		dream.SessionType = "dream"
		overlaid := sessionInfoForWorkspaceStateIndexTest(
			"sess-active-overlay",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		for _, sessionInfo := range []store.SessionInfo{normal, internal, system, dream, overlaid} {
			if err := globalDB.RegisterSession(ctx, &(sessionInfo)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", sessionInfo.ID, err)
			}
		}

		page, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:           store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:         workspaceID,
			SessionType:         "user",
			Sort:                "recent",
			Limit:               10,
			ExcludeIDs:          []string{overlaid.ID},
			ExcludeSessionTypes: []string{"dream"},
			ExcludeSpawnRoles:   []string{"memory-extractor"},
		})
		if err != nil {
			t.Fatalf("PageSessions() error = %v", err)
		}
		got := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
		want := []string{"sess-normal"}
		if !slices.Equal(got, want) {
			t.Fatalf("PageSessions() ids = %#v, want %#v", got, want)
		}
		if page.Total != 1 {
			t.Fatalf("PageSessions().Total = %d, want 1", page.Total)
		}
	})

	t.Run("Should filter sessions by the exact workspace and worktree pair", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-worktree-filter",
			filepath.Join(t.TempDir(), "workspace-worktree-filter"),
		)
		foreignWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-worktree-filter-foreign",
			filepath.Join(t.TempDir(), "workspace-worktree-filter-foreign"),
		)
		baseAt := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
		worktrees := []worktreepkg.Worktree{
			{
				ID: "wt-target", WorkspaceID: workspaceID, Name: "target", Branch: "feature/target",
				Path: filepath.Join(t.TempDir(), "target"), State: worktreepkg.StateReady,
				Origin: worktreepkg.OriginManual, SetupState: worktreepkg.SetupNone,
				ProfileID: store.DefaultProfileID,
				CreatedAt: baseAt, UpdatedAt: baseAt,
			},
			{
				ID: "wt-other", WorkspaceID: workspaceID, Name: "other", Branch: "feature/other",
				Path: filepath.Join(t.TempDir(), "other"), State: worktreepkg.StateReady,
				Origin: worktreepkg.OriginManual, SetupState: worktreepkg.SetupNone,
				ProfileID: store.DefaultProfileID,
				CreatedAt: baseAt, UpdatedAt: baseAt,
			},
			{
				ID: "wt-foreign", WorkspaceID: foreignWorkspaceID, Name: "foreign", Branch: "feature/foreign",
				Path: filepath.Join(t.TempDir(), "foreign"), State: worktreepkg.StateReady,
				Origin: worktreepkg.OriginManual, SetupState: worktreepkg.SetupNone,
				ProfileID: store.DefaultProfileID,
				CreatedAt: baseAt, UpdatedAt: baseAt,
			},
		}
		for _, item := range worktrees {
			if err := globalDB.Worktrees.Insert(ctx, item); err != nil {
				t.Fatalf("Insert(worktree %q) error = %v", item.ID, err)
			}
		}

		nameBound := sessionInfoForWorkspaceStateIndexTest(
			"sess-bound-by-name",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(4*time.Minute),
		)
		nameBound.WorktreeID = "target"
		if err := globalDB.RegisterSession(ctx, &(nameBound)); !errors.Is(err, worktreepkg.ErrNotFound) {
			t.Fatalf("RegisterSession(worktree name as ID) error = %v, want ErrNotFound", err)
		}

		bound := sessionInfoForWorkspaceStateIndexTest(
			"sess-bound-target",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(3*time.Minute),
		)
		bound.WorktreeID = "wt-target"
		other := sessionInfoForWorkspaceStateIndexTest(
			"sess-bound-other",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(2*time.Minute),
		)
		other.WorktreeID = "wt-other"
		root := sessionInfoForWorkspaceStateIndexTest(
			"sess-root-workspace",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(time.Minute),
		)
		foreign := sessionInfoForWorkspaceStateIndexTest(
			"sess-bound-foreign",
			foreignWorkspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		foreign.WorktreeID = "wt-foreign"
		for _, info := range []store.SessionInfo{bound, other, root, foreign} {
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", info.ID, err)
			}
		}

		page, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			WorktreeID:  "wt-target",
			Sort:        sessionCatalogSortRecent,
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("PageSessions(worktree) error = %v", err)
		}
		want := []string{bound.ID}
		if got := sessionIDsForWorkspaceStateIndexTest(page.Sessions); !slices.Equal(got, want) || page.Total != 1 {
			t.Fatalf("PageSessions(worktree) ids = %#v total=%d, want %#v total=1", got, page.Total, want)
		}

		listed, err := globalDB.ListSessions(ctx, store.SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			WorktreeID:  "wt-target",
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ListSessions(worktree) error = %v", err)
		}
		if got := sessionIDsForWorkspaceStateIndexTest(listed); !slices.Equal(got, want) {
			t.Fatalf("ListSessions(worktree) ids = %#v, want %#v", got, want)
		}
	})

	t.Run("Should filter durable rows by parent and root session ids", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-lineage-filters",
			filepath.Join(t.TempDir(), "workspace-lineage-filters"),
		)
		baseAt := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
		root := sessionInfoForWorkspaceStateIndexTest(
			"sess-prov-root",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		root.Lineage = &store.SessionLineage{RootSessionID: "sess-prov-root"}
		child := sessionInfoForWorkspaceStateIndexTest(
			"sess-prov-child",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(time.Minute),
		)
		child.Lineage = &store.SessionLineage{
			ParentSessionID: "sess-prov-root",
			RootSessionID:   "sess-prov-root",
			SpawnDepth:      1,
			Kind:            store.LineageKindProvenance,
		}
		grandchild := sessionInfoForWorkspaceStateIndexTest(
			"sess-prov-grandchild",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(2*time.Minute),
		)
		grandchild.Lineage = &store.SessionLineage{
			ParentSessionID: "sess-prov-child",
			RootSessionID:   "sess-prov-root",
			SpawnDepth:      2,
			Kind:            store.LineageKindProvenance,
		}
		foreign := sessionInfoForWorkspaceStateIndexTest(
			"sess-prov-foreign",
			workspaceID,
			globalDBSessionStateActive,
			baseAt.Add(3*time.Minute),
		)
		for _, sessionInfo := range []store.SessionInfo{root, child, grandchild, foreign} {
			if err := globalDB.RegisterSession(ctx, &(sessionInfo)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", sessionInfo.ID, err)
			}
		}

		parentPage, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:       store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:     workspaceID,
			ParentSessionID: "sess-prov-root",
			Sort:            "recent",
			Limit:           10,
		})
		if err != nil {
			t.Fatalf("PageSessions(parent) error = %v", err)
		}
		wantChildren := []string{"sess-prov-child"}
		if got := sessionIDsForWorkspaceStateIndexTest(parentPage.Sessions); !slices.Equal(got, wantChildren) {
			t.Fatalf("PageSessions(parent) ids = %#v, want %#v", got, wantChildren)
		}
		if parentPage.Total != 1 {
			t.Fatalf("PageSessions(parent).Total = %d, want 1", parentPage.Total)
		}

		rootPage, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:     store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:   workspaceID,
			RootSessionID: "sess-prov-root",
			Sort:          "recent",
			Limit:         10,
		})
		if err != nil {
			t.Fatalf("PageSessions(root) error = %v", err)
		}
		wantTree := []string{"sess-prov-grandchild", "sess-prov-child", "sess-prov-root"}
		if got := sessionIDsForWorkspaceStateIndexTest(rootPage.Sessions); !slices.Equal(got, wantTree) {
			t.Fatalf("PageSessions(root) ids = %#v, want %#v", got, wantTree)
		}
		if rootPage.Total != 3 {
			t.Fatalf("PageSessions(root).Total = %d, want 3", rootPage.Total)
		}

		outsidePage, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:            store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:          workspaceID,
			ExcludeRootSessionID: "sess-prov-root",
			Sort:                 "recent",
			Limit:                10,
		})
		if err != nil {
			t.Fatalf("PageSessions(exclude_root) error = %v", err)
		}
		wantOutside := []string{"sess-prov-foreign"}
		if got := sessionIDsForWorkspaceStateIndexTest(outsidePage.Sessions); !slices.Equal(got, wantOutside) {
			t.Fatalf("PageSessions(exclude_root) ids = %#v, want %#v", got, wantOutside)
		}
		if outsidePage.Total != 1 {
			t.Fatalf("PageSessions(exclude_root).Total = %d, want 1", outsidePage.Total)
		}
	})

	t.Run("Should count only resumable sessions before the page cut", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 7, 10, 12, 30, 0, 0, time.UTC)
		globalDB.now = func() time.Time { return now }
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-resumable-page",
			filepath.Join(t.TempDir(), "workspace-resumable-page"),
		)
		available := sessionInfoForWorkspaceStateIndexTest(
			"sess-available",
			workspaceID,
			globalDBSessionStateActive,
			now,
		)
		locked := sessionInfoForWorkspaceStateIndexTest(
			"sess-locked",
			workspaceID,
			globalDBSessionStateActive,
			now,
		)
		for _, sessionInfo := range []store.SessionInfo{available, locked} {
			if err := globalDB.RegisterSession(ctx, &(sessionInfo)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", sessionInfo.ID, err)
			}
		}
		if _, err := globalDB.AttachSession(ctx, store.SessionAttachRequest{
			SessionID:  locked.ID,
			AttachedTo: "uds:test",
			Now:        now,
			TTL:        time.Hour,
		}); err != nil {
			t.Fatalf("AttachSession(locked) error = %v", err)
		}

		page, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Resumable:   true,
			Sort:        "last_activity",
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("PageSessions(resumable) error = %v", err)
		}
		got := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
		want := []string{available.ID}
		if !slices.Equal(got, want) {
			t.Fatalf("PageSessions(resumable) ids = %#v, want %#v", got, want)
		}
		if page.Total != 1 {
			t.Fatalf("PageSessions(resumable).Total = %d, want 1", page.Total)
		}
	})

	t.Run("Should aggregate exact visible metrics while excluding the live overlay", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-agent-counts",
			filepath.Join(t.TempDir(), "workspace-agent-counts"),
		)
		foreignWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-agent-counts-foreign",
			filepath.Join(t.TempDir(), "workspace-agent-counts-foreign"),
		)
		baseAt := time.Date(2026, 7, 11, 16, 0, 0, 0, time.UTC)
		now := baseAt.Add(10 * time.Minute)
		globalDB.now = func() time.Time { return now }
		coderActive := sessionInfoForWorkspaceStateIndexTest(
			"sess-coder-active",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		coderStopped := sessionInfoForWorkspaceStateIndexTest(
			"sess-coder-stopped",
			workspaceID,
			globalDBSessionStateStopped,
			baseAt,
		)
		coderStopped.StopReason = store.StopError
		reviewer := sessionInfoForWorkspaceStateIndexTest(
			"sess-reviewer",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		reviewer.AgentName = "reviewer"
		memory := sessionInfoForWorkspaceStateIndexTest(
			"sess-memory",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		memory.Lineage = &store.SessionLineage{SpawnRole: "memory-extractor"}
		dream := sessionInfoForWorkspaceStateIndexTest(
			"sess-dream",
			workspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		dream.SessionType = "dream"
		foreign := sessionInfoForWorkspaceStateIndexTest(
			"sess-foreign",
			foreignWorkspaceID,
			globalDBSessionStateActive,
			baseAt,
		)
		for _, info := range []store.SessionInfo{
			coderActive,
			coderStopped,
			reviewer,
			memory,
			dream,
			foreign,
		} {
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", info.ID, err)
			}
		}

		metrics, err := globalDB.AggregateSessionsByAgent(ctx, store.SessionAgentMetricsQuery{
			ReadScope:           store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:         workspaceID,
			ExcludeIDs:          []string{reviewer.ID},
			ExcludeSessionTypes: []string{"dream"},
			ExcludeSpawnRoles:   []string{"memory-extractor"},
		})
		if err != nil {
			t.Fatalf("AggregateSessionsByAgent() error = %v", err)
		}
		wantRuntime := int64(now.Sub(coderActive.CreatedAt).Seconds()) +
			int64(coderStopped.UpdatedAt.Sub(coderStopped.CreatedAt).Seconds())
		if len(metrics) != 1 || metrics[0].AgentName != "coder" ||
			metrics[0].Total != 2 || metrics[0].Active != 1 || metrics[0].Failed != 1 ||
			metrics[0].RuntimeSeconds != wantRuntime ||
			!metrics[0].LastActivityAt.Equal(coderStopped.UpdatedAt) {
			t.Fatalf(
				"AggregateSessionsByAgent() = %#v, want coder total=2 active=1 failed=1 runtime=%d last=%s",
				metrics,
				wantRuntime,
				coderStopped.UpdatedAt,
			)
		}
		globalMetrics, err := globalDB.AggregateSessionsByAgent(ctx, store.SessionAgentMetricsQuery{
			ReadScope:           store.ReadScope{ProfileID: store.DefaultProfileID},
			ExcludeIDs:          []string{reviewer.ID},
			ExcludeSessionTypes: []string{"dream"},
			ExcludeSpawnRoles:   []string{"memory-extractor"},
		})
		if err != nil {
			t.Fatalf("AggregateSessionsByAgent(Global) error = %v", err)
		}
		if len(globalMetrics) != 1 || globalMetrics[0].Total != 3 ||
			globalMetrics[0].Active != 2 || globalMetrics[0].Failed != 1 ||
			globalMetrics[0].RuntimeSeconds != wantRuntime+int64(now.Sub(foreign.CreatedAt).Seconds()) {
			t.Fatalf("Global agent metrics = %#v, want both project populations with exclusions", globalMetrics)
		}
	})
}

func TestDeleteSessionRemovesDurableCatalogTruth(t *testing.T) {
	t.Run("Should delete only the target session and its owned history", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-delete",
			filepath.Join(t.TempDir(), "workspace-session-delete"),
		)
		info := sessionInfoForWorkspaceStateIndexTest(
			"sess-delete",
			workspaceID,
			globalDBSessionStateStopped,
			time.Date(2026, 7, 13, 15, 0, 0, 0, time.UTC),
		)
		info.SessionType = "user"
		if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}
		foreign := sessionInfoForWorkspaceStateIndexTest(
			"sess-delete-foreign",
			workspaceID,
			globalDBSessionStateStopped,
			info.UpdatedAt.Add(time.Minute),
		)
		foreign.SessionType = "user"
		if err := globalDB.RegisterSession(ctx, &(foreign)); err != nil {
			t.Fatalf("RegisterSession(foreign) error = %v", err)
		}
		for _, sessionInfo := range []store.SessionInfo{info, foreign} {
			if _, err := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO permission_log (
				id, session_id, agent_name, action, resource, decision, policy_used, timestamp
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				"perm-"+sessionInfo.ID,
				sessionInfo.ID,
				sessionInfo.AgentName,
				"invoke",
				"compozy__task_run_complete",
				"allow",
				"test",
				sessionInfo.UpdatedAt.Format(time.RFC3339Nano),
			); err != nil {
				t.Fatalf("Insert permission log for %q error = %v", sessionInfo.ID, err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO token_stats (
				id, session_id, agent_name, turn_count, updated_at
			) VALUES (?, ?, ?, ?, ?)`,
				"tokens-"+sessionInfo.ID,
				sessionInfo.ID,
				sessionInfo.AgentName,
				1,
				sessionInfo.UpdatedAt.Format(time.RFC3339Nano),
			); err != nil {
				t.Fatalf("Insert token stats for %q error = %v", sessionInfo.ID, err)
			}
		}
		if err := globalDB.DeleteSession(ctx, info.ID); err != nil {
			t.Fatalf("DeleteSession() error = %v", err)
		}

		page, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			SessionType: "user",
			Sort:        "recent",
			Limit:       1,
		})
		if err != nil {
			t.Fatalf("PageSessions(after delete) error = %v", err)
		}
		if page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != foreign.ID {
			t.Fatalf("PageSessions(after delete) = %#v, want only foreign session %q", page, foreign.ID)
		}
		for table, want := range map[string]int{
			"permission_log": 0,
			"token_stats":    0,
		} {
			var got int
			query := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE session_id = ?", table)
			if err := globalDB.db.QueryRowContext(ctx, query, info.ID).Scan(&got); err != nil {
				t.Fatalf("Count deleted %s rows error = %v", table, err)
			}
			if got != want {
				t.Fatalf("%s rows for deleted session = %d, want %d", table, got, want)
			}
			if err := globalDB.db.QueryRowContext(ctx, query, foreign.ID).Scan(&got); err != nil {
				t.Fatalf("Count preserved %s rows error = %v", table, err)
			}
			if got != 1 {
				t.Fatalf("%s rows for foreign session = %d, want 1", table, got)
			}
		}
		if err := globalDB.DeleteSession(ctx, info.ID); !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("DeleteSession(missing) error = %v, want ErrSessionNotFound", err)
		}
	})
}

// Invariant: a stopped session needs storage conversion until its final result for that format is
// recorded, and the record goes with its session. Owner: session catalog.
func TestSessionStorageConversionCatalog(t *testing.T) {
	t.Parallel()

	t.Run("Should list a stopped session until its result is recorded", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, db, "storage", filepath.Join(t.TempDir(), "storage"))
		at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
		for id, state := range map[string]string{
			"sess-a": globalDBSessionStateStopped, "sess-b": globalDBSessionStateStopped,
			"sess-c": globalDBSessionStateStopped, "sess-live": "active",
		} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, state, at)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", id, err)
			}
		}
		expect := func(step string, format int64, want ...string) {
			t.Helper()
			got, err := db.ListUnconvertedSessions(ctx, format)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("%s: unconverted sessions = %v, %v; want %v", step, got, err, want)
			}
		}
		save := func(id string, format int64, outcome store.SessionStorageOutcome) {
			t.Helper()
			if err := db.RecordSessionStorageConversion(ctx, id, format, outcome); err != nil {
				t.Fatalf("RecordSessionStorageConversion(%q) error = %v", id, err)
			}
		}
		expect("new catalog", 1, "sess-a", "sess-b", "sess-c")
		save("sess-a", 1, store.SessionStorageConverted)
		save("sess-b", 1, store.SessionStorageFailed)
		expect("recorded results", 1, "sess-c")
		expect("later format", 2, "sess-a", "sess-b", "sess-c")
		save("sess-a", 2, store.SessionStorageConverted)
		expect("later result", 2, "sess-b", "sess-c")

		if err := db.DeleteSession(ctx, "sess-a"); err != nil {
			t.Fatalf("DeleteSession() error = %v", err)
		}
		save("sess-a", 2, store.SessionStorageConverted)
		var rows int
		if err := db.db.QueryRowContext(
			ctx,
			`SELECT count(*) FROM session_storage_conversions WHERE session_id = 'sess-a'`,
		).Scan(&rows); err != nil || rows != 0 {
			t.Fatalf("results of a deleted session = %d, %v; want 0", rows, err)
		}
	})
}

// Invariant: a restart finds every session that still waits for a decision, and no other session.
// Owner: session catalog.
func TestSessionsWithOpenInteractions(t *testing.T) {
	t.Parallel()

	t.Run("Should list each session once while one of its interactions has no decision", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, db, "decisions", filepath.Join(t.TempDir(), "decisions"))
		at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
		interactions := map[string][]string{
			"sess-orphaned": {store.PendingInteractionStatusOrphaned},
			"sess-pending":  {store.PendingInteractionStatusPending, store.PendingInteractionStatusPending},
			"sess-resolved": {store.PendingInteractionStatusResolved},
			"sess-silent":   nil,
		}
		for id, statuses := range interactions {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspaceID, globalDBSessionStateStopped, at)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", id, err)
			}
			for index, status := range statuses {
				interactionID := fmt.Sprintf("%s-%d", id, index)
				if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
					InteractionID: interactionID, SessionID: id, Kind: store.PendingInteractionKindPermission,
					ProviderRequestID: interactionID, Payload: store.PendingInteractionPayload{ToolID: "Bash"},
					CreatedAt: at,
				}); err != nil {
					t.Fatalf("CreatePendingInteraction(%q) error = %v", interactionID, err)
				}
				if status == store.PendingInteractionStatusPending {
					continue
				}
				transition := store.PendingInteractionTransition{
					InteractionID: interactionID, Status: status, At: at.Add(time.Minute),
				}
				if status == store.PendingInteractionStatusResolved {
					transition.Resolution, transition.ResolvedBy = "allow", "operator"
				}
				if _, err := db.TransitionPendingInteraction(ctx, transition); err != nil {
					t.Fatalf("TransitionPendingInteraction(%q) error = %v", interactionID, err)
				}
			}
		}
		got, err := db.ListSessionsWithOpenInteractions(ctx)
		if want := []string{"sess-orphaned", "sess-pending"}; err != nil || !slices.Equal(got, want) {
			t.Fatalf("ListSessionsWithOpenInteractions() = %v, %v; want %v", got, err, want)
		}
	})
}

func TestPageSessionsStableKeyset(t *testing.T) {
	t.Parallel()

	// Both recency sorts must cut the same visible population before hydrating payloads.
	t.Run("Should page tied archive rows past hidden move targets without changing signal totals", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "mixed-history", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"archived", "return", "working", "x-prepared", "z-preparing"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, at)
			info.UpdatedAt = at
			if id == "working" {
				info.State = "starting"
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET archived_at = created_at WHERE id = 'archived';
 UPDATE sessions SET later_returned_at = created_at WHERE id = 'return';
 INSERT INTO session_moves(move_id, role, session_id, protocol, phase, phase_entered_at, created_at, updated_at)
 SELECT 'move-' || id, 'target', id, 'fixture',
 CASE id WHEN 'x-prepared' THEN 'prepared' WHEN 'z-preparing' THEN 'preparing' ELSE 'active' END,
 created_at, created_at, updated_at FROM sessions WHERE id IN ('x-prepared','z-preparing','working')`); err != nil {
			t.Fatal(err)
		}
		for _, sortKey := range []string{sessionCatalogSortRecent, sessionListSortActivity} {
			query := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspace, Archive: store.SessionArchiveInclude, Limit: 2, Sort: sortKey,
			}
			for _, want := range [][]string{{"working", "return"}, {"archived"}} {
				page, err := db.PageSessions(ctx, query)
				if err != nil {
					t.Fatal(err)
				}
				ids := sessionIDsForWorkspaceStateIndexTest(page.Sessions)
				if !slices.Equal(ids, want) || page.Total != 3 || page.Working != 1 || page.NeedsYou != 1 {
					t.Fatalf("%s got %v, counts %d/%d/%d, want %v and 3/1/1", sortKey, ids,
						page.Total, page.Working, page.NeedsYou, want)
				}
				last := page.Sessions[len(page.Sessions)-1]
				if (last.ArchivedAt != nil) != (last.ID == "archived") {
					t.Fatalf("%s lost the archive status of %q", sortKey, last.ID)
				}
				query.After = &store.SessionCatalogPosition{
					PrimaryAt: at, SecondaryAt: at, CreatedAt: at, ID: last.ID,
				}
			}
		}
	})

	t.Run(
		"Should page navigator bands before recent history and preserve latest-created selection",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openTestGlobalDB(t)
			workspace := registerWorkspaceForGlobalTests(
				t,
				db,
				"navigator-history",
				filepath.Join(t.TempDir(), "workspace"),
			)
			base := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
			for index := range 110 {
				info := sessionInfoForWorkspaceStateIndexTest(
					fmt.Sprintf("quiet-%03d", index),
					workspace,
					globalDBSessionStateStopped,
					base.Add(time.Duration(index)*time.Minute),
				)
				info.UpdatedAt = base.Add(48 * time.Hour)
				if err := db.RegisterSession(ctx, &(info)); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range []string{"needs-old", "finished-old", "working-a", "working-b"} {
				info := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateActive, base)
				if strings.HasPrefix(id, "working") {
					info.State = "starting"
					info.CreatedAt = base.Add(72 * time.Hour)
				}
				if err := db.RegisterSession(ctx, &(info)); err != nil {
					t.Fatal(err)
				}
				if id == "needs-old" {
					if _, err := db.CreatePendingInteraction(
						ctx,
						store.PendingInteractionCreate{
							InteractionID:     "navigator-pending",
							SessionID:         id,
							Kind:              "clarify",
							ProviderRequestID: "navigator-request",
							CreatedAt:         base,
						},
					); err != nil {
						t.Fatal(err)
					}
				}
				if id == "finished-old" {
					if _, err := db.db.ExecContext(
						ctx,
						"UPDATE sessions SET last_settled_revision=1 WHERE id=?",
						id,
					); err != nil {
						t.Fatal(err)
					}
				}
			}
			query := store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{AllProfiles: true},
				WorkspaceID: workspace,
				Archive:     store.SessionArchiveExclude,
				Limit:       1,
				Sort:        sessionCatalogSortNavigator,
				SkipTotal:   true,
			}
			seen := []string{}
			for {
				page, err := db.PageSessions(ctx, query)
				if err != nil {
					t.Fatal(err)
				}
				if len(page.Sessions) == 0 {
					break
				}
				info := page.Sessions[0]
				seen = append(seen, info.ID)
				band := 3
				switch {
				case info.ID == "needs-old":
					band = 0
				case info.ID == "finished-old":
					band = 1
				case strings.HasPrefix(info.ID, "working"):
					band = 2
				}
				primary := info.UpdatedAt
				if info.AttentionSnapshot().AttentionChangedAt != nil {
					primary = *info.AttentionSnapshot().AttentionChangedAt
				}
				query.After = &store.SessionCatalogPosition{
					NavigatorBand: &band,
					PrimaryAt:     primary,
					SecondaryAt:   info.CreatedAt,
					CreatedAt:     info.CreatedAt,
					ID:            info.ID,
				}
			}
			if len(seen) != 114 ||
				!slices.Equal(seen[:4], []string{"needs-old", "finished-old", "working-a", "working-b"}) {
				t.Fatalf("navigator walk=%#v", seen)
			}
			for index, id := range seen[4:] {
				if id != fmt.Sprintf("quiet-%03d", index) {
					t.Fatalf("rest tie order=%#v", seen[4:])
				}
			}
			query.Sort = sessionCatalogSortCreated
			query.After = nil
			page, err := db.PageSessions(ctx, query)
			if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != "working-b" {
				t.Fatalf("latest-created page=%#v error=%v", page, err)
			}
			info := page.Sessions[0]
			query.After = &store.SessionCatalogPosition{
				PrimaryAt:   info.CreatedAt,
				SecondaryAt: info.CreatedAt,
				CreatedAt:   info.CreatedAt,
				ID:          info.ID,
			}
			page, err = db.PageSessions(ctx, query)
			if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != "working-a" {
				t.Fatalf("created tie cursor page=%#v error=%v", page, err)
			}
			order, err := sessionCatalogOrderClause(store.SessionCatalogPageQuery{Sort: sessionCatalogSortNavigator})
			if err != nil {
				t.Fatal(err)
			}
			plan := explainQueryPlan(
				t,
				db.db,
				"SELECT id FROM sessions WHERE workspace_id = ? AND archived_at IS NULL"+order+" LIMIT 1",
				workspace,
			)
			if !strings.Contains(plan, "catalog_navigator") || strings.Contains(plan, "TEMP B-TREE") {
				t.Fatalf("navigator index plan=%s", plan)
			}
		},
	)

	t.Run("Should filter attention in one bounded count-free durable page", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"catalog-load",
			filepath.Join(t.TempDir(), "catalog-load"),
		)
		base := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
		for index := range 305 {
			info := sessionInfoForWorkspaceStateIndexTest(
				fmt.Sprintf("catalog-%03d", index),
				workspaceID,
				globalDBSessionStateStopped,
				base,
			)
			if index < 5 {
				info.State = globalDBSessionStateActive
				info.Attention = &store.SessionAttention{PendingClarifyCount: 1}
			}
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession error=%v", err)
			}
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			"UPDATE sessions SET pending_clarify_count = 1 WHERE id < 'catalog-005'",
		); err != nil {
			t.Fatalf("seed pending attention error=%v", err)
		}

		query := store.SessionCatalogPageQuery{
			ReadScope:     store.ReadScope{AllProfiles: true},
			Archive:       store.SessionArchiveExclude,
			AttentionOnly: true,
			Sort:          sessionCatalogSortAttention,
			Limit:         3,
			SkipTotal:     true,
		}
		page, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions error=%v", err)
		}
		if len(page.Sessions) != 3 || page.Total != 0 {
			t.Fatalf("count-free page=%#v", page)
		}
		for _, info := range page.Sessions {
			if info.AttentionSnapshot().PendingClarifyCount != 1 {
				t.Fatalf("unexpected quiet row=%s", info.ID)
			}
		}
		query.SkipTotal = false
		counted, err := globalDB.PageSessions(ctx, query)
		if err != nil || counted.Total != 5 {
			t.Fatalf("counted page=%#v error=%v", counted, err)
		}
		// Facets are exact metadata, independent of selected badge/text and rich JSON.
		if _, err := globalDB.db.ExecContext(
			ctx,
			"UPDATE sessions SET acp_options_json = '{}' WHERE id = 'catalog-304'",
		); err != nil {
			t.Fatal(err)
		}
		query.Badges = []string{"idle"}
		query.Search = "not a visible title"
		facets, err := globalDB.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 305 || facets.Facets.NeedsYou != 5 || len(facets.ByWorkspace) != 1 ||
			facets.ByWorkspace[0].WorkspaceID != workspaceID {
			t.Fatalf("facets=%#v error=%v", facets, err)
		}
		query.ExcludeIDs = []string{"catalog-000"}
		facets, err = globalDB.SessionCatalogFacets(ctx, query)
		if err != nil || facets.Facets.All != 304 || facets.Facets.NeedsYou != 4 {
			t.Fatalf("overlay-excluded facets=%#v error=%v", facets, err)
		}

		order, err := sessionCatalogOrderClause(query)
		if err != nil {
			t.Fatal(err)
		}
		plan := explainQueryPlan(t, globalDB.db, "SELECT id FROM sessions WHERE archived_at IS NULL"+order+" LIMIT 3")
		if !strings.Contains(plan, "idx_sessions_global_catalog_attention") || strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("attention cursor plan=%s", plan)
		}
	})

	t.Run("Should walk matches after an anchor mutation without gaps or duplicates", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-page",
			filepath.Join(t.TempDir(), "workspace-session-page"),
		)
		foreignWorkspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-session-page-foreign",
			filepath.Join(t.TempDir(), "workspace-session-page-foreign"),
		)
		baseAt := time.Date(2026, 7, 10, 14, 0, 0, 0, time.UTC)
		matching := make([]store.SessionInfo, 0, 5)
		for index := range 5 {
			info := sessionInfoForWorkspaceStateIndexTest(
				fmt.Sprintf("sess-match-%d", index),
				workspaceID,
				globalDBSessionStateActive,
				baseAt,
			)
			info.Name = fmt.Sprintf("Match %d", index)
			info.UpdatedAt = baseAt.Add(time.Duration(index) * time.Minute)
			matching = append(matching, info)
		}
		nonMatching := []store.SessionInfo{
			sessionInfoForWorkspaceStateIndexTest(
				"sess-foreign",
				foreignWorkspaceID,
				globalDBSessionStateActive,
				baseAt,
			),
			sessionInfoForWorkspaceStateIndexTest(
				"sess-stopped",
				workspaceID,
				globalDBSessionStateStopped,
				baseAt,
			),
			sessionInfoForWorkspaceStateIndexTest(
				"sess-other-agent",
				workspaceID,
				globalDBSessionStateActive,
				baseAt,
			),
		}
		nonMatching[0].Name = "Match foreign"
		nonMatching[1].Name = "Match stopped"
		nonMatching[2].Name = "Match other agent"
		nonMatching[2].AgentName = "reviewer"
		for _, info := range append(matching, nonMatching...) {
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", info.ID, err)
			}
		}

		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			State:       globalDBSessionStateActive,
			AgentName:   "coder",
			Search:      "MATCH",
			Sort:        "recent",
			Limit:       2,
		}
		first, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions(first) error = %v", err)
		}
		if first.Total != len(matching) || len(first.Sessions) != 2 {
			t.Fatalf(
				"PageSessions(first) = total %d rows %d, want %d/2",
				first.Total,
				len(first.Sessions),
				len(matching),
			)
		}
		anchor := first.Sessions[len(first.Sessions)-1]
		query.After = &store.SessionCatalogPosition{
			PrimaryAt:   anchor.UpdatedAt,
			SecondaryAt: anchor.CreatedAt,
			CreatedAt:   anchor.CreatedAt,
			ID:          anchor.ID,
		}
		if err := globalDB.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID:        anchor.ID,
			State:     anchor.State,
			UpdatedAt: baseAt.Add(24 * time.Hour),
		}); err != nil {
			t.Fatalf("UpdateSessionState(anchor) error = %v", err)
		}

		seen := sessionIDsForWorkspaceStateIndexTest(first.Sessions)
		for {
			page, pageErr := globalDB.PageSessions(ctx, query)
			if pageErr != nil {
				t.Fatalf("PageSessions(next) error = %v", pageErr)
			}
			if page.Total != len(matching) {
				t.Fatalf("PageSessions(next).Total = %d, want %d", page.Total, len(matching))
			}
			if len(page.Sessions) == 0 {
				break
			}
			seen = append(seen, sessionIDsForWorkspaceStateIndexTest(page.Sessions)...)
			last := page.Sessions[len(page.Sessions)-1]
			query.After = &store.SessionCatalogPosition{
				PrimaryAt:   last.UpdatedAt,
				SecondaryAt: last.CreatedAt,
				CreatedAt:   last.CreatedAt,
				ID:          last.ID,
			}
		}
		if len(seen) != len(matching) {
			t.Fatalf("walked session ids = %#v, want %d rows", seen, len(matching))
		}
		seenSet := make(map[string]struct{}, len(seen))
		for _, id := range seen {
			if _, duplicate := seenSet[id]; duplicate {
				t.Fatalf("walked session ids contain duplicate %q: %#v", id, seen)
			}
			seenSet[id] = struct{}{}
		}
	})

	t.Run("Should preserve attention class order through the durable cursor", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"workspace-attention-page",
			filepath.Join(t.TempDir(), "workspace-attention-page"),
		)
		baseAt := time.Date(2026, 8, 15, 22, 0, 0, 0, time.UTC)
		type attentionSeed struct {
			id                     string
			state                  string
			failureKind            store.FailureKind
			liveness               *store.SessionLivenessMeta
			pendingPermissionCount int
			pendingClarifyCount    int
			stopVerificationFailed bool
			lastSettledRevision    int64
			offset                 time.Duration
		}
		seeds := []attentionSeed{
			{id: "sess-stop-unverified", state: "stopping", stopVerificationFailed: true, offset: 0},
			{id: "sess-quiet-newest", state: globalDBSessionStateActive, offset: 7 * time.Minute},
			{
				id:    "sess-prompting-unseen",
				state: globalDBSessionStateActive,
				liveness: &store.SessionLivenessMeta{
					Activity: &store.SessionActivityMeta{TurnID: "turn-active"},
				},
				lastSettledRevision: 1,
				offset:              6 * time.Minute,
			},
			{
				id:    "sess-stalled-unseen",
				state: globalDBSessionStateActive,
				liveness: &store.SessionLivenessMeta{
					StallState:  store.SessionStallStateDetected,
					StallReason: "stalled",
				},
				lastSettledRevision: 1,
				offset:              5 * time.Minute,
			},
			{id: "sess-finished", state: globalDBSessionStateActive, lastSettledRevision: 1, offset: 4 * time.Minute},
			{
				id:                  "sess-needs-input",
				state:               globalDBSessionStateActive,
				pendingClarifyCount: 1,
				offset:              3 * time.Minute,
			},
			{
				id:                     "sess-needs-auth",
				state:                  globalDBSessionStateActive,
				pendingPermissionCount: 1,
				offset:                 2 * time.Minute,
			},
			{
				id:          "sess-failed",
				state:       globalDBSessionStateStopped,
				failureKind: store.FailurePrompt,
				offset:      time.Minute,
			},
		}
		for _, seed := range seeds {
			info := sessionInfoForWorkspaceStateIndexTest(seed.id, workspaceID, seed.state, baseAt)
			info.UpdatedAt = baseAt.Add(seed.offset)
			info.Liveness = seed.liveness
			info.StopVerificationFailed = seed.stopVerificationFailed
			if seed.failureKind != "" {
				info.Failure = &store.SessionFailure{Kind: seed.failureKind}
			}
			if err := globalDB.RegisterSession(ctx, &(info)); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", seed.id, err)
			}
			changedAt := store.FormatTimestamp(baseAt.Add(seed.offset))
			if _, err := globalDB.db.ExecContext(
				ctx,
				`UPDATE sessions SET pending_permission_count = ?, pending_clarify_count = ?,
last_settled_revision = ?, attention_changed_at = ? WHERE id = ?`,
				seed.pendingPermissionCount,
				seed.pendingClarifyCount,
				seed.lastSettledRevision,
				changedAt,
				seed.id,
			); err != nil {
				t.Fatalf("seed attention for %q error = %v", seed.id, err)
			}
		}
		rankRows, err := globalDB.db.QueryContext(
			ctx,
			"SELECT id, "+sessionCatalogAttentionRankExpression+
				" FROM sessions WHERE workspace_id = ? ORDER BY id",
			workspaceID,
		)
		if err != nil {
			t.Fatalf("query durable attention ranks error = %v", err)
		}
		defer func() {
			if closeErr := rankRows.Close(); closeErr != nil {
				t.Errorf("close durable attention rank rows error = %v", closeErr)
			}
		}()
		gotRanks := make(map[string]store.SessionCatalogAttentionRank, len(seeds))
		for rankRows.Next() {
			var id string
			var rank store.SessionCatalogAttentionRank
			if scanErr := rankRows.Scan(&id, &rank); scanErr != nil {
				t.Fatalf("scan durable attention rank error = %v", scanErr)
			}
			gotRanks[id] = rank
		}
		if err := rankRows.Err(); err != nil {
			t.Fatalf("iterate durable attention ranks error = %v", err)
		}
		wantRanks := map[string]store.SessionCatalogAttentionRank{
			"sess-stop-unverified":  store.SessionCatalogAttentionRankNeedsYou,
			"sess-needs-input":      store.SessionCatalogAttentionRankNeedsYou,
			"sess-needs-auth":       store.SessionCatalogAttentionRankNeedsYou,
			"sess-failed":           store.SessionCatalogAttentionRankNeedsYou,
			"sess-finished":         store.SessionCatalogAttentionRankFinished,
			"sess-quiet-newest":     store.SessionCatalogAttentionRankNone,
			"sess-prompting-unseen": store.SessionCatalogAttentionRankNone,
			"sess-stalled-unseen":   store.SessionCatalogAttentionRankNone,
		}
		if !reflect.DeepEqual(gotRanks, wantRanks) {
			t.Fatalf("durable attention ranks = %#v, want %#v", gotRanks, wantRanks)
		}

		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Sort:        sessionCatalogSortAttention,
			Limit:       3,
		}
		facets, err := globalDB.SessionCatalogFacets(ctx, query)
		wantFacets := store.SessionCatalogFacets{All: 8, NeedsYou: 4, Working: 1, Finished: 1, Idle: 1,
			Board: store.SessionBoardCounts{NeedsYou: 4, Working: 2, Done: 2}}
		if err != nil || facets.Facets != wantFacets {
			t.Fatalf("canonical badge facets=%#v error=%v, want %#v", facets, err, wantFacets)
		}
		first, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions(first attention) error = %v", err)
		}
		if got, want := sessionIDsForWorkspaceStateIndexTest(
			first.Sessions,
		), []string{
			"sess-needs-input",
			"sess-needs-auth",
			"sess-failed",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("PageSessions(first attention) ids = %#v, want %#v", got, want)
		}
		anchor := first.Sessions[len(first.Sessions)-1]
		anchorAttention := anchor.AttentionSnapshot()
		query.After = &store.SessionCatalogPosition{
			AttentionRank: store.SessionCatalogAttentionRankNeedsYou,
			PrimaryAt:     *anchorAttention.AttentionChangedAt,
			SecondaryAt:   anchor.UpdatedAt,
			CreatedAt:     anchor.CreatedAt,
			ID:            anchor.ID,
		}
		second, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions(second attention) error = %v", err)
		}
		if got, want := sessionIDsForWorkspaceStateIndexTest(
			second.Sessions,
		), []string{
			"sess-stop-unverified",
			"sess-finished",
			"sess-quiet-newest",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("PageSessions(second attention) ids = %#v, want %#v", got, want)
		}
		if !second.Sessions[0].StopVerificationFailed {
			t.Fatal("catalog page lost durable stop verification failure")
		}
		anchor = second.Sessions[len(second.Sessions)-1]
		anchorAttention = anchor.AttentionSnapshot()
		query.After = &store.SessionCatalogPosition{
			AttentionRank: store.SessionCatalogAttentionRankNone,
			PrimaryAt:     *anchorAttention.AttentionChangedAt,
			SecondaryAt:   anchor.UpdatedAt,
			CreatedAt:     anchor.CreatedAt,
			ID:            anchor.ID,
		}
		third, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions(third attention) error = %v", err)
		}
		if got, want := sessionIDsForWorkspaceStateIndexTest(
			third.Sessions,
		), []string{
			"sess-prompting-unseen",
			"sess-stalled-unseen",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("PageSessions(third attention) ids = %#v, want %#v", got, want)
		}
	})
}

func TestSessionCatalogPagingIndexesFreshDB(t *testing.T) {
	t.Parallel()

	t.Run("Should create both paging indexes on a fresh database", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		assertIndexesPresent(
			t,
			globalDB.db,
			"sessions",
			sessionCatalogRecentIndex,
			sessionCatalogActivityIndex,
		)
	})
}

func TestSessionAttentionSeenFenceIsMonotonicAndPassiveReadsArePure(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{
		AttentionRevision:   3,
		LastSettledRevision: 3,
		LastSeenRevision:    1,
	})
	beforeRead, err := globalDB.GetSessionAttention(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetSessionAttention(before read) error = %v", err)
	}
	if _, err := globalDB.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		ID:        sessionID,
		Limit:     1,
	}); err != nil {
		t.Fatalf("ListSessions(passive) error = %v", err)
	}
	afterRead, err := globalDB.GetSessionAttention(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetSessionAttention(after read) error = %v", err)
	}
	if afterRead.AttentionRevision != beforeRead.AttentionRevision ||
		afterRead.LastSeenRevision != beforeRead.LastSeenRevision || afterRead.LastSeenAt != nil {
		t.Fatalf("passive read changed attention = %#v, before %#v", afterRead, beforeRead)
	}

	seenAt := time.Date(2026, 8, 15, 18, 5, 0, 0, time.UTC)
	commit, err := globalDB.MarkSessionSeen(ctx, sessionID, seenAt)
	if err != nil {
		t.Fatalf("MarkSessionSeen() error = %v", err)
	}
	if commit.After.AttentionRevision != 4 || commit.After.LastSeenRevision != 4 ||
		commit.After.LastSeenAt == nil || !commit.After.LastSeenAt.Equal(seenAt) || commit.After.Unseen() {
		t.Fatalf("MarkSessionSeen() after = %#v, want advanced seen fence", commit.After)
	}
	idempotent, err := globalDB.MarkSessionSeen(ctx, sessionID, seenAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("MarkSessionSeen(idempotent) error = %v", err)
	}
	if idempotent.Outcome != "already-seen" || idempotent.After.AttentionRevision != 4 ||
		idempotent.After.LastSeenRevision != 4 || !idempotent.After.LastSeenAt.Equal(seenAt) {
		t.Fatalf("MarkSessionSeen(idempotent) = %#v, want unchanged fence", idempotent)
	}
}

// Invariant: the early-stop mark is durable attention that the SQL catalog badge, attention
// filter, and attention rank read exactly like session.CanonicalBadge; clearing it restores done.
func TestSessionAttentionEndedEarlyMarkDrivesDurableCatalog(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{
		AttentionRevision: 2, LastSettledRevision: 2, LastSeenRevision: 1,
	})
	page := func(query store.SessionCatalogPageQuery) []string {
		t.Helper()
		query.ReadScope = store.ReadScope{ProfileID: store.DefaultProfileID}
		query.Limit = 10
		if query.Sort == "" {
			query.Sort = sessionCatalogSortRecent
		}
		result, err := globalDB.PageSessions(ctx, query)
		if err != nil {
			t.Fatalf("PageSessions(%#v) error = %v", query, err)
		}
		ids := make([]string, 0, len(result.Sessions))
		for _, session := range result.Sessions {
			ids = append(ids, session.ID)
		}
		return ids
	}

	commit, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, "turn-early")
	if err != nil {
		t.Fatalf("MarkSessionEndedEarly() error = %v", err)
	}
	if commit.Before.EndedEarlyTurnID != "" || commit.After.EndedEarlyTurnID != "turn-early" ||
		commit.After.AttentionRevision != commit.Before.AttentionRevision {
		t.Fatalf("MarkSessionEndedEarly() commit = %#v, want the mark without a revision bump", commit)
	}
	listed, err := globalDB.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, ID: sessionID, Limit: 1,
	})
	if err != nil || len(listed) != 1 || listed[0].AttentionSnapshot().EndedEarlyTurnID != "turn-early" {
		t.Fatalf("ListSessions() = %#v, %v; want the durable early-stop mark", listed, err)
	}
	if got := page(
		store.SessionCatalogPageQuery{Badges: []string{"needs-attention"}},
	); !slices.Equal(
		got,
		[]string{sessionID},
	) {
		t.Fatalf("needs-attention page = %#v, want the early-stopped session", got)
	}
	if got := page(
		store.SessionCatalogPageQuery{AttentionOnly: true, Sort: sessionCatalogSortAttention},
	); !slices.Equal(
		got,
		[]string{sessionID},
	) {
		t.Fatalf("attention page = %#v, want the early-stopped session", got)
	}

	if _, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, ""); err != nil {
		t.Fatalf("MarkSessionEndedEarly(clear) error = %v", err)
	}
	if got := page(store.SessionCatalogPageQuery{Badges: []string{"needs-attention"}}); len(got) != 0 {
		t.Fatalf("needs-attention page after clear = %#v, want none", got)
	}
	if got := page(store.SessionCatalogPageQuery{Badges: []string{"done"}}); !slices.Equal(got, []string{sessionID}) {
		t.Fatalf("done page after clear = %#v, want the unseen settled session", got)
	}

	// A look at the session settles a failed turn, also when its result was already seen. An early stop stays.
	failedMark := store.FailedTurnMark("turn-failed")
	for _, tc := range []struct{ mark, want string }{
		{mark: failedMark}, {mark: failedMark}, {mark: "turn-early", want: "turn-early"},
	} {
		if _, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, tc.mark); err != nil {
			t.Fatalf("MarkSessionEndedEarly(%q) error = %v", tc.mark, err)
		}
		if got := page(
			store.SessionCatalogPageQuery{Badges: []string{"needs-attention"}},
		); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("needs-attention page with mark %q = %#v, want the session", tc.mark, got)
		}
		seen, err := globalDB.MarkSessionSeen(ctx, sessionID, time.Now())
		if err != nil {
			t.Fatalf("MarkSessionSeen() with mark %q error = %v", tc.mark, err)
		}
		if seen.After.EndedEarlyTurnID != tc.want || seen.After.Unseen() {
			t.Fatalf("MarkSessionSeen() with mark %q = %#v, want mark %q", tc.mark, seen.After, tc.want)
		}
	}
}

func TestSessionAttentionDismissClearsSeenSourcesUntilTheNextOccurrence(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	scope := store.ReadScope{ProfileID: store.DefaultProfileID}
	badgePage := func(badge string) []string {
		t.Helper()
		result, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: scope, Badges: []string{badge}, Sort: sessionCatalogSortRecent, Limit: 10,
		})
		if err != nil {
			t.Fatalf("PageSessions(%s) error = %v", badge, err)
		}
		return sessionIDsForWorkspaceStateIndexTest(result.Sessions)
	}
	needsYou := func() []string {
		t.Helper()
		result, err := globalDB.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: scope, AttentionOnly: true, Sort: sessionCatalogSortAttention, Limit: 10,
		})
		if err != nil {
			t.Fatalf("PageSessions(attention) error = %v", err)
		}
		return sessionIDsForWorkspaceStateIndexTest(result.Sessions)
	}
	fence := func() store.SessionAttentionFence {
		t.Helper()
		attention, err := globalDB.GetSessionAttention(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetSessionAttention() error = %v", err)
		}
		return attention.Fence()
	}
	dismiss := func(wantOutcome string) store.SessionAttentionCommit {
		t.Helper()
		commit, err := globalDB.DismissSessionAttention(ctx, sessionID, fence(), time.Time{})
		if err != nil || commit.Outcome != wantOutcome {
			t.Fatalf("DismissSessionAttention() = %#v, %v, want outcome %q", commit, err, wantOutcome)
		}
		return commit
	}
	stopWithFailure := func(summary string) {
		t.Helper()
		if err := globalDB.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID: sessionID, State: globalDBSessionStateStopped, FailureSet: true,
			Failure:   &store.SessionFailure{Kind: store.FailureProcess, Summary: summary},
			UpdatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("UpdateSessionState(stop failed) error = %v", err)
		}
	}

	t.Run("Should clear an early stop and raise the next one again", func(t *testing.T) {
		if _, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, "turn-early"); err != nil {
			t.Fatalf("MarkSessionEndedEarly() error = %v", err)
		}
		if got := needsYou(); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("needs-you before dismiss = %#v, want the early-stopped session", got)
		}
		// A newer early stop after the operator looked keeps Needs you.
		seen := fence()
		if _, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, "turn-newer"); err != nil {
			t.Fatalf("MarkSessionEndedEarly(newer) error = %v", err)
		}
		if _, err := globalDB.DismissSessionAttention(ctx, sessionID, seen, time.Time{}); !errors.Is(
			err, store.ErrSessionAttentionChanged,
		) {
			t.Fatalf("DismissSessionAttention(stale fence) error = %v, want ErrSessionAttentionChanged", err)
		}
		if got := needsYou(); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("needs-you after a stale dismiss = %#v, want the newer early stop kept", got)
		}
		commit := dismiss("dismissed")
		if commit.After.EndedEarlyTurnID != "" || commit.After.AttentionRevision != commit.Before.AttentionRevision+1 {
			t.Fatalf("dismiss commit = %#v, want the mark cleared with one revision bump", commit)
		}
		if got := needsYou(); len(got) != 0 {
			t.Fatalf("needs-you after dismiss = %#v, want none", got)
		}
		dismiss("unchanged")
		if _, err := globalDB.MarkSessionEndedEarly(ctx, sessionID, "turn-later"); err != nil {
			t.Fatalf("MarkSessionEndedEarly(next) error = %v", err)
		}
		if got := needsYou(); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("needs-you after the next early stop = %#v, want the session again", got)
		}
		dismiss("dismissed")
	})

	t.Run("Should keep a seen failure stopped until the session fails again", func(t *testing.T) {
		stopWithFailure("agent exited")
		if got := badgePage("failed"); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("failed page = %#v, want the failed session", got)
		}
		// A same-kind failure replacing the one the operator saw keeps Needs you.
		seen := fence()
		stopWithFailure("agent exited while recovering")
		if _, err := globalDB.DismissSessionAttention(ctx, sessionID, seen, time.Time{}); !errors.Is(
			err, store.ErrSessionAttentionChanged,
		) {
			t.Fatalf("DismissSessionAttention(replaced failure) error = %v, want ErrSessionAttentionChanged", err)
		}
		if got := badgePage("failed"); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("failed page after a stale dismiss = %#v, want the replacing failure kept", got)
		}
		dismiss("dismissed")
		if got := badgePage("stopped"); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("stopped page after dismiss = %#v, want the seen failure", got)
		}
		if got := needsYou(); len(got) != 0 {
			t.Fatalf("needs-you after dismiss = %#v, want none", got)
		}
		facets, err := globalDB.SessionCatalogFacets(ctx, store.SessionCatalogPageQuery{ReadScope: scope, Limit: 10})
		if err != nil || facets.Facets.NeedsYou != 0 {
			t.Fatalf("SessionCatalogFacets() needs_you = %d, %v, want 0", facets.Facets.NeedsYou, err)
		}
		listed, err := globalDB.ListSessions(ctx, store.SessionListQuery{ReadScope: scope, ID: sessionID, Limit: 1})
		if err != nil || len(listed) != 1 || listed[0].AttentionSnapshot().FailureSeenAt == nil {
			t.Fatalf("ListSessions() = %#v, %v, want the durable failure-seen mark", listed, err)
		}
		stopWithFailure("agent exited again")
		if got := badgePage("failed"); !slices.Equal(got, []string{sessionID}) {
			t.Fatalf("failed page after a new failure = %#v, want the session raised again", got)
		}
	})
}

func TestSessionAttentionLifecycleUpdateBumpsOrderingFenceAtomically(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{AttentionRevision: 7})
	changedAt := time.Date(2026, 8, 15, 18, 6, 0, 0, time.UTC)
	if err := globalDB.UpdateSessionState(ctx, store.SessionStateUpdate{
		ID: sessionID, State: globalDBSessionStateStopped,
		AttentionTransition: true, UpdatedAt: changedAt,
	}); err != nil {
		t.Fatalf("UpdateSessionState(attention edge) error = %v", err)
	}
	attention, err := globalDB.GetSessionAttention(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetSessionAttention() error = %v", err)
	}
	if attention.AttentionRevision != 8 || attention.AttentionChangedAt == nil ||
		!attention.AttentionChangedAt.Equal(changedAt) {
		t.Fatalf("attention after lifecycle edge = %#v, want revision 8 at %v", attention, changedAt)
	}
}

func TestPendingInteractionCanonicalTransactionRedactsAndRollsBackTogether(t *testing.T) {
	t.Run("Should store a full questionnaire with twenty maximally escaped answers", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		sid := registerAttentionSession(t, db, store.SessionAttention{})
		now := time.Now().UTC()
		detail := strings.Repeat("d", 1024)
		text := strings.Repeat("<", 4000)
		var payload store.PendingInteractionPayload
		var answer store.PendingClarifyAnswer
		for range 20 {
			payload.Questions = append(payload.Questions, store.PendingClarifyItem{
				Question: "What should we export?", Description: detail,
				Choices:            []string{"One", "Two", "Three", "Four"},
				ChoiceDescriptions: []string{detail, detail, detail, detail},
			})
			answer.Answers = append(answer.Answers, store.PendingClarifyItemAnswer{Text: text})
		}
		if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: "form", SessionID: sid, ProviderRequestID: "full",
			Kind: store.PendingInteractionKindClarify, Payload: payload, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		commit, err := db.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: "form", Status: store.PendingInteractionStatusResolved, Resolution: "Answered",
			Answer: &answer, ResolvedBy: "operator", At: now.Add(time.Second),
		})
		if err != nil || commit.Interaction == nil || commit.Interaction.Payload.Answer == nil {
			t.Fatalf("missing stored answers: %v", err)
		}
		got := commit.Interaction.Payload.Answer.Answers
		if len(got) != 20 {
			t.Fatalf("got %d stored answers, want 20", len(got))
		}
		for i, item := range got {
			if item.Text != text {
				t.Fatalf("answer %d lost text after JSON encoding", i)
			}
		}
	})
	for _, tc := range []struct {
		name, kind, status, answer string
	}{
		{
			name: "Should expire an orphan permission inside the response transaction before enqueueing",
			kind: store.PendingInteractionKindPermission, status: store.PendingInteractionStatusOrphaned, answer: "allow-once",
		},
		{
			name: "Should expire an orphan clarification inside the response transaction before enqueueing",
			kind: store.PendingInteractionKindClarify, status: store.PendingInteractionStatusOrphaned, answer: "Safe",
		},
		{
			name: "Should expire a late clarification inside the response transaction before enqueueing",
			kind: store.PendingInteractionKindClarify, status: store.PendingInteractionStatusPending, answer: "Safe",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertResponseTransactionExpiresInteraction(t, tc.kind, tc.status, tc.answer)
		})
	}
	t.Run("Should scope permission occurrence lookup without decoding retained payloads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		sessionID := registerAttentionSession(t, db, store.SessionAttention{})
		at := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
		if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: "occurrence", SessionID: sessionID, Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "request", TurnID: "turn", CreatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		for _, status := range []string{
			store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned,
			store.PendingInteractionStatusResolved,
		} {
			if status != store.PendingInteractionStatusPending {
				transition := store.PendingInteractionTransition{
					InteractionID: "occurrence", Status: status, At: at.Add(time.Second),
				}
				if status == store.PendingInteractionStatusResolved {
					transition.Resolution, transition.ResolvedBy = "allow_once", "operator"
				}
				if _, err := db.TransitionPendingInteraction(ctx, transition); err != nil {
					t.Fatal(err)
				}
			}
			for _, query := range []struct {
				sessionID, requestID, turnID string
				createdAt                    time.Time
				want                         bool
			}{
				{sessionID, "request", "turn", at, true},
				{sessionID, "request", "turn", at.Add(time.Second), status != store.PendingInteractionStatusResolved},
				{sessionID, "other-request", "turn", at, false},
				{sessionID, "request", "other-turn", at, false},
				{"other-session", "request", "turn", at, false},
			} {
				exists, err := db.HasPermissionOccurrence(
					ctx,
					query.sessionID,
					query.requestID,
					query.turnID,
					query.createdAt,
				)
				if err != nil || exists != query.want {
					t.Fatalf("lookup %#v at status %s = %t, %v", query, status, exists, err)
				}
			}
		}
		// Valid JSON with an incompatible shape must not be decoded by this existence lookup.
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE session_pending_interactions SET payload_json = '[]' WHERE interaction_id = 'occurrence'",
		); err != nil {
			t.Fatal(err)
		}
		if exists, err := db.HasPermissionOccurrence(ctx, sessionID, "request", "turn", at); err != nil || !exists {
			t.Fatalf("lookup with retained payload = %t, %v", exists, err)
		}
	})
	for _, kind := range []string{store.PendingInteractionKindPermission, store.PendingInteractionKindClarify} {
		for _, actor := range []string{"operator", "operator:control", "agent:child", "policy", "timeout"} {
			t.Run("Should count only operator engagement for "+kind+" by "+actor, func(t *testing.T) {
				t.Parallel()
				ctx := t.Context()
				db := openTestGlobalDB(t)
				workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "engagement", "sess-engagement")
				instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
					ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
					PermissionCeiling: "{}", CreatedByKind: "human",
				}, main, 10)
				if err != nil {
					t.Fatal(err)
				}
				at := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
				if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
					InteractionID: "interaction", SessionID: main, Kind: kind, ProviderRequestID: "request",
					TurnID: "turn", Title: "Continue?", CreatedAt: at,
				}); err != nil {
					t.Fatal(err)
				}
				transition := store.PendingInteractionTransition{
					InteractionID: "interaction", Status: store.PendingInteractionStatusResolved,
					Resolution: "allow_once", ResolvedBy: actor, At: at.Add(time.Second),
				}
				for attempt := range 2 {
					if _, err := db.DB().ExecContext(ctx,
						"UPDATE agent_instance_wake_state SET unattended_turns=50 WHERE instance_id=?", instance.ID,
					); err != nil {
						t.Fatal(err)
					}
					if _, err := db.TransitionPendingInteraction(ctx, transition); err != nil {
						t.Fatal(err)
					}
					want := int64(50)
					if attempt == 0 && strings.HasPrefix(actor, "operator") {
						want = 0
					}
					var turns int64
					if err := db.DB().QueryRowContext(ctx,
						"SELECT unattended_turns FROM agent_instance_wake_state WHERE instance_id=?", instance.ID,
					).Scan(&turns); err != nil || turns != want {
						t.Fatalf("attempt %d turns = %d, want %d; error = %v", attempt, turns, want, err)
					}
				}
			})
		}
	}
	t.Parallel()

	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	createdAt := time.Date(2026, 8, 15, 18, 7, 0, 0, time.UTC)
	if _, err := globalDB.db.ExecContext(ctx, `CREATE TRIGGER fail_attention_projection
BEFORE UPDATE OF pending_clarify_count ON sessions
BEGIN SELECT RAISE(ABORT, 'injected attention projection failure'); END`); err != nil {
		t.Fatalf("create failure trigger error = %v", err)
	}
	_, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-rollback", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "clarify-rollback",
		Title: "rollback", CreatedAt: createdAt,
	})
	if err == nil {
		t.Fatal("CreatePendingInteraction(injected failure) error = nil")
	}
	if _, err := globalDB.db.ExecContext(ctx, `DROP TRIGGER fail_attention_projection`); err != nil {
		t.Fatalf("drop failure trigger error = %v", err)
	}
	assertPendingInteractionRowCount(t, globalDB.db, sessionID, 0)
	attention, err := globalDB.GetSessionAttention(ctx, sessionID)
	if err != nil {
		t.Fatalf("GetSessionAttention(after rollback) error = %v", err)
	}
	if attention.PendingClarifyCount != 0 || attention.AttentionRevision != 0 ||
		attention.AttentionChangedAt != nil {
		t.Fatalf("attention after rollback = %#v, want zero projection", attention)
	}

	const secret = "compozy_claim_PENDING_SECRET_123"
	commit, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-redacted", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "clarify-redacted",
		TurnID: "turn-1", Title: strings.Repeat("title ", 50) + secret,
		Payload:   store.PendingInteractionPayload{Choices: []string{strings.Repeat("choice ", 30) + secret}},
		CreatedAt: createdAt.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("CreatePendingInteraction(redacted) error = %v", err)
	}
	if commit.After.PendingClarifyCount != 1 || commit.After.AttentionRevision != 1 ||
		commit.After.AttentionChangedAt == nil {
		t.Fatalf("CreatePendingInteraction() commit = %#v, want coupled projection", commit)
	}
	listed, err := globalDB.ListPendingInteractions(ctx, sessionID, nil)
	if err != nil {
		t.Fatalf("ListPendingInteractions() error = %v", err)
	}
	if len(listed) != 1 || strings.Contains(listed[0].Title, secret) ||
		len(listed[0].Title) > store.PendingInteractionTitleMaxBytes || len(listed[0].Payload.Choices) != 1 ||
		strings.Contains(listed[0].Payload.Choices[0], secret) ||
		len(listed[0].Payload.Choices[0]) > store.PendingInteractionChoiceMaxBytes {
		t.Fatalf("listed interaction = %#v, want bounded redacted content", listed)
	}
	resolved, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-redacted",
		Status:        store.PendingInteractionStatusResolved,
		Resolution:    strings.Repeat("resolution ", 40) + secret,
		ResolvedBy:    "operator:test",
		At:            createdAt.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("TransitionPendingInteraction(resolved) error = %v", err)
	}
	if resolved.After.PendingClarifyCount != 0 || resolved.After.AttentionRevision != 2 ||
		resolved.Interaction == nil || strings.Contains(resolved.Interaction.Resolution, secret) ||
		len(resolved.Interaction.Resolution) > store.PendingInteractionResolutionMaxBytes {
		t.Fatalf("resolved interaction commit = %#v, want bounded redacted resolution", resolved)
	}

	for index, requestID := range []string{"permission-concurrent-a", "permission-concurrent-b"} {
		if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: "int-" + requestID, SessionID: sessionID,
			Kind: store.PendingInteractionKindPermission, ProviderRequestID: requestID,
			Title: "Approve concurrent request", CreatedAt: createdAt.Add(time.Duration(index+3) * time.Second),
		}); err != nil {
			t.Fatalf("CreatePendingInteraction(%s) error = %v", requestID, err)
		}
	}
	concurrentAttention, err := globalDB.GetSessionAttention(ctx, sessionID)
	if err != nil || concurrentAttention.PendingPermissionCount != 2 {
		t.Fatalf("attention with concurrent permissions = %#v, %v, want count 2", concurrentAttention, err)
	}
	if _, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-permission-concurrent-a",
		Status:        store.PendingInteractionStatusResolved,
		Resolution:    "allow-once",
		ResolvedBy:    "operator:test",
		At:            createdAt.Add(6 * time.Second),
	}); err != nil {
		t.Fatalf("TransitionPendingInteraction(concurrent first) error = %v", err)
	}
	actionable, err := globalDB.ListPendingInteractions(ctx, sessionID, nil)
	if err != nil {
		t.Fatalf("ListPendingInteractions(concurrent remaining) error = %v", err)
	}
	if len(actionable) != 1 || actionable[0].InteractionID != "int-permission-concurrent-b" {
		t.Fatalf("actionable concurrent interactions = %#v, want only request b", actionable)
	}
}

func assertResponseTransactionExpiresInteraction(t *testing.T, kind, status, answer string) {
	t.Helper()

	ctx := t.Context()
	db := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, db, store.SessionAttention{})
	at := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	expires := at.Add(time.Second)
	db.now = func() time.Time { return expires }
	if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "deadline", SessionID: sessionID, Kind: kind,
		ProviderRequestID: "request", CreatedAt: at, ExpiresAt: new(expires),
	}); err != nil {
		t.Fatal(err)
	}
	if status == store.PendingInteractionStatusOrphaned {
		if _, err := db.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: "deadline", Status: status, At: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := db.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "deadline", Status: store.PendingInteractionStatusResolved,
		Resolution: answer, ResolvedBy: "operator", At: at,
		ContinuationInput: &store.SessionInputQueueInsert{
			ID: "answer", SessionID: sessionID, Mode: store.SessionInputQueueModeQueue,
			Text: answer, QueueCap: 1, Now: at,
		},
	})
	if err != nil || commit.Interaction == nil ||
		commit.Interaction.Status != store.PendingInteractionStatusTimedOut ||
		commit.After.PendingPermissionCount != 0 || commit.After.PendingClarifyCount != 0 {
		t.Fatalf("expired response = %#v, %v", commit, err)
	}
	inputs, err := db.ListPendingSessionInputs(ctx, sessionID)
	if err != nil || len(inputs) != 0 {
		t.Fatalf("queued expired response = %#v, %v", inputs, err)
	}
}

func TestInteractionResolutionCouplesQueueAndIsIdempotent(t *testing.T) {
	t.Parallel()

	t.Run("Should queue an orphaned permission answer once", func(t *testing.T) {
		t.Parallel()
		assertInteractionResolutionQueuesOnce(t, store.PendingInteractionKindPermission, true)
	})
	t.Run("Should queue a clarification answer after its turn once", func(t *testing.T) {
		t.Parallel()
		assertInteractionResolutionQueuesOnce(t, store.PendingInteractionKindClarify, false)
	})
	t.Run("Should persist the winning answer set with the resolution", func(t *testing.T) {
		t.Parallel()
		assertPendingInteractionPersistsWinningAnswer(t)
	})
	t.Run("Should redact a secret in the winning answer before it reaches the payload", func(t *testing.T) {
		t.Parallel()
		assertPendingInteractionRedactsTheWinningAnswer(t)
	})
	t.Run("Should commit a long winning answer inside the payload limit", func(t *testing.T) {
		t.Parallel()
		assertPendingInteractionCommitsALongWinningAnswer(t)
	})
	t.Run("Should commit the answer of a question that fills the payload limit", func(t *testing.T) {
		t.Parallel()
		assertPendingInteractionCommitsAnAnswerOfANearLimitQuestion(t)
	})
	t.Run("Should accept a question with eight escapable choice labels", func(t *testing.T) {
		t.Parallel()
		assertPendingInteractionAcceptsEscapableChoiceLabels(t)
	})
}

// assertPendingInteractionCommitsAnAnswerOfANearLimitQuestion proves a question
// whose payload already fills the durable limit keeps its answer. The payload
// write rejects an encoded payload above the limit, so a question accepted
// without room for its answer loses the operator's answer at commit time.
func assertPendingInteractionCommitsAnAnswerOfANearLimitQuestion(t *testing.T) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 9, 0, 0, time.UTC)
	choices := make([]string, 0, 8)
	for range 8 {
		choices = append(choices, strings.Repeat("c", 505))
	}
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-near-limit", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-near-limit",
		Title: "Which checks?", CreatedAt: now,
		Payload: store.PendingInteractionPayload{
			Choices:  choices,
			Multiple: true,
		},
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	commit, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-near-limit", Status: store.PendingInteractionStatusResolved,
		Resolution: "c", ResolvedBy: "operator:test", At: now.Add(time.Second),
		AnswerIndices: []int{0, 1, 2, 3, 4, 5, 6, 7}, AnswerText: strings.Repeat("a", 5000),
	})
	if err != nil {
		t.Fatalf("TransitionPendingInteraction(resolved) error = %v, want the answer committed", err)
	}
	if commit.Interaction == nil || commit.Interaction.Status != store.PendingInteractionStatusResolved {
		t.Fatalf("commit = %#v, want the resolved interaction", commit)
	}
	listed, err := globalDB.ListPendingInteractions(
		ctx,
		sessionID,
		[]string{store.PendingInteractionStatusResolved},
	)
	if err != nil {
		t.Fatalf("ListPendingInteractions() error = %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed interactions = %d, want 1", len(listed))
	}
	if len(listed[0].Payload.AnswerIndices) != 8 {
		t.Fatalf("stored answer indices = %#v, want the winning set", listed[0].Payload.AnswerIndices)
	}
	if listed[0].Payload.AnswerText == "" {
		t.Fatal("stored answer companion is empty, want the accepted text")
	}
}

// assertPendingInteractionAcceptsEscapableChoiceLabels proves a question with
// eight escapable choice labels reaches the operator. The durable budget is an
// encoded budget, so a label whose characters expand when the encoder escapes
// them must not push the question past the limit.
func assertPendingInteractionAcceptsEscapableChoiceLabels(t *testing.T) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 9, 0, 0, time.UTC)
	choices := make([]string, 0, 8)
	for range 8 {
		choices = append(choices, strings.Repeat("<", store.PendingInteractionChoiceMaxBytes))
	}
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-escaped", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-escaped",
		Title: "Which checks?", CreatedAt: now,
		Payload: store.PendingInteractionPayload{
			Choices:  choices,
			Multiple: true,
		},
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v, want the question accepted", err)
	}
	listed, err := globalDB.ListPendingInteractions(ctx, sessionID, nil)
	if err != nil {
		t.Fatalf("ListPendingInteractions() error = %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed interactions = %d, want 1", len(listed))
	}
	if len(listed[0].Payload.Choices) != len(choices) {
		t.Fatalf(
			"stored choices = %d, want the %d the operator sees",
			len(listed[0].Payload.Choices),
			len(choices),
		)
	}
}

// assertPendingInteractionRedactsTheWinningAnswer proves a credential typed
// into a clarification answer never lands in the database in plain text. The
// create path redacts its content before persistence, so the resolve path has
// to meet the same contract.
func assertPendingInteractionRedactsTheWinningAnswer(t *testing.T) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 9, 0, 0, time.UTC)
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-secret", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-secret",
		Title: "Which checks?", CreatedAt: now,
		Payload: store.PendingInteractionPayload{
			Choices:  []string{"Lint", "Unit"},
			Multiple: true,
		},
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	if _, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-secret", Status: store.PendingInteractionStatusResolved,
		Resolution: "Lint", ResolvedBy: "operator:test", At: now.Add(time.Second),
		AnswerIndices: []int{0}, AnswerText: "token=super-secret-value",
	}); err != nil {
		t.Fatalf("TransitionPendingInteraction(resolved) error = %v", err)
	}
	var payloadJSON string
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT payload_json FROM session_pending_interactions WHERE interaction_id = ?`,
		"int-secret",
	).Scan(&payloadJSON); err != nil {
		t.Fatalf("read payload_json error = %v", err)
	}
	if strings.Contains(payloadJSON, "super-secret-value") {
		t.Fatalf("stored payload = %q, want the secret redacted", payloadJSON)
	}
}

// assertPendingInteractionCommitsALongWinningAnswer proves a long free-text
// answer still commits. The payload write rejects an encoded payload above its
// limit, so the answer has to be bounded before the write instead of failing
// the commit and leaving the operator's answer undelivered.
func assertPendingInteractionCommitsALongWinningAnswer(t *testing.T) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 9, 0, 0, time.UTC)
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-long", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-long",
		Title: "Which checks?", CreatedAt: now,
		Payload: store.PendingInteractionPayload{
			Choices:  []string{"Lint", "Unit"},
			Multiple: true,
		},
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	long := strings.Repeat("a", 5000)
	commit, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-long", Status: store.PendingInteractionStatusResolved,
		Resolution: "Lint", ResolvedBy: "operator:test", At: now.Add(time.Second),
		AnswerIndices: []int{0}, AnswerText: long,
	})
	if err != nil {
		t.Fatalf("TransitionPendingInteraction(resolved) error = %v, want the long answer committed", err)
	}
	if commit.Interaction == nil || commit.Interaction.Status != store.PendingInteractionStatusResolved {
		t.Fatalf("commit = %#v, want the resolved interaction", commit)
	}
	listed, err := globalDB.ListPendingInteractions(
		ctx,
		sessionID,
		[]string{store.PendingInteractionStatusResolved},
	)
	if err != nil {
		t.Fatalf("ListPendingInteractions() error = %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed interactions = %d, want 1", len(listed))
	}
	if listed[0].Payload.AnswerText == "" {
		t.Fatal("stored answer companion is empty, want the accepted text")
	}
}

// assertPendingInteractionPersistsWinningAnswer proves the winning answer's
// structured set survives the durable payload. The resolution stays display
// text; the indices and the companion note are what a competing answer reads
// back, so they must round-trip through the stored payload.
func assertPendingInteractionPersistsWinningAnswer(t *testing.T) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 9, 0, 0, time.UTC)
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-winner", SessionID: sessionID,
		Kind: store.PendingInteractionKindClarify, ProviderRequestID: "request-winner",
		Title: "Which checks?", CreatedAt: now,
		Payload: store.PendingInteractionPayload{
			Choices:  []string{"Lint", "Unit", "E2E"},
			Multiple: true,
		},
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	if _, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
		InteractionID: "int-winner", Status: store.PendingInteractionStatusResolved,
		Resolution: "E2E, Lint", ResolvedBy: "operator:test", At: now.Add(time.Second),
		AnswerIndices: []int{2, 0}, AnswerText: "and the docs",
	}); err != nil {
		t.Fatalf("TransitionPendingInteraction(resolved) error = %v", err)
	}
	listed, err := globalDB.ListPendingInteractions(
		ctx,
		sessionID,
		[]string{store.PendingInteractionStatusResolved},
	)
	if err != nil {
		t.Fatalf("ListPendingInteractions() error = %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed interactions = %d, want 1", len(listed))
	}
	payload := listed[0].Payload
	if !slices.Equal(payload.AnswerIndices, []int{2, 0}) {
		t.Fatalf("stored answer indices = %#v, want the winning set", payload.AnswerIndices)
	}
	if payload.AnswerText != "and the docs" {
		t.Fatalf("stored answer text = %q, want the companion note", payload.AnswerText)
	}
	if !payload.Multiple {
		t.Fatalf("stored payload = %#v, want the multiple flag preserved", payload)
	}
	if !slices.Equal(payload.Choices, []string{"Lint", "Unit", "E2E"}) {
		t.Fatalf("stored choices = %#v, want the question's choices preserved", payload.Choices)
	}
}

func assertInteractionResolutionQueuesOnce(t *testing.T, kind string, orphaned bool) {
	t.Helper()
	ctx := testutil.Context(t)
	globalDB := openTestGlobalDB(t)
	sessionID := registerAttentionSession(t, globalDB, store.SessionAttention{})
	now := time.Date(2026, 8, 15, 18, 8, 0, 0, time.UTC)
	if _, err := globalDB.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID: "int-question", SessionID: sessionID,
		Kind: kind, ProviderRequestID: "request-question",
		Title: "Proceed?", CreatedAt: now,
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	wantStatus := store.PendingInteractionStatusPending
	wantOutcome := store.PendingInteractionStatusResolved
	if orphaned {
		wantStatus = store.PendingInteractionStatusOrphaned
		wantOutcome = store.PendingInteractionOutcomeResolvedAfterRestart
		if _, err := globalDB.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: "int-question", Status: wantStatus, At: now.Add(time.Second),
		}); err != nil {
			t.Fatalf("TransitionPendingInteraction(orphan) error = %v", err)
		}
	}
	if _, _, err := globalDB.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
		ID: "input-existing", SessionID: sessionID, Mode: store.SessionInputQueueModeQueue,
		Text: "existing", QueueCap: 1, Now: now.Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("EnqueueSessionInput(existing) error = %v", err)
	}
	transition := store.PendingInteractionTransition{
		InteractionID: "int-question", Status: store.PendingInteractionStatusResolved,
		Resolution: "allow-once", ResolvedBy: "operator:test", At: now.Add(3 * time.Second),
		ContinuationInput: &store.SessionInputQueueInsert{
			ID: "input-answer", SessionID: sessionID, Mode: store.SessionInputQueueModeQueue,
			Text: "allow-once", QueueCap: 1, Now: now.Add(3 * time.Second),
		},
	}
	if _, err := globalDB.TransitionPendingInteraction(ctx, transition); !errors.Is(
		err,
		store.ErrSessionInputQueueFull,
	) {
		t.Fatalf("TransitionPendingInteraction(queue full) error = %v", err)
	}
	actionable, err := globalDB.ListPendingInteractions(ctx, sessionID, nil)
	if err != nil {
		t.Fatalf("ListPendingInteractions(after queue full) error = %v", err)
	}
	if len(actionable) != 1 || actionable[0].Status != wantStatus {
		t.Fatalf("actionable after queue full = %#v, want %s", actionable, wantStatus)
	}
	attention, err := globalDB.GetSessionAttention(ctx, sessionID)
	wantPermission, wantClarify := 0, 1
	if kind == store.PendingInteractionKindPermission {
		wantPermission, wantClarify = 1, 0
	}
	if err != nil || attention.PendingPermissionCount != wantPermission ||
		attention.PendingClarifyCount != wantClarify {
		t.Fatalf("attention after queue full = %#v, %v, want one pending %s", attention, err, kind)
	}

	transition.ContinuationInput.QueueCap = 2
	resolved, err := globalDB.TransitionPendingInteraction(ctx, transition)
	if err != nil {
		t.Fatalf("TransitionPendingInteraction(resolve) error = %v", err)
	}
	if resolved.Outcome != wantOutcome ||
		resolved.After.PendingPermissionCount != 0 || resolved.After.PendingClarifyCount != 0 {
		t.Fatalf("resolved outcome = %#v, want %s and cleared attention", resolved, wantOutcome)
	}
	duplicate, err := globalDB.TransitionPendingInteraction(ctx, transition)
	if err != nil {
		t.Fatalf("TransitionPendingInteraction(duplicate) error = %v", err)
	}
	if duplicate.Outcome != "already-resolved" {
		t.Fatalf("duplicate outcome = %q, want already-resolved", duplicate.Outcome)
	}
	queued, err := globalDB.ListPendingSessionInputs(ctx, sessionID)
	if err != nil {
		t.Fatalf("ListPendingSessionInputs() error = %v", err)
	}
	if len(queued) != 2 || queued[1].ID != "input-answer" {
		t.Fatalf("pending inputs = %#v, want one atomic resolution enqueue", queued)
	}
}

func registerAttentionSession(
	t *testing.T,
	globalDB *GlobalDB,
	attention store.SessionAttention,
) string {
	t.Helper()
	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"attention-workspace",
		filepath.Join(t.TempDir(), "attention-workspace"),
	)
	sessionID := "sess-attention"
	now := time.Date(2026, 8, 15, 18, 0, 0, 0, time.UTC)
	if err := globalDB.RegisterSession(testutil.Context(t), new(store.SessionInfo{
		ProfileID: store.DefaultProfileID,
		ID:        sessionID, Name: "Attention", AgentName: "coder",
		RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: workspaceID,
		SessionType: "user", State: globalDBSessionStateActive,
		Attention: store.CloneSessionAttention(&attention),
		CreatedAt: now,
		UpdatedAt: now,
	})); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}
	if _, err := globalDB.db.ExecContext(
		testutil.Context(t),
		`UPDATE sessions SET pending_permission_count = ?, pending_clarify_count = ?,
attention_revision = ?, last_settled_revision = ?, last_seen_revision = ?,
last_seen_at = ?, attention_changed_at = ? WHERE id = ?`,
		attention.PendingPermissionCount,
		attention.PendingClarifyCount,
		attention.AttentionRevision,
		attention.LastSettledRevision,
		attention.LastSeenRevision,
		nullableAttentionTestTime(attention.LastSeenAt),
		nullableAttentionTestTime(attention.AttentionChangedAt),
		sessionID,
	); err != nil {
		t.Fatalf("seed session attention error = %v", err)
	}
	return sessionID
}

func nullableAttentionTestTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return store.FormatTimestamp(*value)
}

func assertPendingInteractionRowCount(t *testing.T, db *sql.DB, sessionID string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(
		testutil.Context(t),
		"SELECT COUNT(*) FROM session_pending_interactions WHERE session_id = ?",
		sessionID,
	).Scan(&got); err != nil {
		t.Fatalf("count pending interaction rows error = %v", err)
	}
	if got != want {
		t.Fatalf("pending interaction rows = %d, want %d", got, want)
	}
}

func sessionInfoForWorkspaceStateIndexTest(
	id string,
	workspaceID string,
	state string,
	baseAt time.Time,
) store.SessionInfo {
	return store.SessionInfo{
		ID:            id,
		ProfileID:     store.DefaultProfileID,
		Name:          id,
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		SessionType:   "root",
		State:         state,
		CreatedAt:     baseAt,
		UpdatedAt:     baseAt.Add(time.Duration(len(id)) * time.Second),
	}
}

func explainQueryPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()

	rows, err := db.QueryContext(testutil.Context(t), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN error = %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Fatalf("rows.Close() error = %v", closeErr)
		}
	}()

	var details []string
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
			t.Fatalf("rows.Scan() error = %v", err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err() error = %v", err)
	}
	return strings.Join(details, "\n")
}

func assertIndexAbsent(t *testing.T, db *sql.DB, index string) {
	t.Helper()

	var found int
	if err := db.QueryRowContext(
		testutil.Context(t),
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
		index,
	).Scan(&found); err != nil {
		t.Fatalf("query sqlite_master index %s error = %v", index, err)
	}
	if found != 0 {
		t.Fatalf("index %s exists, want absent", index)
	}
}

func sessionIDsForWorkspaceStateIndexTest(sessions []store.SessionInfo) []string {
	ids := make([]string, 0, len(sessions))
	for i := range sessions {
		ids = append(ids, sessions[i].ID)
	}
	return ids
}

// UT-053, IT-029: subagent visibility is filtered before pagination and summaries are batched.
func TestGlobalDBSubagentCatalog(t *testing.T) {
	t.Run("Should filter subagents before the limit and summarize parents", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		for i := range 119 {
			id := fmt.Sprintf("catalog-%03d", i)
			role, parentID := "", ""
			if i < 30 {
				role, parentID = store.SubagentSpawnRole, parent
			}
			registerSubagentSession(t, db, workspace, id, parentID, role, now.Add(time.Duration(i+1)*time.Second))
			if i < 30 {
				r := reserveSubagent(t, db.SessionRepo, workspace, parent, "sub-"+id, now)
				if _, err := db.LinkChild(ctx, r.ID, id, now); err != nil {
					t.Fatal(err)
				}
				if i >= 3 {
					status := store.SubagentStatusCompleted
					if i == 3 {
						status = store.SubagentStatusFailed
					}
					if _, _, err := db.FinalizeSubagent(
						ctx,
						// Settlement records the idle child, as the live finalize path does.
						store.SubagentFinalize{
							ID: r.ID, Status: status, ChildActivity: store.SubagentChildActivityIdle, SettledAt: now,
						},
					); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		for _, filter := range []string{"", "include", "exclude", "only"} {
			expected := 100
			if filter == "exclude" {
				expected = 90
			}
			if filter == "only" {
				expected = 30
			}
			listed, err := db.ListSessions(
				ctx,
				store.SessionListQuery{
					ReadScope:   store.ReadScope{AllProfiles: true},
					WorkspaceID: workspace,
					Limit:       100,
					Subagents:   filter,
					Sort:        "recent",
				},
			)
			if err != nil || len(listed) != expected {
				t.Fatalf("list %s = %d %v", filter, len(listed), err)
			}
			page, err := db.PageSessions(
				ctx,
				store.SessionCatalogPageQuery{
					ReadScope:   store.ReadScope{AllProfiles: true},
					WorkspaceID: workspace,
					Limit:       100,
					Subagents:   filter,
					Sort:        "recent",
				},
			)
			if err != nil || len(page.Sessions) != expected {
				t.Fatalf("page %s = %#v %v", filter, page, err)
			}
			total := 120
			if filter == "exclude" {
				total = 90
			}
			if filter == "only" {
				total = 30
			}
			if page.Total != total {
				t.Fatalf("total %s = %d", filter, page.Total)
			}
			facets, err := db.SessionCatalogFacets(ctx, store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspace,
				Limit: 1, Subagents: filter, Sort: "recent",
			})
			if err != nil || facets.Facets.All != total || len(facets.ByWorkspace) != 1 ||
				facets.ByWorkspace[0].WorkspaceID != workspace || facets.ByWorkspace[0].Facets.All != total {
				t.Fatalf("facets %q = %#v, error=%v; want global and workspace total %d", filter, facets, err, total)
			}
			foundParent := false
			for _, r := range page.Sessions {
				isSub := r.Lineage != nil && r.Lineage.SpawnRole == store.SubagentSpawnRole
				if filter == "exclude" && isSub || filter == "only" && !isSub {
					t.Fatalf("filter %s returned %s", filter, r.ID)
				}
				foundParent = foundParent || r.ID == parent
			}
			if filter == "exclude" && !foundParent {
				t.Fatal("parent lost to child pagination")
			}
		}
		if _, err := db.ListSessions(
			ctx,
			store.SessionListQuery{ReadScope: store.ReadScope{AllProfiles: true}, Limit: 100, Subagents: "bogus"},
		); err == nil {
			t.Fatal("accepted invalid filter")
		}
		if _, err := db.PageSessions(
			ctx,
			store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{AllProfiles: true},
				Limit:     100,
				Subagents: "bogus",
			},
		); err == nil {
			t.Fatal("accepted invalid page filter")
		}
		if _, err := db.SessionCatalogFacets(ctx, store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Limit: 100, Subagents: "bogus",
		}); err == nil {
			t.Fatal("accepted invalid facets filter")
		}
		sums, err := db.Summaries(ctx, []string{parent, "empty"})
		if err != nil {
			t.Fatal(err)
		}
		want := store.SubagentSummary{Total: 30, Live: 3, Failed: 1, Unseen: 1, MostUrgent: "failed"}
		if sums[parent] != want {
			t.Fatalf("summary=%#v want=%#v", sums[parent], want)
		}
		if _, ok := sums["empty"]; ok {
			t.Fatal("empty summary should be omitted")
		}
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE session_subagents SET status='waiting' WHERE id='sub-catalog-000'`,
		); err != nil {
			t.Fatal(err)
		}
		sums, err = db.Summaries(ctx, []string{parent})
		if err != nil || sums[parent].Attention != 1 || sums[parent].Live != 3 ||
			sums[parent].MostUrgent != "attention" {
			t.Fatalf("attention=%v %v", sums, err)
		}
	})
}

// UT-054, IT-030: archive changes are atomic across subagent descendants only.
func TestGlobalDBSubagentArchive(t *testing.T) {
	t.Run(
		"Should cascade archive and restore while rejecting live children and standalone changes",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, now := subagentFixture(t)
			for _, lookup := range []struct{ workspace, session string }{
				{"foreign-workspace", parent},
				{workspace, "missing-session"},
			} {
				if _, err := db.SessionArchivedAt(
					ctx,
					lookup.workspace,
					lookup.session,
				); !errors.Is(
					err,
					store.ErrSessionNotFound,
				) {
					t.Fatalf("archive metadata outside scope = %v, want ErrSessionNotFound", err)
				}
			}
			registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
			registerSubagentSession(t, db, workspace, "grandchild", "child", store.SubagentSpawnRole, now)
			registerSubagentSession(t, db, workspace, "plain", parent, "worker", now)
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET state='stopping' WHERE id='grandchild'`,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := db.SetSessionArchived(
				ctx,
				workspace,
				parent,
				true,
			); !errors.Is(err, store.ErrSessionArchiveRequiresStopped) ||
				!strings.Contains(err.Error(), "grandchild") {
				t.Fatalf("live descendant=%v", err)
			} else if live, ok := errors.AsType[*store.SessionArchiveLiveMemberError](err); !ok ||
				live.SessionID != "grandchild" {
				t.Fatalf("live descendant member = %#v, want grandchild", live)
			}
			for _, id := range []string{parent, "child", "grandchild", "plain"} {
				at, err := db.SessionArchivedAt(ctx, workspace, id)
				if err != nil || at != nil {
					t.Fatalf("partial archive %s = %v %v", id, at, err)
				}
			}
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET state='stopped' WHERE id='grandchild'`,
			); err != nil {
				t.Fatal(err)
			}
			for _, archived := range []bool{true, false} {
				if _, err := db.SetSessionArchived(ctx, workspace, parent, archived); err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{parent, "child", "grandchild"} {
					at, err := db.SessionArchivedAt(ctx, workspace, id)
					if err != nil || (at != nil) != archived {
						t.Fatalf("cascade %s = %v %v", id, at, err)
					}
				}
				if _, err := db.SetSessionArchived(
					ctx,
					workspace,
					"child",
					archived,
				); !errors.Is(
					err,
					store.ErrSubagentNotArchivable,
				) {
					t.Fatalf("standalone=%v", err)
				}
				at, err := db.SessionArchivedAt(ctx, workspace, "plain")
				if err != nil || at != nil {
					t.Fatalf("plain child=%v %v", at, err)
				}
			}
		},
	)
	t.Run("Should archive a settled child and preserve its claimed result", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		const child, sub, wake = "child", "sub", "wake"
		registerSubagentSession(t, db, workspace, child, parent, store.SubagentSpawnRole, now)
		reserveSubagentWithPolicy(t, db, workspace, parent, sub, store.SubagentWakePolicyAlways, now)
		if _, err := db.LinkChild(ctx, sub, child, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetSessionArchived(
			ctx,
			workspace,
			child,
			true,
		); !errors.Is(
			err,
			store.ErrSubagentArchiveRequiresSettled,
		) {
			t.Fatalf("archive live delegation = %v", err)
		}
		if _, err := db.ArchiveSessionTree(
			ctx,
			workspace,
			child,
		); !errors.Is(
			err,
			store.ErrSubagentArchiveRequiresSettled,
		) {
			t.Fatalf("archive live delegation tree = %v", err)
		}
		finalizeSubagent(t, db, sub, now)
		if _, err := db.OpenOrJoinWake(ctx, parent, []string{sub}, wake); err != nil {
			t.Fatal(err)
		}
		if err := db.SetWakeInput(ctx, wake, "queue", "wake-input"); err != nil {
			t.Fatal(err)
		}
		before, rows, err := db.GetWake(ctx, wake)
		if err != nil || len(rows) != 1 || rows[0].Result == nil {
			t.Fatalf("wake before archive = %#v, %#v, %v", before, rows, err)
		}
		gotTree, err := db.ArchiveSessionTree(ctx, workspace, child)
		if err != nil || gotTree.Root.ArchivedAt == nil {
			t.Fatalf("settled archive = %#v, %v", gotTree, err)
		}
		after, delivered, err := db.GetWake(ctx, wake)
		if err != nil || before.InputEntryID != after.InputEntryID || before.State != after.State ||
			len(delivered) != 1 || delivered[0].Result == nil || *delivered[0].Result != *rows[0].Result ||
			delivered[0].Delivery != rows[0].Delivery {
			t.Fatalf("wake after archive = %#v, %#v, %v", after, delivered, err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, parent); err != nil || at != nil {
			t.Fatalf("parent was archived independently: %v, %v", at, err)
		}
	})
	t.Run("Should keep an independently archived child when restoring its parent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		for _, id := range []string{"independent", "cascade"} {
			child := id + "-child"
			registerSubagentSession(t, db, workspace, child, parent, store.SubagentSpawnRole, now)
			reserveSubagent(t, db.SessionRepo, workspace, parent, id, now)
			if _, err := db.LinkChild(ctx, id, child, now); err != nil {
				t.Fatal(err)
			}
			finalizeSubagent(t, db, id, now)
		}
		db.now = func() time.Time { return now.Add(time.Minute) }
		independent, err := db.SetSessionArchived(ctx, workspace, "independent-child", true)
		if err != nil || independent.ArchivedAt == nil {
			t.Fatalf("archive child = %v, %v", independent.ArchivedAt, err)
		}
		db.now = func() time.Time { return now.Add(2 * time.Minute) }
		archived, err := db.SetSessionArchived(ctx, workspace, parent, true)
		if err != nil || archived.ArchivedAt == nil {
			t.Fatalf("archive parent = %v, %v", archived.ArchivedAt, err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, "cascade-child"); err != nil ||
			at == nil || !at.Equal(*archived.ArchivedAt) {
			t.Fatalf("cascade archive timestamp = %v, %v", at, err)
		}
		if _, err := db.SetSessionArchived(ctx, workspace, "independent-child", false); !errors.Is(
			err, store.ErrSubagentUnarchiveParentArchived,
		) {
			t.Fatalf("restore child under archived parent = %v", err)
		}
		if _, err := db.SetSessionArchived(ctx, workspace, parent, false); err != nil {
			t.Fatal(err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, "independent-child"); err != nil ||
			at == nil || !at.Equal(*independent.ArchivedAt) {
			t.Fatalf("independent archive timestamp after parent restore = %v, %v", at, err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, "cascade-child"); err != nil || at != nil {
			t.Fatalf("cascade child after parent restore = %v, %v", at, err)
		}
	})
	t.Run("Should restore an archived child after its parent is deleted without children", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		const child, subagent = "child", "subagent"
		registerSubagentSession(t, db, workspace, child, parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db.SessionRepo, workspace, parent, subagent, now)
		if _, err := db.LinkChild(ctx, subagent, child, now); err != nil {
			t.Fatal(err)
		}
		finalizeSubagent(t, db, subagent, now)
		archived, err := db.SetSessionArchived(ctx, workspace, child, true)
		if err != nil || archived.ArchivedAt == nil {
			t.Fatalf("archive child = %v, %v", archived.ArchivedAt, err)
		}
		if err := db.DeleteSession(ctx, parent); err != nil {
			t.Fatal(err)
		}
		if _, err := db.GetSubagentByChild(ctx, child); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("roster after deleting the parent = %v, want no row", err)
		}
		if archivedAt, err := db.SessionArchivedAt(ctx, workspace, child); err != nil || archivedAt == nil {
			t.Fatalf("child archive after deleting the parent = %v, %v", archivedAt, err)
		}
		restored, err := db.SetSessionArchived(ctx, workspace, child, false)
		if err != nil || restored.ArchivedAt != nil {
			t.Fatalf("restore orphaned child = %v, %v", restored.ArchivedAt, err)
		}
	})
}

func TestGlobalDBSessionTree(t *testing.T) {
	t.Parallel()

	// Invariant: the tree is the session list hierarchy, inside the root's workspace
	// and profile, and archiving it is all-or-nothing.
	t.Run("Should walk hierarchy children only, inside the workspace", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		other := registerWorkspaceForGlobalTests(t, db, "tree-other", filepath.Join(t.TempDir(), "other"))
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		registerSubagentSession(t, db, workspace, "grandchild", "child", store.SubagentSpawnRole, now)
		registerSubagentSession(t, db, workspace, "continued", parent, "", now)
		registerSubagentSession(t, db, workspace, "forked", parent, "", now)
		registerSubagentSession(t, db, workspace, "title", parent, "auto-title", now)
		registerSubagentSession(t, db, other, "foreign", parent, "worker", now)
		registerSubagentSession(t, db, workspace, "loop", "grandchild", "worker", now)
		for _, statement := range []string{
			`UPDATE sessions SET lineage_kind='continue' WHERE id='continued'`,
			`UPDATE sessions SET lineage_kind='fork' WHERE id='forked'`,
			// A corrupt cycle through the root ends the walk instead of looping.
			`UPDATE sessions SET parent_session_id='loop' WHERE id='parent'`,
			`UPDATE sessions SET spawn_depth=1 WHERE id='child'`,
			`UPDATE sessions SET spawn_depth=2 WHERE id='grandchild'`,
			`UPDATE sessions SET spawn_depth=3 WHERE id='loop'`,
		} {
			if _, err := db.db.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		descendants, err := db.ListSessionDescendants(ctx, workspace, parent)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(descendants))
		for i := range descendants {
			got = append(got, descendants[i].ID)
		}
		if want := []string{"child", "grandchild", "loop"}; !slices.Equal(got, want) {
			t.Fatalf("descendants = %v, want %v shallowest first", got, want)
		}
		foreign, err := db.ListSessionDescendants(ctx, other, parent)
		if err != nil || len(foreign) != 0 {
			t.Fatalf("descendants outside the root's workspace = %v, %v, want none", foreign, err)
		}
	})

	t.Run("Should not walk a child in another profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		theirs := store.SessionInfo{
			ID: "theirs", ProfileID: insertLayoutTestProfile(ctx, t, db), AgentName: "coder", Provider: "claude",
			WorkspaceID: workspace, RuntimeStatus: store.SessionRuntimeUnbound, SessionType: defaultSessionType,
			State: "stopped", CreatedAt: now, UpdatedAt: now,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, ParentSessionID: parent, RootSessionID: parent, SpawnDepth: 1,
			},
		}
		if err := db.RegisterSession(ctx, &theirs); err != nil {
			t.Fatal(err)
		}
		descendants, err := db.ListSessionDescendants(ctx, workspace, parent)
		if err != nil || len(descendants) != 0 {
			t.Fatalf("descendants across profiles = %v, %v, want none", descendants, err)
		}
	})

	t.Run("Should archive the whole tree or nothing and leave unarchive to each session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		registerSubagentSession(t, db, workspace, "grandchild", "child", "worker", now)
		if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET state='active' WHERE id='grandchild'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ArchiveSessionTree(
			ctx,
			workspace,
			parent,
		); !errors.Is(
			err,
			store.ErrSessionArchiveRequiresStopped,
		) {
			t.Fatalf("live member = %v", err)
		} else if live, ok := errors.AsType[*store.SessionArchiveLiveMemberError](
			err,
		); !ok ||
			live.SessionID != "grandchild" {
			t.Fatalf("live member = %#v, want grandchild", live)
		}
		for _, id := range []string{parent, "child", "grandchild"} {
			if at, err := db.SessionArchivedAt(ctx, workspace, id); err != nil || at != nil {
				t.Fatalf("partial archive %s = %v %v", id, at, err)
			}
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE sessions SET state='stopped' WHERE id='grandchild'`); err != nil {
			t.Fatal(err)
		}
		tree, err := db.ArchiveSessionTree(ctx, workspace, parent)
		if err != nil || tree.Root.ArchivedAt == nil || len(tree.Descendants) != 2 {
			t.Fatalf("ArchiveSessionTree() = %#v, %v", tree, err)
		}
		for i := range tree.Descendants {
			if tree.Descendants[i].ArchivedAt == nil {
				t.Fatalf("member %s stayed unarchived", tree.Descendants[i].ID)
			}
		}
		// Restoring the parent keeps today's subagent-family reach.
		if _, err := db.SetSessionArchived(ctx, workspace, parent, false); err != nil {
			t.Fatal(err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, "child"); err != nil || at == nil {
			t.Fatalf("worker child after parent unarchive = %v %v, want still archived", at, err)
		}
	})

	t.Run("Should keep children listed after their parent is archived or deleted", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		if _, err := db.SetSessionArchived(ctx, workspace, parent, true); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, parent); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspace,
		})
		if err != nil || len(rows) != 1 || rows[0].ID != "child" || rows[0].ArchivedAt != nil {
			t.Fatalf("rows after parent delete = %#v, %v, want the child still listed", rows, err)
		}
	})
}

func TestPageSessionsManualOrder(t *testing.T) {
	t.Parallel()

	t.Run("Should order folders, then unplaced and pinned root sessions across keyset pages", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "manual-page")
		base := time.Date(2026, 10, 17, 8, 0, 0, 0, time.UTC)
		for index, id := range []string{"old", "pinned-a", "pinned-b", "in-x", "in-y", "new"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, scope.WorkspaceID, globalDBSessionStateStopped,
				base.Add(time.Duration(index)*time.Minute))
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
		}
		createLayoutFolder(ctx, t, db, scope, "sfold-y", "Y")
		createLayoutFolder(ctx, t, db, scope, "sfold-x", "X")
		if err := db.MoveSession(ctx, scope, "in-x", "sfold-x"); err != nil {
			t.Fatal(err)
		}
		if err := db.MoveSession(ctx, scope, "in-y", "sfold-y"); err != nil {
			t.Fatal(err)
		}
		if err := db.ReorderSessions(ctx, scope, "", []string{"pinned-b", "pinned-a"}); err != nil {
			t.Fatal(err)
		}

		want := []string{"in-x", "in-y", "new", "old", "pinned-b", "pinned-a"}
		full := pageManual(ctx, t, db, scope.WorkspaceID, nil)
		if got := sessionIDsFromInfos(full.Sessions); !slices.Equal(got, want) {
			t.Fatalf("manual order = %v, want %v", got, want)
		}

		var walked []string
		var after *store.SessionCatalogPosition
		for range len(want) {
			page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: scope.WorkspaceID,
				Archive:     store.SessionArchiveInclude,
				Sort:        "manual",
				Limit:       1,
				After:       after,
			})
			if err != nil {
				t.Fatalf("PageSessions(manual, limit 1) error = %v", err)
			}
			if len(page.Sessions) == 0 {
				break
			}
			last := page.Sessions[0]
			walked = append(walked, last.ID)
			placements := readPlacements(ctx, t, db, last.ID)
			rank, position := store.SessionManualRootRank, store.SessionManualUnplacedPosition
			if placement, ok := placements[last.ID]; ok {
				position = placement.Position
				if placement.FolderID != "" {
					rank = placement.FolderPosition
				}
			}
			after = &store.SessionCatalogPosition{
				ManualFolderRank: &rank,
				ManualPosition:   &position,
				PrimaryAt:        last.CreatedAt,
				SecondaryAt:      last.CreatedAt,
				CreatedAt:        last.CreatedAt,
				ID:               last.ID,
			}
		}
		if !slices.Equal(walked, want) {
			t.Fatalf("keyset walk = %v, want %v", walked, want)
		}
	})
}

func sessionIDsFromInfos(infos []store.SessionInfo) []string {
	ids := make([]string, 0, len(infos))
	for index := range infos {
		ids = append(ids, infos[index].ID)
	}
	return ids
}

func TestSessionCatalogBoard(t *testing.T) {
	t.Parallel()
	// Invariant: independent Go and SQL derivations agree before board pagination.
	// Owner: durable catalog SQL; canonical board suite.
	t.Run("Should derive linked board columns from runtime inputs", func(t *testing.T) {
		t.Parallel()
		for _, state := range []string{"active", "starting", "stopping", "stopped", "unknown"} {
			t.Run("Should derive "+state, func(t *testing.T) {
				t.Parallel()
				ctx, db := t.Context(), openTestGlobalDB(t)
				ws := registerWorkspaceForGlobalTests(t, db, "linked-board", t.TempDir())
				info := sessionInfoForWorkspaceStateIndexTest("linked-board", ws, state, time.Now())
				// Unknown uses an empty state in memory; SQLite's durable enum represents it with created.
				if state == "unknown" {
					info.State = "created"
				}
				if err := db.RegisterSession(ctx, &info); err != nil {
					t.Fatal(err)
				}
				link := store.SessionWorkLink{
					SessionID:   info.ID,
					WorkspaceID: ws,
					Repository:  "example.com/a/b",
					Branch:      "linked",
					Provenance:  "user",
				}
				if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
					t.Fatal(err)
				}
				if _, err := db.db.ExecContext(
					ctx,
					"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state) VALUES (?,?,'linked','open')",
					ws,
					link.Repository,
				); err != nil {
					t.Fatal(err)
				}
				source, args, err := sessionCatalogBoardSource(map[string]string{ws: link.Repository}, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, linkedOpen := range []bool{false, true} {
					for _, ownOpen := range []bool{false, true} {
						linkState, ownState := "closed", "closed"
						if linkedOpen {
							linkState = "open"
						}
						if ownOpen {
							ownState = "open"
						}
						if _, err := db.db.ExecContext(
							ctx,
							"UPDATE forge_pull_requests SET pr_state = ? WHERE branch = 'linked'",
							linkState,
						); err != nil {
							t.Fatal(err)
						}
						if _, err := db.db.ExecContext(
							ctx,
							"UPDATE sessions SET branch = 'own' WHERE id = ?",
							info.ID,
						); err != nil {
							t.Fatal(err)
						}
						if _, err := db.db.ExecContext(
							ctx,
							"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state) VALUES (?,?,'own',?) ON CONFLICT(workspace_id,repo_key,branch) DO UPDATE SET pr_state=excluded.pr_state",
							ws,
							link.Repository,
							ownState,
						); err != nil {
							t.Fatal(err)
						}
						for _, queueState := range []string{"", "queued", "dispatching", "fenced"} {
							pending := queueState != "" && queueState != "fenced"
							if _, err := db.db.ExecContext(
								ctx,
								"DELETE FROM session_input_queue WHERE session_id = ?",
								info.ID,
							); err != nil {
								t.Fatal(err)
							}
							if queueState != "" {
								if _, err := db.db.ExecContext(
									ctx,
									`INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at) VALUES ('queue',?,?,'queue','next','2026-11-02T00:00:00Z','2026-11-02T00:00:00Z') ON CONFLICT(id) DO UPDATE SET status=excluded.status`,
									info.ID,
									strings.ReplaceAll(queueState, "fenced", "queued"),
								); err != nil {
									t.Fatal(err)
								}
							}
							if queueState == "fenced" {
								if _, err := db.db.ExecContext(
									ctx,
									"UPDATE session_input_queue SET dispatchable=0 WHERE session_id=?",
									info.ID,
								); err != nil {
									t.Fatal(err)
								}
							}
							pendingWork, err := db.SessionPendingWork(ctx, []string{info.ID})
							if err != nil || pendingWork[info.ID] != pending {
								t.Fatalf("pending=%v want=%v err=%v", pendingWork, pending, err)
							}
							var badge, column string
							if err := db.db.QueryRowContext(ctx, "SELECT "+sessionCatalogBadgeExpression+","+sessionCatalogBoardColumnExpression+" FROM "+source, args...).
								Scan(&badge, &column); err != nil {
								t.Fatal(err)
							}
							runtime := &session.Info{State: session.State(info.State)}
							wantBadge := session.BadgeForInfo(runtime)
							own := session.PullRequestState("")
							if ownOpen {
								own = session.PullRequestOpen
							}
							want := session.BoardColumnFor(wantBadge, own)
							if (linkedOpen || ownOpen) &&
								(wantBadge == session.BadgeIdle || wantBadge == session.BadgeDone || wantBadge == session.BadgeStopped) {
								want = session.BoardInReview
								if pending && wantBadge != session.BadgeStopped {
									want = session.BoardWorking
								}
							}
							if badge != string(wantBadge) || column != string(want) {
								t.Fatalf("pending=%v SQL=%s/%s Go=%s/%s", pending, badge, column, wantBadge, want)
							}
						}
					}
				}
			})
		}
	})

	t.Run("Should bind repository and default branches to literal workspace IDs", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		ids := []string{`workspace.one`, `workspace[2]`, `workspace"three`, `workspace\four`}
		query := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveExclude,
			Sort: sessionCatalogSortRecent, Limit: 10, Columns: []string{"in_review"},
			RepositoryKeys: map[string]string{}, DefaultBranches: map[string][]string{},
		}
		for _, id := range ids {
			query.RepositoryKeys[id] = "github.com/owner/repo"
			if _, err := db.db.ExecContext(
				ctx,
				`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES (?, ?, ?, '2026-10-26T00:00:00Z', '2026-10-26T00:00:00Z')`,
				id,
				"/"+id,
				id,
			); err != nil {
				t.Fatal(err)
			}
			info := sessionInfoForWorkspaceStateIndexTest(
				id,
				id,
				globalDBSessionStateStopped,
				time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC),
			)
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveSessionBranch(ctx, id, id, "topic"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.ExecContext(
				ctx,
				`INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state) VALUES (?, ?, 'topic', 'open')`,
				id,
				query.RepositoryKeys[id],
			); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range ids {
			query.DefaultBranches[id] = []string{"topic"}
			page, err := db.PageSessions(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != len(ids)-len(query.DefaultBranches) {
				t.Fatalf("default exclusion for %q: total=%d", id, page.Total)
			}
		}
		query.DefaultBranches = nil
		delete(query.RepositoryKeys, ids[0])
		page, err := db.PageSessions(ctx, query)
		if err != nil || page.Total != len(ids)-1 {
			t.Fatalf("missing repository: total=%d error=%v", page.Total, err)
		}
		source, args, err := sessionCatalogBoardSource(query.RepositoryKeys, query.DefaultBranches)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(
			explainQueryPlan(
				t,
				db.db,
				"SELECT COUNT(1) FROM "+source+" WHERE "+sessionCatalogBoardColumnExpression+" = 'in_review'",
				args...),
		)
	})
	t.Run("Should use only a pending or ready worktree branch and never its root snapshot", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "board-branch", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO worktrees(id, profile_id, workspace_id, name, branch, path, state, origin, created_at, updated_at) VALUES ('board-tree', ?, ?, 'board-tree', 'feat/tree', '/board/tree', 'ready', 'manual', ?, ?)`,
			store.DefaultProfileID,
			workspace,
			store.FormatTimestamp(base),
			store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		info := sessionInfoForWorkspaceStateIndexTest("tree-session", workspace, globalDBSessionStateStopped, base)
		info.WorktreeID = "board-tree"
		if err := db.RegisterSession(ctx, &(info)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, "UPDATE sessions SET branch='feat/root' WHERE id=?", info.ID); err != nil {
			t.Fatal(err)
		}
		for _, branch := range []string{"feat/root", "feat/tree"} {
			if _, err := db.db.ExecContext(
				ctx,
				"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state) VALUES (?,'github.com/owner/repo',?,'open')",
				workspace,
				branch,
			); err != nil {
				t.Fatal(err)
			}
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:      store.ReadScope{AllProfiles: true},
			WorkspaceID:    workspace,
			Archive:        store.SessionArchiveExclude,
			Sort:           sessionCatalogSortRecent,
			Limit:          10,
			Columns:        []string{"in_review"},
			RepositoryKeys: map[string]string{workspace: "github.com/owner/repo"},
		}
		for _, state := range []string{"ready", "pending", "failed", "missing", "removed"} {
			if _, err := db.db.ExecContext(
				ctx,
				"UPDATE worktrees SET state=? WHERE id='board-tree'",
				state,
			); err != nil {
				t.Fatal(err)
			}
			page, err := db.PageSessions(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if state == "ready" || state == "pending" {
				want = 1
			}
			if page.Total != want {
				t.Fatalf("worktree %s returned %d, want %d", state, page.Total, want)
			}
		}
	})

	// Invariant: a leaf can inherit a predecessor's children, but never a hidden move target.
	t.Run("Should find inherited children on an otherwise childless page", func(t *testing.T) {
		t.Parallel()
		db, _ := sessionWorkFamilyFixture(t)
		ctx := t.Context()
		q := store.SessionCatalogRelationsQuery{
			ReadScope:  store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionIDs: []string{"family-0013"},
		}
		before, err := db.SessionCatalogRelations(ctx, q)
		if err != nil || len(before.Children) != 0 {
			t.Fatalf("leaf relations = %+v, error = %v", before, err)
		}
		if _, err := db.db.ExecContext(ctx, `
UPDATE sessions SET parent_session_id='family-0000', lineage_kind='continue' WHERE id='family-0013';
INSERT INTO session_replacements(source_session_id,child_session_id) VALUES ('family-0000','family-0013');
INSERT INTO session_moves(move_id,role,session_id,protocol,phase,phase_entered_at,created_at,updated_at)
SELECT 'move','target',id,'test','prepared',created_at,created_at,updated_at FROM sessions WHERE id='family-0002';`); err != nil {
			t.Fatal(err)
		}
		for _, ids := range [][]string{{"family-0013"}, {"family-0006", "family-0013", "family-0013"}} {
			q.SessionIDs = ids
			got, err := db.SessionCatalogRelations(ctx, q)
			if err != nil || len(got.Children) != 1 || got.Children["family-0013"].Done != 1 ||
				got.Children["family-0013"].Total() != 1 {
				t.Fatalf("relations for %v = %+v, error = %v", ids, got, err)
			}
		}
	})

	t.Run("Should seek scoped annotated members through unannotated parents", func(t *testing.T) {
		t.Parallel()
		db, _ := sessionWorkFamilyFixture(t)
		ctx := t.Context()
		if _, err := db.db.ExecContext(ctx, `
UPDATE sessions SET annotation_namespace='tasks',annotation_key='group',annotation_name=id
 WHERE id BETWEEN 'family-0000' AND 'family-0007' AND id <> 'family-0001';
UPDATE sessions SET state='stopped', archived_at=created_at WHERE id='family-0006';
INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state)
 VALUES ('ws-family','example.org/org/repo','topic','open');
INSERT INTO session_work_links(session_id,workspace_id,repo_key,branch,provenance)
 SELECT id,workspace_id,'example.org/org/repo','topic','agent' FROM sessions WHERE id IN ('family-0002','family-0003');
INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at)
 SELECT 'next',id,'queued','queue','next',created_at,updated_at FROM sessions WHERE id='family-0002';`); err != nil {
			t.Fatal(err)
		}
		const root = "family-0000"
		q := store.SessionCatalogRelationsQuery{
			ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceIDs:     []string{"ws-family"},
			SessionIDs:       []string{root, "family-0007"},
			AnnotatedRootIDs: []string{root, root, "family-0007"},
			ActiveColumns:    map[string]string{"family-0004": store.SessionBoardNeedsYou, "family-0005": ""},
			RepositoryKeys:   map[string]string{"ws-family": "example.org/org/repo"},
		}
		got, err := db.SessionCatalogRelations(ctx, q)
		want := map[string]store.SessionBoardCounts{
			root:          {Working: 1, InReview: 1, NeedsYou: 1},
			"family-0007": {},
		}
		if err != nil || !maps.Equal(got.Annotated, want) ||
			got.Children[root] != (store.SessionBoardCounts{Done: 1, Working: 1}) {
			t.Fatalf("relations = %+v, error = %v", got, err)
		}
		// A parked member is excluded from both the direct and annotated counts.
		if _, err := db.db.ExecContext(
			ctx,
			"UPDATE sessions SET state='stopped', root_session_id='family-0000', spawn_depth=1, lineage_kind='provenance' WHERE id='family-0002'",
		); err != nil {
			t.Fatal(err)
		}
		stopped, err := db.SessionCatalogRelations(ctx, q)
		if err != nil || stopped.Annotated[root] != (store.SessionBoardCounts{InReview: 2, NeedsYou: 1}) {
			t.Fatalf("stopped relations = %+v, error = %v", stopped, err)
		}
		if _, err := db.ParkSession(
			ctx,
			store.SessionLaterPark{WorkspaceID: "ws-family", SessionID: "family-0002"},
		); err != nil {
			t.Fatal(err)
		}
		parked, err := db.SessionCatalogRelations(ctx, q)
		if err != nil || parked.Annotated[root] != (store.SessionBoardCounts{InReview: 1, NeedsYou: 1}) ||
			parked.Children[root] != (store.SessionBoardCounts{Done: 1}) {
			t.Fatalf("parked relations = %+v, error = %v", parked, err)
		}
		if ok, err := db.UnparkSession(ctx, "ws-family", "family-0002"); err != nil || !ok {
			t.Fatalf("unpark = %v, %v", ok, err)
		}
		restored, err := db.SessionCatalogRelations(ctx, q)
		if err != nil || !maps.Equal(restored.Annotated, stopped.Annotated) ||
			!maps.Equal(restored.Children, stopped.Children) {
			t.Fatalf("restored relations = %+v, error = %v", restored, err)
		}
		children, args, err := sessionCatalogRelationsSQL(q, store.FormatTimestamp(time.Now()), "")
		if err != nil {
			t.Fatal(err)
		}
		annotated, annotationArgs, err := annotatedCatalogCountsSQL(q)
		if err != nil {
			t.Fatal(err)
		}
		for _, plan := range []string{
			explainQueryPlan(t, db.readDB, children, args...),
			explainQueryPlan(t, db.readDB, annotated, annotationArgs...),
		} {
			t.Log(plan)
			if !strings.Contains(plan, "SEARCH child USING COVERING INDEX idx_sessions_parent (parent_session_id=?") ||
				!strings.Contains(plan, "SEARCH sessions USING INDEX sqlite_autoindex_sessions_1 (id=?)") ||
				strings.Contains(plan, "SCAN sessions USING INDEX sqlite_autoindex_sessions_1") {
				t.Fatalf("expected parent and member seeks, got %s", plan)
			}
		}
		q.WorkspaceIDs = []string{"other"}
		hidden, err := db.SessionCatalogRelations(ctx, q)
		if err != nil || len(hidden.Annotated) != 0 || len(hidden.Children) != 0 {
			t.Fatalf("out-of-scope relations = %+v, error = %v", hidden, err)
		}
	})

	t.Run("Should scope direct child rollups and preserve archived parent titles", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "relations", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
		const foreignProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO profiles (id,name,color,icon,state,created_at) VALUES (?, 'foreign','#8E8EB5','circle','active',?)`,
			foreignProfile,
			store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		const workingParent = `working-"one"\branch`
		for _, id := range []string{
			"parent", "needs", workingParent, "working-2", "working-3", "archived", "parked", "grandchild", "foreign",
		} {
			state := globalDBSessionStateStopped
			if strings.HasPrefix(id, "working") {
				state = "starting"
			}
			info := sessionInfoForWorkspaceStateIndexTest(id, workspace, state, base)
			if id == "foreign" {
				info.ProfileID = foreignProfile
			}
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			if id != "parent" {
				parent := "parent"
				if id == "grandchild" {
					parent = workingParent
				}
				if _, err := db.db.ExecContext(
					ctx,
					"UPDATE sessions SET parent_session_id=? WHERE id=?",
					parent,
					id,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := db.db.ExecContext(
			ctx,
			"UPDATE sessions SET archived_at=? WHERE id IN ('parent','archived')",
			store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			"UPDATE sessions SET state='active', pending_clarify_count=1 WHERE id='needs'",
		); err != nil {
			t.Fatal(err)
		}
		// A child in Later is hidden from the board, so the parent must not count it.
		if _, err := db.db.ExecContext(
			ctx, "UPDATE sessions SET parked_at=? WHERE id='parked'", store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		query := store.SessionCatalogRelationsQuery{
			ReadScope:  store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionIDs: []string{"parent"},
			ParentIDs:  []string{"parent"},
		}
		relations, err := db.SessionCatalogRelations(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if counts := relations.Children["parent"]; counts.NeedsYou != 1 || counts.Working != 3 || counts.Done != 0 {
			t.Fatalf("children = %#v", counts)
		}
		if relations.ParentTitles["parent"] == "" {
			t.Fatal("archived parent lost title")
		}
		query.ParentIDs = nil
		query.SessionIDs = []string{"needs", workingParent, workingParent}
		query.WorkspaceIDs = []string{workspace}
		scoped, err := db.SessionCatalogRelations(ctx, query)
		if err != nil || len(scoped.Children) != 1 ||
			scoped.Children[workingParent] != (store.SessionBoardCounts{Done: 1}) {
			t.Fatalf("scoped children = %+v, error = %v", scoped.Children, err)
		}
		query.ActiveIDs = []string{"grandchild"}
		active, err := db.SessionCatalogRelations(ctx, query)
		if err != nil || len(active.Children) != 0 {
			t.Fatalf("active child counted twice: %+v, error = %v", active.Children, err)
		}
		query.ActiveIDs = nil
		query.WorkspaceIDs = []string{"other"}
		hidden, err := db.SessionCatalogRelations(ctx, query)
		if err != nil || len(hidden.Children) != 0 {
			t.Fatalf("out-of-scope children = %+v, error = %v", hidden.Children, err)
		}
		pageQuery := store.SessionCatalogPageQuery{
			ReadScope:    query.ReadScope,
			WorkspaceID:  workspace,
			Archive:      store.SessionArchiveInclude,
			HideChildren: true,
			Sort:         sessionCatalogSortRecent,
			Limit:        10,
		}
		page, err := db.PageSessions(ctx, pageQuery)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != "parent" {
			t.Fatalf("root page = %#v", page)
		}
		facets, err := db.SessionCatalogFacets(ctx, pageQuery)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.All != 1 || facets.Facets.Board.Done != 1 {
			t.Fatalf("root facets = %#v", facets)
		}
	})

	t.Run("Should resolve continued sources to the parent their continue chain began under", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "continued", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
		// A conductor's child interrupted by a restart, continued twice; a continued top-level
		// session; and a continuation of a fork of the child.
		lineage := map[string][2]string{
			"worker":      {"conductor", string(store.LineageKindProvenance)},
			"worker-2":    {"worker", string(store.LineageKindContinue)},
			"worker-3":    {"worker-2", string(store.LineageKindContinue)},
			"top-2":       {"top", string(store.LineageKindContinue)},
			"worker-fork": {"worker", string(store.LineageKindFork)},
			"fork-2":      {"worker-fork", string(store.LineageKindContinue)},
		}
		for _, id := range []string{"conductor", "worker", "worker-2", "worker-3", "top", "top-2", "worker-fork", "fork-2"} {
			if err := db.RegisterSession(
				ctx,
				new(sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, base)),
			); err != nil {
				t.Fatal(err)
			}
			relation, ok := lineage[id]
			if !ok {
				continue
			}
			if _, err := db.db.ExecContext(
				ctx,
				`UPDATE sessions SET parent_session_id=?, lineage_kind=?, root_session_id='conductor', spawn_depth=1,
 origin_agent_name=CASE WHEN ? IN ('fork','continue') THEN 'coder' ELSE '' END WHERE id=?`,
				relation[0], relation[1], relation[1], id,
			); err != nil {
				t.Fatal(err)
			}
		}
		source := func(id string) store.SessionContinuationSource {
			return store.SessionContinuationSource{ID: id, WorkspaceID: workspace, ProfileID: store.DefaultProfileID}
		}
		relations, err := db.SessionCatalogRelations(ctx, store.SessionCatalogRelationsQuery{
			ReadScope:  store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionIDs: []string{"worker-2", "worker-3", "top-2", "fork-2"},
			ContinuedSources: []store.SessionContinuationSource{
				source("worker"),
				source("worker-2"),
				source("top"),
				source("worker-fork"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		want := map[store.SessionContinuationSource]string{
			source("worker"):   "conductor",
			source("worker-2"): "conductor",
		}
		if !maps.Equal(relations.ContinuedTreeParents, want) {
			t.Fatalf("continued tree parents = %#v, want %#v", relations.ContinuedTreeParents, want)
		}
		// Deleting an intermediate continuation keeps the survivor in the thread: the walk
		// steps over the deleted row through its durable derivation receipt.
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO session_derivations (workspace_id, idempotency_key, profile_id, request_fingerprint,
 source_session_id, child_session_id, kind, outcome_json, created_at)
 VALUES (?, 'continue-worker-2', ?, 'fingerprint', 'worker', 'worker-2', 'continue', '{}', ?)`,
			workspace, store.DefaultProfileID, store.FormatTimestamp(base),
		); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, "worker-2"); err != nil {
			t.Fatal(err)
		}
		relations, err = db.SessionCatalogRelations(ctx, store.SessionCatalogRelationsQuery{
			ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionIDs:       []string{"worker-3"},
			ContinuedSources: []store.SessionContinuationSource{source("worker-2")},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := relations.ContinuedTreeParents[source("worker-2")]; got != "conductor" {
			t.Fatalf("tree parent after deleting the predecessor = %q, want conductor", got)
		}
		checkUnavailable := func() {
			t.Helper()
			out, err := db.SessionCatalogRelations(ctx, store.SessionCatalogRelationsQuery{
				ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
				SessionIDs:       []string{"worker-3"},
				ContinuedSources: []store.SessionContinuationSource{source("worker-2")},
			})
			if err != nil || len(out.ContinuedTreeParents) != 0 {
				t.Fatalf("unexpected continuation parent %+v, err %v", out.ContinuedTreeParents, err)
			}
		}
		other := registerWorkspaceForGlobalTests(t, db, "foreign", t.TempDir())
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE session_derivations SET workspace_id=? WHERE child_session_id='worker-2'`,
			other,
		); err != nil {
			t.Fatal(err)
		}
		checkUnavailable()
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE session_derivations SET workspace_id=?,source_session_id='worker-3' WHERE child_session_id='worker-2'`,
			workspace,
		); err != nil {
			t.Fatal(err)
		}
		checkUnavailable()
	})

	t.Run("Should keep forked and continued sessions top-level when hiding children", func(t *testing.T) {
		t.Parallel()
		ctx, db := t.Context(), openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "lineage", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
		lineage := map[string][2]string{
			"provenance": {string(store.LineageKindProvenance), ""},
			"spawn":      {string(store.LineageKindSpawn), ""},
			"subagent":   {string(store.LineageKindSpawn), store.SubagentSpawnRole},
			"recovery":   {string(store.LineageKindRecovery), ""},
			"fork":       {string(store.LineageKindFork), ""},
			"continue":   {string(store.LineageKindContinue), ""},
		}
		for _, id := range []string{"parent", "provenance", "spawn", "subagent", "recovery", "fork", "continue"} {
			if err := db.RegisterSession(
				ctx,
				new(sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateStopped, base)),
			); err != nil {
				t.Fatal(err)
			}
			if relation, ok := lineage[id]; ok {
				if _, err := db.db.ExecContext(
					ctx,
					`UPDATE sessions SET parent_session_id='parent', root_session_id='parent', spawn_depth=1,
 lineage_kind=?, spawn_role=?, origin_agent_name=CASE WHEN ? IN ('fork','continue') THEN 'coder' ELSE '' END
 WHERE id=?`,
					relation[0],
					relation[1],
					relation[0],
					id,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		for _, tc := range []struct {
			name         string
			hideChildren bool
			want         []string
		}{
			{
				name: "Should list every child when children are included",
				want: []string{"continue", "fork", "parent", "provenance", "recovery", "spawn", "subagent"},
			},
			{
				name:         "Should keep forks and continuations when children are hidden",
				hideChildren: true,
				want:         []string{"continue", "fork", "parent"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				pageQuery := store.SessionCatalogPageQuery{
					ReadScope:    scope,
					WorkspaceID:  workspace,
					HideChildren: tc.hideChildren,
					Sort:         sessionCatalogSortRecent,
					Limit:        10,
				}
				page, err := db.PageSessions(ctx, pageQuery)
				if err != nil {
					t.Fatal(err)
				}
				got := make([]string, 0, len(page.Sessions))
				for _, info := range page.Sessions {
					got = append(got, info.ID)
				}
				slices.Sort(got)
				if page.Total != len(tc.want) || !slices.Equal(got, tc.want) {
					t.Fatalf("page total %d ids %v, want %v", page.Total, got, tc.want)
				}
				// Walk one row per page: every page counts the filtered total and the
				// keyset walk visits each filtered session exactly once.
				pageQuery.Limit = 1
				walked := make([]string, 0, len(tc.want))
				for range len(tc.want) + 1 {
					bounded, err := db.PageSessions(ctx, pageQuery)
					if err != nil {
						t.Fatal(err)
					}
					if bounded.Total != len(tc.want) {
						t.Fatalf("bounded page total = %d, want %d", bounded.Total, len(tc.want))
					}
					if len(bounded.Sessions) == 0 {
						break
					}
					anchor := bounded.Sessions[0]
					walked = append(walked, anchor.ID)
					pageQuery.After = &store.SessionCatalogPosition{
						PrimaryAt:   anchor.UpdatedAt,
						SecondaryAt: anchor.CreatedAt,
						CreatedAt:   anchor.CreatedAt,
						ID:          anchor.ID,
					}
				}
				slices.Sort(walked)
				if !slices.Equal(walked, tc.want) {
					t.Fatalf("keyset walk = %v, want %v", walked, tc.want)
				}
				pageQuery.After = nil
				facets, err := db.SessionCatalogFacets(ctx, pageQuery)
				if err != nil {
					t.Fatal(err)
				}
				if facets.Facets.All != len(tc.want) || facets.Facets.Board.Done != len(tc.want) {
					t.Fatalf("facets = %#v", facets.Facets)
				}
			})
		}
		relations, err := db.SessionCatalogRelations(ctx, store.SessionCatalogRelationsQuery{
			ReadScope:  scope,
			SessionIDs: []string{"parent"},
			ParentIDs:  []string{"parent"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if counts := relations.Children["parent"]; counts.Done != 4 ||
			counts.NeedsYou+counts.Working+counts.InReview != 0 {
			t.Fatalf("parent rollup = %#v, want only provenance, spawn, subagent and recovery children", counts)
		}
	})

	t.Run("Should agree with Go for every badge and PR state", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		for _, badge := range []session.Badge{session.BadgeRunning, session.BadgeIdle, session.BadgeUnhealthy,
			session.BadgeHung, session.BadgeWaitingForAuth, session.BadgeWaitingForInput, session.BadgeDone,
			session.BadgeStopped, session.BadgeFailed, session.BadgeUnknown, session.BadgeNeedsAttention, session.BadgeWaiting} {
			for _, pr := range []session.PullRequestState{"", session.PullRequestOpen, session.PullRequestClosed, session.PullRequestMerged} {
				for _, linked := range []bool{false, true} {
					for _, pending := range []bool{false, true} {
						var got string
						const statement = "SELECT " + sessionCatalogBoardColumnExpression +
							" FROM (SELECT ? AS board_badge, ? AS board_pr_state, ? AS board_link_open, ? AS board_pending_input)"
						if err := db.db.QueryRowContext(t.Context(), statement, string(badge), string(pr), linked, pending).
							Scan(&got); err != nil {
							t.Fatal(err)
						}
						want := session.BoardColumnWithLinkedWork(badge, pr, linked, pending)
						if got != string(want) {
							t.Fatalf("%s/%s linked=%t pending=%t: SQL %s, Go %s", badge, pr, linked, pending, got, want)
						}
					}
				}
			}
		}
	})
	t.Run("Should filter before limit and count with repository isolation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "board", filepath.Join(t.TempDir(), "workspace"))
		base := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
		for index := range 120 {
			id := fmt.Sprintf("board-%03d", index)
			info := sessionInfoForWorkspaceStateIndexTest(
				id,
				workspace,
				globalDBSessionStateStopped,
				base.Add(-time.Duration(index)*time.Minute),
			)
			if err := db.RegisterSession(ctx, &(info)); err != nil {
				t.Fatal(err)
			}
			if index >= 100 {
				if _, err := db.db.ExecContext(
					ctx,
					"UPDATE sessions SET branch='feat/review' WHERE id=?",
					id,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := db.db.ExecContext(
			ctx,
			"INSERT INTO forge_pull_requests(workspace_id, repo_key, branch, pr_state) VALUES (?, 'github.com/owner/repo', 'feat/review', 'open')",
			workspace,
		); err != nil {
			t.Fatal(err)
		}
		query := store.SessionCatalogPageQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspace,
			Archive: store.SessionArchiveExclude, Sort: sessionCatalogSortRecent, Limit: 10,
			Columns: []string{"in_review"}, RepositoryKeys: map[string]string{workspace: "github.com/owner/repo"}}
		page, err := db.PageSessions(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 20 || len(page.Sessions) != 10 || page.Sessions[0].ID != "board-100" {
			t.Fatalf("first page = %#v", page)
		}
		last := page.Sessions[9]
		query.After = &store.SessionCatalogPosition{
			ID:          last.ID,
			PrimaryAt:   last.UpdatedAt,
			SecondaryAt: last.CreatedAt,
			CreatedAt:   last.CreatedAt,
		}
		page, err = db.PageSessions(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 20 || len(page.Sessions) != 10 || page.Sessions[0].ID != "board-110" {
			t.Fatalf("second page = %#v", page)
		}
		query.Search = "no-match"
		facets, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if facets.Facets.Board.InReview != 20 || facets.Facets.Board.Done != 100 {
			t.Fatalf("facets = %#v", facets)
		}
		query.After, query.Search = nil, ""
		query.DefaultBranches = map[string][]string{workspace: {"feat/review"}}
		page, err = db.PageSessions(ctx, query)
		if err != nil || page.Total != 0 {
			t.Fatalf("default branch cached PR returned %#v, %v", page, err)
		}
		query.DefaultBranches = nil
		query.RepositoryKeys[workspace] = "github.com/owner/other"
		page, err = db.PageSessions(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 0 {
			t.Fatalf("foreign repository returned %d sessions", page.Total)
		}
		for _, repositories := range []map[string]string{nil, {}} {
			query.RepositoryKeys = repositories
			page, err = db.PageSessions(ctx, query)
			if err != nil || page.Total != 0 {
				t.Fatalf("unknown repository used cached PR: total=%d error=%v", page.Total, err)
			}
			query.Columns = []string{store.SessionBoardDone}
			page, err = db.PageSessions(ctx, query)
			if err != nil || page.Total != 120 || len(page.Sessions) != 10 || page.Sessions[0].ID != "board-000" {
				t.Fatalf("unknown repository done page: total=%d rows=%d error=%v", page.Total, len(page.Sessions), err)
			}
			facets, err = db.SessionCatalogFacets(ctx, query)
			if err != nil || facets.Facets.Board.InReview != 0 || facets.Facets.Board.Done != 120 {
				t.Fatalf("unknown repository facets=%+v error=%v", facets.Facets, err)
			}
			query.Columns = []string{store.SessionBoardInReview}
		}
	})

	t.Run("Should preserve facets when pending input has no repository facts", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		workspace := registerWorkspaceForGlobalTests(t, db, "queue-board", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		info := sessionInfoForWorkspaceStateIndexTest("queue-board-session", workspace, globalDBSessionStateActive, at)
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
		query := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspace, Limit: 10, Sort: "recent",
		}
		before, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at)
   VALUES ('pending-board','queue-board-session','queued','queue','Continue','2026-11-01T12:00:00Z','2026-11-01T12:00:00Z')`,
		); err != nil {
			t.Fatal(err)
		}
		after, err := db.SessionCatalogFacets(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		if before.Facets.Board.Done != 1 || !reflect.DeepEqual(before, after) {
			t.Fatalf("facets changed: before=%+v after=%+v", before, after)
		}
	})
}

// BenchmarkSessionCatalogBoard measures the database owner with many repository-scoped rows.
func BenchmarkSessionCatalogBoard(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	query := store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveExclude,
		Sort: sessionCatalogSortRecent, Limit: 50, Columns: []string{"in_review"},
		RepositoryKeys: map[string]string{}, DefaultBranches: map[string][]string{},
	}
	for index := range 16 {
		id := fmt.Sprintf("ws-board-%02d", index)
		query.RepositoryKeys[id] = "github.com/owner/" + id
		query.DefaultBranches[id] = []string{"main", "master"}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES (?, ?, ?, '2026-10-26T00:00:00Z', '2026-10-26T00:00:00Z')`,
			id,
			"/"+id,
			id,
		); err != nil {
			b.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state) VALUES (?, ?, 'topic', 'open')`,
			id,
			query.RepositoryKeys[id],
		); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := db.db.ExecContext(
		ctx,
		`WITH RECURSIVE fixture(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i < 1023)
 INSERT INTO sessions(id,profile_id,workspace_id,agent_name,provider,state,branch,created_at,updated_at)
 SELECT printf('sess-board-%04d',i), ?, printf('ws-board-%02d',i%16), 'coder', 'claude', 'stopped', 'topic', '2026-10-26T00:00:00Z', '2026-10-26T00:00:00Z' FROM fixture`,
		store.DefaultProfileID,
	); err != nil {
		b.Fatal(err)
	}
	b.Run("Facets", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			facets, err := db.SessionCatalogFacets(b.Context(), query)
			if err != nil || facets.Facets.All != 1024 || facets.Facets.Board.InReview != 1024 {
				b.Fatalf("facets=%+v error=%v", facets.Facets, err)
			}
		}
	})
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			page, err := db.PageSessions(b.Context(), query)
			if err != nil || page.Total != 1024 || len(page.Sessions) != 50 {
				b.Fatalf("total=%d rows=%d error=%v", page.Total, len(page.Sessions), err)
			}
		}
	})
}

// BenchmarkSessionCatalogLocalBoard isolates the board path without hosted repository identity.
func BenchmarkSessionCatalogLocalBoard(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	if _, err := db.db.ExecContext(ctx, `WITH RECURSIVE fixture(i) AS (
 SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i < 4095)
 INSERT INTO sessions(id,profile_id,workspace_id,scope,agent_name,provider,state,branch,created_at,updated_at)
 SELECT printf('sess-local-%04d',i), ?, '', 'global', 'coder', 'claude', 'stopped', 'topic',
 '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z' FROM fixture`, store.DefaultProfileID); err != nil {
		b.Fatal(err)
	}
	query := store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveExclude,
		Sort: sessionCatalogSortRecent, Limit: 50, Columns: []string{store.SessionBoardDone},
	}
	logBenchmarkLocalBoardPlan(b, db, query)
	b.Run("Facets", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			facets, err := db.SessionCatalogFacets(ctx, query)
			if err != nil || facets.Facets.All != 4096 || facets.Facets.Board.Done != 4096 {
				b.Fatalf("facets=%+v error=%v", facets.Facets, err)
			}
		}
	})
	b.Run("Page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			page, err := db.PageSessions(ctx, query)
			if err != nil || page.Total != 4096 || len(page.Sessions) != 50 {
				b.Fatalf("total=%d rows=%d error=%v", page.Total, len(page.Sessions), err)
			}
		}
	})
}

// BenchmarkSessionListSupervisionReads measures the catalog reads one supervision pass repeats per child.
func BenchmarkSessionListSupervisionReads(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	if _, err := db.db.ExecContext(ctx, `WITH RECURSIVE fixture(i) AS (
 SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i < 1023)
 INSERT INTO sessions(id,profile_id,workspace_id,scope,agent_name,provider,state,parent_session_id,root_session_id,
 spawn_depth,lineage_kind,created_at,updated_at)
 SELECT printf('sess-sup-%04d',i), ?, '', 'global', 'coder', 'claude', 'stopped',
 CASE WHEN i % 64 = 0 THEN NULL ELSE printf('sess-sup-%04d', i - i % 64) END,
 CASE WHEN i % 64 = 0 THEN NULL ELSE printf('sess-sup-%04d', i - i % 64) END,
 CASE WHEN i % 64 = 0 THEN 0 ELSE 1 END, CASE WHEN i % 64 = 0 THEN '' ELSE 'spawn' END,
 '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z' FROM fixture`, store.DefaultProfileID); err != nil {
		b.Fatal(err)
	}
	b.Run("OwnerByID", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.ListSessions(ctx, store.SessionListQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, ID: "sess-sup-0513", Limit: 2,
			})
			if err != nil || len(rows) != 1 {
				b.Fatalf("rows=%d error=%v", len(rows), err)
			}
		}
	})
	b.Run("ChildrenByParent", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.ListSessions(ctx, store.SessionListQuery{
				ReadScope:       store.ReadScope{ProfileID: store.DefaultProfileID},
				ParentSessionID: "sess-sup-0512",
			})
			if err != nil || len(rows) != 63 {
				b.Fatalf("rows=%d error=%v", len(rows), err)
			}
		}
	})
}

func logBenchmarkLocalBoardPlan(b *testing.B, db *GlobalDB, query store.SessionCatalogPageQuery) {
	b.Helper()
	source, args, err := sessionCatalogPageSource(query)
	if err != nil {
		b.Fatal(err)
	}
	where, filterArgs, err := sessionCatalogPageFilters(query, "2026-11-01T00:00:00Z")
	if err != nil {
		b.Fatal(err)
	}
	statement := "EXPLAIN QUERY PLAN " + store.AppendWhere("SELECT COUNT(1) FROM "+source, where)
	rows, err := db.db.QueryContext(b.Context(), statement, append(args, filterArgs...)...)
	if err != nil {
		b.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			b.Error(err)
		}
	}()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			b.Fatal(err)
		}
		b.Log(detail)
	}
	if err := rows.Err(); err != nil {
		b.Fatal(err)
	}
}

func TestPendingInteractionDescendants(t *testing.T) {
	t.Parallel()
	t.Run("Should retain original identities and exclude unrelated sessions", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child-pending", parent, store.SubagentSpawnRole, now)
		registerSubagentSession(t, db, workspace, "grandchild-pending", "child-pending", store.SubagentSpawnRole, now)
		registerSubagentSession(t, db, workspace, "unrelated-pending", "", "worker", now)
		for _, id := range []string{parent, "child-pending", "grandchild-pending", "unrelated-pending"} {
			_, err := db.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
				InteractionID: "interaction-" + id, SessionID: id, Kind: store.PendingInteractionKindPermission,
				ProviderRequestID: "request-" + id, CreatedAt: now, ExpiresAt: new(now.Add(12 * time.Hour)),
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		direct, err := db.ListPendingInteractions(t.Context(), parent, nil)
		if err != nil || len(direct) != 1 {
			t.Fatalf("direct = %#v, %v", direct, err)
		}
		tree, err := db.ListDescendantPendingInteractions(t.Context(), parent, nil)
		if err != nil || len(tree) != 3 {
			t.Fatalf("tree = %#v, %v", tree, err)
		}
		for _, row := range tree {
			if row.ExpiresAt == nil || !row.ExpiresAt.Equal(now.Add(12*time.Hour)) {
				t.Fatalf("expiry = %v", row.ExpiresAt)
			}
			if row.SessionID == "unrelated-pending" || row.ProviderRequestID != "request-"+row.SessionID {
				t.Fatalf("unexpected interaction: %#v", row)
			}
		}
	})
}

// Invariant: the phone push replay sees every request that still waits for an answer and every transition of its
// window. Owner: SQLite catalog; canonical session attention suite.
func TestSessionAttentionReplay(t *testing.T) {
	t.Parallel()
	settle := func(t *testing.T, db *GlobalDB, id, status string, at time.Time) {
		t.Helper()
		transition := store.PendingInteractionTransition{InteractionID: id, Status: status, At: at}
		if status == store.PendingInteractionStatusResolved {
			transition.Resolution, transition.ResolvedBy = "allow_once", "operator"
		}
		if _, err := db.TransitionPendingInteraction(t.Context(), transition); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(t *testing.T, db *GlobalDB, session, id string, at time.Time) {
		t.Helper()
		if _, err := db.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID: id, SessionID: session, Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "request-" + id, Title: "Run " + id, CreatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		offline time.Duration
		renew   bool
	}{
		{"Should drop an unacknowledged reminder after a long outage", 26 * time.Hour, false},
		{"Should drop a renewed reminder after its original window", 23*time.Hour + time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, workspace, sessionID, created := subagentFixture(t)
			ctx := t.Context()
			q := sqlcgen.New(db.db)
			const id = "crq_offline"
			if err := q.AddCredentialRequest(ctx, sqlcgen.AddCredentialRequestParams{
				RequestID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspace, SessionID: sessionID,
				Subject: []byte("{}"), OfferedSeconds: "[]", FieldsJson: "[]", UseDigest: id,
				CreatedAt: created.Unix(), ExpiresAt: created.Add(72 * time.Hour).Unix(),
			}); err != nil {
				t.Fatal(err)
			}
			cfg := config.RemotePushConfig{Enabled: true, ReminderDelays: []string{"15m"}}
			var eventID string
			relayErr := errors.New("lost receipt")
			read := func(at time.Time, want bool) {
				t.Helper()
				rows, err := db.CredentialPushes(ctx, at.Add(-10*time.Minute))
				if err != nil || len(rows) != 1 || rows[0].RequestID != id || !rows[0].DecidedAt.IsZero() {
					t.Fatalf("expected one open request at %v, got %v, %v", at, rows, err)
				}
				calls := 0
				err = mobilepush.SendReminders(
					ctx,
					db,
					at,
					"computer",
					cfg,
					func(_ context.Context, event mobilepush.Event) error {
						calls++
						if event.Attempt != 1 || event.RequestID != id || event.EventID == "" ||
							eventID != "" && eventID != event.EventID || event.Seq != at.UnixMilli() {
							t.Fatalf("unexpected reminder at %v: %+v", at, event)
						}
						eventID = event.EventID
						return relayErr
					},
				)
				if want && (calls != 1 || !errors.Is(err, relayErr)) || !want && (calls != 0 || err != nil) {
					t.Fatalf("reminder at %v: %d calls, %v", at, calls, err)
				}
			}
			due := created.Add(15 * time.Minute)
			read(due, true)
			if tc.renew {
				read(due.Add(23*time.Hour), true)
			}
			read(due.Add(tc.offline), false)
			row, err := q.CredentialRequestByID(ctx, id)
			if err != nil || row.Status != credential.RequestPending {
				t.Fatalf("request = %s, error = %v", row.Status, err)
			}
			var state string
			const query = "SELECT state FROM request_reminders WHERE request_id=? AND step=1"
			if err := db.DB().QueryRowContext(ctx, query, id).Scan(&state); err != nil || state != "canceled" {
				t.Fatalf("reminder state = %s, error = %v", state, err)
			}
		})
	}
	t.Run(
		"Should renew only due credential reminders and preserve settlement during a late acknowledgement",
		func(t *testing.T) {
			t.Parallel()
			db, workspace, sessionID, created := subagentFixture(t)
			ctx := t.Context()
			q := sqlcgen.New(db.db)
			read := func(at time.Time) []store.RequestReminder {
				t.Helper()
				account := store.NewTurnWriteAccount()
				readCtx := store.WithWriteAttribution(ctx, store.WriteAttribution{Turn: account})
				rows, err := db.ReminderCandidates(readCtx, store.ReminderWindow{Now: at, FirstLimit: at.Unix()})
				writes, _ := account.Close()
				if err != nil || writes != 0 {
					t.Fatalf("read at %v: %d writes, %v", at, writes, err)
				}
				return rows
			}
			claim := func(event string, rows []store.RequestReminder, at time.Time) {
				t.Helper()
				if ok, err := db.ClaimReminders(ctx, event, rows, at); err != nil || !ok {
					t.Fatalf("claim %s: %v, %v", event, ok, err)
				}
			}
			if rows := read(created); len(rows) != 0 {
				t.Fatalf("empty window = %+v", rows)
			}
			for i, id := range []string{"crq_one", "crq_two"} {
				err := q.AddCredentialRequest(ctx, sqlcgen.AddCredentialRequestParams{
					RequestID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspace, SessionID: sessionID,
					Subject: []byte("{}"), OfferedSeconds: "[]", FieldsJson: "[]", UseDigest: id,
					CreatedAt: created.Unix() + int64(i), ExpiresAt: created.Add(time.Hour).Unix(),
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			due := created.Add(15 * time.Minute)
			initial := read(due.Add(-time.Second))
			if len(initial) != 2 || initial[0].Step != 0 || initial[1].Step != 0 {
				t.Fatalf("early reminders = %+v", initial)
			}
			claim("first-notices", initial, due.Add(-time.Second))
			if err := db.ConfirmReminder(ctx, "first-notices"); err != nil {
				t.Fatal(err)
			}
			rows := read(due)
			if len(rows) != 1 || rows[0].RequestID != "crq_one" || rows[0].Step != 1 ||
				!rows[0].DueAt.Equal(due) || rows[0].AgentName != "coder" {
				t.Fatalf("due reminders = %+v", rows)
			}
			claim("first", rows, due)
			second := due.Add(time.Second)
			rows = read(second)
			if len(rows) != 2 || rows[0].EventID != "first" || rows[1].RequestID != "crq_two" ||
				rows[1].Step != 1 || !rows[1].DueAt.Equal(second) {
				t.Fatalf("second reminder = %+v", rows)
			}
			claim("second", rows[1:], second)
			rows = read(due.Add(9 * time.Minute))
			if len(rows) != 2 || rows[0].EventID != "first" || !rows[0].DueAt.Equal(due) ||
				rows[1].EventID != "second" {
				t.Fatalf("unchanged reminders = %+v", rows)
			}
			if err := db.ConfirmReminder(ctx, "first"); err != nil {
				t.Fatal(err)
			}
			renewed := second.Add(10 * time.Minute)
			rows = read(renewed)
			if len(rows) != 1 || rows[0].RequestID != "crq_two" || rows[0].EventID != "second" ||
				!rows[0].DueAt.Equal(second) {
				t.Fatalf("renewed reminders = %+v", rows)
			}
			claim("second", rows, renewed)
			retry := read(renewed)
			if len(retry) != 1 || retry[0].EventID != "second" || !retry[0].ClaimedAt.Equal(second) {
				t.Fatalf("retry changed the first claim: %+v", retry)
			}
			if _, err := q.SettleCredentialRequest(ctx, sqlcgen.SettleCredentialRequestParams{
				Now: sql.NullInt64{
					Int64: renewed.Unix(),
					Valid: true,
				},
				ID:     "crq_two",
				Wanted: credential.RequestDenied,
				Actor:  credential.ActorOperator,
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.ConfirmReminder(ctx, "second"); err != nil {
				t.Fatal(err)
			}
			if rows := read(renewed); len(rows) != 0 {
				t.Fatalf("settled reminders = %+v", rows)
			}
			decisions, err := db.CredentialPushes(ctx, renewed)
			if err != nil || len(decisions) != 2 || !decisions[1].DecidedAt.Equal(renewed) {
				t.Fatalf("late acknowledgement changed settlement: %+v, %v", decisions, err)
			}
			for id, want := range map[string]string{"crq_one": "sent", "crq_two": "canceled"} {
				var state string
				const query = "SELECT state FROM request_reminders WHERE request_id=? AND step=1"
				if err := db.DB().QueryRowContext(ctx, query, id).Scan(&state); err != nil || state != want {
					t.Fatalf("stored reminder for %s = %s, %v", id, state, err)
				}
			}
		},
	)
	// UT-011: each session transition that keeps the request row must replay the original routing IDs.
	for _, transition := range []string{"archive", "profile move", "replacement"} {
		t.Run("Should replay a credential withdrawal after "+transition, func(t *testing.T) {
			t.Parallel()
			db, ws, id, _ := subagentFixture(t)
			ctx := t.Context()
			now := time.Now().UTC().Truncate(time.Second)
			const requestID = "crq_ended"
			err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
				return tx.Insert(credential.Request{
					RequestID: requestID, SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: ws,
					Subject: []byte("{}"), UseDigest: requestID, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			var decisions []credential.Change
			db.SetCredentialDecisionCommitSignal(
				func(_ context.Context, c credential.Change) { decisions = append(decisions, c) },
			)
			switch transition {
			case "archive":
				_, err = db.SetSessionArchived(ctx, ws, id, true)
			case "profile move":
				const profile = "01J00000000000000000000009"
				insertAttentionTestProfile(t, db, profile, "second")
				move := func() error {
					return db.withSessionEndTransaction(
						ctx,
						"move fixture session",
						[]string{id},
						func(exec globalSQLExecutor) error {
							_, err := exec.ExecContext(ctx, "UPDATE sessions SET profile_id=? WHERE id=?", profile, id)
							return err
						},
					)
				}
				// The production schema rejects an owner change before the credential trigger runs.
				if blocked := move(); blocked == nil || !strings.Contains(blocked.Error(), "profile_owner_immutable") ||
					len(decisions) != 0 {
					t.Fatalf("immutable profile: %v, decisions: %d", blocked, len(decisions))
				}
				// Isolate the session-end trigger in this disposable fixture to exercise a committed move.
				if _, err := db.DB().ExecContext(ctx, "DROP TRIGGER sessions_profile_owner_immutable"); err != nil {
					t.Fatal(err)
				}
				err = move()
			case "replacement":
				registerSubagentSession(t, db, ws, "successor", "", "", now)
				err = db.SessionRepo.withImmediateTransaction(
					ctx,
					"replace session",
					func(exec globalSQLExecutor) error {
						return replaceDerivedSource(ctx, exec, store.SessionDerivationReceipt{
							WorkspaceID: ws, ProfileID: store.DefaultProfileID, SourceSessionID: id,
							ChildSessionID: "successor", Kind: store.LineageKindContinue,
						})
					},
				)
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(decisions) != 1 || decisions[0].Request == nil || decisions[0].Request.RequestID != requestID ||
				decisions[0].Request.Status != credential.RequestCanceled || decisions[0].Request.ProfileID != store.DefaultProfileID {
				t.Fatalf("session decisions after %s: %+v", transition, decisions)
			}
			rows, err := db.CredentialPushes(ctx, now)
			if err != nil || len(rows) != 1 || rows[0].RequestID != requestID || rows[0].SessionID != id ||
				rows[0].ProfileID != store.DefaultProfileID || rows[0].WorkspaceID != ws || rows[0].DecidedAt.IsZero() {
				t.Fatalf("withdrawal after %s = %+v, %v", transition, rows, err)
			}
		})
	}
	t.Run("Should limit alerts to active mobile keys and include former keys only for withdrawal", func(t *testing.T) {
		t.Parallel()
		db, workspace, sessionID, now := subagentFixture(t)
		ctx := t.Context()
		q := sqlcgen.New(db.db)
		if err := q.AddCredentialRequest(ctx, sqlcgen.AddCredentialRequestParams{
			RequestID:      "crq_card",
			ProfileID:      store.DefaultProfileID,
			WorkspaceID:    workspace,
			SessionID:      sessionID,
			Subject:        []byte("{}"),
			OfferedSeconds: "[]",
			FieldsJson:     "[]",
			CreatedAt:      now.Unix(),
			ExpiresAt:      now.Add(time.Hour).Unix(),
		}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{credential.ApproverActive, credential.ApproverPending, credential.ApproverRevoked, "desktop"} {
			key := sqlcgen.AddCredentialKeyParams{
				KeyID:         id,
				DeviceID:      id,
				KeyThumbprint: id,
				DeviceKind:    "mobile",
				Proof:         "jws",
				Generation:    1,
				PublicKey:     []byte(id),
				Subject: []byte(
					"{}",
				),
				CreatedAt: now.Unix(),
				ExpiresAt: sql.NullInt64{Valid: true, Int64: now.Add(time.Minute).Unix()},
			}
			if id == "desktop" {
				key.DeviceKind, key.Proof, key.CredentialID = "desktop", "webauthn", sql.NullString{
					Valid:  true,
					String: id,
				}
			}
			if err := q.AddCredentialKey(ctx, key); err != nil {
				t.Fatal(err)
			}
			if id == credential.ApproverPending {
				continue
			}
			at := sql.NullInt64{Valid: true, Int64: now.Unix()}
			if n, err := q.ActivateCredentialKey(
				ctx,
				sqlcgen.ActivateCredentialKeyParams{KeyID: id, Now: at, ConfirmedAt: at, Generation: 1},
			); err != nil ||
				n != 1 {
				t.Fatalf("activate = %d, %v", n, err)
			}
			if id == credential.ApproverRevoked {
				if n, err := q.RevokeCredentialKey(
					ctx,
					sqlcgen.RevokeCredentialKeyParams{KeyID: id, RevokedAt: at},
				); err != nil ||
					n != 1 {
					t.Fatalf("revoke = %d, %v", n, err)
				}
			}
		}
		check := func(at time.Time, resolved bool, want ...string) {
			t.Helper()
			phones, err := db.CredentialPushPhones(ctx, "crq_card", at, resolved)
			slices.Sort(phones)
			if err != nil || !slices.Equal(phones, want) {
				t.Fatalf("phones = %v, %v, want %v", phones, err, want)
			}
		}
		check(now, false, credential.ApproverActive)
		check(now.Add(15*time.Minute), false, credential.ApproverActive)
		check(now.Add(time.Hour), false)
		check(now, true, credential.ApproverActive, credential.ApproverPending, credential.ApproverRevoked)
	})
	t.Run("Should return unanswered requests of any age and recent resolutions", func(t *testing.T) {
		t.Parallel()
		db, _, session, now := subagentFixture(t)
		since := now.Add(5 * time.Minute)
		for _, id := range []string{"a-pending", "b-orphaned", "c-resolved-before", "d-resolved-after"} {
			ask(t, db, session, id, now)
		}
		settle(t, db, "b-orphaned", store.PendingInteractionStatusOrphaned, now.Add(time.Minute))
		settle(t, db, "c-resolved-before", store.PendingInteractionStatusResolved, now.Add(4*time.Minute))
		settle(t, db, "d-resolved-after", store.PendingInteractionStatusResolved, now.Add(6*time.Minute))
		rows, err := db.ListSessionInteractionsSince(t.Context(), session, since)
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string, len(rows))
		for _, row := range rows {
			got[row.InteractionID] = row.Status
			if !row.CreatedAt.Equal(now) || row.Title != "Run "+row.InteractionID {
				t.Fatalf("interaction = %#v", row)
			}
		}
		want := map[string]string{"a-pending": "pending", "b-orphaned": "orphaned", "d-resolved-after": "resolved"}
		if !maps.Equal(got, want) {
			t.Fatalf("interactions = %v, want %v", got, want)
		}
	})
	t.Run("Should list the sessions that changed in the window, newest first", func(t *testing.T) {
		t.Parallel()
		db, workspace, idle, now := subagentFixture(t)
		since := now.Add(5 * time.Minute)
		for _, id := range []string{"asked", "answered", "settled"} {
			registerSubagentSession(t, db, workspace, id, "", "", now)
		}
		ask(t, db, idle, "idle", now)
		ask(t, db, "answered", "answered", now)
		ask(t, db, "asked", "asked", now.Add(6*time.Minute))
		settle(t, db, "answered", store.PendingInteractionStatusResolved, now.Add(7*time.Minute))
		if _, err := db.db.ExecContext(
			t.Context(),
			"UPDATE sessions SET attention_changed_at=? WHERE id='settled'",
			store.FormatTimestamp(now.Add(8*time.Minute)),
		); err != nil {
			t.Fatal(err)
		}
		want := []string{"settled", "answered", "asked"}
		got, err := db.RecentAttentionSessionIDs(t.Context(), since)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("sessions = %v, %v; want %v", got, err, want)
		}
	})
	t.Run("Should list every session of a busy window", func(t *testing.T) {
		t.Parallel()
		// Business Rule 26 replays every transition of the window, so no count of sessions cuts the list.
		db, workspace, _, now := subagentFixture(t)
		const busy = 501
		want := make([]string, 0, busy)
		for index := range busy {
			id := fmt.Sprintf("busy-%03d", index)
			registerSubagentSession(t, db, workspace, id, "", "", now)
			want = append(want, id)
		}
		if _, err := db.db.ExecContext(
			t.Context(),
			"UPDATE sessions SET attention_changed_at=? WHERE id LIKE 'busy-%'",
			store.FormatTimestamp(now.Add(time.Minute)),
		); err != nil {
			t.Fatal(err)
		}
		got, err := db.RecentAttentionSessionIDs(t.Context(), now.Add(30*time.Second))
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("sessions = %d, %v; want all %d", len(got), err, busy)
		}
	})
}

// Invariant: linked board/search reads fence cached repository facts and use a session-selective index.
// Owner: SQLite catalog; canonical session catalog suite, on a fresh migrated database without ANALYZE.
func TestSessionLinkedWorkCatalogReview(t *testing.T) {
	t.Parallel()
	t.Run("Should read only direct work for board and search candidates", func(t *testing.T) {
		t.Parallel()
		db, encoded := sessionWorkFamilyFixture(t)
		var ids []string
		if err := json.Unmarshal([]byte(encoded), &ids); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ids[0], "family-0001", "absent")
		rows, err := db.SessionWorkFamily(t.Context(), ids, false)
		if err != nil || len(rows) != 121 {
			t.Fatalf("direct rows = %d, error = %v, want 121 distinct roots", len(rows), err)
		}
		seen := make(map[string]bool)
		for _, row := range rows {
			if row.ID != row.RootID || !slices.Contains(ids, row.ID) || seen[row.ID] ||
				row.ProfileID != store.DefaultProfileID || row.WorkspaceID != "ws-family" || !row.HasBranch {
				t.Fatalf("unexpected direct work member %v", row)
			}
			seen[row.ID] = true
		}
	})
	// Invariant: family traversal seeks parents without statistics and preserves each requested root.
	t.Run("Should seek parent edges without SQLite statistics", func(t *testing.T) {
		t.Parallel()
		db, ids := sessionWorkFamilyFixture(t)
		recorder := &sessionFamilyQueryRecorder{DB: db.readDB}
		rows, err := sqlcgen.New(recorder).ReadSessionWorkFamily(t.Context(), sqlcgen.ReadSessionWorkFamilyParams{
			Ids: ids, IncludeDescendants: true,
		})
		if err != nil || len(rows) != 840 {
			t.Fatalf("family rows = %d, error = %v, want 840", len(rows), err)
		}
		counts := make(map[string]int)
		for _, row := range rows {
			counts[row.RootID]++
			if row.WorkspaceID != "ws-family" || row.ProfileID != store.DefaultProfileID {
				t.Fatalf("family crossed scope: %+v", row)
			}
		}
		if len(counts) != 120 {
			t.Fatalf("roots = %d, want 120", len(counts))
		}
		for root, count := range counts {
			if count != 7 {
				t.Fatalf("root %s has %d members, want 7", root, count)
			}
		}
		plan := explainQueryPlan(t, db.readDB, recorder.query, ids, true)
		t.Log(plan)
		if !strings.Contains(
			plan,
			"SEARCH s USING COVERING INDEX idx_sessions_parent (parent_session_id=? AND workspace_id=? AND profile_id=?)",
		) {
			t.Fatalf("family recursion does not seek the covering parent index: %s", plan)
		}
	})
	t.Run("Should fence stale facts and use the session index", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		ws := registerWorkspaceForGlobalTests(t, db, "review", t.TempDir())
		info := sessionInfoForWorkspaceStateIndexTest("review", ws, "stopped", time.Now())
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
		link := store.SessionWorkLink{
			SessionID:   info.ID,
			WorkspaceID: ws,
			Repository:  "example.com/a/old",
			Branch:      "topic",
			Provenance:  "user",
		}
		if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state,pr_number) VALUES (?,?,'topic','open',733)",
			ws,
			link.Repository,
		); err != nil {
			t.Fatal(err)
		}
		q := store.SessionCatalogPageQuery{
			ReadScope:      store.ReadScope{AllProfiles: true},
			WorkspaceID:    ws,
			Search:         "733",
			Sort:           sessionCatalogSortRecent,
			Limit:          10,
			RepositoryKeys: map[string]string{ws: "example.com/a/new"},
		}
		page, err := db.PageSessions(ctx, q)
		if err != nil || page.Total != 0 {
			t.Fatalf("stale cached search=%+v err=%v", page, err)
		}
		link.PRNumber = 733
		if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
			t.Fatal(err)
		}
		page, err = db.PageSessions(ctx, q)
		if err != nil || page.Total != 1 {
			t.Fatalf("explicit search=%+v err=%v", page, err)
		}
		// A bound default branch remains visible as branch-only work, never in review.
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,setup_state,created_at,updated_at) VALUES('review-main',?,?,'Main','main',?,'ready','manual','none','2026-11-02T00:00:00Z','2026-11-02T00:00:00Z')`,
			store.DefaultProfileID,
			ws,
			t.TempDir(),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			"UPDATE sessions SET worktree_id='review-main',branch='main' WHERE id=?",
			info.ID,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			"INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state,pr_number) VALUES (?,?,'main','open',900)",
			ws,
			q.RepositoryKeys[ws],
		); err != nil {
			t.Fatal(err)
		}
		q.Search = ""
		q.Columns = []string{"in_review"}
		q.DefaultBranches = map[string][]string{ws: {"main"}}
		page, err = db.PageSessions(ctx, q)
		if err != nil || page.Total != 0 {
			t.Fatalf("default branch review=%+v err=%v", page, err)
		}
		// The bound branch is searchable, but the projection never shows that branch's PR.
		for search, want := range map[string]int{"900": 0, "main": 1} {
			found := q
			found.Columns, found.Search = nil, search
			page, err = db.PageSessions(ctx, found)
			if err != nil || page.Total != want {
				t.Fatalf("default branch search %q total=%d want=%d err=%v", search, page.Total, want, err)
			}
		}
		source, args, err := sessionCatalogBoardSource(q.RepositoryKeys, nil)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.db.QueryContext(ctx, "EXPLAIN QUERY PLAN SELECT id, board_link_open FROM "+source, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		found := false
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			t.Log(detail)
			if strings.Contains(detail, "SEARCH l USING INDEX sqlite_autoindex_session_work_links_1 (session_id=") {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Fatal("linked board lookup did not select the session index")
		}
	})
}

type sessionFamilyQueryRecorder struct {
	*sql.DB
	query string
}

func (r *sessionFamilyQueryRecorder) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	r.query = query
	return r.DB.QueryContext(ctx, query, args...)
}

// sessionWorkFamilyFixture seeds 120 seven-member trees without statistics and with upgraded index order.
func sessionWorkFamilyFixture(tb testing.TB) (*GlobalDB, string) {
	tb.Helper()
	ctx := tb.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(tb.TempDir(), GlobalDatabaseName))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			tb.Error(err)
		}
	})
	if err := db.checkpoint.Close(ctx); err != nil {
		tb.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `
INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
VALUES ('ws-family','/fixture-family','Family','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z');
WITH RECURSIVE fixture(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i < 839)
INSERT INTO sessions(id,profile_id,workspace_id,agent_name,provider,state,parent_session_id,lineage_kind,name,created_at,updated_at)
SELECT printf('family-%04d',i), '00000000000000000000000000', 'ws-family', 'coder', 'codex', 'active',
 CASE WHEN i%7=0 THEN NULL ELSE printf('family-%04d',i-i%7+(i%7-1)/2) END,
 CASE WHEN i%7=0 THEN '' ELSE 'spawn' END, printf('Family member %d',i),
 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z' FROM fixture;
DROP TABLE IF EXISTS sqlite_stat1;`); err != nil {
		tb.Fatal(err)
	}
	// Upgrades can recreate catalog indexes after the parent index, unlike a fresh schema.
	var indexDDL string
	if err := db.db.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name='idx_sessions_profile_catalog_recent'").
		Scan(&indexDDL); err != nil {
		tb.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, "DROP INDEX idx_sessions_profile_catalog_recent;"+indexDDL); err != nil {
		tb.Fatal(err)
	}
	// Reload planner state after removing statistics, including connections opened by the fixture seed.
	db.readDB.SetMaxIdleConns(0)
	db.readDB.SetMaxIdleConns(8)
	var count int
	if err := db.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name='sqlite_stat1'").
		Scan(&count); err != nil ||
		count != 0 {
		tb.Fatalf("statistics tables = %d, error = %v, want none", count, err)
	}
	var ids string
	if err := db.db.QueryRowContext(ctx, "SELECT json_group_array(id) FROM sessions WHERE parent_session_id IS NULL").
		Scan(&ids); err != nil {
		tb.Fatal(err)
	}
	return db, ids
}

// BenchmarkSessionWorkFamily measures a complete batched family read without planner statistics.
func BenchmarkSessionWorkFamily(b *testing.B) {
	db, ids := sessionWorkFamilyFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		rows, err := db.SessionRepo.readQueries.ReadSessionWorkFamily(b.Context(), sqlcgen.ReadSessionWorkFamilyParams{
			Ids: ids, IncludeDescendants: true,
		})
		if err != nil || len(rows) != 840 {
			b.Fatalf("family rows = %d, error = %v, want 840", len(rows), err)
		}
	}
}

// Invariant: status summaries preserve scoped counts and archive semantics without rich hydration.
// Owner: session catalog; canonical suite: global_db_session_index_test.go.
func TestSessionCatalogSummaries(t *testing.T) {
	t.Run("Should preserve exact scoped status and bounded failure details", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		workspace := registerWorkspaceForGlobalTests(t, db, "summary", filepath.Join(t.TempDir(), "workspace"))
		at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
		for i := range 20 {
			state := "stopped"
			if i >= 14 {
				state = "active"
			}
			info := sessionInfoForWorkspaceStateIndexTest(fmt.Sprintf("summary-%02d", i), workspace, state, at)
			info.UpdatedAt = at.Add(time.Duration(i) * time.Minute)
			if i < 14 {
				kind := store.FailureProcess
				if i < 3 {
					kind = store.FailureCanceled
				}
				info.Failure = &store.SessionFailure{Kind: kind, Summary: "bounded failure detail"}
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
		}
		const foreignProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if _, err := db.db.ExecContext(
			ctx,
			`INSERT INTO profiles (id,name,color,icon,state,created_at) VALUES (?, 'foreign','#8E8EB5','circle','active',?)`,
			foreignProfile,
			store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		foreign := sessionInfoForWorkspaceStateIndexTest("summary-foreign", workspace, "stopped", at)
		foreign.ProfileID = foreignProfile
		foreign.UpdatedAt = at.Add(time.Hour)
		foreign.Failure = &store.SessionFailure{Kind: store.FailureProtocol, Summary: "foreign profile failure"}
		if err := db.RegisterSession(ctx, &foreign); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE sessions SET archived_at=? WHERE id='summary-13'`,
			formatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		for _, sql := range []string{
			"UPDATE sessions SET pending_permission_count=1 WHERE id='summary-14'",
			"UPDATE sessions SET pending_clarify_count=1 WHERE id='summary-15'",
			`UPDATE sessions SET activity_json='{"turn_id":"active-turn"}' WHERE id='summary-16'`,
			"UPDATE sessions SET ended_early_turn_id='early' WHERE id='summary-17'",
			"UPDATE sessions SET stall_state='" + store.SessionStallStateDetected + "' WHERE id='summary-18'",
			"UPDATE sessions SET last_settled_revision=1 WHERE id='summary-19'",
		} {
			if _, err := db.db.ExecContext(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.SessionStatusRows(ctx, store.ReadScope{AllProfiles: true})
		if err != nil || len(rows) != 21 {
			t.Fatalf("status rows=%d, %v", len(rows), err)
		}
		if rows[foreign.ID] == nil || rows[foreign.ID].ProfileID != foreignProfile ||
			rows[foreign.ID].WorkspaceID != workspace {
			t.Fatalf("foreign owner = %+v", rows[foreign.ID])
		}
		if rows["summary-14"].Attention.PendingPermissionCount != 1 ||
			rows["summary-15"].Attention.PendingClarifyCount != 1 ||
			rows["summary-17"].Attention.EndedEarlyTurnID != "early" ||
			rows["summary-19"].Attention.LastSettledRevision != 1 {
			t.Fatalf("narrow attention rows=%+v", rows)
		}
		scoped, err := db.SessionStatusRows(ctx, store.ReadScope{ProfileID: store.DefaultProfileID})
		if err != nil || len(scoped) != 20 || scoped[foreign.ID] != nil {
			t.Fatalf("scoped rows=%d, foreign owner=%+v, %v", len(scoped), scoped[foreign.ID], err)
		}
		rows["summary-14"].Attention.PendingPermissionCount = 0
		if row := scoped["summary-14"]; row == nil || row.Attention.PendingPermissionCount != 1 ||
			row.WorkspaceID != workspace || row.ProfileID != store.DefaultProfileID {
			t.Fatalf("scoped status changed across reads: %+v", row)
		}
		failures, err := db.SessionFailureSummary(ctx, store.ReadScope{ProfileID: store.DefaultProfileID})
		if err != nil {
			t.Fatal(err)
		}
		if failures.Total != 14 || failures.ByKind[store.FailureProcess] != 11 ||
			failures.ByKind[store.FailureCanceled] != 3 ||
			len(failures.Recent) != 10 {
			t.Fatalf("failure summary=%+v", failures)
		}
		for i, info := range failures.Recent {
			if info.ID != fmt.Sprintf("summary-%02d", 13-i) || info.Failure.Summary != "bounded failure detail" {
				t.Fatalf("recent[%d]=%+v", i, info)
			}
		}
		allFailures, err := db.SessionFailureSummary(ctx, store.ReadScope{AllProfiles: true})
		if err != nil || allFailures.Total != 15 || allFailures.ByKind[store.FailureProtocol] != 1 ||
			len(allFailures.Recent) != 10 || allFailures.Recent[0].ID != foreign.ID {
			t.Fatalf("all-profile failures=%+v, %v", allFailures, err)
		}
		window, err := db.SessionFailuresSince(
			ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, at.Add(2*time.Minute),
		)
		if want := []store.SessionFailureCount{
			{Kind: store.FailureCanceled, Count: 1, LastAt: at.Add(2 * time.Minute)},
			{Kind: store.FailureProcess, Count: 11, LastAt: at.Add(13 * time.Minute)},
		}; err != nil || !slices.Equal(window, want) {
			t.Fatalf("failure window=%+v, %v; want %+v", window, err, want)
		}
		use, err := db.SessionUseSince(ctx, store.ReadScope{AllProfiles: true}, at.Add(30*time.Minute))
		if want := []store.SessionUse{
			{AgentName: foreign.AgentName, Provider: foreign.Provider, LastAt: foreign.UpdatedAt},
		}; err != nil || !slices.Equal(use, want) {
			t.Fatalf("session use=%+v, %v; want %+v", use, err, want)
		}
		// Corruption in an unrelated rich field cannot force a full session decode for aggregates.
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE sessions SET acp_options_json='{}' WHERE id='summary-00'`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SessionFailureSummary(ctx, store.ReadScope{AllProfiles: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SessionStatusRows(ctx, store.ReadScope{AllProfiles: true}); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name    string
			scope   store.ReadScope
			message string
		}{
			{"Should reject a missing profile", store.ReadScope{}, "scoped read requires profile id"},
			{
				"Should reject a profile on an aggregate read",
				store.ReadScope{ProfileID: store.DefaultProfileID, AllProfiles: true},
				"aggregate read forbids profile id",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := db.SessionFailureSummary(ctx, tc.scope)
				if !errors.Is(err, store.ErrReadScopeInvalid) || !strings.Contains(err.Error(), tc.message) {
					t.Fatalf("failure scope error = %v, want ErrReadScopeInvalid containing %q", err, tc.message)
				}
				_, err = db.SessionStatusRows(ctx, tc.scope)
				if !errors.Is(err, store.ErrReadScopeInvalid) || !strings.Contains(err.Error(), tc.message) {
					t.Fatalf("status scope error = %v, want ErrReadScopeInvalid containing %q", err, tc.message)
				}
				_, failureErr := db.SessionFailuresSince(ctx, tc.scope, at)
				_, useErr := db.SessionUseSince(ctx, tc.scope, at)
				if !errors.Is(failureErr, store.ErrReadScopeInvalid) || !errors.Is(useErr, store.ErrReadScopeInvalid) {
					t.Fatalf("window scope errors = %v, %v; want ErrReadScopeInvalid", failureErr, useErr)
				}
			})
		}
	})
}

type labelPageProbe struct {
	globalSQLExecutor
	reads         int
	rankedSQL     string
	rankedArgs    []any
	candidateSQL  string
	candidateArgs []any
	selectionIDs  []string
}

func (p *labelPageProbe) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	p.reads++
	if strings.Contains(query, "ReadSelectedLabels") {
		var ids []string
		if err := json.Unmarshal([]byte(args[0].(string)), &ids); err != nil {
			return nil, err
		}
		p.selectionIDs = append(p.selectionIDs, ids...)
	}
	if strings.Contains(query, "dense_rank()") {
		p.rankedSQL = query
		p.rankedArgs = args
	}
	return p.globalSQLExecutor.QueryContext(ctx, query, args...)
}
func (p *labelPageProbe) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	p.reads++
	if strings.Contains(query, "WITH RECURSIVE seeds") && strings.Contains(query, "session_label_assignments") {
		p.candidateSQL, p.candidateArgs = query, args
	}
	return p.globalSQLExecutor.QueryRowContext(ctx, query, args...)
}

func TestSessionLabelPopulation(t *testing.T) {
	t.Parallel()
	t.Run("Should keep live row keys and cursor order when projecting labels", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		priority := f.label("Priority", nil)
		f.seed("A", priority)
		live := f.seed("B", priority)
		f.seed("C", priority)
		stamp := store.FormatTimestamp(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: live.ProfileID}, WorkspaceID: live.WorkspaceID,
			Limit: 1, Folder: store.SessionCatalogRootFolder, ExcludeIDs: []string{live.SessionID},
			Overlay: &store.SessionCatalogOverlay{LabelLive: []store.LabelLiveRow{{
				ID: live.SessionID, Profile: live.ProfileID, Workspace: live.WorkspaceID, Match: true,
				Badge: "running", Created: stamp, Primary: stamp, Secondary: stamp, Title: "aaa",
			}}},
		}
		for _, sort := range []string{"created", "recent", "last_activity", "navigator", "attention", "name"} {
			q.Sort = sort
			q.After = nil
			var ids []string
			for range 3 {
				q.Labels = &store.LabelQuery{Include: true, View: "rows"}
				page, err := f.db.PageSessions(ctx, q)
				if err != nil || page.Total != 3 || len(page.Sessions) != 1 || page.Working != 1 {
					t.Fatalf("%s projected page=%+v error=%v", sort, page, err)
				}
				// All roots have this label. The owner walk must give the same cut and continuation.
				q.Labels = &store.LabelQuery{View: "rows", Positive: []string{priority}}
				owners, err := f.db.PageSessions(ctx, q)
				id := page.Sessions[0].ID
				if err != nil || len(owners.Sessions) != 1 || owners.Sessions[0].ID != id ||
					!reflect.DeepEqual(owners.Labels.Next, page.Labels.Next) || page.Labels.Members[id].RootID != id ||
					slices.Contains(ids, id) {
					t.Fatalf("%s owner page=%+v projected page=%+v ids=%v error=%v", sort, owners, page, ids, err)
				}
				ids = append(ids, id)
				q.After = page.Labels.Next
			}
			if q.After != nil || ids[0] != live.SessionID {
				t.Fatalf("%s got %v, cursor=%v", sort, ids, q.After)
			}
		}
	})
	t.Run("Should preserve label buckets and cursors when the page omits live and durable counts", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		f.seed("A", high)
		live := f.seed("B", high)
		if _, err := f.db.DB().
			ExecContext(ctx, "UPDATE sessions SET pending_clarify_count=1 WHERE id='A'"); err != nil {
			t.Fatal(err)
		}
		stamp := store.FormatTimestamp(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: live.ProfileID}, WorkspaceID: live.WorkspaceID,
			Sort: "created", Limit: 1, Labels: &store.LabelQuery{View: "threads", GroupBy: group.ID},
			ExcludeIDs: []string{live.SessionID},
			Overlay: &store.SessionCatalogOverlay{LabelLive: []store.LabelLiveRow{{
				ID: live.SessionID, Profile: live.ProfileID, Workspace: live.WorkspaceID, Match: true,
				Badge: "running", Created: stamp, Primary: stamp, Secondary: stamp,
			}}},
		}
		head, err := f.db.PageSessions(ctx, q)
		if err != nil || head.Total != 2 || head.Working != 1 || head.NeedsYou != 1 ||
			!slices.Equal(sessionIDsFromInfos(head.Sessions), []string{"B"}) ||
			head.Labels.Next == nil || head.Labels.Next.LabelTuple != fmt.Sprintf(`[%q,"B"]`, stamp) ||
			len(head.Labels.Buckets) != 2 || head.Labels.Buckets[0].Total != 2 {
			t.Fatalf("first page %+v, err %v", head, err)
		}
		q.SkipTotal = true
		skipped, err := f.db.PageSessions(ctx, q)
		if err != nil || skipped.Working != 0 || skipped.NeedsYou != 0 ||
			!slices.Equal(sessionIDsFromInfos(skipped.Sessions), []string{"B"}) ||
			!reflect.DeepEqual(skipped.Labels.Next, head.Labels.Next) ||
			!reflect.DeepEqual(skipped.Labels.Buckets, head.Labels.Buckets) {
			t.Fatalf("first page without counts %+v, err %v", skipped, err)
		}
		legacy := *head.Labels.Next
		legacy.LabelTuple = ""
		q.After = &legacy
		tail, err := f.db.PageSessions(ctx, q)
		if err != nil || tail.Working != 0 || tail.NeedsYou != 0 || tail.Labels.Next != nil ||
			!slices.Equal(sessionIDsFromInfos(tail.Sessions), []string{"A"}) ||
			!reflect.DeepEqual(tail.Labels.Buckets, head.Labels.Buckets) {
			t.Fatalf("digest-only continuation %+v, err %v", tail, err)
		}
	})
	t.Run("Should filter pinned label rows by badge without counting signals", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		for _, id := range []string{"waiting", "stopped"} {
			root := f.seed(id)
			if _, err := f.db.PinSession(ctx, root.WorkspaceID, root.SessionID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.db.DB().
			ExecContext(ctx, "UPDATE sessions SET pending_permission_count=1 WHERE id='waiting'"); err != nil {
			t.Fatal(err)
		}
		page, err := f.db.PageSessions(ctx, store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: f.scope.ProfileID}, WorkspaceID: f.scope.WorkspaceID,
			Sort: "pinned", Pinned: store.SessionPinnedOnly, Limit: 1,
			Badges: []string{"waiting-for-auth"}, Labels: &store.LabelQuery{Include: true},
		})
		if err != nil || page.Total != 1 || page.Working != 0 || page.NeedsYou != 0 ||
			page.Labels.Next != nil || !slices.Equal(sessionIDsFromInfos(page.Sessions), []string{"waiting"}) {
			t.Fatalf("filtered pins %+v, err %v", page, err)
		}
	})
	t.Run("Should keep the same number of reads when unrelated roots grow beyond the first page", func(t *testing.T) {
		t.Parallel()
		f := newSessionLabelFixture(t)
		ctx := t.Context()
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		low := f.label("Low", &group.ID)
		root := f.seed("zz-selected", high)
		projection := store.LabelQuery{Include: true}
		filtered := store.LabelQuery{SortGroup: group.ID, Positive: []string{high}}
		bucket := store.LabelQuery{SortGroup: group.ID, GroupBy: group.ID, Bucket: high}
		grouped := store.LabelQuery{SortGroup: group.ID, GroupBy: group.ID, View: "threads"}
		negative := store.LabelQuery{Negative: []string{low}, View: "threads"}
		readPage := func(labels store.LabelQuery, total int, pinned store.SessionPinnedFilter) int {
			t.Helper()
			tx, err := f.db.ReadDB().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			probe := &labelPageProbe{globalSQLExecutor: tx}
			sort := "created"
			if pinned == store.SessionPinnedOnly {
				sort = "pinned"
			} else if labels.SortGroup != "" {
				sort = "label"
			}
			page, err := readLabelPage(
				ctx,
				probe,
				store.SessionCatalogPageQuery{
					ReadScope:   store.ReadScope{ProfileID: root.ProfileID},
					WorkspaceID: root.WorkspaceID,
					Sort:        sort,
					Limit:       1,
					Labels:      &labels, Pinned: pinned,
				},
				time.Now().UTC(),
			)
			if closeErr := tx.Rollback(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil || page.Total != total || len(page.Sessions) != 1 || page.Sessions[0].ID != root.SessionID {
				t.Fatalf("bounded read %+v %v", page, err)
			}
			plan := explainQueryPlan(t, f.db.DB(), probe.rankedSQL, probe.rankedArgs...)
			if !strings.Contains(plan, "MATERIALIZE numbered") ||
				strings.Contains(plan, "SCAN session_label_assignments") {
				t.Fatalf("unexpected membership plan %s", plan)
			}
			if !slices.Equal(probe.selectionIDs, []string{root.SessionID}) {
				t.Fatalf("materialized unrelated owner assignments for %+v: %v", labels, probe.selectionIDs)
			}
			for _, arg := range probe.rankedArgs {
				if value, ok := arg.(string); ok && strings.Contains(value, "unrelated-") {
					t.Fatalf("round-tripped an unrelated rank for %+v", labels)
				}
			}
			if labels.GroupBy != "" && labels.Bucket == "" {
				b := page.Labels.Buckets
				if len(b) != 3 || b[0].Total != 1 || b[1].Total+b[2].Total != total-1 {
					t.Fatalf("grouped counts %+v for %d owners", b, total)
				}
			}
			if len(labels.Positive) > 0 || labels.Bucket != "" {
				edges := explainQueryPlan(t, f.db.DB(), probe.candidateSQL, probe.candidateArgs...)
				if !strings.Contains(edges, "idx_session_label_assignments") ||
					strings.Contains(edges, "SCAN session_label_assignments") {
					t.Fatalf("expected indexed assignment candidates: %s", edges)
				}
			}
			return probe.reads
		}
		read := func(labels store.LabelQuery, total int) int {
			t.Helper()
			return readPage(labels, total, "")
		}
		counts := func(rows, threads, excluded int) [5]int {
			t.Helper()
			return [5]int{
				read(projection, rows),
				read(filtered, 1),
				read(bucket, 1),
				read(grouped, threads),
				read(negative, threads-excluded),
			}
		}
		before := counts(1, 1, 0)
		for i := range 32 {
			f.seed(fmt.Sprintf("unrelated-%02d", i))
		}
		if after := counts(33, 33, 0); after != before || slices.Contains(before[:], 0) {
			t.Fatalf("reads before %v after %v", before, after)
		}
		if _, err := f.db.DB().ExecContext(ctx, `UPDATE sessions SET parent_session_id='unrelated-00',
			root_session_id='unrelated-00', lineage_kind='spawn', spawn_depth=1, spawn_role='worker'
			WHERE id='unrelated-01'`); err != nil {
			t.Fatal(err)
		}
		if after := counts(33, 32, 0); after != before {
			t.Fatalf("reads grew after adding a child: %v to %v", before, after)
		}
		f.seed("unrelated-low", low)
		if after := counts(34, 33, 1); after != before {
			t.Fatalf("reads grew after adding an excluded owner: %v to %v", before, after)
		}
		// Cross the indexed candidate batch with matching owners. The same
		// limit-one page must never send all assignments or ranks through Go.
		for i := range 64 {
			f.seed(fmt.Sprintf("unrelated-high-%02d", i), high)
		}
		if read(filtered, 65) != before[1] || read(bucket, 65) != before[2] {
			t.Fatal("dense selection changed the number of SQL reads")
		}
		if _, err := f.db.PinSession(ctx, root.WorkspaceID, root.SessionID); err != nil {
			t.Fatal(err)
		}
		readPage(projection, 1, store.SessionPinnedOnly)
		q := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: root.ProfileID},
			WorkspaceID: root.WorkspaceID,
			Sort:        "label",
			Limit:       1,
			Labels:      &grouped,
			Overlay: &store.SessionCatalogOverlay{FacetIDs: []string{root.SessionID},
				LabelLive: []store.LabelLiveRow{
					{ID: root.SessionID, Profile: root.ProfileID, Workspace: root.WorkspaceID, Match: true},
				}},
		}
		facets, err := f.db.SessionCatalogFacets(ctx, q)
		if err != nil || facets.Facets.All != 97 ||
			!maps.Equal(facets.Labels.Eligible, map[string]bool{root.SessionID: true}) {
			t.Fatalf("durable chips %d, live eligibility %+v, err %v", facets.Facets.All, facets.Labels.Eligible, err)
		}
		if b := facets.Labels.Buckets; len(b) != 3 || b[0].Total != 65 || b[1].Total != 1 || b[2].Total != 31 {
			t.Fatalf("dense grouped totals %+v", b)
		}
		t.Logf("projection, filtered, bucket, grouped and negative-only reads before and after growth: %v", before)
	})
	t.Run("Should bridge a deleted continuation only within the same workspace and profile", func(t *testing.T) {
		t.Parallel()
		f := newSessionLabelFixture(t)
		ctx := t.Context()
		high := f.label("High", nil)
		root := f.seed("R", high)
		f.seed("child")
		final := f.seed("final")
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := f.db.DB().ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(
			"UPDATE sessions SET parent_session_id='R',lineage_kind='spawn',spawn_role='worker',root_session_id='R',spawn_depth=1 WHERE id='child'",
		)
		exec(
			"UPDATE sessions SET parent_session_id='gone',lineage_kind='continue',root_session_id='R',origin_agent_name='coder',spawn_depth=2 WHERE id='final'",
		)
		exec(
			"INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,source_session_id,child_session_id,kind,outcome_json,created_at,child_deleted_at) VALUES(?,'key',?,'hash','child','gone','continue','{}','2026-12-10T00:00:00Z','2026-12-11T00:00:00Z')",
			root.WorkspaceID,
			root.ProfileID,
		)
		_, err := f.db.RootLabels(ctx, final)
		if got := assertLabelFailure(t, err, "root_required"); got.Details["root_id"] != "R" {
			t.Fatalf("receipt ownership %+v", got)
		}
		page, err := f.db.PageSessions(
			ctx,
			store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: root.ProfileID},
				WorkspaceID: root.WorkspaceID,
				Sort:        "created",
				Limit:       1,
				Labels:      &store.LabelQuery{View: "threads", Positive: []string{high}},
			},
		)
		if err != nil || len(page.Sessions) != 3 || page.Labels.Members["final"].RootID != "R" {
			t.Fatalf("receipt page %+v %v", page, err)
		}
		broad := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: root.ProfileID}, WorkspaceID: root.WorkspaceID,
			Sort: "created", Limit: 1, Labels: &store.LabelQuery{View: "threads"},
		}
		page, err = f.db.PageSessions(ctx, broad)
		if err != nil || page.Total != 1 || len(page.Sessions) != 3 || page.Labels.Members["final"].RootID != "R" {
			t.Fatalf("all-thread receipt projection %+v %v", page, err)
		}
		broad.Labels.Negative = []string{high}
		if denied, e := f.db.PageSessions(ctx, broad); e != nil || denied.Total != 0 || len(denied.Sessions) != 0 {
			t.Fatalf("excluded owner admitted a descendant %+v %v", denied, e)
		}
		broad.Labels.Negative = nil
		broad.Overlay = &store.SessionCatalogOverlay{LabelHidden: []string{"R"}}
		if denied, e := f.db.PageSessions(ctx, broad); e != nil || denied.Total != 0 || len(denied.Sessions) != 0 {
			t.Fatalf("hidden owner admitted a descendant %+v %v", denied, e)
		}
		broad.Overlay = nil
		checkPins := func(want string) {
			t.Helper()
			scopes, err := f.db.SessionPinScopes(ctx, []string{"child", "gone", "final"})
			if _, leaked := scopes["gone"]; err != nil || leaked || scopes["final"].RootID != want {
				t.Errorf(
					"receipt pin scopes %+v, err %v, want final carried by %q without tombstone",
					scopes,
					err,
					want,
				)
			}
		}
		if _, err := f.db.PinSession(ctx, root.WorkspaceID, "child"); err != nil {
			t.Fatal(err)
		}
		checkPins("") // A continuation sits beside a directly pinned source.
		if _, err := f.db.PinSession(ctx, root.WorkspaceID, "R"); err != nil {
			t.Fatal(err)
		}
		checkPins("R")
		if _, err := f.db.PinSession(ctx, root.WorkspaceID, "final"); err != nil {
			t.Fatal(err)
		}
		checkPins("R") // Even an inner pin belongs to the outer pin.
		const foreign = "00000000000000000000000001"
		exec(
			`INSERT INTO profiles (id,name,color,icon,state,created_at) VALUES (?, 'other','#E8572A','circle','active',?)`,
			foreign,
			store.FormatTimestamp(time.Now()),
		)
		exec("UPDATE session_derivations SET profile_id=? WHERE child_session_id='gone'", foreign)
		checkPins("final")
		exec("UPDATE session_derivations SET profile_id=? WHERE child_session_id='gone'", root.ProfileID)
		other := registerWorkspaceForGlobalTests(t, f.db, "second", t.TempDir())
		exec("UPDATE session_derivations SET workspace_id=? WHERE child_session_id='gone'", other)
		checkPins("final")
		if scoped, e := f.db.PageSessions(
			ctx,
			broad,
		); e != nil || scoped.Total != 1 || len(scoped.Sessions) != 2 ||
			scoped.Labels.Members["final"].RootID != "" {
			t.Fatalf("foreign receipt changed the authorized population %+v %v", scoped, e)
		}
		_, err = f.db.ChangeRootLabels(
			ctx,
			final,
			store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: f.revision, Add: []string{high}},
		)
		if failure := assertLabelFailure(t, err, "not_found"); failure.Details["root_id"] != "" {
			t.Fatalf("cross-project disclosure %+v", failure)
		}
	})
	t.Run("Should keep independent pin ancestry and visible shelf members through filtered reads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		high := f.label("High", nil)
		root := f.seed("R", high)
		for _, id := range []string{"C", "G", "F", "K", "T", "S", "H"} {
			f.seed(id)
		}
		for _, edge := range []struct{ id, parent, kind, role string }{{"C", "R", "spawn", "worker"}, {"G", "C", "spawn", "worker"}, {"F", "C", "fork", ""}, {"K", "C", "continue", ""}, {"T", "R", "continue", ""}, {"S", "R", "spawn", "subagent"}, {"H", "R", "side", ""}} {
			if _, err := f.db.DB().
				ExecContext(ctx, "UPDATE sessions SET parent_session_id=?,lineage_kind=?,spawn_role=?,root_session_id='R',origin_agent_name=CASE id WHEN 'C' THEN '' WHEN 'G' THEN '' WHEN 'S' THEN '' ELSE 'coder' END,spawn_depth=CASE id WHEN 'G' THEN 2 ELSE 1 END WHERE id=?", edge.parent, edge.kind, edge.role, edge.id); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range []string{"C", "G", "K", "S"} {
			_, err := f.db.RootLabels(ctx, f.owner(id))
			if got := assertLabelFailure(t, err, "root_required"); got.Details["root_id"] != "R" {
				t.Fatalf("owner %v", got)
			}
		}
		for _, id := range []string{"T", "F"} {
			v, err := f.db.RootLabels(ctx, f.owner(id))
			if err != nil || len(v.LabelIDs) != 0 || v.RootID != id {
				t.Fatalf("independent %+v %v", v, err)
			}
		}
		q := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: root.ProfileID},
			WorkspaceID: root.WorkspaceID,
			Archive:     store.SessionArchiveExclude,
			Limit:       1,
			Sort:        "created",
			Labels:      &store.LabelQuery{View: "threads", Positive: []string{high}},
		}
		check := func(query store.SessionCatalogPageQuery, want ...string) {
			t.Helper()
			page, err := f.db.PageSessions(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, row := range page.Sessions {
				ids = append(ids, row.ID)
				v := page.Labels.Members[row.ID]
				if v.RootID != "R" || row.ID != "R" && v.Labels != nil {
					t.Fatalf("member %s %+v", row.ID, v)
				}
			}
			slices.Sort(ids)
			if !slices.Equal(ids, want) || page.Total != min(1, len(want)) {
				t.Fatalf(
					"sort %s pinned %s shelf %s got %v total %d want %v",
					query.Sort,
					query.Pinned,
					query.Archive,
					ids,
					page.Total,
					want,
				)
			}
		}
		broad := q
		broad.Limit = 5
		broad.Labels = &store.LabelQuery{View: "threads"}
		all, err := f.db.PageSessions(ctx, broad)
		if err != nil || all.Total != 3 || len(all.Sessions) != 7 || all.Labels.Members["F"].RootID != "F" ||
			all.Labels.Members["T"].RootID != "T" ||
			all.Labels.Members["K"].RootID != "R" ||
			all.Labels.Members["S"].RootID != "R" ||
			all.Labels.Members["H"].RootID != "" {
			t.Fatalf("displayed owners and hidden side family %+v %v", all, err)
		}
		check(q, "C", "G", "K", "R", "S")
		q.Pinned = store.SessionPinnedExclude
		pinned := q
		pinned.Labels = new(*q.Labels)
		pinned.Labels.View = "rows"
		pinned.Pinned = store.SessionPinnedOnly
		pinned.Sort = "pinned"
		for _, id := range []string{"C", "R"} {
			if _, err := f.db.PinSession(ctx, root.WorkspaceID, id); err != nil {
				t.Fatal(err)
			}
			if id == "C" {
				check(pinned, "C", "G")
				check(q, "K", "R", "S")
			} else {
				check(pinned, "C", "G", "K", "R", "S")
				check(q)
			}
		}
		for _, id := range []string{"R", "C"} {
			if _, _, err := f.db.UnpinSession(ctx, root.WorkspaceID, id); err != nil {
				t.Fatal(err)
			}
			if id == "R" {
				check(pinned, "C", "G")
			} else {
				check(pinned)
			}
		}
		check(q, "C", "G", "K", "R", "S")
		if _, err := f.db.SetSessionArchived(ctx, root.WorkspaceID, "G", true); err != nil {
			t.Fatal(err)
		}
		check(q, "C", "K", "R", "S")
		q.Archive = store.SessionArchiveOnly
		check(q, "G")
	})
	t.Run("Should reject only selected cycles across the indexed candidate limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		low := f.label("Low", &group.ID)
		urgent := f.label("Urgent", &group.ID)
		f.seed("A", urgent)
		f.seed("B")
		other := f.seed("L", low)
		if _, err := f.db.DB().ExecContext(ctx, `UPDATE sessions SET
            parent_session_id=CASE id WHEN 'A' THEN 'B' ELSE 'A' END,
            root_session_id=CASE id WHEN 'A' THEN 'B' ELSE 'A' END,
            lineage_kind='spawn',spawn_role='worker',spawn_depth=1 WHERE id IN ('A','B')`); err != nil {
			t.Fatal(err)
		}
		check := func(labels store.LabelQuery, active string, want int, wantErr error) {
			t.Helper()
			q := store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{ProfileID: other.ProfileID}, WorkspaceID: other.WorkspaceID,
				Sort: "created", Limit: 1, Labels: &labels,
			}
			if active != "" {
				q.Overlay = &store.SessionCatalogOverlay{}
				q.Overlay.LabelLive = []store.LabelLiveRow{
					{ID: active, Profile: other.ProfileID, Workspace: other.WorkspaceID, Match: true},
				}
				q.ExcludeIDs = []string{active}
				q.Overlay.FacetIDs = []string{active}
			}
			page, err := f.db.PageSessions(ctx, q)
			if !errors.Is(err, wantErr) || page.Total != want || len(page.Sessions) != min(1, want) ||
				(want > 0 && !strings.HasPrefix(page.Sessions[0].ID, "high-")) {
				t.Errorf(
					"labels %+v live %q page %v total %d err %v, want %d err %v",
					labels,
					active,
					sessionIDsFromInfos(page.Sessions),
					page.Total,
					err,
					want,
					wantErr,
				)
			}
			facets, err := f.db.SessionCatalogFacets(ctx, q)
			if !errors.Is(err, wantErr) || facets.Facets.All != want || facets.Labels.Eligible[active] {
				t.Errorf(
					"labels %+v live %q facets %d eligible %v err %v, want %d err %v",
					labels,
					active,
					facets.Facets.All,
					facets.Labels.Eligible,
					err,
					want,
					wantErr,
				)
			}
		}
		selected := store.LabelQuery{View: "threads", Positive: []string{high}}
		affected := store.LabelQuery{View: "threads", Positive: []string{high, urgent}}
		bucket := store.LabelQuery{View: "threads", GroupBy: group.ID, Bucket: high}
		for i := range 65 {
			f.seed(fmt.Sprintf("high-%02d", i), high)
			switch i + 1 {
			case 1, 64, 65:
				check(selected, "", i+1, nil)
				check(selected, "L", i+1, nil)
				check(selected, "A", i+1, nil)
				check(bucket, "L", i+1, nil)
				check(affected, "", 0, errLabelCycle)
				check(affected, "L", 0, errLabelCycle)
			}
		}
	})
	t.Run("Should fail closed for missing or cyclic parents and remove deleted root assignments", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		label := f.label("Release", nil)
		root := f.seed("parent", label)
		child := f.seed("child")
		f.seed("valid")
		if _, err := f.db.DB().
			ExecContext(ctx, `UPDATE sessions SET parent_session_id=CASE id WHEN 'parent' THEN 'child' ELSE 'parent' END,
				root_session_id=CASE id WHEN 'parent' THEN 'child' ELSE 'parent' END,
				lineage_kind='spawn',spawn_role='worker',spawn_depth=1 WHERE id IN ('parent','child')`); err != nil {
			t.Fatal(err)
		}
		graph, err := readLabelGraph(ctx, f.db.DB(), store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: root.ProfileID}, WorkspaceID: root.WorkspaceID,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{root.SessionID, child.SessionID} {
			if _, err := graph.resolve(id); !errors.Is(err, errLabelCycle) {
				t.Fatalf("resolve cycle from %s: %v", id, err)
			}
		}
		ordinary := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: root.ProfileID},
			WorkspaceID: root.WorkspaceID,
			Sort:        "created",
			Limit:       10,
		}
		for _, tc := range []struct {
			name   string
			labels store.LabelQuery
		}{
			{"threads", store.LabelQuery{View: "threads"}},
			{"grouped", store.LabelQuery{View: "threads", GroupBy: group.ID, SortGroup: group.ID}},
			{"negative", store.LabelQuery{Negative: []string{label}}},
			{"unlabeled", store.LabelQuery{Unlabeled: true}},
			{"selected", store.LabelQuery{View: "threads", Positive: []string{label}}},
		} {
			q := ordinary
			q.Labels = new(tc.labels)
			q.Limit = 1
			if q.Labels.SortGroup != "" {
				q.Sort = "label"
			}
			if page, err := f.db.PageSessions(
				ctx,
				q,
			); !errors.Is(err, errLabelCycle) || len(page.Sessions) > 0 ||
				page.Total != 0 {
				t.Errorf(
					"%s page total %d, returned %d, err %v, want cyclic label hierarchy",
					tc.name,
					page.Total,
					len(page.Sessions),
					err,
				)
			}
			if _, err := f.db.SessionCatalogFacets(ctx, q); !errors.Is(err, errLabelCycle) {
				t.Errorf("%s facets error %v, want cyclic label hierarchy", tc.name, err)
			}
		}
		unlabeled := ordinary
		unlabeled.Labels = &store.LabelQuery{Unlabeled: true}
		unlabeled.Overlay = &store.SessionCatalogOverlay{LabelHidden: []string{root.SessionID}}
		checkValid := func(q store.SessionCatalogPageQuery) {
			t.Helper()
			page, err := f.db.PageSessions(ctx, q)
			if err != nil || page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].ID != "valid" {
				t.Fatalf("unavailable parent changed unlabeled population %+v %v", page, err)
			}
			if facets, err := f.db.SessionCatalogFacets(ctx, q); err != nil || facets.Facets.All != 1 {
				t.Fatalf("unavailable parent changed facets %+v %v", facets, err)
			}
		}
		checkValid(unlabeled)
		page, err := f.db.PageSessions(ctx, ordinary)
		ids := sessionIDsFromInfos(page.Sessions)
		slices.Sort(ids)
		if err != nil || page.Total != 3 || !slices.Equal(ids, []string{"child", "parent", "valid"}) {
			t.Fatalf("ordinary access during cycle %+v %v", page, err)
		}
		if _, err := f.db.ChangeRootLabels(
			ctx,
			root,
			store.RootLabelChange{ExpectedRevision: "r1", CatalogRevision: f.revision, Remove: []string{label}},
		); err == nil {
			t.Fatal("cycle admitted mutation")
		}
		if _, err := f.db.DB().
			ExecContext(ctx, `UPDATE sessions SET parent_session_id=NULL,lineage_kind='',spawn_depth=0,spawn_role=NULL,root_session_id=id
				WHERE id='parent'`); err != nil {
			t.Fatal(err)
		}
		if r, err := f.db.RootLabels(
			ctx,
			root,
		); err != nil || r.Revision != "r1" ||
			!slices.Equal(r.LabelIDs, []string{label}) {
			t.Fatalf("cycle changed selection %+v %v", r, err)
		}
		if err := f.db.DeleteSession(ctx, root.SessionID); err != nil {
			t.Fatal(err)
		}
		unlabeled.Overlay = nil
		checkValid(unlabeled)
		_, err = f.db.RootLabels(ctx, child)
		assertLabelFailure(t, err, "not_found")
		var total int
		if err := f.db.DB().
			QueryRowContext(ctx, "SELECT COUNT(*) FROM session_label_assignments WHERE session_id='parent'").
			Scan(&total); err != nil ||
			total != 0 {
			t.Fatalf("orphan count %d %v", total, err)
		}
	})
}

func TestSessionLabelBucketsAndOrder(t *testing.T) {
	t.Parallel()
	t.Run("Should count overlapping values without duplicating pages", func(t *testing.T) {
		t.Parallel()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Needs me"), Mode: new("multiple")}).Group
		flags := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Flags"), Mode: new("multiple")}).Group
		approve, decide := f.label("Approve", &group.ID), f.label("Decide", &group.ID)
		feedback, flag := f.label("Feedback", &group.ID), f.label("Focus", &flags.ID)
		root := f.seed("A", approve, decide, feedback)
		f.seed("B", approve)
		f.seed("C", flag)
		f.edit(store.SessionLabelEdit{Op: "archive_label", LabelID: feedback})
		for _, view := range []string{"threads", "rows"} {
			q := store.SessionCatalogPageQuery{ReadScope: store.ReadScope{ProfileID: root.ProfileID},
				WorkspaceID: root.WorkspaceID, Sort: "created", Limit: 1,
				Labels: &store.LabelQuery{View: view, GroupBy: group.ID}}
			page, err := f.db.PageSessions(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			check := func(buckets []store.SessionLabelBucket) {
				t.Helper()
				counts := map[string]int{}
				for _, b := range buckets {
					id := "none"
					if b.LabelID != nil {
						id = *b.LabelID
					}
					counts[id] = b.Total
					if id == feedback && b.ArchivedLabel == nil {
						t.Fatal("missing archived metadata")
					}
				}
				if len(counts) != 4 || counts[approve] != 2 || counts[decide] != 1 || counts[feedback] != 1 ||
					counts["none"] != 1 {
					t.Fatalf("counts %v", counts)
				}
			}
			check(page.Labels.Buckets)
			facets, err := f.db.SessionCatalogFacets(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			check(facets.Labels.Buckets)
			if page.Total != 3 || facets.Facets.All != 3 {
				t.Fatalf("totals %d %d", page.Total, facets.Facets.All)
			}
			for _, bucket := range []struct {
				id   string
				want []string
			}{
				{"", []string{"C", "B", "A"}}, {approve, []string{"B", "A"}}, {decide, []string{"A"}}, {feedback, []string{"A"}}, {"none", []string{"C"}},
			} {
				q.Labels.Bucket, q.After = bucket.id, nil
				for i, expected := range bucket.want {
					page, err = f.db.PageSessions(t.Context(), q)
					if err != nil {
						t.Fatal(err)
					}
					if page.Total != len(bucket.want) || len(page.Sessions) != 1 || page.Sessions[0].ID != expected ||
						(page.Labels.Next != nil) != (i+1 < len(bucket.want)) {
						t.Fatalf(
							"%s bucket %s page %d: got %v total %d, want %s",
							view,
							bucket.id,
							i,
							sessionIDsFromInfos(page.Sessions),
							page.Total,
							expected,
						)
					}
					q.After = page.Labels.Next
				}
			}
			q.Labels.Bucket, q.After = flag, nil
			_, err = f.db.PageSessions(t.Context(), q)
			assertLabelFailure(t, err, "invalid")
			q.Labels.GroupBy, q.Labels.Bucket = "missing", ""
			_, err = f.db.PageSessions(t.Context(), q)
			assertLabelFailure(t, err, "not_found")
		}
	})

	for _, limit := range []int{1, 2} {
		t.Run(fmt.Sprintf("Should reject a displaced earlier root at limit %d", limit), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newSessionLabelFixture(t)
			g := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
			urgent, high := f.label("Urgent", &g.ID), f.label("High", &g.ID)
			a := f.seed("A", urgent)
			for _, id := range []string{"B", "C", "D"} {
				f.seed(id, high)
			}
			q := store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{ProfileID: f.scope.ProfileID}, WorkspaceID: f.scope.WorkspaceID,
				Sort: "label", Limit: limit, Labels: &store.LabelQuery{View: "threads", SortGroup: g.ID},
			}
			want := []string{"A", "D", "C", "B"}
			for i := 0; i < 2; i += limit {
				page, err := f.db.PageSessions(ctx, q)
				got := sessionIDsFromInfos(page.Sessions)
				if err != nil || page.Total != 4 || page.Labels.Next == nil || !slices.Equal(got, want[i:i+limit]) {
					t.Fatalf("offset %d: got %v total %d err %v", i, got, page.Total, err)
				}
				q.After = page.Labels.Next
			}
			if _, err := f.db.ChangeRootLabels(ctx, a, store.RootLabelChange{
				ExpectedRevision: "r1", CatalogRevision: f.revision, ClearGroup: g.ID,
			}); err != nil {
				t.Fatal(err)
			}
			page, err := f.db.PageSessions(ctx, q)
			assertLabelFailure(t, err, "stale")
			if len(page.Sessions) != 0 || page.Labels.Next != nil {
				t.Fatal("a stale page must not emit rows or another cursor")
			}
			// Move B before D to replace A in the consumed prefix without changing its size.
			if _, err := f.db.ChangeRootLabels(ctx, f.owner("B"), store.RootLabelChange{
				ExpectedRevision: "r1", CatalogRevision: f.revision, Add: []string{urgent},
			}); err != nil {
				t.Fatal(err)
			}
			_, err = f.db.PageSessions(ctx, q)
			assertLabelFailure(t, err, "stale")
			q.After = nil
			want = []string{"B", "D", "C", "A"}
			for i := 0; i < len(want); i += limit {
				page, err := f.db.PageSessions(ctx, q)
				got := sessionIDsFromInfos(page.Sessions)
				if err != nil || page.Total != 4 || !slices.Equal(got, want[i:i+limit]) ||
					(page.Labels.Next != nil) != (i+limit < len(want)) {
					t.Fatalf("restart at %d: got %v total %d err %v", i, got, page.Total, err)
				}
				q.After = page.Labels.Next
			}
		})
	}
	t.Run("Should reject a continuation when displaced roots exhaust the cursor budget", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		// Leave two unread roots so the overflowing page would require a cursor.
		const total = 67
		for i := range total {
			f.seed(fmt.Sprintf("sess-%016x", i), high)
		}
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: f.scope.ProfileID}, WorkspaceID: f.scope.WorkspaceID,
			Sort: "label", Limit: 1, Labels: &store.LabelQuery{View: "threads", SortGroup: group.ID},
		}
		for i := range total - 2 {
			page, err := f.db.PageSessions(ctx, q)
			want := fmt.Sprintf("sess-%016x", total-1-i)
			if err != nil || page.Total != total || len(page.Sessions) != 1 || page.Sessions[0].ID != want ||
				page.Labels.Next == nil || len(page.Labels.Next.LabelDisplaced) != i {
				t.Fatalf("page %d: want %s and %d pending roots, got %v, err %v",
					i, want, i, sessionIDsFromInfos(page.Sessions), err)
			}
			q.After = page.Labels.Next
			if _, err := f.db.ChangeRootLabels(ctx, f.owner(want), store.RootLabelChange{
				ExpectedRevision: "r1", CatalogRevision: f.revision, ClearGroup: group.ID,
			}); err != nil {
				t.Fatal(err)
			}
		}
		page, err := f.db.PageSessions(ctx, q)
		assertLabelFailure(t, err, "stale")
		if page.Labels.Next != nil || len(page.Sessions) != 0 {
			t.Fatal("overflow returned a partial page")
		}
	})
	t.Run("Should continue after a page boundary leaves Active without skipping tied rows", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		for _, id := range []string{"A", "B", "C", "D", "E"} {
			f.seed(id, high)
		}
		sorts := []string{"created", "recent", "last_activity", "attention", "navigator", "name", "manual", "label"}
		for _, sort := range sorts {
			q := store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{ProfileID: f.scope.ProfileID}, WorkspaceID: f.scope.WorkspaceID,
				Pinned: store.SessionPinnedExclude, Sort: sort, Limit: 5, Labels: &store.LabelQuery{Include: true},
			}
			if sort == "label" {
				q.Labels = &store.LabelQuery{SortGroup: group.ID, View: "threads", GroupBy: group.ID, Bucket: high}
			}
			all, err := f.db.PageSessions(ctx, q)
			if err != nil || len(all.Sessions) != 5 {
				t.Fatalf("%s full page: %v, %v", sort, sessionIDsFromInfos(all.Sessions), err)
			}
			q.Limit = 2
			head, err := f.db.PageSessions(ctx, q)
			if err != nil || head.Labels.Next == nil || head.Labels.Next.ID != all.Sessions[1].ID {
				t.Fatalf("%s boundary: %v, %v", sort, head.Labels.Next, err)
			}
			boundary := head.Labels.Next.ID
			if _, err := f.db.PinSession(ctx, q.WorkspaceID, boundary); err != nil {
				t.Fatal(err)
			}
			q.After = head.Labels.Next
			for i := 2; i < 5; i += q.Limit {
				page, err := f.db.PageSessions(ctx, q)
				want := sessionIDsFromInfos(all.Sessions[i:min(i+q.Limit, 5)])
				if got := sessionIDsFromInfos(page.Sessions); err != nil || !slices.Equal(got, want) ||
					page.Total != 4 || (page.Labels.Next != nil) != (i == 2) {
					t.Fatalf(
						"%s after pinning %s: got %v total %d, err %v, want %v total 4",
						sort,
						boundary,
						got,
						page.Total,
						err,
						want,
					)
				}
				q.After = page.Labels.Next
			}
			if _, _, err := f.db.UnpinSession(ctx, q.WorkspaceID, boundary); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should resume from the original activity after the boundary advances or is archived", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		for _, id := range []string{"A", "B", "C", "D"} {
			f.seed(id)
		}
		q := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: f.scope.ProfileID},
			WorkspaceID: f.scope.WorkspaceID,
			Sort:        "last_activity",
			Archive:     store.SessionArchiveExclude,
			Labels:      &store.LabelQuery{View: "threads"},
			Limit:       2,
		}
		head, err := f.db.PageSessions(ctx, q)
		if err != nil || head.Labels.Next == nil ||
			!slices.Equal(sessionIDsFromInfos(head.Sessions), []string{"D", "C"}) {
			t.Fatalf("activity head %v, err %v", sessionIDsFromInfos(head.Sessions), err)
		}
		q.After = head.Labels.Next
		tampered := *q.After
		tampered.LabelTuple = strings.Replace(tampered.LabelTuple, `"C"`, `"A"`, 1)
		bad := q
		bad.After = &tampered
		if _, err := f.db.PageSessions(ctx, bad); !errors.Is(err, listcursor.ErrInvalid) {
			t.Fatalf("tampered activity tuple: %v, want invalid cursor", err)
		}
		check := func(total int) {
			t.Helper()
			tail, err := f.db.PageSessions(ctx, q)
			if got := sessionIDsFromInfos(tail.Sessions); err != nil || !slices.Equal(got, []string{"B", "A"}) ||
				tail.Total != total || tail.Labels.Next != nil {
				t.Errorf("activity tail %v, total %d, err %v, want B A and total %d", got, tail.Total, err, total)
			}
		}
		boundary := head.Sessions[1]
		q.ExcludeIDs = []string{boundary.ID}
		q.Overlay = &store.SessionCatalogOverlay{}
		q.Overlay.LabelLive = []store.LabelLiveRow{{
			ID: boundary.ID, Profile: boundary.ProfileID, Workspace: boundary.WorkspaceID, Match: true,
			Created: store.FormatTimestamp(boundary.CreatedAt), Secondary: store.FormatTimestamp(boundary.UpdatedAt),
			Primary: store.FormatTimestamp(boundary.UpdatedAt.Add(time.Nanosecond)),
		}}
		check(4)
		q.Overlay, q.ExcludeIDs = nil, nil
		if _, err := f.db.SetSessionArchived(ctx, q.WorkspaceID, boundary.ID, true); err != nil {
			t.Fatal(err)
		}
		check(3)
	})
	t.Run("Should continue the missing bucket across all workspaces in label order", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		other := registerWorkspaceForGlobalTests(t, f.db, "other", filepath.Join(t.TempDir(), "other"))
		registerLayoutSession(ctx, t, f.db, other, "A")
		f.seed("B")
		c := f.seed("C")
		f.seed("D", high)
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: c.ProfileID}, Sort: "label", Limit: 2,
			ExcludeAutomation: true, Pinned: store.SessionPinnedExclude, Subagents: "exclude",
			Labels: &store.LabelQuery{
				Include: true, View: "threads", SortGroup: group.ID, Revision: f.revision,
				GroupBy: group.ID, Bucket: "none",
			},
		}
		head, err := f.db.PageSessions(ctx, q)
		if err != nil || head.Labels.Next == nil ||
			!slices.Equal(sessionIDsFromInfos(head.Sessions), []string{"C", "B"}) {
			t.Fatalf(
				"missing bucket head %v, next %v, err %v",
				sessionIDsFromInfos(head.Sessions),
				head.Labels.Next,
				err,
			)
		}
		q.After = head.Labels.Next
		tail, err := f.db.PageSessions(ctx, q)
		if err != nil || tail.Total != 3 || tail.Labels.Next != nil ||
			!slices.Equal(sessionIDsFromInfos(tail.Sessions), []string{"A"}) {
			t.Fatalf("missing bucket tail %v, total %d, err %v", sessionIDsFromInfos(tail.Sessions), tail.Total, err)
		}
	})
	t.Run("Should seek past a removed bucket winner but reject a stale catalog", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		high := f.label("High", &group.ID)
		f.seed("A", high)
		b := f.seed("B", high)
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: b.ProfileID}, WorkspaceID: b.WorkspaceID, Sort: "label", Limit: 1,
			Labels: &store.LabelQuery{SortGroup: group.ID, View: "rows", GroupBy: group.ID, Bucket: high},
		}
		head, err := f.db.PageSessions(ctx, q)
		if err != nil || head.Labels.Next == nil || head.Labels.Next.ID != b.SessionID {
			t.Fatalf("bucket boundary %v, err %v", head.Labels.Next, err)
		}
		legacy := *head.Labels.Next
		legacy.LabelTuple = ""
		q.After = &legacy
		if page, err := f.db.PageSessions(ctx, q); err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != "A" {
			t.Fatalf("digest-only continuation %v, err %v", sessionIDsFromInfos(page.Sessions), err)
		}
		if _, err := f.db.ChangeRootLabels(ctx, b, store.RootLabelChange{
			ExpectedRevision: "r1", CatalogRevision: f.revision, Remove: []string{high},
		}); err != nil {
			t.Fatal(err)
		}
		q.After = head.Labels.Next
		tail, err := f.db.PageSessions(ctx, q)
		if err != nil || tail.Total != 1 || len(tail.Sessions) != 1 || tail.Sessions[0].ID != "A" ||
			tail.Labels.Next != nil || len(tail.Labels.Buckets) != 2 || tail.Labels.Buckets[0].Total != 1 {
			t.Fatalf("bucket tail %v, total %d buckets %v, err %v", sessionIDsFromInfos(tail.Sessions),
				tail.Total, tail.Labels.Buckets, err)
		}
		f.label("Low", &group.ID)
		if _, err := f.db.PageSessions(ctx, q); !errors.Is(err, listcursor.ErrInvalid) {
			t.Fatalf("changed catalog: %v, want invalid cursor", err)
		}
	})
	t.Run("Should expose only the selected activity timestamp at nanosecond page boundaries", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		base := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
		first := sessionInfoForWorkspaceStateIndexTest("A", f.scope.WorkspaceID, globalDBSessionStateStopped, base)
		renamed := sessionInfoForWorkspaceStateIndexTest("Z", f.scope.WorkspaceID, globalDBSessionStateStopped, base)
		activity := first.UpdatedAt.Add(-time.Nanosecond)
		renamed.Liveness = &store.SessionLivenessMeta{LastUpdateAt: &activity}
		renamed.UpdatedAt = first.UpdatedAt.Add(time.Hour)
		for _, row := range []*store.SessionInfo{&first, &renamed} {
			if err := f.db.RegisterSession(ctx, row); err != nil {
				t.Fatal(err)
			}
		}
		q := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: first.ProfileID}, WorkspaceID: first.WorkspaceID,
			Sort: "last_activity", Limit: 1, Labels: &store.LabelQuery{View: "threads"},
		}
		check := func(id string, want time.Time, more bool) *store.SessionCatalogPosition {
			t.Helper()
			page, err := f.db.PageSessions(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			got := page.Labels.LastActivityAt[id]
			if page.Total != 2 || len(page.Sessions) != 1 || page.Sessions[0].ID != id ||
				len(
					page.Labels.LastActivityAt,
				) != 1 || got == nil || !got.Equal(want) || (page.Labels.Next != nil) != more {
				t.Fatalf("page %v activity %v, want only %s at %s, more=%v",
					sessionIDsFromInfos(page.Sessions), got, id, want, more)
			}
			return page.Labels.Next
		}
		q.After = check(first.ID, first.UpdatedAt, true)
		check(renamed.ID, activity, false)
		q.After = nil
		q.Labels = &store.LabelQuery{Include: true}
		check(first.ID, first.UpdatedAt, true)
	})
	t.Run("Should intersect independent selections and rank every eligible owner before cutting", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		priority := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		area := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Area"), Mode: new("multiple")}).Group
		high, urgent := f.label("High", &priority.ID), f.label("Urgent", &priority.ID)
		web, api := f.label("Web", &area.ID), f.label("API", &area.ID)
		release := f.label("Release", nil)
		r := f.seed("R", urgent, web, api, release)
		f.seed("B", high, api)
		f.seed("C", web)
		f.seed("D")
		q := store.SessionCatalogPageQuery{
			ReadScope:   store.ReadScope{ProfileID: r.ProfileID},
			WorkspaceID: r.WorkspaceID,
			Limit:       1,
			Sort:        "created",
		}
		read := func(l store.LabelQuery, want ...string) store.SessionCatalogPage {
			t.Helper()
			query := q
			query.Labels = new(l)
			if l.SortGroup != "" {
				query.Sort = "label"
			}
			var ids []string
			var first store.SessionCatalogPage
			for i := 0; i <= 4; i++ {
				page, err := f.db.PageSessions(ctx, query)
				if err != nil {
					t.Fatalf("labels %+v: %v", l, err)
				}
				if i == 0 {
					first = page
				}
				for _, row := range page.Sessions {
					ids = append(ids, row.ID)
				}
				if page.Labels.Next == nil {
					break
				}
				query.After = page.Labels.Next
			}
			if !slices.Equal(ids, want) || first.Total != len(want) {
				t.Fatalf("labels %+v got %v total %d want %v", l, ids, first.Total, want)
			}
			return first
		}
		read(store.LabelQuery{View: "threads", Positive: []string{web, api, urgent}}, "R")
		read(store.LabelQuery{Positive: []string{web}, Negative: []string{api}}, "C")
		read(store.LabelQuery{Positive: []string{web}, Without: []string{priority.ID}}, "C")
		read(store.LabelQuery{Unlabeled: true}, "D")
		read(store.LabelQuery{Positive: []string{release}}, "R")
		read(store.LabelQuery{GroupBy: priority.ID, Bucket: high, Positive: []string{urgent}})
		read(store.LabelQuery{GroupBy: priority.ID, Bucket: "none"}, "D", "C")
		read(store.LabelQuery{SortGroup: "none", Revision: f.revision}, "R", "D", "C", "B")
		read(store.LabelQuery{SortGroup: priority.ID}, "B", "R", "D", "C")
		order := store.LabelQuery{SortGroup: area.ID, Revision: f.revision, Order: []string{api, web}}
		page := read(order, "R", "B", "C", "D")
		if key := page.Labels.Members["R"].Key; key == nil || key.ValueID == nil || *key.ValueID != api ||
			*key.Position != 0 {
			t.Fatalf("winner %+v", key)
		}
		for _, bad := range [][]string{{web}, {web, web}, {web, high}, {web, api, high}} {
			query := q
			query.Sort = "label"
			query.Labels = new(order)
			query.Labels.Order = bad
			_, err := f.db.PageSessions(ctx, query)
			assertLabelFailure(t, err, "invalid")
		}
		// Put every other root ahead of R once its Priority is cleared.
		for id, revision := range map[string]string{"C": "r1", "D": "r0"} {
			if _, err := f.db.ChangeRootLabels(ctx, f.owner(id), store.RootLabelChange{
				ExpectedRevision: revision, CatalogRevision: f.revision, Add: []string{high},
			}); err != nil {
				t.Fatal(err)
			}
		}
		l := store.LabelQuery{
			View: "threads", SortGroup: priority.ID, GroupBy: priority.ID,
			Revision: f.revision, Order: []string{urgent, high},
		}
		page = read(l, "R", "D", "C", "B")
		if b := page.Labels.Buckets; len(b) != 3 || b[0].Total != 3 || b[1].Total != 1 || b[2].Total != 0 {
			t.Fatalf("initial buckets %+v", b)
		}
		change := store.RootLabelChange{ExpectedRevision: "r1", CatalogRevision: f.revision, ClearGroup: priority.ID}
		moved, err := f.db.ChangeRootLabels(ctx, r, change)
		if err != nil || !slices.Equal(moved.LabelIDs, []string{web, api, release}) {
			t.Fatalf("move %+v %v", moved, err)
		}
		query := q
		query.Labels = new(l)
		query.Sort = "label"
		query.After = page.Labels.Next
		for i, id := range []string{"D", "C", "B"} {
			tail, err := f.db.PageSessions(ctx, query)
			if err != nil || len(tail.Sessions) != 1 || tail.Sessions[0].ID != id || tail.Total != 4 ||
				(tail.Labels.Next != nil) != (i < 2) {
				t.Fatalf("after relabel: %v total %d, more=%v, err %v, want %s",
					sessionIDsFromInfos(tail.Sessions), tail.Total, tail.Labels.Next != nil, err, id)
			}
			if i == 0 {
				tampered := *tail.Labels.Next
				tampered.LabelDisplaced = nil
				bad := query
				bad.After = &tampered
				if _, err := f.db.PageSessions(ctx, bad); !errors.Is(err, listcursor.ErrInvalid) {
					t.Fatalf("removed displaced root: %v, want invalid cursor", err)
				}
			}
			query.After = tail.Labels.Next
		}
		page = read(l, "D", "C", "B", "R")
		if b := page.Labels.Buckets; b[0].Total != 3 || b[1].Total != 0 || b[2].Total != 1 {
			t.Fatalf("move buckets %+v", b)
		}
		moved, err = f.db.ChangeRootLabels(ctx, r, store.RootLabelChange{
			ExpectedRevision: moved.Revision, CatalogRevision: f.revision, Add: []string{high},
		})
		if err != nil || !slices.Equal(moved.LabelIDs, []string{high, web, api, release}) {
			t.Fatalf("restore %+v %v", moved, err)
		}
		f.edit(store.SessionLabelEdit{Op: "archive_label", LabelID: high})
		change = store.RootLabelChange{
			ClearGroup:       priority.ID,
			ExpectedRevision: moved.Revision,
			CatalogRevision:  l.Revision,
		}
		_, err = f.db.ChangeRootLabels(ctx, r, change)
		assertLabelFailure(t, err, "stale")
		change.CatalogRevision = f.revision
		cleared, err := f.db.ChangeRootLabels(ctx, r, change)
		if err != nil || !slices.Equal(cleared.LabelIDs, []string{web, api, release}) {
			t.Fatalf("clear %+v %v", cleared, err)
		}
		page = read(store.LabelQuery{SortGroup: priority.ID, GroupBy: priority.ID}, "D", "C", "B", "R")
		if b := page.Labels.Buckets; len(b) != 3 || b[0].Total != 0 || b[1].ArchivedLabel == nil || b[1].Total != 3 ||
			b[2].Total != 1 {
			t.Fatalf("archive %+v", b)
		}
	})
}

// The canonical badge, SQL projection and both index keys must agree on the same durable row.
func TestSessionBlockerAcknowledgement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raise, clear string
		badge              session.Badge
	}{
		{"permission", "pending_permission_count=1", "pending_permission_count=0", session.BadgeWaitingForAuth},
		{"clarification", "pending_clarify_count=1", "pending_clarify_count=0", session.BadgeWaitingForInput},
		{"credential", "pending_credential_count=1", "pending_credential_count=0", session.BadgeWaitingForAuth},
		{"provider failure", "failure_kind='provider_auth_failure'", "failure_kind=NULL", session.BadgeWaitingForAuth},
		{"permission failure", "failure_kind='permission_failure'", "failure_kind=NULL", session.BadgeWaitingForAuth},
		{"provider recovery", `runtime_status='recovering',runtime_recovery_json='{"reason":"provider_auth","attempt":1,"max_attempts":2,"generation":1,"started_at":"2026-12-01T01:00:00Z","last_attempt_at":"2026-12-01T01:00:00Z"}'`, "runtime_status='unbound',runtime_recovery_json=''", session.BadgeWaitingForAuth},
		{"unverified stop", "state='stopping',stop_verification_failed=1", "state='active',stop_verification_failed=0", session.BadgeNeedsAttention},
	} {
		t.Run("Should acknowledge and raise a new "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			id := registerAttentionSession(t, db, store.SessionAttention{})
			set := func(fields string) {
				t.Helper()
				if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET "+fields+" WHERE id=?", id); err != nil {
					t.Fatal(err)
				}
			}
			check := func(visible bool) store.SessionAttentionFence {
				t.Helper()
				rows, err := db.ListSessions(
					ctx,
					store.SessionListQuery{
						ID:        id,
						ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
						Limit:     1,
					},
				)
				if err != nil || len(rows) != 1 {
					t.Fatalf("catalog rows %d: %v", len(rows), err)
				}
				info := session.InfoFromCatalog(&rows[0])
				var badge string
				var rank, band int
				if err := db.DB().
					QueryRowContext(ctx, "SELECT "+sessionCatalogBadgeExpression+","+sessionCatalogAttentionRankExpression+","+sessionCatalogNavigatorBandExpression+" FROM sessions WHERE id=?", id).
					Scan(&badge, &rank, &band); err != nil {
					t.Fatal(err)
				}
				got := session.BadgeForInfo(info)
				if string(got) != badge || (visible && got != tc.badge) || (rank == 0) != visible ||
					(band == 0) != visible ||
					session.AttentionAcknowledged(info) == visible ||
					session.AttentionAcknowledgeable(info) != visible {
					t.Fatalf("Go %s SQL %s rank %d band %d visible %v", got, badge, rank, band, visible)
				}
				a, err := db.GetSessionAttention(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				fence := a.Fence()
				fence.AcknowledgeBlockers = true
				return fence
			}
			set(tc.raise)
			outside := check(true)
			outside.Owner = &store.AttentionTarget{ID: id, ProfileID: "other", WorkspaceID: "other"}
			_, err := db.DismissSessionAttention(ctx, id, outside, time.Now())
			if !errors.Is(err, store.ErrSessionAttentionChanged) {
				t.Fatalf("changed owner: %v", err)
			}
			if _, err := db.DismissSessionAttention(ctx, id, check(true), time.Now()); err != nil {
				t.Fatal(err)
			}
			stale := check(false)
			set(tc.clear)
			set(tc.raise)
			if _, err := db.DismissSessionAttention(
				ctx,
				id,
				stale,
				time.Now(),
			); !errors.Is(
				err,
				store.ErrSessionAttentionChanged,
			) {
				t.Fatalf("stale acknowledgement: %v", err)
			}
			check(true)
		})
	}
	t.Run("Should rank a seen failure with stale counts as stopped", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		id := registerAttentionSession(t, db, store.SessionAttention{PendingPermissionCount: 1, PendingClarifyCount: 1})
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE sessions SET state='stopped',failure_kind='process_exit',failure_seen_at=updated_at WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
		var rank, band int
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT "+sessionCatalogAttentionRankExpression+","+sessionCatalogNavigatorBandExpression+" FROM sessions WHERE id=?", id).
			Scan(&rank, &band); err != nil || rank != 2 ||
			band != 3 {
			t.Fatalf("rank %d band %d: %v", rank, band, err)
		}
	})
}

// IT-028. A visible source owns the proof, title, time and session count.
func TestAgentDeliverySources(t *testing.T) {
	t.Parallel()
	t.Run("Should group numbered links after access filtering and retain deleted sessions", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		left := registerWorkspaceForGlobalTests(t, db, "left", filepath.Join(t.TempDir(), "left"))
		right := registerWorkspaceForGlobalTests(t, db, "right", filepath.Join(t.TempDir(), "right"))
		now := time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC)
		const repo = "github.com/example/repo"
		for _, w := range []string{left, right} {
			id := "session-" + w
			info := sessionInfoForWorkspaceStateIndexTest(id, w, globalDBSessionStateStopped, now)
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
			link := store.SessionWorkLink{
				SessionID:   id,
				WorkspaceID: w,
				Repository:  repo,
				Branch:      "main",
				PRNumber:    42,
				Provenance:  "agent",
			}
			if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
				t.Fatal(err)
			}
			link.Branch, link.PRNumber = "other", 0
			if err := db.SaveSessionWorkLink(ctx, link, false); err != nil {
				t.Fatal(err)
			}
		}
		entry := worktreepkg.PullRequestEntry{
			Key: worktreepkg.PullRequestKey{WorkspaceID: right, RepoKey: repo, Branch: "main"}, LookupState: "ok",
			Facts: &worktreepkg.ForgeStatus{Title: "Private title", PRNumber: new(42), PRState: new("open"),
				PRURL: "https://github.com/example/repo/pull/42", FetchedAt: &now},
		}
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		list := func(ids ...string) agentoutput.Page {
			t.Helper()
			page, err := db.Instances().ListAgentDeliveries(ctx, agentoutput.Query{
				Agent: "coder", ProfileID: store.DefaultProfileID, WorkspaceIDs: ids})
			if err != nil {
				t.Fatal(err)
			}
			return page
		}
		all := list(left, right)
		if all.Total != 1 || all.Confirmed != 1 || len(all.Items) != 1 || all.Items[0].SessionCount != 2 ||
			all.Items[0].ID != "pr:"+repo+"#42" || all.Items[0].PRState != "open" || len(all.Items[0].Sources) != 2 {
			t.Fatal(all)
		}
		visible := list(left)
		if visible.Declared != 1 || len(visible.Items) != 1 || visible.Items[0].SessionCount != 1 ||
			len(visible.Items[0].Sources) != 1 || visible.Items[0].PRState != "" ||
			strings.Contains(visible.Items[0].Title, "Private") {
			t.Fatal(visible)
		}
		// Reuse of this branch does not replace the numbered link.
		entry.Key.OriginOnly = true
		entry.Facts.PRNumber = new(43)
		entry.Facts.PRURL = "https://github.com/example/repo/pull/43"
		if err := db.Worktrees.SavePullRequest(ctx, entry); err != nil {
			t.Fatal(err)
		}
		if kept := list(right); kept.Total != 1 || kept.Items[0].ID != "pr:"+repo+"#42" || kept.Items[0].PRState != "" {
			t.Fatal(kept)
		}
		if err := db.DeleteSession(ctx, "session-"+right); err != nil {
			t.Fatal(err)
		}
		page := list(right)
		if len(page.Items) != 1 || !page.Items[0].Sources[0].SessionDeleted ||
			page.Items[0].Sources[0].SessionID != "" {
			t.Fatal(page)
		}
		if err := db.DeleteWorkspace(ctx, right); err != nil {
			t.Fatal(err)
		}
		if got := list(left, right); got.Total != 1 || got.Confirmed != 0 || got.Items[0].SessionCount != 1 {
			t.Fatal(got)
		}
		if err := db.DeleteSession(ctx, "session-"+left); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteWorkspace(ctx, left); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.DB().QueryRowContext(ctx, "SELECT count(*) FROM agent_deliveries").Scan(&n); err != nil || n != 0 {
			t.Fatal(n, err)
		}
	})
}

func TestAgentDeliveryFiles(t *testing.T) {
	t.Parallel()
	t.Run("Should credit the root agent and retain the file state and child source", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		workspace := registerWorkspaceForGlobalTests(t, db, "reports", dir)
		now := time.Now().UTC()
		root := sessionInfoForWorkspaceStateIndexTest("root", workspace, globalDBSessionStateStopped, now)
		child := sessionInfoForWorkspaceStateIndexTest("child", workspace, globalDBSessionStateStopped, now)
		child.AgentName = "writer"
		child.Lineage = &store.SessionLineage{
			Kind: store.LineageKindSpawn, RootSessionID: root.ID, ParentSessionID: root.ID, SpawnDepth: 1,
		}
		if err := db.RegisterSession(ctx, &root); err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(ctx, &child); err != nil {
			t.Fatal(err)
		}
		const path = "report.md"
		write := func(text string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("first")
		digest, size, err := fileutil.DeliveryDigest(ctx, dir, path, nil)
		if err != nil {
			t.Fatal(err)
		}
		pos := agentoutput.Position{SessionID: child.ID, Sequence: 42}
		files := []agentoutput.File{{Path: path, Digest: digest, Size: size, Proof: agentoutput.Proven}}
		if err := db.SaveDeliveryFiles(ctx, pos, "turn", dir, now, files); err != nil {
			t.Fatal(err)
		}
		positions, err := db.DeliveryPositions(ctx, child.ID, "")
		if err != nil || len(positions) != 1 || positions[0].Sequence != pos.Sequence || positions[0].Since.IsZero() {
			t.Fatal(positions, err)
		}
		assertFile := func(state string) {
			t.Helper()
			page, err := db.Instances().ListAgentDeliveries(ctx, agentoutput.Query{
				ProfileID: root.ProfileID, WorkspaceIDs: []string{workspace}, Agent: root.AgentName, Kind: "report",
			})
			if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].FileState != state ||
				len(page.Items[0].Sources) != 1 || page.Items[0].Sources[0].Agent != child.AgentName ||
				page.Items[0].Sources[0].TurnID != "turn" {
				t.Fatal(state, page, err)
			}
		}
		assertFile("unchanged")
		write("other")
		assertFile("changed")
		write("second")
		assertFile("changed")
		if err := os.Remove(filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
		assertFile("missing")
	})
}

// IT-028. All projects is a distinct scope. A large file has no content digest.
func TestUserScopeDeliveryFiles(t *testing.T) {
	t.Parallel()
	t.Run("Should show large user files only to readers with access to All projects", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		project := registerWorkspaceForGlobalTests(t, db, "other", filepath.Join(dir, "other"))
		now := time.Now().UTC()
		info := sessionInfoForWorkspaceStateIndexTest("global-files", "", globalDBSessionStateStopped, now)
		if err := db.RegisterSession(ctx, &info); err != nil {
			t.Fatal(err)
		}
		positions, err := db.DeliveryPositions(ctx, info.ID, "")
		if err != nil || len(positions) != 1 {
			t.Fatal(positions, err)
		}
		const path = "video.mp4"
		const length = (64 << 20) + 1
		full := filepath.Join(dir, path)
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(full, length); err != nil {
			t.Fatal(err)
		}
		digest, size, err := fileutil.DeliveryDigest(ctx, dir, path, nil)
		if err != nil || size != length || digest != "" {
			t.Fatal(digest, size, err)
		}
		files := []agentoutput.File{{Path: path, Digest: digest, Size: size, Proof: agentoutput.Declared}}
		positions[0].Sequence = 1
		if err := db.SaveDeliveryFiles(ctx, positions[0], "turn", dir, now, files); err != nil {
			t.Fatal(err)
		}
		list := func(scope string) agentoutput.Page {
			t.Helper()
			page, err := db.Instances().ListAgentDeliveries(ctx, agentoutput.Query{
				Agent: info.AgentName, ProfileID: info.ProfileID, WorkspaceIDs: []string{scope},
			})
			if err != nil {
				t.Fatal(err)
			}
			return page
		}
		if hidden := list(project); hidden.Total != 0 || len(hidden.Items) != 0 {
			t.Fatal(hidden)
		}
		page := list("")
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0].FileState != "unavailable" ||
			page.Labels.Unavailable == "" || len(page.Items[0].Sources) != 1 {
			t.Fatal(page)
		}
		src := page.Items[0].Sources[0]
		if src.WorkspaceID != "" || src.WorkspaceName != "Global" || src.SessionDeleted || src.SessionID != info.ID {
			t.Fatal(src)
		}
		if err := os.Truncate(full, 5); err != nil {
			t.Fatal(err)
		}
		if current, n, err := fileutil.DeliveryDigest(ctx, dir, path, &size); err != nil || n != 5 || current != "" {
			t.Fatal(current, n, err)
		}
		if changed := list(""); len(changed.Items) != 1 || changed.Items[0].FileState != "changed" {
			t.Fatal(changed)
		}
	})
}

func TestAgentDeliveryUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should migrate existing numbered pull requests once without historical files", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00301_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		_, err = prefix.ExecContext(ctx, `INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
    VALUES ('p','/project','project','2026-01-01','2026-01-01');
    INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at)
    VALUES ('s','00000000000000000000000000','coder','p','stopped','2026-01-01','2026-01-01');
    INSERT INTO session_work_links(session_id,workspace_id,repo_key,branch,pr_number,provenance)
    VALUES ('s','p','github.com/example/repo','one',42,'user'),('s','p','github.com/example/repo','two',NULL,'user')`)
		if err = errors.Join(err, bindGlobalMigrationFixtureTelemetry(ctx, prefix, path), prefix.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db, err = reopenGlobalMigrationDB(ctx, t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		page, err := db.Instances().
			ListAgentDeliveries(ctx, agentoutput.Query{Agent: "coder", ProfileID: store.DefaultProfileID, WorkspaceIDs: []string{"p"}})
		if err != nil || page.FilesSince == "" || page.Total != 1 || len(page.Items) != 1 ||
			page.Items[0].ID != "pr:github.com/example/repo#42" {
			t.Fatal(page, err)
		}
		assertTableColumns(t, db.DB(), "agent_deliveries", []string{
			"dedupe_key", "kind", "title", "ref", "digest", "file_size", "first_at", "last_at",
		})
		assertTableColumns(t, db.DB(), "agent_delivery_sources", []string{
			"delivery_id", "profile_id", "workspace_id", "agent_name", "source_agent", "session_id", "session_title",
			"turn_id", "title", "proof", "forge_account", "repo_key", "branch", "pr_number", "checkout_root", "at",
		})
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}
