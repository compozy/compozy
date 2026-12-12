package session

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestSurfaceActionAdmission(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a stale revision before sending a prompt", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		writeMentionFixture(t, h.workspace, "surface-secret.txt")
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		create := json.RawMessage(
			`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1","metadata":{"extensions":{"compozy_actions":{"confirm":{"params":{"type":"object"}}}}},"components":[{"id":"root","component":"Button","child":"label","action":{"event":{"name":"confirm"}}},{"id":"label","component":"Text","text":"Confirm"}]}}`,
		)
		update := json.RawMessage(
			`{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/count","value":2}}`,
		)
		if _, err := h.manager.PublishSurface(
			t.Context(),
			SurfaceBatch{SessionID: sess.ID, TurnID: "origin-turn", Messages: []json.RawMessage{create, update}},
		); err != nil {
			t.Fatal(err)
		}
		inventory, err := h.manager.InspectSurfaces(t.Context(), sess.ID)
		if err != nil || len(inventory) != 1 || inventory[0].SurfaceID != "booking" || inventory[0].Revision != 2 ||
			inventory[0].ComponentCount != 2 ||
			inventory[0].Origin != sess.ID {
			t.Fatalf("InspectSurfaces() = %#v, %v", inventory, err)
		}
		events, err := h.manager.Events(t.Context(), sess.ID, store.EventQuery{Type: a2ui.SurfaceEventType})
		if err != nil || len(events) != 2 || events[0].TurnID != "origin-turn" || events[1].TurnID != "origin-turn" {
			t.Fatalf("surface events = %#v, %v; want origin turn on both messages", events, err)
		}
		stale := a2ui.Envelope{
			SurfaceID: "booking",
			Revision:  1,
			Message: json.RawMessage(
				`{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/count","value":99}}`,
			),
		}
		content, err := json.Marshal(stale)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.manager.appendDurableSessionEvent(t.Context(), sess.ID, store.SessionEvent{
			ID:        "stale-surface-event",
			SessionID: sess.ID,
			TurnID:    "stale",
			Type:      a2ui.SurfaceEventType,
			AgentName: "coder",
			Content:   string(content),
			Timestamp: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatal(err)
		}
		current, err := h.manager.Surface(t.Context(), sess.ID, "booking")
		if err != nil || current.Revision != 2 {
			t.Fatalf("Surface() = %#v, %v; want revision 2", current, err)
		}
		action := []byte(
			`{"version":"1.0","action":{"name":"confirm","surfaceId":"booking","sourceComponentId":"root","timestamp":"2026-12-02T12:00:00Z","context":{"note":"@surface-secret.txt"}}}`,
		)
		_, err = h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: "confirm", MessageID: "action-1", IdempotencyKey: "action-1", Mode: BusyInputModeQueue,
			Caller:        PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			SurfaceAction: &SurfaceActionAdmission{SurfaceID: "booking", ExpectedRevision: 1, Action: action},
		})
		if !errors.Is(err, a2ui.ErrStaleRevision) {
			t.Fatalf("SendPrompt() error = %v, want stale revision", err)
		}
		if sess.IsPrompting() {
			t.Fatal("stale action started a prompt")
		}
		for _, revision := range []int{0, 1} {
			if err := h.manager.ClearSurface(
				t.Context(),
				sess.ID,
				"booking",
				revision,
			); !errors.Is(
				err,
				a2ui.ErrStaleRevision,
			) {
				t.Fatalf("ClearSurface(%d) error = %v, want stale revision", revision, err)
			}
		}
		_, err = h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: "confirm", Mode: BusyInputModeQueue,
			Caller:        PromptCaller{Kind: "agent", ID: "agent", Source: "test"},
			SurfaceAction: &SurfaceActionAdmission{SurfaceID: "booking", ExpectedRevision: 2, Action: action},
		})
		if err == nil || sess.IsPrompting() {
			t.Fatalf("agent surface action error = %v, prompting = %t", err, sess.IsPrompting())
		}
		firstMessage, err := a2ui.ActionPromptMessageWithBoundary(action, "first-random-boundary")
		if err != nil {
			t.Fatal(err)
		}
		request := SendPromptOpts{
			Message: firstMessage, MessageID: "action-1", IdempotencyKey: "action-1", Mode: BusyInputModeQueue,
			Caller:        PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			SurfaceAction: &SurfaceActionAdmission{SurfaceID: "booking", ExpectedRevision: 2, Action: action},
		}
		result, err := h.manager.SendPrompt(t.Context(), sess.ID, request)
		if err != nil || result.Status != "accepted" {
			t.Fatalf("SendPrompt(current) = %#v, %v; want accepted", result, err)
		}
		request.Message, err = a2ui.ActionPromptMessageWithBoundary(action, "second-random-boundary")
		if err != nil {
			t.Fatal(err)
		}
		replayed, err := h.manager.SendPrompt(t.Context(), sess.ID, request)
		if err != nil || !replayed.Replayed || replayed.NewTurnID != result.NewTurnID {
			t.Fatalf("SendPrompt(retry) = %#v, %v; want the first admitted turn %#v", replayed, err, result)
		}
		admission, found, err := database.LookupSessionPromptAdmission(t.Context(), h.workspaceID, sess.ID, "action-1")
		if err != nil || !found || admission.MentionsJSON != store.EmptyMentionsJSON {
			t.Fatalf(
				"surface action mentions = %q, found = %t, error = %v; want no resolved mentions",
				admission.MentionsJSON,
				found,
				err,
			)
		}
		changed := request
		changed.SurfaceAction = &SurfaceActionAdmission{
			SurfaceID:        "booking",
			ExpectedRevision: 2,
			Action: []byte(
				`{"version":"1.0","action":{"name":"confirm","surfaceId":"booking","sourceComponentId":"root","timestamp":"2026-12-02T12:00:01Z","context":{}}}`,
			),
		}
		if _, err := h.manager.SendPrompt(t.Context(), sess.ID, changed); err == nil {
			t.Fatal("SendPrompt accepted a different action using the same idempotency key")
		}
		if err := h.manager.ClearSurface(t.Context(), sess.ID, "booking", 2); err != nil {
			t.Fatalf("ClearSurface(current) = %v", err)
		}
		replayed, err = h.manager.SendPrompt(t.Context(), sess.ID, request)
		if err != nil || !replayed.Replayed || replayed.NewTurnID != result.NewTurnID {
			t.Fatalf("SendPrompt(retry after clear) = %#v, %v; want the first admitted turn %#v", replayed, err, result)
		}
		inventory, err = h.manager.InspectSurfaces(t.Context(), sess.ID)
		if err != nil || len(inventory) != 0 {
			t.Fatalf("InspectSurfaces after clear = %#v, %v", inventory, err)
		}
	})
}
