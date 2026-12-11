package session

import (
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Suite: session surface lifecycle. Invariant: an accepted tool batch is
// durable as one unit and replay reconstructs exactly the accepted surface,
// including a createSurface whose components arrive later in the same batch.
func TestSurfaceBatchReplayPreservesStagedCreate(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sess := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

	create := json.RawMessage(`{"version":"1.0","createSurface":{"surfaceId":"staged","catalogId":"compozy/ui/v1"}}`)
	update := json.RawMessage(
		`{"version":"1.0","updateComponents":{"surfaceId":"staged","components":[{"id":"root","component":"Text","text":"hello"}]}}`,
	)
	published, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
		SessionID: sess.ID,
		TurnID:    "origin-turn",
		Messages:  []json.RawMessage{create, update},
	})
	if err != nil {
		t.Fatalf("PublishSurface() error = %v", err)
	}
	if len(published.Surfaces) != 2 || published.Surfaces[1].Revision != 2 {
		t.Fatalf("published = %#v, want two accepted revisions", published)
	}
	events, err := h.manager.Events(t.Context(), sess.ID, store.EventQuery{Type: a2ui.SurfaceEventType})
	if err != nil || len(events) != 2 {
		t.Fatalf("surface events = %#v, %v; want the whole accepted batch", events, err)
	}

	// A restart seeds from the durable events only.
	h.manager.invalidateSurfaceCache(sess.ID)
	surface, err := h.manager.Surface(t.Context(), sess.ID, "staged")
	if err != nil {
		t.Fatalf("Surface() after replay error = %v", err)
	}
	if surface.Revision != 2 || surface.Deleted {
		t.Fatalf("replayed surface = %#v, want live revision 2", surface)
	}
	if _, ok := surface.Component("root"); !ok {
		t.Fatalf("replayed surface lost the staged root component: %#v", surface.Components)
	}
}

func TestClearConversationInvalidatesSurfaceCache(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sess := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

	create := json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1","components":[{"id":"root","component":"Text","text":"hello"}]}}`,
	)
	if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
		SessionID: sess.ID,
		Messages:  []json.RawMessage{create},
	}); err != nil {
		t.Fatalf("PublishSurface() error = %v", err)
	}
	inventory, err := h.manager.InspectSurfaces(t.Context(), sess.ID)
	if err != nil || len(inventory) != 1 {
		t.Fatalf("InspectSurfaces() = %#v, %v", inventory, err)
	}

	cleared, err := h.manager.ClearConversation(testutil.Context(t), sess.ID)
	if err != nil {
		t.Fatalf("ClearConversation() error = %v", err)
	}
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), cleared.ID); err != nil {
			t.Fatalf("cleanup Stop() error = %v", err)
		}
	})
	if err := waitForSessionStartRun(t.Context(), h.manager.sessionStartRun(cleared.ID)); err != nil {
		t.Fatal(err)
	}

	inventory, err = h.manager.InspectSurfaces(testutil.Context(t), cleared.ID)
	if err != nil {
		t.Fatalf("InspectSurfaces() after clear error = %v", err)
	}
	if len(inventory) != 0 {
		t.Fatalf("surfaces after clear = %#v, want none", inventory)
	}
	// Recreating the same id must not collide with a snapshot from the replaced store.
	if _, err := h.manager.PublishSurface(testutil.Context(t), SurfaceBatch{
		SessionID: cleared.ID,
		Messages:  []json.RawMessage{create},
	}); err != nil {
		t.Fatalf("PublishSurface() after clear error = %v", err)
	}
}

func TestClearSurfacePublishesDeletedChildReference(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	parent := createSession(t, h)
	child := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
	t.Cleanup(func() { reportSessionStop(t, h, child.ID) })

	service, db, _ := newSubagentTestService(t)
	h.manager.SetSubagentService(service)
	childID := child.ID
	db.rows["child-row"] = store.SessionSubagent{
		ID:              "child-row",
		WorkspaceID:     h.workspaceID,
		ParentSessionID: parent.ID,
		ChildSessionID:  &childID,
		Status:          store.SubagentStatusCompleted,
	}

	create := json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1","components":[{"id":"root","component":"Text","text":"hello"}]}}`,
	)
	if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
		SessionID: child.ID,
		Messages:  []json.RawMessage{create},
	}); err != nil {
		t.Fatalf("PublishSurface() error = %v", err)
	}
	if err := h.manager.ClearSurface(t.Context(), child.ID, "booking", 1); err != nil {
		t.Fatalf("ClearSurface() error = %v", err)
	}
	events, err := h.manager.Events(t.Context(), parent.ID, store.EventQuery{
		Type:    a2ui.SurfaceRefEventType,
		Archive: store.EventArchiveUnarchived,
	})
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	var ref a2ui.SurfaceRef
	if err := json.Unmarshal([]byte(last.Content), &ref); err != nil {
		t.Fatal(err)
	}
	if !ref.Deleted || ref.Revision != 2 || ref.SurfaceID != "booking" || ref.ChildSessionID != child.ID {
		t.Fatalf("operator clear reference = %#v, want a deleted revision 2 reference", ref)
	}
}

