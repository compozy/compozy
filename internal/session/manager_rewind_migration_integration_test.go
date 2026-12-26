//go:build integration

package session

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

// Invariant: legacy retries preserve the audited cut, and resume finishes a separate interrupted cut.
// Owner: session manager. Each entry point needs its own pending receipt because both reconcile it.
func TestManagerRewindMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should inspect old receipts before the first background upgrade [IT-004]", testBootRewindRecovery)
	t.Run(
		"Should defer repairing a current schema's transcript projection until the first user read",
		func(t *testing.T) {
			t.Parallel()
			h, s := stoppedRewindBootSession(t)
			ctx := t.Context()
			db, err := store.OpenSQLiteDatabase(ctx, s.DBPath(), nil)
			if err != nil {
				t.Fatal(err)
			}
			const earlier = transcript.ProjectionVersion - 1
			_, err = db.ExecContext(ctx, "UPDATE transcript_projection_state SET projection_version = ?", earlier)
			if err := errors.Join(err, db.Close()); err != nil {
				t.Fatal(err)
			}
			filter, err := h.manager.RecoverCheckpointRewinds(ctx, nil)
			if err != nil || filter == nil || filter.blocks(ctx, s.ID) {
				t.Fatalf("boot blocked the idle session, error=%v", err)
			}
			requireStoredProjectionVersion(t, s.DBPath(), earlier)
			if _, err := h.manager.Events(ctx, s.ID, store.EventQuery{}); err != nil {
				t.Fatal(err)
			}
			requireStoredProjectionVersion(t, s.DBPath(), transcript.ProjectionVersion)
		},
	)
	t.Run("Should leave an absent history missing at boot", func(t *testing.T) {
		t.Parallel()
		h, s := stoppedRewindBootSession(t)
		if err := os.Rename(s.DBPath(), s.DBPath()+".offline"); err != nil {
			t.Fatal(err)
		}
		filter, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil)
		if err != nil || filter == nil || filter.blocks(t.Context(), s.ID) {
			t.Fatalf("missing history at boot, error=%v", err)
		}
		if _, err := os.Stat(s.DBPath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("boot recreated a missing history, stat error=%v", err)
		}
	})
	t.Run("Should withhold recovery for malformed session metadata", func(t *testing.T) {
		t.Parallel()
		h, s := stoppedRewindBootSession(t)
		path := store.SessionMetaFile(filepath.Dir(s.DBPath()))
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		filter, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil)
		if err == nil || filter == nil || !filter.blocks(t.Context(), s.ID) {
			t.Fatalf("boot admitted unreadable metadata, error=%v", err)
		}
	})

	t.Run(
		"Should preserve an interrupted rewind when the first read upgrades its history [IT-004]",
		func(t *testing.T) {
			t.Parallel()
			h, id := legacyRewindHarness(t)
			if _, err := h.manager.Events(t.Context(), id, store.EventQuery{}); err != nil {
				t.Fatal(err)
			}
			pending, found, err := h.manager.pendingRewind(t.Context(), id)
			if err != nil || !found || pending.IdempotencyKey != "interrupted" || pending.Finalized {
				t.Fatalf("pending receipt after first read = %+v, %t, %v", pending, found, err)
			}
			requireRewindAudits(t, h, id, "completed")
			requireLegacyRewindReplay(t, h, id)
			requireLegacyRewindRecovered(t, h, id)
		},
	)

	t.Run("Should serialize external metadata and manager reads of a legacy history", func(t *testing.T) {
		t.Parallel()
		h, id := legacyRewindHarness(t)
		ctx := t.Context()
		target, err := h.manager.resolveRecorderOpenTarget(ctx, id, true)
		if err != nil || target.stored == nil {
			t.Fatalf("stopped history unavailable: %v", err)
		}
		start := make(chan struct{})
		results := make(chan error, 2)
		go func() {
			<-start
			reader, openErr := sessiondb.OpenExistingSessionReader(ctx, target.stored.owner, target.stored.dbPath)
			if openErr == nil {
				openErr = reader.Close(ctx)
			}
			results <- openErr
		}()
		go func() {
			<-start
			_, readErr := h.manager.Events(ctx, id, store.EventQuery{})
			results <- readErr
		}()
		close(start)
		for range cap(results) {
			if err := <-results; err != nil {
				t.Errorf("first read = %v", err)
			}
		}
		requireRewindAudits(t, h, id, "completed")
		requireLegacyRewindReplay(t, h, id)
	})

	t.Run("Should replay the original five-field request after migration [IT-004]", func(t *testing.T) {
		t.Parallel()
		h, id := migratedRewindHarness(t)
		requireLegacyRewindReplay(t, h, id)
		requireLegacyRewindRecovered(t, h, id)

		if err := h.manager.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		starts := len(h.driver.startCalls)
		requireLegacyRewindReplay(t, h, id)
		if _, active := h.manager.Get(id); active || len(h.driver.startCalls) != starts {
			t.Fatal("a finalized retry restarted the stopped session")
		}
		requireRewindAudits(t, h, id, "completed", "interrupted")
	})

	t.Run("Should finish the interrupted cut on resume and rewind after the archived gap [IT-004]", func(t *testing.T) {
		t.Parallel()
		h, id := migratedRewindHarness(t)
		resumed, err := h.manager.Resume(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if resumed.ID != id || resumed.Info().TranscriptEpoch != 2 {
			t.Fatalf("resumed session = %+v", resumed.Info())
		}
		requireLegacyRewindRecovered(t, h, id)
		checkpointPrompts(t, h, id, "after migration")
		cp := checkpointPage(t, h.manager, id, 1).Checkpoints[0]
		if cp.Sequence <= 3 {
			t.Fatalf("new prompt sequence = %d, want a sequence after the archived span", cp.Sequence)
		}
		preview := checkpointPreviewFor(t, h.manager, id, cp.MessageID)
		result, err := h.manager.RewindConversation(t.Context(), id, checkpointRequest(preview, "new-cut"))
		if err != nil || result.Replayed || result.TranscriptEpoch != 3 || result.DraftText != "after migration" ||
			result.ArchivedFrom != cp.Sequence || result.DiscardedTurns != 1 {
			t.Fatalf("new rewind = %+v, %v", result, err)
		}
		checkpointPage(t, h.manager, id, 0)
		requireLegacyRewindReplay(t, h, id)
		requireRewindAudits(t, h, id, "completed", "interrupted", "new-cut")
	})
}

