package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcriptblock"
)

func testComponentMigration(t *testing.T) {
	t.Parallel()
	for _, tail := range []string{"00013_schema.sql", "00019_schema.sql"} {
		t.Run("Should preserve projected rows before "+tail, func(t *testing.T) { testProjectedRowsMigration(t, tail) })
	}
}

func testProjectedRowsMigration(t *testing.T, tail string) {
	t.Helper()
	ctx := t.Context()
	owner := testSessionDBOwner("sess-component-migration")
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	prefix := sessionMigrationPrefixBefore(t, tail)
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
		`INSERT INTO transcript_entry_parts(entry_key,part_index,field,sequence,content) VALUES ('g0:s1',0,0,0,'{"type":"text","id":"p1","state":"streaming"}'),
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
	if tail != "00019_schema.sql" {
		return
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	t.Run("Should reopen preserved history after a version 18 refusal", func(t *testing.T) {
		ctx := t.Context()
		older, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			return store.Apply(ctx, db, prefix)
		})
		if older != nil {
			registerTestSQLDBCleanup(t, "unexpected downgrade", older)
			t.Fatal("the older migration stream opened a newer session")
		}
		refusal, ok := errors.AsType[*store.MigrationRefusalError](err)
		if !errors.Is(err, store.ErrSchemaAhead) || !ok || refusal.Stream != prefix.Name ||
			refusal.Version != status.Version || refusal.MaxVersion != 18 {
			t.Fatalf("older migration refusal = %v, want schema_ahead for session version 18", err)
		}
		recovered, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := recovered.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		if got := componentMigrationRows(t, recovered.readDB); got != want {
			t.Fatalf("older binary refusal changed history: got %q, want %q", got, want)
		}
	})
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
	claimComponent := func(id, toolID string) store.ComponentRecord {
		t.Helper()
		record := componentStorageRecord(id, "dl_current")
		record.ToolCallID, record.TurnID = toolID, turn
		row, event, err := db.ClaimComponent(ctx, record)
		if err != nil || event.Sequence == 0 {
			t.Fatalf("claim %s: %+v, %+v, %v", id, row, event, err)
		}
		return row
	}
	finalizeComponent := func(row store.ComponentRecord) {
		t.Helper()
		row.Status = store.ComponentOK
		row.Block = json.RawMessage(`{"block":"v1","root":{"type":"text","props":{"content":"snapshot"}}}`)
		if _, err := db.FinalizeComponent(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	first := claimComponent("cb_first", "toolu_1")
	recordEvent(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "after", TurnID: turn})
	pendingRows, err := queries.ListTranscriptEntryParts(ctx, before.ActiveEntryKey)
	if err != nil {
		t.Fatal(err)
	}
	finalizeComponent(first)
	finalRows, err := queries.ListTranscriptEntryParts(ctx, before.ActiveEntryKey)
	if err != nil || len(finalRows) != len(pendingRows) {
		t.Fatalf("finalization wrote %d part rows after %d: %v", len(finalRows), len(pendingRows), err)
	}
	changed := 0
	for i, row := range pendingRows {
		if row == finalRows[i] {
			continue
		}
		var data store.ComponentRecord
		if err := json.Unmarshal([]byte(finalRows[i].Content), &data); row.Field != partDataField ||
			err != nil || data.BlockID != first.BlockID || data.Status != store.ComponentOK ||
			row.PartIndex != finalRows[i].PartIndex {
			t.Fatalf("unexpected part update: %+v -> %+v", row, finalRows[i])
		}
		changed++
	}
	if changed != 1 {
		t.Fatalf("finalization updated %d part fields, want one", changed)
	}
	recordEvent(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: " again", TurnID: turn})
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || len(page.Entries) != 1 {
		t.Fatalf("streaming page = %+v, %v, want one entry", page, err)
	}
	parts := page.Entries[0].Message.Parts
	if len(parts) < 3 || parts[len(parts)-3].Text != "before" ||
		parts[len(parts)-2].ID != first.BlockID || parts[len(parts)-1].Text != "after again" {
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
	second := claimComponent("cb_second", "")
	finalizeComponent(second)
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
	if len(restoredParts) != len(parts)+1 || restoredParts[len(parts)].ID != second.BlockID ||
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

	const lateTool = "toolu_late"
	third := claimComponent("cb_third", lateTool)
	fallback, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || len(fallback.Entries) != 2 {
		t.Fatalf("pending component without a tool route = %+v, %v", fallback, err)
	}
	assertStandaloneComponent(t, fallback.Entries[1], third.BlockID, store.ComponentPending, "")
	recordEvent(acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: lateTool, Title: "Late tool", TurnID: turn})
	finalizeComponent(third)
	resolved, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
	if err != nil || len(resolved.Entries) != 2 || len(resolved.Entries[0].Message.Parts) != len(restoredParts)+2 ||
		resolved.Entries[1].StartSequence != fallback.Entries[1].StartSequence {
		t.Fatalf("tool route created after the claim changed the component placement: %+v, %v", resolved, err)
	}
	assertStandaloneComponent(t, resolved.Entries[1], third.BlockID, store.ComponentOK, "")
}

func testComponentRedaction(t *testing.T) {
	t.Parallel()
	t.Cleanup(redact.RegisterDynamicSecret(string(transcriptblock.NodeMarkdown)))
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-component-redaction")
	record, _, err := db.ClaimComponent(ctx, componentStorageRecord("cb_redacted", "dl_current"))
	if err != nil {
		t.Fatal(err)
	}
	record.Status = store.ComponentOK
	const columns = `"columns":[{"key":"password","kind":"number","label":"Password"},` +
		`{"key":"password_history","kind":"sparkline","label":"History"}]`
	const chart = `{"kind":"line","labels":["First","Second"],"series":[{"label":"Series","values":[12345678,2.5]}]}`
	record.Block = json.RawMessage(`{"block":"v1","root":{"type":"card","props":{},"children":[` +
		`{"type":"markdown","props":{"content":"Show markdown"}},` +
		`{"type":"table","props":{` + columns + `,"rows":[{"cells":{"password":12345678,"password_history":[12345678]}}]}},` +
		`{"type":"chart","props":` + chart + `}]}}`)
	finalized, err := db.FinalizeComponent(ctx, record)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.ComponentBlock(ctx, record.BlockID)
	if err != nil {
		t.Fatal(err)
	}
	block, err := transcriptblock.Decode(saved.Block, transcriptblock.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != store.ComponentOK || len(block.Root.Children) != 3 {
		t.Fatalf("saved snapshot has status %q and %d children", saved.Status, len(block.Root.Children))
	}
	children := block.Root.Children
	if children[0].Type != transcriptblock.NodeMarkdown ||
		string(children[0].Props) != `{"content":"Show [REDACTED]"}` {
		t.Fatal("saved component did not preserve the node type and redact its content")
	}
	const wantTable = `{` + columns + `,"rows":[{"cells":{"password":"[REDACTED]","password_history":[]}}]}`
	if children[1].Type != transcriptblock.NodeTable || string(children[1].Props) != wantTable {
		t.Fatal("saved component did not redact the sensitive numeric cells")
	}
	if children[2].Type != transcriptblock.NodeChart || string(children[2].Props) != chart {
		t.Fatal("saved component changed the ordinary chart values")
	}
	events, err := db.Query(ctx, store.EventQuery{Limit: 5, Forward: true})
	if err != nil || len(events) != 2 || events[1].ID != finalized.ID {
		t.Fatalf("expected the component claim and finalization events, got %d events and error %v", len(events), err)
	}
	var eventRecord store.ComponentRecord
	if err := json.Unmarshal([]byte(events[1].Content), &eventRecord); err != nil {
		t.Fatal(err)
	}
	if eventRecord.Status != saved.Status || string(eventRecord.Block) != string(saved.Block) {
		t.Fatal("stored event and component row disagree on the redacted snapshot")
	}
}

func TestSessionDBComponentClaimRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should recover orphaned claims and roll back a failed finalization [IT-025]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-component-claims")
		stale, staleClaim, err := db.ClaimComponent(ctx, componentStorageRecord("cb_stale", "dl_old"))
		if err != nil || staleClaim.Sequence == 0 {
			t.Fatalf("old claim = %+v, %+v, %v", stale, staleClaim, err)
		}
		current, currentClaim, err := db.ClaimComponent(ctx, componentStorageRecord("cb_current", "dl_current"))
		if err != nil || currentClaim.Sequence <= staleClaim.Sequence {
			t.Fatalf("current claim = %+v, %+v, %v", current, currentClaim, err)
		}
		if row, event, err := db.ClaimComponent(ctx, current); err != nil ||
			row.BlockID != current.BlockID || event.Sequence != 0 {
			t.Fatalf("duplicate claim = %+v, %+v, %v", row, event, err)
		}

		before, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(before.Entries) != 2 {
			t.Fatalf("claimed transcript = %+v, %v", before, err)
		}
		assertStandaloneComponent(t, before.Entries[0], stale.BlockID, store.ComponentPending, "")
		assertStandaloneComponent(t, before.Entries[1], current.BlockID, store.ComponentPending, "")
		_, err = db.db.ExecContext(ctx, `CREATE TRIGGER stop_component_write BEFORE INSERT ON events
			WHEN NEW.type = 'component_block' BEGIN SELECT RAISE(ABORT, 'test rollback'); END`)
		if err != nil {
			t.Fatal(err)
		}
		failed := componentStorageRecord("cb_failed", "dl_current")
		if _, _, err := db.ClaimComponent(ctx, failed); err == nil {
			t.Fatal("claim committed despite event failure")
		}
		if _, err := db.ComponentBlock(ctx, failed.BlockID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("failed component claim exists: %v", err)
		}
		stale.Status, stale.ErrorCode = store.ComponentError, store.ComponentRenderInterrupted
		if _, err := db.FinalizeComponent(ctx, stale); err == nil {
			t.Fatal("event failure committed the component")
		}
		pending, err := db.ComponentBlock(ctx, stale.BlockID)
		if err != nil || pending.Status != store.ComponentPending {
			t.Fatalf("rolled-back claim = %+v, %v", pending, err)
		}
		if events, err := db.Query(ctx, store.EventQuery{Limit: 5, Forward: true}); err != nil ||
			len(events) != 2 || events[0].ID != staleClaim.ID || events[1].ID != currentClaim.ID {
			t.Fatalf("events after rollback = %+v, %v", events, err)
		}
		rolledBack, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || !reflect.DeepEqual(before, rolledBack) {
			t.Fatalf("transcript after rollback = %+v, %v, want %+v", rolledBack, err, before)
		}
		if _, err := db.db.ExecContext(ctx, "DROP TRIGGER stop_component_write"); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenSessionDBWithComponentRecovery(
			ctx,
			testSessionDBOwner(db.SessionID()),
			db.Path(),
			current.ClaimOwner,
		)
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
			t.Fatalf(
				"recovered claim = %+v, %v, wanted interrupted immediately (opened after %s)",
				recovered,
				err,
				time.Since(at),
			)
		}
		active, err := reopened.ComponentBlock(ctx, current.BlockID)
		if err != nil || active.Status != store.ComponentPending {
			t.Fatalf("current claim after recovery = %+v, %v", active, err)
		}
		if _, err := reopened.FinalizeComponent(ctx, stale); !errors.Is(err, store.ErrComponentClaimLost) {
			t.Fatalf("second finalization = %v", err)
		}
		events, err := reopened.Query(ctx, store.EventQuery{Limit: 5, Forward: true})
		if err != nil || len(events) != 3 || events[2].Type != store.ComponentBlockEvent {
			t.Fatalf("events after recovery = %+v, %v", events, err)
		}
		after, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(after.Entries) != 2 ||
			after.Entries[0].StartSequence != before.Entries[0].StartSequence ||
			after.Entries[0].Message.ID != before.Entries[0].Message.ID ||
			!reflect.DeepEqual(after.Entries[1], before.Entries[1]) {
			t.Fatalf("transcript after recovery = %+v, %v", after, err)
		}
		assertStandaloneComponent(
			t,
			after.Entries[0],
			stale.BlockID,
			store.ComponentError,
			store.ComponentRenderInterrupted,
		)
	})
}

func assertStandaloneComponent(t *testing.T, entry transcript.Entry, id, status, code string) {
	t.Helper()
	parts := entry.Message.Parts
	if len(parts) != 1 || parts[0].ID != id {
		t.Fatalf("standalone entry = %+v, want only %s", entry, id)
	}
	var data store.ComponentRecord
	if err := json.Unmarshal(parts[0].Data, &data); err != nil ||
		data.Status != status || data.ErrorCode != code || data.BlockID != id {
		t.Fatalf("part data = %+v, %v, want %s %s %s", data, err, id, status, code)
	}
}

func componentStorageRecord(id, owner string) store.ComponentRecord {
	return store.ComponentRecord{
		BlockID: id, DedupeKey: "hosted:" + id, ClaimOwner: owner, Origin: transcriptblock.OriginTool,
		ComponentID: "ext.fixture.issue_card", Title: "Fixture issue", Extension: "fixture", ExtensionVersion: "0.1.0",
		Props: json.RawMessage(`{}`),
	}
}