// A conversation rewind archives the suffix that owned the surface event id and
// restarts the surface at revision 1. The archived row keeps its id, so a
// recreated surface must land in its own identity namespace instead of
// colliding with the removed history.
func TestSurfaceIDIsReusableAfterConversationRewind(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	sess := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

	// The user message is the rewind anchor; the surface is published after it,
	// so the rewind archives the surface event with the rest of the suffix.
	promptEvents, err := h.manager.Prompt(testutil.Context(t), sess.ID, "take the wrong path")
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	collectEvents(t, promptEvents)

	create := json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1","components":[{"id":"root","component":"Text","text":"first"}]}}`,
	)
	if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
		SessionID: sess.ID,
		Messages:  []json.RawMessage{create},
	}); err != nil {
		t.Fatalf("PublishSurface() error = %v", err)
	}
	events, err := h.manager.Events(t.Context(), sess.ID, store.EventQuery{
		Type:    a2ui.SurfaceEventType,
		Archive: store.EventArchiveUnarchived,
	})
	if err != nil || len(events) != 1 {
		t.Fatalf("surface events = %#v, %v; want the published surface", events, err)
	}
	originalID := events[0].ID

	// Rewind before the user message: the surface suffix is archived and the
	// epoch advances, so the agent gets a fresh transcript generation.
	page, err := h.manager.TranscriptPage(testutil.Context(t), sess.ID, transcript.PageQuery{Limit: 20})
	if err != nil {
		t.Fatalf("TranscriptPage() error = %v", err)
	}
	var targetID string
	for _, entry := range page.Entries {
		if transcript.UIMessageText(entry.Message) == "take the wrong path" {
			targetID = entry.Message.ID
			break
		}
	}
	if targetID == "" {
		t.Fatal("selected durable user message was not materialized")
	}
	result, err := h.manager.RewindConversation(testutil.Context(t), sess.ID, ConversationRewindOptions{
		MessageID:           targetID,
		IdempotencyKey:      "idem-surface-rewind",
		ExpectedEpoch:       sess.Info().TranscriptEpoch,
		ExpectedGeneration:  page.Generation,
		ExpectedMaxSequence: page.MaxSequence,
	})
	if err != nil {
		t.Fatalf("RewindConversation() error = %v", err)
	}
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), result.Session.ID); err != nil {
			t.Errorf("cleanup Stop() error = %v", err)
		}
	})

	// The agent must be able to reuse the surface id after the rewind.
	if _, err := h.manager.PublishSurface(testutil.Context(t), SurfaceBatch{
		SessionID: sess.ID,
		Messages:  []json.RawMessage{create},
	}); err != nil {
		t.Fatalf("PublishSurface() after rewind error = %v", err)
	}
	events, err = h.manager.Events(testutil.Context(t), sess.ID, store.EventQuery{
		Type:    a2ui.SurfaceEventType,
		Archive: store.EventArchiveAll,
	})
	if err != nil {
		t.Fatalf("Events(after rewind) error = %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("surface events after rewind = %#v; want the archived row and the recreated one", events)
	}
	if events[1].ID == originalID {
		t.Fatalf("recreated surface reused the archived event id %q", originalID)
	}
	surface, err := h.manager.Surface(testutil.Context(t), sess.ID, "booking")
	if err != nil {
		t.Fatalf("Surface() after rewind error = %v", err)
	}
	if surface.Deleted {
		t.Fatalf("recreated surface = %#v; want a live surface", surface)
	}
	if _, ok := surface.Component("root"); !ok {
		t.Fatalf("recreated surface lost its root component: %#v", surface.Components)
	}
}
