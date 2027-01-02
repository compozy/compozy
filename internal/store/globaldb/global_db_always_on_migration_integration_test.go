//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/tools"
)

// TestGlobalDBAlwaysOnMigration owns IT-001: migration 00186 renames the v0.5.0 stays_on
// vocabulary in persisted rows. It rebuilds agent_heartbeat_wake_events with the
// definition_not_always_on reason, maps pause reasons, and rewrites agent resource kinds,
// without losing a row or the cross-table workspace cleanup trigger.
func TestGlobalDBAlwaysOnMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should rename stays_on rows and keep every row across reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00186_schema.sql"))
		if err != nil {
			t.Fatalf("open prefix before 00186 error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		seedAlwaysOnMigrationRows(ctx, t, prefixDB)
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close prefix before 00186 error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade through 00186 error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		assertAlwaysOnMigrationRows(ctx, t, upgraded.db)
		assertGlobalMigrationIntegrity(ctx, t, upgraded.db)
		if _, err := upgraded.db.ExecContext(ctx, `INSERT INTO agent_heartbeat_wake_events (
			id, workspace_id, agent_name, source, result, reason, created_at, expires_at
		) VALUES ('wake-old', 'ws-always-on', 'triage', 'scheduler', 'skipped', 'definition_not_stays_on', ?, ?)`,
			alwaysOnMigrationNow, alwaysOnMigrationNow); err == nil {
			t.Fatal("insert definition_not_stays_on after 00186 succeeded, want CHECK failure")
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded database error = %v", err)
		}

		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("reopen migrated database error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened database error = %v", closeErr)
			}
		})
		assertAlwaysOnMigrationRows(ctx, t, reopened.db)
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(after reopen) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())

		var triggers int
		if err := reopened.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
			WHERE type = 'trigger' AND name = 'workspace_scope_cleanup_after_delete'`).Scan(&triggers); err != nil {
			t.Fatalf("count cleanup trigger error = %v", err)
		}
		if triggers != 1 {
			t.Fatalf("workspace_scope_cleanup_after_delete triggers = %d, want 1", triggers)
		}
		if _, err := reopened.db.ExecContext(ctx, `DELETE FROM agent_instances`); err != nil {
			t.Fatalf("delete instances before workspace delete error = %v", err)
		}
		if _, err := reopened.db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = 'ws-always-on'`); err != nil {
			t.Fatalf("delete workspace error = %v", err)
		}
		if got := countRows(ctx, t, reopened.db, `SELECT COUNT(*) FROM agent_heartbeat_wake_events`); got != 0 {
			t.Fatalf("wake events after workspace delete = %d, want 0 (cleanup trigger fired)", got)
		}
	})

	t.Run("Should migrate an empty database", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("open empty database error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		if err := db.Close(ctx); err != nil {
			t.Fatalf("close empty database error = %v", err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("reopen empty database error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened empty database error = %v", closeErr)
			}
		})
		if got := countRows(ctx, t, reopened.db, `SELECT COUNT(*) FROM agent_heartbeat_wake_events`); got != 0 {
			t.Fatalf("wake events in empty database = %d, want 0", got)
		}
	})
}

var alwaysOnMigrationNow = store.FormatTimestamp(time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC))

