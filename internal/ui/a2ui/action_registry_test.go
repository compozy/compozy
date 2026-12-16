package a2ui

import (
	"encoding/json"
	"errors"
	"testing"
)

// Suite: the surface action registry admission.
// Invariant: a declared params schema that only parses is not a schema the
// host can compile. The compiler rejects a `type` outside the seven simple
// type names, so a button whose params declare one would fail on every click.
// The agent can fix that at publication, so the refusal belongs at the
// admission.
// Owning layer: internal/ui/a2ui (it owns the registry admission).
// Canonical suite: this file.

func surfaceWithRegistryParams(params string) json.RawMessage {
	return json.RawMessage(
		`{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",` +
			`"metadata":{"extensions":{"compozy_actions":{"confirm":{"params":` + params + `}}}},` +
			`"components":[{"id":"root","component":"Button","child":"label",` +
			`"action":{"event":{"name":"confirm"}}},` +
			`{"id":"label","component":"Text","text":"Confirm"}]}}`,
	)
}

func TestActionRegistryRejectsAnUncompilableParamsSchema(t *testing.T) {
	t.Parallel()

	t.Run("Should reject an unknown schema type", func(t *testing.T) {
		t.Parallel()
		validator := mustValidator(t)
		_, _, err := validator.Validate(surfaceWithRegistryParams(`{"type":"bogus"}`))
		if !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("Validate() error = %v, want the invalid params schema refused", err)
		}
	})

	t.Run("Should reject a required list that is not a list", func(t *testing.T) {
		t.Parallel()
		validator := mustValidator(t)
		_, _, err := validator.Validate(surfaceWithRegistryParams(`{"type":"object","required":"party"}`))
		if !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("Validate() error = %v, want the invalid params schema refused", err)
		}
	})
}

func TestActionRegistryAcceptsACompilableParamsSchema(t *testing.T) {
	t.Parallel()

	t.Run("Should accept a schema the host can compile", func(t *testing.T) {
		t.Parallel()
		validator := mustValidator(t)
		_, registry, err := validator.Validate(surfaceWithRegistryParams(
			`{"type":"object","properties":{"party":{"type":"integer"}},"required":["party"]}`,
		))
		if err != nil {
			t.Fatalf("Validate() error = %v, want the declared action accepted", err)
		}
		if _, ok := registry["confirm"]; !ok {
			t.Fatalf("action registry = %#v, want the confirm action", registry)
		}
	})

	t.Run("Should accept a schema that declares a credential-shaped property", func(t *testing.T) {
		t.Parallel()
		validator := mustValidator(t)
		_, registry, err := validator.Validate(surfaceWithRegistryParams(
			`{"type":"object","properties":{"password":{"type":"string"}},"required":["password"]}`,
		))
		if err != nil {
			t.Fatalf("Validate() error = %v, want the declared action accepted", err)
		}
		spec, ok := registry["confirm"]
		if !ok {
			t.Fatalf("action registry = %#v, want the confirm action", registry)
		}
		if !json.Valid(spec.Params) {
			t.Fatalf("declared params = %s, want a valid schema", spec.Params)
		}
	})
}
