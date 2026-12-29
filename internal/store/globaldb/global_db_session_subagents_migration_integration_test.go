//go:build integration

package globaldb

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func TestSubagentWorktreeMigrationB(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve existing subagent state across Migration B and reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00134_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
		old := &GlobalDB{db: prefix, readDB: prefix, path: path, now: func() time.Time { return now }}
		old.initializeRepositories(&openConfig{})
		ws := registerWorkspaceForGlobalTests(t, old, "isolation-upgrade", t.TempDir())
		insertPrefixRow(t, prefix, "sessions", map[string]any{
			"id":             "parent",
			"profile_id":     store.DefaultProfileID,
			"agent_name":     "coder",
			"provider":       "claude",
			"workspace_id":   ws,
			"runtime_status": string(store.SessionRuntimeUnbound),
			"session_type":   defaultSessionType,
			"state":          "stopped",
			"created_at":     store.FormatTimestamp(now),
			"updated_at":     store.FormatTimestamp(now),
		})
		_, err = prefix.ExecContext(
			t.Context(),
			`INSERT INTO session_subagents (id,workspace_id,parent_session_id,parent_turn_id,origin,idempotency_key,request_fingerprint,title,task_chars,pending_task,depth,status,work_state,wake_policy,created_at,updated_at) VALUES ('sub-old',?,'parent','turn','delegated','key','fingerprint','old task',4,'task',1,'queued','working','always',?,?)`,
			ws,
			store.FormatTimestamp(now),
			store.FormatTimestamp(now),
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		row, err := upgraded.GetSubagent(t.Context(), ws, "sub-old")
		if err != nil || row.Isolation != "shared" || row.PendingTask == nil || *row.PendingTask != "task" ||
			row.ChildActivity != store.SubagentChildActivityUnknown ||
			row.WorktreeState().ID != "" ||
			row.WorktreeState().Facts.CommitsAhead != nil {
			t.Fatal(row, err)
		}
		var cleanDefaults bool
		err = upgraded.DB().QueryRowContext(t.Context(), `SELECT
            worktree_id IS NULL AND worktree_name IS NULL AND worktree_branch IS NULL
            AND worktree_base_ref IS NULL AND worktree_base_sha IS NULL AND worktree_path IS NULL
            AND worktree_cleanup IS NULL AND git_head_sha IS NULL AND git_commits_ahead IS NULL
            AND git_dirty_files IS NULL AND git_observed_at IS NULL AND pr_status IS NULL
            AND pr_url IS NULL AND pr_number IS NULL
            FROM session_subagents WHERE id = 'sub-old'`).Scan(&cleanDefaults)
		if err != nil || !cleanDefaults {
			t.Fatal(cleanDefaults, err)
		}
		if err := upgraded.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenGlobalDB(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		row, err = reopened.GetSubagent(t.Context(), ws, "sub-old")
		if err != nil || row.RequestFingerprint != "fingerprint" || row.Status != "queued" {
			t.Fatal(row, err)
		}
	})
}

func TestSubagentFailureSeenMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve seen and unseen failures on upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00281_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
		old := &GlobalDB{db: prefix, readDB: prefix, path: path, now: func() time.Time { return now }}
		old.initializeRepositories(&openConfig{})
		ws := registerWorkspaceForGlobalTests(t, old, "delegation-upgrade", t.TempDir())
		stamp := store.FormatTimestamp(now)
		// The current repository also writes columns that this older schema does not have.
		if _, err := prefix.ExecContext(ctx, `INSERT INTO sessions (
 id, profile_id, agent_name, provider, workspace_id, state, created_at, updated_at
) VALUES ('parent', ?, 'coder', 'claude', ?, 'stopped', ?, ?)`, store.DefaultProfileID, ws, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"seen", "unseen"} {
			if _, err := prefix.ExecContext(ctx, `INSERT INTO sessions (
 id, profile_id, agent_name, provider, workspace_id, state, lineage_kind, parent_session_id, root_session_id,
 spawn_depth, spawn_role, created_at, updated_at
) VALUES (?, ?, 'coder', 'claude', ?, 'stopped', 'spawn', 'parent', 'parent', 1, ?, ?, ?)`,
				id, store.DefaultProfileID, ws, store.SubagentSpawnRole, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if _, err := prefix.ExecContext(ctx, `INSERT INTO session_subagents (
 id, workspace_id, parent_session_id, child_session_id, parent_turn_id, origin, idempotency_key, request_fingerprint,
 title, task_chars, depth, status, work_state, child_activity, wake_policy, result, error, settled_at, created_at, updated_at
) VALUES (?, ?, 'parent', ?, 'turn', 'delegated', ?, 'fingerprint', 'task', 4, 1, 'failed', 'result_available',
 'stopped', 'always', 'partial answer', 'provider failed', ?, ?, ?)`, id, ws, id, id, stamp, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := prefix.ExecContext(
			ctx,
			"UPDATE sessions SET failure_kind='process_exit' WHERE id='seen'",
		); err != nil {
			t.Fatal(err)
		}
		if _, err := prefix.ExecContext(
			ctx,
			"UPDATE sessions SET failure_seen_at=updated_at WHERE id='seen'",
		); err != nil {
			t.Fatal(err)
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prefix, path); err != nil {
			t.Fatal(err)
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		assertFailures := func(db *GlobalDB) {
			t.Helper()
			for _, id := range []string{"seen", "unseen"} {
				row, err := db.GetSubagent(ctx, ws, id)
				if err != nil {
					t.Fatal(err)
				}
				if row.DelegationFailureSeen != (id == "seen") {
					t.Fatalf("%s failure seen = %t", id, row.DelegationFailureSeen)
				}
				if row.Status != store.SubagentStatusFailed {
					t.Fatalf("%s status = %q, want failed", id, row.Status)
				}
				if row.Result == nil || *row.Result != "partial answer" {
					t.Fatalf("%s result = %v, want partial answer", id, row.Result)
				}
				if row.Error == nil || *row.Error != "provider failed" {
					t.Fatalf("%s error = %v, want provider failed", id, row.Error)
				}
				if row.SettledAt == nil || !row.SettledAt.Equal(now) {
					t.Fatalf("%s settled at = %v, want %s", id, row.SettledAt, now)
				}
			}
			status, err := store.Status(ctx, db.DB(), MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		assertFailures(upgraded)
		if err := upgraded.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		assertFailures(reopened)
	})
}
