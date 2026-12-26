//go:build integration

package globaldb

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	worktreepkg "github.com/compozy/compozy/internal/worktree"
)

// Suite: worktree name-reservation migration.
// Invariant: v63 preserves dismissed rows and their side-table history while
// releasing only their names; every non-dismissed row still reserves its name.
// Owning layer: GlobalDB migration stream. Canonical suite: global_db_worktree_test.go.
func TestGlobalDBWorktreeNameReservationMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve dismissed tombstones and release names after migration", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00063_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open v62 GlobalDB error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		const workspaceID = "workspace-worktree-name-migration"
		const otherWorkspaceID = "workspace-worktree-name-migration-other"
		const dismissedID = "wt-name-migration-dismissed"
		const otherWorkspaceWorktreeID = "wt-name-migration-other"
		const reusedName = "reusable-name"
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
		id, root_dir, add_dirs, name, created_at, updated_at
	) VALUES (?, ?, '[]', ?, ?, ?)`, workspaceID, t.TempDir(), workspaceID,
			"2026-08-14T12:00:00Z", "2026-08-14T12:00:00Z"); err != nil {
			t.Fatalf("seed v62 workspace error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
		id, root_dir, add_dirs, name, created_at, updated_at
	) VALUES (?, ?, '[]', ?, ?, ?)`, otherWorkspaceID, t.TempDir(), otherWorkspaceID,
			"2026-08-14T12:00:00Z", "2026-08-14T12:00:00Z"); err != nil {
			t.Fatalf("seed v62 other workspace error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO worktrees (
		id, workspace_id, name, branch, path, state, origin, setup_state, created_at, updated_at
	) VALUES (?, ?, ?, 'feature/reusable-name', ?, 'dismissed', 'manual', 'none', ?, ?)`,
			dismissedID, workspaceID, reusedName, filepath.Join(t.TempDir(), reusedName),
			"2026-08-14T12:01:00Z", "2026-08-14T12:02:00Z"); err != nil {
			t.Fatalf("seed v62 dismissed worktree error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO worktree_status (
		worktree_id, dirty_files, read_error
	) VALUES (?, 3, '')`, dismissedID); err != nil {
			t.Fatalf("seed v62 worktree status error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO worktrees (
		id, workspace_id, name, branch, path, state, origin, setup_state, created_at, updated_at
	) VALUES (?, ?, ?, 'feature/reusable-name', ?, 'ready', 'manual', 'none', ?, ?)`,
			otherWorkspaceWorktreeID, otherWorkspaceID, reusedName,
			filepath.Join(t.TempDir(), "other-"+reusedName),
			"2026-08-14T12:01:00Z", "2026-08-14T12:02:00Z"); err != nil {
			t.Fatalf("seed v62 other workspace worktree error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close v62 GlobalDB error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade GlobalDB through v63 error = %v", err)
		}
		// Upgrade owns its migration budget; verification starts a fresh phase.
		ctx = testutil.Context(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if upgradedClosed {
				return
			}
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close upgraded GlobalDB cleanup error = %v", closeErr)
			}
		})
		tombstone, err := upgraded.Worktrees.Get(ctx, workspaceID, dismissedID)
		if err != nil || tombstone == nil || tombstone.State != worktreepkg.StateDismissed {
			t.Fatalf("Get(dismissed id after upgrade) = %#v, %v", tombstone, err)
		}
		status, err := upgraded.Worktrees.GetStatus(ctx, workspaceID, dismissedID)
		if err != nil || status == nil || status.DirtyFiles == nil || *status.DirtyFiles != 3 {
			t.Fatalf("GetStatus(dismissed id after upgrade) = %#v, %v", status, err)
		}
		now := time.Date(2026, 8, 14, 12, 3, 0, 0, time.UTC)
		replacement := worktreepkg.Worktree{
			ProfileID: store.DefaultProfileID,
			ID:        "wt-name-migration-live", WorkspaceID: workspaceID, Name: reusedName,
			Branch: "feature/reusable-name-v2", Path: filepath.Join(t.TempDir(), reusedName),
			State: worktreepkg.StateReady, Origin: worktreepkg.OriginManual,
			SetupState: worktreepkg.SetupNone, CreatedAt: now, UpdatedAt: now,
		}
		if err := upgraded.Worktrees.Insert(ctx, replacement); err != nil {
			t.Fatalf("Insert(reused dismissed name after upgrade) error = %v", err)
		}
		resolved, err := upgraded.Worktrees.Get(ctx, workspaceID, reusedName)
		if err != nil || resolved == nil || resolved.ID != replacement.ID {
			t.Fatalf("Get(reused name after upgrade) = %#v, %v, want %q", resolved, err, replacement.ID)
		}
		otherResolved, err := upgraded.Worktrees.Get(ctx, otherWorkspaceID, reusedName)
		if err != nil || otherResolved == nil || otherResolved.ID != otherWorkspaceWorktreeID {
			t.Fatalf(
				"Get(other workspace reused name) = %#v, %v, want %q",
				otherResolved,
				err,
				otherWorkspaceWorktreeID,
			)
		}
		collision := replacement
		collision.ID = "wt-name-migration-collision"
		collision.Path = filepath.Join(t.TempDir(), "collision")
		if err := upgraded.Worktrees.Insert(ctx, collision); err == nil || !isSQLiteUniqueConstraint(err) {
			t.Fatalf("Insert(live name collision) error = %v, want SQLite unique constraint", err)
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded GlobalDB error = %v", err)
		}
		upgradedClosed = true

		reopened, err := OpenGlobalDB(globalMigrationTestContext(t), path)
		if err != nil {
			t.Fatalf("reopen v63 GlobalDB error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened GlobalDB error = %v", closeErr)
			}
		})
		resolved, err = reopened.Worktrees.Get(globalMigrationTestContext(t), workspaceID, reusedName)
		if err != nil || resolved == nil || resolved.ID != replacement.ID {
			t.Fatalf("Get(reused name after reopen) = %#v, %v, want %q", resolved, err, replacement.ID)
		}
	})
}

func TestGlobalDBWorktreeStoreDeliveryMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve exit receipts and persist managed delivery across migration reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00125_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const workspaceID = "ws-delivery-migration"
		const worktreeID = "wt-delivery-migration"
		const timestamp = "2026-09-29T12:00:00Z"
		if _, err := prior.ExecContext(ctx, `INSERT INTO workspaces
			(id, root_dir, add_dirs, name, created_at, updated_at) VALUES (?, ?, '[]', ?, ?, ?)`,
			workspaceID, t.TempDir(), workspaceID, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(ctx, `INSERT INTO worktrees
			(id, profile_id, workspace_id, name, path, state, origin, setup_state, created_at, updated_at)
			VALUES (?, ?, ?, 'delivery-migration', ?, 'ready', 'manual', 'none', ?, ?)`,
			worktreeID, store.DefaultProfileID, workspaceID, t.TempDir(), timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		legacyActions := []string{"commit", "commit_push", "push", "open_pr"}
		for _, action := range legacyActions {
			if _, err := prior.ExecContext(ctx, `INSERT INTO worktree_exit_ops
				(op_id, workspace_id, worktree_id, action, state, started_at, finished_at)
				VALUES (?, ?, ?, ?, 'completed', ?, ?)`,
				"old-"+action, workspaceID, worktreeID, action, timestamp, timestamp); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if !upgradedClosed {
				if err := upgraded.Close(testutil.Context(t)); err != nil {
					t.Errorf("close upgraded database: %v", err)
				}
			}
		})
		for _, action := range legacyActions {
			var storedAction, state, started, finished string
			if err := upgraded.db.QueryRowContext(ctx, `SELECT action, state, started_at, finished_at
				FROM worktree_exit_ops WHERE op_id = ? AND workspace_id = ? AND worktree_id = ?`,
				"old-"+action, workspaceID, worktreeID).Scan(&storedAction, &state, &started, &finished); err != nil {
				t.Fatal(err)
			}
			if storedAction != action || state != "completed" || started != timestamp || finished != timestamp {
				t.Fatalf("legacy receipt changed: %s %s %s %s", storedAction, state, started, finished)
			}
		}
		now := time.Date(2026, 9, 29, 12, 1, 0, 0, time.UTC)
		operation := worktreepkg.ExitOperation{ID: "managed-delivery", WorkspaceID: workspaceID,
			WorktreeID: worktreeID, Action: string(worktreepkg.ExitActionDeliver), State: "running", StartedAt: now}
		if err := upgraded.Worktrees.InsertExitOperation(ctx, operation); err != nil {
			t.Fatal(err)
		}
		conflict := operation
		conflict.ID = "competing-exit"
		conflict.Action = "push"
		if err := upgraded.Worktrees.InsertExitOperation(
			ctx,
			conflict,
		); !errors.Is(
			err,
			worktreepkg.ErrOperationInProgress,
		) {
			t.Fatalf("active exit uniqueness lost: %v", err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(ctx); err != nil {
			t.Fatal(err)
		}
		upgradedClosed = true
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("close reopened database: %v", err)
			}
		})
		running, err := reopened.Worktrees.ListRunningExitOperations(ctx)
		if err != nil || len(running) != 1 || running[0].ID != operation.ID ||
			running[0].Action != string(worktreepkg.ExitActionDeliver) || running[0].WorkspaceID != workspaceID ||
			running[0].WorktreeID != worktreeID || !running[0].StartedAt.Equal(now) {
			t.Fatalf("reopened delivery receipt=%#v error=%v", running, err)
		}
		if finished, err := reopened.Worktrees.FinishExitOperation(ctx, workspaceID, worktreeID,
			operation.ID, "completed", now.Add(time.Second)); err != nil || !finished {
			t.Fatalf("finish migrated delivery=%t error=%v", finished, err)
		}
	})
}

func TestGlobalDBWorktreeStorePRIdentityMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should retain only exact linked origins through an outage and a parent refresh", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00273_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		const timestamp = "2026-12-01T12:00:00Z"
		const workspace = "ws-origin"
		const repo = "github.com/alice/project"
		const linkedURL = "https://github.com/alice/project/pull/17"
		const otherURL = "https://github.com/acme/project/pull/17"
		if _, err := prior.ExecContext(ctx, `INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			VALUES (?, ?, 'Origin', ?, ?)`, workspace, t.TempDir(), timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(ctx, `INSERT INTO sessions
			(id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			VALUES ('session-origin', ?, 'coder', ?, 'stopped', ?, ?)`,
			store.DefaultProfileID, workspace, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		fixtures := []struct {
			branch, url  string
			link, number int
			retain       bool
		}{
			{"origin-first", linkedURL, 17, 17, true},
			{"parent-first", linkedURL, 17, 17, true},
			{"parent-url", otherURL, 17, 17, false},
			{"other-link", linkedURL, 18, 17, false},
			{"wrong-url-number", linkedURL, 18, 18, false},
		}
		var keys []worktreepkg.PullRequestKey
		for _, fixture := range fixtures {
			if _, err := prior.ExecContext(ctx, `INSERT INTO session_work_links
				(session_id, workspace_id, repo_key, branch, pr_number, provenance)
				VALUES ('session-origin', ?, ?, ?, ?, 'user')`, workspace, repo, fixture.branch, fixture.link); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO forge_pull_requests
				(workspace_id,repo_key,branch,provider,pr_number,pr_url,pr_state,observed_at,lookup_state,title)
				VALUES (?,?,?,'github',?,?,'open',?,'ok','Original')`,
				workspace, repo, fixture.branch, fixture.number, fixture.url, timestamp); err != nil {
				t.Fatal(err)
			}
			keys = append(
				keys,
				worktreepkg.PullRequestKey{
					WorkspaceID: workspace,
					RepoKey:     repo,
					Branch:      fixture.branch,
					OriginOnly:  true,
				},
			)
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		entries, err := upgraded.Worktrees.ReadPullRequests(ctx, keys)
		if err != nil || len(entries) != 2 {
			t.Fatalf("upgraded observations = %+v, error = %v", entries, err)
		}
		for i, fixture := range fixtures {
			if _, present := entries[keys[i]]; present != fixture.retain {
				t.Fatalf("retained %s = %t, want %t", fixture.branch, present, fixture.retain)
			}
		}
		parentRefresh := func(key worktreepkg.PullRequestKey) {
			t.Helper()
			key.OriginOnly = false
			if err := upgraded.Worktrees.SavePullRequest(ctx, worktreepkg.PullRequestEntry{
				Key: key, LookupState: "ok", Facts: &worktreepkg.ForgeStatus{
					PRNumber: new(17), PRURL: otherURL, PRState: new("merged"), FetchedAt: new(time.Now().UTC()),
				},
			}); err != nil {
				t.Fatal(err)
			}
		}
		parentRefresh(keys[1])
		service := worktreepkg.NewPullRequestService(ctx, upgraded.Worktrees, nil, nil, nil)
		for _, key := range keys[:2] {
			got, err := service.Refresh(ctx, key)
			if !errors.Is(err, worktreepkg.ErrForgeUnavailable) || got.LookupState != "error" ||
				got.Facts == nil || got.Facts.PRURL != linkedURL || got.Facts.Title != "Original" {
				service.Close()
				t.Fatalf("offline refresh on %s = %+v, error = %v", key.Branch, got, err)
			}
		}
		service.Close()
		parentRefresh(keys[0])
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		for _, origin := range keys[:2] {
			parent := origin
			parent.OriginOnly = false
			rows, err := reopened.Worktrees.ReadPullRequests(t.Context(), []worktreepkg.PullRequestKey{origin, parent})
			if err != nil || rows[parent].Facts == nil || rows[parent].Facts.PRURL != otherURL ||
				rows[origin].Facts == nil || rows[origin].Facts.PRURL != linkedURL || rows[origin].LookupState != "error" ||
				rows[origin].FailureCount != 1 || rows[origin].RetryAfter == nil || rows[origin].Facts.CanonicalOrigin != "" {
				t.Fatalf("reopened %s = %+v, error = %v", origin.Branch, rows, err)
			}
		}
	})

	t.Run("Should migrate PR identities losslessly and retain the newest collision", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00153_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const timestamp = "2026-10-01T12:00:00Z"
		_, err = prior.ExecContext(
			ctx,
			`INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES('ws-pr',?,'[]','PR',?,?)`,
			t.TempDir(),
			timestamp,
			timestamp,
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct {
			id, url, at string
			number      int
		}{{"a", "https://GitHub.com/Acme/Repo/pull/7", timestamp, 7}, {"b", "https://github.com/acme/repo/pull/8", "2026-10-02T12:00:00Z", 8}, {"c", "invalid", timestamp, 9}} {
			_, err = prior.ExecContext(
				ctx,
				`INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,setup_state,created_at,updated_at) VALUES(?,?,'ws-pr',?,'topic',?,'ready','manual','none',?,?)`,
				row.id,
				store.DefaultProfileID,
				row.id,
				t.TempDir(),
				timestamp,
				timestamp,
			)
			if err != nil {
				t.Fatal(err)
			}
			_, err = prior.ExecContext(
				ctx,
				`INSERT INTO worktree_forge_status(worktree_id,provider,pr_number,pr_state,pr_url,merged,fetched_at) VALUES(?,'github',?,'merged',?,1,?)`,
				row.id,
				row.number,
				row.url,
				row.at,
			)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err = prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var count int
		if err = upgraded.db.QueryRowContext(ctx, `SELECT count(*) FROM worktree_forge_status_legacy`).
			Scan(&count); err != nil ||
			count != 3 {
			t.Fatalf("legacy count=%d %v", count, err)
		}
		key := worktreepkg.PullRequestKey{WorkspaceID: "ws-pr", RepoKey: "github.com/acme/repo", Branch: "topic"}
		origin := key
		origin.OriginOnly = true
		rows, err := upgraded.Worktrees.ReadPullRequests(ctx, []worktreepkg.PullRequestKey{key, origin})
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := rows[origin]; exists {
			t.Fatal("the upgrade treated a historical branch observation as a verified origin")
		}
		facts := rows[key].Facts
		if facts == nil || facts.PRNumber == nil || *facts.PRNumber != 8 || facts.Merged == nil || !*facts.Merged {
			t.Fatalf("migrated winner=%#v", facts)
		}
	})
}

