package a2ui

import (
	"encoding/json"
	"testing"
)

// Suite: the durable surface action registry protection.
// Invariant: the protection the durable event redactor uses keeps the
// registry's protocol structure (the action names, the declared property
// names, and the schema keyword values) and leaves the registry's literal
// data to the ordinary redaction. A secret a model writes into a schema
// default must not survive the redaction, and a schema that declares a
// credential-shaped property must keep that declaration.
// Owning layer: internal/ui/a2ui (it owns the predicate). Canonical suite:
// this file.

func registryPathFor(name string, params map[string]any) []string {
	return []string{
		"message", "createSurface", "metadata", "extensions", "compozy_actions", name,
	}
}

func TestProtectRegistryObject(t *testing.T) {
	t.Parallel()

	t.Run("Should protect the action entry that declares the action name", func(t *testing.T) {
		t.Parallel()
		path := registryPathFor("reset_password", nil)
		if !ProtectRegistryObject(path, nil) {
			t.Fatalf("ProtectRegistryObject(%v) = false, want the action entry protected", path)
		}
	})

	t.Run("Should protect a declared property name inside a schema", func(t *testing.T) {
		t.Parallel()
		path := append(
			registryPathFor("reset_password", nil),
			"params", "properties", "password",
		)
		if !ProtectRegistryObject(path, nil) {
			t.Fatalf("ProtectRegistryObject(%v) = false, want the declared property name protected", path)
		}
	})

	t.Run("Should not protect literal data inside a schema", func(t *testing.T) {
		t.Parallel()
		path := append(
			registryPathFor("reset_password", nil),
			"params", "default", "password",
		)
		if ProtectRegistryObject(path, nil) {
			t.Fatalf("ProtectRegistryObject(%v) = true, want the literal value redacted", path)
		}
	})

	t.Run("Should not protect a payload that only carries the registry shape", func(t *testing.T) {
		t.Parallel()
		path := []string{
			"payload", "createSurface", "metadata", "extensions", "compozy_actions",
		}
		if ProtectRegistryObject(path, nil) {
			t.Fatalf("ProtectRegistryObject(%v) = true, want only the anchored registry protected", path)
		}
	})
}

func TestProtectRegistryString(t *testing.T) {
	t.Parallel()

	t.Run("Should protect a schema keyword value", func(t *testing.T) {
		t.Parallel()
		for _, keyword := range []string{"type", "required", "pattern", "$ref", "$id"} {
			path := append(registryPathFor("reset_password", nil), "params", keyword)
			if !ProtectRegistryString(path, "value") {
				t.Fatalf("ProtectRegistryString(%v) = false, want the %s keyword protected", path, keyword)
			}
		}
	})

	t.Run("Should protect a nested property keyword value", func(t *testing.T) {
		t.Parallel()
		path := append(
			registryPathFor("reset_password", nil),
			"params", "properties", "password", "type",
		)
		if !ProtectRegistryString(path, "string") {
			t.Fatalf("ProtectRegistryString(%v) = false, want the nested keyword protected", path)
		}
	})

	t.Run("Should not protect the value of a user property named like a keyword", func(t *testing.T) {
		t.Parallel()
		path := append(
			registryPathFor("reset_password", nil),
			"params", "properties", "pattern",
		)
		if ProtectRegistryString(path, "^v") {
			t.Fatalf("ProtectRegistryString(%v) = true, want the user property value redacted", path)
		}
	})

	t.Run("Should not protect the prose of a schema", func(t *testing.T) {
		t.Parallel()
		for _, keyword := range []string{"description", "title", "default", "const", "enum"} {
			path := append(registryPathFor("reset_password", nil), "params", keyword)
			if ProtectRegistryString(path, "value") {
				t.Fatalf("ProtectRegistryString(%v) = true, want the %s prose redacted", path, keyword)
			}
		}
	})
}

func TestProtectRegistryKeepsTheSchemaCompilable(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a declared action accepted by the validator", func(t *testing.T) {
		t.Parallel()
		validator, surface := surfaceWithRegistry(t)
		action := actionEnvelope(t, "confirm_booking", `{"party":2}`)
		if err := validator.ValidateAction(surface, action, surface.Revision); err != nil {
			t.Fatalf("ValidateAction() error = %v, want the declared action accepted", err)
		}
	})
}

// The registry the durable event protects is the one the validator parses. A
// schema whose keyword values survive the redaction must still be the schema
// the host compiles.
func TestProtectedRegistrySchemaStillCompiles(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the credential-shaped schema declaration intact", func(t *testing.T) {
		t.Parallel()
		validator := mustValidator(t)
		raw := `{"version":"1.0","createSurface":{"surfaceId":"booking","catalogId":"compozy/ui/v1",
		"metadata":{"extensions":{"compozy_actions":{
			"reset_password":{"params":{"type":"object","properties":{"password":{"type":"string"}},
				"required":["password"]}}
		}}},
		"components":[
			{"id":"root","component":"Button","child":"label","action":{"event":{"name":"reset_password"}}},
			{"id":"label","component":"Text","text":"Reset"}
		]}}`
		_, state, err := validator.ApplyBatch(nil, []json.RawMessage{json.RawMessage(raw)})
		if err != nil {
			t.Fatalf("ApplyBatch() error = %v", err)
		}
		surface := state["booking"]
		spec, ok := surface.Actions["reset_password"]
		if !ok {
			t.Fatalf("surface actions = %#v, want the reset_password action", surface.Actions)
		}
		var params struct {
			Type       string   `json:"type"`
			Required   []string `json:"required"`
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(spec.Params, &params); err != nil {
			t.Fatalf("decode action params: %v", err)
		}
		if params.Type != "object" {
			t.Fatalf("action params type = %q, want object", params.Type)
		}
		if len(params.Required) != 1 || params.Required[0] != "password" {
			t.Fatalf("action params required = %#v, want the password property", params.Required)
		}
		if params.Properties["password"].Type != "string" {
			t.Fatalf(
				"action params password property = %#v, want the declared string shape",
				params.Properties["password"],
			)
		}
	})
}
