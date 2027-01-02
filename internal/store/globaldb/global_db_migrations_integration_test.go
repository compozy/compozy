//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/pressly/goose/v3"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/cases"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store"
	globalschema "github.com/compozy/compozy/internal/store/globaldb/schema"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	"github.com/compozy/compozy/internal/testutil"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func TestGlobalDBCaseLedgerMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should cover missing siblings and reopen migrated pull requests after an older replay", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00286_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		stamp := func(minutes int) string { return store.FormatTimestamp(at.Add(time.Duration(minutes) * time.Minute)) }
		workspace := registerPrefixWorkspace(t, prior, "partial-history", filepath.Join(t.TempDir(), "workspace"))
		insertPrefixRow(t, prior, "sessions", map[string]any{
			"id":           "sender",
			"profile_id":   store.DefaultProfileID,
			"agent_name":   "coder",
			"provider":     "claude",
			"workspace_id": workspace,
			"branch":       "topic",
			"state":        "stopped",
			"created_at":   stamp(0),
			"updated_at":   stamp(0),
		})
		const url = "https://github.com/example/project/pull/42"
		for _, id := range []string{"partial", "reopen", "stable"} {
			insertPrefixRow(t, prior, "cases", map[string]any{
				"id": id, "profile_id": store.DefaultProfileID, "workspace_id": workspace, "origin_kind": "synthetic",
				"opened_at": stamp(0), "updated_at": stamp(0),
			})
			for i, suffix := range []string{"-a", "-b"} {
				insertPrefixRow(t, prior, "case_attempts", map[string]any{
					"id": id + suffix, "case_id": id, "kind": "prompted", "session_id": "sender",
					"profile_id": store.DefaultProfileID, "workspace_id": workspace, "started_at": stamp(i),
				})
			}
			member, state, observed := id+"-a", "closed", stamp(20)
			if id == "partial" {
				member, state, observed = id+"-b", "open", stamp(10)
			}
			insertPrefixRow(t, prior, "case_facts", map[string]any{
				"id":           "event_" + id,
				"case_id":      id,
				"attempt_id":   member,
				"kind":         "outcome",
				"at":           observed,
				"stated_by":    "forge",
				"outcome_kind": "pull_request",
				"label":        "Review",
				"url":          url,
				"detail": fmt.Sprintf(
					`{"artifact":{"ref":"#42","state":%q},"evidence":"derived","rule":"session_branch"}`,
					state,
				),
			})
		}
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		save := func(minutes int) {
			t.Helper()
			seen := at.Add(time.Duration(minutes) * time.Minute)
			if err := db.Worktrees.SavePullRequest(ctx, worktree.PullRequestEntry{
				Key: worktree.PullRequestKey{
					WorkspaceID: workspace,
					RepoKey:     "github.com/example/project",
					Branch:      "topic",
				},
				LookupState: "ok",
				Facts:       &worktree.ForgeStatus{PRURL: url, Title: "Review", PRState: new("open"), FetchedAt: &seen},
			}); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(id string, want map[string][]string) {
			t.Helper()
			snapshot, err := db.Cases().Load(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string][]string)
			for _, o := range snapshot.Outcomes {
				if o.Artifact == nil || o.URL != url {
					t.Fatalf("unexpected outcome %+v", o)
				}
				got[o.AttemptID] = append(got[o.AttemptID], o.Artifact.State+" "+o.At)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("case %s history = %v, want %v", id, got, want)
			}
		}
		save(15)
		expect("partial", map[string][]string{"partial-a": {"open " + stamp(15)}, "partial-b": {"open " + stamp(10)}})
		expect("reopen", map[string][]string{"reopen-a": {"closed " + stamp(20)}, "reopen-b": {"open " + stamp(15)}})
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO case_attempts
			(id,case_id,kind,session_id,profile_id,workspace_id,started_at)
			VALUES ('reopen-c','reopen','prompted','sender',?,?,?)`, store.DefaultProfileID, workspace, stamp(25)); err != nil {
			t.Fatal(err)
		}
		save(30)
		save(30)
		expect("reopen", map[string][]string{
			"reopen-a": {
				"closed " + stamp(20),
				"open " + stamp(30),
			},
			"reopen-b": {"open " + stamp(15)},
			"reopen-c": {"open " + stamp(30)},
		})
		expect("stable", map[string][]string{
			"stable-a": {"closed " + stamp(20), "open " + stamp(30)}, "stable-b": {"open " + stamp(15)},
		})
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should retain the pending observation and its members across the sequence upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00289_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		stamp := store.FormatTimestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		workspace := registerPrefixWorkspace(t, prior, "pending-history", filepath.Join(t.TempDir(), "workspace"))
		key := worktree.PullRequestKey{WorkspaceID: workspace, RepoKey: "github.com/example/project", Branch: "topic"}
		const url = "https://github.com/example/project/pull/42"
		insertPrefixRow(t, prior, "sessions", map[string]any{
			"id": "sender", "profile_id": store.DefaultProfileID, "workspace_id": workspace,
			"agent_name": "coder", "provider": "claude", "branch": key.Branch, "state": "stopped",
			"created_at": stamp, "updated_at": stamp,
		})
		insertPrefixRow(t, prior, "cases", map[string]any{
			"id": "pending", "profile_id": store.DefaultProfileID, "workspace_id": workspace,
			"origin_kind": "synthetic", "opened_at": stamp, "updated_at": stamp,
		})
		addAttempt := func(db *sql.DB, id string) {
			t.Helper()
			insertPrefixRow(t, db, "case_attempts", map[string]any{
				"id": id, "case_id": "pending", "kind": "prompted", "session_id": "sender",
				"profile_id": store.DefaultProfileID, "workspace_id": workspace, "started_at": stamp,
			})
		}
		addAttempt(prior, "a")
		addAttempt(prior, "b")
		const originURL = "https://github.com/example/project/pull/55"
		insertPrefixRow(t, prior, "forge_pull_requests", map[string]any{
			"workspace_id": workspace, "repo_key": key.RepoKey, "branch": key.Branch, "pr_url": url,
			"observed_at": stamp, "title": "Review", "pr_state": "open", "lookup_state": "ok",
			"origin_observation": fmt.Sprintf(
				`{"lookup_state":"ok","number":55,"url":%q,"state":"closed","fetched_at":%q}`, originURL, stamp,
			),
		})
		insertPrefixRow(t, prior, "case_pull_request_pending", map[string]any{
			"workspace_id": workspace, "repo_key": key.RepoKey, "branch": key.Branch, "origin_only": 0,
			"canonical_origin": "", "url": url, "title": "Review", "state": "open",
			"observed_at": stamp, "recorded_at": stamp,
		})
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		origin := key
		origin.OriginOnly = true
		entries, err := db.Worktrees.ReadPullRequests(ctx, []worktree.PullRequestKey{key, origin})
		if err != nil {
			t.Fatal(err)
		}
		for slot, want := range map[worktree.PullRequestKey]string{key: url, origin: originURL} {
			facts := entries[slot].Facts
			if facts == nil || facts.PRURL != want || facts.FetchedAt == nil ||
				store.FormatTimestamp(*facts.FetchedAt) != stamp {
				t.Fatalf("migrated pull request = %+v, want %s at %s", facts, want, stamp)
			}
		}
		addAttempt(db.DB(), "late")
		if err := db.Worktrees.projectPendingCasePullRequests(ctx, key); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(ctx, "pending")
		if err != nil || len(snapshot.Outcomes) != 2 {
			t.Fatalf("pending outcomes = %+v, error = %v", snapshot.Outcomes, err)
		}
		for i, id := range []string{"a", "b"} {
			if o := snapshot.Outcomes[i]; o.AttemptID != id || o.URL != url || o.Label != "Review" || o.At != stamp {
				t.Fatalf("unexpected migrated outcome %+v", o)
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should preserve individual pull request events across upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00286_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		stamp := store.FormatTimestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		const url = "https://github.com/example/project/pull/42"
		insertPrefixRow(t, prior, "cases", map[string]any{
			"id": "history", "profile_id": store.DefaultProfileID, "origin_kind": "synthetic",
			"opened_at": stamp, "updated_at": stamp,
		})
		ids := []string{"first", "retry"}
		for _, id := range ids {
			insertPrefixRow(t, prior, "case_attempts", map[string]any{
				"id": id, "case_id": "history", "kind": "prompted", "session_id": "sender",
				"profile_id": store.DefaultProfileID, "started_at": stamp, "ended_at": stamp,
			})
			insertPrefixRow(t, prior, "case_facts", map[string]any{
				"id": "event_" + id, "case_id": "history", "attempt_id": id, "kind": "outcome", "at": stamp,
				"stated_by": "forge", "outcome_kind": "pull_request", "label": "Delivered", "url": url, "strength": 2,
				"detail": `{"artifact":{"ref":"#42","state":"merged"},"evidence":"derived","rule":"session_branch"}`,
			})
		}
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		status, err := store.Status(t.Context(), upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		assertHistory := func(db *GlobalDB) {
			t.Helper()
			snapshot, err := db.Cases().Load(t.Context(), "history")
			if err != nil || len(snapshot.Attempts) != len(ids) || len(snapshot.Outcomes) != len(ids) {
				t.Fatalf(
					"attempts = %d, outcomes = %d, error = %v",
					len(snapshot.Attempts),
					len(snapshot.Outcomes),
					err,
				)
			}
			for i, id := range ids {
				o := snapshot.Outcomes[i]
				if o.ID != "event_"+id || o.AttemptID != id || o.At != stamp || o.URL != url ||
					o.Label != "Delivered" || o.Evidence != "derived" {
					t.Fatalf("unexpected migrated event %+v", o)
				}
				if o.Artifact == nil || o.Artifact.Ref != "#42" || o.Artifact.State != "merged" {
					t.Fatalf("unexpected migrated outcome %+v", o)
				}
			}
		}
		assertHistory(upgraded)
		if err := upgraded.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertHistory(openGlobalDBForTest(t, path))
	})
	t.Run(
		"Should preserve previous-schema reports picks and delegations through upgrade and resumable backfill",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00271_schema.sql"))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			stamp := store.FormatTimestamp(at)
			workspace := registerPrefixWorkspace(t, prior, "case-upgrade", filepath.Join(t.TempDir(), "workspace"))
			parent := "migration-parent"
			insertPrefixRow(t, prior, "sessions", map[string]any{
				"id": parent, "profile_id": store.DefaultProfileID, "agent_name": "coder", "provider": "claude",
				"workspace_id": workspace, "state": "stopped", "created_at": stamp, "updated_at": stamp,
			})
			insertPrefixRow(t, prior, "agent_instances", map[string]any{
				"id":              "migration-instance",
				"profile_id":      store.DefaultProfileID,
				"agent_name":      "coder",
				"workspace_id":    workspace,
				"main_session_id": parent,
				"state":           "active",
				"created_by_kind": "human",
				"created_by_id":   "",
				"created_at":      stamp,
				"updated_at":      stamp,
			})
			payload := `{"proposals":[{"title":"ISSUE-UPGRADE","body":"Inspect","item_keys":["source:issues:ISSUE-UPGRADE"],"sources":[{"source_id":"issues","source_ref":"script:poll","item_key":"ISSUE-UPGRADE"}]}]}`
			insertPrefixRow(t, prior, "agent_instance_reports", map[string]any{
				"id":          "migration-report",
				"instance_id": "migration-instance",
				"source_key":  "occ:migration",
				"kind":        "proposal",
				"payload":     payload,
				"created_at":  stamp,
			})
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":          "migration-queue",
				"session_id":  parent,
				"turn_id":     "migration-turn",
				"status":      "sent",
				"mode":        "queue",
				"text":        "Inspect ISSUE-UPGRADE",
				"enqueued_at": stamp,
				"updated_at":  stamp,
				"sent_at":     stamp,
			})
			insertPrefixRow(t, prior, "agent_instance_proposal_picks", map[string]any{
				"report_id":         "migration-report",
				"proposal_index":    0,
				"instance_id":       "migration-instance",
				"actor":             "operator",
				"target_session_id": parent,
				"queue_entry_id":    "migration-queue",
				"picked_at":         stamp,
			})
			insertPrefixRow(t, prior, "session_subagents", map[string]any{
				"id":                  "migration-child",
				"workspace_id":        workspace,
				"parent_session_id":   parent,
				"parent_turn_id":      "migration-turn",
				"origin":              "delegated",
				"idempotency_key":     "ISSUE-UPGRADE",
				"request_fingerprint": "fixture",
				"title":               "Inspect ISSUE-UPGRADE",
				"task_chars":          10,
				"depth":               1,
				"status":              "completed",
				"work_state":          "result_available",
				"wake_policy":         "always",
				"created_at":          stamp,
				"updated_at":          stamp,
				"settled_at":          stamp,
			})
			if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), prior, path); err != nil {
				t.Fatalf("bind telemetry error = %v, want nil", err)
			}
			if err := prior.Close(); err != nil {
				t.Fatalf("prior.Close error = %v, want nil", err)
			}
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			status, err := store.Status(t.Context(), upgraded.db, MigrationStream())
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Cases().Maintain(t.Context(), 1); err != nil {
				t.Fatalf("upgraded.Cases error = %v, want nil", err)
			}
			if err := upgraded.Close(t.Context()); err != nil {
				t.Fatalf("upgraded.Close error = %v, want nil", err)
			}
			upgraded = openGlobalDBForTest(t, path)
			for range 10 {
				if err := upgraded.Cases().Maintain(t.Context(), 1); err != nil {
					t.Fatalf("upgraded.Cases error = %v, want nil", err)
				}
			}
			page, err := cases.NewService(upgraded.Cases()).
				List(t.Context(), cases.Query{Search: "ISSUE-UPGRADE"}, cases.AccessFilter{AllProfiles: true, AllWorkspaces: true})
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(page.Cases); actual != 1 {
				t.Fatalf("len(page.Cases) = %d, want %d", actual, 1)
			}
			snapshot, err := upgraded.Cases().Load(t.Context(), page.Cases[0].ID)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := len(snapshot.Attempts); actual != 3 {
				t.Fatalf("len(snapshot.Attempts) = %d, want %d", actual, 3)
			}
			var backfilled int
			if err := upgraded.readDB.QueryRowContext(t.Context(), "SELECT backfilled FROM cases WHERE id=?", snapshot.Summary.ID).
				Scan(&backfilled); err != nil {
				t.Fatalf("upgraded.readDB.QueryRowContext error = %v, want nil", err)
			}
			if actual := backfilled; actual != 1 {
				t.Fatalf("backfilled = %#v, want %#v", actual, 1)
			}
			for range 3 {
				if err := upgraded.Cases().Maintain(t.Context(), 100); err != nil {
					t.Fatalf("upgraded.Cases error = %v, want nil", err)
				}
			}
			again, err := upgraded.Cases().Load(t.Context(), snapshot.Summary.ID)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := again; !reflect.DeepEqual(actual, snapshot) {
				t.Fatalf("again = %#v, want %#v", actual, snapshot)
			}
			var stored string
			if err := upgraded.readDB.QueryRowContext(t.Context(), "SELECT payload FROM agent_instance_reports WHERE id='migration-report'").
				Scan(&stored); err != nil {
				t.Fatalf("upgraded.readDB.QueryRowContext error = %v, want nil", err)
			}
			if actual := stored; actual != payload {
				t.Fatalf("stored = %#v, want %#v", actual, payload)
			}
			complete, err := upgraded.Cases().BackfillComplete(t.Context())
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := complete; !actual {
				t.Fatalf("complete = %v, want true", actual)
			}
		},
	)
}

func TestGlobalDBExtensionProfileFenceMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the extension profile fence and disabled exceptions on upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00248_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const otherProfile = "01K00000000000000000000091"
		for _, statement := range []string{
			`INSERT INTO profiles (id, name, color, icon, state, created_at)
				VALUES ('` + otherProfile + `', 'Swarm', '#8E8EB5', 'circle', 'active', '2026-12-10T00:00:00Z')`,
			`INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
				VALUES ('swarm', '0.8.5', 'bundled', '/ext/swarm/extension.json', '2026-12-10T00:00:00Z', 'test')`,
			`INSERT INTO extension_profile_enablement (extension_name, profile_id, enabled, lifecycle_token)
				VALUES ('swarm', '` + otherProfile + `', 1, 'profile-token'), ('swarm', '` + store.DefaultProfileID + `', 0, '')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(errors.Join(err, prior.Close()))
			}
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(errors.Join(err, prior.Close()))
		}
		bindErr := bindTelemetryDestination(ctx, prior, target.DB())
		if err := errors.Join(bindErr, target.Close(ctx), prior.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		var token string
		err = upgraded.db.QueryRowContext(ctx, `SELECT lifecycle_token FROM extension_profile_lifecycle
			WHERE extension_name = 'swarm' AND profile_id = ?`, otherProfile).Scan(&token)
		if err != nil || token != "profile-token" {
			t.Fatalf("migrated lifecycle token = %q, %v", token, err)
		}
		var count, disabled int
		err = upgraded.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE profile_id = ? AND enabled = 0)
			FROM extension_profile_enablement WHERE extension_name = 'swarm'`, store.DefaultProfileID).
			Scan(&count, &disabled)
		if err != nil || count != 1 || disabled != 1 {
			t.Fatalf("enablement after upgrade = %d exceptions, %d default disables, %v", count, disabled, err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBRemoteHostLatestConnectionMigration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should preserve each device's latest connection when upgrading the remote host database",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00223_schema.sql"))
			if err != nil {
				t.Fatal(err)
			}
			_, seedErr := prior.ExecContext(ctx, `INSERT INTO remote_sessions
			(id, credential_sha256, device_id, device_jkt, scopes, route, browser, created_at, expires_at)
			VALUES ('old', X'01', 'dev_one', 'key-one', '[]', 'ssh', 0, 10000000100, 10000000400),
		       ('new', X'02', 'dev_one', 'key-one', '[]', 'ssh', 0, 20000000200, 20000000500),
		       ('other', X'03', 'dev_two', 'key-two', '[]', 'ssh', 0, 15000000150, 15000000450)`)
			if seedErr != nil {
				t.Fatal(errors.Join(seedErr, prior.Close()))
			}
			_, seedErr = prior.ExecContext(ctx, `INSERT INTO remote_identity
			(id, computer_id, account_id, computer_key_ref, tls_root_ref, tls_root_sha256, tls_leaf_not_after, linked_at)
			VALUES (1, 'cmp_upgrade', 'acc_upgrade', '', '', '', '2026-12-01T00:00:00Z', '2026-11-01T00:00:00Z')`)
			if seedErr != nil {
				t.Fatal(errors.Join(seedErr, prior.Close()))
			}
			target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
			if err != nil {
				t.Fatal(errors.Join(err, prior.Close()))
			}
			bindErr := bindTelemetryDestination(ctx, prior, target.DB())
			if err := errors.Join(bindErr, target.Close(ctx), prior.Close()); err != nil {
				t.Fatal(err)
			}

			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			t.Cleanup(func() {
				if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			connections, err := upgraded.RemoteDeviceConnections(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(connections) != 2 || !connections["dev_one"].Equal(time.Unix(20, 200)) ||
				!connections["dev_two"].Equal(time.Unix(15, 150)) {
				t.Fatalf("migrated device connections = %v", connections)
			}
			// AST-004. The new control report can recover the latest recorded mint from an older database.
			mint, err := upgraded.RemoteLastMint(ctx)
			if err != nil || mint.At != 20 || mint.DeviceID != "dev_one" || mint.JKT != "key-one" {
				t.Fatalf("migrated last mint = %+v, error=%v", mint, err)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
		},
	)
}

func TestGlobalDBLinkedIdentityCustomNameMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the linked identity and store a custom computer name after the upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00235_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		_, seedErr := prior.ExecContext(ctx, `INSERT INTO remote_identity
			(id, computer_id, account_id, computer_key_ref, tls_root_ref, tls_root_sha256, tls_leaf_not_after, linked_at)
			VALUES (1, 'cmp_named', 'acc_named', 'key', 'root', 'sha', '2026-12-01T00:00:00Z', '2026-11-01T00:00:00Z')`)
		if seedErr != nil {
			t.Fatal(errors.Join(seedErr, prior.Close()))
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(errors.Join(err, prior.Close()))
		}
		bindErr := bindTelemetryDestination(ctx, prior, target.DB())
		if err := errors.Join(bindErr, target.Close(ctx), prior.Close()); err != nil {
			t.Fatal(err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		identity, err := upgraded.RemoteIdentity(ctx)
		if err != nil || identity.ComputerID != "cmp_named" || identity.AccountID != "acc_named" ||
			identity.Name != "" {
			t.Fatalf("migrated identity = %+v, error=%v", identity, err)
		}
		if err := upgraded.UpdateRemoteName(ctx, "cmp_other", "Elsewhere"); !errors.Is(err, remotehost.ErrMissing) {
			t.Fatalf("renaming a different computer error = %v, want remotehost.ErrMissing", err)
		}
		if err := upgraded.UpdateRemoteName(ctx, "cmp_named", "Studio"); err != nil {
			t.Fatal(err)
		}
		renamed, err := upgraded.RemoteIdentity(ctx)
		if err != nil || renamed.Name != "Studio" || renamed.ComputerID != "cmp_named" {
			t.Fatalf("renamed identity = %+v, error=%v", renamed, err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBInstallationIdentityMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should assign a stable installation identity and preserve pre-account data", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00221_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		const workspace = `INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
			VALUES ('before-account','/before-account','Existing','2026-11-22','2026-11-22')`
		if _, err := prior.ExecContext(ctx, workspace); err != nil {
			t.Fatal(err)
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		bindErr := bindTelemetryDestination(ctx, prior, target.DB())
		if err := errors.Join(bindErr, target.Close(ctx), prior.Close()); err != nil {
			t.Fatal(err)
		}

		var installationID string
		for range 2 {
			db, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			installation, readErr := db.ReadInstallationAccount(ctx)
			var name string
			workspaceErr := db.DB().
				QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id = 'before-account'").
				Scan(&name)
			if err := errors.Join(readErr, workspaceErr, db.Close(ctx)); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(installation.InstallationID, "ins_") || !installation.PreAccountInstall ||
				string(installation.State) != "signed_out" || name != "Existing" {
				t.Fatalf("migrated installation = %#v, retained workspace = %q", installation, name)
			}
			if installationID != "" && installation.InstallationID != installationID {
				t.Fatal("reopening the database changed its installation ID")
			}
			installationID = installation.InstallationID
		}
	})
}

func TestGlobalDBNativeSubagentRunIdentityMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve native subagent usage through the run identity migration", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00218_schema.sql")
	})
}

func TestGlobalDBComputerDistributionMigration(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve all v0.8.23 computer and session data through the complete upgrade [IT-011]",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			released := globalMigrationPrefixThrough(t, "00292_schema.sql")
			prior, err := openGlobalMigrationPrefixDatabase(t, path, released)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := prior.Close(); err != nil {
					t.Error(err)
				}
			})
			seedComputerDistributionUpgrade(t, prior)
			if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
				t.Fatal(err)
			}
			// Keep the released column list so later additions cannot hide a change to any original value.
			before := make(map[string]string)
			for _, table := range []string{
				"computers", "computer_routes", "workspaces", "sessions", "session_subagents",
				"session_prompt_admissions", "session_prompt_reply_watches",
			} {
				var columns string
				if err := prior.QueryRowContext(ctx,
					`SELECT group_concat('"' || name || '"', ', ') FROM pragma_table_info(?)`, table,
				).Scan(&columns); err != nil {
					t.Fatal(err)
				}
				query := "SELECT " + columns + " FROM " + table + " ORDER BY id"
				before[query] = memoryRetirementRows(t, prior, query)
			}
			if err := prior.Close(); err != nil {
				t.Fatal(err)
			}
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := upgraded.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			ctx = globalMigrationTestContext(t)
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			assertGlobalMigrationIntegrity(ctx, t, upgraded.db)
			for query, want := range before {
				if got := memoryRetirementRows(t, upgraded.db, query); got != want {
					t.Errorf("upgrade changed rows for %s: got %s, want %s", query, got, want)
				}
			}
			for _, query := range []string{
				`SELECT count(*) FROM sessions WHERE placement_json IS NOT ''`,
				`SELECT count(*) FROM session_subagents WHERE files_json IS NOT '' OR file_return_json IS NOT ''
				OR placement_json IS NOT '' OR remote_json IS NOT ''`,
				`SELECT count(*) FROM session_prompt_reply_watches WHERE interactions_json IS NOT '[]'`,
				`SELECT count(*) FROM session_subagent_remotes`,
				`SELECT count(*) FROM remote_delegations`,
				`SELECT count(*) FROM project_clones`,
			} {
				if got := countRows(ctx, t, upgraded.db, query); got != 0 {
					t.Errorf("%s returned %d, want zero", query, got)
				}
			}
		},
	)
}

func seedComputerDistributionUpgrade(t *testing.T, db *sql.DB) {
	t.Helper()
	const stamp = "2026-12-30T12:00:00Z"
	for _, weight := range []int{0, 25, 50, 100} {
		id := fmt.Sprintf("cmp_%d", weight)
		insertPrefixRow(t, db, "computers", map[string]any{
			"id": id, "account_id": "account", "name": "Computer " + id, "weight": weight,
			"tls_root_sha256": fmt.Sprintf("%064x", weight+1), "version": "0.8.23", "added_at": stamp,
		})
		insertPrefixRow(t, db, "computer_routes", map[string]any{
			"id": "route-" + id, "computer_id": id, "kind": "direct", "position": 0,
			"address": fmt.Sprintf("192.0.2.%d:443", weight+1),
		})
	}
	ws := registerPrefixWorkspace(t, db, "distribution", filepath.Join(t.TempDir(), "project"))
	for id, state := range map[string]string{"parent": "active", "worker": "active", "reviewer": "stopped"} {
		insertPrefixRow(t, db, "sessions", map[string]any{
			"id": id, "workspace_id": ws, "profile_id": store.DefaultProfileID, "agent_name": id,
			"state": state, "created_at": stamp, "updated_at": stamp,
		})
	}
	for _, status := range []string{"queued", "running", "completed"} {
		row := map[string]any{
			"id": "sub-" + status, "workspace_id": ws, "parent_session_id": "parent", "parent_turn_id": "turn",
			"origin": "delegated", "idempotency_key": "key-" + status, "request_fingerprint": "digest-" + status,
			"title": "Review", "task_chars": 6, "depth": 1, "status": status, "work_state": "working",
			"wake_policy": "settled_only", "created_at": stamp, "updated_at": stamp,
		}
		switch status {
		case "queued":
			row["pending_task"] = "Review"
		case "running":
			row["child_session_id"], row["started_at"], row["progress"] = "worker", stamp, "Reading"
		case "completed":
			row["child_session_id"], row["started_at"], row["settled_at"] = "reviewer", stamp, stamp
			row["work_state"], row["result"] = "result_available", "Reviewed"
		}
		insertPrefixRow(t, db, "session_subagents", row)
	}
	for _, role := range []string{"local", "remote"} {
		sender := "parent"
		if role == "remote" {
			sender = "cmp:cmp_50/parent"
		}
		insertPrefixRow(t, db, "session_prompt_admissions", map[string]any{
			"id": "adm-" + role, "workspace_id": ws, "session_id": "worker", "message_id": role,
			"idempotency_key": "prompt-" + role, "operation": "prompt", "fingerprint_version": "session-prompt/v5",
			"request_fingerprint": "prompt-digest-" + role, "state": "completed", "origin_sender_key": sender,
			"turn_id": "turn-" + role, "event_id": "event-" + role, "created_at": stamp, "updated_at": stamp,
		})
		watch := map[string]any{
			"id": store.ReplyWatchID("worker", role), "workspace_id": ws, "sender_session_id": "parent",
			"sender_key": sender, "target_workspace_id": ws, "target_session_id": "worker", "message_id": role,
			"admission_id": "adm-" + role, "turn_id": "turn-" + role, "hop": 1, "role": role,
			"state": "armed", "created_at": stamp,
		}
		if role == "local" {
			watch["state"], watch["outcome"], watch["reply_text"], watch["fired_at"] = "fired", "completed", "OK", stamp
		} else {
			watch["request_id"], watch["last_revision"] = "remote-request", 1
		}
		insertPrefixRow(t, db, "session_prompt_reply_watches", watch)
	}
}

func TestGlobalDBProjectCloneMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve sessions and subagents before the first project clone (IT-024)", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00296_schema.sql")
	})
}

func TestGlobalDBSessionPlacementMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve sessions without a placement reason (IT-020)", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00294_schema.sql")
	})
}

func TestGlobalDBSubagentFilesMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve earlier subagents without a file manifest or return (IT-019)", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00293_schema.sql")
	})
}

func TestGlobalDBNativeSubagentResumeMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve native answers and persist the next resume across upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00251_schema.sql")
	})
}

func TestGlobalDBBoundaryDeliveryMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve queued guidance through the boundary delivery migration", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00196_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('boundary-ws','/boundary-ws','Boundary','2026-11-04','2026-11-04')`,
			`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at) VALUES ('boundary-session','00000000000000000000000000','coder','boundary-ws','active','2026-11-04','2026-11-04')`,
			`INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at) VALUES ('deleted-input','boundary-session','queued','queue','Deleted','2026-11-04','2026-11-04')`,
			`INSERT INTO session_input_queue(id,session_id,status,mode,delivery,steer_delivery,text,enqueued_at,updated_at) VALUES ('boundary-input','boundary-session','queued','steer','interrupt_then_prompt','interrupt_fallback','Retain this guidance','2026-11-04','2026-11-04')`,
			`INSERT INTO session_input_queue(id,session_id,status,mode,text,owner_kind,dispatchable,goal_input_batch_max_rowid,enqueued_at,updated_at)
			 VALUES ('prepared-goal','boundary-session','queued','queue','Goal','goal',0,2,'2026-11-04','2026-11-04')`,
			`INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at) VALUES ('after-goal','boundary-session','queued','queue','Later input','2026-11-04','2026-11-04')`,
			`DELETE FROM session_input_queue WHERE id='deleted-input'`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const retainedRows = `SELECT json_group_array(json_array(rowid,id,goal_input_batch_max_rowid))
		 FROM (SELECT rowid,* FROM session_input_queue ORDER BY id)`
		var beforeRows string
		if err := prior.QueryRowContext(ctx, retainedRows).Scan(&beforeRows); err != nil {
			t.Fatal(err)
		}

		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := target.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if err := bindTelemetryDestination(ctx, prior, target.DB()); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			db := openGlobalDBForTest(t, path)
			ctx = globalMigrationTestContext(t)
			var afterRows string
			if err := db.DB().QueryRowContext(ctx, retainedRows).Scan(&afterRows); err != nil {
				t.Fatal(err)
			}
			if afterRows != beforeRows {
				t.Fatalf("queue rowids or Goal cutoffs changed: %s -> %s", beforeRows, afterRows)
			}
			var text, delivery string
			if err := db.DB().
				QueryRowContext(ctx, `SELECT text,steer_delivery FROM session_input_queue WHERE id='boundary-input'`).
				Scan(&text, &delivery); err != nil {
				t.Fatal(err)
			}
			if text != "Retain this guidance" || delivery != "interrupt_fallback" {
				t.Fatalf("retained input=%q/%q", text, delivery)
			}
			assertGlobalMigrationIntegrity(ctx, t, db.DB())
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGlobalDBScriptApprovalsCascadeMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve script approvals through cascade migration and reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00188_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO heartbeat_source_script_approvals VALUES ('00000000000000000000000000','/definition','poll','approved-hash','2026-11-03','cli')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			db := openGlobalDBForTest(t, path)
			ctx = globalMigrationTestContext(t)
			var hash string
			if err := db.DB().
				QueryRowContext(ctx, `SELECT sha256 FROM heartbeat_source_script_approvals WHERE script_name='poll'`).
				Scan(&hash); err != nil ||
				hash != "approved-hash" {
				t.Fatalf("hash=%s err=%v", hash, err)
			}
			assertGlobalMigrationIntegrity(ctx, t, db.DB())
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// IT-024: v0.4.8 ends at migration 163. Preserve its heartbeat wake state,
// permission history and automation trigger through the real upgrade and reopen.
func TestGlobalDBV048HardeningMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve v0.4.8 wake permission and trigger data through hardening", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00164_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('upgrade-ws','/upgrade-ws','Upgrade','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`,
			`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at) VALUES ('upgrade-session','00000000000000000000000000','coder','upgrade-ws','stopped','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`,
			`INSERT INTO agent_heartbeat_wake_state(workspace_id,agent_name,session_id,last_wake_at,next_allowed_at,coalesced_count,last_result,last_reason,updated_at) VALUES ('upgrade-ws','coder','upgrade-session','2026-11-01T01:00:00Z','2026-11-04T00:00:00Z',7,'sent','wake_sent','2026-11-01T01:00:00Z')`,
			`INSERT INTO permission_log(id,session_id,agent_name,action,resource,decision,policy_used,timestamp) VALUES ('upgrade-permission','upgrade-session','coder','edit','docs/guide.md','allow_once','operator','2026-11-01T01:00:00Z')`,
			`INSERT INTO automation_triggers(id,profile_id,scope,name,agent_name,prompt,event,enabled,retry,fire_limit,source,target_kind,created_at,updated_at) VALUES ('upgrade-trigger','00000000000000000000000000','global','Upgrade trigger','coder','Review event','webhook',1,'{}','{}','dynamic','agent','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				_ = prior.Close()
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for pass := range 2 {
			upgraded := openGlobalDBForTest(t, path)
			ctx = globalMigrationTestContext(t)
			var next, resource, scope string
			var count int64
			if err := upgraded.DB().
				QueryRowContext(ctx, `SELECT next_allowed_at,coalesced_count FROM agent_heartbeat_wake_state WHERE session_id='upgrade-session'`).
				Scan(&next, &count); err != nil {
				t.Fatal(err)
			}
			if next != "2026-11-04T00:00:00Z" || count != 7 {
				t.Fatalf("wake after reopen %d=%q/%d", pass, next, count)
			}
			if err := upgraded.DB().
				QueryRowContext(ctx, `SELECT resource FROM permission_log WHERE id='upgrade-permission'`).
				Scan(&resource); err != nil ||
				resource != "docs/guide.md" {
				t.Fatalf("permission=%q %v", resource, err)
			}
			if err := upgraded.DB().
				QueryRowContext(ctx, `SELECT target_instance_scope FROM automation_triggers WHERE id='upgrade-trigger'`).
				Scan(&scope); err != nil ||
				scope != "" {
				t.Fatalf("trigger=%q %v", scope, err)
			}
			assertGlobalMigrationIntegrity(ctx, t, upgraded.DB())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGlobalDBExhaustionRotationStateMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve instance wakes and reports while adding exhaustion rotation state", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00179_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO agent_instances (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('retained-instance','00000000000000000000000000','coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`,
			`INSERT INTO agent_instance_wake_state (instance_id,next_wake_at,last_digest,quiet_streak)
 VALUES ('retained-instance','2026-11-04T00:00:00Z','retained-digest',3)`,
			`INSERT INTO agent_instance_reports (id,instance_id,source_key,kind,payload,created_at)
 VALUES ('retained-report','retained-instance','retained-source','failure','{"reason":"retained"}','2026-11-03T00:00:00Z')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded := openGlobalDBForTest(t, path)
		ctx = globalMigrationTestContext(t)
		state, err := upgraded.Instances().WakeState(ctx, "retained-instance")
		if err != nil || state.RotationDueSession != "" || state.NextWakeAt != "2026-11-04T00:00:00Z" ||
			state.LastDigest != "retained-digest" || state.QuietStreak != 3 {
			t.Fatalf("upgraded wake = %+v, %v", state, err)
		}
		reports, err := upgraded.InstanceReports().
			ListReports(ctx, agentinstance.ReportQuery{InstanceID: "retained-instance", Limit: 100})
		if err != nil || len(reports) != 1 || reports[0].ID != "retained-report" {
			t.Fatalf("upgraded reports = %+v, %v", reports, err)
		}
	})
}

// Invariant: adding the Goal batch boundary preserves authored queue state across upgrade and reopen.
func TestGlobalDBGoalBatchBoundaryMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve queued inputs while adding Goal batch boundaries", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00137_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			 VALUES ('queue-ws', '/queue', 'queue', '2026-10-16', '2026-10-16')`,
			`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			 VALUES ('queue-session', '00000000000000000000000000', 'coder', 'queue-ws', 'stopped', '2026-10-16', '2026-10-16')`,
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, origin_json, runtime_provider, enqueued_at, updated_at)
			 VALUES ('queue-input', 'queue-session', 'queued', 'queue', 'Retained message', '{"sender_session_id":"sender"}', 'codex', '2026-10-16', '2026-10-16')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const retained = `SELECT json_array(text,status,mode,origin_json,runtime_provider,enqueued_at,updated_at)
			FROM session_input_queue WHERE id='queue-input'`
		var before string
		if err := prior.QueryRowContext(ctx, retained).Scan(&before); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			var after string
			var boundary sql.NullInt64
			if err := upgraded.db.QueryRowContext(ctx, retained).Scan(&after); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.db.QueryRowContext(ctx,
				`SELECT goal_input_batch_max_rowid FROM session_input_queue WHERE id='queue-input'`,
			).Scan(&boundary); err != nil {
				t.Fatal(err)
			}
			if after != before || boundary.Valid {
				t.Fatalf("queue changed across upgrade: before %s, after %s, boundary %#v", before, after, boundary)
			}
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// Invariant: classifying queue origins and widening reply-watch outcomes keeps every row across upgrade.
func TestGlobalDBQueueOriginAndReplyWatchMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should keep rowids, Goal cutoffs and reply watches across 00138", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00138_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			 VALUES ('origin-ws', '/origin', 'origin', '2026-10-16', '2026-10-16')`,
			`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			 VALUES ('origin-session', '00000000000000000000000000', 'coder', 'origin-ws', 'stopped', '2026-10-16', '2026-10-16')`,
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, enqueued_at, updated_at)
			 VALUES ('human-input', 'origin-session', 'queued', 'queue', 'Human message', '2026-10-16', '2026-10-16')`,
			// A deleted row leaves a rowid gap; Goal batch cutoffs refer to rowids, so the rebuild must keep them.
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, enqueued_at, updated_at)
			 VALUES ('deleted-input', 'origin-session', 'queued', 'queue', 'Deleted', '2026-10-16', '2026-10-16')`,
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, origin_json, enqueued_at, updated_at)
			 VALUES ('agent-input', 'origin-session', 'queued', 'queue', 'Agent message',
			         '{"kind":"session","session_id":"sess-sender","workspace_id":"origin-ws","hop":1}', '2026-10-16', '2026-10-16')`,
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, owner_kind, priority, enqueued_at, updated_at)
			 VALUES ('wake-input', 'origin-session', 'queued', 'queue', 'Wake', 'synthetic', 1, '2026-10-16', '2026-10-16')`,
			`DELETE FROM session_input_queue WHERE id = 'deleted-input'`,
			`UPDATE session_input_queue SET goal_input_batch_max_rowid = (
			   SELECT rowid FROM session_input_queue WHERE id = 'agent-input') WHERE id = 'human-input'`,
			`INSERT INTO session_prompt_reply_watches (id, workspace_id, sender_session_id, target_workspace_id,
			   target_session_id, message_id, admission_id, hop, state, outcome, created_at)
			 VALUES ('watch-1', 'origin-ws', 'sess-sender', 'origin-ws', 'origin-session', 'msg-1', 'adm-1', 1,
			   'fired', 'unknown', '2026-10-16')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const retainedQueue = `SELECT json_group_array(json_array(rowid, id, text, status, origin_json, owner_kind, priority,
			goal_input_batch_max_rowid)) FROM (SELECT rowid, * FROM session_input_queue ORDER BY id)`
		const retainedWatches = `SELECT json_group_array(json_array(id, state, outcome, sender_session_id, message_id))
			FROM session_prompt_reply_watches`
		var beforeQueue, beforeWatches string
		if err := prior.QueryRowContext(ctx, retainedQueue).Scan(&beforeQueue); err != nil {
			t.Fatal(err)
		}
		if err := prior.QueryRowContext(ctx, retainedWatches).Scan(&beforeWatches); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			var afterQueue, afterWatches, classes string
			if err := upgraded.db.QueryRowContext(ctx, retainedQueue).Scan(&afterQueue); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.db.QueryRowContext(ctx, retainedWatches).Scan(&afterWatches); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.db.QueryRowContext(ctx, `SELECT json_group_array(json_array(id, origin_class, origin_session_id))
				FROM (SELECT * FROM session_input_queue ORDER BY id)`).
				Scan(&classes); err != nil {
				t.Fatal(err)
			}
			if afterQueue != beforeQueue || afterWatches != beforeWatches {
				t.Fatalf("rows changed across upgrade: queue %s -> %s, watches %s -> %s",
					beforeQueue, afterQueue, beforeWatches, afterWatches)
			}
			const wantClasses = `[["agent-input","agent","sess-sender"],["human-input","human",""],["wake-input","synthetic",""]]`
			if classes != wantClasses {
				t.Fatalf("origin classes = %s, want %s", classes, wantClasses)
			}
			for _, outcome := range []string{"expired", "unknown"} {
				if _, err := upgraded.db.ExecContext(ctx,
					`UPDATE session_prompt_reply_watches SET outcome = ? WHERE id = 'watch-1'`, outcome,
				); err != nil {
					t.Fatalf("outcome %q rejected after upgrade: %v", outcome, err)
				}
			}
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// Invariant: adding mentions_json and human_ingress keeps every admission and queue row and defaults
// them to no mentions and unknown (not human) authorship.
func TestGlobalDBMentionsAndHumanIngressMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should keep admissions and queue rows with empty mentions across 00142 and 00143", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00142_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			 VALUES ('mention-ws', '/mention', 'mention', '2026-10-19', '2026-10-19')`,
			`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			 VALUES ('mention-session', '00000000000000000000000000', 'coder', 'mention-ws', 'stopped', '2026-10-19', '2026-10-19')`,
			`INSERT INTO session_prompt_admissions (id, workspace_id, session_id, message_id, idempotency_key, operation,
			   fingerprint_version, request_fingerprint, state, authored_text, skill_invocations_json, turn_id, event_id,
			   created_at, updated_at)
			 VALUES ('mention-admission', 'mention-ws', 'mention-session', 'msg-1', 'key-1', 'prompt', 'v1', 'fp',
			   'reserved', 'Read @docs/a.md', '[{"name":"review"}]', 'turn-1', 'event-1', '2026-10-19', '2026-10-19')`,
			`INSERT INTO session_input_queue (id, session_id, prompt_admission_id, status, mode, text, enqueued_at, updated_at)
			 VALUES ('mention-input', 'mention-session', 'mention-admission', 'queued', 'queue', 'Read @docs/a.md',
			   '2026-10-19', '2026-10-19')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const retainedAdmissions = `SELECT json_group_array(json_array(id, message_id, state, authored_text,
			skill_invocations_json)) FROM session_prompt_admissions`
		const retainedQueue = `SELECT json_group_array(json_array(rowid, id, prompt_admission_id, status, text))
			FROM session_input_queue`
		var beforeAdmissions, beforeQueue string
		if err := prior.QueryRowContext(ctx, retainedAdmissions).Scan(&beforeAdmissions); err != nil {
			t.Fatal(err)
		}
		if err := prior.QueryRowContext(ctx, retainedQueue).Scan(&beforeQueue); err != nil {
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
		var afterAdmissions, afterQueue, admissionMentions, queueMentions string
		if err := upgraded.db.QueryRowContext(ctx, retainedAdmissions).Scan(&afterAdmissions); err != nil {
			t.Fatal(err)
		}
		if err := upgraded.db.QueryRowContext(ctx, retainedQueue).Scan(&afterQueue); err != nil {
			t.Fatal(err)
		}
		if afterAdmissions != beforeAdmissions || afterQueue != beforeQueue {
			t.Fatalf("rows changed across upgrade: admissions %s -> %s, queue %s -> %s",
				beforeAdmissions, afterAdmissions, beforeQueue, afterQueue)
		}
		if err := upgraded.db.QueryRowContext(ctx,
			`SELECT mentions_json FROM session_prompt_admissions WHERE id = 'mention-admission'`,
		).Scan(&admissionMentions); err != nil {
			t.Fatal(err)
		}
		if err := upgraded.db.QueryRowContext(ctx,
			`SELECT mentions_json FROM session_input_queue WHERE id = 'mention-input'`,
		).Scan(&queueMentions); err != nil {
			t.Fatal(err)
		}
		if admissionMentions != "[]" || queueMentions != "[]" {
			t.Fatalf("mentions_json defaults = admission %q, queue %q, want []", admissionMentions, queueMentions)
		}
		var admissionHuman, queueHuman int
		if err := upgraded.db.QueryRowContext(ctx, `SELECT
			(SELECT human_ingress FROM session_prompt_admissions WHERE id = 'mention-admission'),
			(SELECT human_ingress FROM session_input_queue WHERE id = 'mention-input')`,
		).Scan(&admissionHuman, &queueHuman); err != nil {
			t.Fatal(err)
		}
		if admissionHuman != 0 || queueHuman != 0 {
			t.Fatalf("human_ingress defaults = admission %d, queue %d, want 0", admissionHuman, queueHuman)
		}
		if _, err := upgraded.db.ExecContext(ctx,
			`UPDATE session_input_queue SET mentions_json = 'not json' WHERE id = 'mention-input'`,
		); err == nil {
			t.Fatal("invalid mentions_json accepted after upgrade")
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

// Invariant: contention indexes preserve session, task, and observability history across upgrades.
func TestGlobalDBContentionIndexesMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve history while adding contention indexes", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00132_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		const at = "2026-10-09T12:00:00Z"
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, name, created_at, updated_at)
			 VALUES ('retained-ws', '/retained', 'retained', '` + at + `', '` + at + `')`,
			`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at)
			 VALUES ('retained-session', '00000000000000000000000000', 'coder', 'retained-ws', 'stopped', '` + at + `', '` + at + `')`,
			`INSERT INTO session_input_queue (id, session_id, status, mode, text, enqueued_at, updated_at)
			 VALUES ('retained-input', 'retained-session', 'canceled', 'queue', 'Keep authored text', '` + at + `', '` + at + `')`,
			`INSERT INTO session_input_clear_traces (entry_id, session_id, turn_id, actor_kind, actor_id, queue_generation, created_at, projected_at)
			 VALUES ('retained-input', 'retained-session', 'turn', 'user', 'operator', 7, '` + at + `', '` + at + `')`,
			`INSERT INTO agent_heartbeat_wake_events (id, workspace_id, agent_name, session_id, source, result, reason, created_at, expires_at)
			 VALUES ('retained-event', 'retained-ws', 'coder', 'retained-session', 'manual', 'sent', 'wake_sent', '` + at + `', '` + at + `')`,
			`INSERT INTO agent_heartbeat_wake_state (workspace_id, agent_name, session_id, coalesced_count, last_result, updated_at)
			 VALUES ('retained-ws', 'coder', 'retained-session', 3, 'coalesced', '` + at + `')`,
			`INSERT INTO token_stats (id, session_id, agent_name, input_tokens, total_tokens, turn_count, updated_at)
			 VALUES ('retained-stats', 'retained-session', 'coder', 42, 42, 2, '` + at + `')`,
			`INSERT INTO permission_log (id, session_id, agent_name, action, resource, decision, policy_used, timestamp)
			 VALUES ('retained-permission', 'retained-session', 'coder', 'read', '/retained', 'allow', 'read-only', '` + at + `')`,
			`INSERT INTO tasks (id, profile_id, scope, title, status, created_by_kind, created_by_ref, origin_kind, origin_ref, created_at, updated_at)
			 VALUES ('retained-task', '00000000000000000000000000', 'global', 'Keep task', 'completed', 'daemon', 'fixture', 'daemon', 'fixture', '` + at + `', '` + at + `')`,
			`INSERT INTO task_blocks (id, task_id, kind, reason, created_by_kind, created_by_ref, created_at, cleared_at)
			 VALUES ('retained-block', 'retained-task', 'needs_input', 'Keep reason', 'daemon', 'fixture', '` + at + `', '` + at + `')`,
			`INSERT INTO task_designation_rollups (designation_group_id, task_id, summary_json, created_at)
			 VALUES ('retained-group', 'retained-task', '{"completed":1}', '` + at + `')`,
			`INSERT INTO session_subagent_wakes (wake_message_id, workspace_id, parent_session_id, state, route, created_at, updated_at)
			 VALUES ('retained-wake', 'retained-ws', 'retained-session', 'settled', 'queue', '` + at + `', '` + at + `')`,
			`INSERT INTO session_subagents (id, workspace_id, parent_session_id, parent_turn_id, origin, idempotency_key, request_fingerprint,
			 title, task_chars, depth, status, work_state, result, wake_policy, delivery, wake_message_id, created_at, updated_at)
			 VALUES ('retained-subagent', 'retained-ws', 'retained-session', 'turn', 'delegated', 'key', 'fingerprint',
			 'Keep result', 10, 1, 'completed', 'result_available', 'Retained result', 'always', 'delivered', 'retained-wake', '` + at + `', '` + at + `')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const beforeHistoryQuery = `SELECT json_array(
			(SELECT json_array(text, status) FROM session_input_queue WHERE id='retained-input'),
			(SELECT json_array(actor_id, queue_generation, projected_at) FROM session_input_clear_traces WHERE entry_id='retained-input'),
			(SELECT json_array(session_id, result, reason) FROM agent_heartbeat_wake_events WHERE id='retained-event'),
			(SELECT json_array(coalesced_count, last_result) FROM agent_heartbeat_wake_state WHERE session_id='retained-session'),
			(SELECT json_array(input_tokens, total_tokens, turn_count) FROM token_stats WHERE id='retained-stats'),
			(SELECT json_array(resource, decision, policy_used) FROM permission_log WHERE id='retained-permission'),
			(SELECT json_array(reason, cleared_at) FROM task_blocks WHERE id='retained-block'),
			(SELECT summary_json FROM task_designation_rollups WHERE designation_group_id='retained-group'),
			(SELECT json_array(result, status, delivery, wake_message_id) FROM session_subagents WHERE id='retained-subagent'))`
		afterHistoryQuery := strings.NewReplacer(
			"FROM task_blocks", "FROM archived_task_blocks",
			"FROM task_designation_rollups", "FROM archived_task_designation_rollups",
		).Replace(beforeHistoryQuery)
		var before string
		if err := prior.QueryRowContext(ctx, beforeHistoryQuery).Scan(&before); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			var after string
			if err := upgraded.db.QueryRowContext(ctx, afterHistoryQuery).Scan(&after); err != nil {
				t.Fatal(err)
			}
			if after != before {
				t.Fatalf("history changed across index upgrade: before %s, after %s", before, after)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// Invariant: palette retirement merges counts and pins per workspace/profile exactly once; the reopen suite owns upgrades.
func TestGlobalDBPalettePersonalizationRetirementMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve palette personalization across app retirement [IT-012]", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00129_automations_palette.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		otherProfile := "11111111111111111111111111"
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO profiles (id,name,color,icon,created_at) VALUES (?, 'Palette other', 'blue', 'bot', '2026-10-08T00:00:00Z')`,
			otherProfile,
		); err != nil {
			t.Fatal(err)
		}
		for _, workspace := range []string{"", "workspace-other"} {
			for _, profile := range []string{store.DefaultProfileID, otherProfile} {
				for _, prefix := range []string{"app.open.", "palette.view."} {
					for i, app := range []string{"jobs", "triggers", "automations"} {
						count := []int{3, 2, 4}[i]
						weight := []float64{1.5, 2, 1}[i]
						last := []int{10, 20, 15}[i]
						if _, err := prior.ExecContext(
							ctx,
							`INSERT INTO cmd_palette_usage VALUES (?,?,?,?,?,?,?)`,
							workspace,
							profile,
							prefix+app,
							count,
							weight,
							last,
							last,
						); err != nil {
							t.Fatal(err)
						}
						if _, err := prior.ExecContext(
							ctx,
							`INSERT INTO cmd_palette_query_hits VALUES (?,?,?,?,?,?)`,
							workspace,
							profile,
							"jo",
							prefix+app,
							weight,
							last,
						); err != nil {
							t.Fatal(err)
						}
						if _, err := prior.ExecContext(
							ctx,
							`INSERT INTO cmd_palette_pins VALUES (?,?,?,?)`,
							workspace,
							profile,
							prefix+app,
							last,
						); err != nil {
							t.Fatal(err)
						}
					}
				}
				if _, err := prior.ExecContext(
					ctx,
					`INSERT INTO cmd_palette_usage VALUES (?,?, 'app.open.tasks',7,3,30,30)`,
					workspace,
					profile,
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			for _, workspace := range []string{"", "workspace-other"} {
				for _, profile := range []string{store.DefaultProfileID, otherProfile} {
					var total int
					if err := upgraded.db.QueryRowContext(ctx, `SELECT sum(use_count) FROM cmd_palette_usage WHERE workspace_id=? AND profile_lens_id=?`, workspace, profile).
						Scan(&total); err != nil {
						t.Fatal(err)
					}
					if total != 25 {
						t.Fatalf("per-lens use_count=%d, want 25", total)
					}
					for _, prefix := range []string{"app.open.", "palette.view."} {
						var count, last, updated, pinned, hitLast int
						var frequency, weight float64
						if err := upgraded.db.QueryRowContext(ctx, `SELECT use_count,frecency_weight,last_used_at,updated_at FROM cmd_palette_usage WHERE workspace_id=? AND profile_lens_id=? AND command_id=?`, workspace, profile, prefix+"automations").
							Scan(&count, &frequency, &last, &updated); err != nil {
							t.Fatal(err)
						}
						if err := upgraded.db.QueryRowContext(ctx, `SELECT pinned_at FROM cmd_palette_pins WHERE workspace_id=? AND profile_lens_id=? AND command_id=?`, workspace, profile, prefix+"automations").
							Scan(&pinned); err != nil {
							t.Fatal(err)
						}
						if err := upgraded.db.QueryRowContext(ctx, `SELECT weight,last_used_at FROM cmd_palette_query_hits WHERE workspace_id=? AND profile_lens_id=? AND command_id=? AND query='jo'`, workspace, profile, prefix+"automations").
							Scan(&weight, &hitLast); err != nil {
							t.Fatal(err)
						}
						if count != 9 || frequency != 2 || last != 20 || updated != 20 || pinned != 10 ||
							weight != 4.5 ||
							hitLast != 20 {
							t.Fatalf(
								"merged signals = %d %g %d %d %d %g %d",
								count,
								frequency,
								last,
								updated,
								pinned,
								weight,
								hitLast,
							)
						}
					}
				}
			}
			var retired int
			if err := upgraded.db.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT command_id FROM cmd_palette_usage UNION ALL SELECT command_id FROM cmd_palette_query_hits UNION ALL SELECT command_id FROM cmd_palette_pins) WHERE command_id IN ('app.open.jobs','app.open.triggers','palette.view.jobs','palette.view.triggers')`).
				Scan(&retired); err != nil {
				t.Fatal(err)
			}
			if retired != 0 {
				t.Fatalf("retired rows=%d", retired)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGlobalDBAutomationCatalogTargetBackfillMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should backfill automation catalog targets and preserve run history across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00128_automation_latest_runs.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		priorClosed := false
		t.Cleanup(func() {
			if !priorClosed {
				if err := prior.Close(); err != nil {
					t.Errorf("close prior: %v", err)
				}
			}
		})
		for _, target := range []string{"agent", "loop", "task"} {
			kind := target
			var task any
			if target == "task" {
				kind = "agent"
				task = `{"title":"Retained task"}`
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO automation_jobs
    (id, profile_id, scope, name, agent_name, prompt, task, retry, fire_limit, target_kind, created_at, updated_at)
    VALUES (?, ?, 'global', ?, 'agent', 'Retained prompt', ?, '{}', '{}', ?, '2026-10-08T00:00:00Z', '2026-10-08T00:00:00Z')`, target, store.DefaultProfileID, target, task, kind); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO automation_job_catalog_entries
    (job_id, scope, source, source_rank, name, enabled, search_name, search_agent_name, search_prompt, search_scope,
    search_source, search_schedule_mode, search_schedule_expr, search_schedule_interval, search_schedule_time)
    VALUES (?, 'global', 'dynamic', 2, ?, 1, '', '', '', '', '', '', '', '', '')`, target, target); err != nil {
				t.Fatal(err)
			}
			if target == "task" {
				continue
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO automation_triggers
    (id, profile_id, scope, name, agent_name, prompt, event, retry, fire_limit, target_kind, created_at, updated_at)
    VALUES (?, ?, 'global', ?, 'agent', 'Retained trigger prompt', 'session.stopped', '{}', '{}', ?, '2026-10-08T00:00:00Z', '2026-10-08T00:00:00Z')`, target, store.DefaultProfileID, target, kind); err != nil {
				t.Fatal(err)
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO automation_trigger_catalog_entries
    (trigger_id, scope, event, source, source_rank, name, enabled, search_name, search_agent_name, search_prompt,
    search_scope, search_source, search_event, search_endpoint_slug, search_webhook_id)
    VALUES (?, 'global', 'session.stopped', 'dynamic', 2, ?, 1, '', '', '', '', '', '', '', '')`, target, target); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := prior.ExecContext(
			ctx,
			`INSERT INTO automation_runs (id, profile_id, job_id, status, started_at, metadata_json)
    VALUES ('retained', ?, 'task', 'canceled', '2026-10-08T00:00:00Z', '{"reason":"self_overlap"}')`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		priorClosed = true
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			closed := false
			t.Cleanup(func() {
				if !closed {
					if err := upgraded.Close(testutil.Context(t)); err != nil {
						t.Errorf("close upgraded: %v", err)
					}
				}
			})
			for _, target := range []string{"agent", "loop", "task"} {
				var projected, prompt string
				if err := upgraded.db.QueryRowContext(ctx, `SELECT c.target, j.prompt FROM automation_job_catalog_entries c JOIN automation_jobs j ON j.id=c.job_id WHERE c.job_id=?`, target).
					Scan(&projected, &prompt); err != nil {
					t.Fatal(err)
				}
				if projected != target || prompt != "Retained prompt" {
					t.Fatalf("job %s = %q/%q", target, projected, prompt)
				}
				if target == "task" {
					continue
				}
				if err := upgraded.db.QueryRowContext(ctx, `SELECT target FROM automation_trigger_catalog_entries WHERE trigger_id=?`, target).
					Scan(&projected); err != nil {
					t.Fatal(err)
				}
				if projected != target {
					t.Fatalf("trigger %s = %q", target, projected)
				}
			}
			var reason string
			if err := upgraded.db.QueryRowContext(ctx, `SELECT json_extract(metadata_json, '$.reason') FROM automation_runs WHERE id='retained'`).
				Scan(&reason); err != nil {
				t.Fatal(err)
			}
			if reason != "self_overlap" {
				t.Fatalf("retained run reason = %q", reason)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
			closed = true
		}
	})
}

// Invariant: reconciliation indexes upgrade existing task history losslessly; the reopen suite owns it.
func TestGlobalDBReconciliationIndexesMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve settled task history while adding reconciliation indexes", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00126_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO tasks (id, profile_id, scope, title, status, created_by_kind, created_by_ref,
    origin_kind, origin_ref, created_at, updated_at, metadata_json)
    VALUES ('history-task', '00000000000000000000000000', 'global', 'Retained task', 'completed',
    'daemon', 'fixture', 'daemon', 'fixture', '2026-10-03T12:00:00Z', '2026-10-03T12:00:00Z', '{"keep":true}')`,
			`INSERT INTO task_runs (id, task_id, status, attempt, origin_kind, origin_ref, queued_at, loop_run_id, result_json)
    VALUES ('history-run', 'history-task', 'completed', 1, 'daemon', 'fixture', '2026-10-03T12:00:00Z',
    'retained-loop', '{"value":{"answer":42}}')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			var metadata, result string
			if err := upgraded.db.QueryRowContext(ctx, `SELECT t.metadata_json, r.result_json FROM archived_tasks t
    JOIN archived_task_runs r ON r.task_id = t.id WHERE r.id = 'history-run'`).Scan(&metadata, &result); err != nil {
				t.Fatal(err)
			}
			if metadata != `{"keep":true}` || result != `{"value":{"answer":42}}` {
				t.Fatalf("history changed: %s %s", metadata, result)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGlobalDBLegacyProfileMarkersMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve legacy profile markers without inventing creation provenance", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path,
			globalMigrationPrefixBefore(t, "00127_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		priorClosed := false
		t.Cleanup(func() {
			if !priorClosed {
				if err := prior.Close(); err != nil {
					t.Errorf("Close(prior) error = %v", err)
				}
			}
		})
		const timestamp = "2026-10-04T10:00:00Z"
		if _, err := prior.ExecContext(ctx, `
			INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum)
			VALUES ('retained-kit', '1.0.0', 'user', '/kit/extension.toml', ?, 'checksum')`, timestamp); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"retained", "deleted"} {
			if _, err := prior.ExecContext(ctx, `
				INSERT INTO extension_profile_markers (extension_name, profile_name, created_profile_id, created_at)
				VALUES ('retained-kit', ?, ?, ?)`, name, name+"-profile-id", timestamp); err != nil {
				t.Fatal(err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		priorClosed = true
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			closed := false
			t.Cleanup(func() {
				if !closed {
					if err := upgraded.Close(testutil.Context(t)); err != nil {
						t.Errorf("Close(upgraded) error = %v", err)
					}
				}
			})
			for _, name := range []string{"retained", "deleted"} {
				var id, createdAt string
				var creator sql.NullBool
				if err := upgraded.db.QueryRowContext(ctx, `
					SELECT created_profile_id, created_at, created_by_extension FROM extension_profile_markers
					WHERE extension_name = 'retained-kit' AND profile_name = ?`, name).
					Scan(&id, &createdAt, &creator); err != nil {
					t.Fatal(err)
				}
				if id != name+"-profile-id" || createdAt != timestamp || creator.Valid {
					t.Fatalf("marker %s = %q, %q, %#v, want preserved identity and unknown provenance",
						name, id, createdAt, creator)
				}
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
			closed = true
		}
	})
}

// Invariant: feature retirement preserves retained runtime state and authored context across upgrades.
// Owner: global persistence; canonical suite: reopen and migration preservation.
func TestGlobalDBRemoteFeatureRetirementMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should retire remote features while preserving local runtime and authored context", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path,
			globalMigrationPrefixBefore(t, "00121_retire_network_bridges_sandbox.sql"))
		if err != nil {
			t.Fatal(err)
		}
		const timestamp = "2026-09-27T10:00:00Z"
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, name, add_dirs, created_at, updated_at, sandbox_ref)
			 VALUES ('retained-ws', '/retained', 'retained', '[]', '` + timestamp + `', '` + timestamp + `', 'retired-sandbox')`,
			`INSERT INTO agent_soul_snapshots (id, workspace_id, agent_name, source_path, digest, body, created_at)
			 VALUES ('retained-soul', 'retained-ws', 'coder', '/SOUL.md', 'soul-digest', 'Keep persona', '` + timestamp + `')`,
			`INSERT INTO agent_heartbeat_snapshots (id, workspace_id, agent_name, source_path, digest, config_digest,
			 body, frontmatter_json, resolved_json, diagnostics_json, created_at)
			 VALUES ('retained-heartbeat', 'retained-ws', 'coder', '/HEARTBEAT.md', 'heartbeat-digest', 'config-digest',
			 'Keep wake policy', '{}', '{}', '[]', '` + timestamp + `')`,
			`INSERT INTO sessions (id, profile_id, agent_name, workspace_id, state, created_at, updated_at,
			 soul_snapshot_id, soul_digest, sandbox_id, sandbox_backend, attention_revision, last_seen_revision)
			 VALUES ('retained-session', '00000000000000000000000000', 'coder', 'retained-ws', 'stopped',
			 '` + timestamp + `', '` + timestamp + `', 'retained-soul', 'soul-digest', 'retired-sandbox', 'daytona', 7, 4)`,
			`INSERT INTO session_health (session_id, workspace_id, agent_name, state, health, active_prompt,
			 attachable, eligible_for_wake, updated_at) VALUES ('retained-session', 'retained-ws', 'coder',
			 'stopped', 'healthy', 0, 1, 0, '` + timestamp + `')`,
			`INSERT INTO tasks (id, profile_id, scope, workspace_id, title, status, created_by_kind, created_by_ref,
			 origin_kind, origin_ref, created_at, updated_at, owner_kind, owner_ref)
			 VALUES ('retained-task', '00000000000000000000000000', 'workspace', 'retained-ws', 'Keep task', 'open',
			 'network_peer', 'remote-peer', 'network', 'remote-origin', '` + timestamp + `', '` + timestamp + `', 'network_peer', 'remote-peer')`,
			`INSERT INTO task_triage_state (task_id, actor_kind, actor_id, is_read, archived, dismissed, updated_at)
			 VALUES ('retained-task', 'daemon', 'shared-actor', 1, 0, 1, '` + timestamp + `'),
			 ('retained-task', 'network_peer', 'shared-actor', 0, 1, 0, '` + timestamp + `'),
			 ('retained-task', 'network_peer', 'retired-actor', 0, 1, 0, '` + timestamp + `')`,
			`INSERT INTO task_runs (id, task_id, workspace_id, status, attempt, origin_kind, origin_ref, queued_at)
			 VALUES ('retained-run', 'retained-task', 'retained-ws', 'queued', 1, 'network', 'remote-origin', '` + timestamp + `')`,
			`INSERT INTO task_runs (id, workspace_id, status, attempt, origin_kind, origin_ref, queued_at, run_kind,
			 network_wake_id, network_target_session_id, network_owner_key)
			 VALUES ('retired-wake', 'retained-ws', 'queued', 1, 'network', 'wake', '` + timestamp + `', 'network_wake',
			 'wake', 'retained-session', 'retired-owner')`,
			`INSERT INTO notification_cursors (scope_kind, profile_id, workspace_id, consumer_id, stream_name,
			 subject_id, last_sequence, updated_at) VALUES ('workspace', '00000000000000000000000000',
			 'retained-ws', 'task-status', 'task.events', 'retained-task', 12, '` + timestamp + `')`,
			`INSERT INTO task_designation_rollups (designation_group_id, task_id, summary_json, created_at)
			 VALUES ('retained-group', 'retained-task', '{"completed":1}', '` + timestamp + `')`,
			`INSERT INTO vault_secrets (ref, kind, encrypted_value, created_at, updated_at) VALUES
			 ('vault:providers/retained/token', 'provider', 'retained-ciphertext', '` + timestamp + `', '` + timestamp + `'),
			 ('vault:bridges/retired/token', 'bridge', 'retired-ciphertext', '` + timestamp + `', '` + timestamp + `'),
			 ('vault:sandbox/retired/token', 'sandbox', 'retired-ciphertext', '` + timestamp + `', '` + timestamp + `')`,
			`INSERT INTO resource_records (kind, id, version, scope_kind, owner_kind, owner_id, source_kind, source_id,
			 spec_json, created_at, updated_at) VALUES ('bridge.instance', 'retired-resource', 1, 'user', 'user', 'operator',
			 'user', 'operator', '{}', '` + timestamp + `', '` + timestamp + `')`,
			`INSERT INTO extensions (name, version, source, manifest_path, installed_at, checksum,
			 network_requirement_digest, network_confirmed_by, network_confirmed_at)
			 VALUES ('retained-gateway', '1.0.0', 'user', '/gateway/extension.toml', '` + timestamp + `', 'checksum',
			 'gateway-digest', 'operator', '` + timestamp + `')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatalf("seed retirement fixture: %v", err)
			}
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			for _, retained := range []struct{ query, want string }{
				{`SELECT soul_snapshot_id || ':' || soul_digest || ':' || attention_revision || ':' || last_seen_revision FROM sessions WHERE id='retained-session'`, "retained-soul:soul-digest:7:4"},
				{`SELECT encrypted_value FROM vault_secrets WHERE ref='vault:providers/retained/token'`, "retained-ciphertext"},
				{`SELECT body FROM agent_soul_snapshots WHERE id='retained-soul'`, "Keep persona"},
				{`SELECT body FROM agent_heartbeat_snapshots WHERE id='retained-heartbeat'`, "Keep wake policy"},
				{`SELECT health FROM session_health WHERE session_id='retained-session'`, "healthy"},
				{
					`SELECT title || ':' || created_by_kind || ':' || origin_kind || ':' || COALESCE(owner_kind,'') ` +
						`FROM archived_tasks WHERE id='retained-task'`,
					"Keep task:daemon:daemon:",
				},
				{
					`SELECT actor_kind || ':' || actor_id || ':' || is_read || ':' || archived || ':' || dismissed ` +
						`FROM archived_task_triage_state WHERE task_id='retained-task'`,
					"daemon:shared-actor:1:0:1",
				},
				{
					`SELECT CAST(COUNT(*) AS TEXT) FROM archived_task_triage_state WHERE task_id='retained-task'`,
					"1",
				},
				{
					`SELECT origin_kind || ':' || run_kind FROM archived_task_runs WHERE id='retained-run'`,
					"daemon:worker",
				},
				{
					`SELECT CAST(last_sequence AS TEXT) FROM notification_cursors WHERE subject_id='retained-task'`,
					"12",
				},
				{
					`SELECT summary_json FROM archived_task_designation_rollups ` +
						`WHERE designation_group_id='retained-group'`,
					`{"completed":1}`,
				},
				{`SELECT version || ':' || checksum FROM extensions WHERE name='retained-gateway'`, "1.0.0:checksum"},
			} {
				var got string
				if err := upgraded.db.QueryRowContext(ctx, retained.query).Scan(&got); err != nil {
					t.Fatal(err)
				}
				if got != retained.want {
					t.Fatalf("retained state = %q, want %q", got, retained.want)
				}
			}
			var wakeCount, retiredTables, retiredResources, retiredCredentials int
			if err := upgraded.db.QueryRowContext(
				ctx,
				`SELECT COUNT(*) FROM archived_task_runs WHERE id='retired-wake'`,
			).Scan(&wakeCount); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND
			 (name GLOB 'network_*' OR name GLOB 'bridge_*' OR name IN ('notification_presets','notification_delivery_permits',
			 'notification_preset_enablement','task_network_coordination','workspace_network_coordination','task_profile_channels','task_profile_peers'))`).Scan(&retiredTables); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM resource_records WHERE kind='bridge.instance'`).
				Scan(&retiredResources); err != nil {
				t.Fatal(err)
			}
			if retiredResources != 0 {
				t.Fatalf("retired resource count = %d, want zero", retiredResources)
			}
			if err := upgraded.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM vault_secrets WHERE ref GLOB 'vault:bridges/*' OR ref GLOB 'vault:sandbox/*'`).
				Scan(&retiredCredentials); err != nil {
				t.Fatal(err)
			}
			if retiredCredentials != 0 {
				t.Fatalf("retired credential count = %d, want zero", retiredCredentials)
			}
			if wakeCount != 0 || retiredTables != 0 {
				t.Fatalf("retired wake/table counts = %d/%d, want zero", wakeCount, retiredTables)
			}
			assertTableExcludesColumns(t, upgraded.db, "sessions", []string{"network_spec_json", "sandbox_id"})
			assertTableExcludesColumns(t, upgraded.db, "extensions",
				[]string{"gateway_requirement_digest", "gateway_confirmed_by", "gateway_confirmed_at"},
			)
			assertTableExcludesColumns(
				t,
				upgraded.db,
				"archived_task_runs",
				[]string{"network_mode", "network_wake_id", "claimed_peer_id"},
			)
			var violations int
			if err := upgraded.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_foreign_key_check`).
				Scan(&violations); err != nil {
				t.Fatal(err)
			}
			if violations != 0 {
				t.Fatalf("foreign-key violations = %d, want zero", violations)
			}
			status, err := store.Status(ctx, upgraded.db, MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// Invariant: attachment migration preserves every installed package and its global/all-profile reach.
// Owner: global database upgrade. Canonical suite: reopen/preservation tests.
func TestGlobalDBExtensionInstallationBackfillMigration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should backfill global extension installations without changing package or enablement state",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00114_schema.sql"))
			if err != nil {
				t.Fatal(err)
			}
			const installedAt = "2026-09-01T00:00:00Z"
			for _, name := range []string{"first", "second"} {
				if _, err := prior.ExecContext(ctx, `INSERT INTO extensions
   (name, version, source, manifest_path, installed_at, checksum) VALUES (?, '1.0.0', 'user', '/fixture/extension.toml', ?, 'digest')`, name, installedAt); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := prior.ExecContext(ctx, `INSERT INTO extension_profile_enablement
   (extension_name, profile_id, enabled) VALUES ('second', ?, 0)`, store.DefaultProfileID); err != nil {
				t.Fatal(err)
			}
			if err := prior.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				upgraded, err := openGlobalMigrationUpgrade(t, path)
				if err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"first", "second"} {
					var profile, workspace, createdAt, version, checksum string
					if err := upgraded.db.QueryRowContext(ctx, `SELECT i.profile_id, i.workspace_id, i.created_at, e.version, e.checksum
     FROM extension_installations i JOIN extensions e ON e.name = i.extension_name WHERE e.name = ?`, name).
						Scan(&profile, &workspace, &createdAt, &version, &checksum); err != nil {
						t.Fatal(err)
					}
					if profile != "" || workspace != "" || createdAt != installedAt || version != "1.0.0" ||
						checksum != "digest" {
						t.Fatalf("migrated %s = %q %q %q %q %q", name, profile, workspace, createdAt, version, checksum)
					}
				}
				var count, disabled int
				if err := upgraded.db.QueryRowContext(ctx, `SELECT count(*) FROM extension_installations`).
					Scan(&count); err != nil {
					t.Fatal(err)
				}
				if err := upgraded.db.QueryRowContext(ctx, `SELECT enabled FROM extension_profile_enablement WHERE extension_name = 'second'`).
					Scan(&disabled); err != nil {
					t.Fatal(err)
				}
				if count != 2 || disabled != 0 {
					t.Fatalf("count/disabled = %d/%d", count, disabled)
				}
				status, err := store.Status(ctx, upgraded.db, MigrationStream())
				if err != nil {
					t.Fatal(err)
				}
				assertCompleteMigrationStream(t, status, MigrationStream())
				if err := upgraded.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		},
	)
}

func TestGlobalDBHistoricalTokenTotalsMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should migrate historical token totals without inventing cache reports", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00110_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('ws-cache','/cache','cache','2026-09-11T00:00:00Z','2026-09-11T00:00:00Z')`,
			`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at) SELECT 'sess-cache',id,'coder','ws-cache','stopped','2026-09-11T00:00:00Z','2026-09-11T00:00:00Z' FROM profiles LIMIT 1`,
			`INSERT INTO token_stats(id,session_id,agent_name,input_tokens,output_tokens,total_tokens,turn_count,updated_at) VALUES ('tok-cache','sess-cache','coder',10,2,12,1,'2026-09-11T00:00:00Z')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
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
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		rows, err := upgraded.ListTokenStats(ctx, TokenStatsQuery{SessionID: "sess-cache"})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].CacheReadTokens != nil || rows[0].CacheWriteTokens != nil ||
			rows[0].InputTokens == nil ||
			*rows[0].InputTokens != 10 ||
			rows[0].TotalTokens == nil ||
			*rows[0].TotalTokens != 12 ||
			rows[0].TurnCount != 1 {
			t.Fatalf("historical stats = %#v", rows)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		var count int
		if err := upgraded.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('token_usage_daily') WHERE name IN ('cache_read_tokens','cache_write_tokens')`).
			Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatal("daily rollup unexpectedly changed")
		}
	})
}

