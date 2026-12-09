package actor

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestClaimTokenHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the bearer hash fence", func(t *testing.T) {
		t.Parallel()
		rawToken := "compozy_claim_unit_token"
		hash, err := ClaimTokenHash(rawToken)
		if err != nil {
			t.Fatalf("ClaimTokenHash() error = %v", err)
		}
		if !strings.HasPrefix(hash, "sha256:") {
			t.Fatalf("ClaimTokenHash() = %q, want sha256 prefix", hash)
		}
		if strings.Contains(hash, rawToken) {
			t.Fatalf("ClaimTokenHash() = %q contains raw token", hash)
		}
		if !VerifyClaimToken(rawToken, hash) {
			t.Fatal("VerifyClaimToken(raw, hash) = false, want true")
		}
		if !VerifyClaimToken(" "+rawToken+" ", strings.TrimPrefix(hash, "sha256:")) {
			t.Fatal("VerifyClaimToken() should accept canonical hash without prefix and trim raw token")
		}
		if VerifyClaimToken("wrong-token", hash) {
			t.Fatal("VerifyClaimToken(wrong, hash) = true, want false")
		}
		if _, err := ClaimTokenHash(" "); !errors.Is(err, ErrValidation) {
			t.Fatalf("ClaimTokenHash(empty) error = %v, want %v", err, ErrValidation)
		}
	})

	t.Run("Should generate raw bearer tokens recognized by claim helpers", func(t *testing.T) {
		t.Parallel()

		token, err := NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		if !ContainsRawClaimToken(token) {
			t.Fatalf("ContainsRawClaimToken(%q) = false, want true", token)
		}
		hash, err := ClaimTokenHash(token)
		if err != nil {
			t.Fatalf("ClaimTokenHash() error = %v", err)
		}
		if !IsCanonicalClaimTokenHash(hash) {
			t.Fatalf("IsCanonicalClaimTokenHash(%q) = false, want true", hash)
		}
	})

	t.Run("Should redact every raw bearer in text", func(t *testing.T) {
		t.Parallel()

		redacted := RedactClaimTokens("bad token compozy_claim_secret-123 and compozy_claim_other_456")
		if strings.Contains(redacted, "compozy_claim_secret-123") ||
			strings.Contains(redacted, "compozy_claim_other_456") ||
			strings.Count(redacted, "compozy_claim_[REDACTED]") != 2 {
			t.Fatalf("RedactClaimTokens() = %q, want both raw claim tokens redacted", redacted)
		}
		if ContainsRawClaimToken("field name compozy_claim_token") {
			t.Fatal("ContainsRawClaimToken(placeholder) = true, want false")
		}
	})

	t.Run("Should redact raw claim tokens in errors while preserving unwrap", func(t *testing.T) {
		t.Parallel()

		cause := fmt.Errorf("%w: bad bearer compozy_claim_err-secret", ErrPermissionDenied)
		redacted := RedactClaimTokenError(cause)
		if strings.Contains(redacted.Error(), "compozy_claim_err-secret") {
			t.Fatalf("RedactClaimTokenError() = %q, leaked raw token", redacted.Error())
		}
		if !errors.Is(redacted, ErrPermissionDenied) {
			t.Fatalf("errors.Is(redacted, ErrPermissionDenied) = false, want true")
		}
		if RedactClaimTokenError(nil) != nil {
			t.Fatal("RedactClaimTokenError(nil) != nil")
		}
	})
}

