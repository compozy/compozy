package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func testComponentMigration(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	owner := testSessionDBOwner("sess-component-migration")
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	prefix := sessionMigrationPrefixBefore(t, "00013_schema.sql")
	before, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
		return store.Apply(ctx, db, prefix)
	})
	if err != nil {
		t.Fatal(err)
	}
	closeBefore := registerTestSQLDBCleanup(t, "component migration predecessor", before)
	// Seed an event, its entry header and its two incremental text part rows.
	for _, stmt := range []string{
		`INSERT INTO session_db_owner VALUES (1,'sess-component-migration','ws-sessiondb-test')`,
		`INSERT INTO transcript_projection_state VALUES (1,4,0,'g0:s1')`,
		`INSERT INTO events (id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key)
			VALUES ('initial',1,'turn-a','agent_message','coder','{"text":"Keep"}','2026-12-09T12:00:00Z','g0:s1')`,
		`INSERT INTO transcript_entries (entry_key,kind,logical_id,turn_id,base_message_id,message_id,
			start_sequence,updated_sequence,complete,message_json,part_count)
			VALUES ('g0:s1','assistant','assistant:turn-a','turn-a','turn-a','turn-a',1,1,0,'{"id":"turn-a","role":"assistant"}',1)`,
		`INSERT INTO transcript_entry_parts VALUES ('g0:s1',0,0,0,'{"type":"text","id":"p1","state":"streaming"}'),
			('g0:s1',0,7,1,'Keep')`,
	} {
		if _, err := before.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	want := componentMigrationRows(t, before)
	if err := closeBefore(); err != nil {
		t.Fatal(err)
	}
	db, err := OpenSessionDB(ctx, owner, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	if got := componentMigrationRows(t, db.readDB); got != want {
		t.Fatalf("migration changed existing rows: got %q, want %q", got, want)
	}
	var count int
	err = db.readDB.QueryRowContext(ctx, "SELECT count(*) FROM component_blocks").Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("component_blocks row count = %d, err = %v, want 0", count, err)
	}
	status, err := store.Status(ctx, db.db, MigrationStream())
	if err != nil || status.Version != testSessionMigrationHead {
		t.Fatalf("migration status = %+v, %v", status, err)
	}
}

