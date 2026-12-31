//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBSessionPromptAdmissionMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should create the prompt admission schema on a fresh database", func(t *testing.T) {
		globalDB := openFreshTestGlobalDB(t)
		assertTablesPresent(t, globalDB.db, "session_prompt_admissions", "session_input_queue")
		assertTableHasColumns(t, globalDB.db, "session_input_queue", []string{
			"prompt_admission_id",
			"message_id",
			"idempotency_key",
			"turn_id",
			"event_id",
			"attachments_json",
			"steer_delivery",
		})
		assertTableHasColumns(t, globalDB.db, "session_prompt_admissions", []string{
			"attachments_json",
		})
		assertIndexesPresent(
			t,
			globalDB.db,
			"session_input_queue",
			"uq_session_input_queue_prompt_admission",
		)
		assertIndexesPresent(
			t,
			globalDB.db,
			"session_prompt_admissions",
			"idx_session_prompt_admissions_state",
			humanTurnAdmissionIndex,
		)
	})

	fixture := openSessionPromptAdmissionMigrationFixture(t)

	t.Run(
		"Should search committed human admissions by session turn on fresh and upgraded databases",
		func(t *testing.T) {
			t.Parallel()
			for name, globalDB := range map[string]*GlobalDB{
				"fresh":    openFreshTestGlobalDB(t),
				"upgraded": openSessionPromptAdmissionMigrationCopy(t, fixture.path),
			} {
				// HumanSessionTurn from queries/session_input.sql.
				plan := explainQueryPlan(t, globalDB.db, `SELECT EXISTS (SELECT 1 FROM session_input_queue AS queued
				WHERE queued.session_id = ?1 AND queued.turn_id = ?2 AND queued.origin_class = 'human'
				AND queued.status IN ('dispatching','sent')
				UNION ALL SELECT 1 FROM session_prompt_admissions AS admitted
				WHERE admitted.session_id = ?1 AND admitted.turn_id = ?2
				AND admitted.human_ingress = 1 AND admitted.dispatch_committed_at IS NOT NULL)`, "sess", "turn")
				if !strings.Contains(
					plan,
					"SEARCH admitted USING INDEX "+humanTurnAdmissionIndex+" (session_id=? AND turn_id=?)",
				) {
					t.Fatalf("%s plan = %q, want a search of %s", name, plan, humanTurnAdmissionIndex)
				}
			}
		},
	)

	t.Run("Should preserve populated runtime rows through the 00094 table rebuild", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		reopened := openSessionPromptAdmissionMigrationCopy(t, fixture.path)
		workspaceID := fixture.runtimeWorkspaceID
		const (
			sessionID   = "sess-before-00094"
			admissionID = "admission-before-00094"
			queueID     = "queue-before-00094"
		)

		var provider, model, effort, speed, selectedProvider, selectedModel string
		var selectedEffort, selectedSpeed, acpOptionsJSON, selectedACPOptionsJSON string
		if err := reopened.db.QueryRowContext(ctx, `SELECT
			provider, model, reasoning_effort, speed,
			selected_provider, selected_model, selected_reasoning_effort, selected_speed,
			acp_options_json, selected_acp_options_json
			FROM sessions WHERE id = ?`, sessionID).Scan(
			&provider,
			&model,
			&effort,
			&speed,
			&selectedProvider,
			&selectedModel,
			&selectedEffort,
			&selectedSpeed,
			&acpOptionsJSON,
			&selectedACPOptionsJSON,
		); err != nil {
			t.Fatalf("query migrated session error = %v", err)
		}
		if provider != "cursor" || model != "grok-4.6" || effort != "high" || speed != "fast" ||
			selectedProvider != "cursor" || selectedModel != "grok-4.6" || selectedEffort != "high" ||
			selectedSpeed != "fast" || acpOptionsJSON != "[]" || selectedACPOptionsJSON != "[]" {
			t.Fatalf(
				"migrated session runtime = %q/%q/%q/%q selected=%q/%q/%q/%q options=%s/%s",
				provider,
				model,
				effort,
				speed,
				selectedProvider,
				selectedModel,
				selectedEffort,
				selectedSpeed,
				acpOptionsJSON,
				selectedACPOptionsJSON,
			)
		}

		var admissionProvider, admissionModel, admissionEffort, admissionSpeed, admissionOptions string
		if err := reopened.db.QueryRowContext(ctx, `SELECT
			runtime_provider, runtime_model, runtime_reasoning_effort, runtime_speed, runtime_acp_options_json
			FROM session_prompt_admissions WHERE id = ?`, admissionID).Scan(
			&admissionProvider,
			&admissionModel,
			&admissionEffort,
			&admissionSpeed,
			&admissionOptions,
		); err != nil {
			t.Fatalf("query migrated prompt admission error = %v", err)
		}
		if admissionProvider != "cursor" || admissionModel != "grok-4.6" || admissionEffort != "high" ||
			admissionSpeed != "fast" || admissionOptions != "[]" {
			t.Fatalf(
				"migrated admission runtime = %q/%q/%q/%q options=%s",
				admissionProvider,
				admissionModel,
				admissionEffort,
				admissionSpeed,
				admissionOptions,
			)
		}

		entry, err := reopened.GetSessionInputQueueEntry(ctx, sessionID, queueID)
		if err != nil {
			t.Fatalf("GetSessionInputQueueEntry(migrated) error = %v", err)
		}
		if got, want := entry.Runtime, (store.SessionInputRuntime{
			Provider: "cursor", Model: "grok-4.6", ReasoningEffort: "high", Speed: "fast",
		}); !reflect.DeepEqual(got, want) {
			t.Fatalf("migrated queue runtime = %#v, want %#v", got, want)
		}
		if entry.SteerDelivery != "" {
			t.Fatalf("pre-steering row delivery = %q, want unset", entry.SteerDelivery)
		}
		if entry.PromptAdmissionID != admissionID || entry.MessageID != "message-before-00094" ||
			entry.IdempotencyKey != "idem-before-00094" || entry.TurnID != "turn-before-00094" ||
			entry.EventID != "event-before-00094" {
			t.Fatalf("migrated queue identity = %#v, want preserved admission identity", entry)
		}

		if _, err := reopened.db.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, workspaceID); err != nil {
			t.Fatalf("delete workspace after 00094 upgrade error = %v", err)
		}
		var remainingSessions int
		if err := reopened.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sessions WHERE id = ?`,
			sessionID,
		).Scan(&remainingSessions); err != nil {
			t.Fatalf("count sessions after workspace delete error = %v", err)
		}
		if remainingSessions != 0 {
			t.Fatalf("sessions after workspace delete = %d, want 0", remainingSessions)
		}
	})

	t.Run("Should require queue admissions to exist and clear deleted receipts", func(t *testing.T) {
		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		sessionID := registerInputQueueSession(t, globalDB)
		now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
		admissionReq := promptAdmissionRequest("ws-input-queue-workspace", sessionID, "foreign-key", now)
		admission, created, err := globalDB.ClaimSessionPromptAdmission(ctx, admissionReq)
		if err != nil {
			t.Fatalf("ClaimSessionPromptAdmission() error = %v", err)
		}
		if !created {
			t.Fatal("ClaimSessionPromptAdmission() created = false, want true")
		}

		_, err = globalDB.db.ExecContext(
			ctx,
			`INSERT INTO session_input_queue (
				id, session_id, prompt_admission_id, status, mode, text, enqueued_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			"inq-missing-admission",
			sessionID,
			"admission-missing",
			store.SessionInputQueueStatusQueued,
			store.SessionInputQueueModeQueue,
			"missing admission",
			store.FormatTimestamp(now),
			store.FormatTimestamp(now),
		)
		requireSQLiteConstraintError(t, err)

		if _, err := globalDB.db.ExecContext(
			ctx,
			`INSERT INTO session_input_queue (
				id, session_id, prompt_admission_id, status, mode, text, enqueued_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			"inq-deleted-admission",
			sessionID,
			admission.ID,
			store.SessionInputQueueStatusQueued,
			store.SessionInputQueueModeQueue,
			"retained queue history",
			store.FormatTimestamp(now),
			store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert queue admission reference error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`DELETE FROM session_prompt_admissions WHERE id = ?`,
			admission.ID,
		); err != nil {
			t.Fatalf("delete session prompt admission error = %v", err)
		}

		var promptAdmissionID sql.NullString
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT prompt_admission_id FROM session_input_queue WHERE id = ?`,
			"inq-deleted-admission",
		).Scan(&promptAdmissionID); err != nil {
			t.Fatalf("query queue admission reference after receipt delete error = %v", err)
		}
		if promptAdmissionID.Valid {
			t.Fatalf("prompt_admission_id after receipt delete = %q, want NULL", promptAdmissionID.String)
		}
	})

	t.Run("Should upgrade the 00033 queue to an admission-aware schema", func(t *testing.T) {
		t.Parallel()
		database := openSessionPromptAdmissionMigrationCopy(t, fixture.path)

		t.Run("Should preserve legacy queue values and clear orphaned receipt links", func(t *testing.T) {
			t.Parallel()
			legacy, err := database.GetSessionInputQueueEntry(
				testutil.Context(t),
				fixture.sessionID,
				"inq-legacy-before-00034",
			)
			if err != nil {
				t.Fatalf("GetSessionInputQueueEntry(legacy) error = %v", err)
			}
			if legacy.PromptAdmissionID != "" || legacy.MessageID != "" || legacy.IdempotencyKey != "" ||
				legacy.TurnID != "" || legacy.EventID != "" {
				t.Fatalf("legacy queue identity = %#v, want empty 00034 defaults", legacy)
			}
			if got, want := legacy.Runtime, (store.SessionInputRuntime{
				Provider: "claude", Model: "sonnet", ReasoningEffort: "high", Speed: "fast",
			}); !reflect.DeepEqual(got, want) {
				t.Fatalf("legacy queue runtime = %#v, want %#v", got, want)
			}
			orphaned, err := database.GetSessionInputQueueEntry(
				testutil.Context(t),
				fixture.sessionID,
				"inq-orphaned-admission-before-00036",
			)
			if err != nil {
				t.Fatalf("GetSessionInputQueueEntry(orphaned) error = %v", err)
			}
			if orphaned.PromptAdmissionID != "" {
				t.Fatalf("orphaned prompt admission after 00036 = %q, want NULL", orphaned.PromptAdmissionID)
			}
		})

		t.Run("Should report the migration stream as complete after reopening", func(t *testing.T) {
			t.Parallel()
			status, err := store.Status(testutil.Context(t), database.db, MigrationStream())
			if err != nil {
				t.Fatalf("Status(global) error = %v", err)
			}
			assertCompleteMigrationStream(t, status, MigrationStream())
		})

		t.Run("Should enforce receipt constraints for migrated queue entries", func(t *testing.T) {
			t.Parallel()
			database := openSessionPromptAdmissionMigrationCopy(t, fixture.path)
			admissionReq := promptAdmissionRequest(
				"ws-input-queue-workspace",
				fixture.sessionID,
				"migration",
				fixture.now,
			)
			admission, created, err := database.ClaimSessionPromptAdmission(testutil.Context(t), admissionReq)
			if err != nil {
				t.Fatalf("ClaimSessionPromptAdmission() error = %v", err)
			}
			if !created {
				t.Fatal("ClaimSessionPromptAdmission() created = false, want true")
			}
			_, err = database.db.ExecContext(
				testutil.Context(t),
				`INSERT INTO session_prompt_admissions (
					id, workspace_id, session_id, message_id, idempotency_key, operation,
					fingerprint_version, request_fingerprint, state, mode, authored_text,
					turn_id, event_id, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				"admission-migration-duplicate",
				admissionReq.WorkspaceID,
				fixture.sessionID,
				"message-migration-duplicate",
				admissionReq.IdempotencyKey,
				store.SessionPromptOperationPrompt,
				admissionReq.FingerprintVersion,
				"sha256:migration-duplicate",
				store.SessionPromptAdmissionReserved,
				store.SessionInputQueueModeQueue,
				"duplicate idempotency key",
				"turn-migration-duplicate",
				"event-migration-duplicate",
				store.FormatTimestamp(fixture.now),
				store.FormatTimestamp(fixture.now),
			)
			if !isSQLiteUniqueConstraint(err) {
				t.Fatalf("duplicate session prompt admission error = %v, want SQLite unique constraint", err)
			}

			queueReq := store.SessionInputQueueInsert{
				ID:                "inq-admitted-migration",
				SessionID:         fixture.sessionID,
				Text:              "admitted after migration",
				SessionGeneration: 0,
				QueueCap:          10,
				Now:               fixture.now,
			}
			_, entry, _, created, err := database.EnqueueAdmittedSessionInput(
				testutil.Context(t),
				admissionReq,
				queueReq,
			)
			if err != nil {
				t.Fatalf("EnqueueAdmittedSessionInput() error = %v", err)
			}
			if !created || entry.PromptAdmissionID != admission.ID {
				t.Fatalf("admitted queue entry = %#v, created=%v, want admission %q", entry, created, admission.ID)
			}
			_, err = database.db.ExecContext(
				testutil.Context(t),
				`INSERT INTO session_input_queue (
					id, session_id, prompt_admission_id, status, mode, text, enqueued_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				"inq-admitted-migration-duplicate",
				fixture.sessionID,
				admission.ID,
				store.SessionInputQueueStatusQueued,
				store.SessionInputQueueModeQueue,
				"duplicate admission binding",
				store.FormatTimestamp(fixture.now),
				store.FormatTimestamp(fixture.now),
			)
			if !isSQLiteUniqueConstraint(err) {
				t.Fatalf("duplicate session input queue error = %v, want SQLite unique constraint", err)
			}
			if _, err := database.db.ExecContext(
				testutil.Context(t),
				`DELETE FROM session_prompt_admissions WHERE id = ?`,
				admission.ID,
			); err != nil {
				t.Fatalf("delete migrated session prompt admission error = %v", err)
			}
			migratedEntry, err := database.GetSessionInputQueueEntry(
				testutil.Context(t),
				fixture.sessionID,
				entry.ID,
			)
			if err != nil {
				t.Fatalf("GetSessionInputQueueEntry(migrated) error = %v", err)
			}
			if migratedEntry.PromptAdmissionID != "" {
				t.Fatalf(
					"migrated prompt admission after receipt delete = %q, want NULL",
					migratedEntry.PromptAdmissionID,
				)
			}
		})
	})
}

func TestGlobalDBSessionAttachmentsMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should add attachments_json with an empty-array default on reopen", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00064_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open prefix before 00064 error = %v", err)
		}
		prefixClosed := false
		t.Cleanup(func() {
			if prefixClosed {
				return
			}
			if closeErr := prefixDB.Close(); closeErr != nil {
				t.Errorf("prefixDB.Close() error = %v", closeErr)
			}
		})
		assertTableHasColumns(t, prefixDB, "session_input_queue", []string{"text"})
		queueColumns, err := tableColumns(testutil.Context(t), prefixDB, "session_input_queue")
		if err != nil {
			t.Fatalf("tableColumns(session_input_queue) error = %v", err)
		}
		if _, ok := queueColumns["attachments_json"]; ok {
			t.Fatal("attachments_json present before 00064, want absent")
		}
		admissionColumns, err := tableColumns(testutil.Context(t), prefixDB, "session_prompt_admissions")
		if err != nil {
			t.Fatalf("tableColumns(session_prompt_admissions) error = %v", err)
		}
		if _, ok := admissionColumns["attachments_json"]; ok {
			t.Fatal("session_prompt_admissions.attachments_json present before 00064, want absent")
		}
		if _, err := prefixDB.ExecContext(testutil.Context(t), "PRAGMA foreign_keys = OFF"); err != nil {
			t.Fatalf("disable foreign keys for pre-00063 fixture: %v", err)
		}
		if _, err := prefixDB.ExecContext(
			testutil.Context(t),
			`INSERT INTO session_prompt_admissions (
				id, workspace_id, session_id, message_id, idempotency_key, operation,
				fingerprint_version, request_fingerprint, state, turn_id, event_id, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"admission-before-63", "workspace-before-63", "session-before-63", "message-before-63",
			"idempotency-before-63", "prompt", "prompt/v1", "sha256:before-63", "reserved",
			"turn-before-63", "event-before-63", "2026-08-15T00:00:00Z", "2026-08-15T00:00:00Z",
		); err != nil {
			t.Fatalf("insert pre-00063 session_prompt_admissions row: %v", err)
		}
		if _, err := prefixDB.ExecContext(
			testutil.Context(t),
			`INSERT INTO session_input_queue (
				id, session_id, status, mode, text, enqueued_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			"queue-before-63", "session-before-63", "queued", "queue", "preserved text",
			"2026-08-15T00:00:00Z", "2026-08-15T00:00:00Z",
		); err != nil {
			t.Fatalf("insert pre-00063 session_input_queue row: %v", err)
		}
		if err := applyGlobalMigrationPrefix(
			t,
			prefixDB,
			globalMigrationPrefixThrough(t, "00064_schema.sql"),
		); err != nil {
			t.Fatalf("Apply(through 00064) error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("prefixDB.Close() error = %v", err)
		}
		prefixClosed = true

		reopened, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixThrough(t, "00064_schema.sql"),
		)
		if err != nil {
			t.Fatalf("reopen through 00064 error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(); closeErr != nil {
				t.Errorf("reopened.Close() error = %v", closeErr)
			}
		})
		assertTableHasColumns(t, reopened, "session_input_queue", []string{"attachments_json"})
		assertTableHasColumns(t, reopened, "session_prompt_admissions", []string{"attachments_json"})
		var queueDefault string
		if err := reopened.QueryRowContext(
			testutil.Context(t),
			`SELECT attachments_json FROM session_input_queue WHERE id = ?`,
			"queue-before-63",
		).Scan(&queueDefault); err != nil {
			t.Fatalf("read session_input_queue.attachments_json error = %v", err)
		}
		if queueDefault != "[]" {
			t.Fatalf("session_input_queue.attachments_json = %q, want []", queueDefault)
		}
		var admissionDefault string
		if err := reopened.QueryRowContext(
			testutil.Context(t),
			`SELECT attachments_json FROM session_prompt_admissions WHERE id = ?`,
			"admission-before-63",
		).Scan(&admissionDefault); err != nil {
			t.Fatalf("read session_prompt_admissions.attachments_json error = %v", err)
		}
		if admissionDefault != "[]" {
			t.Fatalf("session_prompt_admissions.attachments_json = %q, want []", admissionDefault)
		}
		for _, mutation := range []struct {
			name  string
			query string
			id    string
		}{
			{
				name:  "session input queue",
				query: `UPDATE session_input_queue SET attachments_json = ? WHERE id = ?`,
				id:    "queue-before-63",
			},
			{
				name:  "session prompt admissions",
				query: `UPDATE session_prompt_admissions SET attachments_json = ? WHERE id = ?`,
				id:    "admission-before-63",
			},
		} {
			_, updateErr := reopened.ExecContext(testutil.Context(t), mutation.query, "not-json", mutation.id)
			if updateErr == nil || !strings.Contains(updateErr.Error(), "CHECK constraint failed") {
				t.Fatalf(
					"invalid attachments_json update for %s error = %v, want CHECK constraint failure",
					mutation.name,
					updateErr,
				)
			}
		}
	})
}