func seedAlwaysOnMigrationRows(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	now := alwaysOnMigrationNow
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO workspaces (id, root_dir, add_dirs, name, created_at, updated_at)
			VALUES ('ws-always-on', ?, '[]', 'always-on', ?, ?)`, []any{t.TempDir(), now, now}},
		{`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, session_type, state,
			root_session_id, spawn_depth, created_at, updated_at)
			VALUES ('sess-main', ?, 'scout', 'ws-always-on', 'user', 'stopped', 'sess-main', 0, ?, ?)`,
			[]any{store.DefaultProfileID, now, now}},
		{`INSERT INTO agent_heartbeat_wake_events (id, workspace_id, agent_name, source, result, reason,
			created_at, expires_at) VALUES
			('wake-renamed', 'ws-always-on', 'triage', 'instance_check', 'skipped', 'definition_not_stays_on', ?, ?),
			('wake-sent', 'ws-always-on', 'triage', 'scheduler', 'sent', 'wake_sent', ?, ?),
			('wake-missing', 'ws-always-on', 'triage', 'scheduler', 'skipped', 'definition_missing', ?, ?)`,
			[]any{now, now, now, now, now, now}},
		{`INSERT INTO agent_instances (id, profile_id, agent_name, workspace_id, state, pause_reason,
			main_session_id, created_by_kind, created_by_id, created_at, updated_at) VALUES
			('inst-paused', ?, 'triage', 'ws-always-on', 'paused', 'definition_not_stays_on', NULL, 'operator', 'op', ?, ?),
			('inst-active', ?, 'scout', 'ws-always-on', 'active', '', 'sess-main', 'operator', 'op', ?, ?)`,
			[]any{store.DefaultProfileID, now, now, store.DefaultProfileID, now, now}},
		{`INSERT INTO resource_records (kind, id, version, scope_kind, scope_id, owner_kind, owner_id,
			source_kind, source_id, spec_json, created_at, updated_at) VALUES
			('agent', 'triage', 1, 'user', NULL, 'user', 'u', 'file', 'f', '{"name":"triage","kind":"stays_on","provider":"claude"}', ?, ?),
			('agent', 'helper', 1, 'user', NULL, 'user', 'u', 'file', 'f', '{"name":"helper","kind":"on_demand"}', ?, ?),
			('soul', 'triage', 1, 'user', NULL, 'user', 'u', 'file', 'f', '{"kind":"stays_on"}', ?, ?)`,
			[]any{now, now, now, now, now, now}},
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatalf("seed before 00186 error = %v\n%s", err, statement.query)
		}
	}
}

func assertAlwaysOnMigrationRows(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	for query, want := range map[string]int{
		`SELECT COUNT(*) FROM agent_heartbeat_wake_events`: 3,
		`SELECT COUNT(*) FROM agent_instances`:             2,
		`SELECT COUNT(*) FROM resource_records`:            3,
	} {
		if got := countRows(ctx, t, db, query); got != want {
			t.Fatalf("%s = %d, want %d", query, got, want)
		}
	}
	wantReasons := map[string]string{
		"wake-renamed": "definition_not_always_on",
		"wake-sent":    "wake_sent",
		"wake-missing": "definition_missing",
	}
	for id, want := range wantReasons {
		if got := queryString(
			ctx,
			t,
			db,
			`SELECT reason FROM agent_heartbeat_wake_events WHERE id = ?`,
			id,
		); got != want {
			t.Fatalf("wake %s reason = %q, want %q", id, got, want)
		}
	}
	if got := queryString(ctx, t, db, `SELECT pause_reason FROM agent_instances WHERE id = 'inst-paused'`); got !=
		"definition_not_always_on" {
		t.Fatalf("paused instance reason = %q, want definition_not_always_on", got)
	}
	if got := queryString(ctx, t, db, `SELECT state || '|' || pause_reason || '|' || main_session_id
		FROM agent_instances WHERE id = 'inst-active'`); got != "active||sess-main" {
		t.Fatalf("active instance = %q, want active||sess-main", got)
	}
	wantSpecs := map[string]string{
		`SELECT spec_json FROM resource_records WHERE kind = 'agent' AND id = 'triage'`: `{"name":"triage","kind":"always_on","provider":"claude"}`,
		`SELECT spec_json FROM resource_records WHERE kind = 'agent' AND id = 'helper'`: `{"name":"helper","kind":"on_demand"}`,
		`SELECT spec_json FROM resource_records WHERE kind = 'soul' AND id = 'triage'`:  `{"kind":"stays_on"}`,
	}
	for query, want := range wantSpecs {
		if got := queryString(ctx, t, db, query); got != want {
			t.Fatalf("%s = %s, want %s", query, got, want)
		}
	}
}

func queryString(ctx context.Context, t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var value string
	if err := db.QueryRowContext(ctx, query, args...).Scan(&value); err != nil {
		t.Fatalf("%s error = %v", query, err)
	}
	return value
}

const noAgentProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

func TestGlobalDBAlwaysOnAutonomyMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve user data and recover approvals without replay from 00282 [IT-001]", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		path := filepath.Join(home, GlobalDatabaseName)
		now := time.Date(2099, 1, 2, 12, 0, 0, 0, time.UTC)
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		note, err := agentmemory.NewStore(home).Add(key, now, "Global", "Use the release branch", "")
		if err != nil {
			t.Fatal(err)
		}
		seedAlwaysOnPrefix(t, path, now)
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeGlobalDBForTest(t, db) })
		status, err := store.Status(t.Context(), db.DB(), MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		assertGlobalMigrationIntegrity(t.Context(), t, db.DB())
		assertAlwaysOnRows(t, db.DB())
		assertLegacyApprovalRecovery(t, db, now.Add(time.Minute))
		after, err := agentmemory.NewStore(home).Read(key)
		if err != nil || after.Content != note.Content || after.Digest != note.Digest {
			t.Fatalf("agent note changed after upgrade, error = %v", err)
		}
	})
}

func seedAlwaysOnPrefix(t *testing.T, path string, now time.Time) {
	t.Helper()
	db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00283_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close 00282: %v", err)
		}
	}()
	stamp := store.FormatTimestamp(now)
	insertPrefixRow(t, db, "profiles", map[string]any{
		"id": noAgentProfile, "name": "empty", "color": "#5FBF85", "icon": "circle", "created_at": stamp,
	})
	workspace := registerPrefixWorkspace(t, db, "always-on", t.TempDir())
	for _, profile := range []string{store.DefaultProfileID, noAgentProfile} {
		insertPrefixRow(t, db, "sessions", map[string]any{
			"id": "session-" + profile, "profile_id": profile, "workspace_id": workspace, "agent_name": "coder",
			"provider": "claude", "state": "active", "created_at": stamp, "updated_at": stamp,
		})
		seedLegacyApprovals(t, db, profile, workspace, now)
	}
	insertPrefixRow(t, db, "agent_instances", map[string]any{
		"id": "instance", "profile_id": store.DefaultProfileID, "workspace_id": workspace, "agent_name": "coder",
		"state": "active", "main_session_id": "session-" + store.DefaultProfileID,
		"created_by_kind": "human", "created_by_id": "operator",
		"permission_ceiling": `{"tools_mode":"list"}`, "created_at": stamp, "updated_at": stamp,
	})
	seedLegacyReportsAndJobs(t, db, workspace, stamp)
	for _, mode := range []string{"nonblocking", "blocking"} {
		insertPrefixRow(t, db, "session_pending_interactions", map[string]any{
			"interaction_id": mode, "session_id": "session-" + store.DefaultProfileID,
			"kind": "clarify", "provider_request_id": mode, "status": "pending",
			"payload_json": `{"mode":"` + mode + `"}`, "created_at": stamp,
		})
	}
	for _, state := range []string{"due", "sent"} {
		insertPrefixRow(t, db, "credential_requests", map[string]any{
			"request_id": "crq_" + state, "profile_id": store.DefaultProfileID, "workspace_id": workspace,
			"session_id": "session-" + store.DefaultProfileID, "status": "pending", "subject": []byte("{}"),
			"offered_seconds": "[60]",
			"subject_digest":  "digest", "fields_json": "[]", "use_digest": state,
			"created_at": now.Add(-time.Hour).Unix(), "expires_at": now.Add(6 * time.Hour).Unix(),
			"reminder_state": state, "reminder_at": now.Add(-30 * time.Minute).Unix(),
		})
	}
	// The prefix template copies only compozy.db. Version 00282 requires the relocated telemetry database.
	if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), db, path); err != nil {
		t.Fatal(err)
	}
}

func seedLegacyApprovals(t *testing.T, db *sql.DB, profile, workspace string, now time.Time) {
	t.Helper()
	for _, command := range []string{"first", "second", "transcript-component", "running"} {
		id := "apr_" + profile + "_" + command
		row := map[string]any{
			"approval_id": id, "invocation_id": "invoke-" + id, "profile_id": profile, "workspace_id": workspace,
			"command_id": command, "target_kind": "tool", "tool_id": "compozy__test", "args_json": `{"value":1}`,
			"approval_status": "pending", "requested_at": now.UnixMilli(), "expires_at": now.Add(time.Hour).UnixMilli(),
		}
		switch command {
		case "transcript-component":
			row["target_json"] = `{"session_id":"session-` + profile +
				`","block_id":"block","action_id":"action","input_digest":"digest"}`
			row["args_json"] = "{}"
		case "running":
			row["approval_status"] = "approved"
			row["execution_status"] = "dispatching"
			row["resume_fence"] = 1
			row["resolved_at"] = now.UnixMilli()
		}
		insertPrefixRow(t, db, "tool_approval_pending", row)
	}
}

