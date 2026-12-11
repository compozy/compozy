package transcript

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestSurfaceProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should replay a staged createSurface followed by its components", func(t *testing.T) {
		t.Parallel()
		messages := []a2ui.Envelope{
			{
				SurfaceID: "staged",
				Revision:  1,
				Message: json.RawMessage(
					`{"version":"1.0","createSurface":{"surfaceId":"staged","catalogId":"compozy/ui/v1"}}`,
				),
			},
			{
				SurfaceID: "staged",
				Revision:  2,
				Message: json.RawMessage(
					`{"version":"1.0","updateComponents":{"surfaceId":"staged","components":[{"id":"root","component":"Text","text":"hello"}]}}`,
				),
			},
		}
		events := make([]store.SessionEvent, 0, len(messages))
		for _, message := range messages {
			raw, err := json.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, store.SessionEvent{Content: string(raw)})
		}
		entry, err := projectSurfaceEntry(events, EntryIdentity{LogicalID: "surface:staged"})
		if err != nil || entry == nil {
			t.Fatalf("project staged surface = %#v, %v", entry, err)
		}
		var payload a2ui.Payload
		if err := json.Unmarshal(entry.Message.Parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 2 || payload.Deleted || len(payload.Components) != 1 {
			t.Fatalf("staged payload = %#v, want revision 2 with its root", payload)
		}
	})

	t.Run("Should ignore stale surface revisions during replay", func(t *testing.T) {
		t.Parallel()
		messages := []a2ui.Envelope{
			{
				SurfaceID: "booking",
				Revision:  1,
				Message: json.RawMessage(
					`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1","components":[{"id":"root","component":"Text","text":"first"}]}}`,
				),
			},
			{
				SurfaceID: "booking",
				Revision:  2,
				Message: json.RawMessage(
					`{"version":"1.0","updateComponents":{"surfaceId":"booking","components":[{"id":"root","component":"Text","text":"new"}]}}`,
				),
			},
			{
				SurfaceID: "booking",
				Revision:  1,
				Message: json.RawMessage(
					`{"version":"1.0","updateComponents":{"surfaceId":"booking","components":[{"id":"root","component":"Text","text":"stale"}]}}`,
				),
			},
		}
		events := make([]store.SessionEvent, 0, len(messages))
		for _, message := range messages {
			raw, err := json.Marshal(message)
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, store.SessionEvent{Content: string(raw)})
		}
		entry, err := projectSurfaceEntry(events, EntryIdentity{LogicalID: "surface:booking"})
		if err != nil || entry == nil {
			t.Fatalf("project surface = %#v, %v", entry, err)
		}
		var payload a2ui.Payload
		if err := json.Unmarshal(entry.Message.Parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 2 {
			t.Fatalf("revision = %d, want 2", payload.Revision)
		}
		raw, err := json.Marshal(payload.Components)
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid(raw) || len(raw) == 0 {
			t.Fatal("missing components")
		}
		var components []map[string]any
		if err := json.Unmarshal(raw, &components); err != nil {
			t.Fatal(err)
		}
		if len(components) != 1 || components[0]["text"] != "new" {
			t.Fatalf("components = %s", raw)
		}
	})
}
