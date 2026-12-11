package a2ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func surfaceWithRegistry(t *testing.T) (*Validator, *Surface) {
	t.Helper()
	validator := mustValidator(t)
	raw := `{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",
		"metadata":{"extensions":{"compozy_actions":{
			"confirm_booking":{"params":{"type":"object","properties":{"party":{"type":"integer"}},"required":["party"]}}
		}}},
		"components":[
			{"id":"root","component":"Card","child":"body"},
			{"id":"body","component":"Column","children":["label","confirm"]},
			{"id":"label","component":"Text","text":"Confirmar"},
			{"id":"confirm","component":"Button","child":"label","action":{"event":{"name":"confirm_booking","context":{"party":{"@path":"/party"}}}}}
		],
		"dataModel":{"party":2}}}`
	_, state, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(raw)})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	return validator, state["booking"]
}

func actionEnvelope(t *testing.T, name string, context string) json.RawMessage {
	t.Helper()
	raw := `{"version":"1.0","action":{"name":"` + name + `","surfaceId":"booking","sourceComponentId":"confirm","timestamp":"2026-12-02T12:00:00Z","context":` + context + `}}`
	if !json.Valid([]byte(raw)) {
		t.Fatalf("action fixture is not valid JSON")
	}
	return json.RawMessage(raw)
}

func TestValidateActionAcceptsDeclaredAction(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	if err := validator.ValidateAction(
		surface,
		actionEnvelope(t, "confirm_booking", `{"party":2}`),
		surface.Revision,
	); err != nil {
		t.Fatalf("ValidateAction() error = %v", err)
	}
}

func TestValidateActionRejectsUnknownAction(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	err := validator.ValidateAction(surface, actionEnvelope(t, "delete_everything", `{}`), surface.Revision)
	if !errors.Is(err, ErrUnknownAction) {
		t.Fatalf("ValidateAction() error = %v, want unknown action", err)
	}
}

func TestValidateActionRejectsContextOutsideParamsSchema(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	err := validator.ValidateAction(surface, actionEnvelope(t, "confirm_booking", `{"party":"two"}`), surface.Revision)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateAction() error = %v, want invalid value", err)
	}
}

func TestValidateActionRejectsStaleRevision(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	applied, state, err := validator.ApplyBatch(map[string]*Surface{"booking": surface}, []json.RawMessage{
		json.RawMessage(`{"version":"1.0","updateDataModel":{"surfaceId":"booking","path":"/party","value":4}}`),
	})
	if err != nil {
		t.Fatalf("ApplyBatch() error = %v", err)
	}
	surface = state["booking"]
	err = validator.ValidateAction(
		surface,
		actionEnvelope(t, "confirm_booking", `{"party":2}`),
		applied[0].Envelope.Revision-1,
	)
	if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("ValidateAction() error = %v, want stale revision", err)
	}
}

func TestValidateActionRejectsNonButtonSource(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	raw := json.RawMessage(
		`{"version":"1.0","action":{"name":"confirm_booking","surfaceId":"booking","sourceComponentId":"label","timestamp":"2026-12-02T12:00:00Z","context":{"party":2}}}`,
	)
	err := validator.ValidateAction(surface, raw, surface.Revision)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateAction() error = %v, want invalid value", err)
	}
}

func TestValidateActionRejectsOversizedContext(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	context := `{"blob":"` + strings.Repeat("a", MaxActionContextBytes) + `"}`
	err := validator.ValidateAction(surface, actionEnvelope(t, "confirm_booking", context), surface.Revision)
	if !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("ValidateAction() error = %v, want budget exceeded", err)
	}
}

func TestValidateActionRejectsDeletedSurface(t *testing.T) {
	t.Parallel()
	validator, surface := surfaceWithRegistry(t)
	surface.Deleted = true
	err := validator.ValidateAction(surface, actionEnvelope(t, "confirm_booking", `{"party":2}`), surface.Revision)
	if !errors.Is(err, ErrIntegrity) {
		t.Fatalf("ValidateAction() error = %v, want integrity error", err)
	}
}