// IT-021: upgrading 00130 preserves existing queue entries, including shared user message IDs.
func TestGlobalDBSubagentMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should upgrade populated 00130 without changing user queue identity or order", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixThrough(t, "00130_retire_memory.sql"),
		)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
		old := &GlobalDB{db: prefix, readDB: prefix, path: path, now: func() time.Time { return now }}
		old.initializeRepositories(&openConfig{})
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			old,
			"input-queue-workspace",
			filepath.Join(t.TempDir(), "workspace"),
		)
		id := "sess-input-queue"
		created := store.FormatTimestamp(time.Date(2026, 5, 21, 11, 0, 0, 0, time.UTC))
		insertPrefixRow(t, prefix, "sessions", map[string]any{
			"id": id, "profile_id": store.DefaultProfileID, "name": "Input Queue", "agent_name": "coder",
			"provider": "claude", "runtime_status": string(store.SessionRuntimeUnbound), "workspace_id": workspaceID,
			"session_type": defaultSessionType, "state": "active", "created_at": created, "updated_at": created,
		})
		for _, entry := range []string{"a", "b"} {
			if _, err = prefix.ExecContext(
				ctx,
				`INSERT INTO session_input_queue(id,session_id,message_id,status,mode,text,enqueued_at,updated_at) VALUES(?,?,'shared','queued','queue',?,?,?)`,
				entry,
				id,
				entry,
				store.FormatTimestamp(now),
				store.FormatTimestamp(now),
			); err != nil {
				t.Fatal(err)
			}
		}
		if _, err = prefix.ExecContext(
			ctx,
			`INSERT INTO session_input_clear_traces(entry_id,session_id,turn_id,actor_kind,actor_id,queue_generation,created_at) VALUES('a',?,'clear','human','operator',0,?)`,
			id,
			store.FormatTimestamp(now),
		); err != nil {
			t.Fatal(err)
		}
		if err = prefix.Close(); err != nil {
			t.Fatal(err)
		}
		db := openGlobalDBForTest(t, path)
		items, err := db.ListPendingSessionInputs(ctx, id)
		if err != nil || len(items) != 2 || items[0].ID != "a" || items[1].ID != "b" {
			t.Fatalf("preserved=%v %v", items, err)
		}
		for _, item := range items {
			if item.Priority != 0 || item.MessageID != "shared" {
				t.Fatalf("changed user identity=%#v", item)
			}
		}
		if _, _, err = db.ReplaceSessionInput(
			ctx,
			id,
			"a",
			store.SessionInputQueueInsert{ID: "replacement", SessionID: id, Text: "edited", QueueCap: 10, Now: now},
		); err != nil {
			t.Fatal(err)
		}
		var traceCount int
		if err = db.db.QueryRowContext(ctx, `SELECT count(*) FROM session_input_clear_traces WHERE entry_id='a'`).
			Scan(&traceCount); err != nil ||
			traceCount != 1 {
			t.Fatalf("preserved clear trace = %d, %v", traceCount, err)
		}
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		var workspace string
		if err = db.db.QueryRowContext(ctx, `SELECT workspace_id FROM sessions WHERE id=?`, id).
			Scan(&workspace); err != nil {
			t.Fatal(err)
		}
		row := reserveSubagent(t, db.SessionRepo, workspace, id, "migrated", now)
		if row.PendingTask == nil {
			t.Fatal("pending task missing")
		}
		if _, _, err = db.ReserveSubagent(
			ctx,
			&store.SessionSubagent{
				ID:              "invalid",
				WorkspaceID:     workspace,
				ParentSessionID: id,
				ParentTurnID:    "turn",
				IdempotencyKey:  "invalid",
				Origin:          "invalid",
				Depth:           1,
				WakePolicy:      store.SubagentWakePolicyAlways,
			},
		); err == nil {
			t.Fatal("missing origin check")
		}
		if _, _, err = db.ReserveSubagent(
			ctx,
			&store.SessionSubagent{
				ID:              "foreign",
				WorkspaceID:     "foreign",
				ParentSessionID: id,
				ParentTurnID:    "turn",
				IdempotencyKey:  "foreign",
				Origin:          "delegated",
				Depth:           1,
				WakePolicy:      store.SubagentWakePolicyAlways,
			},
		); err == nil {
			t.Fatal("missing scoped parent foreign key")
		}
	})
}

