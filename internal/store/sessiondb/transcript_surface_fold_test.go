package sessiondb

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Suite: the incremental surface transcript projection.
// Invariant: a surface entry folds incrementally and reaches the same entry the
// full fold produces, so a long surface history costs one fold per appended
// message instead of one replay of the whole history per append.
// Owning layer: internal/store/sessiondb. Canonical suite: this file.

func TestSessionDBSurfaceProjectionFoldsIncrementally(t *testing.T) {
	t.Parallel()

	t.Run("Should project the same surface entry as the full fold", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const sessionID = "sess-surface-incremental"
		sessionDB := openTestSessionDB(t, sessionID)
		timestamp := time.Date(2026, 7, 10, 18, 30, 0, 0, time.UTC)
		appendEvent := func(id string, revision int, message string) {
			t.Helper()
			envelope, err := json.Marshal(a2ui.Envelope{
				SurfaceID: "booking", Revision: revision, Message: json.RawMessage(message),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := sessionDB.AppendEventsIfAbsent(ctx, []store.SessionEvent{{
				ID: id, TurnID: "turn", Type: a2ui.SurfaceEventType, AgentName: "coder",
				Content: string(envelope), Timestamp: timestamp,
			}}); err != nil {
				t.Fatalf("AppendEventsIfAbsent(%q) error = %v", id, err)
			}
		}

		appendEvent(
			"surface:e0:booking:1", 1,
			`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",`+
				`"components":[{"id":"root","component":"Text","text":"first"}]}}`,
		)
		appendEvent(
			"surface:e0:booking:2", 2,
			`{"version":"1.0","updateComponents":{"surfaceId":"booking",`+
				`"components":[{"id":"root","component":"Text","text":"second"}]}}`,
		)
		appendEvent(
			"surface:e0:booking:3", 3,
			`{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/party","value":2}}`,
		)

		page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if len(page.Entries) != 1 {
			t.Fatalf("transcript entries = %d, want one surface entry", len(page.Entries))
		}
		parts := page.Entries[0].Message.Parts
		if len(parts) != 1 || parts[0].Type != a2ui.PartType {
			t.Fatalf("surface parts = %#v, want one %s part", parts, a2ui.PartType)
		}
		var payload a2ui.Payload
		if err := json.Unmarshal(parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 3 || payload.SurfaceID != "booking" {
			t.Fatalf("surface payload = %#v, want revision 3 of booking", payload)
		}
		if len(payload.Components) != 1 {
			t.Fatalf("surface components = %#v, want the folded root", payload.Components)
		}
		var component map[string]any
		if err := json.Unmarshal(payload.Components[0], &component); err != nil {
			t.Fatal(err)
		}
		if component["text"] != "second" {
			t.Fatalf("surface component = %#v, want the latest text", component)
		}
		if payload.DataModel == nil {
			t.Fatal("the surface data model is missing")
		}
		// The incremental path keeps the surface fold in the writer cache, so a
		// later update folds only the messages that arrived since the last one.
		if !sessionDB.transcriptFolds.holdsSurfaceFold() {
			t.Fatal("the surface entry was not folded incrementally")
		}
	})

	t.Run("Should fold a later update over the cached fold", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		const sessionID = "sess-surface-incremental-update"
		sessionDB := openTestSessionDB(t, sessionID)
		timestamp := time.Date(2026, 7, 10, 18, 30, 0, 0, time.UTC)
		appendEvent := func(id string, revision int, message string) {
			t.Helper()
			envelope, err := json.Marshal(a2ui.Envelope{
				SurfaceID: "booking", Revision: revision, Message: json.RawMessage(message),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := sessionDB.AppendEventsIfAbsent(ctx, []store.SessionEvent{{
				ID: id, TurnID: "turn", Type: a2ui.SurfaceEventType, AgentName: "coder",
				Content: string(envelope), Timestamp: timestamp,
			}}); err != nil {
				t.Fatalf("AppendEventsIfAbsent(%q) error = %v", id, err)
			}
		}

		appendEvent(
			"surface:e0:booking:1", 1,
			`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",`+
				`"components":[{"id":"root","component":"Text","text":"first"}]}}`,
		)
		appendEvent(
			"surface:e0:booking:2", 2,
			`{"version":"1.0","updateComponents":{"surfaceId":"booking",`+
				`"components":[{"id":"root","component":"Text","text":"second"}]}}`,
		)
		appendEvent(
			"surface:e0:booking:3", 3,
			`{"version":"1.0","updateComponents":{"surfaceId":"booking",`+
				`"components":[{"id":"root","component":"Text","text":"third"}]}}`,
		)

		page, err := sessionDB.TranscriptPage(ctx, transcript.PageQuery{Limit: 10})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if len(page.Entries) != 1 {
			t.Fatalf("transcript entries = %d, want one surface entry", len(page.Entries))
		}
		var payload a2ui.Payload
		if err := json.Unmarshal(page.Entries[0].Message.Parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 3 {
			t.Fatalf("surface revision = %d, want 3", payload.Revision)
		}
		var component map[string]any
		if err := json.Unmarshal(payload.Components[0], &component); err != nil {
			t.Fatal(err)
		}
		if component["text"] != "third" {
			t.Fatalf("surface component = %#v, want the latest text", component)
		}
	})
}