func TestValidateActionRejectsExternalSchemaReference(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	external := filepath.Join(t.TempDir(), "params.json")
	if err := os.WriteFile(external, []byte(`{"type":"object"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf(`{"type":"object","properties":{"party":{"$ref":"file://%s"}}}`, external)
	surface := &Surface{
		ID:        "booking",
		CatalogID: CatalogID,
		Revision:  1,
		Components: []Component{
			{ID: "confirm", Kind: "Button", Raw: json.RawMessage(
				`{"id":"confirm","component":"Button","child":"label","action":{"event":{"name":"confirm"}}}`,
			)},
			{ID: "label", Kind: "Text", Raw: json.RawMessage(`{"id":"label","component":"Text","text":"Confirm"}`)},
		},
		Actions: ActionRegistry{
			"confirm": {Params: json.RawMessage(schema)},
		},
	}
	err := validator.ValidateAction(surface, actionEnvelope(t, "confirm", `{"party":2}`), 1)
	if !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("ValidateAction() error = %v, want invalid value", err)
	}
}

func TestValidateActionAllowsInDocumentSchemaReference(t *testing.T) {
	t.Parallel()
	validator := mustValidator(t)
	surface := &Surface{
		ID:        "booking",
		CatalogID: CatalogID,
		Revision:  1,
		Components: []Component{
			{ID: "confirm", Kind: "Button", Raw: json.RawMessage(
				`{"id":"confirm","component":"Button","child":"label","action":{"event":{"name":"confirm"}}}`,
			)},
			{ID: "label", Kind: "Text", Raw: json.RawMessage(`{"id":"label","component":"Text","text":"Confirm"}`)},
		},
		Actions: ActionRegistry{
			"confirm": {Params: json.RawMessage(
				`{"type":"object","properties":{"party":{"$ref":"#/$defs/party"}},"$defs":{"party":{"type":"integer"}}}`,
			)},
		},
	}
	if err := validator.ValidateAction(surface, actionEnvelope(t, "confirm", `{"party":2}`), 1); err != nil {
		t.Fatalf("ValidateAction() error = %v", err)
	}
}

func TestRedactSurfacePayloadCoversEveryString(t *testing.T) {
	t.Parallel()
	payload := Payload{
		SurfaceID: "booking",
		Revision:  1,
		Components: []json.RawMessage{
			json.RawMessage(`{"id":"root","component":"Text","text":"token sk-secret-123"}`),
		},
		DataModel: map[string]any{"note": "sk-secret-123", "rows": []any{"sk-secret-123"}},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Marshal(payload) error = %v", err)
	}
	redacted, err := RedactSurfacePayload(raw, func(value string) string {
		return strings.ReplaceAll(value, "sk-secret-123", "[redacted]")
	})
	if err != nil {
		t.Fatalf("RedactSurfacePayload() error = %v", err)
	}
	if bytes.Contains(redacted, []byte("sk-secret-123")) {
		t.Fatalf("redacted payload still carries the secret: %s", redacted)
	}
	if !bytes.Contains(redacted, []byte("[redacted]")) {
		t.Fatalf("redacted payload lost the replacement")
	}
}

func TestRedactSurfacePayloadCoversObjectKeys(t *testing.T) {
	t.Parallel()
	payload := Payload{
		SurfaceID: "booking",
		Revision:  1,
		DataModel: map[string]any{
			"secret-a": "first",
			"secret-b": "second",
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Marshal(payload) error = %v", err)
	}
	redacted, err := RedactSurfacePayload(raw, func(value string) string {
		if strings.Contains(value, "secret") {
			return "[redacted]"
		}
		return value
	})
	if err != nil {
		t.Fatalf("RedactSurfacePayload() error = %v", err)
	}
	if bytes.Contains(redacted, []byte("secret")) {
		t.Fatalf("redacted payload still carries a secret in a key: %s", redacted)
	}
	var decoded Payload
	if err := json.Unmarshal(redacted, &decoded); err != nil {
		t.Fatal(err)
	}
	dataModel, ok := decoded.DataModel.(map[string]any)
	if !ok {
		t.Fatalf("data model = %#v", decoded.DataModel)
	}
	// Both keys redact to the same token; neither value may be lost.
	if len(dataModel) != 2 {
		t.Fatalf("data model keys after redaction = %#v, want both entries", dataModel)
	}
}

// Two keys that redact to the same token must keep the same value across
// rebuilds, so the transcript does not reshuffle a surface's data model.
func TestRedactSurfacePayloadKeepsCollidingKeysStable(t *testing.T) {
	t.Parallel()
	secret := func(value string) string {
		if index := strings.Index(value, "="); index >= 0 {
			return value[:index] + "=[redacted]"
		}
		return value
	}
	build := func() map[string]any {
		payload := Payload{
			SurfaceID: "booking",
			Revision:  1,
			DataModel: map[string]any{
				"api_key=aaa": "first",
				"api_key=bbb": "second",
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("Marshal(payload) error = %v", err)
		}
		redacted, err := RedactSurfacePayload(raw, secret)
		if err != nil {
			t.Fatalf("RedactSurfacePayload() error = %v", err)
		}
		var decoded Payload
		if err := json.Unmarshal(redacted, &decoded); err != nil {
			t.Fatal(err)
		}
		dataModel, ok := decoded.DataModel.(map[string]any)
		if !ok {
			t.Fatalf("data model = %#v", decoded.DataModel)
		}
		return dataModel
	}
	first := build()
	for range 5 {
		next := build()
		if len(next) != len(first) {
			t.Fatalf("data model keys = %#v, want %d entries", next, len(first))
		}
		for key, value := range first {
			if next[key] != value {
				t.Fatalf("key %q = %v, want %v; redaction is not stable", key, next[key], value)
			}
		}
	}
}