func TestGlobalDBStopEscalation00102Migration(t *testing.T) {
	t.Parallel()
	assertStopEscalationMigration(t, "00102_schema.sql")
}

func TestGlobalDBStopEscalation00103Migration(t *testing.T) {
	t.Parallel()
	assertStopEscalationMigration(t, "00103_schema.sql")
}

func TestGlobalDBStopEscalation00104Migration(t *testing.T) {
	t.Parallel()
	assertStopEscalationMigration(t, "00104_schema.sql")
}

func TestGlobalDBStopEscalation00105Migration(t *testing.T) {
	t.Parallel()
	assertStopEscalationMigration(t, "00105_schema.sql")
}

func TestGlobalDBLoopConfigEnvironmentMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve loop config rows while adding environment storage", func(t *testing.T) {
		t.Parallel()

		// Invariant: migration 00068 preserves prior loop config rows, initializes the
		// new environment column empty, and persists it across reopen.
		// Owning layer: GlobalDB migration stream. Canonical suite: global_db_test.go.
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00068_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prior global migration prefix error = %v", err)
		}
		prefixClosed := false
		t.Cleanup(func() {
			if !prefixClosed {
				if closeErr := prefixDB.Close(); closeErr != nil {
					t.Errorf("Close(prior prefix cleanup) error = %v", closeErr)
				}
			}
		})
		ctx := globalMigrationTestContext(t)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, name, created_at, updated_at
		) VALUES ('ws-loop-environment', '/ws-loop-environment', 'Loop Env', '2026-10-01T00:00:00Z', '2026-10-01T00:00:00Z')`); err != nil {
			t.Fatalf("seed prior workspace error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_config (
			workspace_id, loop_name, human_gate_enabled, enabled_checks_json, iteration_cap
		) VALUES ('ws-loop-environment', 'delivery', 0, '{}', 7)`); err != nil {
			t.Fatalf("seed prior loop config error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("Close(prior prefix) error = %v", err)
		}
		prefixClosed = true

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(upgrade) error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if !upgradedClosed {
				if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
					t.Errorf("Close(upgraded cleanup) error = %v", closeErr)
				}
			}
		})
		preserved, err := upgraded.GetLoopConfig(ctx, "ws-loop-environment", store.DefaultProfileID, "delivery")
		if err != nil {
			t.Fatalf("GetLoopConfig(preserved) error = %v", err)
		}
		if preserved.IterationCap == nil || *preserved.IterationCap != 7 || preserved.Environment != nil {
			t.Fatalf("preserved loop config = %#v, want iteration cap 7 and no environment", preserved)
		}
		environment := dsl.EnvironmentSpec{Mode: dsl.EnvironmentPerRun}
		if err := upgraded.UpsertLoopConfig(
			ctx, "ws-loop-environment", store.DefaultProfileID, "delivery", looppkg.LoopConfig{
				Environment: &environment,
			},
		); err != nil {
			t.Fatalf("UpsertLoopConfig(environment) error = %v", err)
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}
		upgradedClosed = true

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened cleanup) error = %v", closeErr)
			}
		})
		stored, err := reopened.GetLoopConfig(ctx, "ws-loop-environment", store.DefaultProfileID, "delivery")
		if err != nil {
			t.Fatalf("GetLoopConfig(reopened) error = %v", err)
		}
		if stored.Environment == nil || *stored.Environment != environment {
			t.Fatalf("Environment(after reopen) = %#v, want %#v", stored.Environment, environment)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBDestructiveCutHistoricalReplay(t *testing.T) {
	t.Parallel()

	t.Run("Should apply destructive cuts once and remove pre-lineage loop history", func(t *testing.T) {
		t.Parallel()
		// This case owns the full historical replay, not just reopen behavior.
		// Each phase takes a fresh five-minute operation budget after slot acquisition.

		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		createHistoricalGlobalSchemaFixture(ctx, t, path)

		first, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first post-cut) error = %v", err)
		}
		firstClosed := false
		t.Cleanup(func() {
			if firstClosed {
				return
			}
			if err := first.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(first post-cut cleanup) error = %v", err)
			}
		})
		// The upgrade above may wait for a shared upgrade slot; give the post-upgrade
		// phase its own budget so that queueing time cannot exhaust it.
		ctx = globalMigrationTestContext(t)
		assertPostCutHistoricalGlobalSchemaFixture(t, first)
		firstStatus, err := store.Status(ctx, first.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(first post-cut) error = %v", err)
		}
		assertCompleteMigrationStream(t, firstStatus, MigrationStream())
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first post-cut) error = %v", err)
		}
		firstClosed = true

		second, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second post-cut) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(second post-cut) error = %v", err)
			}
		})
		assertPostCutHistoricalGlobalSchemaFixture(t, second)
		secondStatus, err := store.Status(ctx, second.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(second post-cut) error = %v", err)
		}
		if secondStatus != firstStatus {
			t.Fatalf("Status(second post-cut) = %#v, want unchanged %#v", secondStatus, firstStatus)
		}
	})
}