// IT-024: origin migration preserves existing queue/admission rows.
func TestGlobalDBSessionOriginMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve pre-origin admissions and queue rows across upgrade and reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00135_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.ExecContext(t.Context(), "PRAGMA foreign_keys = OFF"); err != nil {
			t.Fatal(err)
		}
		now := "2026-10-09T00:00:00Z"
		if _, err := db.ExecContext(t.Context(), `INSERT INTO session_prompt_admissions
 (id,workspace_id,session_id,message_id,idempotency_key,operation,fingerprint_version,request_fingerprint,state,authored_text,turn_id,event_id,result_json,created_at,updated_at)
 VALUES ('pad-origin','ws-origin','sess-origin','msg-origin','key-origin','prompt','session-prompt/v4','sha256:legacy','completed','preserved prompt','turn-origin','event-origin','{"status":"accepted","new_turn_id":"turn-origin"}',?,?)`, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO session_input_queue
 (id,session_id,prompt_admission_id,status,mode,text,enqueued_at,updated_at) VALUES ('inq-origin','sess-origin','pad-origin','queued','queue','preserved queue',?,?)`, now, now); err != nil {
			t.Fatal(err)
		}
		readRows := func() map[string][]any {
			t.Helper()
			result := make(map[string][]any)
			for _, table := range []string{"session_prompt_admissions", "session_input_queue"} {
				rows, err := db.QueryContext(t.Context(), "SELECT * FROM "+table)
				if err != nil {
					t.Fatal(err)
				}
				columns, err := rows.Columns()
				if err != nil {
					t.Fatal(err)
				}
				for rows.Next() {
					values := make([]any, len(columns))
					dest := make([]any, len(columns))
					for i := range dest {
						dest[i] = &values[i]
					}
					if err := rows.Scan(dest...); err != nil {
						t.Fatal(err)
					}
					for i, column := range columns {
						if column != "origin_json" {
							result[table] = append(result[table], values[i])
						}
					}
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				if err := rows.Close(); err != nil {
					t.Fatal(err)
				}
			}
			return result
		}
		before := readRows()
		if err := applyGlobalMigrationPrefix(t, db, globalMigrationPrefixThrough(t, "00135_schema.sql")); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, err = openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00135_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if after := readRows(); !reflect.DeepEqual(before, after) {
			t.Fatalf("upgrade changed existing values: before=%v after=%v", before, after)
		}
		// The repository's queries target the head schema, so finish the upgrade before replaying.
		if err := applyGlobalMigrationUpgrade(
			t.Context(),
			t,
			db,
			MigrationStream(),
			globalMigrationTestTimeout,
		); err != nil {
			t.Fatal(err)
		}
		// IT-030: the real upgrade preserves a v4 receipt for the store replay boundary.
		repo := &SessionRepo{repoBase: newRepoBase(db, db, time.Now, new(atomic.Int32))}
		replay, found, err := repo.ReplaySessionPromptAdmission(t.Context(), store.SessionPromptAdmissionRequest{
			ID:                       "new-admission",
			WorkspaceID:              "ws-origin",
			SessionID:                "sess-origin",
			MessageID:                "msg-origin",
			IdempotencyKey:           "key-origin",
			Operation:                store.SessionPromptOperationPrompt,
			FingerprintVersion:       "session-prompt/v5",
			RequestFingerprint:       "sha256:actor-v5",
			LegacyRequestFingerprint: "sha256:legacy",
			AuthoredText:             "preserved prompt",
			TurnID:                   "new-turn",
			EventID:                  "new-event",
			Origin: json.RawMessage(
				`{"kind":"session","session_id":"sender","workspace_id":"ws-origin","hop":1}`,
			),
		})
		if err != nil || !found || replay.ID != "pad-origin" || len(replay.Origin) != 0 ||
			replay.FingerprintVersion != "session-prompt/v4" || replay.Result.Status != "accepted" || replay.Result.NewTurnID != "turn-origin" {
			t.Fatal(replay, found, err)
		}

		var text, fingerprint, link string
		var origin sql.NullString
		if err := db.QueryRowContext(t.Context(), `SELECT authored_text,fingerprint_version,origin_json FROM session_prompt_admissions WHERE id='pad-origin'`).
			Scan(&text, &fingerprint, &origin); err != nil {
			t.Fatal(err)
		}
		if text != "preserved prompt" || fingerprint != "session-prompt/v4" || origin.Valid {
			t.Fatal(text, fingerprint, origin)
		}
		if err := db.QueryRowContext(t.Context(), `SELECT text,prompt_admission_id,origin_json FROM session_input_queue WHERE id='inq-origin'`).
			Scan(&text, &link, &origin); err != nil {
			t.Fatal(err)
		}
		if text != "preserved queue" || link != "pad-origin" || origin.Valid {
			t.Fatal(text, link, origin)
		}
	})
	t.Run("Should preserve pending injections by origin and generation after the 00279 upgrade", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00279_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prior.Close(); err != nil {
				t.Error(err)
			}
		})
		ctx := globalMigrationTestContext(t)
		now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(now)
		sessionID := registerInputQueueMigrationPrefixSession(t, prior, now)
		if _, err := prior.ExecContext(
			ctx,
			"UPDATE sessions SET input_generation = 4 WHERE id = ?",
			sessionID,
		); err != nil {
			t.Fatal(err)
		}
		entries := []struct {
			id, origin, owner string
			generation        int64
		}{
			{"previous", "agent", "", 3},
			{"current", "agent", "", 4},
			{"synthetic", "synthetic", "synthetic", 4},
			{"human", "human", "", 4},
			{"goal", "agent", "goal", 4},
		}
		for _, entry := range entries {
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":                 entry.id,
				"session_id":         sessionID,
				"session_generation": entry.generation,
				"status":             "sent",
				"mode":               "steer",
				"steer_delivery":     "pending_injection",
				"origin_class":       entry.origin,
				"owner_kind":         sql.NullString{String: entry.owner, Valid: entry.owner != ""},
				"text":               "input " + entry.id,
				"enqueued_at":        stamp,
				"sent_at":            stamp,
				"updated_at":         stamp,
			})
		}
		if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
			t.Fatal(err)
		}
		if err := prior.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded := openGlobalDBForTest(t, path)
		if err := upgraded.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, path)
		status, err := store.Status(ctx, reopened.DB(), MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
		for _, entry := range entries {
			got, err := reopened.GetSessionInputQueueEntry(ctx, sessionID, entry.id)
			if err != nil || got.SessionGeneration != entry.generation || got.OriginClass != entry.origin ||
				got.OwnerKind != entry.owner || got.Status != store.SessionInputQueueStatusSent ||
				got.Mode != store.SessionInputQueueModeSteer || got.SteerDelivery != store.SteerDeliveryPendingInjection ||
				got.Text != "input "+entry.id {
				t.Fatalf("restored input %q = %+v, error = %v", entry.id, got, err)
			}
		}
		summary, err := reopened.SessionInputQueueSummary(ctx, sessionID)
		want := store.SessionInputQueueSummary{SessionID: sessionID, Generation: 4, PendingActive: 2, PendingSteer: 2}
		if err != nil || !reflect.DeepEqual(summary, want) {
			t.Fatalf("reopened queue summary = %+v, error = %v, want %+v", summary, err, want)
		}
	})
}

// Invariant: pre-follow-up watches preserve their identity and state through the global DB migration.
func TestGlobalDBReplyWatchMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve every existing lifecycle state and its original handoff identity", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixThrough(t, "00212_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prefix.Close(); err != nil {
				t.Error(err)
			}
		})
		now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
		sender := registerInputQueueMigrationPrefixSession(t, prefix, now)
		states := []string{
			store.ReplyWatchArmed,
			store.ReplyWatchFired,
			store.ReplyWatchDelivered,
			store.ReplyWatchAbandoned,
		}
		for i, state := range states {
			insertPrefixRow(t, prefix, "session_prompt_reply_watches", map[string]any{
				"id": state, "sender_session_id": sender, "target_session_id": "target",
				"workspace_id": "ws-input-queue-workspace", "target_workspace_id": "ws-target",
				"message_id": "message-" + state, "admission_id": "admission-" + state, "turn_id": "original-turn",
				"created_at": store.FormatTimestamp(now), "hop": 3, "state": state, "reply_text": "legacy text",
			})
			if state == store.ReplyWatchDelivered {
				if _, err := prefix.ExecContext(
					ctx,
					"UPDATE session_prompt_reply_watches SET delivered_input_id = ? WHERE id = ?",
					"legacy-handoff",
					state,
				); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := prefix.ExecContext(ctx, "UPDATE session_prompt_reply_watches SET rowid = ? WHERE id = ?",
				10*(i+1), state); err != nil {
				t.Fatal(err)
			}
		}
		telemetry, err := telemetrydb.Open(ctx, telemetrydb.Path(path))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := telemetry.Close(context.WithoutCancel(ctx)); err != nil {
				t.Error(err)
			}
		})
		if err := bindTelemetryDestination(ctx, prefix, telemetry.DB()); err != nil {
			t.Fatal(err)
		}
		if err := telemetry.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		db := openGlobalDBForTest(t, path)
		if pending, err := db.ListPendingReplyMarkers(ctx, ""); err != nil || len(pending) != 0 {
			t.Fatalf("migration created reply markers: %+v, %v", pending, err)
		}
		for i, state := range states {
			var rowID int
			if err := db.DB().
				QueryRowContext(ctx, "SELECT rowid FROM session_prompt_reply_watches WHERE id = ?", state).
				Scan(&rowID); err != nil ||
				rowID != 10*(i+1) {
				t.Fatalf("migrated row order for %s = %d, %v", state, rowID, err)
			}
			w, err := db.GetReplyWatch(ctx, state)
			wantDeliveredInputID := ""
			if state == store.ReplyWatchDelivered {
				wantDeliveredInputID = "legacy-handoff"
			}
			if err != nil || w.State != state || w.FollowUpAfter != 0 || w.InterimWait != "" ||
				w.DeliveredInputID != wantDeliveredInputID ||
				w.ReplyText != "legacy text" || w.TurnID != "original-turn" || w.WakeMessageID() != "prompt-reply:"+state {
				t.Fatalf("migrated %s = %+v, %v", state, w, err)
			}
			changed, err := db.FireReplyWatch(ctx, state, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted})
			if err != nil || changed != (state == store.ReplyWatchArmed) {
				t.Fatalf("fire migrated %s = %t, %v", state, changed, err)
			}
		}
		status, err := store.Status(ctx, db.DB(), MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		assertCompleteMigrationStream(t, status, MigrationStream())
	})
}

func TestGlobalDBInstanceUnattendedBrakeUpgrade(t *testing.T) {
	t.Parallel()

	t.Run("Should count a released fallback row once after upgrade and keep its attempt count", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00164_schema.sql"))
		if err != nil {
			t.Fatalf("open v0.4.8 prefix: %v", err)
		}
		ctx := globalMigrationTestContext(t)
		const main = "sess-released-fallback"
		seeded := store.FormatTimestamp(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
		for _, statement := range []string{
			`INSERT INTO workspaces (id, root_dir, add_dirs, name, created_at, updated_at)
			VALUES ('ws-released-fallback', '` + t.TempDir() + `', '[]', 'released-fallback', ?1, ?1)`,
			`INSERT INTO sessions (id, profile_id, name, agent_name, workspace_id, session_type, state, created_at, updated_at)
			VALUES ('` + main + `', '` + store.DefaultProfileID + `', 'Released', 'coder', 'ws-released-fallback',
			'user', 'active', ?1, ?1)`,
			// v0.4.8 reserved, refused and reverted this steer: mode queue, steer_delivery NULL, attempt 1.
			`INSERT INTO session_input_queue (id, session_id, status, mode, delivery, text, origin_class,
			origin_session_id, attempt_count, dispatchable, enqueued_at, updated_at)
			VALUES ('released-steer', '` + main + `', 'queued', 'queue', 'after_turn', 'work', 'agent', 'peer', 1, 1, ?1, ?1)`,
		} {
			if _, err := prefixDB.ExecContext(ctx, statement, seeded); err != nil {
				t.Fatalf("seed released row: %v", err)
			}
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatal(err)
		}
		db, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("upgrade: %v", err)
		}
		ctx = globalMigrationTestContext(t)
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		var attempts, counted int
		if err := db.db.QueryRowContext(ctx, `SELECT attempt_count, unattended_counted FROM session_input_queue
			WHERE id = 'released-steer'`).Scan(&attempts, &counted); err != nil || attempts != 1 || counted != 0 {
			t.Fatalf("upgraded row attempts=%d counted=%d err=%v", attempts, counted, err)
		}
		instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: "ws-released-fallback",
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main, 10)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
		claimed, found, err := db.ClaimNextSessionInput(ctx, main, now)
		if err != nil || !found || claimed.ID != "released-steer" || claimed.AttemptCount != 2 {
			t.Fatalf("first claim after upgrade = %+v, %v, %v", claimed, found, err)
		}
		if wake, err := db.Instances().WakeState(ctx, instance.ID); err != nil || wake.UnattendedTurns != 1 {
			t.Fatalf("released row not counted = %+v, %v", wake, err)
		}
		if err := db.ReleaseSessionInput(ctx, main, claimed.ID, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, found, err := db.ClaimNextSessionInput(ctx, main, now.Add(2*time.Second)); err != nil || !found {
			t.Fatalf("retry claim = %v, %v", found, err)
		}
		if wake, err := db.Instances().WakeState(ctx, instance.ID); err != nil || wake.UnattendedTurns != 1 {
			t.Fatalf("retried released row counted again = %+v, %v", wake, err)
		}
	})
}

const humanTurnAdmissionIndex = "idx_session_prompt_admissions_human_turn"

type sessionPromptAdmissionMigrationFixture struct {
	path               string
	sessionID          string
	runtimeWorkspaceID string
	now                time.Time
}

func seedSessionPromptAdmissionRuntimePrefix(t *testing.T, prefixDB *sql.DB) string {
	t.Helper()
	const (
		sessionID   = "sess-before-00094"
		admissionID = "admission-before-00094"
		queueID     = "queue-before-00094"
	)
	ctx := globalMigrationTestContext(t)
	now := time.Date(2026, 8, 27, 9, 0, 0, 0, time.UTC)
	workspaceID := registerPrefixWorkspace(
		t,
		prefixDB,
		"acp-options-migration",
		filepath.Join(t.TempDir(), "workspace"),
	)
	if _, err := prefixDB.ExecContext(ctx, `INSERT INTO sessions (
		id, profile_id, name, agent_name,
		provider, model, reasoning_effort, speed,
		selected_provider, selected_model, selected_reasoning_effort, selected_speed,
		workspace_id, state, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID,
		store.DefaultProfileID,
		"Pre-00094 session",
		"coder",
		"cursor",
		"grok-4.6",
		"high",
		"fast",
		"cursor",
		"grok-4.6",
		"high",
		"fast",
		workspaceID,
		"active",
		store.FormatTimestamp(now),
		store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed 00093 session error = %v", err)
	}
	if _, err := prefixDB.ExecContext(ctx, `INSERT INTO session_prompt_admissions (
		id, workspace_id, session_id, message_id, idempotency_key, operation,
		fingerprint_version, request_fingerprint, state, mode, authored_text,
		runtime_provider, runtime_model, runtime_reasoning_effort, runtime_speed,
		turn_id, event_id, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		admissionID,
		workspaceID,
		sessionID,
		"message-before-00094",
		"idem-before-00094",
		store.SessionPromptOperationPrompt,
		"prompt/v1",
		"sha256:before-00094",
		store.SessionPromptAdmissionReserved,
		store.SessionInputQueueModeQueue,
		"preserve admission",
		"cursor",
		"grok-4.6",
		"high",
		"fast",
		"turn-before-00094",
		"event-before-00094",
		store.FormatTimestamp(now),
		store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed 00093 session_prompt_admissions error = %v", err)
	}
	if _, err := prefixDB.ExecContext(ctx, `INSERT INTO session_input_queue (
		id, session_id, prompt_admission_id, message_id, idempotency_key, turn_id, event_id,
		status, mode, text, runtime_provider, runtime_model, runtime_reasoning_effort, runtime_speed,
		enqueued_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		queueID,
		sessionID,
		admissionID,
		"message-before-00094",
		"idem-before-00094",
		"turn-before-00094",
		"event-before-00094",
		store.SessionInputQueueStatusQueued,
		store.SessionInputQueueModeQueue,
		"preserve queue",
		"cursor",
		"grok-4.6",
		"high",
		"fast",
		store.FormatTimestamp(now),
		store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed 00093 session_input_queue error = %v", err)
	}
	return workspaceID
}

func openSessionPromptAdmissionMigrationCopy(t *testing.T, sourcePath string) *GlobalDB {
	t.Helper()
	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	for _, suffix := range []string{"", "-wal", "-shm", ".telemetry.db", ".telemetry.db-wal", ".telemetry.db-shm"} {
		if err := copyGlobalMigrationSeedFile(sourcePath+suffix, path+suffix); err != nil {
			if suffix != "" && suffix != ".telemetry.db" && errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatalf("copy populated upgraded database family: %v", err)
		}
	}
	return openGlobalDBForTest(t, path)
}

func openSessionPromptAdmissionMigrationFixture(t *testing.T) sessionPromptAdmissionMigrationFixture {
	t.Helper()

	path := filepath.Join(t.TempDir(), GlobalDatabaseName)
	prefixDB, err := openGlobalMigrationPrefixDatabase(
		t,
		path,
		globalMigrationPrefixBefore(t, "00034_schema.sql"),
	)
	if err != nil {
		t.Fatalf("OpenSQLiteDatabase(00033 prefix) error = %v", err)
	}
	prefixClosed := false
	defer func() {
		if prefixClosed {
			return
		}
		if closeErr := prefixDB.Close(); closeErr != nil {
			t.Errorf("prefixDB.Close() error = %v", closeErr)
		}
	}()

	ctx := globalMigrationTestContext(t)
	now := time.Date(2026, 7, 31, 14, 0, 0, 0, time.UTC)
	sessionID := registerInputQueueMigrationPrefixSession(t, prefixDB, now)
	if _, err := prefixDB.ExecContext(
		ctx,
		`INSERT INTO session_input_queue (
			id, session_id, status, mode, text,
			runtime_provider, runtime_model, runtime_reasoning_effort, runtime_speed,
			session_generation, enqueued_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"inq-legacy-before-00034",
		sessionID,
		store.SessionInputQueueStatusQueued,
		store.SessionInputQueueModeQueue,
		"legacy queued input",
		"claude",
		"sonnet",
		"high",
		"fast",
		0,
		store.FormatTimestamp(now),
		store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed 00033 session_input_queue row error = %v", err)
	}
	if err := applyGlobalMigrationPrefix(
		t,
		prefixDB,
		globalMigrationPrefixBefore(t, "00036_schema.sql"),
	); err != nil {
		t.Fatalf("Apply(global through 00035) error = %v", err)
	}
	if _, err := prefixDB.ExecContext(
		ctx,
		`INSERT INTO session_input_queue (
			id, session_id, prompt_admission_id, status, mode, text, enqueued_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"inq-orphaned-admission-before-00036",
		sessionID,
		"admission-orphaned-before-00036",
		store.SessionInputQueueStatusQueued,
		store.SessionInputQueueModeQueue,
		"orphaned receipt reference",
		store.FormatTimestamp(now),
		store.FormatTimestamp(now),
	); err != nil {
		t.Fatalf("seed orphaned 00035 admission reference error = %v", err)
	}
	if err := applyGlobalMigrationPrefix(t, prefixDB, globalMigrationPrefixBefore(t, "00094_schema.sql")); err != nil {
		t.Fatalf("Apply(global through 00093) error = %v", err)
	}
	runtimeWorkspaceID := seedSessionPromptAdmissionRuntimePrefix(t, prefixDB)
	if err := prefixDB.Close(); err != nil {
		t.Fatalf("prefixDB.Close() error = %v", err)
	}
	prefixClosed = true

	upgraded, err := openGlobalMigrationUpgrade(t, path)
	if err != nil {
		t.Fatalf("OpenGlobalDB(populated prefix upgrade) error = %v", err)
	}
	ctx = globalMigrationTestContext(t)
	upgradedClosed := false
	defer func() {
		if upgradedClosed {
			return
		}
		if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
			t.Errorf("GlobalDB.Close(upgrade) error = %v", closeErr)
		}
	}()
	if err := upgraded.Close(ctx); err != nil {
		t.Fatalf("GlobalDB.Close(upgrade) error = %v", err)
	}
	upgradedClosed = true

	return sessionPromptAdmissionMigrationFixture{
		path:               path,
		sessionID:          sessionID,
		runtimeWorkspaceID: runtimeWorkspaceID,
		now:                now,
	}
}

func registerInputQueueMigrationPrefixSession(t *testing.T, prefixDB *sql.DB, now time.Time) string {
	t.Helper()

	workspaceID := registerPrefixWorkspace(
		t,
		prefixDB,
		"input-queue-workspace",
		filepath.Join(t.TempDir(), "workspace"),
	)
	sessionID := "sess-input-queue"
	stamp := store.FormatTimestamp(now)
	insertPrefixRow(t, prefixDB, "sessions", map[string]any{
		"id": sessionID, "profile_id": store.DefaultProfileID, "agent_name": "coder",
		"provider": "claude", "workspace_id": workspaceID, "state": "active",
		"created_at": stamp, "updated_at": stamp,
	})
	return sessionID
}

func requireSQLiteConstraintError(t *testing.T, err error) {
	t.Helper()

	if err == nil {
		t.Fatal("error = nil, want sqlite constraint error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "constraint") {
		t.Fatalf("error = %v, want sqlite constraint failure", err)
	}
}

// IT-010 starts at the last global migration in v0.8.20.
func TestAgentReachMigration(t *testing.T) {
	t.Parallel()
	t.Run("Should omit the upgrade notice on a fresh database", func(t *testing.T) {
		t.Parallel()
		db := openFreshTestGlobalDB(t)
		assertAgentReachNotice(t, db, false)
	})
	t.Run("Should preserve local senders and deliver a watch from v0.8.20", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		old, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00279_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(now)
		const workspace = "ws-input-queue-workspace"
		target := registerInputQueueMigrationPrefixSession(t, old, now)
		seedReachPolicies(t, old, stamp, workspace)
		for _, sender := range []string{"peer-a", "peer-b"} {
			insertPrefixRow(t, old, "sessions", map[string]any{
				"id": sender, "profile_id": store.DefaultProfileID, "agent_name": "peer", "provider": "claude",
				"workspace_id": workspace, "state": "active", "created_at": stamp, "updated_at": stamp,
			})
			origin := `{"kind":"session","session_id":"` + sender + `","workspace_id":"ws-input-queue-workspace","hop":1}`
			insertPrefixRow(t, old, "session_prompt_admissions", map[string]any{
				"id": "adm-" + sender, "workspace_id": workspace, "session_id": target, "message_id": sender,
				"idempotency_key": sender, "operation": "steer", "fingerprint_version": "session-prompt/v5",
				"request_fingerprint": sender, "state": "reserved", "origin_json": origin, "turn_id": "turn-" + sender,
				"event_id": "event-" + sender, "created_at": stamp, "updated_at": stamp,
			})
			insertPrefixRow(t, old, "session_input_queue", map[string]any{
				"id":                "queue-" + sender,
				"session_id":        target,
				"status":            "queued",
				"mode":              "steer",
				"text":              "work",
				"origin_json":       origin,
				"origin_class":      "agent",
				"origin_session_id": sender,
				"enqueued_at":       stamp,
				"updated_at":        stamp,
			})
		}
		watchID := store.ReplyWatchID(target, "peer-a")
		insertPrefixRow(t, old, "session_prompt_reply_watches", map[string]any{
			"id": watchID, "workspace_id": workspace, "sender_session_id": "peer-a", "target_workspace_id": workspace,
			"target_session_id": target, "message_id": "peer-a", "admission_id": "adm-peer-a", "hop": 1,
			"state": "fired", "outcome": "completed", "reply_text": "result", "fired_at": stamp, "created_at": stamp,
		})
		if err := bindGlobalMigrationFixtureTelemetry(globalMigrationTestContext(t), old, path); err != nil {
			t.Fatal(err)
		}
		if err := old.Close(); err != nil {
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
		ctx := globalMigrationTestContext(t)
		assertReachPolicies(t, db, target)
		assertAgentReachNotice(t, db, true)
		if status, err := store.Status(ctx, db.db, MigrationStream()); err != nil || status.Version < 281 {
			t.Fatalf("upgrade: %+v, %v", status, err)
		}
		for _, sender := range []string{"peer-a", "peer-b"} {
			admission, found, err := db.LookupSessionPromptAdmissionByMessageID(ctx, workspace, target, sender)
			if err != nil || !found || admission.OriginSenderKey != sender {
				t.Fatalf("admission %s: key %q, found %v, error %v", sender, admission.OriginSenderKey, found, err)
			}
			entry, err := db.GetSessionInputQueueEntry(ctx, target, "queue-"+sender)
			if err != nil || entry.OriginSenderKey != sender || entry.OriginSessionID != sender ||
				entry.Text != "work" {
				t.Fatalf("queue %s: %+v, %v", sender, entry, err)
			}
		}
		watch, err := db.GetReplyWatch(ctx, watchID)
		if err != nil || watch.Role != store.ReplyWatchRoleLocal || watch.SenderKey != "peer-a" ||
			watch.ReplyText != "result" {
			t.Fatalf("watch: %+v, %v", watch, err)
		}
		wake := store.SessionInputQueueInsert{
			ID:        "wake",
			SessionID: watch.SenderSessionID,
			MessageID: watch.WakeMessageID(),
			Priority:  1,
			OwnerKind: store.SessionInputOwnerSynthetic,
			Text:      watch.ReplyText,
			TurnID:    "reply-turn",
			Mode:      store.SessionInputQueueModeQueue,
			Delivery:  store.SessionInputDeliveryAfterTurn,
			QueueCap:  1,
			Now:       now,
			SyntheticPrompt: &store.SessionInputSyntheticPrompt{
				RunID:    watch.WakeMessageID(),
				Metadata: []byte(`{"kind":"session_reply","reason":"completed"}`),
			},
		}
		if ok, err := db.DeliverReplyWatch(ctx, watchID, wake, false); err != nil || !ok {
			t.Fatalf("delivery: %v, %v", ok, err)
		}
		if entry, err := db.GetSessionInputQueueEntry(ctx, "peer-a", wake.ID); err != nil || entry.Text != "result" {
			t.Fatalf("wake: %+v, %v", entry, err)
		}
	})
}

func assertAgentReachNotice(t *testing.T, db *GlobalDB, eligible bool) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	for _, want := range []bool{eligible, false} {
		if err := db.RecordAgentReachNotice(ctx, true, now); err != nil {
			t.Fatal(err)
		}
		notices, err := db.ListMigrationNotices(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, notice := range notices {
			if notice.Key == store.AgentReachNoticeKey {
				found = true
			}
		}
		if found != want {
			t.Fatalf("agent reach notice present = %t, want %t", found, want)
		}
		if err := db.DismissMigrationNotice(ctx, store.AgentReachNoticeKey, now); err != nil {
			t.Fatal(err)
		}
	}
}

func seedReachPolicies(t *testing.T, db *sql.DB, stamp, workspace string) {
	t.Helper()
	const policy = `{"workspace_paths":["/project"],"tools_mode":"list"}`
	for depth, id := range []string{"owner", "delegate"} {
		insertPrefixRow(t, db, "agent_instances", map[string]any{
			"id":                 id,
			"profile_id":         store.DefaultProfileID,
			"agent_name":         id,
			"workspace_id":       workspace,
			"state":              "starting",
			"created_by_kind":    "human",
			"created_by_id":      "",
			"depth":              depth,
			"created_at":         stamp,
			"updated_at":         stamp,
			"permission_ceiling": policy,
		})
	}
	for _, row := range []struct{ id, kind, lineage, instance string }{
		{"main", "user", "", "owner"}, {"triage", "triage", "", "delegate"}, {"spawn", "spawned", "spawn", "owner"},
		{"child", "user", "provenance", ""}, {"spawn-local", "spawned", "spawn", ""},
	} {
		values := map[string]any{
			"id":                     row.id,
			"profile_id":             store.DefaultProfileID,
			"agent_name":             "peer",
			"workspace_id":           workspace,
			"state":                  "active",
			"created_at":             stamp,
			"updated_at":             stamp,
			"session_type":           row.kind,
			"lineage_kind":           row.lineage,
			"permission_policy_json": policy,
		}
		if row.instance != "" {
			values["instance_id"] = row.instance
		}
		if row.lineage != "" {
			values["parent_session_id"] = "main"
		}
		insertPrefixRow(t, db, "sessions", values)
	}
}

func assertReachPolicies(t *testing.T, db *GlobalDB, target string) {
	t.Helper()
	for id, want := range map[string]store.PermissionIntent{
		target: store.PermissionInherit, "main": store.PermissionInherit, "triage": store.PermissionInherit,
		"child": store.PermissionInherit, "spawn": store.PermissionList, "spawn-local": store.PermissionList,
	} {
		var raw string
		if err := db.db.QueryRowContext(t.Context(), "SELECT permission_policy_json FROM sessions WHERE id = ?", id).
			Scan(&raw); err != nil {
			t.Fatal(err)
		}
		policy, err := store.DecodeSessionPermissionPolicy(raw)
		if err != nil || policy.WorkspacePathsMode != want ||
			(id != target && (policy.ToolsMode != store.PermissionList || !reflect.DeepEqual(policy.WorkspacePaths, []string{"/project"}))) {
			t.Fatalf("session %s policy: %+v, %v", id, policy, err)
		}
	}
	for id, want := range map[string]store.PermissionIntent{"owner": store.PermissionInherit, "delegate": store.PermissionList} {
		instance, err := db.Instances().Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := store.DecodeSessionPermissionPolicy(instance.PermissionCeiling)
		if err != nil || policy.WorkspacePathsMode != want || policy.ToolsMode != store.PermissionList ||
			!reflect.DeepEqual(policy.WorkspacePaths, []string{"/project"}) {
			t.Fatalf("instance %s ceiling: %+v, %v", id, policy, err)
		}
	}
}

func TestGlobalDBSessionInputQueueQuotaWaitMigration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should upgrade 00291 to 00292 losslessly and enforce quota_wait_json constraints (UT-036)",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), "global.db")

			prior, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00292_schema.sql"))
			if err != nil {
				t.Fatalf("openGlobalMigrationPrefixDatabase() error = %v", err)
			}
			now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			stamp := store.FormatTimestamp(now)
			insertPrefixRow(t, prior, "workspaces", map[string]any{
				"id":         "ws-quota-mig",
				"root_dir":   "/ws-quota-mig",
				"name":       "Quota Migration",
				"created_at": stamp,
				"updated_at": stamp,
			})
			insertPrefixRow(t, prior, "sessions", map[string]any{
				"id":           "sess-pre-00292",
				"profile_id":   store.DefaultProfileID,
				"agent_name":   "coder",
				"workspace_id": "ws-quota-mig",
				"state":        "active",
				"created_at":   stamp,
				"updated_at":   stamp,
				"session_type": "user",
			})
			// Seed a deleted predecessor, a retained input, a Goal batch cutoff, and a later input
			// so rowid gaps exist before upgrading 00291 -> 00292.
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":          "in-deleted-pre-00292",
				"session_id":  "sess-pre-00292",
				"status":      "queued",
				"mode":        "queue",
				"delivery":    "after_turn",
				"text":        "deleted predecessor",
				"enqueued_at": stamp,
				"updated_at":  stamp,
			})
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":               "in-pre-00292",
				"session_id":       "sess-pre-00292",
				"message_id":       "msg-pre-00292",
				"status":           "queued",
				"mode":             "queue",
				"delivery":         "after_turn",
				"text":             "preserve me across 00292",
				"enqueued_at":      stamp,
				"updated_at":       stamp,
				"runtime_provider": "claude",
				"runtime_model":    "claude-sonnet-4-6",
			})
			var retainedRowID int64
			if err := prior.QueryRowContext(
				ctx,
				`SELECT rowid FROM session_input_queue WHERE id = 'in-pre-00292'`,
			).Scan(&retainedRowID); err != nil {
				t.Fatalf("query retained rowid error = %v", err)
			}
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":                         "in-goal-pre-00292",
				"session_id":                 "sess-pre-00292",
				"status":                     "queued",
				"mode":                       "queue",
				"delivery":                   "after_turn",
				"text":                       "goal boundary",
				"owner_kind":                 "goal",
				"dispatchable":               0,
				"goal_input_batch_max_rowid": retainedRowID,
				"enqueued_at":                stamp,
				"updated_at":                 stamp,
			})
			insertPrefixRow(t, prior, "session_input_queue", map[string]any{
				"id":          "in-after-goal-pre-00292",
				"session_id":  "sess-pre-00292",
				"status":      "queued",
				"mode":        "queue",
				"delivery":    "after_turn",
				"text":        "later input after goal cutoff",
				"enqueued_at": stamp,
				"updated_at":  stamp,
			})
			if _, err := prior.ExecContext(
				ctx,
				`DELETE FROM session_input_queue WHERE id = 'in-deleted-pre-00292'`,
			); err != nil {
				t.Fatalf("delete predecessor row error = %v", err)
			}
			const rowBoundaryQuery = `SELECT json_group_array(json_array(rowid,id,goal_input_batch_max_rowid))
				FROM (SELECT rowid,* FROM session_input_queue ORDER BY id)`
			var beforeRows string
			if err := prior.QueryRowContext(ctx, rowBoundaryQuery).Scan(&beforeRows); err != nil {
				t.Fatalf("query pre-migration rowids error = %v", err)
			}
			// The prefix already records telemetry relocation, so the upgrade requires its destination.
			if err := bindGlobalMigrationFixtureTelemetry(ctx, prior, path); err != nil {
				t.Fatalf("bindGlobalMigrationFixtureTelemetry() error = %v", err)
			}
			if err := prior.Close(); err != nil {
				t.Fatalf("prior.Close() error = %v", err)
			}

			upgraded, err := openGlobalMigrationUpgrade(t, path)
			if err != nil {
				t.Fatalf("openGlobalMigrationUpgrade() error = %v", err)
			}
			defer func() {
				if closeErr := upgraded.Close(ctx); closeErr != nil {
					t.Errorf("upgraded.Close() error = %v", closeErr)
				}
			}()

			assertGlobalMigrationIntegrity(ctx, t, upgraded.db)
			assertTableHasColumns(
				t, upgraded.db, "session_input_queue", []string{"quota_wait_json", "quota_restored_turn_id"},
			)
			assertIndexesPresent(t, upgraded.db, "session_input_queue", "uq_session_input_queue_quota_wait_message")

			var afterRows string
			if err := upgraded.db.QueryRowContext(ctx, rowBoundaryQuery).Scan(&afterRows); err != nil {
				t.Fatalf("query post-migration rowids error = %v", err)
			}
			if afterRows != beforeRows {
				t.Fatalf("queue rowids or goal_input_batch_max_rowid changed across 00292: %s -> %s",
					beforeRows, afterRows)
			}
			var beforeCount, afterCount int
			if err := upgraded.db.QueryRowContext(
				ctx,
				`SELECT
					SUM(CASE WHEN rowid <= ?1 THEN 1 ELSE 0 END),
					SUM(CASE WHEN rowid > ?1 THEN 1 ELSE 0 END)
				FROM session_input_queue WHERE id IN ('in-pre-00292', 'in-after-goal-pre-00292')`,
				retainedRowID,
			).Scan(&beforeCount, &afterCount); err != nil {
				t.Fatalf("verify goal cutoff boundary error = %v", err)
			}
			if beforeCount != 1 || afterCount != 1 {
				t.Fatalf("goal cutoff partition after 00292 = (%d before, %d after), want (1, 1)",
					beforeCount, afterCount)
			}

			preserved, err := upgraded.GetSessionInputQueueEntry(ctx, "sess-pre-00292", "in-pre-00292")
			if err != nil {
				t.Fatalf("GetSessionInputQueueEntry(preserved) error = %v", err)
			}
			if preserved.Text != "preserve me across 00292" || preserved.QuotaWait != nil ||
				preserved.RestoredTurnID != "" || preserved.MessageID != "msg-pre-00292" ||
				preserved.Runtime.Provider != "claude" {
				t.Fatalf("preserved row = %+v, want intact pre-migration row", preserved)
			}

			// CHECK constraint rejects malformed quota_wait_json.
			if _, execErr := upgraded.db.ExecContext(ctx, `INSERT INTO session_input_queue (
			id, session_id, message_id, status, mode, delivery, text, enqueued_at, updated_at, quota_wait_json
		) VALUES ('in-bad-json', 'sess-pre-00292', 'quota:bad', 'queued', 'queue', 'after_turn', 'bad', ?, ?, 'not-json')`,
				stamp, stamp); execErr == nil {
				t.Fatal("expected CHECK constraint failure for invalid quota_wait_json")
			}

			// Unique index enforces one quota wait row per (session_id, message_id) across statuses.
			wait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-mig-1",
				Provider: "claude", Model: "claude-sonnet-4-6",
				WaitStartedAt: now, RefusedAt: now, Attempt: 1,
			}
			first, created, err := upgraded.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID:        "in-mig-wait-1",
				SessionID: "sess-pre-00292",
				MessageID: store.QuotaWaitMessageID("turn-mig-1"),
				Text:      "wait row",
				QuotaWait: wait,
				Now:       now,
			})
			if err != nil || !created {
				t.Fatalf("EnqueueQuotaWaitInput(1) = (%+v, %t, %v)", first, created, err)
			}
			second, created, err := upgraded.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID:        "in-mig-wait-2",
				SessionID: "sess-pre-00292",
				MessageID: store.QuotaWaitMessageID("turn-mig-1"),
				Text:      "dup row",
				QuotaWait: wait,
				Now:       now.Add(time.Second),
			})
			if err != nil || created || second.ID != first.ID {
				t.Fatalf("EnqueueQuotaWaitInput(dup) = (%+v, %t, %v), want existing %q", second, created, err, first.ID)
			}
		},
	)
}
