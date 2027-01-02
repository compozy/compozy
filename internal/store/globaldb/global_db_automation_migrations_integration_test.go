//go:build integration

package globaldb

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBSchedulerCatchUpPolicyMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve scheduler state while hard-cutting catch-up policy values", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		previousDB, err := openGlobalMigrationPrefixDatabase(t, path, previousAutomationMigrationStream(t))
		if err != nil {
			t.Fatalf("OpenSQLiteDatabase(previous schema) error = %v", err)
		}
		ctx := testutil.Context(t)
		updatedAt := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
		if _, err := previousDB.ExecContext(
			ctx,
			`INSERT INTO automation_scheduler_state (
			job_id, last_fire_id, schedule_hash, catch_up_policy,
			misfire_grace_seconds, misfire_count, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			"job-migration-cursor",
			"fire-before-upgrade",
			"hash-before-upgrade",
			"skip",
			45,
			3,
			store.FormatTimestamp(updatedAt),
		); err != nil {
			t.Fatalf("seed previous scheduler state error = %v", err)
		}
		if err := previousDB.Close(); err != nil {
			t.Fatalf("previousDB.Close() error = %v", err)
		}

		globalDB, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(upgrade) error = %v", err)
		}
		ctx = testutil.Context(t)
		t.Cleanup(func() {
			if err := globalDB.Close(testutil.Context(t)); err != nil {
				t.Errorf("GlobalDB.Close() error = %v", err)
			}
		})

		state, err := globalDB.GetSchedulerState(ctx, "job-migration-cursor")
		if err != nil {
			t.Fatalf("GetSchedulerState() after upgrade error = %v", err)
		}
		if got, want := state.CatchUpPolicy, automation.SchedulerCatchUpPolicySkipMissed; got != want {
			t.Fatalf("GetSchedulerState().CatchUpPolicy = %q, want %q", got, want)
		}
		if got, want := state.LastFireID, "fire-before-upgrade"; got != want {
			t.Fatalf("GetSchedulerState().LastFireID = %q, want %q", got, want)
		}
		if got, want := state.MisfireGraceSeconds, 45; got != want {
			t.Fatalf("GetSchedulerState().MisfireGraceSeconds = %d, want %d", got, want)
		}
		if got, want := state.MisfireCount, 3; got != want {
			t.Fatalf("GetSchedulerState().MisfireCount = %d, want %d", got, want)
		}

		state.CatchUpPolicy = automation.SchedulerCatchUpPolicyRunOnce
		state.UpdatedAt = updatedAt.Add(time.Minute)
		if _, err := globalDB.SaveSchedulerState(ctx, state); err != nil {
			t.Fatalf("SaveSchedulerState(run once policy) error = %v", err)
		}
		status, err := store.Status(ctx, globalDB.db, MigrationStream())
		if err != nil {
			t.Fatalf("Status(global) error = %v", err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBAutomationSuggestionMigrations(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, automationSuggestionMigrationPrefix(t))
	if err != nil {
		t.Fatalf("OpenSQLiteDatabase(v19 prefix) error = %v", err)
	}
	ctx := testutil.Context(t)
	prefixClosed := false
	t.Cleanup(func() {
		if prefixClosed {
			return
		}
		if err := prefixDB.Close(); err != nil {
			t.Errorf("prefixDB.Close(cleanup) error = %v", err)
		}
	})
	exists, err := tableExists(ctx, prefixDB, "automation_suggestions")
	if err != nil {
		t.Fatalf("tableExists(automation_suggestions) error = %v", err)
	}
	if exists {
		t.Fatal("automation_suggestions exists at v19, want append-only v20 ownership")
	}
	workspaceID := registerPrefixWorkspace(t, prefixDB, "suggestions-upgrade", t.TempDir())
	// Invariant: v19 adds suggestion storage, and populated v20 payloads survive the rename.
	// Owner: GlobalDB migrations; canonical suite: this staged historical upgrade.
	if err := applyGlobalMigrationPrefix(
		t,
		prefixDB,
		automationSuggestionMigrationPrefix(t, "00020_schema.sql"),
	); err != nil {
		t.Fatalf("Apply(v20 prefix) error = %v", err)
	}
	legacyWorkspaceID := registerPrefixWorkspace(t, prefixDB, "suggestions-payload-rename", t.TempDir())
	legacySuggestion := automationSuggestionForTest(
		"suggestion-payload-rename",
		legacyWorkspaceID,
		"catalog:v1:payload-rename",
	)
	legacySuggestion.CreatedAt = time.Date(2026, 7, 18, 13, 30, 0, 0, time.UTC)
	payload, err := json.Marshal(legacySuggestion.Payload)
	if err != nil {
		t.Fatalf("json.Marshal(payload) error = %v", err)
	}
	if _, err := prefixDB.ExecContext(
		ctx,
		`INSERT INTO automation_suggestions (
			id, workspace_id, source, dedup_key, status, payload_json, created_at, resolved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, NULL)`,
		legacySuggestion.ID,
		legacySuggestion.WorkspaceID,
		legacySuggestion.Source,
		legacySuggestion.DedupKey,
		legacySuggestion.Status,
		string(payload),
		store.FormatTimestamp(legacySuggestion.CreatedAt),
	); err != nil {
		t.Fatalf("insert v20 suggestion error = %v", err)
	}

	if err := prefixDB.Close(); err != nil {
		t.Fatalf("prefixDB.Close() error = %v", err)
	}
	prefixClosed = true

	upgraded, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatalf("OpenGlobalDB(v20 upgrade) error = %v", err)
	}
	ctx = testutil.Context(t)
	upgradedClosed := false
	t.Cleanup(func() {
		if upgradedClosed {
			return
		}
		if err := upgraded.Close(testutil.Context(t)); err != nil {
			t.Errorf("upgraded.Close(cleanup) error = %v", err)
		}
	})

	created, err := upgraded.CreateSuggestion(ctx, automationSuggestionForTest(
		"suggestion-upgrade",
		workspaceID,
		"catalog:v1:upgrade",
	), automation.DefaultSuggestionPendingCap)
	if err != nil {
		t.Fatalf("CreateSuggestion(after upgrade) error = %v", err)
	}
	status, err := store.Status(ctx, upgraded.db, MigrationStream())
	if err != nil {
		t.Fatalf("Status(v20) error = %v", err)
	}
	assertCompleteMigrationStream(t, status, MigrationStream())
	if err := upgraded.Close(ctx); err != nil {
		t.Fatalf("upgraded.Close() error = %v", err)
	}
	upgradedClosed = true

	reopened, err := OpenGlobalDB(testutil.Context(t), path)
	if err != nil {
		t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(testutil.Context(t)); err != nil {
			t.Errorf("reopened.Close() error = %v", err)
		}
	})
	t.Run("Should preserve v20 payload rows through the hard column rename", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		stored, err := reopened.GetSuggestion(ctx, legacySuggestion.ProfileID, legacyWorkspaceID, legacySuggestion.ID)
		if err != nil {
			t.Fatalf("GetSuggestion(payload rename) error = %v", err)
		}
		if stored.PersonOnly || stored.ID != legacySuggestion.ID ||
			stored.Payload.Prompt != legacySuggestion.Payload.Prompt ||
			stored.DedupKey != legacySuggestion.DedupKey {
			t.Fatalf("GetSuggestion(payload rename) = %#v, want preserved %#v", stored, legacySuggestion)
		}
		if len(stored.Evidence) != 0 {
			t.Fatalf("v20 suggestion has unexpected evidence after upgrade: %#v", stored.Evidence)
		}
		assertTableColumns(t, reopened.db, "automation_suggestions", []string{
			"id", "profile_id", "workspace_id", "source", "dedup_key", "status", "payload", "created_at", "resolved_at",
			"evidence_json", "person_only",
		})
		assertIndexesPresent(t, reopened.db, "automation_suggestions",
			"automation_suggestions_profile_workspace_dedup_key",
			"idx_automation_suggestions_profile_workspace_status",
		)
	})
	t.Run("Should append the v20 schema and preserve suggestions across reopen", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		stored, err := reopened.GetSuggestion(ctx, created.ProfileID, workspaceID, created.ID)
		if err != nil {
			t.Fatalf("GetSuggestion(reopen) error = %v", err)
		}
		if stored.ID != created.ID || stored.DedupKey != created.DedupKey ||
			stored.Status != automation.SuggestionStatusPending {
			t.Fatalf("GetSuggestion(reopen) = %#v, want durable pending suggestion %#v", stored, created)
		}
	})
}

func previousAutomationMigrationStream(t *testing.T) store.MigrationStream {
	t.Helper()

	return globalMigrationPrefix(t,
		"00001_baseline.sql",
		"00002_schema.sql",
		"00003_schema.sql",
		"00004_schema.sql",
		"00005_schema.sql",
		"00006_schema.sql",
		"00007_schema.sql",
		"00008_network_participation.sql",
		"00009_automation_network_participation.sql",
		"00010_network_participation_hardening.sql",
		"00011_schema.sql",
		"00012_schema.sql",
		"00013_network_subscription_hard_cut.sql",
		"00014_network_task_status_projections.sql",
	)
}

func automationSuggestionMigrationPrefix(t *testing.T, tail ...string) store.MigrationStream {
	t.Helper()

	files := []string{
		"00001_baseline.sql",
		"00002_schema.sql",
		"00003_schema.sql",
		"00004_schema.sql",
		"00005_schema.sql",
		"00006_schema.sql",
		"00007_schema.sql",
		"00008_network_participation.sql",
		"00009_automation_network_participation.sql",
		"00010_network_participation_hardening.sql",
		"00011_schema.sql",
		"00012_schema.sql",
		"00013_network_subscription_hard_cut.sql",
		"00014_network_task_status_projections.sql",
		"00015_schema.sql",
		"00016_schema.sql",
		"00017_schema.sql",
		"00018_schema.sql",
		"00019_schema.sql",
	}
	files = append(files, tail...)
	return globalMigrationPrefix(t, files...)
}

// IT-011. Existing jobs and triggers must keep their behavior when source checks become available.
func TestAutomationPrecheckMigration(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prefix := globalMigrationPrefixBefore(t, "00297_schema.sql")
	prior, err := openGlobalMigrationPrefixDatabase(t, path, prefix)
	if err != nil {
		t.Fatal(err)
	}
	ctx := globalMigrationTestContext(t)
	const schedule = `{"mode":"every","interval":"5m"}`
	const filter = `{"data.label":"Release"}`
	const at = "2026-12-31T23:59:00Z"
	_, seedErr := prior.ExecContext(ctx, `INSERT INTO automation_jobs
		(id,profile_id,scope,name,agent_name,prompt,schedule,retry,fire_limit,created_at,updated_at)
		VALUES ('job-old',?,'global','digest','writer','Review changes',?,'{}','{}',?,?)`,
		store.DefaultProfileID, schedule, at, at)
	if seedErr == nil {
		_, seedErr = prior.ExecContext(ctx, `INSERT INTO automation_triggers
			(id,profile_id,scope,name,agent_name,prompt,event,filter,retry,fire_limit,enabled,created_at,updated_at)
			VALUES ('trigger-old',?,'global','release','writer','Read event','ext.repo.release',?,'{}','{}',0,?,?)`,
			store.DefaultProfileID, filter, at, at)
	}
	if seedErr == nil {
		seedErr = bindGlobalMigrationFixtureTelemetry(ctx, prior, path)
	}
	if err := errors.Join(seedErr, prior.Close()); err != nil {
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
	var gotSchedule, precheck, gotFilter, rules, template, params string
	var enabled bool
	err = upgraded.DB().QueryRowContext(ctx, `SELECT schedule,precheck_json FROM automation_jobs
		WHERE id='job-old' AND profile_id=? AND prompt='Review changes'`, store.DefaultProfileID).
		Scan(&gotSchedule, &precheck)
	if err != nil || gotSchedule != schedule || precheck != "null" {
		t.Fatalf("schedule=%q precheck=%q error=%v", gotSchedule, precheck, err)
	}
	err = upgraded.DB().QueryRowContext(ctx, `SELECT filter,enabled,filter_rules_json,template_id,template_config_json
		FROM automation_triggers WHERE id='trigger-old' AND profile_id=? AND event='ext.repo.release'`, store.DefaultProfileID).
		Scan(&gotFilter, &enabled, &rules, &template, &params)
	if err != nil || gotFilter != filter || enabled || rules != "[]" || template != "" || params != "" {
		t.Fatalf(
			"filter=%q enabled=%t rules=%q template=%q params=%q error=%v",
			gotFilter,
			enabled,
			rules,
			template,
			params,
			err,
		)
	}
}

func TestAutomationReceiptAttemptMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should retain earlier confirmations and uncertain writes as attempt one", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		previous, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00310_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := globalMigrationTestContext(t)
		_, seedErr := previous.ExecContext(ctx, `INSERT INTO automation_change_effects
			(job_id,change_key,effect_digest,run_id,tool_id,target,state,result_json,at) VALUES
			('job','one','comment','run','comment','issue','confirmed','{"id":1}','2026-12-31'),
			('job','one','post','run','post','issue','sent','','2026-12-31')`)
		if seedErr == nil {
			seedErr = bindGlobalMigrationFixtureTelemetry(ctx, previous, path)
		}
		if err := errors.Join(seedErr, previous.Close()); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		var count int
		err = db.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_change_effects
			WHERE run_id='run' AND attempt=1 AND ((state='sent' AND result_json='')
			OR (state='confirmed' AND result_json='{"id":1}'))`).Scan(&count)
		if err != nil || count != 2 {
			t.Fatalf("preserved receipts=%d err=%v", count, err)
		}
	})
}