func TestGlobalDBPhase0HomeWorkspaceMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should re-home synthetic workspace data without cascade loss", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		homeDir := t.TempDir()
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00085_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open migration 00084 fixture error = %v", err)
		}
		prefixClosed := false
		t.Cleanup(func() {
			if prefixClosed {
				return
			}
			if closeErr := prefixDB.Close(); closeErr != nil {
				t.Errorf("Close(phase0 fixture cleanup) error = %v", closeErr)
			}
		})
		ctx := globalMigrationTestContext(t)
		seedPhase0HomeWorkspaceFixture(ctx, t, prefixDB, homeDir)
		if err := prepareOperatorHomeMigrationContext(ctx, prefixDB, homeDir); err != nil {
			t.Fatalf("prepare phase0 migration context error = %v", err)
		}
		if err := applyGlobalMigrationPrefix(
			t,
			prefixDB,
			globalMigrationPrefixBefore(t, "00086_schema.sql"),
		); err != nil {
			t.Fatalf("apply migration through 00085 error = %v", err)
		}
		assertPhase0HomeWorkspaceDisposition(ctx, t, prefixDB)
		assertPhase0RebuiltGuards(ctx, t, prefixDB)
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("Close(phase0 fixture) error = %v", err)
		}
		prefixClosed = true

		reopened, err := sql.Open(sqliteDriverName, path)
		if err != nil {
			t.Fatalf("sql.Open(phase0 reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(); closeErr != nil {
				t.Errorf("Close(phase0 reopen) error = %v", closeErr)
			}
		})
		assertPhase0HomeWorkspaceDisposition(ctx, t, reopened)
		healthRepo := &HeartbeatRepo{repoBase: newRepoBase(reopened, reopened, nil, new(atomic.Int32))}
		health, err := healthRepo.GetSessionHealth(ctx, "home-session")
		if err != nil {
			t.Fatalf("GetSessionHealth(migrated Global session) error = %v", err)
		}
		if health.SessionID != "home-session" || health.WorkspaceID != "" || health.AgentName != "default" {
			t.Fatalf("migrated session health = %#v, want the preserved Global owner", health)
		}
		recovery, err := healthRepo.ListSessionHealthRecoveryInputs(ctx, 0)
		if err != nil {
			t.Fatalf("ListSessionHealthRecoveryInputs(migrated Global session) error = %v", err)
		}
		if len(recovery) != 1 || recovery[0].SessionID != health.SessionID || recovery[0].WorkspaceID != "" {
			t.Fatalf("recovery inputs = %#v, want the migrated Global session", recovery)
		}
		health.UpdatedAt = health.UpdatedAt.Add(time.Minute)
		if _, err := healthRepo.UpsertSessionHealth(ctx, health); err != nil {
			t.Fatalf("UpsertSessionHealth(migrated Global session) error = %v", err)
		}
		updated, err := healthRepo.GetSessionHealth(ctx, health.SessionID)
		if err != nil {
			t.Fatalf("GetSessionHealth(updated Global session) error = %v", err)
		}
		if updated.WorkspaceID != "" || !updated.UpdatedAt.Equal(health.UpdatedAt) {
			t.Fatalf("updated health = %#v, want preserved ownership and the new timestamp", updated)
		}
	})

	t.Run("Should abort atomically when the home workspace owns a worktree", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		homeDir := t.TempDir()
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00085_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open migration 00084 worktree fixture error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES ('home-workspace', ?, '[]', 'home', ?, ?)`, homeDir, phase0FixtureTime, phase0FixtureTime); err != nil {
			t.Fatalf("seed home workspace error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO worktrees (
			id, workspace_id, name, branch, path, state, origin, setup_state, created_at, updated_at
		) VALUES (
			'home-worktree', 'home-workspace', 'home', 'main', ?, 'ready', 'manual', 'none', ?, ?
		)`, filepath.Join(homeDir, "worktree"), phase0FixtureTime, phase0FixtureTime); err != nil {
			t.Fatalf("seed home worktree error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("Close(worktree fixture) error = %v", err)
		}

		_, err = openGlobalMigrationUpgradeWithOptions(t, path, WithOperatorHomeDir(homeDir))
		if err == nil || !strings.Contains(err.Error(), "worktrees") {
			t.Fatalf("OpenGlobalDB(worktree fixture) error = %v, want worktrees assertion", err)
		}
		ctx = globalMigrationTestContext(t)

		inspection, err := sql.Open(sqliteDriverName, path)
		if err != nil {
			t.Fatalf("sql.Open(worktree inspection) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := inspection.Close(); closeErr != nil {
				t.Errorf("Close(worktree inspection) error = %v", closeErr)
			}
		})
		assertSQLInt64(ctx, t, inspection, `SELECT COUNT(*) FROM workspaces WHERE id = 'home-workspace'`, 1)
		assertSQLInt64(ctx, t, inspection, `SELECT COUNT(*) FROM worktrees WHERE id = 'home-worktree'`, 1)
		status, err := store.Status(ctx, inspection, MigrationStream())
		if err != nil {
			t.Fatalf("Status(worktree assertion) error = %v", err)
		}
		if status.Version != 84 {
			t.Fatalf("Status(worktree assertion).Version = %d, want 84", status.Version)
		}
	})
}

