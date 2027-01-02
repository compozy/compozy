//go:build integration

package globaldb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestOpenGlobalDBBootstrapsLoopSchemaIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should create loop schema on fresh DB and preserve it after reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)

		first, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}
		seedLoopTestWorkspaces(t, first, "ws-loop-environment")
		environment := dsl.EnvironmentSpec{Mode: dsl.EnvironmentPerRun}
		if err := first.UpsertLoopConfig(
			testutil.Context(t),
			"ws-loop-environment", store.DefaultProfileID, "delivery",
			looppkg.LoopConfig{Environment: &environment},
		); err != nil {
			t.Fatalf("UpsertLoopConfig(environment) error = %v", err)
		}
		now := time.Date(2026, time.August, 21, 10, 0, 0, 0, time.UTC)
		run := testLoopRun("looprun-artifact-identity-reopen", now, looppkg.StatusRunning)
		run.WorkspaceID = "ws-loop-environment"
		created, err := first.CreateLoopRunForStart(testutil.Context(t), run, dsl.ConcurrencyAllow)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		if _, err := first.db.ExecContext(testutil.Context(t), `INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, output_id, artifact_name, status
		) VALUES (?, 1, 'writer', 2, 'report', 'report-final.md', 'succeeded')`, created.ID); err != nil {
			t.Fatalf("insert artifact identity output error = %v", err)
		}
		assertLoopRunStateSchema(t, first)
		if err := first.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second, err := OpenGlobalDB(testutil.Context(t), path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(second) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := second.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(second cleanup) error = %v", closeErr)
			}
		})
		assertLoopRunStateSchema(t, second)
		stored, err := second.GetLoopConfig(
			testutil.Context(t), "ws-loop-environment", store.DefaultProfileID, "delivery",
		)
		if err != nil {
			t.Fatalf("GetLoopConfig(reopened environment) error = %v", err)
		}
		if stored.Environment == nil || stored.Environment.Mode != dsl.EnvironmentPerRun {
			t.Fatalf("reopened Environment = %#v, want per_run", stored.Environment)
		}
		generationOutputs, err := second.ListGenerationOutputs(
			testutil.Context(t), "ws-loop-environment", created.ID, 1,
		)
		if err != nil {
			t.Fatalf("ListGenerationOutputs(reopened) error = %v", err)
		}
		assertStoredArtifactIdentity(t, generationOutputs)
		rosterOutputs, err := second.ListLoopRosterOutputs(
			testutil.Context(t), "ws-loop-environment", created.ID,
		)
		if err != nil {
			t.Fatalf("ListLoopRosterOutputs(reopened) error = %v", err)
		}
		assertStoredArtifactIdentity(t, rosterOutputs)
	})

	t.Run("Should enforce immutable lineage and paired best-state constraints", func(t *testing.T) {
		t.Parallel()

		const (
			originConstraint = "origin IN"
			parentConstraint = "parent_generation >= 0 AND parent_generation < generation"
			bestConstraint   = "best_generation IS NULL AND best_score IS NULL"
		)
		cases := []struct {
			name              string
			query             string
			expectedErrorPart string
			includeCreatedAt  bool
		}{
			{
				name:              "Should reject an unknown generation origin",
				query:             `INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES (?, 2, 1, 'unknown', ?)`,
				expectedErrorPart: originConstraint,
				includeCreatedAt:  true,
			},
			{
				name:              "Should reject a non-predecessor generation parent",
				query:             `INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES (?, 2, 2, 'reattempt', ?)`,
				expectedErrorPart: parentConstraint,
				includeCreatedAt:  true,
			},
			{
				name:              "Should reject a half-set best state",
				query:             `UPDATE loop_runs SET best_generation = 1, best_score = NULL WHERE id = ?`,
				expectedErrorPart: bestConstraint,
			},
			{
				name:              "Should reject an out-of-range best generation",
				query:             `UPDATE loop_runs SET best_generation = 2, best_score = 0.9 WHERE id = ?`,
				expectedErrorPart: bestConstraint,
			},
		}
		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
		run := testLoopRun("looprun-schema-constraints", now, looppkg.StatusRunning)
		created, err := globalDB.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)

				args := []any{string(created.ID)}
				if tc.includeCreatedAt {
					args = append(args, now)
				}
				if _, err := globalDB.db.ExecContext(ctx, tc.query, args...); err == nil {
					t.Fatal("invalid schema state accepted, want constraint error")
				} else if !strings.Contains(err.Error(), tc.expectedErrorPart) {
					t.Fatalf("constraint error = %v, want substring %q", err, tc.expectedErrorPart)
				}
			})
		}
	})

	t.Run("Should upgrade v38 loop rows and preserve lifecycle defaults after reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00039_schema.sql"),
		)
		if err != nil {
			t.Fatalf("openGlobalMigrationPrefixDatabase() error = %v", err)
		}
		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 2, 10, 0, 0, 0, time.UTC)
		workspaceID := registerPrefixWorkspace(t, prefixDB, "loop-lifecycle-upgrade", t.TempDir())
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO loop_runs (
				id, workspace_id, loop_name, status, generation, reattempt_strategy,
				last_progress_at, inputs_json, created_at, started_at
			) VALUES (?, ?, 'delivery', 'running', 1, 'failed_only', ?, '{}', ?, ?)`,
			"run-v38",
			workspaceID,
			now,
			now,
			now,
		); err != nil {
			t.Fatalf("insert v38 loop run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO loop_generations (
				loop_run_id, generation, parent_generation, origin, created_at
			) VALUES ('run-v38', 1, 0, 'initial', ?)`,
			now,
		); err != nil {
			t.Fatalf("insert v38 generation error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref, task_run_id,
				resolved_runtime_json, goal_status, goal_turns_used, goal_turn_limit
			) VALUES ('run-v38', 1, 'goal', 0, 'succeeded', 'output-v38', 'task-v38',
				'{"model":"pinned"}', 'complete', 4, 9)`,
		); err != nil {
			t.Fatalf("insert v38 generation output error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO dead_entities (workspace_id, kind, entity_id, reason, marked_at)
			 VALUES (?, 'mcp_sidecar', 'legacy-sidecar', 'legacy reason', ?)`,
			workspaceID,
			now,
		); err != nil {
			t.Fatalf("insert v38 dead entity error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO loop_run_events (id, loop_run_id, workspace_id, seq, kind, payload_json, at)
			 VALUES ('event-v38', 'run-v38', ?, 1, 'custom_event', '{}', ?)`,
			workspaceID,
			now,
		); err != nil {
			t.Fatalf("insert v38 event error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("openGlobalMigrationUpgrade() error = %v", err)
		}
		verificationCtx := testutil.Context(t)
		assertTablesPresent(
			t,
			upgraded.db,
			"loop_node_controls",
			"loop_node_attempts",
			"loop_node_waits",
			"loop_admission_claims",
			"loop_effect_outbox",
		)
		assertTableExcludesColumns(t, upgraded.db, "loop_runs", []string{"cancel_requested", "cancel_kind"})
		assertTableHasColumn(t, upgraded.db, "loop_run_events", "delivery_key")
		assertTableSQLContains(t, upgraded.db, "loop_run_events", "'route_taken'")
		assertTableHasColumn(t, upgraded.db, "loop_node_controls", "gate_revisions_json")
		assertMigratedLoopLifecycleRows(t, upgraded.db, workspaceID)
		if _, err := upgraded.db.ExecContext(
			verificationCtx,
			`INSERT INTO loop_generations (
				loop_run_id, generation, parent_generation, origin, created_at
			) VALUES ('run-v38', 2, 1, 'requeue', ?)`,
			now,
		); err != nil {
			t.Fatalf("insert requeue generation after upgrade error = %v", err)
		}
		if _, err := upgraded.db.ExecContext(
			verificationCtx,
			`INSERT INTO dead_entities (profile_id, workspace_id, kind, entity_id, reason, marked_at)
			 VALUES (?, ?, 'loop_target', 'delivery:target', 'breaker open', ?)`,
			store.DefaultProfileID,
			workspaceID,
			now,
		); err != nil {
			t.Fatalf("insert loop_target dead entity after upgrade error = %v", err)
		}
		if _, err := upgraded.db.ExecContext(
			verificationCtx,
			`INSERT INTO dead_entities (profile_id, workspace_id, kind, entity_id, reason, marked_at)
			 VALUES (?, ?, 'invalid', 'bad-target', 'invalid', ?)`,
			store.DefaultProfileID,
			workspaceID,
			now,
		); err == nil {
			t.Fatal("invalid dead entity kind accepted after upgrade")
		}
		status, err := store.Status(verificationCtx, upgraded.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(upgraded) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		if err := upgraded.Close(verificationCtx); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		reopened, err := OpenGlobalDB(verificationCtx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened cleanup) error = %v", closeErr)
			}
		})
		assertMigratedLoopLifecycleRows(t, reopened.db, workspaceID)
		reopenedStatus, err := store.Status(verificationCtx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened) error = %v", err)
		}
		assertCompleteMigrationStream(t, reopenedStatus, MigrationStream())
	})

	t.Run("Should preserve admission claims with the prior default horizon after upgrade", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00047_schema.sql"),
		)
		if err != nil {
			t.Fatalf("openGlobalMigrationPrefixDatabase() error = %v", err)
		}
		ctx := testutil.Context(t)
		claimedAt := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		workspaceID := registerPrefixWorkspace(t, prefixDB, "upgrade", t.TempDir())
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_runs (
			id, workspace_id, loop_name, status, generation, reattempt_strategy,
			last_progress_at, inputs_json, created_at, started_at
		) VALUES ('run-pre-v47', ?, 'delivery', 'done', 1, 'failed_only', ?, '{}', ?, ?)`,
			workspaceID,
			claimedAt,
			claimedAt,
			claimedAt,
		); err != nil {
			t.Fatalf("insert pre-v47 loop run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_admission_claims (
			workspace_id, loop_name, source_key, event_key, loop_run_id, claimed_at,
			suppressed_count, last_suppressed_at
		) VALUES (?, 'delivery', 'source', 'event:42', 'run-pre-v47', ?, 2, ?)`,
			workspaceID,
			claimedAt,
			claimedAt.Add(time.Hour),
		); err != nil {
			t.Fatalf("insert pre-v47 admission claim error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("openGlobalMigrationUpgrade() error = %v", err)
		}
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		verificationCtx := testutil.Context(t)
		reopened, err := OpenGlobalDB(verificationCtx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened cleanup) error = %v", closeErr)
			}
		})
		claim, err := reopened.GetAdmissionClaim(
			verificationCtx, looppkg.WorkspaceID(workspaceID), store.DefaultProfileID, "delivery", "source", "event:42",
		)
		if err != nil {
			t.Fatalf("GetAdmissionClaim() error = %v", err)
		}
		if claim.LoopRunID != "run-pre-v47" || claim.SuppressedCount != 2 ||
			!claim.ExpiresAt.Equal(claimedAt.Add(168*time.Hour)) {
			t.Fatalf("upgraded admission claim = %#v, want preserved row with prior 168h horizon", claim)
		}
	})

	t.Run("Should repair fractional admission expiry and preserve writer timestamps after reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00059_loop_admission_claim_expiry.sql"),
		)
		if err != nil {
			t.Fatalf("openGlobalMigrationPrefixDatabase() error = %v", err)
		}
		ctx := testutil.Context(t)
		claimedAt := time.Date(2026, 8, 2, 12, 0, 0, 123456789, time.UTC)
		formattedClaimedAt := store.FormatTimestamp(claimedAt)
		workspaceID := registerPrefixWorkspace(t, prefixDB, "upgrade", t.TempDir())
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_runs (
			id, workspace_id, loop_name, status, generation, reattempt_strategy,
			last_progress_at, inputs_json, created_at, started_at
		) VALUES ('run-pre-v59', ?, 'delivery', 'done', 1, 'failed_only', ?, '{}', ?, ?)`,
			workspaceID,
			formattedClaimedAt,
			formattedClaimedAt,
			formattedClaimedAt,
		); err != nil {
			t.Fatalf("insert pre-v59 loop run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_admission_claims (
			workspace_id, loop_name, source_key, event_key, loop_run_id, claimed_at,
			expires_at, suppressed_count, last_suppressed_at
		) VALUES (?, 'delivery', 'source', 'event:fractional', 'run-pre-v59', ?, ?, 0, NULL)`,
			workspaceID,
			formattedClaimedAt,
			formattedClaimedAt,
		); err != nil {
			t.Fatalf("insert pre-v59 admission claim error = %v", err)
		}
		writerClaimedAt := time.Date(2026, 8, 2, 10, 0, 0, 123456789, time.UTC)
		writerExpiresAt := writerClaimedAt.Add(168 * time.Hour)
		writerLastSuppressedAt := writerClaimedAt.Add(time.Hour)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_runs (
			id, workspace_id, loop_name, status, generation, reattempt_strategy,
			last_progress_at, inputs_json, created_at, started_at
		) VALUES ('run-pre-v59-writer', ?, 'delivery', 'done', 1, 'failed_only', ?, '{}', ?, ?)`,
			workspaceID,
			writerClaimedAt,
			writerClaimedAt,
			writerClaimedAt,
		); err != nil {
			t.Fatalf("insert pre-v59 writer loop run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_admission_claims (
			workspace_id, loop_name, source_key, event_key, loop_run_id, claimed_at,
			expires_at, suppressed_count, last_suppressed_at
		) VALUES (?, 'delivery', 'source', 'event:writer', 'run-pre-v59-writer', ?, ?, 1, ?)`,
			workspaceID,
			writerClaimedAt,
			writerExpiresAt,
			writerLastSuppressedAt,
		); err != nil {
			t.Fatalf("insert pre-v59 admission claim error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("openGlobalMigrationUpgrade() error = %v", err)
		}
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Fatalf("Close(upgraded) error = %v", err)
		}

		verificationCtx := testutil.Context(t)
		reopened, err := OpenGlobalDB(verificationCtx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened cleanup) error = %v", closeErr)
			}
		})
		claim, err := reopened.GetAdmissionClaim(
			verificationCtx,
			looppkg.WorkspaceID(workspaceID),
			store.DefaultProfileID,
			"delivery",
			"source",
			"event:fractional",
		)
		if err != nil {
			t.Fatalf("GetAdmissionClaim() error = %v", err)
		}
		if !claim.ExpiresAt.Equal(claimedAt.Add(168 * time.Hour)) {
			t.Fatalf("ExpiresAt = %s, want %s", claim.ExpiresAt, claimedAt.Add(168*time.Hour))
		}

		deleted, err := reopened.SweepAdmissionClaims(verificationCtx, writerExpiresAt.Add(-time.Nanosecond), 10)
		if err != nil {
			t.Fatalf("SweepAdmissionClaims(before expiry) error = %v", err)
		}
		if deleted != 0 {
			t.Fatalf("SweepAdmissionClaims(before expiry) deleted = %d, want 0", deleted)
		}
		writerClaim, err := reopened.GetAdmissionClaim(
			verificationCtx,
			looppkg.WorkspaceID(workspaceID),
			store.DefaultProfileID,
			"delivery",
			"source",
			"event:writer",
		)
		if err != nil {
			t.Fatalf("GetAdmissionClaim() error = %v", err)
		}
		if !writerClaim.ClaimedAt.Equal(writerClaimedAt) || !writerClaim.ExpiresAt.Equal(writerExpiresAt) ||
			writerClaim.LastSuppressedAt == nil || !writerClaim.LastSuppressedAt.Equal(writerLastSuppressedAt) {
			t.Fatalf("upgraded admission claim = %#v, want preserved writer timestamps", writerClaim)
		}
	})

	t.Run("Should scope non-null delivery keys while allowing legacy null keys", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 2, 11, 0, 0, 0, time.UTC)
		for _, runID := range []string{"delivery-key-run-a", "delivery-key-run-b"} {
			if _, err := globalDB.CreateLoopRunForStart(
				ctx,
				testLoopRun(runID, now, looppkg.StatusRunning),
				dsl.ConcurrencyAllow,
			); err != nil {
				t.Fatalf("CreateLoopRunForStart(%s) error = %v", runID, err)
			}
		}
		insertEvent := func(id, runID string, seq int, deliveryKey any) error {
			_, execErr := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO loop_run_events (
					id, loop_run_id, workspace_id, seq, kind, payload_json, at, delivery_key
				) VALUES (?, ?, 'ws-1', ?, 'custom_event', '{}', ?, ?)`,
				id,
				runID,
				seq,
				now,
				deliveryKey,
			)
			return execErr
		}
		if err := insertEvent("event-null-1", "delivery-key-run-a", 1, nil); err != nil {
			t.Fatalf("insert first NULL delivery key error = %v", err)
		}
		if err := insertEvent("event-null-2", "delivery-key-run-a", 2, nil); err != nil {
			t.Fatalf("insert second NULL delivery key error = %v", err)
		}
		if err := insertEvent("event-key-a", "delivery-key-run-a", 3, "delivery-1"); err != nil {
			t.Fatalf("insert scoped delivery key error = %v", err)
		}
		if err := insertEvent("event-key-duplicate", "delivery-key-run-a", 4, "delivery-1"); err == nil {
			t.Fatal("duplicate delivery key accepted within one run")
		}
		if err := insertEvent("event-key-b", "delivery-key-run-b", 1, "delivery-1"); err != nil {
			t.Fatalf("insert same delivery key in another run error = %v", err)
		}
	})

	t.Run("Should enforce the closed loop event kind and JSON payload contract", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 16, 15, 0, 0, 0, time.UTC)
		created, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("route-event-schema", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		insert := func(id, kind, payload string) error {
			_, insertErr := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO loop_run_events (id, loop_run_id, workspace_id, seq, kind, payload_json, at)
				 VALUES (?, ?, ?, 1, ?, ?, ?)`,
				id,
				created.ID,
				created.WorkspaceID,
				kind,
				payload,
				now,
			)
			return insertErr
		}
		if err := insert("route-event", "route_taken", `{"generation":1}`); err != nil {
			t.Fatalf("insert route_taken error = %v", err)
		}
		if err := insert("unknown-event", "unknown", `{}`); err == nil {
			t.Fatal("unknown loop event kind accepted")
		}
		if err := insert("invalid-payload", "route_taken", `{`); err == nil {
			t.Fatal("invalid loop event payload accepted")
		}
	})

	t.Run("Should cascade run-owned lifecycle rows and retain admission claims", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		created, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("cascade-lifecycle", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		assertForeignKeysEnabled(t, globalDB.db)
		inserts := []struct {
			name  string
			query string
			args  []any
		}{
			{
				name:  "node control",
				query: `INSERT INTO loop_node_controls (loop_run_id, node_id, updated_at) VALUES (?, 'node', ?)`,
				args:  []any{created.ID, now},
			},
			{
				name: "node attempt",
				query: `INSERT INTO loop_node_attempts (
					loop_run_id, generation, node_id, attempt, disposition, started_at
				) VALUES (?, 1, 'node', 1, 'succeeded', ?)`,
				args: []any{created.ID, now},
			},
			{
				name: "node wait",
				query: `INSERT INTO loop_node_waits (
					loop_run_id, generation, node_id, kind, created_at
				) VALUES (?, 1, 'node', 'timer', ?)`,
				args: []any{created.ID, now},
			},
			{
				name: "effect outbox",
				query: `INSERT INTO loop_effect_outbox (
					loop_run_id, delivery_id, source_event_id, trigger, generation, entry_index, entry_json, created_at
				) VALUES (?, 'delivery', 'source-event', 'on_error', 1, 0, '{}', ?)`,
				args: []any{created.ID, now},
			},
			{
				name: "admission claim",
				query: `INSERT INTO loop_admission_claims (
					profile_id, workspace_id, loop_name, source_key, event_key, loop_run_id, claimed_at, expires_at
				) VALUES (?, 'ws-1', 'delivery', 'source', 'event', ?, ?, ?)`,
				args: []any{store.DefaultProfileID, created.ID, now, now.Add(7 * 24 * time.Hour)},
			},
		}
		for _, insert := range inserts {
			if _, err := globalDB.db.ExecContext(ctx, insert.query, insert.args...); err != nil {
				t.Fatalf("insert %s error = %v", insert.name, err)
			}
		}
		if _, err := globalDB.db.ExecContext(ctx, `DELETE FROM loop_runs WHERE id = ?`, created.ID); err != nil {
			t.Fatalf("delete loop run error = %v", err)
		}
		for _, table := range []string{
			"loop_node_controls",
			"loop_node_attempts",
			"loop_node_waits",
			"loop_effect_outbox",
		} {
			assertLoopLifecycleRowCount(t, globalDB.db, table, string(created.ID), 0)
		}
		assertLoopLifecycleRowCount(t, globalDB.db, "loop_admission_claims", string(created.ID), 1)
		deleted, err := globalDB.SweepAdmissionClaims(ctx, now.Add(6*24*time.Hour), 100)
		if err != nil || deleted != 0 {
			t.Fatalf("SweepAdmissionClaims(before horizon) = (%d, %v), want (0, nil)", deleted, err)
		}
		deleted, err = globalDB.SweepAdmissionClaims(ctx, now.Add(7*24*time.Hour), 100)
		if err != nil || deleted != 1 {
			t.Fatalf("SweepAdmissionClaims(at horizon) = (%d, %v), want (1, nil)", deleted, err)
		}
		assertLoopLifecycleRowCount(t, globalDB.db, "loop_admission_claims", string(created.ID), 0)
	})

	t.Run("Should add artifact identity columns without inventing legacy values", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t, path, globalMigrationPrefixBefore(t, "00081_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open v80 global database error = %v", err)
		}
		ctx := testutil.Context(t)
		now := time.Date(2026, time.August, 21, 10, 30, 0, 0, time.UTC)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, name, created_at, updated_at
		) VALUES ('ws-artifact-migration', ?, 'artifact-migration', ?, ?)`, t.TempDir(), now, now); err != nil {
			t.Fatalf("insert v80 workspace error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_runs (
			id, workspace_id, loop_name, status, reattempt_strategy, last_progress_at, inputs_json, created_at
		) VALUES ('run-artifact-migration', 'ws-artifact-migration', 'writer', 'running',
			'failed_only', ?, '{}', ?)`, now, now); err != nil {
			t.Fatalf("insert v80 loop run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, status
		) VALUES ('run-artifact-migration', 1, 'writer', 0, 'succeeded')`); err != nil {
			t.Fatalf("insert v80 generation output error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close v80 global database error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("open v81 global database error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(upgraded cleanup) error = %v", closeErr)
			}
		})
		var outputID, artifactName sql.NullString
		if err := upgraded.db.QueryRowContext(testutil.Context(t), `SELECT output_id, artifact_name
			FROM loop_generation_outputs WHERE loop_run_id = 'run-artifact-migration'`).
			Scan(&outputID, &artifactName); err != nil {
			t.Fatalf("read upgraded artifact identity error = %v", err)
		}
		if outputID.Valid || artifactName.Valid {
			t.Fatalf("upgraded legacy identity = %#v/%#v, want NULL/NULL", outputID, artifactName)
		}
	})

	t.Run("Should backfill terminal completion time only from persisted status evidence", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t, path, globalMigrationPrefixThrough(t, "00089_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open v89 global database error = %v", err)
		}
		ctx := testutil.Context(t)
		startedAt := time.Date(2026, time.August, 25, 10, 0, 0, 0, time.UTC)
		firstTerminalAt := startedAt.Add(time.Minute)
		lastTerminalAt := startedAt.Add(3 * time.Minute)
		startedAtRaw := store.FormatTimestamp(startedAt)
		if _, err := prefixDB.ExecContext(ctx, `INSERT INTO workspaces (
			id, root_dir, name, created_at, updated_at
		) VALUES ('ws-completed-at-migration', ?, 'completed-at-migration', ?, ?)`,
			t.TempDir(), startedAtRaw, startedAtRaw,
		); err != nil {
			t.Fatalf("insert v89 workspace error = %v", err)
		}
		for _, run := range []struct {
			id     string
			status looppkg.Status
		}{
			{id: "run-completed-at-evidence", status: looppkg.StatusFailed},
			{id: "run-completed-at-unknown", status: looppkg.StatusDone},
		} {
			if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_runs (
				id, profile_id, workspace_id, loop_name, status, reattempt_strategy,
				last_progress_at, inputs_json, created_at, started_at
			) VALUES (?, ?, 'ws-completed-at-migration', 'delivery', ?, 'failed_only', ?, '{}', ?, ?)`,
				run.id, store.DefaultProfileID, run.status, startedAtRaw, startedAtRaw, startedAtRaw,
			); err != nil {
				t.Fatalf("insert v89 loop run %q error = %v", run.id, err)
			}
		}
		for _, event := range []struct {
			id      string
			seq     int
			payload string
			at      time.Time
		}{
			{id: "event-completed-at-first", seq: 1, payload: `{"to":"failed"}`, at: firstTerminalAt},
			{id: "event-completed-at-live", seq: 2, payload: `{"to":"running"}`, at: startedAt.Add(2 * time.Minute)},
			{id: "event-completed-at-last", seq: 3, payload: `{"to":"failed"}`, at: lastTerminalAt},
		} {
			if _, err := prefixDB.ExecContext(ctx, `INSERT INTO loop_run_events (
				id, loop_run_id, workspace_id, seq, kind, payload_json, at
			) VALUES (?, 'run-completed-at-evidence', 'ws-completed-at-migration', ?, 'status_changed', ?, ?)`,
				event.id, event.seq, event.payload, store.FormatTimestamp(event.at),
			); err != nil {
				t.Fatalf("insert v89 status event %q error = %v", event.id, err)
			}
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close v89 global database error = %v", err)
		}

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade v89 global database error = %v", err)
		}
		// Upgrade owns its migration budget; reopen verification starts a fresh phase.
		ctx = testutil.Context(t)
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded global database error = %v", err)
		}
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("reopen upgraded global database error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close(reopened cleanup) error = %v", closeErr)
			}
		})
		withEvidence, err := reopened.GetLoopRun(
			ctx, "ws-completed-at-migration", "run-completed-at-evidence",
		)
		if err != nil {
			t.Fatalf("GetLoopRun(with evidence) error = %v", err)
		}
		if withEvidence.CompletedAt == nil || !withEvidence.CompletedAt.Equal(lastTerminalAt) {
			t.Fatalf("backfilled completed_at = %v, want %s", withEvidence.CompletedAt, lastTerminalAt)
		}
		withoutEvidence, err := reopened.GetLoopRun(
			ctx, "ws-completed-at-migration", "run-completed-at-unknown",
		)
		if err != nil {
			t.Fatalf("GetLoopRun(without evidence) error = %v", err)
		}
		if withoutEvidence.CompletedAt != nil {
			t.Fatalf("completion without evidence = %v, want nil", withoutEvidence.CompletedAt)
		}
		status, err := store.Status(ctx, reopened.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(reopened) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func assertStoredArtifactIdentity(t *testing.T, outputs []looppkg.GenerationOutput) {
	t.Helper()
	if len(outputs) != 1 {
		t.Fatalf("generation outputs = %#v, want one output", outputs)
	}
	if outputs[0].OutputID != "report" || outputs[0].ArtifactName != "report-final.md" {
		t.Fatalf("artifact identity = %q/%q, want report/report-final.md",
			outputs[0].OutputID, outputs[0].ArtifactName)
	}
}

func assertMigratedLoopLifecycleRows(t *testing.T, db *sql.DB, workspaceID string) {
	t.Helper()
	ctx := testutil.Context(t)
	var (
		status           string
		outputRef        sql.NullString
		executionID      sql.NullString
		resolvedRuntime  sql.NullString
		attempt          int
		nextAttemptAt    sql.NullTime
		firstScheduledAt sql.NullTime
		epoch            int
		goalStatus       sql.NullString
		goalTurnsUsed    sql.NullInt64
		goalTurnLimit    sql.NullInt64
	)
	if err := db.QueryRowContext(
		ctx,
		`SELECT status, output_ref, execution_id, resolved_runtime_json, attempt,
		        next_attempt_at, first_scheduled_at, epoch, goal_status, goal_turns_used, goal_turn_limit
		 FROM loop_generation_outputs
		 WHERE loop_run_id = 'run-v38' AND generation = 1 AND node_id = 'goal' AND item_index = 0`,
	).Scan(
		&status,
		&outputRef,
		&executionID,
		&resolvedRuntime,
		&attempt,
		&nextAttemptAt,
		&firstScheduledAt,
		&epoch,
		&goalStatus,
		&goalTurnsUsed,
		&goalTurnLimit,
	); err != nil {
		t.Fatalf("query migrated generation output error = %v", err)
	}
	if status != "succeeded" || outputRef.String != "output-v38" || executionID.String != "task-v38" ||
		resolvedRuntime.String != `{"model":"pinned"}` || attempt != 1 || nextAttemptAt.Valid ||
		firstScheduledAt.Valid || epoch != 0 || goalStatus.String != "complete" ||
		goalTurnsUsed.Int64 != 4 || goalTurnLimit.Int64 != 9 {
		t.Fatalf("migrated generation output lost data or defaults")
	}
	var deliveryKey sql.NullString
	if err := db.QueryRowContext(
		ctx,
		`SELECT delivery_key FROM loop_run_events WHERE id = 'event-v38'`,
	).Scan(&deliveryKey); err != nil {
		t.Fatalf("query migrated legacy event error = %v", err)
	}
	if deliveryKey.Valid {
		t.Fatalf("legacy event delivery key = %q, want NULL", deliveryKey.String)
	}
	var deadCount int
	if err := db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM dead_entities
		 WHERE workspace_id = ? AND kind = 'mcp_sidecar' AND entity_id = 'legacy-sidecar'`,
		workspaceID,
	).Scan(&deadCount); err != nil {
		t.Fatalf("query migrated dead entity error = %v", err)
	}
	if deadCount != 1 {
		t.Fatalf("migrated dead entity count = %d, want 1", deadCount)
	}
}

