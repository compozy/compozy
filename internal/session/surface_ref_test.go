package session

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestPublishSurfaceRef(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := createSession(t, h)
	child := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
	t.Cleanup(func() { reportSessionStop(t, h, child.ID) })

	ref := SurfaceRefBatch{
		SessionID:      parent.ID,
		ChildSessionID: child.ID,
		SurfaceID:      "booking",
		Revision:       2,
		CatalogID:      a2ui.CatalogID,
	}
	for range 2 {
		if err := h.manager.PublishSurfaceRef(t.Context(), ref); err != nil {
			t.Fatal(err)
		}
	}
	events, err := h.manager.Events(t.Context(), parent.ID, store.EventQuery{Type: a2ui.SurfaceRefEventType})
	if err != nil || len(events) != 1 {
		t.Fatalf("surface reference events = %#v, %v; want one idempotent event", events, err)
	}
	if events[0].ID != a2ui.SurfaceRefEventID(ref.ChildEpoch, child.ID, "booking", 2) {
		t.Fatalf("event id = %q", events[0].ID)
	}
	var published a2ui.SurfaceRef
	if err := json.Unmarshal([]byte(events[0].Content), &published); err != nil {
		t.Fatal(err)
	}
	if published.ChildSessionID != child.ID || published.SurfaceID != "booking" || published.Revision != 2 {
		t.Fatalf("surface reference = %#v", published)
	}

	ref.Revision = 3
	ref.Deleted = true
	if err := h.manager.PublishSurfaceRef(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	events, err = h.manager.Events(t.Context(), parent.ID, store.EventQuery{Type: a2ui.SurfaceRefEventType})
	if err != nil || len(events) != 2 {
		t.Fatalf("surface reference events after delete = %#v, %v", events, err)
	}
	if err := json.Unmarshal([]byte(events[1].Content), &published); err != nil {
		t.Fatal(err)
	}
	if !published.Deleted {
		t.Fatalf("surface reference = %#v; want deleted", published)
	}
}