func TestGlobalDBTerminalRunCommandMigrationPreservesRowsAcrossReopen(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve loop executions and terminal-command guards across migration reopen", func(t *testing.T) {
		t.Parallel()

		// Invariant: upgrading from pre-00042 preserves workspace state, keeps
		// loop_execution_terminal_commands rows across reopen, and enforces the
		// terminal-command guards on loop_executions, loop_runs, and workspace deletion.
		// Owning layer: GlobalDB migration stream. Canonical suite: global_db_test.go.
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00042_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prior global migration prefix error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES (
			'workspace-terminal-migration', '/tmp/workspace-terminal-migration', '[]',
			'workspace-terminal-migration', '2026-08-02T11:59:00Z', '2026-08-02T11:59:00Z'
		)`); err != nil {
			t.Fatalf("seed prior terminal migration workspace error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("Close(prior prefix) error = %v", err)
		}

		first, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first migration upgrade) error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		if _, err := first.db.ExecContext(ctx, `INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json
		) VALUES (
			'loop-terminal-migration', ?, 'workspace-terminal-migration',
			'terminal-migration', 'running', '2026-08-02T12:00:00Z', '{}'
		)`, store.DefaultProfileID); err != nil {
			t.Fatalf("insert loop run after upgrade error = %v", err)
		}
		gen := int64(1)
		itemIdx := int64(0)
		nodeID := "worker"
		seedLoopExecutionForTest(ctx, t, first, &execution.Execution{
			ID:          "exec-terminal-migration",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "workspace-terminal-migration",
			LoopRunID:   "loop-terminal-migration",
			Kind:        execution.KindWorker,
			Generation:  &gen,
			NodeID:      &nodeID,
			ItemIndex:   &itemIdx,
			Attempt:     1,
			Status:      execution.StatusQueued,
			QueuedAt:    time.Date(2026, 8, 2, 12, 1, 0, 0, time.UTC),
		})
		commandAt := "2026-08-02T12:02:00Z"
		if _, err := first.db.ExecContext(ctx, `INSERT INTO loop_execution_terminal_commands (
			command_id, execution_id, loop_run_id, workspace_id, kind, phase,
			source_status, source_session_id, source_claim_token_hash,
			intent_json, actor_json, command_at, admitted_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"terminal-command-migration",
			"exec-terminal-migration",
			"loop-terminal-migration",
			"workspace-terminal-migration",
			"needs_attention",
			"admitted",
			"queued",
			"",
			"",
			`{"version":2,"event_ids":["evt-terminal-migration"],`+
				`"diagnostic":"migration fixture","stop_required":false}`,
			`{"actor":{"kind":"daemon","ref":"migration"},"origin":{"kind":"daemon","ref":"migration"}}`,
			commandAt,
			commandAt,
			commandAt,
		); err != nil {
			t.Fatalf("insert migrated terminal command error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first migration upgrade) error = %v", err)
		}

		second, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen migration upgrade) error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := second.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened migration upgrade) error = %v", err)
			}
		})
		exec, err := second.GetExecution(ctx, "exec-terminal-migration")
		if err != nil {
			t.Fatalf("GetExecution(after migration reopen) error = %v", err)
		}
		if exec.Status != execution.StatusQueued {
			t.Fatalf("migrated execution status = %q, want queued", exec.Status)
		}
		if exec.WorkspaceID != "workspace-terminal-migration" {
			t.Fatalf("migrated execution workspace = %q, want workspace-terminal-migration", exec.WorkspaceID)
		}
		var commandCount int
		if err := second.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM loop_execution_terminal_commands WHERE execution_id = ?`,
			exec.ID,
		).Scan(&commandCount); err != nil {
			t.Fatalf("count terminal commands after reopen error = %v", err)
		}
		if commandCount != 1 {
			t.Fatalf("terminal command count after reopen = %d, want 1", commandCount)
		}
		if _, err := second.db.ExecContext(
			ctx,
			`UPDATE loop_executions SET status = 'claimed' WHERE id = ?`,
			exec.ID,
		); err == nil || !strings.Contains(err.Error(), terminalCommandGuardMessage) {
			t.Fatalf("guarded loop-execution update error = %v, want terminal command guard", err)
		}
		if _, err := second.db.ExecContext(
			ctx,
			`DELETE FROM loop_executions WHERE id = ?`,
			exec.ID,
		); err == nil || !strings.Contains(err.Error(), terminalCommandGuardMessage) {
			t.Fatalf("guarded loop-execution delete error = %v, want terminal command guard", err)
		}
		if _, err := second.db.ExecContext(
			ctx,
			`DELETE FROM loop_runs WHERE id = ?`,
			"loop-terminal-migration",
		); err == nil || !strings.Contains(err.Error(), terminalCommandGuardMessage) {
			t.Fatalf("guarded loop-run delete error = %v, want terminal command guard", err)
		}
		if err := second.DeleteWorkspace(ctx, "workspace-terminal-migration"); !errors.Is(
			err,
			execution.ErrTerminalCommandInProgress,
		) {
			t.Fatalf(
				"DeleteWorkspace(guarded) error = %v, want %v",
				err,
				execution.ErrTerminalCommandInProgress,
			)
		}
	})
}

// Invariant: upgrading from 00211 creates the tombstone table and preserves existing extension rows.
// Owner: global SQLite migration (UT-010). Fresh and reopen columns are asserted by the extension schema test above.
func TestGlobalDBBuiltinTombstoneMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should add the tombstone table on upgrade without losing extension rows", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path,
			globalMigrationPrefixBefore(t, "00212_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := store.FormatTimestamp(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC))
		_, seedErr := prior.ExecContext(ctx, `INSERT INTO extensions
			(name, version, source, manifest_path, installed_at, checksum)
			VALUES ('spec-cycle', '0.1.0', 'bundled', '/ext/spec-cycle/extension.toml', ?, 'sha256:spec-cycle')`, now)
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(
			seedErr,
			bindTelemetryDestination(ctx, prior, telemetry.DB()),
			telemetry.Close(ctx),
			prior.Close(),
		); err != nil {
			t.Fatal(err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		ctx = globalMigrationTestContext(t)
		assertTableColumns(t, upgraded.db, "extension_builtin_tombstones", []string{"name", "removed_at", "removed_by"})
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(after upgrade) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen after tombstone migration) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened) error = %v", err)
			}
		})
		var extensions, tombstones int
		if err := reopened.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM extensions WHERE name = 'spec-cycle'`).Scan(&extensions); err != nil {
			t.Fatalf("count extensions error = %v", err)
		}
		if err := reopened.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM extension_builtin_tombstones`).Scan(&tombstones); err != nil {
			t.Fatalf("count tombstones error = %v", err)
		}
		if extensions != 1 || tombstones != 0 {
			t.Fatalf("after reopen extensions = %d, tombstones = %d; want 1 and 0", extensions, tombstones)
		}
	})
}

// Invariants IT-001/003/008: retirement preserves active state, removes derived memory
// and legacy internal sessions, and keeps all nine session FK sites consistent.
// Owner: global SQLite upgrade. Canonical suite: global DB retirement/preservation.
func TestGlobalDBMemoryRetirementMigration(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct {
		name   string
		memory bool
	}{
		{"Should retire populated memory state and legacy sessions while preserving active state", true},
		{"Should upgrade databases without a memory stream without changing kept schema", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prior, err := openGlobalMigrationPrefixDatabase(
				t,
				path,
				globalMigrationPrefixBefore(t, "00130_retire_memory.sql"),
			)
			if err != nil {
				t.Fatal(err)
			}
			seedMemoryRetirementKeptState(t, prior)
			if fixture.memory {
				fixtureSQL, err := os.ReadFile("testdata/retired_memory_v3.sql")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := prior.ExecContext(ctx, string(fixtureSQL)); err != nil {
					t.Fatal(err)
				}
				seedMemoryRetirementStream(t, prior)
			}
			keptQueries := []string{
				`SELECT * FROM sessions WHERE id IN ('kept-user','kept-title','kept-reviewer') ORDER BY id`,
				`SELECT * FROM tasks WHERE id='kept-task'`,
				`SELECT * FROM loop_runs WHERE id='kept-loop'`,
				`SELECT * FROM agent_soul_revisions WHERE id='kept-soul'`,
				`SELECT * FROM automation_triggers WHERE id='kept-trigger'`,
				`SELECT type,name,tbl_name,sql FROM sqlite_master WHERE name NOT GLOB 'memory_*' AND tbl_name NOT GLOB 'memory_*' AND name <> 'goose_db_version_memory' ORDER BY name`,
			}
			before := make([]string, len(keptQueries))
			for i, query := range keptQueries {
				before[i] = memoryRetirementRows(t, prior, query)
			}
			if err := prior.Close(); err != nil {
				t.Fatal(err)
			}
			retirement := globalMigrationPrefixThrough(t, "00130_retire_memory.sql")
			for range 2 {
				upgraded, err := openGlobalMigrationPrefixDatabase(t, path, retirement)
				if err != nil {
					t.Fatal(err)
				}
				for i, query := range keptQueries {
					if got := memoryRetirementRows(t, upgraded, query); got != before[i] {
						t.Fatalf("kept state changed for %s", query)
					}
				}
				for _, query := range []string{
					`SELECT count(*) FROM sqlite_master WHERE name GLOB 'memory_*' OR name = 'goose_db_version_memory'`,
					`SELECT count(*) FROM sessions WHERE session_type='dream' OR spawn_role IN ('memory-extractor','checkpoint-summary')`,
					`SELECT count(*) FROM sessions WHERE parent_session_id='kept-user' AND id NOT IN ('kept-title','kept-reviewer')`,
					`SELECT count(*) FROM pragma_foreign_key_check`,
				} {
					var count int
					if err := upgraded.QueryRowContext(ctx, query).Scan(&count); err != nil {
						t.Fatal(err)
					}
					if count != 0 {
						t.Fatalf("%s = %d, want zero", query, count)
					}
				}
				for _, eventID := range []string{"retired-wake", "retired-checkpoint-wake"} {
					var eventSession sql.NullString
					if err := upgraded.QueryRowContext(ctx, `SELECT session_id FROM agent_heartbeat_wake_events WHERE id=?`, eventID).
						Scan(&eventSession); err != nil {
						t.Fatal(err)
					}
					if eventSession.Valid {
						t.Fatalf("heartbeat audit %s retains deleted session %q", eventID, eventSession.String)
					}
				}
				status, err := store.Status(ctx, upgraded, retirement)
				if err != nil {
					t.Fatal(err)
				}
				assertCompleteMigrationStream(t, status, retirement)
				if err := upgraded.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestUserScopeMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should reopen a home workspace upgrade after telemetry relocation", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		path := filepath.Join(home, GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00151_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('legacy',?,'home','2026-01-01','2026-01-01')`,
			home,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO event_summaries(seq,id,profile_id,workspace_id,type,timestamp) VALUES(123,'legacy-event',?,'legacy','settings.changed','2026-01-01T00:00:00Z')`,
			store.DefaultProfileID,
		); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatalf("open legacy home upgrade: %v", err)
			}
			rows, err := upgraded.ListEventSummaries(t.Context(), store.EventSummaryQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, AfterSequence: 122,
			})
			closeErr := upgraded.Close(context.Background())
			if err != nil || closeErr != nil {
				t.Fatalf("read upgraded summaries: %v; close: %v", err, closeErr)
			}
			if len(rows) != 1 || rows[0].ID != "legacy-event" || rows[0].Sequence != 123 || rows[0].WorkspaceID != "" {
				t.Fatalf("legacy home summaries changed: %#v", rows)
			}
		}
	})
	t.Run("Should preserve profiles collisions aliases and registration until verification", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		path := filepath.Join(home, GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00151_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		statements := []string{
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('legacy',?, 'user','2026-01-01','2026-01-01')`,
			`INSERT INTO loop_config(workspace_id,profile_id,loop_name,iteration_cap) VALUES ('legacy','','shared',5),('','','shared',3)`,
			`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at) SELECT 's',id,'general','legacy','idle','2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO session_health(session_id,workspace_id,agent_name,state,health,active_prompt,attachable,eligible_for_wake,updated_at) VALUES ('s','legacy','general','idle','healthy',0,1,1,'2026-01-01')`,
			`INSERT INTO cmd_palette_usage SELECT 'legacy',id,'cmd',2,2,10,10 FROM profiles WHERE name='default' UNION ALL SELECT '',id,'cmd',3,3,20,20 FROM profiles WHERE name='default'`,
			`INSERT INTO profiles(id,name,color,icon,created_at) VALUES ('22222222222222222222222222','second','blue','user','2026-01-01T00:00:00Z')`,
			`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at) VALUES ('s2','22222222222222222222222222','general','legacy','idle','2026-01-01','2026-01-01')`,
			`INSERT INTO session_folders(id,profile_id,workspace_id,name,position,created_at,updated_at) SELECT 'folder',id,'legacy','Folder',0,'2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO session_placements(session_id,profile_id,workspace_id,folder_id,position,updated_at) SELECT 's',id,'legacy','folder',0,'2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO tasks(id,profile_id,scope,workspace_id,title,status,created_by_kind,created_by_ref,origin_kind,origin_ref,created_at,updated_at) SELECT 'task',id,'workspace','legacy','Migrate','ready','daemon','test','daemon','test','2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO task_runs(id,task_id,workspace_id,status,attempt,origin_kind,origin_ref,queued_at) VALUES ('run','task','legacy','running',1,'daemon','test','2026-01-01')`,
			`INSERT INTO task_run_terminal_commands(command_id,run_id,task_id,workspace_id,kind,phase,source_status,source_session_id,source_claim_token_hash,intent_json,actor_json,command_at,admitted_at,updated_at) VALUES ('command','run','task','legacy','completed','admitted','running','s','hash','{}','{}','2026-01-01','2026-01-01','2026-01-01')`,
			`INSERT INTO automation_jobs(id,profile_id,scope,workspace_id,name,agent_name,prompt,retry,fire_limit,created_at,updated_at) SELECT 'incoming',id,'workspace','legacy','collision','general','run','{}','{}','2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,retry,fire_limit,created_at,updated_at) SELECT 'existing',id,'global','collision','general','run','{}','{}','2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO automation_runs(id,job_id,status,workspace_id,attribution) VALUES ('legacy-run','incoming','completed','legacy','derived'),('user-run',NULL,'completed','','recorded'),('unknown-run',NULL,'completed',NULL,'unknown')`,
			`UPDATE sessions SET effective_workspace_access='unrestricted' WHERE id='s'`,
			`UPDATE tasks SET grant_ceiling='unrestricted' WHERE id='task'`,
			`UPDATE automation_jobs SET grant_ceiling='unrestricted' WHERE id='incoming'`,
			`INSERT INTO automation_triggers(id,profile_id,scope,workspace_id,name,agent_name,prompt,event,retry,fire_limit,created_at,updated_at,grant_ceiling) SELECT 'trigger',id,'workspace','legacy','Trigger','general','run','session.created','{}','{}','2026-01-01','2026-01-01','unrestricted' FROM profiles WHERE name='default'`,
			`INSERT INTO loop_runs(id,profile_id,workspace_id,loop_name,status,last_progress_at,inputs_json,grant_ceiling) SELECT 'loop-run',id,'legacy','shared','done','2026-01-01','{}','unrestricted' FROM profiles WHERE name='default'`,
			`INSERT INTO extension_inputs(extension,workspace_id,input_id,type,value_json,updated_at) VALUES ('example','legacy','input','string','"preserved"','2026-01-01')`,
			`INSERT INTO token_usage_daily(day,profile_id,workspace_id,agent_name,total_tokens,total_cost,updated_at) SELECT '2026-01-01',id,'legacy','general',7,2,'2026-01-01' FROM profiles WHERE name='default' UNION ALL SELECT '2026-01-01',id,'','general',3,1,'2026-01-01' FROM profiles WHERE name='default'`,
			`INSERT INTO notification_cursors(scope_kind,profile_id,workspace_id,consumer_id,stream_name,last_sequence,updated_at) SELECT 'workspace',id,'legacy','consumer','events',9,'2026-01-01' FROM profiles WHERE name='default' UNION ALL SELECT 'global',id,'','consumer','events',4,'2026-01-01' FROM profiles WHERE name='default'`,
		}
		for i, query := range statements {
			var args []any
			if i == 0 {
				args = []any{home}
			}
			if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO profiles(id,name,color,icon,created_at) VALUES ('33333333333333333333333333','journal-only','blue','user','2026-01-01T00:00:00Z')`,
		); err != nil {
			t.Fatal(err)
		}
		journal, err := workspacedb.Open(
			t.Context(),
			workspacedb.Options{HomeDir: home, WorkspaceID: "legacy", WorkspaceRoot: home},
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := journal.DB().
			ExecContext(t.Context(), `INSERT INTO terminal_recordings(id,terminal_id,profile_id,digest,path,started_at,bytes,expires_at) VALUES ('recording','terminal','33333333333333333333333333','digest','/fixture',1,0,2)`); err != nil {
			t.Fatal(err)
		}
		if err := journal.Close(t.Context()); err != nil {
			t.Fatal(err)
		}

		if err := prepareUserScopeMigrationContext(t.Context(), db, home, ""); err != nil {
			t.Fatal(err)
		}
		if err := applyGlobalMigrationPrefix(
			t,
			db,
			globalMigrationPrefixThrough(t, "00152_user_scope_data.sql"),
		); err != nil {
			t.Fatal(err)
		}
		g := &GlobalDB{db: db, readDB: db}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		var workspace string
		if err := db.QueryRowContext(t.Context(), "SELECT workspace_id FROM session_health WHERE session_id='s'").
			Scan(&workspace); err != nil ||
			workspace != "" {
			t.Fatalf("workspace=%q err=%v", workspace, err)
		}
		var uses int
		if err := db.QueryRowContext(t.Context(), "SELECT use_count FROM cmd_palette_usage WHERE workspace_id=''").
			Scan(&uses); err != nil ||
			uses != 5 {
			t.Fatalf("uses=%d err=%v", uses, err)
		}
		var name string
		if err := db.QueryRowContext(t.Context(), "SELECT name FROM workspaces WHERE id='legacy'").
			Scan(&name); err != nil ||
			name != "user-project" {
			t.Fatalf("name=%q err=%v", name, err)
		}
		var iterationCap int
		if err := db.QueryRowContext(t.Context(), "SELECT iteration_cap FROM loop_config WHERE workspace_id='' AND profile_id<>'' ORDER BY profile_id LIMIT 1").
			Scan(&iterationCap); err != nil ||
			iterationCap != 3 {
			t.Fatalf("cap=%d err=%v", iterationCap, err)
		}
		for _, check := range []struct {
			query string
			want  int
		}{
			{"SELECT count(*) FROM loop_config WHERE workspace_id='' AND iteration_cap=3", 3},
			{"SELECT count(*) FROM session_placements WHERE workspace_id='' AND folder_id='folder'", 1},
			{"SELECT count(*) FROM tasks WHERE workspace_id IS NULL AND scope='global'", 1},
			{"SELECT count(*) FROM task_runs WHERE workspace_id IS NULL", 1},
			{"SELECT count(*) FROM task_run_terminal_commands WHERE workspace_id=''", 1},
			{"SELECT count(*) FROM sessions WHERE id='s' AND workspace_id='' AND effective_workspace_access='unrestricted'", 1},
			{"SELECT count(*) FROM sessions WHERE id='s2' AND workspace_id='' AND effective_workspace_access=''", 1},
			{"SELECT count(*) FROM tasks WHERE id='task' AND workspace_id IS NULL AND grant_ceiling='unrestricted'", 1},
			{"SELECT count(*) FROM automation_jobs WHERE id='incoming' AND workspace_id IS NULL AND grant_ceiling='unrestricted'", 1},
			{"SELECT count(*) FROM automation_triggers WHERE id='trigger' AND workspace_id IS NULL AND grant_ceiling='unrestricted'", 1},
			{"SELECT count(*) FROM loop_runs WHERE id='loop-run' AND workspace_id='' AND grant_ceiling='unrestricted'", 1},
			{"SELECT count(*) FROM automation_runs WHERE id='legacy-run' AND workspace_id='' AND attribution='derived'", 1},
			{"SELECT count(*) FROM automation_runs WHERE id='user-run' AND workspace_id='' AND attribution='recorded'", 1},
			{"SELECT count(*) FROM automation_runs WHERE id='unknown-run' AND workspace_id IS NULL AND attribution='unknown'", 1},
			{"SELECT count(*) FROM automation_jobs WHERE name='collision (migrated)' AND scope='global'", 1},
			{"SELECT count(*) FROM user_scope_migration_archive WHERE table_name='extension_inputs' AND json_extract(row_json,'$.value_json')='\"preserved\"'", 1},
			{"SELECT total_tokens FROM token_usage_daily WHERE workspace_id=''", 10},
			{"SELECT last_sequence FROM notification_cursors WHERE workspace_id=''", 9},
		} {
			var got int
			if err := db.QueryRowContext(t.Context(), check.query).Scan(&got); err != nil || got != check.want {
				t.Fatalf("%s = %d want %d err=%v", check.query, got, check.want, err)
			}
		}
		if _, err := db.ExecContext(t.Context(), "UPDATE task_runs SET status='completed' WHERE id='run'"); err == nil {
			t.Fatal("terminal command guard was not restored")
		}

		if err := g.CompleteUserScopeMigration(t.Context(), "legacy"); err == nil {
			t.Fatal("removed before verification")
		}
		for _, kind := range []string{"journal", "layout"} {
			if err := g.MarkUserScopeStoreVerified(t.Context(), "legacy", kind); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.ExecContext(
			t.Context(),
			"CREATE TABLE unexpected_reference(workspace_id TEXT); INSERT INTO unexpected_reference VALUES ('legacy')",
		); err != nil {
			t.Fatal(err)
		}
		if err := g.CompleteUserScopeMigration(
			t.Context(),
			"legacy",
		); err == nil ||
			!strings.Contains(err.Error(), "unexpected_reference") {
			t.Fatalf("unknown reference error=%v", err)
		}
		if _, err := db.ExecContext(t.Context(), "DELETE FROM unexpected_reference"); err != nil {
			t.Fatal(err)
		}
		if err := g.CompleteUserScopeMigration(t.Context(), "legacy"); err != nil {
			t.Fatal(err)
		}
		var remaining int
		if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM workspaces WHERE id='legacy'").
			Scan(&remaining); err != nil ||
			remaining != 0 {
			t.Fatalf("remaining=%d err=%v", remaining, err)
		}
	})
	t.Run("Should remove project consent only for a completed move to User scope", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00277_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		approval := store.ProjectApproval{
			Kind: "hook", Source: ".compozy/config.toml", Name: "review", Digest: "original",
			ApprovedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		seed := func(disposition string) string {
			t.Helper()
			root := t.TempDir()
			id := registerPrefixWorkspace(t, prior, disposition, root)
			insertPrefixRow(t, prior, "user_scope_migrations", map[string]any{
				"source_workspace_id": id, "source_root": root, "disposition": disposition,
				"profile_ids": "[]", "sql_done_at": store.FormatTimestamp(approval.ApprovedAt),
				"journal_state": "verified", "layout_state": "verified",
			})
			return id
		}
		moved, kept := seed("migrate"), seed("keep_project")
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, prior, path), prior.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeGlobalDBForTest(t, db) })
		for _, id := range []string{moved, kept} {
			if err := db.SaveProjectApprovals(
				ctx,
				store.DefaultProfileID,
				id,
				[]store.ProjectApproval{approval},
				false,
			); err != nil {
				t.Fatal(err)
			}
		}
		assertConsent := func(id string, want bool) {
			t.Helper()
			pending, err := db.PendingProjectBackfill(ctx, store.DefaultProfileID, id)
			if err != nil || pending != want {
				t.Fatalf("pending backfill for %s = %v, %v, want %v", id, pending, err, want)
			}
			var expected []store.ProjectApproval
			if want {
				expected = []store.ProjectApproval{approval}
			}
			rows, err := db.ListProjectApprovals(ctx, store.DefaultProfileID, id)
			if err != nil || !slices.Equal(rows, expected) {
				t.Fatalf("approvals for %s = %v, %v, want %v", id, rows, err, expected)
			}
		}
		if err := db.CompleteUserScopeMigration(
			ctx,
			kept,
		); err == nil ||
			!strings.Contains(err.Error(), "migration stores for the User scope are not verified") {
			t.Fatalf("expected unverified migration for keep_project, got %v", err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "CREATE TABLE blocking_reference AS SELECT ? AS workspace_id", moved); err != nil {
			t.Fatal(err)
		}
		if err := db.CompleteUserScopeMigration(
			ctx,
			moved,
		); err == nil ||
			!strings.Contains(err.Error(), "blocking_reference") {
			t.Fatalf("expected another reference to block completion, got %v", err)
		}
		assertConsent(moved, true)
		if _, err := db.DB().ExecContext(ctx, "DELETE FROM blocking_reference"); err != nil {
			t.Fatal(err)
		}
		if err := db.CompleteUserScopeMigration(ctx, moved); err != nil {
			t.Fatal(err)
		}
		assertConsent(moved, false)
		assertConsent(kept, true)
	})
	t.Run("Should account for every workspace reference in the migration inventory", func(t *testing.T) {
		t.Parallel()
		g, err := OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := g.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		tx, err := g.DB().BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		references, err := workspaceReferenceColumns(t.Context(), tx)
		if err != nil {
			t.Fatal(err)
		}
		listed := map[string]bool{}
		for _, table := range userScopeMigrationInventory {
			listed[table] = true
		}
		for table := range references {
			if !listed[table] {
				t.Errorf("unlisted workspace table %s", table)
			}
		}
	})
}

func TestUserScopeMigrationNamesAndKeepProject(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should preserve renamed projects and refuse expired name aliases",
		func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00151_schema.sql"))
			if err != nil {
				t.Fatal(err)
			}
			for i, name := range []string{"user-project", "user", "global", "@x", workspaceaccess.UserSelector} {
				if _, err := db.ExecContext(
					t.Context(),
					`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES (?,?,?,?,?)`,
					fmt.Sprint(i),
					t.TempDir(),
					name,
					fmt.Sprintf("2026-01-01T00:00:0%dZ", i),
					fmt.Sprintf("2026-01-01T00:00:0%dZ", i),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := prepareUserScopeMigrationContext(t.Context(), db, filepath.Dir(path), ""); err != nil {
				t.Fatal(err)
			}
			if err := applyGlobalMigrationPrefix(
				t,
				db,
				globalMigrationPrefixThrough(t, "00152_user_scope_data.sql"),
			); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})
			// Boundary reads use the current repository after the historical upgrade.
			if err := applyGlobalMigrationUpgrade(
				t.Context(),
				t,
				db,
				MigrationStream(),
				globalMigrationTestTimeout,
			); err != nil {
				t.Fatal(err)
			}
			repo := &WorkspaceRepo{repoBase: newRepoBase(db, db, nil, new(atomic.Int32))}
			for old, want := range map[string]string{"user": "user-project-2", "global": "global-project", "@x": "x"} {
				got, err := repo.GetWorkspaceByName(t.Context(), want)
				if err != nil || got.Name != want {
					t.Fatalf("renamed project %s=%#v err=%v", want, got, err)
				}
				if _, err := repo.GetWorkspaceByName(t.Context(), old); err == nil {
					t.Fatalf("expired name %s resolved", old)
				}
			}
			got, err := repo.GetWorkspace(t.Context(), "4")
			if err != nil || got.Name != "user-project-3" {
				t.Fatalf("@user project=%#v err=%v", got, err)
			}
			if _, err := repo.GetWorkspaceByName(
				t.Context(),
				workspaceaccess.UserSelector,
			); !errors.Is(
				err,
				compozyworkspace.ErrWorkspaceNotFound,
			) {
				t.Fatalf("@user alias error=%v", err)
			}
			if _, err := db.ExecContext(
				t.Context(),
				"DELETE FROM workspace_name_aliases WHERE old_name='global'",
			); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.GetWorkspaceByName(
				t.Context(),
				"global",
			); !errors.Is(
				err,
				compozyworkspace.ErrWorkspaceReserved,
			) {
				t.Fatalf("global without alias error=%v", err)
			}
		},
	)
	t.Run("Should keep a pseudo workspace targeted by a Loop automation", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		path := filepath.Join(home, GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00151_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('keep',?,'legacy','2026-01-01','2026-01-01')`,
			home,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,retry,fire_limit,target_kind,loop_workspace_id,loop_name,created_at,updated_at) SELECT 'job',id,'global','keep','general','','{}','{}','loop','keep','review','2026-01-01','2026-01-01' FROM profiles WHERE name='default'`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO loop_config(workspace_id,loop_name) VALUES ('keep','review')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := prepareUserScopeMigrationContext(t.Context(), db, home, ""); err != nil {
			t.Fatal(err)
		}
		if err := applyGlobalMigrationPrefix(
			t,
			db,
			globalMigrationPrefixThrough(t, "00152_user_scope_data.sql"),
		); err != nil {
			t.Fatal(err)
		}
		var disposition string
		if err := db.QueryRowContext(t.Context(), "SELECT disposition FROM user_scope_migrations WHERE source_workspace_id='keep'").
			Scan(&disposition); err != nil ||
			disposition != "keep_project" {
			t.Fatalf("disposition=%s err=%v", disposition, err)
		}
		var count int
		if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM loop_config WHERE workspace_id='keep'").
			Scan(&count); err != nil ||
			count != 1 {
			t.Fatalf("count=%d err=%v", count, err)
		}
	})
}

func TestReleasedSpecCycleReferenceUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve v0.4.8 references through the current migration stream", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00164_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		now := "2026-11-02T12:00:00Z"
		statements := []struct {
			query string
			args  []any
		}{
			{
				`INSERT INTO workspaces(id,root_dir,add_dirs,name,created_at,updated_at) VALUES('ws-upgrade',?,'[]','upgrade',?,?)`,
				[]any{t.TempDir(), now, now},
			},
			{
				`INSERT INTO sessions(id,name,agent_name,workspace_id,session_type,state,created_at,updated_at,profile_id) VALUES('sess-upgrade','Saved','review_fixer','ws-upgrade','user','stopped',?,?,?)`,
				[]any{now, now, store.DefaultProfileID},
			},
			{
				`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,workspace_id,prompt,schedule,retry,fire_limit,source,created_at,updated_at) VALUES('job-upgrade',?,'workspace','Saved job','review_fixer','ws-upgrade','Saved prompt','{"mode":"every","interval":"24h"}','{"strategy":"none"}','{"max":12,"window":"1h"}','dynamic',?,?)`,
				[]any{store.DefaultProfileID, now, now},
			},
			{
				`INSERT INTO automation_triggers(id,profile_id,scope,name,agent_name,workspace_id,prompt,event,retry,fire_limit,source,target_kind,loop_workspace_id,loop_name,created_at,updated_at) VALUES('trg-upgrade',?,'workspace','Saved trigger','','ws-upgrade','','ext.saved','{"strategy":"none"}','{"max":12,"window":"1h"}','dynamic','loop','ws-upgrade','implement-tasks',?,?)`,
				[]any{store.DefaultProfileID, now, now},
			},
			{
				`INSERT INTO loop_config(workspace_id,profile_id,loop_name,iteration_cap) VALUES('ws-upgrade',?,'implement-tasks',17)`,
				[]any{store.DefaultProfileID},
			},
		}
		for _, statement := range statements {
			if _, err := prior.ExecContext(ctx, statement.query, statement.args...); err != nil {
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
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		for _, tc := range []struct{ query, want string }{
			{`SELECT agent_name FROM sessions WHERE id='sess-upgrade'`, "review_fixer"},
			{`SELECT agent_name FROM automation_jobs WHERE id='job-upgrade'`, "review_fixer"},
			{`SELECT loop_name FROM automation_triggers WHERE id='trg-upgrade'`, "implement-tasks"},
			{`SELECT loop_name FROM loop_config WHERE workspace_id='ws-upgrade'`, "implement-tasks"},
		} {
			var value string
			if err := upgraded.db.QueryRowContext(ctx, tc.query).Scan(&value); err != nil {
				t.Fatal(err)
			}
			if value != tc.want {
				t.Fatalf("saved reference = %q, want %q", value, tc.want)
			}
		}
		var kind, workspace, loopName string
		if err := upgraded.db.QueryRowContext(ctx, `SELECT target_kind, loop_workspace_id, loop_name FROM automation_triggers WHERE id='trg-upgrade'`).
			Scan(&kind, &workspace, &loopName); err != nil {
			t.Fatal(err)
		}
		if kind != "loop" || workspace != "ws-upgrade" || loopName != "implement-tasks" {
			t.Fatalf("saved trigger = %q/%q/%q", kind, workspace, loopName)
		}
	})
}

// Invariant: upgrading captures proven automation history ownership and preserves
// orphan rows without exposing them through any profile-scoped catalog.
// Owning layer: global migration stream; canonical suite: this file.
func TestGlobalAutomationRunProfileMigrationTail(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve proven ownership and orphan history", func(t *testing.T) {
		t.Parallel()
		db, err := openGlobalMigrationPrefixDatabase(t, filepath.Join(t.TempDir(), GlobalDatabaseName),
			globalMigrationPrefixBefore(t, "00108_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		seedCtx := t.Context()
		stream := MigrationStream()
		const secondary = "01K00000000000000000000091"
		if _, err := db.ExecContext(seedCtx, `INSERT INTO profiles (id, name, color, icon, state, created_at)
 VALUES (?, 'history', '#8E8EB5', 'circle', 'active', '2026-09-10T00:00:00Z')`, secondary); err != nil {
			t.Fatalf("seed secondary profile: %v", err)
		}
		for _, fixture := range []struct{ kind, id, profile string }{
			{"automation.job", "job-history", store.DefaultProfileID},
			{"automation.trigger", "trigger-history", secondary},
		} {
			if _, err := db.ExecContext(seedCtx, `INSERT INTO resource_records
   (kind, id, version, scope_kind, owner_kind, owner_id, source_kind, source_id, spec_json, created_at, updated_at)
   VALUES (?, ?, 1, 'user', 'operator', 'operator', 'dynamic', ?, json_object('profile_id', ?),
    '2026-09-10T00:00:00Z', '2026-09-10T00:00:00Z')`, fixture.kind, fixture.id, fixture.id, fixture.profile); err != nil {
				t.Fatalf("seed %s: %v", fixture.id, err)
			}
		}
		if _, err := db.ExecContext(
			seedCtx,
			`INSERT INTO automation_runs (id, job_id, trigger_id, status, metadata_json)
 VALUES ('run-job', 'job-history', NULL, 'completed', '{"preserved":true}'),
        ('run-trigger', NULL, 'trigger-history', 'failed', '{"preserved":true}'),
        ('run-orphan', 'deleted-job', NULL, 'completed', '{"preserved":true}')`,
		); err != nil {
			t.Fatalf("seed historical runs: %v", err)
		}
		// Fixture admission, copying, and upgrade-slot waits do not consume the migration operation budget.
		if err := applyGlobalMigrationUpgrade(t.Context(), t, db, stream, 3*time.Minute); err != nil {
			t.Fatalf("Apply(global owner tail): %v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		if _, err := db.ExecContext(
			ctx,
			`DELETE FROM resource_records WHERE id IN ('job-history', 'trigger-history')`,
		); err != nil {
			t.Fatalf("delete historical parents: %v", err)
		}
		for _, fixture := range []struct{ id, profile, status string }{
			{"run-job", store.DefaultProfileID, "completed"},
			{"run-trigger", secondary, "failed"},
			{"run-orphan", "", "completed"},
		} {
			var owner sql.NullString
			var status, metadata string
			if err := db.QueryRowContext(ctx, `SELECT profile_id, status, metadata_json FROM automation_runs WHERE id = ?`, fixture.id).
				Scan(&owner, &status, &metadata); err != nil {
				t.Fatalf("read %s: %v", fixture.id, err)
			}
			if owner.String != fixture.profile || owner.Valid != (fixture.profile != "") || status != fixture.status ||
				metadata != `{"preserved":true}` {
				t.Fatalf(
					"run %s = %v/%s/%s; want owner %q and unchanged history",
					fixture.id,
					owner,
					status,
					metadata,
					fixture.profile,
				)
			}
		}
		assertGlobalMigrationIntegrity(ctx, t, db)
	})
}

func TestGlobalAgentSnapshotProfileMigrationConvergesUniqueKeyShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		autoindexed bool
	}{
		{name: "Should migrate a home carrying named unique indexes"},
		{name: "Should migrate a home bootstrapped with autoindexed unique keys", autoindexed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := openGlobalMigrationPrefixDatabase(t, filepath.Join(t.TempDir(), GlobalDatabaseName),
				globalMigrationPrefixBefore(t, "00172_schema.sql"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			})
			seedCtx := t.Context()
			stream := MigrationStream()
			if tc.autoindexed {
				for _, name := range []string{
					"agent_heartbeat_snapshots_workspace_id_agent_name_digest",
					"agent_soul_snapshots_workspace_id_agent_name_digest",
				} {
					if _, err := db.ExecContext(seedCtx, `DROP INDEX `+name); err != nil {
						t.Fatalf("drop %s: %v", name, err)
					}
				}
			}
			if _, err := db.ExecContext(seedCtx, `INSERT INTO agent_soul_snapshots
 (id, workspace_id, agent_name, source_path, digest, created_at)
 VALUES ('soul-1', '', 'general', '/home/agents/general/SOUL.md', 'digest-1', '2026-10-01T00:00:00Z')`); err != nil {
				t.Fatalf("seed soul snapshot: %v", err)
			}
			if _, err := db.ExecContext(seedCtx, `INSERT INTO agent_heartbeat_snapshots
 (id, workspace_id, agent_name, source_path, digest, config_digest, body, frontmatter_json, resolved_json,
  diagnostics_json, created_at)
 VALUES ('beat-1', '', 'general', '/home/agents/general/HEARTBEAT.md', 'digest-1', 'config-1', 'body', '{}', '{}',
  '[]', '2026-10-01T00:00:00Z')`); err != nil {
				t.Fatalf("seed heartbeat snapshot: %v", err)
			}
			if _, err := db.ExecContext(seedCtx, `INSERT INTO agent_heartbeat_revisions
 (id, workspace_id, agent_name, source_path, operation, new_snapshot_id, actor_kind, actor_id, created_at)
 VALUES ('revision-1', '', 'general', '/home/agents/general/HEARTBEAT.md', 'write', 'beat-1', 'system', 'qa',
  '2026-10-01T00:00:00Z')`); err != nil {
				t.Fatalf("seed heartbeat revision: %v", err)
			}
			if err := applyGlobalMigrationUpgrade(t.Context(), t, db, stream, 3*time.Minute); err != nil {
				t.Fatalf("Apply(global head): %v", err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			var snapshotID, owner string
			if err := db.QueryRowContext(ctx, `SELECT r.new_snapshot_id, s.profile_id FROM agent_heartbeat_revisions r
 JOIN agent_heartbeat_snapshots s ON s.id = r.new_snapshot_id WHERE r.id = 'revision-1'`).
				Scan(&snapshotID, &owner); err != nil {
				t.Fatalf("read migrated heartbeat snapshot: %v", err)
			}
			if snapshotID != "beat-1" || owner != store.DefaultProfileID {
				t.Fatalf("heartbeat snapshot = %q/%q; want beat-1 owned by the default profile", snapshotID, owner)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO agent_soul_snapshots
 (id, workspace_id, profile_id, agent_name, source_path, digest, created_at)
 VALUES ('soul-2', '', '01K00000000000000000000091', 'general', '/other/SOUL.md', 'digest-1', '2026-10-02T00:00:00Z')`); err != nil {
				t.Fatalf("same digest under another profile must be allowed: %v", err)
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO agent_heartbeat_snapshots
 (id, workspace_id, profile_id, agent_name, source_path, digest, config_digest, body, frontmatter_json, resolved_json,
  diagnostics_json, created_at)
 VALUES ('beat-2', '', '01K00000000000000000000091', 'general', '/other/HEARTBEAT.md', 'digest-1', 'config-1', 'body',
  '{}', '{}', '[]', '2026-10-02T00:00:00Z')`); err != nil {
				t.Fatalf("same heartbeat digest under another profile must be allowed: %v", err)
			}
			assertGlobalMigrationIntegrity(ctx, t, db)
		})
	}
}

// Invariant: widening Goal phases preserves every existing checkpoint across upgrade and reopen.
// Owner: global user-state migration; canonical open/reopen suite.
func TestGlobalDBGoalWaitMigration(t *testing.T) {
	t.Parallel()
	for _, migration := range []string{"00176_schema.sql"} {
		t.Run("Should preserve in-flight Goal checkpoints through "+migration, func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, migration))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := prior.Close(); err != nil {
					t.Error(err)
				}
			})
			if _, err := prior.ExecContext(ctx, `INSERT INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json, origin_kind)
			VALUES ('wait-upgrade', '00000000000000000000000000', '', 'goal-wait', 'running', '2026-11-02T12:00:00Z', '{}', 'catalog')`); err != nil {
				t.Fatal(err)
			}
			const retainedColumns = `loop_run_id,generation,node_id,item_index,control_epoch,
			control_actor_kind,control_actor_id,control_requested_at,phase,goal_status,
			turns_used,turn_limit,broken_streak,recovery_streak,task_run_id,queue_entry_id,prompt_id,prompt_kind,prompt_attempt,
			context_state,usage_sequence,usage_pending_after_sequence,session_id,binding_handle,binding_epoch,context_nudge_ratio,
			control_grant_id,control_grant_kind,control_grant_cause,control_grant_turn,control_grant_scope,control_grant_consumed,
			judge_attempt_id,compaction_cancel_prompt_id,compaction_cancel_cause,compaction_cancel_requested_at,
			report_prompt_id,report_status,report_evidence_ref,report_binding_epoch,report_actor_kind,report_actor_id,report_recorded_at,
			updated_at,control_cause,compaction_baseline_used,compaction_recovery_required`
			stamp := "2026-11-02T12:00:00Z"
			values := []any{
				"wait-upgrade", 1, "goal", 2, 7, "user", "operator", stamp, "judging", "active",
				3, 8, 1, 2, "task", "queue", "prompt", "continuation", 1,
				"pending", 5, 5, "session", "goal:handle", 4, 0.7,
				1, "turn-extension", "operator", 3, "turn-limit", 0,
				"judge", "cancel-prompt", "timeout", stamp,
				"report-prompt", "complete", "evidence:1", 4, "agent", "agent-1", stamp,
				stamp, "goal_prompt_request_failed", 8, 0,
			}
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(values)), ",")
			if _, err := prior.ExecContext(
				ctx,
				"INSERT INTO loop_goal_checkpoints ("+retainedColumns+") VALUES ("+placeholders+")",
				values...); err != nil {
				t.Fatal(err)
			}
			const retained = "SELECT json_array(" + retainedColumns + ") FROM loop_goal_checkpoints WHERE loop_run_id='wait-upgrade'"
			afterRetained := strings.Replace(retained, "task_run_id", "execution_id", 1)
			var before string
			if err := prior.QueryRowContext(ctx, retained).Scan(&before); err != nil {
				t.Fatal(err)
			}
			if err := prior.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				upgraded, err := openGlobalMigrationUpgrade(t, path)
				if err != nil {
					t.Fatal(err)
				}
				ctx = globalMigrationTestContext(t)
				var after string
				var started sql.NullTime
				var pending bool
				if err := upgraded.db.QueryRowContext(ctx, "SELECT pending_compaction FROM loop_goal_checkpoints WHERE loop_run_id='wait-upgrade'").
					Scan(&pending); err != nil {
					t.Fatal(err)
				}
				if pending {
					t.Fatal("pending compaction = true, want the false default")
				}
				if err := upgraded.db.QueryRowContext(ctx, afterRetained).Scan(&after); err != nil {
					t.Fatal(err)
				}
				if err := upgraded.db.QueryRowContext(ctx, `SELECT wait_started_at FROM loop_goal_checkpoints WHERE loop_run_id='wait-upgrade'`).
					Scan(&started); err != nil {
					t.Fatal(err)
				}
				if after != before || started.Valid {
					t.Fatalf("checkpoint changed: before=%s after=%s wait=%#v", before, after, started)
				}
				status, err := store.Status(ctx, upgraded.db, MigrationStream())
				if err != nil {
					t.Fatal(err)
				}
				assertCompleteMigrationStream(t, status, MigrationStream())
				if err := upgraded.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCheckInMigrationPreservesReports(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve report delivery state across the reports rebuild [IT-001]", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00198_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			`INSERT INTO agent_instances(id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at) VALUES('migration-instance','00000000000000000000000000','coder','active','human','operator','2026-11-07','2026-11-07')`,
			`INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,state,prompt_admission_id,recovery_noted,created_at) VALUES('migration-report','migration-instance','migration-source','failure','{"reason":"test","detail":"preserve"}','indeterminate','admission-1',1,'2026-11-07')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		const query = `SELECT json_array(id,instance_id,source_key,kind,payload,state,prompt_admission_id,recovery_noted,created_at) FROM agent_instance_reports WHERE id='migration-report'`
		var before string
		if err := prior.QueryRowContext(ctx, query).Scan(&before); err != nil {
			t.Fatal(err)
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := bindTelemetryDestination(ctx, prior, target.DB()); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded := openGlobalDBForTest(t, path)
		ctx = globalMigrationTestContext(t)
		var after string
		if err := upgraded.DB().QueryRowContext(ctx, query).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Fatalf("report changed: %s -> %s", before, after)
		}
		if _, err := upgraded.DB().
			ExecContext(ctx, `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at) VALUES('activity-report','migration-instance','activity-source','activity','{"reason":"activity","detail":"changed"}','2026-11-07')`); err != nil {
			t.Fatal(err)
		}
		status, err := store.Status(ctx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBSubagentActivityRepairUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should repair deleted subagent activity across upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path,
			globalMigrationPrefixBefore(t, "00200_deleted_subagent_child_activity.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		now := store.FormatTimestamp(time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC))
		if _, err := prior.ExecContext(ctx, `INSERT INTO workspaces
			(id,root_dir,add_dirs,name,created_at,updated_at) VALUES ('ws-child-migration',?,'[]','child migration',?,?)`,
			t.TempDir(), now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := prior.ExecContext(ctx, `INSERT INTO sessions
			(id,profile_id,agent_name,workspace_id,session_type,state,created_at,updated_at)
			VALUES ('parent',?,'coder','ws-child-migration','user','active',?,?)`,
			store.DefaultProfileID, now, now); err != nil {
			t.Fatal(err)
		}
		cases := []struct {
			id, origin, status, activity, want string
			child                              any
		}{
			{"completed", "delegated", "completed", "working", "stopped", nil},
			{"failed", "delegated", "failed", "working", "stopped", nil},
			{"canceled", "delegated", "canceled", "idle", "stopped", nil},
			{"interrupted", "delegated", "interrupted", "idle", "stopped", nil},
			{"live", "delegated", "running", "working", "working", nil},
			{"native", "provider_native", "completed", "working", "working", nil},
			{"linked", "delegated", "completed", "working", "working", "parent"},
			{"unknown", "delegated", "failed", "", "", nil},
		}
		for _, tc := range cases {
			if _, err := prior.ExecContext(ctx, `INSERT INTO session_subagents
				(id,workspace_id,parent_session_id,parent_turn_id,child_session_id,origin,idempotency_key,
				request_fingerprint,title,task_chars,depth,status,work_state,result,settled_at,wake_policy,child_activity,created_at,updated_at)
				VALUES (?,'ws-child-migration','parent','turn',?,?,?,'fingerprint','Task',0,1,?,'result_available','saved result',?,
				'settled_only',?,?,?)`, tc.id, tc.child, tc.origin, tc.id, tc.status, now, tc.activity, now, now); err != nil {
				t.Fatal(err)
			}
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := target.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if err := bindTelemetryDestination(ctx, prior, target.DB()); err != nil {
			t.Fatal(err)
		}
		if err := target.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx = globalMigrationTestContext(t)
			t.Cleanup(func() {
				if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
					t.Error(err)
				}
			})
			for _, tc := range cases {
				row, err := upgraded.GetSubagent(ctx, "ws-child-migration", tc.id)
				if err != nil || row.ChildActivity.String() != tc.want || row.Status != tc.status ||
					row.Result == nil || *row.Result != "saved result" || row.SettledAt == nil ||
					store.FormatTimestamp(*row.SettledAt) != now || store.FormatTimestamp(row.UpdatedAt) != now {
					t.Fatal(row, err)
				}
			}
			status, err := store.Status(ctx, upgraded.DB(), MigrationStream())
			if err != nil {
				t.Fatal(err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
			assertGlobalMigrationIntegrity(ctx, t, upgraded.DB())
			if err := upgraded.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestGlobalDBPreBudgetOperatorIngressUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve pre-budget operator ingress on upgrade", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00214_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prefix.Close(); err != nil {
				t.Error(err)
			}
		})
		at := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(at)
		sessionID := registerInputQueueMigrationPrefixSession(t, prefix, at)
		const workspaceID = "ws-input-queue-workspace"
		for _, entry := range []struct {
			id    string
			human int
		}{{"operator", 1}, {"autonomous", 0}} {
			insertPrefixRow(t, prefix, "session_prompt_admissions", map[string]any{
				"id": entry.id, "workspace_id": workspaceID, "session_id": sessionID,
				"message_id": entry.id, "idempotency_key": entry.id, "operation": "prompt",
				"fingerprint_version": "1", "request_fingerprint": "fingerprint", "state": "reserved",
				"turn_id": entry.id, "event_id": entry.id, "created_at": stamp, "updated_at": stamp,
				"human_ingress": entry.human,
			})
			insertPrefixRow(t, prefix, "session_input_queue", map[string]any{
				"id": entry.id, "session_id": sessionID, "prompt_admission_id": entry.id,
				"status": "queued", "mode": "queue", "text": entry.id,
				"enqueued_at": stamp, "updated_at": stamp, "human_ingress": entry.human,
			})
		}
		target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		bindErr := bindTelemetryDestination(ctx, prefix, target.DB())
		if err := errors.Join(bindErr, target.Close(ctx), prefix.Close()); err != nil {
			t.Fatal(err)
		}

		db := openGlobalDBForTest(t, path)
		ctx = globalMigrationTestContext(t)
		for _, id := range []string{"operator", "autonomous"} {
			wantHuman := id == "operator"
			queued, err := db.GetSessionInputQueueEntry(ctx, sessionID, id)
			if err != nil || queued.Status != store.SessionInputQueueStatusQueued ||
				queued.HumanIngress != wantHuman || queued.AppIngress == wantHuman {
				t.Fatalf("migrated %s input = %+v, %v", id, queued, err)
			}
			admission, found, err := db.LookupSessionPromptAdmission(ctx, workspaceID, sessionID, id)
			if err != nil || !found || admission.HumanIngress != wantHuman || admission.AppIngress == wantHuman {
				t.Fatalf("migrated %s admission = %+v, %t, %v", id, admission, found, err)
			}
		}
		_, err = db.DB().ExecContext(ctx,
			`INSERT INTO agent_instance_daily_budget_recovery (instance_id, generation, pending) VALUES (NULL, 1, 0)`)
		if err == nil || !strings.Contains(err.Error(), "NOT NULL constraint failed") {
			t.Fatalf("recovery row with no instance ID: %v", err)
		}
	})
}

func TestGlobalDBWorkspaceArchiveUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should upgrade existing registrations losslessly and retain archive across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00155_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		_, insertErr := prior.ExecContext(ctx, `INSERT INTO workspaces
 (id, root_dir, add_dirs, name, default_agent, created_at, updated_at)
 VALUES ('ws-upgrade-archive', '/archive-upgrade', '["/extra"]', 'archive-upgrade', 'coder',
 '2026-10-28T00:00:00Z', '2026-10-28T00:00:00Z')`)
		closeErr := prior.Close()
		if insertErr != nil || closeErr != nil {
			t.Fatalf("seed: %v; close: %v", insertErr, closeErr)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		archived, archiveErr := upgraded.SetWorkspaceArchived(ctx, "ws-upgrade-archive", true)
		closeErr = upgraded.Close(ctx)
		if archiveErr != nil || closeErr != nil {
			t.Fatalf("archive: %v; close: %v", archiveErr, closeErr)
		}
		reopened := openGlobalDBForTest(t, path)
		got, err := reopened.GetWorkspace(ctx, archived.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ArchivedAt == nil || !got.ArchivedAt.Equal(*archived.ArchivedAt) ||
			got.Name != "archive-upgrade" || got.DefaultAgent != "coder" || !slices.Equal(got.AdditionalDirs, []string{"/extra"}) {
			t.Fatalf("upgrade/reopen lost workspace state: %#v", got)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func assertPreserveNativeSubagentMigration(parentCtx context.Context, t *testing.T, migration string) {
	t.Helper()
	ctx := globalMigrationTestContextFrom(parentCtx, t)
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, migration))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := prior.Close(); err != nil {
			t.Error(err)
		}
	})
	const at = "2026-11-21T00:00:00Z"
	for _, statement := range []string{
		`INSERT INTO workspaces(id,root_dir,name,created_at,updated_at) VALUES ('usage-ws','/usage-ws','Usage',:at,:at)`,
		`INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at)
			 VALUES ('usage-parent','00000000000000000000000000','coder','usage-ws','active',:at,:at)`,
		`INSERT INTO session_subagents(id,workspace_id,parent_session_id,parent_turn_id,origin,provider_tool_call_id,
			 idempotency_key,request_fingerprint,title,task_chars,depth,status,work_state,wake_policy,usage_total_tokens,
			 usage_tool_uses,result,settled_at,created_at,updated_at)
			 VALUES ('usage-row','usage-ws','usage-parent','turn','provider_native','call','call','native:call',
			 'Task',0,1,'completed','result_available','settled_only',1200,5,'prior answer',:at,:at,:at)`,
	} {
		if _, err := prior.ExecContext(ctx, statement, sql.Named("at", at)); err != nil {
			t.Fatal(err)
		}
	}
	target, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := target.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	if err := bindTelemetryDestination(ctx, prior, target.DB()); err != nil {
		t.Fatal(err)
	}
	if err := target.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := prior.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := openGlobalMigrationUpgradeWithSlot(
		parentCtx,
		t,
		path,
		needsGlobalMigrationUpgradeSlot(parentCtx, t, path),
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx = globalMigrationTestContextFrom(parentCtx, t)
	t.Cleanup(func() {
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	parent, err := readWorkspaceSessionInfo(ctx, upgraded.DB(), "usage-ws", "usage-parent")
	if err != nil || parent.AgentName != "coder" || parent.ComputerPlacement != (store.ComputerPlacement{}) {
		t.Fatalf("upgraded parent = %+v, err = %v", parent, err)
	}
	row, err := upgraded.GetSubagent(ctx, "usage-ws", "usage-row")
	want := store.SubagentUsage{TotalTokens: 1200, ToolUses: 5}
	if err != nil || row.Usage == nil || *row.Usage != want || row.Status != store.SubagentStatusCompleted ||
		row.PlacementJSON != "" || row.RemoteJSON != "" || row.FilesJSON != "" || row.FileReturnJSON != "" ||
		row.NativeResumeSeq != 0 || row.Result == nil || *row.Result != "prior answer" {
		t.Fatalf("upgraded subagent = %#v, error = %v, want usage %#v", row, err, want)
	}
	observedAt := row.UpdatedAt.Add(time.Second)
	bound, changed, err := upgraded.UpdateSubagentUsage(
		ctx, row.ID, "0002", store.SubagentUsage{TotalTokens: 300, ToolUses: 2}, observedAt,
	)
	if err != nil || !changed || bound.Usage == nil || *bound.Usage != want {
		t.Fatalf("first identified observation = %#v, changed = %t, error = %v, want usage %#v",
			bound, changed, err, want)
	}
	resumed, changed, err := upgraded.ResumeNativeSubagent(
		ctx, row.ID, row.ParentTurnID, "0003", 23, observedAt.Add(time.Second),
	)
	if err != nil || !changed || resumed.Usage != nil || resumed.Status != store.SubagentStatusRunning ||
		resumed.NativeResumeSeq != 23 {
		t.Fatalf(
			"resumed subagent = %#v, changed = %t, error = %v, want running without usage",
			resumed,
			changed,
			err,
		)
	}
	status, err := store.Status(ctx, upgraded.db, MigrationStream())
	if err != nil {
		t.Fatal(err)
	}
	assertCompleteMigrationStream(t, status, MigrationStream())
	if err := upgraded.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := reopenGlobalMigrationDB(parentCtx, t, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	listed, err := reopened.ListUnfinalizedNative(ctx)
	if err != nil || len(listed) != 1 || listed[0].ID != row.ID || listed[0].NativeResumeSeq != 23 ||
		listed[0].NativeRunID() != "0003" || listed[0].Usage != nil {
		t.Fatalf("reopened native rows = %#v, error = %v", listed, err)
	}
}

func assertStopEscalationMigration(t *testing.T, migration string) {
	t.Helper()

	t.Run("Should preserve sessions and queued inputs through "+migration, func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, migration))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO workspaces(id, root_dir, name, created_at, updated_at) VALUES ('ws-escalation', '/escalation', 'escalation', '2026-09-05T00:00:00Z', '2026-09-05T00:00:00Z')`,
			`INSERT INTO sessions(id, profile_id, agent_name, workspace_id, state, created_at, updated_at) SELECT 'sess-escalation', id, 'coder', 'ws-escalation', 'stopped', '2026-09-05T00:00:00Z', '2026-09-05T00:00:00Z' FROM profiles LIMIT 1`,
			`INSERT INTO session_input_queue(id, session_id, status, mode, text, enqueued_at, updated_at) VALUES ('queued-escalation', 'sess-escalation', 'queued', 'queue', 'preserved input', '2026-09-05T00:00:00Z', '2026-09-05T00:00:00Z')`,
		} {
			if _, err := prior.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if migration == "00103_schema.sql" {
			if _, err := prior.ExecContext(ctx, "UPDATE sessions SET stop_escalated = 1"); err != nil {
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
		t.Cleanup(func() {
			if err := upgraded.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var escalated, verificationFailed bool
		if err := upgraded.db.QueryRowContext(ctx, "SELECT stop_escalated, stop_verification_failed FROM sessions WHERE id = 'sess-escalation'").
			Scan(&escalated, &verificationFailed); err != nil {
			t.Fatal(err)
		}
		if escalated != (migration == "00103_schema.sql") || verificationFailed {
			t.Fatal("historical stop flags changed during upgrade")
		}
		var queuedText string
		if err := upgraded.db.QueryRowContext(ctx, "SELECT text FROM session_input_queue WHERE id = 'queued-escalation'").
			Scan(&queuedText); err != nil {
			t.Fatal(err)
		}
		if queuedText != "preserved input" {
			t.Fatalf("queued text = %q", queuedText)
		}
		if err := upgraded.UpdateSessionState(ctx, SessionStateUpdate{
			ID:                     "sess-escalation",
			State:                  "stopped",
			StopReasonSet:          true,
			StopEscalated:          true,
			StopVerificationFailed: true,
			UpdatedAt:              time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatal(err)
		}
		upgraded, err = OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := upgraded.db.QueryRowContext(ctx, "SELECT stop_escalated, stop_verification_failed FROM sessions WHERE id = 'sess-escalation'").
			Scan(&escalated, &verificationFailed); err != nil {
			t.Fatal(err)
		}
		if !escalated || !verificationFailed {
			t.Fatal("stop flags lost across reopen")
		}
	})
}

func seedPhase0HomeWorkspaceFixture(ctx context.Context, t *testing.T, db *sql.DB, homeDir string) {
	t.Helper()

	statements := []struct {
		name  string
		query string
		args  []any
	}{
		{name: "workspace", query: `INSERT INTO workspaces (
			id, root_dir, add_dirs, name, created_at, updated_at
		) VALUES ('home-workspace', ?, '[]', 'home', ?, ?)`, args: []any{homeDir, phase0FixtureTime, phase0FixtureTime}},
		{name: "session", query: `INSERT INTO sessions (
			id, agent_name, workspace_id, state, created_at, updated_at
		) VALUES ('home-session', 'default', 'home-workspace', 'idle', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "session health", query: `INSERT INTO session_health (
			session_id, workspace_id, agent_name, state, health, active_prompt,
			attachable, eligible_for_wake, updated_at
		) VALUES ('home-session', 'home-workspace', 'default', 'idle', 'healthy', 0, 1, 1, ?)`, args: []any{phase0FixtureTime}},
		{name: "session prompt admission", query: `INSERT INTO session_prompt_admissions (
			id, workspace_id, session_id, message_id, idempotency_key, operation,
			fingerprint_version, request_fingerprint, state, turn_id, event_id, created_at, updated_at
		) VALUES (
			'home-admission', 'home-workspace', 'home-session', 'message-1', 'key-1', 'prompt',
			'v1', 'digest-1', 'reserved', 'turn-1', 'event-1', ?, ?
		)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "task", query: `INSERT INTO tasks (
			id, scope, workspace_id, title, status, created_by_kind, created_by_ref,
			origin_kind, origin_ref, created_at, updated_at
		) VALUES (
			'home-task', 'workspace', 'home-workspace', 'Home task', 'ready',
			'daemon', 'phase0', 'daemon', 'phase0', ?, ?
		)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "task run", query: `INSERT INTO task_runs (
			id, task_id, workspace_id, status, attempt, origin_kind, origin_ref, queued_at
		) VALUES ('home-run', 'home-task', 'home-workspace', 'queued', 1, 'daemon', 'phase0', ?)`, args: []any{phase0FixtureTime}},
		{name: "task block", query: `INSERT INTO task_blocks (
			id, workspace_id, task_id, kind, reason, created_by_kind, created_by_ref, created_at
		) VALUES ('home-block', 'home-workspace', 'home-task', 'needs_input', 'input', 'daemon', 'phase0', ?)`, args: []any{phase0FixtureTime}},
		{name: "automation job", query: `INSERT INTO automation_jobs (
			id, scope, name, agent_name, workspace_id, prompt, enabled, retry, fire_limit, created_at, updated_at
		) VALUES ('home-job', 'workspace', 'home-job', 'default', 'home-workspace', 'run', 1, '{}', '{}', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "automation trigger", query: `INSERT INTO automation_triggers (
			id, scope, name, agent_name, workspace_id, prompt, event, enabled, retry, fire_limit, created_at, updated_at
		) VALUES ('home-trigger', 'workspace', 'home-trigger', 'default', 'home-workspace', 'run', 'push', 1, '{}', '{}', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "automation suggestion", query: `INSERT INTO automation_suggestions (
			id, workspace_id, source, dedup_key, status, payload, created_at
		) VALUES ('home-suggestion', 'home-workspace', 'catalog', 'daily', 'pending', '{}', ?)`, args: []any{phase0FixtureTime}},
		{
			name: "automation run",
			query: `INSERT INTO automation_runs (id, job_id, session_id, task_id, task_run_id, status, attempt)
		VALUES ('home-automation-run', 'home-job', 'home-session', 'home-task', 'home-run', 'completed', 1)`,
		},
		{name: "bridge instance", query: `INSERT INTO bridge_instances (
			id, scope, workspace_id, platform, extension_name, display_name, status,
			routing_policy, created_at, updated_at
		) VALUES (
			'home-bridge', 'workspace', 'home-workspace', 'test', 'test.extension',
			'Home bridge', 'active', '{}', ?, ?
		)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "bridge route", query: `INSERT INTO bridge_routes (
			routing_key_hash, scope, workspace_id, bridge_instance_id, session_id,
			agent_name, last_activity_at, created_at, updated_at
		) VALUES (
			'home-route', 'workspace', 'home-workspace', 'home-bridge', 'home-session',
			'default', ?, ?, ?
		)`, args: []any{phase0FixtureTime, phase0FixtureTime, phase0FixtureTime}},
		{name: "loop config", query: `INSERT INTO loop_config (
			workspace_id, loop_name, human_gate_enabled, enabled_checks_json, iteration_cap
		) VALUES ('home-workspace', 'home-loop', 0, '{}', 3)`},
		{name: "agent soul snapshot", query: `INSERT INTO agent_soul_snapshots (
			id, workspace_id, agent_name, source_path, digest, created_at
		) VALUES ('home-soul-snapshot', 'home-workspace', 'default', 'SOUL.md', 'soul-digest', ?)`, args: []any{phase0FixtureTime}},
		{name: "agent soul revision", query: `INSERT INTO agent_soul_revisions (
			id, workspace_id, agent_name, source_path, action, created_at
		) VALUES ('home-soul-revision', 'home-workspace', 'default', 'SOUL.md', 'put', ?)`, args: []any{phase0FixtureTime}},
		{name: "agent heartbeat snapshot", query: `INSERT INTO agent_heartbeat_snapshots (
			id, workspace_id, agent_name, source_path, digest, config_digest, body,
			frontmatter_json, resolved_json, diagnostics_json, created_at
		) VALUES (
			'home-heartbeat-snapshot', 'home-workspace', 'default', 'HEARTBEAT.md',
			'heartbeat-digest', 'config-digest', '', '{}', '{}', '[]', ?
		)`, args: []any{phase0FixtureTime}},
		{name: "agent heartbeat revision", query: `INSERT INTO agent_heartbeat_revisions (
			id, workspace_id, agent_name, source_path, operation, new_snapshot_id,
			actor_kind, actor_id, created_at
		) VALUES (
			'home-heartbeat-revision', 'home-workspace', 'default', 'HEARTBEAT.md',
			'write', 'home-heartbeat-snapshot', 'system', 'phase0', ?
		)`, args: []any{phase0FixtureTime}},
		{name: "agent heartbeat wake event", query: `INSERT INTO agent_heartbeat_wake_events (
			id, workspace_id, agent_name, session_id, policy_snapshot_id, source,
			result, reason, created_at, expires_at
		) VALUES (
			'home-heartbeat-event', 'home-workspace', 'default', 'home-session',
			'home-heartbeat-snapshot', 'manual', 'sent', 'wake_sent', ?, ?
		)`, args: []any{phase0FixtureTime, "2026-08-22T12:00:00Z"}},
		{name: "agent heartbeat wake state", query: `INSERT INTO agent_heartbeat_wake_state (
			workspace_id, agent_name, session_id, policy_snapshot_id, last_result, updated_at
		) VALUES (
			'home-workspace', 'default', 'home-session', 'home-heartbeat-snapshot', 'sent', ?
		)`, args: []any{phase0FixtureTime}},
		{name: "tool approval grant", query: `INSERT INTO tool_approval_grants (
			id, workspace_id, agent_name, tool_id, decision, created_at, last_used_at
		) VALUES ('home-grant', 'home-workspace', 'default', 'test_tool', 'allow', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "dead entity", query: `INSERT INTO dead_entities (workspace_id, kind, entity_id, reason, marked_at)
		VALUES ('home-workspace', 'extension', 'dead-extension', 'removed', ?)`, args: []any{phase0FixtureTime}},
		{name: "pending tool approval", query: `INSERT INTO tool_approval_pending (
			approval_id, workspace_id, invocation_id, target_kind, tool_id, args_json,
			approval_status, requested_at, expires_at
		) VALUES (
			'apr_home', 'home-workspace', 'invocation-home', 'tool', 'test_tool', '{}',
			'pending', 1, 2
		)`},
		{name: "pre-existing aggregate command palette usage", query: `INSERT INTO cmd_palette_usage (
			workspace_id, command_id, use_count, frecency_weight, last_used_at, updated_at
		) VALUES ('', 'home.command', 5, 1.5, 20, 9)`},
		{name: "command palette usage", query: `INSERT INTO cmd_palette_usage (
			workspace_id, command_id, use_count, frecency_weight, last_used_at, updated_at
		) VALUES ('home-workspace', 'home.command', 3, 2.5, 10, 10)`},
		{name: "pre-existing aggregate command palette query hit", query: `INSERT INTO cmd_palette_query_hits (
			workspace_id, query, command_id, weight, last_used_at
		) VALUES ('', 'home', 'home.command', 1.5, 20)`},
		{name: "command palette query hit", query: `INSERT INTO cmd_palette_query_hits (
			workspace_id, query, command_id, weight, last_used_at
		) VALUES ('home-workspace', 'home', 'home.command', 4.5, 10)`},
		{name: "pre-existing aggregate command palette pin", query: `INSERT INTO cmd_palette_pins (
			workspace_id, command_id, pinned_at
		) VALUES ('', 'home.command', 5)`},
		{name: "command palette pin", query: `INSERT INTO cmd_palette_pins (workspace_id, command_id, pinned_at)
		VALUES ('home-workspace', 'home.command', 10)`},
		{name: "event summary", query: `INSERT INTO event_summaries (id, workspace_id, type, timestamp)
		VALUES ('home-summary', 'home-workspace', 'phase0', ?)`, args: []any{phase0FixtureTime}},
		{name: "pre-existing aggregate daily token usage", query: `INSERT INTO token_usage_daily (
			day, workspace_id, agent_name, input_tokens, output_tokens, total_tokens,
			total_cost, cost_currency, cost_status, cost_source, turn_count, updated_at
		) VALUES (
			'2026-08-21', '', 'default', 7, 11, 18,
			1.25, 'USD', 'estimated', 'catalog_config', 2, '2026-08-20T12:00:00Z'
		)`},
		{name: "daily token usage", query: `INSERT INTO token_usage_daily (
			day, workspace_id, agent_name, input_tokens, output_tokens, total_tokens, turn_count, updated_at
		) VALUES ('2026-08-21', 'home-workspace', 'default', 2, 3, 5, 1, ?)`, args: []any{phase0FixtureTime}},
		{name: "network channel", query: `INSERT INTO network_channels (
			workspace_id, channel, purpose, created_at, updated_at
		) VALUES ('home-workspace', 'general', 'coordination', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "network channel stats", query: `INSERT INTO network_channel_stats (workspace_id, channel)
		VALUES ('home-workspace', 'general')`},
		{
			name: "network channel kind count",
			query: `INSERT INTO network_channel_kind_counts (workspace_id, channel, kind, message_count)
		VALUES ('home-workspace', 'general', 'say', 2)`,
		},
		{name: "network audit log", query: `INSERT INTO network_audit_log (
			id, session_id, workspace_id, direction, kind, channel, peer_from,
			message_id, size, timestamp
		) VALUES (
			'home-audit', 'home-session', 'home-workspace', 'outbound', 'say', 'general',
			'peer-a', 'message-home', 5, ?
		)`, args: []any{phase0FixtureTime}},
		{name: "workspace network coordination", query: `INSERT INTO workspace_network_coordination (
			workspace_id, enabled, revision, updated_at, updated_by
		) VALUES ('home-workspace', 1, 1, ?, 'phase0')`, args: []any{phase0FixtureTime}},
		{name: "task network coordination", query: `INSERT INTO task_network_coordination (
			task_id, workspace_id, enabled, revision, updated_at, updated_by
		) VALUES ('home-task', 'home-workspace', 1, 1, ?, 'phase0')`, args: []any{phase0FixtureTime}},
		{name: "pre-existing aggregate notification cursor", query: `INSERT INTO notification_cursors (
			scope_kind, workspace_id, consumer_id, stream_name, subject_id,
			last_sequence, last_delivery_id, last_delivered_at, last_error, updated_at
		) VALUES (
			'global', '', 'consumer', 'events', '', 11, 'aggregate-delivery',
			'2026-08-22T12:00:00Z', 'aggregate-error', '2026-08-22T12:00:00Z'
		)`},
		{name: "notification cursor", query: `INSERT INTO notification_cursors (
			scope_kind, workspace_id, consumer_id, stream_name, last_sequence, updated_at
		) VALUES ('workspace', 'home-workspace', 'consumer', 'events', 7, ?)`, args: []any{phase0FixtureTime}},
		{name: "extension environment binding", query: `INSERT INTO extension_env_bindings (
			extension_name, workspace_id, env_name, secret_ref, kind, created_at, updated_at
		) VALUES ('test.extension', 'home-workspace', 'TOKEN', 'vault:extensions/test/token', 'extension_env', ?, ?)`, args: []any{phase0FixtureTime, phase0FixtureTime}},
		{name: "extension development link", query: `INSERT INTO extension_dev_links (
			extension_name, workspace_id, origin_path, bundle_generation, linked_at
		) VALUES ('test.extension', 'home-workspace', '/tmp/test-extension', '1', ?)`, args: []any{phase0FixtureTime}},
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatalf("seed phase0 fixture %s error = %v", statement.name, err)
		}
	}
}

func assertPhase0HomeWorkspaceDisposition(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	stringCases := []struct {
		name  string
		query string
		want  string
	}{
		{
			name:  "session scope",
			query: `SELECT scope || ':' || workspace_id FROM sessions WHERE id = 'home-session'`,
			want:  "global:",
		},
		{
			name:  "prompt admission",
			query: `SELECT workspace_id FROM session_prompt_admissions WHERE id = 'home-admission'`,
			want:  "",
		},
		{
			name:  "session health",
			query: `SELECT workspace_id FROM session_health WHERE session_id = 'home-session'`,
			want:  "",
		},
		{
			name:  "task scope",
			query: `SELECT scope || ':' || coalesce(workspace_id, '') FROM tasks WHERE id = 'home-task'`,
			want:  "global:",
		},
		{name: "task run", query: `SELECT coalesce(workspace_id, '') FROM task_runs WHERE id = 'home-run'`, want: ""},
		{
			name:  "automation job",
			query: `SELECT scope || ':' || coalesce(workspace_id, '') FROM automation_jobs WHERE id = 'home-job'`,
			want:  "global:",
		},
		{
			name:  "automation trigger",
			query: `SELECT scope || ':' || coalesce(workspace_id, '') FROM automation_triggers WHERE id = 'home-trigger'`,
			want:  "global:",
		},
		{
			name:  "automation suggestion",
			query: `SELECT coalesce(workspace_id, '') FROM automation_suggestions WHERE id = 'home-suggestion'`,
			want:  "",
		},
		{
			name:  "bridge instance",
			query: `SELECT scope || ':' || coalesce(workspace_id, '') FROM bridge_instances WHERE id = 'home-bridge'`,
			want:  "global:",
		},
		{name: "loop config", query: `SELECT workspace_id FROM loop_config WHERE loop_name = 'home-loop'`, want: ""},
		{
			name:  "soul snapshot",
			query: `SELECT workspace_id FROM agent_soul_snapshots WHERE id = 'home-soul-snapshot'`,
			want:  "",
		},
		{
			name:  "heartbeat snapshot",
			query: `SELECT workspace_id FROM agent_heartbeat_snapshots WHERE id = 'home-heartbeat-snapshot'`,
			want:  "",
		},
		{name: "tool grant", query: `SELECT workspace_id FROM tool_approval_grants WHERE id = 'home-grant'`, want: ""},
		{
			name:  "dead entity",
			query: `SELECT workspace_id FROM dead_entities WHERE entity_id = 'dead-extension'`,
			want:  "",
		},
		{
			name:  "pending approval",
			query: `SELECT coalesce(workspace_id, '') FROM tool_approval_pending WHERE approval_id = 'apr_home'`,
			want:  "",
		},
		{
			name:  "palette usage",
			query: `SELECT workspace_id FROM cmd_palette_usage WHERE command_id = 'home.command'`,
			want:  "",
		},
		{name: "event summary", query: `SELECT workspace_id FROM event_summaries WHERE id = 'home-summary'`, want: ""},
		{name: "token usage", query: `SELECT workspace_id FROM token_usage_daily WHERE day = '2026-08-21'`, want: ""},
		{
			name:  "network channel",
			query: `SELECT workspace_id FROM network_channels WHERE channel = 'general'`,
			want:  "",
		},
		{name: "network audit", query: `SELECT workspace_id FROM network_audit_log WHERE id = 'home-audit'`, want: ""},
		{
			name:  "task coordination",
			query: `SELECT workspace_id FROM task_network_coordination WHERE task_id = 'home-task'`,
			want:  "",
		},
		{
			name:  "notification cursor",
			query: `SELECT scope_kind || ':' || workspace_id FROM notification_cursors WHERE consumer_id = 'consumer'`,
			want:  "global:",
		},
	}
	for _, testCase := range stringCases {
		var got string
		if err := db.QueryRowContext(ctx, testCase.query).Scan(&got); err != nil {
			t.Fatalf("query %s error = %v", testCase.name, err)
		}
		if got != testCase.want {
			t.Fatalf("%s = %q, want %q", testCase.name, got, testCase.want)
		}
	}

	var usageCount, usageLastUsedAt, usageUpdatedAt int64
	var usageWeight float64
	if err := db.QueryRowContext(ctx, `SELECT use_count, frecency_weight, last_used_at, updated_at
		FROM cmd_palette_usage WHERE workspace_id = '' AND command_id = 'home.command'`).Scan(
		&usageCount, &usageWeight, &usageLastUsedAt, &usageUpdatedAt,
	); err != nil {
		t.Fatalf("query merged command palette usage error = %v", err)
	}
	if usageCount != 8 || usageWeight != 4 || usageLastUsedAt != 20 || usageUpdatedAt != 10 {
		t.Fatalf("merged command palette usage = (%d, %v, %d, %d), want (8, 4, 20, 10)",
			usageCount, usageWeight, usageLastUsedAt, usageUpdatedAt)
	}

	var queryWeight float64
	var queryLastUsedAt int64
	if err := db.QueryRowContext(ctx, `SELECT weight, last_used_at FROM cmd_palette_query_hits
		WHERE workspace_id = '' AND query = 'home' AND command_id = 'home.command'`).Scan(
		&queryWeight, &queryLastUsedAt,
	); err != nil {
		t.Fatalf("query merged command palette hit error = %v", err)
	}
	if queryWeight != 6 || queryLastUsedAt != 20 {
		t.Fatalf("merged command palette hit = (%v, %d), want (6, 20)", queryWeight, queryLastUsedAt)
	}
	assertSQLInt64(ctx, t, db, `SELECT pinned_at FROM cmd_palette_pins
		WHERE workspace_id = '' AND command_id = 'home.command'`, 5)

	var inputTokens, outputTokens, totalTokens, turnCount int64
	var totalCost float64
	var currency, costStatus, costSource, usageTimestamp string
	if err := db.QueryRowContext(ctx, `SELECT input_tokens, output_tokens, total_tokens, total_cost,
		cost_currency, cost_status, cost_source, turn_count, updated_at
		FROM token_usage_daily WHERE day = '2026-08-21' AND workspace_id = '' AND agent_name = 'default'`).Scan(
		&inputTokens, &outputTokens, &totalTokens, &totalCost, &currency, &costStatus, &costSource,
		&turnCount, &usageTimestamp,
	); err != nil {
		t.Fatalf("query merged token usage error = %v", err)
	}
	if inputTokens != 9 || outputTokens != 14 || totalTokens != 23 || totalCost != 1.25 ||
		currency != "USD" || costStatus != "unknown" || costSource != "none" || turnCount != 3 ||
		usageTimestamp != phase0FixtureTime {
		t.Fatalf(
			"merged token usage = (%d, %d, %d, %v, %q, %q, %q, %d, %q), want preserved aggregate",
			inputTokens,
			outputTokens,
			totalTokens,
			totalCost,
			currency,
			costStatus,
			costSource,
			turnCount,
			usageTimestamp,
		)
	}

	var cursorSequence int64
	var deliveryID, deliveredAt, lastError, cursorUpdatedAt string
	if err := db.QueryRowContext(ctx, `SELECT last_sequence, last_delivery_id, last_delivered_at, last_error, updated_at
		FROM notification_cursors
		WHERE scope_kind = 'global' AND workspace_id = '' AND consumer_id = 'consumer'
		AND stream_name = 'events' AND subject_id = ''`).Scan(
		&cursorSequence, &deliveryID, &deliveredAt, &lastError, &cursorUpdatedAt,
	); err != nil {
		t.Fatalf("query merged notification cursor error = %v", err)
	}
	if cursorSequence != 11 || deliveryID != "aggregate-delivery" || deliveredAt != "2026-08-22T12:00:00Z" ||
		lastError != "aggregate-error" || cursorUpdatedAt != "2026-08-22T12:00:00Z" {
		t.Fatalf("merged notification cursor = (%d, %q, %q, %q, %q), want latest aggregate cursor",
			cursorSequence, deliveryID, deliveredAt, lastError, cursorUpdatedAt)
	}

	assertSQLInt64(ctx, t, db, `SELECT COUNT(*) FROM workspaces WHERE id = 'home-workspace'`, 0)
	assertSQLInt64(
		ctx,
		t,
		db,
		`SELECT COUNT(*) FROM workspace_network_coordination WHERE workspace_id = 'home-workspace'`,
		0,
	)
	assertSQLInt64(ctx, t, db, `SELECT COUNT(*) FROM extension_env_bindings WHERE workspace_id = 'home-workspace'`, 0)
	assertSQLInt64(ctx, t, db, `SELECT COUNT(*) FROM extension_dev_links WHERE workspace_id = 'home-workspace'`, 0)
	assertNoForeignKeyViolations(ctx, t, db)
}

func assertPhase0RebuiltGuards(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()

	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (
		id, agent_name, scope, workspace_id, state, created_at, updated_at
	) VALUES ('phase0-empty-workspace-session', 'default', 'global', '', 'idle', ?, ?)`,
		phase0FixtureTime, phase0FixtureTime,
	); err != nil {
		t.Fatalf("insert phase0 empty-workspace sentinel session error = %v", err)
	}

	for _, testCase := range []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{
			name: "session insert workspace guard",
			query: `INSERT INTO sessions (
				id, agent_name, scope, workspace_id, state, created_at, updated_at
			) VALUES ('phase0-missing-workspace-session', 'default', 'workspace', 'missing-workspace', 'idle', ?, ?)`,
			args: []any{phase0FixtureTime, phase0FixtureTime}, want: "workspace not found",
		},
		{
			name: "session update workspace guard",
			query: `UPDATE sessions SET workspace_id = 'missing-workspace'
				WHERE id = 'phase0-empty-workspace-session'`,
			want: "workspace not found",
		},
		{
			name: "task coordination insert workspace guard",
			query: `INSERT INTO task_network_coordination (
				task_id, workspace_id, enabled, revision, updated_at, updated_by
			) VALUES ('phase0-missing-task', 'missing-workspace', 1, 1, ?, 'phase0')`,
			args: []any{phase0FixtureTime}, want: "workspace not found",
		},
		{
			name:  "task coordination update workspace guard",
			query: `UPDATE task_network_coordination SET workspace_id = 'missing-workspace' WHERE task_id = 'home-task'`,
			want:  "workspace not found",
		},
		{
			name: "approval grant insert workspace guard",
			query: `INSERT INTO tool_approval_grants (
				id, workspace_id, agent_name, tool_id, decision, created_at, last_used_at
			) VALUES ('phase0-missing-grant', 'missing-workspace', 'default', 'test_tool', 'allow', ?, ?)`,
			args: []any{phase0FixtureTime, phase0FixtureTime}, want: "workspace not found",
		},
		{
			name:  "approval grant update workspace guard",
			query: `UPDATE tool_approval_grants SET workspace_id = 'missing-workspace' WHERE id = 'home-grant'`,
			want:  "workspace not found",
		},
		{
			name: "session archive insert guard",
			query: `INSERT INTO sessions (
				id, agent_name, scope, workspace_id, state, archived_at, created_at, updated_at
			) VALUES ('phase0-archived-session', 'default', 'global', '', 'idle', ?, ?, ?)`,
			args: []any{phase0FixtureTime, phase0FixtureTime, phase0FixtureTime}, want: "session is archived",
		},
		{
			name:  "session archive update guard",
			query: `UPDATE sessions SET archived_at = ? WHERE id = 'phase0-empty-workspace-session'`,
			args:  []any{phase0FixtureTime}, want: "session is archived",
		},
	} {
		if _, err := db.ExecContext(ctx, testCase.query, testCase.args...); err == nil ||
			!strings.Contains(err.Error(), testCase.want) {
			t.Fatalf("%s error = %v, want %q", testCase.name, err, testCase.want)
		}
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO task_run_terminal_commands (
		command_id, run_id, task_id, workspace_id, kind, phase, source_status,
		source_session_id, source_claim_token_hash, intent_json, actor_json,
		command_at, admitted_at, updated_at
	) VALUES (
		'phase0-terminal-command', 'home-run', 'home-task', '', 'needs_attention', 'admitted', 'queued',
		'', '', '{}', '{}', ?, ?, ?
	)`, phase0FixtureTime, phase0FixtureTime, phase0FixtureTime); err != nil {
		t.Fatalf("insert phase0 terminal command error = %v", err)
	}
	const phase0TerminalCommandGuardMessage = "task run terminal command in progress"
	for _, testCase := range []struct {
		name  string
		query string
	}{
		{name: "terminal command update guard", query: `UPDATE task_runs SET status = 'claimed' WHERE id = 'home-run'`},
		{name: "terminal command delete guard", query: `DELETE FROM task_runs WHERE id = 'home-run'`},
	} {
		if _, err := db.ExecContext(ctx, testCase.query); err == nil ||
			!strings.Contains(err.Error(), phase0TerminalCommandGuardMessage) {
			t.Fatalf("%s error = %v, want %q", testCase.name, err, phase0TerminalCommandGuardMessage)
		}
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM task_run_terminal_commands
		WHERE command_id = 'phase0-terminal-command'`); err != nil {
		t.Fatalf("delete phase0 terminal command fixture error = %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions
		WHERE id = 'phase0-empty-workspace-session'`); err != nil {
		t.Fatalf("delete phase0 empty-workspace sentinel fixture error = %v", err)
	}
}

func createHistoricalGlobalSchemaFixture(ctx context.Context, t *testing.T, path string) {
	t.Helper()

	legacyDB, err := sql.Open(sqliteDriverName, path)
	if err != nil {
		t.Fatalf("sql.Open(pre-cut fixture) error = %v", err)
	}
	legacyClosed := false
	t.Cleanup(func() {
		if legacyClosed {
			return
		}
		if err := legacyDB.Close(); err != nil {
			t.Fatalf("Close(pre-cut fixture cleanup) error = %v", err)
		}
	})
	migrationFS, err := fs.Sub(globalschema.Files, "migrations")
	if err != nil {
		t.Fatalf("fs.Sub(global migrations) error = %v", err)
	}
	provider, err := goose.NewProvider(
		goose.DialectSQLite3,
		legacyDB,
		migrationFS,
		goose.WithTableName(globalMigrationVersionTable),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatalf("goose.NewProvider(pre-cut fixture) error = %v", err)
	}
	if _, err := provider.UpTo(ctx, 1); err != nil {
		t.Fatalf("provider.UpTo(pre-cut fixture, 1) error = %v", err)
	}

	statements := []struct {
		name string
		sql  string
	}{
		{
			name: "workspace",
			sql: `INSERT INTO workspaces (
				id, root_dir, name, created_at, updated_at
			) VALUES (
				'ws-precut', '/tmp/compozy-precut', 'precut',
				'2026-07-13T10:00:00Z', '2026-07-13T10:00:00Z'
			)`,
		},
		{
			name: "session",
			sql: `INSERT INTO sessions (
				id, agent_name, workspace_id, channel, state, created_at, updated_at
			) VALUES (
				'sess-precut', 'coder', 'ws-precut', 'coord-run-precut', 'stopped',
				'2026-07-13T10:01:00Z', '2026-07-13T10:02:00Z'
			)`,
		},
		{
			name: "task",
			sql: `INSERT INTO tasks (
				id, scope, workspace_id, network_channel, title, status,
				created_by_kind, created_by_ref, origin_kind, origin_ref, created_at, updated_at
			) VALUES (
				'task-precut', 'workspace', 'ws-precut', 'coord-run-precut', 'Pre-cut task', 'completed',
				'daemon', 'scheduler', 'daemon', 'scheduler',
				'2026-07-13T10:03:00Z', '2026-07-13T10:04:00Z'
			)`,
		},
		{
			name: "task run",
			sql: `INSERT INTO task_runs (
				id, task_id, status, attempt, origin_kind, origin_ref,
				network_channel, coordination_channel_id, loop_run_id, queued_at
			) VALUES (
				'run-precut', 'task-precut', 'completed', 1, 'daemon', 'scheduler',
				'coord-run-precut', 'coord-run-precut', 'loop-precut', '2026-07-13T10:05:00Z'
			)`,
		},
		{
			name: "queued loop worker",
			sql: `INSERT INTO task_runs (
				id, task_id, status, attempt, origin_kind, origin_ref, run_kind,
				loop_run_id, metadata_json, queued_at
			) VALUES (
				'run-precut-loop-worker', 'task-precut', 'queued', 1, 'daemon', 'loop', 'worker',
				'loop-precut', '{"generation":1,"node_id":"work","item_index":0}',
				'2026-07-13T10:05:00Z'
			)`,
		},
		{
			name: "queued loop coordinator",
			sql: `INSERT INTO task_runs (
				id, task_id, status, attempt, origin_kind, origin_ref, run_kind,
				loop_run_id, queued_at
			) VALUES (
				'run-precut-loop-coordinator', 'task-precut', 'queued', 1, 'daemon', 'loop', 'coordinator',
				'loop-precut', '2026-07-13T10:05:00Z'
			)`,
		},
		{
			name: "delegated loop automation run",
			sql: `INSERT INTO automation_runs (
				id, status, attempt, loop_run_id, metadata_json
			) VALUES (
				'automation-precut-loop', 'delegated', 1, 'loop-precut', '{}'
			)`,
		},
		{
			name: "loop run",
			sql: `INSERT INTO loop_runs (
				id, workspace_id, loop_name, status, last_progress_at, inputs_json
			) VALUES (
				'loop-precut', 'ws-precut', 'precut-loop', 'done',
				'2026-07-13T10:06:00Z', '{}'
			)`,
		},
		{
			name: "loop definition snapshot",
			sql: `INSERT INTO loop_definition_snapshots (
				workspace_id, definition_digest, definition_version, definition_json, byte_size, created_at, last_used_at
			) VALUES (
				'ws-precut', 'digest-precut', 1, '{"kind":"loop"}', 15,
				'2026-07-13T10:06:00Z', '2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop configuration",
			sql: `INSERT INTO loop_config (workspace_id, loop_name, enabled_checks_json)
				VALUES ('ws-precut', 'precut-loop', '{"input-default":true}')`,
		},
		{
			name: "loop output blob",
			sql: `INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
				VALUES ('blob-precut', '{"result":"old"}', 16, '2026-07-13T10:06:00Z', '2026-07-13T10:06:00Z')`,
		},
		{
			name: "loop generation output",
			sql: `INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref
			) VALUES ('loop-precut', 1, 'node-precut', 0, 'succeeded', 'blob-precut')`,
		},
		{
			name: "loop gate decision",
			sql: `INSERT INTO loop_gate_decisions (
				workspace_id, loop_run_id, generation, gate_id, criterion_id, decision,
				actor_kind, actor_ref, origin_kind, origin_ref, decided_at
			) VALUES (
				'ws-precut', 'loop-precut', 1, 'gate-precut', 'criterion-precut', 'approve',
				'human', 'operator', 'cli', 'loop approve', '2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop run event",
			sql: `INSERT INTO loop_run_events (id, loop_run_id, workspace_id, seq, kind, payload_json, at)
				VALUES ('event-precut', 'loop-precut', 'ws-precut', 1, 'status_changed', '{}', '2026-07-13T10:06:00Z')`,
		},
		{
			name: "loop goal checkpoint",
			sql: `INSERT INTO loop_goal_checkpoints (
				loop_run_id, generation, node_id, phase, goal_status, turn_limit, context_nudge_ratio, updated_at
			) VALUES ('loop-precut', 1, 'node-precut', 'idle', 'active', 1, 0.8, '2026-07-13T10:06:00Z')`,
		},
		{
			name: "loop goal turn",
			sql: `INSERT INTO loop_goal_turns (
				loop_run_id, seq, generation, node_id, item_index, turn, session_id, binding_handle,
				binding_epoch, prompt_id, actor_kind, actor_id, started_at
			) VALUES (
				'loop-precut', 1, 1, 'node-precut', 0, 1, 'sess-precut', 'handle-precut',
				1, 'prompt-precut', 'daemon', 'loop', '2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop session binding",
			sql: `INSERT INTO loop_session_bindings (
				loop_run_id, handle, binding_epoch, binding_attempt_id, session_id, workspace_id,
				creation_profile_ref, policy_spec_digest, creation_digest, ownership, state, created_at, activated_at
			) VALUES (
				'loop-precut', 'handle-precut', 1, 'binding-attempt-precut', 'sess-precut', 'ws-precut',
				'profile-precut', 'policy-precut', 'creation-precut', 'run-owned', 'active',
				'2026-07-13T10:06:00Z', '2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop session cleanup",
			sql: `INSERT INTO loop_goal_session_cleanup (
				cleanup_id, workspace_id, loop_run_id, handle, binding_epoch, session_id, cause, created_at
			) VALUES (
				'cleanup-precut', 'ws-precut', 'loop-precut', 'handle-precut', 1, 'sess-precut', 'terminal',
				'2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop goal outbox",
			sql: `INSERT INTO loop_goal_session_outbox (
				event_id, workspace_id, origin_session_id, loop_run_id, cause, created_at
			) VALUES ('outbox-precut', 'ws-precut', 'sess-precut', 'loop-precut', 'start', '2026-07-13T10:06:00Z')`,
		},
		{
			name: "loop goal judge attempt",
			sql: `INSERT INTO loop_goal_judge_attempts (
				attempt_id, loop_run_id, generation, node_id, item_index, turn, judge_digest, status, started_at
			) VALUES (
				'judge-precut', 'loop-precut', 1, 'node-precut', 0, 1, 'judge-digest-precut', 'running',
				'2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop binding retry witness",
			sql: `INSERT INTO loop_goal_binding_retry_witnesses (
				loop_run_id, handle, failed_binding_epoch, request_digest, created_at
			) VALUES (
				'loop-precut', 'handle-precut', 1,
				'0000000000000000000000000000000000000000000000000000000000000000', '2026-07-13T10:06:00Z'
			)`,
		},
		{
			name: "loop-owned input queue entry",
			sql: `INSERT INTO session_input_queue (
				id, session_id, status, mode, text, enqueued_at, updated_at, loop_run_id
			) VALUES (
				'input-precut', 'sess-precut', 'queued', 'queue', 'obsolete loop input',
				'2026-07-13T10:06:00Z', '2026-07-13T10:06:00Z', 'loop-precut'
			)`,
		},
		{
			name: "auto-created coordination channel",
			sql: `INSERT INTO network_channels (
				workspace_id, channel, purpose, created_by, created_at, updated_at
			) VALUES (
				'ws-precut', 'coord-run-precut', 'task_run_coordination', 'scheduler',
				'2026-07-13T10:07:00Z', '2026-07-13T10:07:00Z'
			)`,
		},
		{
			name: "peer channel participant",
			sql: `INSERT INTO network_channel_participants (
				workspace_id, channel, peer_id
			) VALUES ('ws-precut', 'coord-run-precut', 'peer-a')`,
		},
		{
			name: "peer direct room",
			sql: `INSERT INTO network_direct_rooms (
				workspace_id, channel, direct_id, peer_a, peer_b, opened_at, last_activity_at
			) VALUES (
				'ws-precut', 'coord-run-precut', 'direct-precut', 'peer-a', 'peer-b',
				'2026-07-13T10:08:00Z', '2026-07-13T10:08:00Z'
			)`,
		},
		{
			name: "thread",
			sql: `INSERT INTO network_threads (
				workspace_id, channel, thread_id, root_message_id, opened_at, last_activity_at
			) VALUES (
				'ws-precut', 'coord-run-precut', 'thread-precut', 'msg-root',
				'2026-07-13T10:09:00Z', '2026-07-13T10:09:00Z'
			)`,
		},
		{
			name: "peer subscription",
			sql: `INSERT INTO network_subscriptions (
				workspace_id, channel, thread_id, peer_id, mode, created_at, updated_at
			) VALUES (
				'ws-precut', 'coord-run-precut', 'thread-precut', 'peer-a', 'full',
				'2026-07-13T10:10:00Z', '2026-07-13T10:10:00Z'
			)`,
		},
		{
			name: "peer thread participant",
			sql: `INSERT INTO network_thread_participants (
				workspace_id, channel, thread_id, peer_id, first_message_id, first_seen_at, last_seen_at
			) VALUES (
				'ws-precut', 'coord-run-precut', 'thread-precut', 'peer-a', 'msg-root',
				'2026-07-13T10:11:00Z', '2026-07-13T10:11:00Z'
			)`,
		},
		{
			name: "delivery guidance state",
			sql: `INSERT INTO network_delivery_guidance_state (
				session_id, reply_guidance_delivered, protocol_guidance_delivered, created_at, updated_at
			) VALUES (
				'sess-precut', 1, 1, '2026-07-13T10:12:00Z', '2026-07-13T10:12:00Z'
			)`,
		},
	}
	for _, statement := range statements {
		if _, err := legacyDB.ExecContext(ctx, statement.sql); err != nil {
			t.Fatalf("seed pre-cut %s error = %v", statement.name, err)
		}
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatalf("Close(pre-cut fixture) error = %v", err)
	}
	legacyClosed = true
}

func assertPostCutHistoricalGlobalSchemaFixture(t *testing.T, globalDB *GlobalDB) {
	t.Helper()

	ctx := testutil.Context(t)
	for _, table := range []string{"sessions", "archived_task_runs"} {
		assertRetainedOwnerWithoutNetwork(t, globalDB.db, table)
	}
	var loopRunCount int
	if err := globalDB.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM loop_runs`).Scan(&loopRunCount); err != nil {
		t.Fatalf("count loop_runs after lineage cut error = %v", err)
	}
	if loopRunCount != 0 {
		t.Fatalf("loop_runs row count after lineage cut = %d, want 0", loopRunCount)
	}
	for _, table := range []string{
		"loop_generation_outputs",
		"loop_gate_decisions",
		"loop_run_events",
		"loop_goal_session_outbox",
		"loop_session_cleanup",
		"loop_goal_judge_attempts",
		"loop_goal_turns",
		"loop_goal_checkpoints",
		"loop_goal_binding_retry_witnesses",
		"loop_session_bindings",
		"loop_output_blobs",
		"session_input_queue",
	} {
		var count int
		if err := globalDB.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("count %s after lineage cut error = %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s row count after lineage cut = %d, want 0", table, count)
		}
	}
	var loopRunID sql.NullString
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT loop_run_id FROM archived_task_runs WHERE id = 'run-precut'`,
	).Scan(&loopRunID); err != nil {
		t.Fatalf("read task run loop link after lineage cut error = %v", err)
	}
	if loopRunID.Valid {
		t.Fatalf("task run loop_run_id after lineage cut = %q, want NULL", loopRunID.String)
	}
	for _, orphanID := range []string{"run-precut-loop-worker", "run-precut-loop-coordinator"} {
		var count int
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM archived_task_runs WHERE id = ?`,
			orphanID,
		).Scan(&count); err != nil {
			t.Fatalf("count obsolete loop task run %q error = %v", orphanID, err)
		}
		if count != 0 {
			t.Fatalf("obsolete loop task run %q count = %d, want 0", orphanID, count)
		}
	}
	var delegatedOrphanCount int
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM automation_runs WHERE id = 'automation-precut-loop'`,
	).Scan(&delegatedOrphanCount); err != nil {
		t.Fatalf("count obsolete delegated loop automation run error = %v", err)
	}
	if delegatedOrphanCount != 0 {
		t.Fatalf("obsolete delegated loop automation run count = %d, want 0", delegatedOrphanCount)
	}
	var definitionJSON string
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT definition_json FROM loop_definition_snapshots
		 WHERE workspace_id = 'ws-precut' AND definition_digest = 'digest-precut'`,
	).Scan(&definitionJSON); err != nil {
		t.Fatalf("read preserved loop definition snapshot error = %v", err)
	}
	if definitionJSON != `{"kind":"loop"}` {
		t.Fatalf("preserved definition snapshot = %q, want loop definition", definitionJSON)
	}
	var loopConfig string
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT enabled_checks_json FROM loop_config
		 WHERE workspace_id = 'ws-precut' AND loop_name = 'precut-loop'`,
	).Scan(&loopConfig); err != nil {
		t.Fatalf("read preserved loop configuration error = %v", err)
	}
	if loopConfig != `{"input-default":true}` {
		t.Fatalf("preserved loop configuration = %q, want configured checks", loopConfig)
	}
	assertTableExcludesColumns(t, globalDB.db, "sessions", []string{"channel"})
	assertTableExcludesColumns(t, globalDB.db, "archived_tasks", []string{"network_channel"})
	assertTableExcludesColumns(t, globalDB.db, "archived_task_runs", []string{"coordination_channel_id"})
	sessions, err := globalDB.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		ID:        "sess-precut",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("ListSessions(pre-cut history) error = %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "sess-precut" {
		t.Fatalf("ListSessions(pre-cut history) = %#v, want retained historical session", sessions)
	}
	var archivedRunID string
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT id FROM archived_task_runs WHERE id = 'run-precut'`,
	).Scan(&archivedRunID); err != nil {
		t.Fatalf("read archived_task_runs(pre-cut history) error = %v", err)
	}
	if archivedRunID != "run-precut" {
		t.Fatalf("archived_task_runs id = %q, want retained historical run", archivedRunID)
	}
	if _, err := globalDB.GetLoopRun(
		ctx,
		looppkg.WorkspaceID("ws-precut"),
		looppkg.RunID("loop-precut"),
	); !errors.Is(
		err,
		looppkg.ErrRunNotFound,
	) {
		t.Fatalf("GetLoopRun(pre-lineage history) error = %v, want ErrRunNotFound", err)
	}
}

func assertRetainedOwnerWithoutNetwork(t *testing.T, db *sql.DB, table string) {
	t.Helper()
	assertTableExcludesColumns(
		t,
		db,
		table,
		[]string{"network_spec_json", "network_mode", "network_channel", "network_source"},
	)
	if table != "sessions" && table != "archived_task_runs" {
		t.Fatalf("unsupported owner table %q", table)
	}
	var count int
	if err := db.QueryRowContext(testutil.Context(t), "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("%s retained owner count = %d, want 1", table, count)
	}
}

func seedMemoryRetirementKeptState(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO workspaces (id,root_dir,name,add_dirs,created_at,updated_at) VALUES ('retirement-ws','/retirement','Retirement','[]','2026-10-07','2026-10-07')`,
		`INSERT INTO sessions (id,profile_id,agent_name,scope,workspace_id,state,session_type,spawn_role,parent_session_id,attention_revision,pending_permission_count,created_at,updated_at) VALUES
		('kept-user','00000000000000000000000000','coder','workspace','retirement-ws','stopped','user',NULL,NULL,7,0,'2026-10-07','2026-10-07'),
		('retired-dream','00000000000000000000000000','coder','workspace','retirement-ws','stopped','dream',NULL,NULL,3,1,'2026-10-07','2026-10-07'),
		('retired-extractor','00000000000000000000000000','coder','workspace','retirement-ws','stopped','user','memory-extractor','kept-user',4,1,'2026-10-07','2026-10-07'),
		('retired-checkpoint','00000000000000000000000000','coder','workspace','retirement-ws','stopped','user','checkpoint-summary','kept-user',4,1,'2026-10-07','2026-10-07'),
		('retired-checkpoint-dream','00000000000000000000000000','coder','workspace','retirement-ws','stopped','dream','checkpoint-summary','kept-user',4,1,'2026-10-07','2026-10-07'),
		('kept-reviewer','00000000000000000000000000','coder','workspace','retirement-ws','stopped','user','reviewer','kept-user',0,0,'2026-10-07','2026-10-07'),
		('kept-title','00000000000000000000000000','coder','workspace','retirement-ws','stopped','user','auto-title','kept-user',0,0,'2026-10-07','2026-10-07')`,
		`INSERT INTO tasks (id,profile_id,scope,workspace_id,title,status,created_by_kind,created_by_ref,origin_kind,origin_ref,created_at,updated_at) VALUES ('kept-task','00000000000000000000000000','workspace','retirement-ws','Keep task','open','daemon','daemon','daemon','daemon','2026-10-07','2026-10-07')`,
		`INSERT INTO loop_runs (id,profile_id,workspace_id,loop_name,status,last_progress_at,inputs_json) VALUES ('kept-loop','00000000000000000000000000','retirement-ws','kept','done','2026-10-07','{}')`,
		`INSERT INTO agent_soul_revisions (id,workspace_id,agent_name,source_path,action,created_at) VALUES ('kept-soul','retirement-ws','coder','SOUL.md','put','2026-10-07')`,
		`INSERT INTO automation_triggers (id,profile_id,scope,name,agent_name,prompt,event,retry,fire_limit,created_at,updated_at) VALUES ('kept-trigger','00000000000000000000000000','global','Kept','coder','Keep','session.created','{}','{}','2026-10-07','2026-10-07')`,
	} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("seed kept state: %v", err)
		}
	}
	for _, id := range []string{"retired-dream", "retired-extractor", "retired-checkpoint", "retired-checkpoint-dream"} {
		for _, statement := range []string{
			`INSERT INTO session_health (session_id,workspace_id,agent_name,state,health,active_prompt,attachable,eligible_for_wake,updated_at) VALUES (?,'retirement-ws','coder','stopped','healthy',0,1,0,'2026-10-07')`,
			`INSERT INTO token_stats (id,session_id,agent_name,input_tokens,output_tokens,updated_at) VALUES (?,?,'coder',21,8,'2026-10-07')`,
			`INSERT INTO permission_log (id,session_id,agent_name,action,resource,decision,policy_used,timestamp) VALUES (?,?,'coder','read','file','allow','policy','2026-10-07')`,
			`INSERT INTO session_pending_interactions (interaction_id,session_id,kind,provider_request_id,status,created_at) VALUES (?,?,'permission','request','pending','2026-10-07')`,
			`INSERT INTO session_prompt_admissions (id,workspace_id,session_id,message_id,idempotency_key,operation,fingerprint_version,request_fingerprint,state,turn_id,event_id,created_at,updated_at) VALUES (?,'retirement-ws',?,'message','key','prompt','v1','fingerprint','reserved','turn','event','2026-10-07','2026-10-07')`,
			`INSERT INTO session_input_queue (id,session_id,prompt_admission_id,status,mode,text,enqueued_at,updated_at) VALUES (?,?,?,'queued','queue','prompt','2026-10-07','2026-10-07')`,
			`INSERT INTO session_input_clear_traces (entry_id,session_id,turn_id,actor_kind,actor_id,queue_generation,created_at) VALUES (?,?,'turn','user','operator',0,'2026-10-07')`,
			`INSERT INTO agent_heartbeat_wake_state (workspace_id,agent_name,session_id,last_result,updated_at) VALUES ('retirement-ws',?,?,'sent','2026-10-07')`,
		} {
			args := make([]any, strings.Count(statement, "?"))
			for i := range args {
				args[i] = id
			}
			if _, err := db.ExecContext(t.Context(), statement, args...); err != nil {
				t.Fatalf("seed session dependent %s: %v", statement, err)
			}
		}
	}
	if _, err := db.ExecContext(
		t.Context(),
		`INSERT INTO agent_heartbeat_wake_events (id,workspace_id,agent_name,session_id,source,result,reason,created_at,expires_at) VALUES ('retired-wake','retirement-ws','coder','retired-dream','manual','sent','wake_sent','2026-10-07','2026-10-08'), ('retired-checkpoint-wake','retirement-ws','coder','retired-checkpoint','manual','sent','wake_sent','2026-10-07','2026-10-08')`,
	); err != nil {
		t.Fatal(err)
	}
}

func seedMemoryRetirementStream(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO memory_catalog_entries (id,scope,type,slug,filename,content_hash,mtime_ms,indexed_at,updated_at) VALUES ('file','profile','project','fixture','project_fixture.md','hash',1,1,'2026-10-07')`,
		`INSERT INTO memory_chunks (id,file_id,content,content_hash,start_line,end_line,indexed_at) VALUES ('chunk','file','Remember','hash',1,1,1)`,
		`INSERT INTO memory_recall_signals (chunk_id,updated_at) VALUES ('chunk',1)`,
		`INSERT INTO memory_catalog_state (key,value) VALUES ('fixture','value')`,
		`INSERT INTO memory_consolidations (id,scope,started_at,status) VALUES ('consolidation','profile',1,'running')`,
		`INSERT INTO memory_decisions (id,candidate_hash,idempotency_key,frontmatter_hash,scope,op,target_filename,confidence,source,rule_trace,decided_at) VALUES ('pending','hash','key','hash','profile','add','project_fixture.md',1,'rule','trace',1)`,
		`INSERT INTO memory_events (op,actor_kind,ts_ms) VALUES ('memory.write.committed','user',1)`,
		`UPDATE memory_maintenance_ops SET status='pending' WHERE op='move_global_dir'`,
	} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatalf("seed memory stream: %v", err)
		}
	}
}

