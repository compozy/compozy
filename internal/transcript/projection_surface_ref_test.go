package transcript

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestSurfaceRefProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should fold references to the newest child revision", func(t *testing.T) {
		t.Parallel()
		refs := []a2ui.SurfaceRef{
			{ChildSessionID: "sess-child", SurfaceID: "booking", Revision: 1},
			{ChildSessionID: "sess-child", SurfaceID: "booking", Revision: 3, CatalogID: "compozy/ui/v1"},
			{ChildSessionID: "sess-child", SurfaceID: "booking", Revision: 2},
		}
		events := make([]store.SessionEvent, 0, len(refs))
		for _, ref := range refs {
			raw, err := json.Marshal(ref)
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, store.SessionEvent{
				ID:      a2ui.SurfaceRefEventID(1, ref.ChildSessionID, ref.SurfaceID, ref.Revision),
				Type:    a2ui.SurfaceRefEventType,
				Content: string(raw),
			})
		}
		entry, err := projectSurfaceRefEntry(events, EntryIdentity{LogicalID: "surface-ref:sess-child:booking"})
		if err != nil || entry == nil {
			t.Fatalf("project surface reference = %#v, %v", entry, err)
		}
		if len(entry.Message.Parts) != 1 || entry.Message.Parts[0].Type != a2ui.PartTypeRef {
			t.Fatalf("parts = %#v", entry.Message.Parts)
		}
		var payload a2ui.SurfaceRef
		if err := json.Unmarshal(entry.Message.Parts[0].Data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Revision != 3 || payload.ChildSessionID != "sess-child" || payload.SurfaceID != "booking" {
			t.Fatalf("payload = %#v", payload)
		}
	})

	t.Run("Should hide a deleted child surface", func(t *testing.T) {
		t.Parallel()
		raw, err := json.Marshal(a2ui.SurfaceRef{
			ChildSessionID: "sess-child",
			SurfaceID:      "booking",
			Revision:       4,
			Deleted:        true,
		})
		if err != nil {
			t.Fatal(err)
		}
		entry, err := projectSurfaceRefEntry(
			[]store.SessionEvent{{Content: string(raw)}},
			EntryIdentity{LogicalID: "surface-ref:sess-child:booking"},
		)
		if err != nil || entry != nil {
			t.Fatalf("project deleted reference = %#v, %v; want nil", entry, err)
		}
	})
}