func assertLoopLifecycleRowCount(t *testing.T, db *sql.DB, table, runID string, want int) {
	t.Helper()
	var got int
	query := "SELECT COUNT(*) FROM " + table + " WHERE loop_run_id = ?"
	if err := db.QueryRowContext(testutil.Context(t), query, runID).Scan(&got); err != nil {
		t.Fatalf("count %s rows error = %v", table, err)
	}
	if got != want {
		t.Fatalf("%s rows = %d, want %d", table, got, want)
	}
}

func assertLoopRunStateSchema(t *testing.T, globalDB *GlobalDB) {
	t.Helper()

	assertTablesPresent(
		t,
		globalDB.db,
		"loop_runs",
		"loop_generation_outputs",
		"loop_output_blobs",
		"loop_run_events",
		"loop_definition_snapshots",
		"loop_gate_decisions",
		"loop_gate_verdicts",
		"loop_generations",
		"loop_ui_annotations",
		"loop_config",
		"loop_node_controls",
		"loop_node_attempts",
		"loop_node_waits",
		"loop_admission_claims",
		"loop_effect_outbox",
	)
	assertTableColumns(t, globalDB.db, "loop_runs", []string{
		"goal_link_id",
		"goal_request_key",
		"goal_objective_digest",
		"grant_ceiling",
		"id",
		"profile_id",
		"workspace_id",
		"loop_name",
		"status",
		"historical",
		"completion_state",
		"forked_from_run_id",
		"forked_from_generation",
		"generation",
		"reattempt_strategy",
		"last_progress_at",
		"completed_at",
		"budget_tokens",
		"budget_wall_sec",
		"budget_on_exceeded",
		"tokens_used",
		"parent_loop_run_id",
		"pause_requested",
		"inputs_json",
		"created_at",
		"iteration_cap",
		"started_by_kind",
		"started_by_ref",
		"started_origin_kind",
		"started_origin_ref",
		"started_at",
		"definition_version",
		"definition_digest",
		"active_gate_id",
		"active_human_criteria_json",
		"budget_approval_seq",
		"start_metadata_json",
		"origin_kind",
		"origin_session_id",
		"goal_cleared_at",
		"budget_version",
		"goal_context_nudge_ratio",
		"control_actor_kind",
		"control_actor_id",
		"control_requested_at",
		"origin_creation_profile_ref",
		"origin_policy_spec_digest",
		"origin_creation_digest",
		"best_generation",
		"best_score",
		"quarantined_tokens",
		"pause_reason",
	})
	assertTableExcludesColumns(
		t,
		globalDB.db,
		"loop_runs",
		[]string{"consecutive_failures", "cancel_requested", "cancel_kind"},
	)
	assertTableColumns(t, globalDB.db, "loop_generation_outputs", []string{
		"loop_run_id",
		"generation",
		"node_id",
		"item_index",
		"output_id",
		"artifact_name",
		"status",
		"output_ref",
		"execution_id",
		"child_loop_run_id",
		"resolved_runtime_json",
		"attempt",
		"next_attempt_at",
		"first_scheduled_at",
		"epoch",
		"goal_status",
		"goal_turns_used",
		"goal_turn_limit",
	})
	assertTableColumns(t, globalDB.db, "loop_output_blobs", []string{
		"output_ref",
		"payload_json",
		"byte_size",
		"created_at",
		"last_used_at",
	})
	assertTableColumns(t, globalDB.db, "loop_run_events", []string{
		"watch_seq",
		"id",
		"loop_run_id",
		"workspace_id",
		"seq",
		"kind",
		"payload_json",
		"at",
		"delivery_key",
	})
	assertTableColumns(t, globalDB.db, "loop_node_controls", []string{
		"loop_run_id",
		"node_id",
		"paused",
		"pause_actor_kind",
		"pause_actor_id",
		"pause_reason",
		"pause_rule_id",
		"pause_requested_at",
		"quarantined",
		"quarantine_entry_json",
		"quarantined_at",
		"attention_flag",
		"attention_reason",
		"attention_producer_node_id",
		"cancel_state",
		"cancel_actor_kind",
		"cancel_actor_id",
		"cancel_reason",
		"cancel_requested_at",
		"last_evidence_at",
		"death_resume_streak",
		"gate_revisions_json",
		"revision",
		"updated_at",
	})
	assertTableColumns(t, globalDB.db, "loop_node_attempts", []string{
		"loop_run_id", "generation", "node_id", "item_index", "attempt", "failure_class", "failure_code",
		"cause", "hint", "target", "disposition", "started_at", "ended_at", "next_attempt_at",
	})
	assertTableColumns(t, globalDB.db, "loop_node_waits", []string{
		"loop_run_id", "generation", "node_id", "item_index", "kind", "resume_at", "next_escalation_at",
		"escalation_cursor", "claim_state", "claimed_by_kind", "claimed_by_id", "claimed_at", "admission_failures",
		"expect_json", "ahead_payload_json", "monitor_spec_json", "issued_epoch", "created_at",
	})
	assertTableColumns(t, globalDB.db, "loop_admission_claims", []string{
		"profile_id",
		"workspace_id", "loop_name", "source_key", "event_key", "loop_run_id", "claimed_at",
		"expires_at", "suppressed_count", "last_suppressed_at",
	})
	assertTableColumns(t, globalDB.db, "loop_effect_outbox", []string{
		"loop_run_id", "delivery_id", "source_event_id", "trigger", "generation", "node_id", "item_index",
		"entry_index", "entry_json", "state", "attempts", "created_at", "delivered_at",
	})
	assertTableColumns(t, globalDB.db, "loop_definition_snapshots", []string{
		"profile_id",
		"workspace_id",
		"definition_digest",
		"definition_version",
		"definition_json",
		"byte_size",
		"created_at",
		"last_used_at",
	})
	assertTableColumns(t, globalDB.db, "loop_gate_decisions", []string{
		"workspace_id",
		"loop_run_id",
		"generation",
		"gate_id",
		"criterion_id",
		"decision",
		"actor_kind",
		"actor_ref",
		"origin_kind",
		"origin_ref",
		"note",
		"decided_at",
	})
	assertTableColumns(t, globalDB.db, "loop_gate_verdicts", []string{
		"loop_run_id",
		"generation",
		"gate_id",
		"item_index",
		"outcome",
		"score",
		"route_cause_rank",
		"blocking_issues_json",
		"criteria_json",
		"decided_at",
	})
	assertTableColumns(t, globalDB.db, "loop_generations", []string{
		"loop_run_id",
		"generation",
		"parent_generation",
		"origin",
		"created_at",
	})
	assertTableColumns(t, globalDB.db, "loop_ui_annotations", []string{
		"profile_id",
		"workspace_id",
		"loop_name",
		"node_id",
		"x",
		"y",
	})
	assertTableColumns(t, globalDB.db, "loop_config", []string{
		"profile_id",
		"workspace_id",
		"loop_name",
		"human_gate_enabled",
		"reattempt_strategy",
		"enabled_checks_json",
		"iteration_cap",
		"budget_tokens",
		"budget_wall_sec",
		"budget_on_exceeded",
		"no_progress_window",
		"fan_out_width",
		"gate_max_revisions",
		"runtime_defaults_json",
		"runtime_rules_json",
		"environment_json",
	})
	assertTableHasColumn(t, globalDB.db, "loop_executions", "kind")
	assertTableHasColumn(t, globalDB.db, "loop_executions", "loop_run_id")
	assertTableHasColumn(t, globalDB.db, "loop_executions", "tokens_used")
	assertIndexesPresent(
		t,
		globalDB.db,
		"loop_run_events",
		"idx_loop_run_events_run_seq",
		"idx_loop_run_events_watch_stream",
	)
	assertIndexesPresent(t, globalDB.db, "loop_run_events", "uq_loop_run_events_delivery")
	assertIndexesPresent(
		t,
		globalDB.db,
		"loop_node_controls",
		"idx_loop_node_controls_quarantined",
		"idx_loop_node_controls_attention",
	)
	assertIndexesPresent(
		t,
		globalDB.db,
		"loop_node_waits",
		"idx_loop_node_waits_due",
		"idx_loop_node_waits_ladder",
		"idx_loop_node_waits_state",
	)
	assertIndexesPresent(t, globalDB.db, "loop_effect_outbox", "idx_loop_effect_outbox_pending")
	assertIndexesPresent(t, globalDB.db, "loop_admission_claims", "idx_loop_admission_claims_expiry")
	assertSchemaSQLContainsNormalized(
		t,
		globalDB.db,
		"index",
		"idx_loop_run_events_run_seq",
		"ON loop_run_events(loop_run_id, seq)",
	)
	assertSchemaSQLContainsNormalized(
		t,
		globalDB.db,
		"index",
		"idx_loop_run_events_watch_stream",
		"ON loop_run_events(workspace_id, watch_seq)",
	)
	assertSchemaSQLContainsNormalized(
		t,
		globalDB.db,
		"table",
		"loop_run_events",
		"watch_seq INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT",
	)
	assertIndexSQLContains(t, globalDB.db, "uq_loop_run_events_delivery", "WHERE delivery_key IS NOT NULL")
	assertIndexesPresent(t, globalDB.db, "loop_gate_decisions", "idx_loop_gate_decisions_workspace_run")
	assertIndexesPresent(t, globalDB.db, "loop_gate_verdicts", "idx_loop_gate_verdicts_route_cause")
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_gate_verdicts_route_cause",
		"ON loop_gate_verdicts(loop_run_id, generation, route_cause_rank)",
	)
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_gate_decisions_workspace_run",
		"ON loop_gate_decisions(workspace_id, loop_run_id, generation, gate_id)",
	)
	assertIndexesPresent(t, globalDB.db, "loop_runs", "idx_loop_runs_queue_order")
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_runs_queue_order",
		"ON loop_runs(workspace_id, loop_name, status, created_at ASC, id ASC)",
	)
	assertIndexesPresent(t, globalDB.db, "loop_runs", "idx_loop_runs_catalog")
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_runs_catalog",
		"ON loop_runs(workspace_id, loop_name, created_at DESC, id DESC, status)",
	)
	assertIndexesPresent(t, globalDB.db, "loop_runs", "idx_loop_runs_profile_catalog")
	assertIndexesPresent(t, globalDB.db, "loop_executions", "uq_loop_executions_active_coordinator")
	assertIndexesPresent(
		t,
		globalDB.db,
		"loop_generation_outputs",
		"idx_loop_generation_outputs_output_ref",
		"idx_loop_generation_outputs_retry_due",
	)
	assertIndexSQLContains(
		t,
		globalDB.db,
		"uq_loop_executions_active_coordinator",
		"ON loop_executions(loop_run_id)",
	)
	assertIndexSQLContains(t, globalDB.db, "uq_loop_executions_active_coordinator", "kind = 'coordinator'")
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_generation_outputs_output_ref",
		"ON loop_generation_outputs(output_ref)",
	)
	assertIndexSQLContains(
		t,
		globalDB.db,
		"idx_loop_generation_outputs_retry_due",
		"WHERE status = 'retrying' AND next_attempt_at IS NOT NULL",
	)
	assertIndexSQLContains(
		t,
		globalDB.db,
		"uq_loop_executions_active_coordinator",
		"status IN ('queued', 'claimed', 'starting', 'running')",
	)
	assertTableSQLContains(t, globalDB.db, "loop_generation_outputs", "REFERENCES loop_runs(id) ON DELETE CASCADE")
	assertTableSQLContains(t, globalDB.db, "loop_generation_outputs", "'retrying'")
	assertTableSQLContains(t, globalDB.db, "loop_generation_outputs", "'quarantined'")
	assertTableSQLContains(t, globalDB.db, "loop_generation_outputs", "'partial'")
	assertTableSQLContains(t, globalDB.db, "loop_runs", "completion_state")
	assertTableSQLContains(t, globalDB.db, "loop_runs", "'complete','partial'")
	assertTableSQLContains(t, globalDB.db, "loop_run_events", "'branch_pruned'")
	assertTableSQLContains(t, globalDB.db, "loop_generation_outputs", "CHECK (attempt >= 1)")
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_generation_outputs",
		"PRIMARY KEY (loop_run_id, generation, node_id, item_index)",
	)
	assertTableSQLContains(t, globalDB.db, "loop_output_blobs", "PRIMARY KEY")
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_definition_snapshots",
		"PRIMARY KEY (workspace_id, profile_id, definition_digest)",
	)
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_gate_decisions",
		"REFERENCES loop_runs(id) ON DELETE CASCADE",
	)
	assertTableSQLContains(t, globalDB.db, "loop_gate_verdicts", "REFERENCES loop_runs(id) ON DELETE CASCADE")
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_gate_verdicts",
		"PRIMARY KEY (loop_run_id, generation, gate_id, item_index)",
	)
	assertTableSQLContains(t, globalDB.db, "loop_generations", "REFERENCES loop_runs(id) ON DELETE CASCADE")
	assertTableSQLContains(t, globalDB.db, "loop_generations", "PRIMARY KEY (loop_run_id, generation)")
	assertTableSQLContains(t, globalDB.db, "loop_generations", "'requeue'")
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_generations",
		"parent_generation >= 0 AND parent_generation < generation",
	)
	assertTableSQLContains(t, globalDB.db, "loop_runs", "best_generation IS NULL AND best_score IS NULL")
	assertTableSQLContains(t, globalDB.db, "loop_run_events", "'route_taken'")
	assertTableSQLContains(t, globalDB.db, "dead_entities", "'loop_target'")
	for _, table := range []string{"loop_node_controls", "loop_node_attempts", "loop_node_waits", "loop_effect_outbox"} {
		assertTableSQLContains(t, globalDB.db, table, "REFERENCES loop_runs(id) ON DELETE CASCADE")
	}
	assertSchemaSQLContainsNormalized(
		t,
		globalDB.db,
		"table",
		"loop_node_controls",
		"gate_revisions_json TEXT NOT NULL DEFAULT '{}'",
	)
	assertSchemaSQLContainsNormalized(
		t,
		globalDB.db,
		"table",
		"loop_node_controls",
		"json_valid(gate_revisions_json) AND json_type(gate_revisions_json) = 'object'",
	)
	assertTableSQLContains(
		t,
		globalDB.db,
		"loop_ui_annotations",
		"PRIMARY KEY (workspace_id, profile_id, loop_name, node_id)",
	)
	assertTableSQLContains(t, globalDB.db, "loop_config", "PRIMARY KEY (workspace_id, profile_id, loop_name)")
	assertGoalDurableStateSchema(t, globalDB)
}

func assertSchemaSQLContainsNormalized(
	t *testing.T,
	db *sql.DB,
	objectType string,
	name string,
	want string,
) {
	t.Helper()

	normalize := func(value string) string {
		value = strings.NewReplacer("`", "", `"`, "").Replace(strings.ToLower(value))
		return strings.Join(strings.Fields(value), "")
	}
	sqlText := schemaObjectSQL(t, db, objectType, name)
	if !strings.Contains(normalize(sqlText), normalize(want)) {
		t.Fatalf("sqlite schema for %s %s = %q, want normalized substring %q", objectType, name, sqlText, want)
	}
}

func assertForeignKeysEnabled(t *testing.T, db *sql.DB) {
	t.Helper()

	var enabled int
	if err := db.QueryRowContext(testutil.Context(t), `PRAGMA foreign_keys`).Scan(&enabled); err != nil {
		t.Fatalf("PRAGMA foreign_keys error = %v", err)
	}
	if enabled != 1 {
		t.Fatalf("PRAGMA foreign_keys = %d, want 1", enabled)
	}
}