func memoryRetirementRows(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var result [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		result = append(result, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	contents, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func TestGlobalDBAlwaysOnUnifiedMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve populated 00256 rows and enforce the new constraints", func(t *testing.T) {
		t.Parallel()
		seedCtx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00257_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range []string{
			`INSERT INTO agent_instances (id, profile_id, agent_name, state, created_by_kind, created_by_id, created_at, updated_at)
		 VALUES ('i', '` + store.DefaultProfileID + `', 'coder', 'active', 'human', 'me', '2026-12-01', '2026-12-01')`,
			`INSERT INTO agent_instance_reports (id, instance_id, source_key, kind, payload, created_at) VALUES
		 ('old', 'i', 'legacy', 'proposal', '{}', '2026-12-01'),
		 ('new', 'i', 'check', 'proposal', '{"picks_tracked":true}', '2026-12-02'),
		 ('skill', 'i', 'skill_review:1', 'proposal', '{"picks_tracked":true}', '2026-12-03')`,
			`INSERT INTO agent_instance_proposal_picks (report_id, proposal_index, instance_id, actor, target_session_id, picked_at)
		 VALUES ('new', 0, 'i', 'operator', 'main', '2026-12-02')`,
			`INSERT INTO automation_jobs (id, profile_id, scope, name, agent_name, prompt, schedule, retry, fire_limit, created_at, updated_at)
		 VALUES ('j', '` + store.DefaultProfileID + `', 'global', 'daily', 'coder', 'read', '{"mode":"cron"}', '{}', '{}', '2026-12-01', '2026-12-01')`,
			`INSERT INTO agent_instance_events (id, instance_id, trigger_id, run_id, summary, received_at)
		 VALUES ('event', 'i', 'trigger', 'run', 'change', '2026-12-02')`,
			`INSERT INTO agent_instance_check_tool_calls (instance_id, occurrence_id, seq, tool_id, backend, access,
		 decision, outcome, effect, error_code, created_at, updated_at)
		 VALUES ('i', 'check', 1, 'read', 'native', 'read', 'allowed', 'error', 'none', 'timeout', '2026-12-02', '2026-12-02')`,
			`INSERT INTO agent_heartbeat_wake_events (id, workspace_id, agent_name, source, result, reason, created_at, expires_at)
		 VALUES ('wake', '', 'coder', 'instance_check', 'reported', 'reported', '2026-12-02', '2099-01-01')`,
		} {
			if _, err := prior.ExecContext(seedCtx, statement); err != nil {
				t.Fatal(errors.Join(err, prior.Close()))
			}
		}
		target, err := telemetrydb.Open(seedCtx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(errors.Join(err, prior.Close()))
		}
		bindErr := bindTelemetryDestination(seedCtx, prior, target.DB())
		if err := errors.Join(bindErr, target.Close(seedCtx), prior.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		// Verification starts after the upgrade acquires its slot and completes the replay.
		ctx := globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := upgraded.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		db := upgraded.db
		for _, query := range []string{
			`SELECT count(*) = 3 AND sum(picks_tracked) = 1 AND max(CASE WHEN id='new' THEN picks_tracked END) = 1
		 FROM agent_instance_reports`,
			`SELECT count(*) = 1 FROM agent_instance_proposal_picks WHERE report_id='new' AND target_session_id='main'`,
			`SELECT target_kind='agent' AND prompt='read' AND schedule='{"mode":"cron"}' AND delivery_mode='check'
		 AND respect_quiet_window=1 AND required_reads='[]' FROM automation_jobs WHERE id='j'`,
			`SELECT source_kind='trigger' AND summary='change' AND attempt_count=0 AND job_id='' AND required_reads='[]'
		 FROM agent_instance_events WHERE id='event'`,
			`SELECT outcome='error' AND error_code='timeout' AND matched_read_ids='[]'
		 FROM agent_instance_check_tool_calls WHERE occurrence_id='check'`,
			`SELECT reason='reported' AND read_status='' AND unsatisfied_reads='[]' AND read_evidence='[]'
		 FROM agent_heartbeat_wake_events WHERE id='wake'`,
		} {
			var preserved bool
			if err := db.QueryRowContext(ctx, query).Scan(&preserved); err != nil || !preserved {
				t.Fatalf("upgrade lost data in %s: %v", query, err)
			}
		}
		assertAlwaysOnConstraints(t, db)
	})
}

func assertAlwaysOnConstraints(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := globalMigrationTestContext(t)
	for _, statement := range []string{
		`UPDATE automation_jobs SET target_kind='agent_instance', delivery_mode='report_always'`,
		`UPDATE agent_instance_events SET source_kind='job', job_id='j', author_grant_ceiling='unrestricted'`,
		`UPDATE agent_heartbeat_wake_events SET reason='incomplete_read', read_status='incomplete_read'`,
		`UPDATE agent_heartbeat_wake_events SET reason='scheduled_briefing'`,
		`UPDATE agent_heartbeat_wake_events SET reason='outside_active_days'`,
		`INSERT INTO agent_instance_proposal_dispositions VALUES ('new', 1, 'i', 'dismissed', NULL, 'operator', 'now')`,
		`UPDATE agent_instance_proposal_dispositions SET state='snoozed', snoozed_until='2027-01-01'`,
		`INSERT INTO agent_instance_check_previews (occurrence_id, instance_id, triage_session_id, state, created_at, expires_at)
		 VALUES ('p1', 'i', 'triage', 'running', 'now', 'later'), ('p2', 'i', 'triage', 'finished', 'now', 'later')`,
		`INSERT INTO agent_instance_job_read_status (job_id, instance_id, last_read_status, updated_at)
		 VALUES ('j', 'i', 'briefing', 'now')`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	for _, statement := range []string{
		`UPDATE automation_jobs SET target_kind='unknown'`,
		`UPDATE automation_jobs SET delivery_mode='invalid'`,
		`UPDATE automation_jobs SET respect_quiet_window=2`,
		`UPDATE automation_jobs SET required_reads='{}'`,
		`UPDATE agent_instance_events SET source_kind='other'`,
		`UPDATE agent_instance_events SET author_grant_ceiling='invalid'`,
		`UPDATE agent_instance_events SET delivery_mode='invalid'`,
		`UPDATE agent_instance_events SET respect_quiet_window=-1`,
		`UPDATE agent_instance_events SET attempt_count=-1`,
		`UPDATE agent_instance_events SET required_reads='{}'`,
		`UPDATE agent_instance_check_tool_calls SET matched_read_ids='{}'`,
		`UPDATE agent_instance_reports SET picks_tracked=2`,
		`UPDATE agent_heartbeat_wake_events SET reason='unknown'`,
		`UPDATE agent_heartbeat_wake_events SET read_status='unknown'`,
		`UPDATE agent_heartbeat_wake_events SET read_evidence='invalid'`,
		`UPDATE agent_heartbeat_wake_events SET unsatisfied_reads='invalid'`,
		`UPDATE agent_instance_proposal_dispositions SET proposal_index=-1`,
		`UPDATE agent_instance_proposal_dispositions SET state='picked'`,
		`UPDATE agent_instance_proposal_dispositions SET state='dismissed'`,
		`UPDATE agent_instance_proposal_dispositions SET snoozed_until=' '`,
		`UPDATE agent_instance_proposal_dispositions SET snoozed_until=NULL`,
		`UPDATE agent_instance_proposal_dispositions SET actor='agent'`,
		`UPDATE agent_instance_check_previews SET state='pending'`,
		`UPDATE agent_instance_check_previews SET result='unknown'`,
		`UPDATE agent_instance_check_previews SET read_status='briefing'`,
		`UPDATE agent_instance_check_previews SET required_reads='invalid'`,
		`UPDATE agent_instance_check_previews SET unsatisfied_reads='invalid'`,
		`UPDATE agent_instance_check_previews SET read_evidence='invalid'`,
		`UPDATE agent_instance_check_previews SET preview_proposals='invalid'`,
		`UPDATE agent_instance_job_read_status SET last_read_status='pending'`,
		`UPDATE agent_instance_job_read_status SET unsatisfied_reads='invalid'`,
	} {
		if _, err := db.ExecContext(
			ctx,
			statement,
		); err == nil ||
			!strings.Contains(err.Error(), "CHECK constraint failed") {
			t.Errorf("%s: want CHECK failure, got %v", statement, err)
		}
	}
	if _, err := db.ExecContext(
		ctx,
		`UPDATE agent_instance_check_previews SET state='running' WHERE occurrence_id='p2'`,
	); err == nil ||
		!strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Errorf("duplicate live triage session: %v", err)
	}
}

func TestGlobalDBProjectDeclarationMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve one backfill per existing profile and workspace across restarts", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00277_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ws := registerPrefixWorkspace(t, prior, "existing", filepath.Join(t.TempDir(), "offline"))
		const other = "01J00000000000000000000001"
		insertPrefixRow(
			t,
			prior,
			"profiles",
			map[string]any{
				"id":         other,
				"name":       "team",
				"color":      "blue",
				"emoji":      "x",
				"created_at": "2026-01-01T00:00:00Z",
			},
		)
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, prior, path), prior.Close()); err != nil {
			t.Fatal(err)
		}
		open := func() *GlobalDB {
			t.Helper()
			db, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		db := open()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db = open()
		t.Cleanup(func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		for _, id := range []string{store.DefaultProfileID, other} {
			if pending, err := db.PendingProjectBackfill(ctx, id, ws); err != nil || !pending {
				t.Fatalf("pending %s = %v, %v", id, pending, err)
			}
		}
		if err := db.InsertWorkspace(
			ctx,
			compozyworkspace.Workspace{ID: "ws_new", Name: "new", RootDir: t.TempDir()},
		); err != nil {
			t.Fatal(err)
		}
		if pending, err := db.PendingProjectBackfill(ctx, other, "ws_new"); err != nil || pending {
			t.Fatalf("new workspace pending=%v, %v", pending, err)
		}
		record := store.ProjectApproval{
			Kind:       "hook",
			Source:     ".compozy/config.toml",
			Name:       "review",
			Digest:     "original",
			ApprovedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		}
		for _, digest := range []string{"original", "edited"} {
			record.Digest = digest
			if err := db.SaveProjectApprovals(ctx, other, ws, []store.ProjectApproval{record}, true); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.ListProjectApprovals(ctx, other, ws)
		if err != nil || len(rows) != 1 || rows[0].Digest != "original" ||
			!rows[0].ApprovedAt.Equal(record.ApprovedAt) {
			t.Fatalf("rows=%v, %v", rows, err)
		}
		if pending, err := db.PendingProjectBackfill(ctx, store.DefaultProfileID, ws); err != nil || !pending {
			t.Fatalf("default profile pending=%v, %v", pending, err)
		}
		if err := db.DeleteProjectApproval(ctx, other, ws, record); err != nil {
			t.Fatal(err)
		}
		if rows, err := db.ListProjectApprovals(ctx, other, ws); err != nil || len(rows) != 0 {
			t.Fatalf("revoked=%v, %v", rows, err)
		}
	})
}

func TestGlobalDBDelegationMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve local subagents and their identity without a remote owner (IT-021)", func(t *testing.T) {
		t.Parallel()
		assertPreserveNativeSubagentMigration(t.Context(), t, "00297_schema.sql")
	})
}

func TestGlobalDBRemoteReplyInteractionMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve both revisions and remember a received question on reopen (IT-023)", func(t *testing.T) {
		t.Parallel()
		ctx := globalMigrationTestContext(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00295_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now().UTC()
		id := registerInputQueueMigrationPrefixSession(t, prior, at)
		stamp := store.FormatTimestamp(at)
		for _, watch := range []string{"finished", "open"} {
			state, revision := store.ReplyWatchArmed, 0
			if watch == "finished" {
				state, revision = store.ReplyWatchDelivered, 2
			}
			insertPrefixRow(t, prior, "session_prompt_reply_watches", map[string]any{
				"id": watch, "workspace_id": "ws-input-queue-workspace", "sender_session_id": "sender",
				"target_workspace_id": "ws-input-queue-workspace", "target_session_id": id, "message_id": watch,
				"admission_id": watch, "hop": 1, "state": state, "created_at": stamp, "role": "remote",
				"last_revision": revision, "sender_key": "cmp:source/sender",
			})
		}
		for revision := 1; revision <= 2; revision++ {
			insertPrefixRow(t, prior, "remote_reply_outbox", map[string]any{
				"watch_id":          "finished",
				"revision":          revision,
				"final":             revision == 2,
				"interim":           revision == 1,
				"outcome":           store.ReplyOutcomeCompleted,
				"reply_text":        fmt.Sprint(revision),
				"reply_truncated":   false,
				"hop":               1,
				"from_session_id":   id,
				"from_workspace_id": "ws-input-queue-workspace",
				"from_profile_id":   store.DefaultProfileID,
				"from_agent_name":   "coder",
				"from_title":        "",
				"created_at":        stamp,
			})
		}
		if err := errors.Join(bindGlobalMigrationFixtureTelemetry(ctx, prior, path), prior.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		for revision := int64(1); revision <= 2; revision++ {
			rows, err := db.ListRemoteReplyOutbox(ctx, "finished", 0, 1)
			if err != nil || len(rows) != 1 || rows[0].Revision != revision || rows[0].Interim != (revision == 1) ||
				rows[0].Final != (revision == 2) || rows[0].ReplyText != fmt.Sprint(revision) {
				t.Fatalf("revision %d: %+v, %v", revision, rows, err)
			}
			if err := db.AckRemoteReplyOutbox(ctx, "finished", revision); err != nil {
				t.Fatal(err)
			}
		}
		commit, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			SessionID: id, InteractionID: "question", Kind: store.PendingInteractionKindClarify,
			ProviderRequestID: "request", TurnID: "clarify:request", CreatedAt: at,
		})
		if err != nil || commit.Interaction == nil {
			t.Fatalf("create question: %v", err)
		}
		w, err := db.GetReplyWatch(ctx, "open")
		if err != nil {
			t.Fatal(err)
		}
		if added, err := db.DeliverRemoteInteraction(ctx, &w, commit.Interaction, "question"); err != nil || !added {
			t.Fatalf("first reply: %t, %v", added, err)
		}
		if err := db.AckRemoteReplyOutbox(ctx, w.ID, 1); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		if added, err := reopened.DeliverRemoteInteraction(
			ctx,
			&w,
			commit.Interaction,
			"question",
		); err != nil ||
			added {
			t.Fatalf("repeated reply: %t, %v", added, err)
		}
		if rows, err := reopened.ListRemoteReplyOutbox(ctx, w.ID, 0, 2); err != nil || len(rows) != 0 {
			t.Fatalf("outbox after receipt: %+v, %v", rows, err)
		}
		if err := reopened.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}
