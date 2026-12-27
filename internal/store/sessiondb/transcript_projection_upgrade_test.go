package sessiondb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
)

func TestTranscriptProjectionUpgrade(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an older active snapshot and extend it after reopening", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		owner := testSessionDBOwner("sess-parts-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		old, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			return store.Apply(ctx, db, sessionMigrationPrefixBefore(t, "00012_schema.sql"))
		})
		if err != nil {
			t.Fatal(err)
		}
		closeOld := registerTestSQLDBCleanup(t, "previous transcript schema", old)
		at := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
		event := canonicalStoreEvent(t, acp.AgentEvent{
			SessionID: owner.SessionID, TurnID: "turn-parts", Type: acp.EventTypeAgentMessage,
			Text: "Keep\n", Timestamp: at,
		}, "coder")
		event.ID, event.Sequence = "initial", 1
		replay, err := transcript.BuildProjection([]store.SessionEvent{event}, 3)
		if err != nil || len(replay.Segments) != 1 || replay.Segments[0].Entry == nil {
			t.Fatalf("initial replay = %#v, %v", replay, err)
		}
		segment := replay.Segments[0]
		identity := segment.Identity
		encoded, err := json.Marshal(segment.Entry.Message)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO session_db_owner VALUES (1,?,?)`,
			owner.SessionID,
			owner.WorkspaceID,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(ctx, `INSERT INTO transcript_projection_state VALUES (1,?,?,?)`,
			4, replay.State.Generation, identity.Key); err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO events (id,sequence,turn_id,type,agent_name,content,timestamp,transcript_entry_key)
			VALUES (?,1,?,?,?,?,?,?)`,
			event.ID,
			event.TurnID,
			event.Type,
			event.AgentName,
			event.Content,
			store.FormatTimestamp(at),
			identity.Key,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO transcript_entries (entry_key,kind,logical_id,turn_id,base_message_id,
			message_id,start_sequence,updated_sequence,complete,message_json) VALUES (?,?,?,?,?,?,1,1,0,?)`,
			identity.Key,
			string(identity.Kind),
			identity.LogicalID,
			identity.TurnID,
			identity.BaseMessageID,
			identity.MessageID,
			string(encoded),
		); err != nil {
			t.Fatal(err)
		}
		if err := closeOld(); err != nil {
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
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil || status.Version != testSessionMigrationHead || status.AppliedCount != testSessionMigrationHead {
			t.Fatalf("migration status = %#v, %v", status, err)
		}
		var version int64
		if err := db.db.QueryRowContext(ctx, `SELECT projection_version FROM transcript_projection_state WHERE singleton = 1`).
			Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != transcript.ProjectionVersion {
			t.Fatalf("projection version = %d, want %d", version, transcript.ProjectionVersion)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || page.Generation != 3 || page.MaxSequence != 1 {
			t.Fatalf("upgraded page = %#v, %v", page, err)
		}
		assertTranscriptEntriesEqual(t, page.Entries, []transcript.Entry{*segment.Entry})
		if err := db.Record(ctx, canonicalStoreEvent(t, acp.AgentEvent{
			SessionID: owner.SessionID, TurnID: event.TurnID, Type: acp.EventTypeAgentMessage,
			Text: "  going", Timestamp: at.Add(time.Second),
		}, "coder")); err != nil {
			t.Fatal(err)
		}
		base := &transcript.PatchBase{
			StartSequence: identity.StartSequence, Sequence: page.MaxSequence,
			Generation: page.Generation, PartCount: len(page.Entries[0].Message.Parts),
		}
		for _, patch := range []*transcript.PatchBase{base, nil} {
			changes, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{
				AfterSequence: page.MaxSequence, PatchBase: patch,
			})
			if err != nil || len(changes.Entries) != 1 || changes.Entries[0].PartsPatch != nil ||
				transcript.UIMessageText(changes.Entries[0].Message) != "Keep\n  going" {
				t.Fatalf("first append after inline upgrade = %+v, %v, want one complete reply", changes, err)
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reader, err := OpenSessionDBReadOnly(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		page, err = reader.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || page.Generation != 3 || page.MaxSequence != 2 || len(page.Entries) != 1 {
			t.Fatalf("reopened page = %#v, %v", page, err)
		}
		entry := page.Entries[0]
		if entry.Message.ID != identity.MessageID || entry.StartSequence != 1 || entry.Sequence != 2 ||
			transcript.UIMessageText(entry.Message) != "Keep\n  going" {
			t.Fatalf("reopened entry = %#v", entry)
		}
	})

	// Owner: persisted transcript upgrade. Cost metadata may accompany any entry;
	// upgrading must preserve user identity and replay assistant monetary evidence.
	t.Run("Should reopen cost-bearing user entries without changing their identity", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		owner := testSessionDBOwner("sess-user-cost-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Record(ctx, canonicalStoreEvent(t, acp.AgentEvent{
			Type: acp.EventTypeUserMessage, SessionID: owner.SessionID, TurnID: "turn-cost", Text: "Request",
			Usage: &acp.TokenUsage{CostAmount: new(2.0), ReportedCostAmount: new(3.0), CostCurrency: new("USD")},
		}, "coder")); err != nil {
			t.Fatal(err)
		}
		before, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(before.Entries) != 1 {
			t.Fatalf("before=%+v error=%v", before, err)
		}
		want, err := json.Marshal(before)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE transcript_projection_state SET projection_version=3`); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			reopened, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(page)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("reopened=%s want=%s error=%v", got, want, err)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	// Invariant: a rebuild reads inline rows of older releases and referenced rows together,
	// and gives the transcript that the original writes gave. Owner: persisted transcript upgrade.
	t.Run("Should rebuild a transcript from inline and referenced tool output", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		owner := testSessionDBOwner("sess-mixed-content")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		output := strings.Repeat("mixed output line ", 100)
		var events []store.SessionEvent
		for _, callID := range []string{"old", "new"} {
			for _, event := range []acp.AgentEvent{
				{Type: acp.EventTypeToolCall, Title: "Bash"},
				{Type: acp.EventTypeToolResult, Raw: json.RawMessage(`{"status":"completed","rawOutput":"` +
					callID + " " + output + `"}`)},
			} {
				event.SessionID, event.TurnID, event.ToolCallID = owner.SessionID, "turn-mixed", callID
				stored, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder"))
				if err != nil {
					t.Fatal(err)
				}
				events = append(events, stored)
			}
		}
		before, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(before.Entries) != 1 {
			t.Fatalf("before = %+v, %v", before, err)
		}
		for _, statement := range []struct {
			query string
			args  []any
		}{
			{`UPDATE events SET content=?, content_encoding=0 WHERE id=?`, []any{events[1].Content, events[1].ID}},
			{`UPDATE transcript_projection_state SET projection_version=3`, nil},
		} {
			if _, err := db.db.ExecContext(ctx, statement.query, statement.args...); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			reopened, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{})
			if err != nil {
				t.Fatal(err)
			}
			assertTranscriptEntriesEqual(t, page.Entries, before.Entries)
			stored, err := reopened.Query(ctx, store.EventQuery{})
			if err != nil || !slices.Equal(stored, events) {
				t.Fatalf("events = %+v, %v, want %+v", stored, err, events)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should upgrade archived cost history without restoring its removed transcript entry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		owner := testSessionDBOwner("sess-archived-cost-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		old, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
			return store.Apply(ctx, db, sessionMigrationPrefixBefore(t, "00011_schema.sql"))
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO session_db_owner(singleton, session_id, workspace_id) VALUES (1,?,?)`,
			owner.SessionID,
			owner.WorkspaceID,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO transcript_projection_state(singleton,projection_version,generation) VALUES (1,3,1)`,
		); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
		for index, event := range []acp.AgentEvent{
			{Type: acp.EventTypeAgentMessage, Text: "Archived reply"},
			{Type: acp.EventTypeDone, Usage: &acp.TokenUsage{CostAmount: new(3.0), CostCurrency: new("USD")}},
		} {
			event.TurnID, event.SessionID, event.Timestamp = "turn-archived", owner.SessionID, at
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := old.ExecContext(
				ctx,
				`INSERT INTO events(id,sequence,turn_id,type,agent_name,content,timestamp,archived,transcript_entry_key) VALUES (?,?,? ,?,'coder',?,?,1,'g0:s1')`,
				event.Type,
				index+1,
				event.TurnID,
				event.Type,
				content,
				store.FormatTimestamp(at),
			); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := old.ExecContext(
			ctx,
			`INSERT INTO token_usage(turn_id,cost_amount,cost_currency,timestamp) VALUES ('turn-archived',3,'USD',?)`,
			store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		if err := old.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			reopened, err := OpenSessionDB(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
			if err != nil || len(page.Entries) != 0 || page.Generation != 1 {
				t.Fatalf("archived transcript=%+v error=%v", page, err)
			}
			events, err := reopened.Query(ctx, store.EventQuery{Type: acp.EventTypeDone})
			if err != nil || len(events) != 1 || !events[0].Archived {
				t.Fatalf("retained history=%+v error=%v", events, err)
			}
			event, err := transcript.UnmarshalAgentEvent(events[0].Content)
			if err != nil {
				t.Fatal(err)
			}
			if event.Usage == nil || event.Usage.ReportedCostAmount == nil || *event.Usage.ReportedCostAmount != 3 ||
				event.Usage.CostAmount == nil ||
				*event.Usage.CostAmount != 3 {
				t.Fatalf("retained monetary evidence=%+v", event.Usage)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	// Invariant: a pre-v4 transcript replays normalized monetary evidence while
	// preserving the public message identity. Owner: persisted transcript upgrade.
	t.Run("Should replace cumulative transcript cost with the normalized turn cost", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		owner := testSessionDBOwner("sess-cost-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
		if err := db.Record(ctx, canonicalStoreEvent(t, acp.AgentEvent{
			Type:      acp.EventTypeAgentMessage,
			SessionID: owner.SessionID,
			TurnID:    "turn-cost",
			Text:      "Completed",
			Timestamp: at,
		}, "coder")); err != nil {
			t.Fatal(err)
		}
		event := canonicalStoreEvent(t, acp.AgentEvent{
			Type:      acp.EventTypeDone,
			SessionID: owner.SessionID,
			TurnID:    "turn-cost",
			Timestamp: at,
			Usage: &acp.TokenUsage{
				TurnID:             "turn-cost",
				CostAmount:         new(2.0),
				ReportedCostAmount: new(3.0),
				CostCurrency:       new("USD"),
			},
		}, "coder")
		if err := db.Record(ctx, event); err != nil {
			t.Fatal(err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(page.Entries) != 1 {
			t.Fatalf("page=%+v error=%v", page, err)
		}
		before := page.Entries[0]
		if _, err := db.db.ExecContext(
			ctx,
			`UPDATE transcript_entries SET message_json=replace(message_json, '"cost_amount":2', '"cost_amount":3')`,
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE transcript_projection_state SET projection_version=3`); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			reopened, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
			if err != nil || len(page.Entries) != 1 {
				t.Fatalf("page=%+v error=%v", page, err)
			}
			got, err := json.Marshal(page.Entries[0].Message)
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(before.Message)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) || page.Entries[0].Sequence != before.Sequence {
				t.Fatalf("reprojected=%s want=%s", got, want)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should repair affected entries without changing unrelated persisted state", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-whitespace-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		opened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC)
		var input []SessionEvent
		for index, chunk := range []string{"```mermaid", "\n", "flowchart LR", "\n", "```", "\n\n", "## Heading"} {
			input = append(input, canonicalStoreEvent(t, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: owner.SessionID,
				TurnID: "turn-markdown", Text: chunk,
				Timestamp: at.Add(time.Duration(index) * time.Millisecond),
			}, "coder"))
		}
		input = append(input, canonicalStoreEvent(t, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, SessionID: owner.SessionID,
			TurnID: "turn-unrelated", Text: "Unaffected reply", Timestamp: at.Add(time.Second),
		}, "coder"))
		if _, err := opened.RecordPersistedBatch(ctx, input); err != nil {
			t.Fatal(err)
		}
		if err := opened.Close(ctx); err != nil {
			t.Fatal(err)
		}

		fixture, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		var entryKey, messageID string
		var start, updated int64
		if err := fixture.QueryRowContext(ctx, `SELECT entry_key,message_id,start_sequence,updated_sequence
		FROM transcript_entries WHERE kind='assistant' AND turn_id='turn-markdown'`).
			Scan(&entryKey, &messageID, &start, &updated); err != nil {
			t.Fatal(err)
		}
		const damaged = "```mermaidflowchart LR```## Heading"
		message := transcript.UIMessage{
			ID: messageID, Role: transcript.UIRoleAssistant,
			Parts: []transcript.UIMessagePart{{Type: "text", Text: damaged}},
		}
		encoded, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(
			ctx,
			`UPDATE transcript_entries SET message_json=? WHERE entry_key=?`,
			encoded,
			entryKey,
		); err != nil {
			t.Fatal(err)
		}
		var unrelatedBefore, newlineEventBefore string
		if err := fixture.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
			Scan(&unrelatedBefore); err != nil {
			t.Fatal(err)
		}
		if err := fixture.QueryRowContext(ctx, `SELECT content FROM events WHERE turn_id='turn-markdown' AND sequence=2`).
			Scan(&newlineEventBefore); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET projection_version=1,generation=7,active_entry_key=?`,
			entryKey,
		); err != nil {
			t.Fatal(err)
		}
		if err := fixture.Close(); err != nil {
			t.Fatal(err)
		}
		pureReader, err := OpenSessionDBReadOnly(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := pureReader.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if !errors.Is(readErr, transcript.ErrProjectionIncompatible) {
			t.Fatalf("legacy read-only page error = %v, want incompatible projection", readErr)
		}
		if err := pureReader.Close(ctx); err != nil {
			t.Fatal(err)
		}

		for range 2 {
			reopened, openErr := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if openErr != nil {
				t.Fatal(openErr)
			}
			page, pageErr := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
			if pageErr != nil || len(page.Entries) != 2 || page.Generation != 7 {
				t.Fatalf("upgraded page = %#v, %v", page, pageErr)
			}
			want := "```mermaid\nflowchart LR\n```\n\n## Heading"
			if got := transcript.UIMessageText(page.Entries[0].Message); got != want {
				t.Fatalf("repaired Markdown = %q, want %q", got, want)
			}
			if page.Entries[0].Message.ID != messageID || page.Entries[0].StartSequence != start ||
				page.Entries[0].Sequence != updated {
				t.Fatalf("transcript identity changed: %#v", page.Entries[0])
			}
			var version int
			var activeKey string
			var unrelatedAfter, newlineEventAfter string
			if err := reopened.db.QueryRowContext(ctx,
				`SELECT projection_version,active_entry_key FROM transcript_projection_state`).
				Scan(&version, &activeKey); err != nil {
				t.Fatal(err)
			}
			if err := reopened.db.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
				Scan(&unrelatedAfter); err != nil {
				t.Fatal(err)
			}
			if err := reopened.db.QueryRowContext(ctx, `SELECT content FROM events WHERE turn_id='turn-markdown' AND sequence=2`).
				Scan(&newlineEventAfter); err != nil {
				t.Fatal(err)
			}
			if version != transcript.ProjectionVersion || activeKey != entryKey || unrelatedAfter != unrelatedBefore ||
				newlineEventAfter != newlineEventBefore {
				t.Fatalf("upgrade changed other state: version=%d, active=%q, unrelated=%q, event=%q",
					version, activeKey, unrelatedAfter, newlineEventAfter)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("Should wait for an active writer before upgrading and preserve state on cancellation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestSessionDB(t, "sess-upgrade-contention")
		if err := db.Record(ctx, SessionEvent{
			TurnID: "turn", Type: acp.EventTypeAgentMessage, AgentName: "coder", Content: " padded ",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(ctx, `UPDATE transcript_projection_state SET projection_version=1`); err != nil {
			t.Fatal(err)
		}
		holder, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := holder.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
				t.Error(err)
			}
		})
		if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		blocked, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		upgradeErr := upgradeTranscriptProjection(blocked, db.db, db.SessionID())
		if _, err := holder.ExecContext(ctx, "ROLLBACK"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(upgradeErr, context.DeadlineExceeded) {
			t.Fatalf("blocked upgrade error = %v, want deadline exceeded while waiting for writer", upgradeErr)
		}
		var version int
		if err := db.db.QueryRowContext(ctx, `SELECT projection_version FROM transcript_projection_state`).
			Scan(&version); err != nil {
			t.Fatal(err)
		}
		if version != whitespaceProjectionVersion {
			t.Fatalf("canceled upgrade changed version to %d", version)
		}
		if err := upgradeTranscriptProjection(ctx, db.db, db.SessionID()); err != nil {
			t.Fatal(err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 || transcript.UIMessageText(page.Entries[0].Message) != " padded " {
			t.Fatalf("retried upgrade page = %#v, %v", page, err)
		}
	})

	t.Run("Should repair padding around raw text chunks", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-raw-padding-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		opened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := opened.Record(ctx, SessionEvent{
			TurnID: "turn-padding", Type: acp.EventTypeAgentMessage, AgentName: "coder",
			Content: "  indented prose  ", Timestamp: time.Date(2026, 9, 23, 11, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
		if err := opened.Close(ctx); err != nil {
			t.Fatal(err)
		}
		fixture, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		var messageID string
		if err := fixture.QueryRowContext(ctx, `SELECT message_id FROM transcript_entries WHERE turn_id='turn-padding'`).
			Scan(&messageID); err != nil {
			t.Fatal(err)
		}
		oldMessage, err := json.Marshal(transcript.UIMessage{
			ID: messageID, Role: transcript.UIRoleAssistant,
			Parts: []transcript.UIMessagePart{{Type: "text", Text: "indented prose"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(ctx, `UPDATE transcript_entries SET message_json=?`, oldMessage); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET projection_version=1`,
		); err != nil {
			t.Fatal(err)
		}
		if err := fixture.Close(); err != nil {
			t.Fatal(err)
		}
		reader, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		page, err := reader.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil || len(page.Entries) != 1 {
			t.Fatalf("upgraded page = %#v, %v", page, err)
		}
		if got := transcript.UIMessageText(page.Entries[0].Message); got != "  indented prose  " {
			t.Fatalf("repaired raw padding = %q", got)
		}
		if err := reader.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should project the Codex session-message cards a version 2 projection dropped", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-session-message-upgrade")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		opened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		// The recorded Codex shape (#742): an MCP call envelope, then a result that names no tool.
		for _, event := range []SessionEvent{
			{TurnID: "turn-send", Type: acp.EventTypeToolCall, AgentName: "coder", Content: `{"type":"tool_call",` +
				`"turn_id":"turn-send","tool_name":"mcp.compozy-hosted-tools.compozy__session_prompt",` +
				`"tool_call_id":"exec-send","tool_input":{"arguments":{"message":"PR opened","message_id":"msg-1",` +
				`"mode":"queue","session_id":"sess-target"},"server":"compozy-hosted-tools",` +
				`"tool":"compozy__session_prompt"}}`},
			{TurnID: "turn-send", Type: acp.EventTypeToolResult, AgentName: "coder", Content: `{"type":"tool_result",` +
				`"turn_id":"turn-send","status":"completed","tool_call_id":"exec-send","tool_result":{"raw_output":` +
				`{"error":null,"result":{"content":[{"text":"queued","type":"text"}],"structuredContent":{"prompt":` +
				`{"delivery":"after_turn","message_id":"msg-1","mode":"queue","reply_watch":{"id":"rw-1"},` +
				`"target_workspace_id":"ws-target"}}}}}}`},
			{TurnID: "turn-unrelated", Type: acp.EventTypeAgentMessage, AgentName: "coder", Content: "Unaffected reply"},
			// A shell command that only mentions the tool: its entry holds no card to repair.
			{TurnID: "turn-mention", Type: acp.EventTypeToolCall, AgentName: "coder", Content: `{"type":"tool_call",` +
				`"turn_id":"turn-mention","tool_name":"rg compozy__session_prompt internal","tool_call_id":"bash-1",` +
				`"tool_input":{"command":"rg compozy__session_prompt internal"}}`},
		} {
			if err := opened.Record(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		if err := opened.Close(ctx); err != nil {
			t.Fatal(err)
		}

		fixture, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		var entryKey, projected, unrelatedBefore string
		if err := fixture.QueryRowContext(ctx, `SELECT entry_key,message_json FROM transcript_entries
		WHERE kind='assistant' AND turn_id='turn-send'`).Scan(&entryKey, &projected); err != nil {
			t.Fatal(err)
		}
		if err := fixture.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
			Scan(&unrelatedBefore); err != nil {
			t.Fatal(err)
		}
		var message transcript.UIMessage
		if err := json.Unmarshal([]byte(projected), &message); err != nil {
			t.Fatal(err)
		}
		// What version 2 stored for this call: a card that names no target and never settles.
		message.Parts = append(message.Parts[:0:0], transcript.UIMessagePart{
			Type: "data-compozy-session-message", ID: "exec-send",
			Data: json.RawMessage(`{"tool_call_id":"exec-send","target_session_id":"","state":"running"}`),
		})
		damaged, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(ctx, `UPDATE transcript_entries SET message_json=? WHERE entry_key=?`,
			damaged, entryKey); err != nil {
			t.Fatal(err)
		}
		// Version 2 must select only the actual session prompt. Version 6 also repairs the shell tool.
		selected := map[string]struct{}{}
		if err := collectSessionMessageProjectionEntryKeys(ctx, sqlcgen.New(fixture), selected); err != nil {
			t.Fatal(err)
		}
		if _, ok := selected[entryKey]; !ok || len(selected) != 1 {
			t.Fatalf("version 2 repair keys = %v", selected)
		}
		const untouched = `{"id":"sentinel","role":"assistant","parts":[]}`
		if _, err := fixture.ExecContext(ctx, `UPDATE transcript_entries SET message_json=?
		WHERE kind='assistant' AND turn_id='turn-mention'`, untouched); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.ExecContext(
			ctx,
			`UPDATE transcript_projection_state SET projection_version=2`,
		); err != nil {
			t.Fatal(err)
		}
		if err := fixture.Close(); err != nil {
			t.Fatal(err)
		}

		want := transcript.UISessionMessagePayload{
			ToolCallID: "exec-send", TargetSessionID: "sess-target", TargetWorkspaceID: "ws-target",
			MessageID: "msg-1", Mode: "queue", Delivery: "after_turn", ReplyWatchID: "rw-1", State: "done",
		}
		// The second round reruns the upgrade over its own result, as a restart before the version
		// was recorded would: it reprojects from the ledger again, never adding or dropping a card.
		for round := range 2 {
			if round == 1 {
				rerun, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := rerun.ExecContext(
					ctx,
					`UPDATE transcript_projection_state SET projection_version=2`,
				); err != nil {
					t.Fatal(err)
				}
				if err := rerun.Close(); err != nil {
					t.Fatal(err)
				}
			}
			reader, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			var projectedJSON, unrelatedAfter, mentionAfter string
			var version int
			if err := reader.db.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE entry_key=?`,
				entryKey).Scan(&projectedJSON); err != nil {
				t.Fatal(err)
			}
			if err := reader.db.QueryRowContext(ctx, `SELECT projection_version FROM transcript_projection_state`).
				Scan(&version); err != nil {
				t.Fatal(err)
			}
			if err := reader.db.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
				Scan(&unrelatedAfter); err != nil {
				t.Fatal(err)
			}
			if err := reader.db.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries
			WHERE kind='assistant' AND turn_id='turn-mention'`).Scan(&mentionAfter); err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(ctx); err != nil {
				t.Fatal(err)
			}
			var projectedMessage transcript.UIMessage
			if err := json.Unmarshal([]byte(projectedJSON), &projectedMessage); err != nil {
				t.Fatal(err)
			}
			var cards []transcript.UISessionMessagePayload
			for _, part := range projectedMessage.Parts {
				if part.Type != "data-compozy-session-message" {
					continue
				}
				var card transcript.UISessionMessagePayload
				if err := json.Unmarshal(part.Data, &card); err != nil {
					t.Fatal(err)
				}
				cards = append(cards, card)
			}
			if len(cards) != 1 || cards[0] != want {
				t.Fatalf("round %d upgraded cards = %+v, want [%+v]", round, cards, want)
			}
			if version != transcript.ProjectionVersion || unrelatedAfter != unrelatedBefore ||
				!bytes.Contains([]byte(mentionAfter), []byte(`"toolCallId":"bash-1"`)) {
				t.Fatalf(
					"round %d upgrade version=%d, unrelated changed=%v, shell tool missing=%v",
					round,
					version,
					unrelatedAfter != unrelatedBefore,
					!bytes.Contains([]byte(mentionAfter), []byte(`"toolCallId":"bash-1"`)),
				)
			}
		}
	})

	t.Run(
		"Should repair version-4 entries split by interleaved session.mcp_changed without altering unrelated entries",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			owner := testSessionDBOwner("sess-mcp-changed-upgrade")
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			opened, err := OpenSessionDB(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 12, 16, 6, 26, 5, 0, time.UTC)
			recordText := func(turnID, text string) {
				t.Helper()
				content, marshalErr := transcript.MarshalAgentEvent(acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: owner.SessionID,
					TurnID:    turnID,
					Text:      text,
					Timestamp: at,
				})
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if err := opened.Record(ctx, SessionEvent{
					TurnID:    turnID,
					Type:      acp.EventTypeAgentMessage,
					AgentName: "coder",
					Content:   content,
					Timestamp: at,
				}); err != nil {
					t.Fatal(err)
				}
			}
			recordText("turn-mcp-split", "```mermaid")
			if err := opened.Record(ctx, SessionEvent{
				TurnID:    "turn-mcp-split",
				Type:      "session.mcp_changed",
				AgentName: "coder",
				Content:   `{"mcp_summary":{"usable":0,"attention":0,"pending_reload":false}}`,
				Timestamp: at,
			}); err != nil {
				t.Fatal(err)
			}
			for _, chunk := range []string{"\n", "flowchart LR", "\n", "A --> B", "\n", "```", "\n\n", "## After the diagram"} {
				recordText("turn-mcp-split", chunk)
			}
			doneContent, err := transcript.MarshalAgentEvent(acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: owner.SessionID, TurnID: "turn-mcp-split", Timestamp: at,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := opened.Record(ctx, SessionEvent{
				TurnID:    "turn-mcp-split",
				Type:      acp.EventTypeDone,
				AgentName: "coder",
				Content:   doneContent,
				Timestamp: at,
			}); err != nil {
				t.Fatal(err)
			}
			recordText("turn-unrelated", "Unrelated turn stays untouched.")
			if err := opened.Close(ctx); err != nil {
				t.Fatal(err)
			}

			fixture, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			var entryKey, messageID, unrelatedBefore, newlineBefore string
			var startSeq, updatedSeq int64
			if err := fixture.QueryRowContext(ctx, `SELECT entry_key,message_id,start_sequence,updated_sequence
		FROM transcript_entries WHERE kind='assistant' AND turn_id='turn-mcp-split'`).
				Scan(&entryKey, &messageID, &startSeq, &updatedSeq); err != nil {
				t.Fatal(err)
			}
			if err := fixture.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
				Scan(&unrelatedBefore); err != nil {
				t.Fatal(err)
			}
			if err := fixture.QueryRowContext(ctx, `SELECT content FROM events WHERE turn_id='turn-mcp-split' AND sequence=3`).
				Scan(&newlineBefore); err != nil {
				t.Fatal(err)
			}
			damagedHeader, err := json.Marshal(transcript.UIMessage{ID: messageID, Role: transcript.UIRoleAssistant})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fixture.ExecContext(ctx,
				`UPDATE transcript_entries SET message_json=?, part_count=3 WHERE entry_key=?`,
				damagedHeader, entryKey,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := fixture.ExecContext(
				ctx,
				`DELETE FROM transcript_entry_parts WHERE entry_key=?`,
				entryKey,
			); err != nil {
				t.Fatal(err)
			}
			staleParts := []struct {
				partIndex int
				field     int
				seq       int
				content   string
			}{
				{0, partHeaderField, 0, `{"type":"text","id":"turn-mcp-split-text-1","state":"done"}`},
				{0, partTextField, 1, "```mermaid"},
				{1, partHeaderField, 0, `{"type":"data-compozy-event"}`},
				{1, partDataField, 0, `{"type":"session.mcp_changed"}`},
				{2, partHeaderField, 0, `{"type":"text","id":"turn-mcp-split-text-2","state":"done"}`},
				{2, partTextField, 4, "flowchart LR\nA --> B\n```\n\n## After the diagram"},
			}
			for _, row := range staleParts {
				if _, err := fixture.ExecContext(
					ctx,
					`INSERT INTO transcript_entry_parts(entry_key,part_index,field,sequence,content) VALUES (?,?,?,?,?)`,
					entryKey,
					row.partIndex,
					row.field,
					row.seq,
					row.content,
				); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := fixture.ExecContext(ctx,
				`UPDATE transcript_projection_state SET projection_version=4, generation=9`,
			); err != nil {
				t.Fatal(err)
			}
			if err := fixture.Close(); err != nil {
				t.Fatal(err)
			}

			pureReader, err := OpenSessionDBReadOnly(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			if _, readErr := pureReader.TranscriptPage(ctx, transcript.PageQuery{Limit: 10}); !errors.Is(
				readErr, transcript.ErrProjectionIncompatible,
			) {
				t.Fatalf("v4 read-only page error = %v, want %v", readErr, transcript.ErrProjectionIncompatible)
			}
			if err := pureReader.Close(ctx); err != nil {
				t.Fatal(err)
			}

			const want = "```mermaid\nflowchart LR\nA --> B\n```\n\n## After the diagram"
			for round := range 2 {
				if round == 1 {
					rerun, err := sql.Open("sqlite", path)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := rerun.ExecContext(
						ctx,
						`UPDATE transcript_projection_state SET projection_version=4`,
					); err != nil {
						t.Fatal(err)
					}
					if err := rerun.Close(); err != nil {
						t.Fatal(err)
					}
				}
				reopened, openErr := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
				if openErr != nil {
					t.Fatal(openErr)
				}
				page, pageErr := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
				if pageErr != nil || len(page.Entries) != 2 || page.Generation != 9 {
					t.Fatalf("round %d upgraded page = %#v, %v", round, page, pageErr)
				}
				entry := page.Entries[0]
				if got := transcript.UIMessageText(entry.Message); got != want {
					t.Fatalf("round %d repaired Markdown = %q, want %q", round, got, want)
				}
				if entry.Message.ID != messageID || entry.StartSequence != startSeq || entry.Sequence != updatedSeq {
					t.Fatalf("round %d identity changed: %#v", round, entry)
				}
				if len(entry.Message.Parts) != 2 || entry.Message.Parts[0].Type != "text" ||
					entry.Message.Parts[1].Type != "data-compozy-event" {
					t.Fatalf("round %d repaired parts = %#v", round, entry.Message.Parts)
				}
				var version, remainingParts int
				var unrelatedAfter, newlineAfter string
				if err := reopened.db.QueryRowContext(ctx, `SELECT projection_version FROM transcript_projection_state`).
					Scan(&version); err != nil {
					t.Fatal(err)
				}
				if err := reopened.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transcript_entry_parts WHERE entry_key=?`,
					entryKey).
					Scan(&remainingParts); err != nil {
					t.Fatal(err)
				}
				if err := reopened.db.QueryRowContext(ctx, `SELECT message_json FROM transcript_entries WHERE turn_id='turn-unrelated'`).
					Scan(&unrelatedAfter); err != nil {
					t.Fatal(err)
				}
				if err := reopened.db.QueryRowContext(ctx, `SELECT content FROM events WHERE turn_id='turn-mcp-split' AND sequence=3`).
					Scan(&newlineAfter); err != nil {
					t.Fatal(err)
				}
				if version != transcript.ProjectionVersion || remainingParts != 0 ||
					unrelatedAfter != unrelatedBefore || newlineAfter != newlineBefore {
					t.Fatalf(
						"round %d state drift: version=%d remainingParts=%d unrelated=%v event=%v",
						round,
						version,
						remainingParts,
						unrelatedAfter != unrelatedBefore,
						newlineAfter != newlineBefore,
					)
				}
				if err := reopened.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		},
	)
}

// Invariant: each upgrade page reads the next events in sequence order. A plan that sorts reads the
// content of every matching event again for each page, so its cost grows with the square of the history.
func TestTranscriptProjectionUpgradePagesWithoutSorting(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	db, err := OpenSessionDB(ctx, testSessionDBOwner("sess-upgrade-plan"), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	explain := &explainQueries{DBTX: db.db}
	queries := sqlcgen.New(explain)
	for name, page := range map[string]func() error{
		"Should page text events": func() error {
			_, err := queries.ListTranscriptTextEventsForUpgrade(ctx,
				sqlcgen.ListTranscriptTextEventsForUpgradeParams{RowLimit: projectionUpgradeBatchSize})
			return err
		},
		"Should page session-prompt calls": func() error {
			_, err := queries.ListTranscriptSessionPromptEventsForUpgrade(ctx,
				sqlcgen.ListTranscriptSessionPromptEventsForUpgradeParams{RowLimit: projectionUpgradeBatchSize})
			return err
		},
		"Should page tool and permission events": func() error {
			_, err := queries.ListTranscriptToolAndPermissionEntryKeysForUpgrade(ctx,
				sqlcgen.ListTranscriptToolAndPermissionEntryKeysForUpgradeParams{RowLimit: projectionUpgradeBatchSize})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			explain.plan = nil
			if err := page(); err != nil {
				t.Fatal(err)
			}
			plan := strings.Join(explain.plan, "; ")
			if !strings.Contains(plan, "idx_events_active_sequence") || strings.Contains(plan, "TEMP B-TREE") {
				t.Fatalf("upgrade page plan = %q, want an ordered idx_events_active_sequence search", plan)
			}
		})
	}

	t.Run("Should check compacted entries through covering indexes", func(t *testing.T) {
		explain.plan = nil
		if _, err := queries.ListMissingUnarchivedCompactionEntries(ctx); err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(explain.plan, "; ")
		for _, want := range []string{
			"e USING COVERING INDEX idx_events_transcript_entry_sequence",
			"USING COVERING INDEX idx_events_active_sequence",
		} {
			if !strings.Contains(plan, want) {
				t.Fatalf("compaction check plan = %q, want %q", plan, want)
			}
		}
	})
}

// explainQueries records the plan of each generated query before it runs.
type explainQueries struct {
	sqlcgen.DBTX
	plan []string
}

func (e *explainQueries) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	rows, err := e.DBTX.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		e.plan = append(e.plan, detail)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return e.DBTX.QueryContext(ctx, query, args...)
}

func TestToolProjectionUpgrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	owner := testSessionDBOwner("sess-tool-upgrade")
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	open := func() *SessionDB {
		t.Helper()
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	reopen := func() {
		t.Helper()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db = open()
	}
	appendEvent := func(event acp.AgentEvent) store.SessionEvent {
		t.Helper()
		event.SessionID = owner.SessionID
		event.Timestamp = time.Now().UTC()
		stored, err := db.RecordPersisted(ctx, canonicalStoreEvent(t, event, "coder"))
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	call := acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: "one", Title: "File schema", ToolCallID: "read"}
	call = call.WithTool(call.Title, json.RawMessage(`{"Path":"/home/dev/.local/share/agy-acp/mcp/server/tool.json"}`), false).
		WithToolKind("read")
	first := appendEvent(call)
	appendEvent(acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "queued", Text: "Continue"})
	receipt := acp.AgentEvent{
		Type:       acp.EventTypePermission,
		TurnID:     "one",
		ToolCallID: "approval",
		Action:     "session/request_permission",
		Decision:   "reject-once",
	}
	appendEvent(receipt.WithResolvedBy("user").WithPermissionAttribution("read", ""))
	delta, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{AfterSequence: 2, Limit: 1})
	if err != nil || len(delta.Entries) != 2 || delta.Entries[0].Sequence != 3 || delta.Entries[1].Sequence != 3 ||
		len(delta.Entries[0].Message.Parts) != 2 ||
		delta.Entries[0].Message.Parts[1].Type != "data-compozy-event" ||
		delta.Entries[0].Message.Parts[0].ToolOutcome != "declined" ||
		delta.Entries[1].Message.Parts[0].Type != "data-compozy-permission" {
		t.Fatalf("split delta = %#v, %v", delta, err)
	}
	reopen()
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 3 || page.Entries[0].Message.Parts[0].ToolOutcome != "declined" {
		t.Fatalf("reopened page = %#v, %v", page, err)
	}
	call.TurnID = "two"
	call = call.WithTool(
		call.Title,
		json.RawMessage(`{"Path":"nested/.local/share/agy-acp/mcp/server/tool.json"}`),
		false,
	)
	appendEvent(call)
	// Remove the projected headers to ensure the upgrade cannot reuse v6 display facts.
	if _, err := db.db.ExecContext(ctx, `UPDATE transcript_projection_state SET projection_version=5`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(
		ctx,
		`UPDATE transcript_entries SET updated_sequence=2 WHERE start_sequence=1`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE transcript_entry_parts SET content='{}' WHERE field=0`); err != nil {
		t.Fatal(err)
	}
	reopen()
	page, err = db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 4 || page.Entries[0].Message.ID != delta.Entries[0].Message.ID ||
		page.Entries[0].Sequence != 3 ||
		page.Entries[2].Message.ID != delta.Entries[1].Message.ID {
		t.Fatalf("upgraded entries = %#v, %v", page, err)
	}
	prior, latest := page.Entries[0].Message.Parts[0], page.Entries[3].Message.Parts[0]
	if prior.Type != "tool-File schema" || prior.ToolVisibility != "visible" || prior.ToolOutcome != "declined" ||
		latest.ToolOutcome != "" ||
		latest.ToolVisibility != "visible" ||
		latest.ToolIdentityStrength != 3 {
		t.Fatalf("reused call = %#v, %#v", prior, latest)
	}
	rows, err := db.Query(ctx, store.EventQuery{Limit: 10})
	if err != nil || len(rows) != 4 || rows[0].Content != first.Content ||
		!bytes.Contains([]byte(first.Content), []byte(transcript.CanonicalSchema)) {
		t.Fatalf("ledger = %#v, %v", rows, err)
	}
	result := appendEvent(acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "late", ToolCallID: "read"})
	assigned, err := db.TranscriptPage(ctx, transcript.PageQuery{AssignedSequence: result.Sequence})
	if err != nil || len(assigned.Entries) != 1 || assigned.Entries[0].StartSequence != 4 ||
		assigned.Entries[0].Message.Parts[0].ToolOutcome != "completed" {
		t.Fatalf("assigned entry = %#v, %v", assigned, err)
	}
}

func TestTranscriptToolHeaderUpdates(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	owner := testSessionDBOwner("sess-tool-header")
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	var db *SessionDB
	for i := range 3 {
		// Append the label to a cached fold, then reopen before the preview update.
		if i != 1 {
			opened, err := OpenSessionDB(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			db = opened
			t.Cleanup(func() {
				if err := opened.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
		}
		event := acp.AgentEvent{
			Type:       acp.EventTypeToolCall,
			SessionID:  owner.SessionID,
			TurnID:     "turn",
			Title:      "ext__demo__find",
			ToolCallID: "find",
			Timestamp:  time.Now().UTC(),
		}
		id := toolmeta.ToolIdentity{
			CanonicalToolID: event.Title,
			Category:        toolmeta.CategoryMCP,
			Strength:        4,
			Visibility:      toolmeta.VisibilityVisible,
		}
		snapshot := &toolmeta.ToolPresentationSnapshot{Source: toolmeta.PresentationSourceDescriptor}
		if i >= 1 {
			snapshot.Label = "Find files"
		}
		if i == 2 {
			snapshot.Preview = "docs"
		}
		if err := db.Record(ctx, canonicalStoreEvent(t, event.WithToolIdentity(id, snapshot), "coder")); err != nil {
			t.Fatal(err)
		}
		page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
		if err != nil || len(page.Entries) != 1 || len(page.Entries[0].Message.Parts) != i+2 {
			t.Fatalf("page = %#v, %v", page, err)
		}
		for _, eventPart := range page.Entries[0].Message.Parts[1:] {
			if eventPart.Type != "data-compozy-event" {
				t.Fatalf("unexpected non-event part = %#v", page.Entries[0].Message.Parts)
			}
		}
		part := page.Entries[0].Message.Parts[0]
		if part.ToolPresentation == nil || part.ToolPresentation.Label != snapshot.Label ||
			part.ToolPresentation.Preview != snapshot.Preview {
			t.Fatalf("header = %#v", part)
		}
		copyPart := part
		copyPart.ToolPresentation = new(*part.ToolPresentation)
		if !transcriptPartHeaderEqual(part, copyPart) {
			t.Fatal("equal snapshots changed the header")
		}
		copyPart.ToolPresentation.Label += "!"
		if transcriptPartHeaderEqual(part, copyPart) {
			t.Fatal("label update lost")
		}
		copyPart.ToolPresentation = nil
		if transcriptPartHeaderEqual(part, copyPart) {
			t.Fatal("nil presentation matched a snapshot")
		}
		copyPart = part
		copyPart.ToolIdentityStrength--
		if transcriptPartHeaderEqual(part, copyPart) {
			t.Fatal("strength update lost")
		}
		if i == 1 {
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
}