func stoppedRewindBootSession(t *testing.T) (*harness, *Session) {
	t.Helper()
	h := newHarness(t)
	s := createSession(t, h)
	if err := h.manager.Stop(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	h.manager = newManagerWithHarness(
		t,
		h,
		withDefaultQueryStoreRuntime(),
		WithSessionCheckpoints(CheckpointDependencies{
			Config: config.DefaultSessionCheckpointsConfig(),
		}),
	)
	shutdownQueryStoreRuntimeForTest(t, h.manager)
	return h, s
}

func requireStoredProjectionVersion(t *testing.T, path string, want int64) {
	t.Helper()
	db, err := store.OpenSQLiteReadPool(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	var got int64
	err = db.QueryRowContext(t.Context(), "SELECT projection_version FROM transcript_projection_state").Scan(&got)
	if err := errors.Join(err, db.Close()); err != nil || got != want {
		t.Fatalf("stored projection version = %d, want %d, error=%v", got, want, err)
	}
}

type rewindHistoryFixture struct {
	version                                  int64
	completed, foreignOwner, missingReceipts bool
}

// Boot has no watermark on the first upgrade. A clear history must keep its old schema.
// A pending cut must finish before ordinary session reads can trigger a migration.
func testBootRewindRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		fixture rewindHistoryFixture
	}{
		{"Should defer histories that predate receipts", rewindHistoryFixture{version: 5}},
		{"Should defer the first receipt schema with no rows", rewindHistoryFixture{version: 6}},
		{"Should defer earlier rewinds with audit events", rewindHistoryFixture{version: 13, completed: true}},
		{"Should defer finalized rewinds", rewindHistoryFixture{version: 14, completed: true}},
		{"Should finish an earlier rewind without its audit event", rewindHistoryFixture{version: 13}},
		{"Should finish an unfinalized rewind", rewindHistoryFixture{version: 14}},
		{"Should block a database with a different workspace owner", rewindHistoryFixture{version: 13, foreignOwner: true}},
		{"Should block a database with unreadable receipts", rewindHistoryFixture{version: 14, missingReceipts: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := tc.fixture
			h, id := rewindHistoryHarness(
				t,
				f,
				withDefaultQueryStoreRuntime(),
				WithSessionCheckpoints(CheckpointDependencies{
					Config: config.DefaultSessionCheckpointsConfig(),
				}),
			)
			shutdownQueryStoreRuntimeForTest(t, h.manager)
			ctx := t.Context()
			visited := false
			filter, err := h.manager.RecoverCheckpointRewinds(ctx, func(candidate string) bool {
				visited = visited || candidate == id
				return false
			})
			if !visited || filter == nil {
				t.Fatalf("boot missed history %q, visited=%t, error=%v", id, visited, err)
			}
			if f.foreignOwner || f.missingReceipts {
				if err == nil || !filter.blocks(ctx, id) {
					t.Fatalf("boot did not block unreadable history, error=%v", err)
				}
				if f.foreignOwner && !errors.Is(err, sessiondb.ErrSessionDBOwnerMismatch) {
					t.Fatalf("foreign owner error = %v", err)
				}
			} else if err != nil || filter.blocks(ctx, id) {
				t.Fatalf("boot blocked readable history, error=%v", err)
			} else if f.version >= 13 && !f.completed {
				if _, active := h.manager.Get(id); !active {
					t.Fatal("boot did not resume the interrupted rewind")
				}
				requireLegacyRewindRecovered(t, h, id)
				reportSessionStop(t, h, id)
				return
			}
			requireOriginalRewindVersion(t, h, id, f.version)
		})
	}
}