func TestRedactClaimTokenJSON(t *testing.T) {
	t.Parallel()

	t.Run("Should detect raw claim_token keys recursively", func(t *testing.T) {
		t.Parallel()

		if !HasRawClaimTokenField(json.RawMessage(`{"nested":[{"Claim_Token":"x"}]}`)) {
			t.Fatal("HasRawClaimTokenField() = false, want true")
		}
		if HasRawClaimTokenField(json.RawMessage(`{"nested":[{"claim_token_hash":"sha256:abc"}]}`)) {
			t.Fatal("HasRawClaimTokenField(safe) = true, want false")
		}
		if HasRawClaimTokenField(nil) {
			t.Fatal("HasRawClaimTokenField(nil) = true, want false")
		}
	})

	t.Run("Should remove token fields and redact token values recursively", func(t *testing.T) {
		t.Parallel()

		raw := json.RawMessage(
			`{"keep":"safe","claim_token":"compozy_claim_top-secret","nested":{"note":"uses compozy_claim_nested-secret"},` +
				`"items":[{"proof":"compozy_claim_array-secret"}],"compozy_claim_key-secret":"discarded"}`,
		)
		redacted := RedactClaimTokenJSON(raw)
		for _, secret := range []string{
			"compozy_claim_top-secret",
			"compozy_claim_nested-secret",
			"compozy_claim_array-secret",
			"compozy_claim_key-secret",
		} {
			if strings.Contains(string(redacted), secret) {
				t.Fatalf("RedactClaimTokenJSON() = %s, want raw token %q removed", redacted, secret)
			}
		}
		if strings.Contains(string(redacted), `"claim_token"`) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want no raw claim token material", redacted)
		}
		if !strings.Contains(string(redacted), `"keep":"safe"`) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want safe metadata preserved", redacted)
		}
		raw[2] = 'X'
		if !strings.Contains(string(redacted), `"keep":"safe"`) {
			t.Fatalf("RedactClaimTokenJSON() aliased input: %s", redacted)
		}
	})

	t.Run("Should redact tokens even when persisted JSON is malformed", func(t *testing.T) {
		t.Parallel()

		redacted := RedactClaimTokenJSON(json.RawMessage(`{"note":"compozy_claim_malformed-secret"`))
		if strings.Contains(string(redacted), "compozy_claim_malformed-secret") {
			t.Fatalf("RedactClaimTokenJSON(malformed) = %s, want raw token removed", redacted)
		}
	})

	t.Run("Should preserve exact safe JSON numbers while redacting tokens", func(t *testing.T) {
		t.Parallel()

		const largeInteger = "9007199254740993123456789"
		redacted := RedactClaimTokenJSON(json.RawMessage(
			`{"count":` + largeInteger + `,"note":"compozy_claim_number-secret"}`,
		))
		if strings.Contains(string(redacted), "compozy_claim_number-secret") {
			t.Fatalf("RedactClaimTokenJSON() = %s, want raw token removed", redacted)
		}
		if !strings.Contains(string(redacted), `"count":`+largeInteger) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want exact safe number %s preserved", redacted, largeInteger)
		}
	})

	t.Run("Should remove raw claim token fields and values while preserving safe JSON", func(t *testing.T) {
		t.Parallel()

		const rawToken = "compozy_claim_json-secret"
		const largeInteger = "9007199254740993123456789"
		redacted := RedactClaimTokenJSON(json.RawMessage(
			`{"count":` + largeInteger + `,"claim_TOKEN":"` + rawToken + `",` +
				`"note":"provider returned ` + rawToken + `","nested":{"proof":"` + rawToken + `"},` +
				`"compozy_claim_json-key":"discarded"}`,
		))
		if strings.Contains(string(redacted), rawToken) {
			t.Fatalf("RedactClaimTokenJSON() = %s, leaked raw bearer", redacted)
		}
		if !json.Valid(redacted) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want valid JSON", redacted)
		}
		if !strings.Contains(string(redacted), `"count":`+largeInteger) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want exact number %s", redacted, largeInteger)
		}
		if strings.Contains(string(redacted), `"claim_TOKEN"`) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want claim_token field removed", redacted)
		}
	})

	t.Run("Should encode malformed input as a redacted JSON string", func(t *testing.T) {
		t.Parallel()

		const rawToken = "compozy_claim_malformed-json-secret"
		redacted := RedactClaimTokenJSON(json.RawMessage(`{"note":"` + rawToken + `"`))
		if strings.Contains(string(redacted), rawToken) {
			t.Fatalf("RedactClaimTokenJSON() = %s, leaked raw bearer", redacted)
		}
		if !json.Valid(redacted) {
			t.Fatalf("RedactClaimTokenJSON() = %s, want valid JSON", redacted)
		}
	})

	t.Run("Should redact claim tokens hidden under shadowed duplicate JSON keys", func(t *testing.T) {
		t.Parallel()

		const secret = "compozy_claim_duplicate-key-secret"
		dupValue := json.RawMessage(`{"a":"` + secret + `","a":"ok"}`)
		redactedValue := RedactClaimTokenJSON(dupValue)
		if strings.Contains(string(redactedValue), secret) || ContainsRawClaimToken(string(redactedValue)) {
			t.Fatalf("RedactClaimTokenJSON(duplicate value) = %s, leaked raw token", redactedValue)
		}
		if !json.Valid(redactedValue) || string(redactedValue) != `{"a":"ok"}` {
			t.Fatalf("RedactClaimTokenJSON(duplicate value) = %s, want {\"a\":\"ok\"}", redactedValue)
		}

		dupNestedField := json.RawMessage(`{"a":{"claim_token":"` + secret + `"},"a":"ok"}`)
		if !HasRawClaimTokenField(dupNestedField) {
			t.Fatal("HasRawClaimTokenField(shadowed nested claim_token) = false, want true")
		}
		redactedNested := RedactClaimTokenJSON(dupNestedField)
		if strings.Contains(string(redactedNested), secret) || strings.Contains(string(redactedNested), "claim_token") {
			t.Fatalf("RedactClaimTokenJSON(shadowed nested claim_token) = %s, leaked raw token", redactedNested)
		}

		dupEscapedKey := json.RawMessage(`{"\u0061":"` + secret + `","a":"ok"}`)
		redactedEscaped := RedactClaimTokenJSON(dupEscapedKey)
		if strings.Contains(string(redactedEscaped), secret) || ContainsRawClaimToken(string(redactedEscaped)) {
			t.Fatalf("RedactClaimTokenJSON(escaped duplicate key) = %s, leaked raw token", redactedEscaped)
		}
	})
}
