package globaldb

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// TestHotQueryPlansStayIndexedWithAndWithoutAnalyze verifies that every hot query
// fixed for #2295 keeps bounded indexed plans both before and after PRAGMA optimize/ANALYZE.
func TestHotQueryPlansStayIndexedWithAndWithoutAnalyze(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db := openTestGlobalDB(t)

	if _, err := db.db.ExecContext(ctx, runtimeRelationsSeed); err != nil {
		t.Fatalf("seed relations fixture: %v", err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	nowStr := store.FormatTimestamp(now)

	// Seed representative rows in failure summary, reply watches, subagents, loop executions,
	// tool processes, and event summaries so ANALYZE has realistic table statistics.
	if _, err := db.db.ExecContext(ctx, `
		UPDATE sessions SET failure_kind = 'process', failure_summary = 'boom' WHERE id IN ('leaf-0', 'leaf-1', 'leaf-2');
		INSERT INTO forge_pull_requests(workspace_id, repo_key, branch, pr_state, pr_number)
		VALUES ('ws-rel', 'example.org/org/repo', 'feat-1', 'open', 101),
		       ('ws-rel', 'example.org/org/repo', 'feat-2', 'open', 102),
		       ('ws-rel', 'example.org/org/repo', 'feat-3', 'closed', 103);
		INSERT INTO session_prompt_reply_watches(
			id, workspace_id, sender_session_id, target_workspace_id, target_session_id,
			message_id, admission_id, hop, state, created_at
		) VALUES
			('rw-armed', 'ws-rel', 'leaf-0', 'ws-rel', 'leaf-1', 'msg-1', 'adm-1', 1, 'armed', ?),
			('rw-done', 'ws-rel', 'leaf-0', 'ws-rel', 'leaf-1', 'msg-2', 'adm-2', 1, 'delivered', ?),
			('rw-rearm', 'ws-rel', 'leaf-0', 'ws-rel', 'leaf-1', 'msg-3', 'adm-3', 1, 'abandoned', ?);
		UPDATE session_prompt_reply_watches SET abandon_reason = 'send_failed' WHERE id = 'rw-rearm';
		INSERT INTO session_subagents(
			id, workspace_id, parent_session_id, parent_turn_id, idempotency_key, request_fingerprint,
			origin, title, task_chars, depth, status, work_state, wake_policy, delivery,
			created_at, updated_at
		) VALUES
			('sub-live', 'ws-rel', 'leaf-0', 'turn-1', 'k1', 'fp1', 'delegated', 'live', 10, 1, 'running', 'working', 'always', 'pending', ?, ?),
			('sub-done', 'ws-rel', 'leaf-0', 'turn-1', 'k2', 'fp2', 'delegated', 'done', 10, 1, 'completed', 'result_available', 'always', 'delivered', ?, ?);
		INSERT INTO tool_processes(
			id, source, session_id, turn_id, tool_call_id, terminal_id, extension_name, hook_name,
			state, created_at, updated_at
		) VALUES
			('proc-1', 'terminal', 'leaf-0', 'turn-1', 'tc-1', 'term-1', '', '', 'running', ?, ?),
			('proc-2', 'hook', 'leaf-0', 'turn-1', '', '', 'ext-1', 'hook-1', 'exited', ?, ?);
	`, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr, nowStr); err != nil {
		t.Fatalf("seed auxiliary rows: %v", err)
	}
	for i := range 50 {
		if err := db.WriteEventSummary(ctx, store.EventSummary{
			ID:          fmt.Sprintf("plan-sum-%03d", i),
			ProfileID:   store.DefaultProfileID,
			SessionID:   "leaf-0",
			WorkspaceID: "ws-rel",
			Type:        "agent.tool_call",
			AgentName:   "coder",
			Provider:    "codex",
			Outcome:     "info",
			Summary:     "tool call",
			Timestamp:   now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("WriteEventSummary(%d) error = %v", i, err)
		}
	}

	checkPlans := func(t *testing.T, phase string) {
		t.Helper()

		relQuery := store.SessionCatalogRelationsQuery{
			ReadScope:        store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:      "ws-rel",
			SessionIDs:       []string{"tree-0-0", "tree-1-0"},
			AnnotatedRootIDs: []string{"tree-0-0"},
			RepositoryKeys:   map[string]string{"ws-rel": "example.org/org/repo"},
			DefaultBranches:  map[string][]string{"ws-rel": {"main"}},
			ActiveColumns:    map[string]string{"tree-0-1": store.SessionBoardNeedsYou},
		}

		// 1. ReadSessionWorkFamily: covering parent index, never SCAN sessions.
		familyPlan := explainQueryPlan(
			t,
			db.readDB,
			`WITH RECURSIVE family(root_id, id, workspace_id, profile_id, name, worktree_id, branch) AS (
			 SELECT s.id AS root_id, s.id AS id, s.workspace_id AS workspace_id, s.profile_id AS profile_id,
			  s.name AS name, s.worktree_id AS worktree_id, s.branch AS branch
			 FROM json_each(?) i
			 CROSS JOIN sessions s INDEXED BY sqlite_autoindex_sessions_1 ON s.id = i.value
			 UNION
			 SELECT f.root_id, s.id, s.workspace_id, s.profile_id, s.name, s.worktree_id, s.branch
			 FROM family f
			 CROSS JOIN sessions s INDEXED BY idx_sessions_parent ON s.parent_session_id = f.id
			 WHERE s.workspace_id = f.workspace_id AND s.profile_id = f.profile_id AND COALESCE(s.lineage_kind, '') NOT IN ('fork', 'continue')
			)
			SELECT f.root_id, f.id, f.workspace_id, f.profile_id, CAST(COALESCE(f.name, '') AS TEXT) AS name,
			 CAST(COALESCE(f.worktree_id, '') AS TEXT) AS worktree_id, COALESCE(w.name, '') AS worktree_name,
			 CAST(CASE WHEN COALESCE(f.worktree_id, '') <> '' THEN
			  CASE WHEN w.state IN ('pending','ready') THEN CASE WHEN ws.detached = 1 THEN '' ELSE COALESCE(ws.branch,w.branch,'') END ELSE '' END
			  ELSE f.branch END AS TEXT) AS branch
			FROM family f
			LEFT JOIN worktrees w ON COALESCE(f.worktree_id, '') <> '' AND w.id = f.worktree_id AND w.workspace_id = f.workspace_id
			LEFT JOIN worktree_status ws ON w.id IS NOT NULL AND ws.worktree_id = w.id`,
			`["tree-0-0"]`,
		)
		if !strings.Contains(familyPlan, "USING COVERING INDEX idx_sessions_parent") ||
			strings.Contains(familyPlan, "SCAN s") {
			t.Fatalf("[%s] ReadSessionWorkFamily degraded plan:\n%s", phase, familyPlan)
		}

		// 2. readContinuedTreeParents: never SCAN origin.
		contPlan := explainQueryPlan(
			t,
			db.readDB,
			sessionContinuedTreeParentsQuery,
			`[{"ID":"tree-0-0","WorkspaceID":"ws-rel","ProfileID":"00000000000000000000000000"}]`,
		)
		if !strings.Contains(contPlan, "SEARCH origin USING INDEX sqlite_autoindex_sessions_1") ||
			strings.Contains(contPlan, "SCAN origin") {
			t.Fatalf("[%s] readContinuedTreeParents degraded plan:\n%s", phase, contPlan)
		}

		// 3. SessionCatalogRelations + annotatedCatalogCountsSQL: never SCAN forge_pull_requests or sessions.
		relSQL, relArgs, err := sessionCatalogRelationsSQL(relQuery, nowStr, "")
		if err != nil {
			t.Fatal(err)
		}
		relPlan := explainQueryPlan(t, db.readDB, relSQL, relArgs...)
		if strings.Contains(relPlan, "SCAN f") ||
			!strings.Contains(relPlan, "USING COVERING INDEX idx_sessions_parent") {
			t.Fatalf("[%s] sessionCatalogRelationsSQL degraded plan:\n%s", phase, relPlan)
		}
		annSQL, annArgs, err := annotatedCatalogCountsSQL(relQuery)
		if err != nil {
			t.Fatal(err)
		}
		annPlan := explainQueryPlan(t, db.readDB, annSQL, annArgs...)
		if strings.Contains(annPlan, "SCAN f") ||
			!strings.Contains(annPlan, "USING COVERING INDEX idx_sessions_parent") {
			t.Fatalf("[%s] annotatedCatalogCountsSQL degraded plan:\n%s", phase, annPlan)
		}

		// 4. SessionFailureSummary: partial index, no TEMP B-TREE FOR ORDER BY.
		failCountPlan := explainQueryPlan(
			t,
			db.readDB,
			`SELECT trim(failure_kind), COUNT(1) FROM sessions
			 WHERE failure_kind IS NOT NULL AND failure_kind <> '' AND trim(failure_kind) <> '' GROUP BY 1`,
		)
		if !strings.Contains(failCountPlan, "idx_sessions_failure_summary") {
			t.Fatalf("[%s] SessionFailureSummary counts plan missing partial index:\n%s", phase, failCountPlan)
		}
		failRecentPlan := explainQueryPlan(
			t,
			db.readDB,
			`SELECT id, agent_name, provider, workspace_id, state, failure_kind,
			 failure_summary, crash_bundle_path, updated_at FROM sessions
			 WHERE failure_kind IS NOT NULL AND failure_kind <> '' AND trim(failure_kind) <> ''
			 AND trim(failure_kind) <> 'cancellation'
			 ORDER BY updated_at DESC, created_at DESC, id DESC LIMIT 10`,
		)
		if !strings.Contains(failRecentPlan, "idx_sessions_failure_summary") ||
			strings.Contains(failRecentPlan, "TEMP B-TREE FOR ORDER BY") {
			t.Fatalf("[%s] SessionFailureSummary recent plan degraded:\n%s", phase, failRecentPlan)
		}
		failWindowPlan := explainQueryPlan(
			t,
			db.readDB,
			`SELECT trim(failure_kind), COUNT(1), MAX(updated_at) FROM sessions
			 WHERE failure_kind IS NOT NULL AND failure_kind <> '' AND trim(failure_kind) <> '' AND updated_at >= ?
			 GROUP BY 1 ORDER BY 1`,
			store.FormatTimestamp(time.Now()),
		)
		if !strings.Contains(failWindowPlan, "idx_sessions_failure_summary (updated_at>?)") {
			t.Fatalf("[%s] SessionFailuresSince plan reads failures outside its window:\n%s", phase, failWindowPlan)
		}

		// 5. LatestEventSummaryAt: ordered index scan, no TEMP B-TREE.
		profileScope := store.ReadScope{ProfileID: store.DefaultProfileID}
		for _, tc := range []struct {
			workspaceID, wantIndex string
		}{
			{wantIndex: "idx_summaries_profile_timestamp"},
			{workspaceID: "ws-rel", wantIndex: "idx_summaries_workspace"},
		} {
			latestSQL, latestArgs := latestEventSummaryStatement(store.OverviewWorkspaceQuery{
				ReadScope: profileScope, WorkspaceID: tc.workspaceID,
			})
			latestPlan := explainQueryPlan(t, db.readDB, latestSQL, latestArgs...)
			if !strings.Contains(latestPlan, tc.wantIndex) || strings.Contains(latestPlan, "TEMP B-TREE") {
				t.Fatalf("[%s] LatestEventSummaryAt(%q) plan degraded:\n%s", phase, tc.workspaceID, latestPlan)
			}
		}

		// 6. Partial indexes on reply watches, subagents, loop executions, input queue, tool processes.
		for _, tc := range []struct {
			name      string
			query     string
			args      []any
			wantIndex string
			forbid    string
		}{
			{
				name:      "ListReplyWatches",
				query:     `SELECT * FROM session_prompt_reply_watches WHERE state IN ('armed', 'fired') ORDER BY created_at, id`,
				wantIndex: "idx_reply_watches_pending",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "ListPendingReplyWatchesByTarget",
				query:     `SELECT * FROM session_prompt_reply_watches WHERE target_session_id = ? AND state IN ('armed', 'fired') ORDER BY created_at, id`,
				args:      []any{"leaf-1"},
				wantIndex: "idx_reply_watches_target_pending",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "RearmFailedReplyWatch",
				query:     `UPDATE session_prompt_reply_watches SET state = 'armed', abandon_reason = NULL WHERE admission_id = ? AND state = 'abandoned' AND abandon_reason = 'send_failed'`,
				args:      []any{"adm-3"},
				wantIndex: "idx_reply_watches_rearm",
			},
			{
				name:      "ListUnfinalizedDelegatedSubagents",
				query:     `SELECT * FROM session_subagents WHERE origin = 'delegated' AND status IN ('queued','running','waiting') ORDER BY created_at,id`,
				wantIndex: "idx_session_subagents_live",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "ListPendingSubagents",
				query:     `SELECT * FROM session_subagents WHERE delivery = 'pending' ORDER BY created_at,id`,
				wantIndex: "idx_session_subagents_delivery_pending",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "AdvanceEventSummaryTallies",
				query:     eventSummaryTallyAdvance,
				args:      []any{int64(40), nowStr},
				wantIndex: "SEARCH e USING INTEGER PRIMARY KEY (rowid>?)",
				forbid:    "SCAN e",
			},
			{
				name:      "ExcludeDeletedSessionsFromEventSummaryTallies",
				query:     eventSummaryTallyAdvance,
				args:      []any{int64(40), nowStr},
				wantIndex: "SEARCH ds USING COVERING INDEX sqlite_autoindex_telemetry_deleted_sessions_1 (session_id=?)",
				forbid:    "SCAN ds",
			},
			{
				name:      "CountLiveWorktreesByPath",
				query:     `SELECT COUNT(*) FROM worktrees WHERE path = ? AND state NOT IN ('removed', 'dismissed')`,
				args:      []any{"/work/trees/one"},
				wantIndex: "idx_worktrees_owned_path",
				forbid:    "SCAN worktrees",
			},
			{
				name:      "ListOpenLoopExecutions",
				query:     `SELECT * FROM loop_executions AS e INDEXED BY idx_loop_executions_open WHERE e.status IN ('queued', 'claimed', 'starting', 'running') ORDER BY e.queued_at ASC, e.id ASC`,
				wantIndex: "idx_loop_executions_open",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "ListStaleDispatchingSessionInputs",
				query:     `SELECT session_id, id FROM session_input_queue WHERE status = 'dispatching' AND (owner_kind IS NULL OR owner_kind = 'synthetic') ORDER BY session_id, enqueued_at, id`,
				wantIndex: "idx_session_input_queue_dispatching",
				forbid:    "TEMP B-TREE FOR ORDER BY",
			},
			{
				name:      "ReplyWatchMessageInputs",
				query:     `SELECT * FROM session_input_queue WHERE session_id = ? AND message_id <> '' AND message_id = ? ORDER BY enqueued_at, id`,
				args:      []any{"leaf-0", "msg-1"},
				wantIndex: "idx_session_input_queue_session_message",
			},
			{
				name:      "HumanSessionTurn",
				query:     `SELECT 1 FROM session_input_queue WHERE session_id = ? AND turn_id = ? AND origin_class = 'human' AND status IN ('dispatching','sent')`,
				args:      []any{"leaf-0", "turn-1"},
				wantIndex: "idx_session_input_queue_human_turn",
			},
			{
				name:      "ListToolProcessesByTerminal",
				query:     `SELECT id FROM tool_processes WHERE terminal_id <> '' AND terminal_id = ?`,
				args:      []any{"term-1"},
				wantIndex: "idx_tool_processes_terminal",
			},
		} {
			target := db.readDB
			if strings.HasPrefix(tc.query, "UPDATE ") {
				target = db.db
			}
			plan := explainQueryPlan(t, target, tc.query, tc.args...)
			if !strings.Contains(plan, tc.wantIndex) {
				t.Fatalf("[%s] %s plan missing %s:\n%s", phase, tc.name, tc.wantIndex, plan)
			}
			if tc.forbid != "" && strings.Contains(plan, tc.forbid) {
				t.Fatalf("[%s] %s plan contains forbidden %q:\n%s", phase, tc.name, tc.forbid, plan)
			}
		}

		// 7. Event summary pages: the index delivers the arrival order, so a page stops at its limit.
		// Only the failures and the merged types of a component need a sort, and both stay small.
		allProfiles := store.ReadScope{AllProfiles: true}
		for _, tc := range []struct {
			name  string
			query store.EventSummaryQuery
			want  string
			sorts bool
		}{
			{name: "all profiles", query: store.EventSummaryQuery{ReadScope: allProfiles}, want: "SCAN e"},
			{
				name:  "one profile",
				query: store.EventSummaryQuery{ReadScope: profileScope}, want: "idx_summaries_profile_sequence (profile_id=?)",
			},
			{
				name:  "older page",
				query: store.EventSummaryQuery{ReadScope: profileScope, BeforeSequence: 40},
				want:  "idx_summaries_profile_sequence (profile_id=? AND seq<?)",
			},
			{
				name:  "newer page",
				query: store.EventSummaryQuery{ReadScope: profileScope, AfterSequence: 10},
				want:  "idx_summaries_profile_sequence (profile_id=? AND seq>?)",
			},
			{
				name:  "time window",
				query: store.EventSummaryQuery{ReadScope: profileScope, Since: now},
				want:  "idx_summaries_profile_sequence (profile_id=? AND seq>?)",
			},
			{
				name:  "workspace",
				query: store.EventSummaryQuery{ReadScope: profileScope, WorkspaceID: "ws-rel"}, want: "idx_summaries_workspace",
			},
			{
				name:  "session",
				query: store.EventSummaryQuery{ReadScope: profileScope, SessionID: "leaf-0"}, want: "idx_summaries_session",
			},
			{
				name:  "worktree",
				query: store.EventSummaryQuery{ReadScope: allProfiles, WorkspaceID: "ws-rel", WorktreeID: "wt-1"},
				want:  "idx_summaries_worktree",
			},
			{name: "run", query: store.EventSummaryQuery{ReadScope: allProfiles, RunID: "run-1"}, want: "idx_summaries_run"},
			{
				name:  "actor",
				query: store.EventSummaryQuery{ReadScope: allProfiles, ActorKind: "human", ActorID: "one"},
				want:  "idx_summaries_actor (actor_kind=? AND actor_id=?)",
			},
			{
				name:  "type",
				query: store.EventSummaryQuery{ReadScope: allProfiles, Type: "agent.tool_call"}, want: "idx_summaries_type",
			},
			{
				name:  "component",
				query: store.EventSummaryQuery{ReadScope: allProfiles, Component: "hook"},
				want:  "idx_summaries_type (type=?)", sorts: true,
			},
			{
				name:  "failures",
				query: store.EventSummaryQuery{ReadScope: profileScope, ErrorOnly: true},
				want:  "idx_summaries_failures_timestamp", sorts: true,
			},
		} {
			var floor int64
			if !tc.query.Since.IsZero() {
				floor = 30
			}
			pageSQL, pageArgs := eventSummaryPageStatement(tc.query, floor)
			plan := explainQueryPlan(t, db.readDB, pageSQL, pageArgs...)
			page, owners, found := strings.Cut(plan, "SCAN page")
			if !found || !strings.Contains(page, tc.want) || (!tc.sorts && strings.Contains(page, "TEMP B-TREE")) {
				t.Fatalf("[%s] event page of %s degraded, want %s:\n%s", phase, tc.name, tc.want, plan)
			}
			if !strings.Contains(owners, "SEARCH e USING INTEGER PRIMARY KEY") || strings.Contains(owners, "SCAN") {
				t.Fatalf("[%s] event page of %s does not look its rows up by key:\n%s", phase, tc.name, plan)
			}
		}
		floorPlan := explainQueryPlan(t, db.readDB, eventSummaryFloorQuery, nowStr)
		if !strings.Contains(floorPlan, "USING COVERING INDEX idx_summaries_timestamp (timestamp>?)") {
			t.Fatalf("[%s] event page time bound degraded:\n%s", phase, floorPlan)
		}
	}

	t.Run("Should use indexed plans before ANALYZE", func(t *testing.T) {
		checkPlans(t, "before-analyze")
	})

	if _, err := db.db.ExecContext(ctx, "ANALYZE"); err != nil {
		t.Fatalf("ANALYZE main db: %v", err)
	}
	if _, err := db.telemetry.DB().ExecContext(ctx, "ANALYZE"); err != nil {
		t.Fatalf("ANALYZE telemetry db: %v", err)
	}

	t.Run("Should preserve indexed plans after ANALYZE", func(t *testing.T) {
		checkPlans(t, "after-analyze")
	})
}

func BenchmarkSessionFailureSummaryAndLatestTelemetry(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			b.Error(err)
		}
	})
	if _, err := db.db.ExecContext(ctx, runtimeRelationsSeed); err != nil {
		b.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `
		UPDATE sessions SET failure_kind = 'process', failure_summary = 'boom'
		WHERE id IN ('leaf-0', 'leaf-1', 'leaf-2', 'leaf-3', 'leaf-4');
	`); err != nil {
		b.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	summaries := make([]store.EventSummary, 0, 5000)
	for i := range 5000 {
		summaries = append(summaries, store.EventSummary{
			ID:          fmt.Sprintf("bench-sum-%05d", i),
			ProfileID:   store.DefaultProfileID,
			SessionID:   "leaf-0",
			WorkspaceID: "ws-rel",
			Type:        "agent.message",
			AgentName:   "coder",
			Provider:    "codex",
			Outcome:     "info",
			Summary:     "event",
			Timestamp:   now.Add(time.Duration(i) * time.Second),
		})
	}
	if err := db.WriteEventSummaries(ctx, summaries); err != nil {
		b.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, "ANALYZE"); err != nil {
		b.Fatal(err)
	}
	if _, err := db.telemetry.DB().ExecContext(ctx, "ANALYZE"); err != nil {
		b.Fatal(err)
	}

	b.Run("SessionFailureSummary", func(b *testing.B) {
		scope := store.ReadScope{AllProfiles: true}
		b.ReportAllocs()
		for b.Loop() {
			summary, err := db.SessionFailureSummary(ctx, scope)
			if err != nil || summary.Total != 5 || len(summary.Recent) != 5 {
				b.Fatalf("SessionFailureSummary() = (%+v, %v)", summary, err)
			}
		}
	})

	b.Run("LatestEventSummaryAt", func(b *testing.B) {
		q := store.OverviewWorkspaceQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}}
		b.ReportAllocs()
		for b.Loop() {
			ts, err := db.LatestEventSummaryAt(ctx, q)
			if err != nil || ts.IsZero() {
				b.Fatalf("LatestEventSummaryAt() = (%v, %v)", ts, err)
			}
		}
	})

	b.Run("SessionWorkFamilyAnalyzed", func(b *testing.B) {
		ids := `["tree-0-0","tree-1-0","tree-2-0","tree-3-0","tree-4-0","tree-5-0","tree-6-0","tree-7-0","tree-8-0","tree-9-0"]`
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.SessionRepo.readQueries.ReadSessionWorkFamily(ctx, ids)
			if err != nil || len(rows) != 170 {
				b.Fatalf("ReadSessionWorkFamily() = (%d, %v)", len(rows), err)
			}
		}
	})
}
