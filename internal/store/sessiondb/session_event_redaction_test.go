package sessiondb

import (
	"encoding/json"
	"testing"
)

// Suite: the persisted session event redaction.
// Invariant: the redaction keeps the structural parts of the persisted event
// protocols and redacts the rest. A directive list's `token` is display text
// the transcript renders as a chip, so it stays verbatim; a surface action
// registry keeps its action names and its schema keyword values, because a
// rewritten schema stops compiling; and a literal value inside a schema is
// model-authored data, so it is redacted like any other.
// Owning layer: internal/store/sessiondb (it owns the durable event
// redaction). Canonical suite: this file.

func TestRedactSessionEventContent(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a directive list token verbatim", func(t *testing.T) {
		t.Parallel()
		content := `{"mentions":[{"token":"@surface-secret.txt","start":0,"end":19}]}`
		redacted := redactSessionEventContent(content)
		var mentions []struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal([]byte(redacted), &mentions); err != nil {
			t.Fatalf("decode redacted mentions: %v", err)
		}
		if len(mentions) != 1 || mentions[0].Token != "@surface-secret.txt" {
			t.Fatalf("redacted mentions = %s, want the directive token verbatim", redacted)
		}
	})

	t.Run("Should keep the surface action registry structure", func(t *testing.T) {
		t.Parallel()
		content := `{"message":{"createSurface":{"metadata":{"extensions":{"compozy_actions":{` +
			`"reset_password":{"params":{"type":"object","properties":{"password":{"type":"string"}},` +
			`"required":["password"]}}}}}}}}`
		redacted := redactSessionEventContent(content)
		var envelope struct {
			Message struct {
				CreateSurface struct {
					Metadata struct {
						Extensions map[string]json.RawMessage `json:"extensions"`
					} `json:"metadata"`
				} `json:"createSurface"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(redacted), &envelope); err != nil {
			t.Fatalf("decode redacted surface message: %v", err)
		}
		registry, ok := envelope.Message.CreateSurface.Metadata.Extensions["compozy_actions"]
		if !ok {
			t.Fatalf("redacted surface message = %s, want the action registry", redacted)
		}
		var actions map[string]struct {
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(registry, &actions); err != nil {
			t.Fatalf("decode redacted action registry: %v", err)
		}
		spec, ok := actions["reset_password"]
		if !ok {
			t.Fatalf("redacted action registry = %s, want the reset_password action", registry)
		}
		var params struct {
			Type     string   `json:"type"`
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(spec.Params, &params); err != nil {
			t.Fatalf("decode redacted action params: %v", err)
		}
		if params.Type != "object" {
			t.Fatalf("redacted action params type = %q, want object", params.Type)
		}
		if len(params.Required) != 1 || params.Required[0] != "password" {
			t.Fatalf("redacted action params required = %#v, want the password property", params.Required)
		}
	})

	t.Run("Should redact a literal value inside the action registry", func(t *testing.T) {
		t.Parallel()
		content := `{"message":{"createSurface":{"metadata":{"extensions":{"compozy_actions":{` +
			`"reset_password":{"params":{"type":"object","default":{"password":"hunter2"}}}}}}}}`
		redacted := redactSessionEventContent(content)
		if !containsMarker(redacted) {
			t.Fatalf("redacted surface message = %s, want the literal value redacted", redacted)
		}
		if containsHunters(redacted) {
			t.Fatalf("redacted surface message = %s, want the literal value removed", redacted)
		}
	})
}

func containsMarker(content string) bool {
	return len(content) > 0 && indexOf(content, "[REDACTED]") >= 0
}

func containsHunters(content string) bool {
	return indexOf(content, "hunter2") >= 0
}

func indexOf(content, needle string) int {
	for index := 0; index+len(needle) <= len(content); index++ {
		if content[index:index+len(needle)] == needle {
			return index
		}
	}
	return -1
}