func requireOriginalRewindVersion(t *testing.T, h *harness, id string, version int64) {
	t.Helper()
	path := store.SessionDBFile(filepath.Join(h.homePaths.SessionsDir, id))
	db, err := store.OpenSQLiteReadPool(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	status, err := store.Status(t.Context(), db, sessiondb.MigrationStream())
	if err != nil || status.Version != version {
		t.Fatalf("boot changed history at version %d, got %+v, error=%v", version, status, err)
	}
}

func legacyRewindHarness(t *testing.T) (*harness, string) {
	t.Helper()
	return rewindHistoryHarness(t, rewindHistoryFixture{version: 13})
}

func rewindHistoryHarness(t *testing.T, f rewindHistoryFixture, extra ...Option) (*harness, string) {
	t.Helper()
	ctx := t.Context()
	epochs := newFakeTranscriptEpochStore()
	h := newHarness(t, WithTranscriptEpochStore(epochs))
	s := createSession(t, h)
	stopCheckpointHarness(t, h, s.ID)
	if err := h.manager.Stop(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := epochs.EnsureSessionTranscriptEpoch(ctx, store.SessionTranscriptEpochUpdate{
		SessionID: s.ID, Minimum: 1,
	}); err != nil {
		t.Fatal(err)
	}
	path := store.SessionDBFile(t.TempDir())
	f.seed(t, path, s.ID, s.WorkspaceID)
	substituteManagerSessionDBFamily(t, s.DBPath(), path)
	h.manager = newManagerWithHarness(t, h, append([]Option{WithTranscriptEpochStore(epochs)}, extra...)...)
	return h, s.ID
}

func migratedRewindHarness(t *testing.T) (*harness, string) {
	t.Helper()
	h, id := legacyRewindHarness(t)
	ctx := t.Context()
	if err := h.manager.UpgradeSessionDatabase(ctx, id); err != nil {
		t.Fatal(err)
	}
	pending, found, err := h.manager.pendingRewind(ctx, id)
	if err != nil || !found || pending.IdempotencyKey != "interrupted" || pending.Finalized {
		t.Fatalf("pending receipt after migration = %+v, %t, %v", pending, found, err)
	}
	requireRewindAudits(t, h, id, "completed")
	return h, id
}

func requireLegacyRewindReplay(t *testing.T, h *harness, id string) {
	t.Helper()
	for _, opts := range []ConversationRewindOptions{
		{MessageID: "old", IdempotencyKey: "completed", ExpectedMaxSequence: 1},
		{MessageID: "old", IdempotencyKey: "completed", ExpectedMaxSequence: 1, RestoreFiles: false, StopIfRunning: false},
	} {
		got, err := h.manager.RewindConversation(t.Context(), id, opts)
		if err != nil || !got.Replayed || got.Generation != 1 || got.MaxSequence != 0 || got.TranscriptEpoch != 1 ||
			got.TargetMessageID != "old" || got.DraftText != "first" || got.FilesRestored || got.StoppedActiveTurn {
			t.Fatalf("legacy retry = %+v, %v", got, err)
		}
	}
}

func requireLegacyRewindRecovered(t *testing.T, h *harness, id string) {
	t.Helper()
	if pending, found, err := h.manager.pendingRewind(t.Context(), id); err != nil || found {
		t.Fatalf("pending after recovery = %+v, %t, %v", pending, found, err)
	}
	page := checkpointPage(t, h.manager, id, 0)
	hash := version13RewindHash(id, "later", 1, 1, 3)
	receipt, found, err := h.manager.rewindReceipt(t.Context(), id, "interrupted", hash)
	if err != nil || !found || !receipt.Finalized || receipt.TranscriptEpoch != 2 ||
		receipt.Generation != page.Generation || receipt.MaxSequence != page.MaxSequence {
		t.Fatalf("recovered receipt = %+v, %t, %v", receipt, found, err)
	}
	requireRewindAudits(t, h, id, "completed", "interrupted")
}

func requireRewindAudits(t *testing.T, h *harness, id string, keys ...string) {
	t.Helper()
	audits, err := h.manager.Events(t.Context(), id, store.EventQuery{
		Type: eventspkg.SessionConversationRewound, Archive: store.EventArchiveArchived,
	})
	if err != nil || len(audits) != len(keys) {
		t.Fatalf("rewind audits = %v, %v", audits, err)
	}
	for i, key := range keys {
		if audits[i].ID != "rewind:"+key {
			t.Fatalf("audit %d = %q, want rewind:%s", i, audits[i].ID, key)
		}
	}
}

// Freeze the pre-upgrade JSON bytes independently of the current request encoder.
func version13RewindHash(id, message string, epoch, generation, sequence int64) string {
	payload := fmt.Sprintf(
		`{"session_id":%q,"message_id":%q,"expected_epoch":%d,"expected_generation":%d,"expected_max_sequence":%d}`,
		id, message, epoch, generation, sequence,
	)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
}

func (f rewindHistoryFixture) seed(t *testing.T, path, id, workspaceID string) {
	t.Helper()
	ctx := t.Context()
	version := min(f.version, 13)
	db, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
		stepper, err := store.NewMigrationStepper(ctx, db, sessiondb.MigrationStream())
		if err != nil {
			return err
		}
		_, err = stepper.UpTo(ctx, version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	status, err := store.Status(ctx, db, sessiondb.MigrationStream())
	if err != nil || status.Version != version {
		t.Fatalf("legacy schema = %+v, %v", status, err)
	}
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	if f.foreignOwner {
		workspaceID = "ws-foreign"
	}
	insert(`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`, id, workspaceID)
	if version < 13 {
		return
	}
	insert(`INSERT INTO transcript_projection_state (singleton,projection_version,generation)
		VALUES (1,?,2)`, transcript.ProjectionVersion)
	insert(`INSERT INTO events (id,sequence,turn_id,type,agent_name,content,archived,timestamp,transcript_entry_key)
		VALUES ('old',1,'t1','user_message','coder','{"text":"first"}',1,'2026-12-01T10:00:00Z','g0:s1'),
		       ('rewind:completed',2,'t1',?,'coder','{}',1,'2026-12-01T10:01:00Z',''),
		       ('later',3,'t2','user_message','coder','{"text":"second"}',1,'2026-12-01T10:02:00Z','g1:s3')`,
		eventspkg.SessionConversationRewound)
	insert(`INSERT INTO conversation_rewind_state
		(singleton,target_message_id,covered_through_sequence,messages_json,updated_at)
		VALUES (1,'later',2,'[]','2026-12-01T10:03:00Z')`)
	insert(`INSERT INTO conversation_rewind_receipts
		(idempotency_key,request_hash,target_message_id,archived_from_sequence,archived_to_sequence,
		 archived_event_count,generation,max_sequence,transcript_epoch,draft_text,created_at)
		VALUES ('completed',?,'old',1,1,1,1,0,1,'first','2026-12-01T10:01:00Z'),
		       ('interrupted',?,'later',3,3,1,2,0,2,'second','2026-12-01T10:03:00Z')`,
		version13RewindHash(id, "old", 0, 0, 1), version13RewindHash(id, "later", 1, 1, 3))
	if f.completed {
		insert(`INSERT INTO events (id,sequence,turn_id,type,agent_name,content,archived,timestamp,transcript_entry_key)
			VALUES ('rewind:interrupted',4,'t2',?,'coder','{}',1,'2026-12-01T10:04:00Z','')`,
			eventspkg.SessionConversationRewound)
	}
	if f.version > version {
		stepper, err := store.NewMigrationStepper(ctx, db, sessiondb.MigrationStream())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stepper.UpTo(ctx, f.version); err != nil {
			t.Fatal(err)
		}
	}
	if f.missingReceipts {
		insert(`DROP TABLE conversation_rewind_receipts`)
	}
}