func TestGlobalDBWorktreeStoreChildBaseMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve child reservations without inferring the source of a stored commit", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00273_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		const timestamp = "2026-12-01T12:00:00Z"
		const workspace = "ws-child"
		const head = "1234567890abcdef1234567890abcdef12345678"
		checkout := t.TempDir()
		if _, err := prior.ExecContext(ctx, `INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			VALUES (?, ?, 'Child workspace', ?, ?)`, workspace, t.TempDir(), timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(ctx, `INSERT INTO worktrees (
			id, profile_id, workspace_id, name, branch, path, state, pending_phase, origin,
			base_ref, created_head, created_branch, extension_owner, created_at, updated_at
		) VALUES ('wt-child', ?, ?, 'child', 'member', ?, 'pending', 'branch', 'manual', ?, ?, 1, 'swarm', ?, ?)`,
			store.DefaultProfileID, workspace, checkout, head, head, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		ctx = testutil.Context(t)
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		item, err := reopened.Worktrees.Get(ctx, workspace, "wt-child")
		if err != nil || item == nil || item.ChildBaseMode != "" || item.BaseRef != head || item.CreatedHead != head ||
			item.Path != checkout || item.Branch != "member" || !item.CreatedBranch || item.ExtensionOwner != "swarm" ||
			item.State != worktreepkg.StatePending || item.PendingPhase != worktreepkg.PhaseBranch {
			t.Fatalf("reservation after upgrade and reopen = %+v, %v", item, err)
		}
	})
}