func componentMigrationRows(t *testing.T, db *sql.DB) [3]string {
	t.Helper()
	var rows [3]string
	err := db.QueryRowContext(t.Context(), `SELECT
		(SELECT json_group_array(json_array(id,sequence,turn_id,type,agent_name,content,archived,timestamp,transcript_entry_key)) FROM events),
		(SELECT json_group_array(json_array(entry_key,kind,logical_id,turn_id,base_message_id,message_id,start_sequence,
			updated_sequence,complete,message_json,part_count)) FROM transcript_entries),
		(SELECT json_group_array(json_array(entry_key,part_index,field,sequence,content)) FROM transcript_entry_parts)`).
		Scan(&rows[0], &rows[1], &rows[2])
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func testComponentProjection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-component-projection")
	queries := sqlcgen.New(db.readDB)
	recordEvent := func(event acp.AgentEvent) {
		t.Helper()
		if err := db.Record(ctx, canonicalStoreEvent(t, event, "coder")); err != nil {
			t.Fatal(err)
		}
	}
	const turn = "turn-a"
	recordEvent(acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: "toolu_1", Title: "Fixture", TurnID: turn})
	recordEvent(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "before", TurnID: turn})
	before, err := queries.GetTranscriptProjectionState(ctx)
	if err != nil || before.ActiveEntryKey == "" {
		t.Fatalf("active state before component = %+v, %v", before, err)
	}
	appendComponent := func(id, toolID string) {
		t.Helper()
		record := componentStorageRecord(id, "dl_current")
		record.ToolCallID, record.TurnID = toolID, turn
		row, inserted, err := db.ClaimComponent(ctx, record)
		if err != nil || !inserted {
			t.Fatalf("claim %s: %+v %t %v", id, row, inserted, err)
		}
		row.Status, row.Block = store.ComponentOK, json.RawMessage(`{"block":"v1","root":{"type":"text","props":{"content":"snapshot"}}}`)
		if _, err := db.FinalizeComponent(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	appendComponent("cb_first", "toolu_1")
	recordEvent(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "after", TurnID: turn})
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || len(page.Entries) != 1 {
		t.Fatalf("streaming page = %+v, %v, want one entry", page, err)
	}
	parts := page.Entries[0].Message.Parts
	if len(parts) < 3 || parts[len(parts)-3].Text != "before" ||
		parts[len(parts)-2].ID != "cb_first" || parts[len(parts)-1].Text != "after" {
		t.Fatalf("component and split text parts = %+v", parts)
	}
	after, err := queries.GetTranscriptProjectionState(ctx)
	if err != nil || before != after {
		t.Fatalf("active state after component = %+v, %v, want %+v", after, err, before)
	}
	firstRows, err := queries.ListTranscriptEntryParts(ctx, before.ActiveEntryKey)
	if err != nil {
		t.Fatal(err)
	}
	// A second handle starts with an empty fold cache and restores this entry from assigned events.
	reopened, err := OpenSessionDB(ctx, testSessionDBOwner(db.SessionID()), db.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	db = reopened
	appendComponent("cb_second", "")
	newRows, err := sqlcgen.New(reopened.readDB).ListTranscriptEntryParts(ctx, before.ActiveEntryKey)
	if err != nil || len(newRows) != len(firstRows)+2 {
		t.Fatalf("part rows after restore = %d, %v, want two new rows after %d", len(newRows), err, len(firstRows))
	}
	for i, row := range firstRows {
		// Appending any data part settles the previous streaming text header.
		if row.PartIndex == int64(len(parts)-1) && row.Field == partHeaderField {
			continue
		}
		if row != newRows[i] {
			t.Fatalf("existing part row %d changed: %+v -> %+v", i, row, newRows[i])
		}
	}
	page, err = reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || len(page.Entries) != 1 {
		t.Fatalf("restored page = %+v, %v", page, err)
	}
	restoredParts := page.Entries[0].Message.Parts
	if len(restoredParts) != len(parts)+1 || restoredParts[len(parts)].ID != "cb_second" ||
		!reflect.DeepEqual(restoredParts[len(parts)-2], parts[len(parts)-2]) {
		t.Fatalf("restored component parts = %+v", restoredParts)
	}

	reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner(reopened.SessionID()), reopened.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	replayed, err := reader.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || !reflect.DeepEqual(page, replayed) {
		t.Fatalf("reopened page = %+v, %v, want %+v", replayed, err, page)
	}
}

func TestSessionDBComponentClaimRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should recover orphaned claims and roll back a failed finalization [IT-025]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-component-claims")
		stale, inserted, err := db.ClaimComponent(ctx, componentStorageRecord("cb_stale", "dl_old"))
		if err != nil || !inserted {
			t.Fatalf("old claim = %+v, %t, %v", stale, inserted, err)
		}
		current, inserted, err := db.ClaimComponent(ctx, componentStorageRecord("cb_current", "dl_current"))
		if err != nil || !inserted {
			t.Fatalf("current claim = %+v, %t, %v", current, inserted, err)
		}
		_, err = db.db.ExecContext(ctx, `CREATE TRIGGER stop_component_write BEFORE INSERT ON events
			WHEN NEW.type = 'component_block' BEGIN SELECT RAISE(ABORT, 'test rollback'); END`)
		if err != nil {
			t.Fatal(err)
		}
		stale.Status, stale.ErrorCode = store.ComponentError, store.ComponentRenderInterrupted
		if _, err := db.FinalizeComponent(ctx, stale); err == nil {
			t.Fatal("event failure committed the component")
		}
		pending, err := db.ComponentBlock(ctx, stale.BlockID)
		if err != nil || pending.Status != store.ComponentPending {
			t.Fatalf("rolled-back claim = %+v, %v", pending, err)
		}
		if events, err := db.Query(ctx, store.EventQuery{Limit: 5}); err != nil || len(events) != 0 {
			t.Fatalf("events after rollback = %+v, %v", events, err)
		}
		if _, err := db.db.ExecContext(ctx, "DROP TRIGGER stop_component_write"); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenSessionDBWithComponentRecovery(ctx, testSessionDBOwner(db.SessionID()), db.Path(), current.ClaimOwner)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		recovered, err := reopened.ComponentBlock(ctx, stale.BlockID)
		if err != nil || recovered.Status != stale.Status || recovered.ErrorCode != stale.ErrorCode {
			t.Fatalf("recovered claim = %+v, %v, wanted interrupted immediately (opened after %s)", recovered, err, time.Since(at))
		}
		active, err := reopened.ComponentBlock(ctx, current.BlockID)
		if err != nil || active.Status != store.ComponentPending {
			t.Fatalf("current claim after recovery = %+v, %v", active, err)
		}
		if _, err := reopened.FinalizeComponent(ctx, stale); !errors.Is(err, store.ErrComponentClaimLost) {
			t.Fatalf("second finalization = %v", err)
		}
		events, err := reopened.Query(ctx, store.EventQuery{Limit: 5})
		if err != nil || !slices.EqualFunc(events, []store.SessionEvent{{Type: store.ComponentBlockEvent}}, func(a, b store.SessionEvent) bool {
			return a.Type == b.Type
		}) {
			t.Fatalf("events after recovery = %+v, %v", events, err)
		}
	})
}

func componentStorageRecord(id, owner string) store.ComponentRecord {
	return store.ComponentRecord{
		BlockID: id, DedupeKey: "hosted:" + id, ClaimOwner: owner, Origin: transcriptblock.OriginTool,
		ComponentID: "ext.fixture.issue_card", Title: "Fixture issue", Extension: "fixture", ExtensionVersion: "0.1.0",
		Props: json.RawMessage(`{}`),
	}
}