func seedLegacyReportsAndJobs(t *testing.T, db *sql.DB, workspace, stamp string) {
	t.Helper()
	insertPrefixRow(t, db, "agent_instance_reports", map[string]any{
		"id": "report", "instance_id": "instance", "source_key": "check:1", "kind": "proposal", "state": "delivered",
		"payload": `{"proposals":[{"title":"First"},{"title":"Second"}]}`, "picks_tracked": 1, "created_at": stamp,
	})
	insertPrefixRow(t, db, "agent_instance_proposal_picks", map[string]any{
		"report_id": "report", "proposal_index": 0, "instance_id": "instance", "actor": "operator",
		"target_session_id": "session-" + store.DefaultProfileID, "picked_at": stamp,
	})
	insertPrefixRow(t, db, "agent_instance_proposal_dispositions", map[string]any{
		"report_id": "report", "proposal_index": 1, "instance_id": "instance", "state": "snoozed",
		"snoozed_until": "2099-01-03T00:00:00Z", "actor": "operator", "updated_at": stamp,
	})
	insertPrefixRow(t, db, "agent_instance_proposal_seen", map[string]any{"report_id": "report", "proposal_index": 1})
	for _, mode := range []string{"check", "report_always"} {
		insertPrefixRow(t, db, "automation_jobs", map[string]any{
			"id": mode, "name": mode, "profile_id": store.DefaultProfileID, "workspace_id": workspace,
			"scope": "workspace", "agent_name": "coder", "prompt": "Review changes", "retry": "{}", "fire_limit": "{}",
			"target_kind": "agent_instance", "delivery_mode": mode, "created_at": stamp, "updated_at": stamp,
		})
	}
	insertPrefixRow(t, db, "agent_instance_job_read_status", map[string]any{
		"job_id":           "check",
		"instance_id":      "instance",
		"last_read_status": "ok",
		"last_run_id":      "run",
		"updated_at":       stamp,
	})
	insertPrefixRow(t, db, "automation_suggestions", map[string]any{
		"id": "suggestion", "profile_id": store.DefaultProfileID, "source": "usage", "dedup_key": "daily",
		"status": "pending", "payload": `{"name":"Daily"}`, "created_at": stamp,
	})
}

