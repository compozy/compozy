package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Suite: the durable surface action registry.
// Invariant: the action registry is protocol structure, so the durable event
// redactor must not rewrite an action name or a schema keyword because the name
// reads like a credential. A surface whose action is named `reset_password`
// keeps working after the cache is dropped and the replay folds the stored
// event.
// Owning layer: internal/session (it owns the replay and the action
// admission). Canonical suite: this file.

// surfaceWithCredentialShapedAction declares one action whose name and whose
// params schema both read like a credential to the key-name heuristic.
func surfaceWithCredentialShapedAction() json.RawMessage {
	return json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",` +
			`"metadata":{"extensions":{"compozy_actions":{"reset_password":{"params":{` +
			`"type":"object","properties":{"password":{"type":"string"}},` +
			`"required":["password"]}}}}},` +
			`"components":[{"id":"root","component":"Button","child":"label",` +
			`"action":{"event":{"name":"reset_password"}}},` +
			`{"id":"label","component":"Text","text":"Reset"}]}}`,
	)
}

func TestSurfaceActionRegistrySurvivesDurableRedaction(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the action registry in the durable event", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
			SessionID: sess.ID,
			Messages:  []json.RawMessage{surfaceWithCredentialShapedAction()},
		}); err != nil {
			t.Fatalf("PublishSurface() error = %v", err)
		}

		events, err := h.manager.Events(t.Context(), sess.ID, store.EventQuery{Type: a2ui.SurfaceEventType})
		if err != nil || len(events) != 1 {
			t.Fatalf("surface events = %#v, %v; want the published surface", events, err)
		}
		if strings.Contains(events[0].Content, "[REDACTED]") {
			t.Fatalf("durable surface event lost its action registry: %s", events[0].Content)
		}
		var envelope a2ui.Envelope
		if err := json.Unmarshal([]byte(events[0].Content), &envelope); err != nil {
			t.Fatalf("decode durable surface envelope: %v", err)
		}
		var message struct {
			CreateSurface struct {
				Metadata struct {
					Extensions map[string]json.RawMessage `json:"extensions"`
				} `json:"metadata"`
			} `json:"createSurface"`
		}
		if err := json.Unmarshal(envelope.Message, &message); err != nil {
			t.Fatalf("decode durable surface message: %v", err)
		}
		registry, ok := message.CreateSurface.Metadata.Extensions["compozy_actions"]
		if !ok {
			t.Fatalf("durable surface event lost the action registry: %s", events[0].Content)
		}
		var actions map[string]struct {
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(registry, &actions); err != nil {
			t.Fatalf("decode durable action registry: %v", err)
		}
		spec, ok := actions["reset_password"]
		if !ok {
			t.Fatalf("durable action registry = %s, want the reset_password action", registry)
		}
		// The durable params must still compile as a JSON Schema: a rewritten
		// `type` or `required` fails the draft 2020-12 meta-schema at compile
		// time, which is what broke the action after a restart.
		var params struct {
			Type     string   `json:"type"`
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(spec.Params, &params); err != nil {
			t.Fatalf("decode durable action params: %v", err)
		}
		if params.Type != "object" {
			t.Fatalf("durable action params type = %q, want object", params.Type)
		}
		if len(params.Required) != 1 || params.Required[0] != "password" {
			t.Fatalf("durable action params required = %#v, want the password property", params.Required)
		}
	})

	t.Run("Should admit the action after the surface cache is dropped", func(t *testing.T) {
		t.Parallel()
		// The action admission is durable: the prompt that carries it is claimed
		// against the admission store, so the fixture mounts one and registers
		// the workspace and the session it admits into.
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
			SessionID: sess.ID,
			Messages:  []json.RawMessage{surfaceWithCredentialShapedAction()},
		}); err != nil {
			t.Fatalf("PublishSurface() error = %v", err)
		}

		// A restart, a conversation clear, and a rewind all drop the folded
		// surface snapshot, so the replay folds the durable event again.
		h.manager.invalidateSurfaceCache(sess.ID)
		surface, err := h.manager.Surface(t.Context(), sess.ID, "booking")
		if err != nil {
			t.Fatalf("Surface() after replay error = %v", err)
		}
		spec, ok := surface.Actions["reset_password"]
		if !ok {
			t.Fatalf("replayed surface actions = %#v, want the reset_password action", surface.Actions)
		}
		// The schema keyword values must survive verbatim: a rewritten `type`
		// stops compiling against the draft 2020-12 meta-schema.
		var params struct {
			Type       string   `json:"type"`
			Required   []string `json:"required"`
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(spec.Params, &params); err != nil {
			t.Fatalf("decode replayed action params: %v", err)
		}
		if params.Type != "object" {
			t.Fatalf("replayed action params type = %q, want object", params.Type)
		}
		if len(params.Required) != 1 || params.Required[0] != "password" {
			t.Fatalf("replayed action params required = %#v, want the password property", params.Required)
		}
		if params.Properties["password"].Type != "string" {
			t.Fatalf(
				"replayed action params password property = %#v, want the declared string shape",
				params.Properties["password"],
			)
		}

		action := []byte(
			`{"version":"1.0","action":{"name":"reset_password","surfaceId":"booking",` +
				`"sourceComponentId":"root","timestamp":"2026-12-02T12:00:00Z",` +
				`"context":{"password":"hunter2"}}}`,
		)
		message, err := a2ui.ActionPromptMessageWithBoundary(action, "surface-registry-boundary")
		if err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: message, MessageID: "action-1", IdempotencyKey: "action-1", Mode: BusyInputModeQueue,
			Caller:        PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			SurfaceAction: &SurfaceActionAdmission{SurfaceID: "booking", ExpectedRevision: 1, Action: action},
		})
		if err != nil {
			t.Fatalf("SendPrompt() after replay error = %v, want the declared action admitted", err)
		}
		if result.Status != store.SessionPromptResultStatusAccepted {
			t.Fatalf("SendPrompt() status = %q, want the declared action admitted", result.Status)
		}
	})

	t.Run("Should refuse an action the replayed schema does not declare", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
			SessionID: sess.ID,
			Messages:  []json.RawMessage{surfaceWithCredentialShapedAction()},
		}); err != nil {
			t.Fatalf("PublishSurface() error = %v", err)
		}
		h.manager.invalidateSurfaceCache(sess.ID)

		// The replayed schema still constrains the context, so the protection
		// did not turn the registry into an open door.
		action := []byte(
			`{"version":"1.0","action":{"name":"reset_password","surfaceId":"booking",` +
				`"sourceComponentId":"root","timestamp":"2026-12-02T12:00:00Z",` +
				`"context":{"password":42}}}`,
		)
		message, err := a2ui.ActionPromptMessageWithBoundary(action, "surface-registry-boundary")
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: message, MessageID: "action-1", IdempotencyKey: "action-1", Mode: BusyInputModeQueue,
			Caller:        PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			SurfaceAction: &SurfaceActionAdmission{SurfaceID: "booking", ExpectedRevision: 1, Action: action},
		})
		if !errors.Is(err, a2ui.ErrInvalidValue) {
			t.Fatalf("SendPrompt() error = %v, want the schema refusal", err)
		}
	})
}
