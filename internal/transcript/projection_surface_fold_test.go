package transcript

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Suite: the incremental surface fold.
// Invariant: a surface fold extended with one appended message reaches the same
// folded surface as a fold of the whole history, so the incremental path is
// equivalent to the full one.
// Owning layer: internal/transcript. Canonical suite: this file.

func surfaceFoldEvents(t *testing.T, messages ...string) []store.SessionEvent {
	t.Helper()
	events := make([]store.SessionEvent, 0, len(messages))
	for index, message := range messages {
		envelope, err := json.Marshal(a2ui.Envelope{
			SurfaceID: "booking", Revision: index + 1, Message: json.RawMessage(message),
		})
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, store.SessionEvent{
			ID:       "surface:e0:booking:" + string(rune('1'+index)),
			Sequence: int64(index + 1),
			Type:     a2ui.SurfaceEventType,
			Content:  string(envelope),
		})
	}
	return events
}

func TestSurfaceFoldMatchesTheFullFold(t *testing.T) {
	t.Parallel()

	create := `{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",` +
		`"components":[{"id":"root","component":"Text","text":"first"}]}}`
	update := `{"version":"1.0","updateComponents":{"surfaceId":"booking",` +
		`"components":[{"id":"root","component":"Text","text":"second"}]}}`
	model := `{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/party","value":2}}`
	identity := EntryIdentity{Kind: EntryKindSurface, Key: "g0:surface:booking", LogicalID: "surface:booking"}

	t.Run("Should fold the whole history", func(t *testing.T) {
		t.Parallel()
		events := surfaceFoldEvents(t, create, update, model)
		entry, err := projectSurfaceEntry(events, identity)
		if err != nil || entry == nil {
			t.Fatalf("project surface = %#v, %v", entry, err)
		}
		var payload a2ui.Payload
		if err := json.Unmarshal(entry.Message.Parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 3 {
			t.Fatalf("folded revision = %d, want 3", payload.Revision)
		}
	})

	t.Run("Should reach the same surface when extended one message at a time", func(t *testing.T) {
		t.Parallel()
		events := surfaceFoldEvents(t, create, update, model)
		fold, err := NewSurfaceFold(identity)
		if err != nil {
			t.Fatalf("NewSurfaceFold() error = %v", err)
		}
		for _, event := range events {
			if err := fold.Append([]store.SessionEvent{event}); err != nil {
				t.Fatalf("Append() error = %v", err)
			}
		}
		incremental, err := fold.Render(identity)
		if err != nil || incremental == nil {
			t.Fatalf("render incremental surface = %#v, %v", incremental, err)
		}
		full, err := projectSurfaceEntry(events, identity)
		if err != nil || full == nil {
			t.Fatalf("project full surface = %#v, %v", full, err)
		}
		if string(incremental.Message.Parts[0].Data) != string(full.Message.Parts[0].Data) {
			t.Fatalf(
				"incremental surface = %s, want the full fold %s",
				incremental.Message.Parts[0].Data,
				full.Message.Parts[0].Data,
			)
		}
	})

	t.Run("Should refuse an out-of-order message", func(t *testing.T) {
		t.Parallel()
		events := surfaceFoldEvents(t, create, update)
		fold, err := NewSurfaceFold(identity)
		if err != nil {
			t.Fatalf("NewSurfaceFold() error = %v", err)
		}
		if err := fold.Append(events); err != nil {
			t.Fatalf("Append() error = %v", err)
		}
		if err := fold.Append(events[:1]); !errors.Is(err, ErrFoldOutOfOrder) {
			t.Fatalf("Append() error = %v, want the out-of-order rejection", err)
		}
	})
}