func assertAlwaysOnRows(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, check := range []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM agent_instances WHERE id='instance' AND main_session_id='session-'||profile_id
			AND permission_ceiling='{"tools_mode":"list"}' AND grant_ceiling='' AND monthly_limit_tokens IS NULL
			AND monthly_limit_usd IS NULL AND follow_ups_enabled=1 AND auto_memory_enabled=1`, 1},
		{`SELECT count(*) FROM agent_instance_reports r
			JOIN agent_instances i ON i.id=r.instance_id
			JOIN agent_instance_proposal_picks p ON p.report_id=r.id
			JOIN agent_instance_proposal_dispositions d ON d.report_id=r.id
			JOIN agent_instance_proposal_seen s ON s.report_id=r.id
			WHERE r.id='report' AND r.instance_id='instance' AND r.kind='proposal' AND r.state='delivered'
			AND r.payload='{"proposals":[{"title":"First"},{"title":"Second"}]}' AND r.picks_tracked=1
			AND p.proposal_index=0 AND p.target_session_id=i.main_session_id
			AND d.proposal_index=1 AND d.state='snoozed'
			AND d.snoozed_until='2099-01-03T00:00:00Z' AND s.proposal_index=1`, 1},
		{`SELECT count(*) FROM automation_jobs WHERE id IN ('check','report_always') AND delivery_mode=id
			AND prompt='Review changes' AND authored_by='' AND author_level='' AND grant_ceiling=''`, 2},
		{`SELECT count(*) FROM agent_instance_job_read_status WHERE job_id='check'
			AND instance_id='instance' AND last_read_status='ok' AND last_run_id='run'`, 1},
		{`SELECT count(*) FROM automation_suggestions WHERE id='suggestion' AND status='pending'
			AND payload='{"name":"Daily"}' AND evidence_json='[]'`, 1},
		{`SELECT count(*) FROM request_reminders r JOIN sessions s ON s.id=r.session_id
            AND s.workspace_id=r.workspace_id AND s.profile_id=r.profile_id
            WHERE r.request_kind='question' AND r.request_id='nonblocking' AND r.ended_at IS NULL`, 3},
		{`SELECT count(*) FROM request_reminders WHERE request_kind='question' AND request_id='blocking'`, 0},
		{`SELECT count(*) FROM request_reminders r JOIN credential_requests c
			ON r.request_id=c.request_id AND r.profile_id=c.profile_id AND r.session_id=c.session_id AND r.workspace_id=c.workspace_id
			WHERE r.request_kind='credential' AND c.status='pending' AND
			((r.step=1 AND r.request_id='crq_due' AND r.state='waiting')
			OR (r.step=1 AND r.request_id='crq_sent' AND r.state='sent')
			OR (r.step=2 AND r.request_id IN ('crq_due','crq_sent') AND r.state='waiting'))`, 4},
		{`SELECT count(*) FROM tool_approval_pending WHERE session_id IS NULL AND instance_id IS NULL
			AND request_digest='' AND wake_state='none'
			AND (command_id<>'transcript-component' OR json_extract(target_json,'$.session_id')='session-'||profile_id)
			AND origin=CASE WHEN command_id='transcript-component' THEN 'component' ELSE 'palette' END`, 8},
	} {
		var count int
		if err := db.QueryRowContext(t.Context(), check.query).Scan(&count); err != nil || count != check.want {
			t.Errorf("%s returned %d, want %d, error = %v", check.query, count, check.want, err)
		}
	}
	for _, query := range []string{
		`UPDATE automation_jobs SET profile_id=? WHERE id='check' AND profile_id<>?`,
		`UPDATE tool_approval_pending SET profile_id=? WHERE command_id='first' AND profile_id<>?`,
	} {
		_, err := db.ExecContext(t.Context(), query, noAgentProfile, noAgentProfile)
		requireSQLiteConstraintError(t, err)
	}
}

func assertLegacyApprovalRecovery(t *testing.T, db *GlobalDB, now time.Time) {
	t.Helper()
	if _, err := db.RecoverDispatchingApprovals(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	again, err := db.RecoverDispatchingApprovals(t.Context(), now)
	if err != nil || len(again) != 0 {
		t.Fatalf("second recovery returned %d approvals, error = %v", len(again), err)
	}
	for _, profile := range []string{store.DefaultProfileID, noAgentProfile} {
		ctx := tools.WithApprovalProfile(t.Context(), profile)
		prefix := "apr_" + profile + "_"
		running, err := db.GetApproval(ctx, prefix+"running")
		if err != nil || running.ExecutionStatus != tools.ApprovalUncertain || !running.ResumeFence {
			t.Fatalf("recovered approval for %s = %#v, error = %v", profile, running, err)
		}
		_, err = db.ResolveApproval(ctx, running.ApprovalID, tools.ApprovalApproved, now)
		if !errors.Is(err, tools.ErrApprovalTerminal) {
			t.Fatalf("replay for %s returned %v, want terminal approval", profile, err)
		}
		for _, command := range []string{"first", "second", "transcript-component"} {
			id := prefix + command
			result, err := db.ResolveApproval(ctx, id, tools.ApprovalApproved, now)
			if err != nil || result.CommandID != command || result.ProfileID != profile ||
				result.InvocationID != "invoke-"+id || result.Target.Kind != tools.ApprovalTargetTool ||
				result.ApprovalStatus != tools.ApprovalApproved ||
				result.ExecutionStatus != tools.ApprovalDispatching || !result.ResumeFence {
				t.Fatalf("resolve %s = %#v, error = %v", id, result, err)
			}
		}
	}
}

func TestDeliveryGapMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a pending delivery without a finding", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00298_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		workspace := registerPrefixWorkspace(t, prefix, "delivery", t.TempDir())
		stamp := store.FormatTimestamp(time.Now())
		insertPrefixRow(t, prefix, "sessions", map[string]any{
			"id":           "main",
			"profile_id":   store.DefaultProfileID,
			"workspace_id": workspace,
			"agent_name":   "coder",
			"provider":     "claude",
			"state":        "active",
			"created_at":   stamp,
			"updated_at":   stamp,
		})
		insertPrefixRow(t, prefix, "turn_checks", map[string]any{"origin_session_id": "main", "request_id": "request",
			"checked_turn_id": "turn", "state": "due", "updated_at": 123})
		ctx := globalMigrationTestContext(t)
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, prefix, path), prefix.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeGlobalDBForTest(t, db) })
		assertTableColumns(t, db.DB(), "turn_checks", []string{
			"origin_session_id", "request_id", "state", "correction_session_id", "correction_message_id",
			"checked_turn_id", "published_at", "updated_at", "gap", "next_action", "evidence_json",
		})
		got, err := db.DeliveryCheck(t.Context(), "main", "request")
		want := store.DeliveryCheck{
			OriginSessionID: "main",
			RequestID:       "request",
			CheckedTurnID:   "turn",
			State:           "due",
			UpdatedAt:       123,
		}
		if err != nil || got != want {
			t.Fatalf("migrated delivery=%+v error=%v", got, err)
		}
		status, err := store.Status(t.Context(), db.DB(), MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

// IT-027. Migration 00303 allows a User run without changing project ownership.
func TestFirstTaskScopeMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should retain project results and protect User runs when the project is deleted", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00303_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		_, err = prefix.ExecContext(ctx, `INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
			VALUES ('p','/project','project','2026-01-01','2026-01-01');
			INSERT INTO first_task_runs(id,profile_id,workspace_id,task_id,state,provider,model,
				reads_json,result,idempotency_key,created_at,finished_at)
			VALUES ('old','00000000000000000000000000','p','project-overview','done','claude','model',
				'["README.md"]','saved','previous','2026-01-01','2026-01-02')`)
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
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		repo := db.FirstTasks()
		old, err := repo.Find(ctx, store.DefaultProfileID, "p", "previous")
		if err != nil || old.ID != "old" || old.State != "done" || old.Result != "saved" ||
			len(old.Reads) != 1 || old.Reads[0] != "README.md" {
			t.Fatal(old, err)
		}
		user := firsttask.Run{
			ID:       "new",
			Profile:  old.Profile,
			TaskID:   "text-to-summary",
			Provider: "claude",
			Model:    "model",
		}
		if err := repo.Insert(ctx, &user, "previous"); !errors.Is(err, firsttask.ErrActive) {
			t.Fatalf("duplicate key across scopes: %v", err)
		}
		if err := repo.Insert(ctx, &user, "next"); err != nil {
			t.Fatal(err)
		}
		old.ID = "another"
		if err := repo.Insert(ctx, &old, "another"); !errors.Is(err, firsttask.ErrActive) {
			t.Fatalf("concurrent run across scopes: %v", err)
		}
		if err := db.DeleteWorkspace(ctx, "p"); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Get(ctx, old.Profile, "p", "old"); !errors.Is(err, firsttask.ErrNotFound) {
			t.Fatalf("deleted project run: %v", err)
		}
		if got, err := repo.Get(ctx, user.Profile, "", user.ID); err != nil || got.State != "running" {
			t.Fatal(got, err)
		}
		assertGlobalMigrationIntegrity(ctx, t, db.db)
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestNoticeMigration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve earlier decisions and count only new impressions across two restarts [IT-009]",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00306_schema.sql"))
			if err != nil {
				t.Fatal(err)
			}
			old := time.Now().UTC().Add(-26 * time.Hour)
			stamp := store.FormatTimestamp(old)
			insertPrefixRow(
				t,
				db,
				"agent_instances",
				map[string]any{"id": "agent", "profile_id": store.DefaultProfileID,
					"agent_name": "coder", "state": "active", "created_by_kind": "human", "created_by_id": "operator",
					"created_at": stamp, "updated_at": stamp},
			)
			insertPrefixRow(
				t,
				db,
				"agent_proposal_outcomes",
				map[string]any{"report_id": "earlier", "proposal_index": 0,
					"instance_id": "agent", "kind": "mail", "outcome": "seen", "at": old.UnixMicro()},
			)
			insertPrefixRow(t, db, "agent_instance_reports", map[string]any{
				"id":               "earlier",
				"instance_id":      "agent",
				"source_key":       "occ:earlier",
				"kind":             "proposal",
				"created_at":       stamp,
				"event_session_id": "prior",
				"event_seq":        1,
				"payload":          `{"proposals":[{"kind":"mail","title":"Review","body":"Read"}]}`,
			})
			if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, db, path), db.Close()); err != nil {
				t.Fatal(err)
			}
			start := time.Now().Add(-time.Second)
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t) // Each upgrade can use most of one deadline.
			after, err := upgraded.Instances().IgnoreAfter(ctx, "agent")
			if err != nil || after.Before(start) || after.After(time.Now()) {
				t.Fatal(after, err)
			}
			if _, err := upgraded.DB().ExecContext(ctx, `INSERT INTO agent_proposal_outcomes
   (report_id,proposal_index,instance_id,kind,outcome,at) VALUES('later',0,'agent','mail','seen',?)`,
				after.UnixMicro()+1); err != nil {
				t.Fatal(err)
			}
			closeGlobalDBForTest(t, upgraded)
			for range 2 {
				current, err := openGlobalMigrationUpgrade(t, path)
				if err != nil {
					t.Fatal(err)
				}
				ctx = globalMigrationTestContext(t)
				repo := current.Instances()
				repo.now = func() time.Time { return after.Add(25 * time.Hour) }
				got, err := repo.IgnoreAfter(ctx, "agent")
				if err != nil || !got.Equal(after) {
					t.Fatal(got, err)
				}
				kinds, err := repo.ProposalKinds(ctx, "agent")
				if err != nil || len(kinds) != 1 || kinds[0].Seen != 2 || kinds[0].Ignored != 1 ||
					kinds[0].HeldUntil == nil {
					t.Fatal(kinds, err)
				}
				var n int
				if err := current.DB().QueryRowContext(ctx, `SELECT count(*) FROM agent_instance_reports
    WHERE id='earlier' AND event_seq=1 AND NOT EXISTS(SELECT 1 FROM agent_notices)`).Scan(&n); err != nil || n != 1 {
					t.Fatal(n, err)
				}
				closeGlobalDBForTest(t, current)
			}
		},
	)
}

// IT-017. Existing agents start at generation one. A move receipt outlives its agent.
func TestAgentInstanceMoveMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a paused agent and retain its move after deletion", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00308_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := store.FormatTimestamp(time.Now())
		insertPrefixRow(t, db, "agent_instances", map[string]any{
			"id":              "existing",
			"profile_id":      store.DefaultProfileID,
			"agent_name":      "coder",
			"state":           "paused",
			"pause_reason":    "manual",
			"created_by_kind": "human",
			"created_by_id":   "operator",
			"created_at":      now,
			"updated_at":      now,
		})
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, db, path), db.Close()); err != nil {
			t.Fatal(err)
		}
		next, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		a, err := next.Instances().Get(ctx, "existing")
		if err != nil || a.OwnerGeneration != 1 || a.MovedToComputerID != "" || a.MovedToComputerName != "" ||
			a.State != "paused" || a.PauseReason != "manual" {
			t.Fatal("migration changed ownership or pause", err)
		}
		j := &instancemove.Journal{
			MoveID: "im_receipt", InstanceID: a.ID, Generation: 2,
			Source: instancemove.Endpoint{ComputerID: "first"},
			Target: instancemove.Endpoint{ComputerID: "second", ProfileID: a.ProfileID},
			Role:   instancemove.Target, Phase: instancemove.Archive, Stopping: true,
			Token: "test", Timeout: time.Minute, Deadline: time.Now(),
		}
		if err := next.Instances().InsertMove(ctx, j); err != nil {
			t.Fatal(err)
		}
		// The generation in the journal advances before the local archive commits.
		pending, err := next.Instances().OwnedMove(ctx, a.ID)
		if err != nil || !pending.Stopping || pending.Generation != 2 || pending.Timeout != time.Minute {
			t.Fatal("lost the pending archive", err)
		}
		pending.Phase, pending.Stopping = instancemove.Superseded, false
		if err := next.Instances().SaveMove(ctx, pending); err != nil {
			t.Fatal(err)
		}
		if _, err := next.DB().ExecContext(ctx, "DELETE FROM agent_instances WHERE id='existing'"); err != nil {
			t.Fatal(err)
		}
		closeGlobalDBForTest(t, next)
		reopened, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		defer closeGlobalDBForTest(t, reopened)
		if queryString(
			ctx,
			t,
			reopened.DB(),
			"SELECT phase FROM agent_instance_moves WHERE move_id='im_receipt'",
		) != instancemove.Superseded {
			t.Fatal("lost journal after restart")
		}
	})
}

// IT-026. A hold belongs to the local session until the person sends a message or deletes it.
func TestNativeAppStopMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the session and cascade its desktop hold on deletion", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00311_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		stamp := store.FormatTimestamp(time.Now())
		insertPrefixRow(t, db, "sessions", map[string]any{
			"id": "local", "profile_id": store.DefaultProfileID, "scope": "global", "workspace_id": "",
			"agent_name": "coder", "state": "stopped", "created_at": stamp, "updated_at": stamp,
		})
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, db, path), db.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		assertGlobalMigrationIntegrity(ctx, t, upgraded.db)
		if err := upgraded.StopNativeApps(ctx, []string{"local"}); err != nil {
			t.Fatal(err)
		}
		closeGlobalDBForTest(t, upgraded)
		current, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		defer closeGlobalDBForTest(t, current)
		ctx = globalMigrationTestContext(t)
		stops, err := current.NativeAppStops(ctx, store.DefaultProfileID)
		if err != nil || len(stops) != 1 || stops[0].SessionID != "local" || stops[0].AgentName != "coder" {
			t.Fatalf("stops after reopen = %+v, %v", stops, err)
		}
		if err := current.DeleteSession(ctx, "local"); err != nil {
			t.Fatal(err)
		}
		if held, err := current.NativeAppStopped(ctx, "local"); err != nil || held {
			t.Fatalf("stop after deletion = %t, %v", held, err)
		}
	})
}
