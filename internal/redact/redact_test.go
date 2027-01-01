package redact

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const redactionSnapshotHelperEnv = "COMPOZY_TEST_REDACTION_SNAPSHOT_HELPER"

func TestStringRedactsCanonicalSecretTaxonomy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
		leaks []string
	}{
		{
			name: "Should redact provider token shapes",
			input: strings.Join([]string{
				"Bearer bearer-token-value",
				"sk-openai-secret-value",
				"xoxb-slack-secret-value",
				"xapp-slack-app-secret",
				"ghp_githubsecretvalue",
				"AIzaAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
				"rk_test_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			}, " "),
			leaks: []string{
				"bearer-token-value",
				"sk-openai-secret-value",
				"xoxb-slack-secret-value",
				"xapp-slack-app-secret",
				"ghp_githubsecretvalue",
				"AIzaAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
				"rk_test_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
		},
		{
			name:  "Should redact one-character bearer credentials without consuming delimiters",
			input: "Bearer z, visible",
			want:  "Bearer [REDACTED], visible",
			leaks: []string{"Bearer z"},
		},
		{
			name: "Should redact Compozy MCP OAuth PKCE and binding secrets",
			input: strings.Join([]string{
				"compozy_claim_raw-claim-value",
				"mcp_auth_token=mcp-token-value",
				"authorization_code=oauth-code-value",
				"code_verifier=pkce-verifier-value",
				"secret_ref=vault:bridges/slack/token",
				"client_secret_ref=env:CLIENT_SECRET",
				"webhook_secret_ref=vault:webhook-secret",
				"workspace_secret=workspace-secret-value",
			}, " "),
			leaks: []string{
				"compozy_claim_raw-claim-value",
				"mcp-token-value",
				"oauth-code-value",
				"pkce-verifier-value",
				"vault:bridges/slack/token",
				"env:CLIENT_SECRET",
				"vault:webhook-secret",
				"workspace-secret-value",
			},
		},
		{
			name:  "Should redact quoted generic secret assignments",
			input: `{"api_key":"api-value","auth_token":"auth-value","private_key":"private-value","safe":"visible"}`,
			leaks: []string{"api-value", "auth-value", "private-value"},
		},
		{
			name: "Should redact camel case secret assignments",
			input: `{"apiKey":"api-camel-value","accessToken":"access-camel-value",` +
				`"privateKey":"private-camel-value","codeVerifier":"verifier-camel-value",` +
				`"secretRef":"reference-camel-value"}`,
			leaks: []string{
				"api-camel-value",
				"access-camel-value",
				"private-camel-value",
				"verifier-camel-value",
				"reference-camel-value",
			},
		},
		{
			name:  "Should redact complete authorization headers",
			input: "Proxy-Authorization: Basic dXNlcjpwYXNz",
			leaks: []string{"dXNlcjpwYXNz"},
		},
		{
			name:  "Should redact URL userinfo credentials",
			input: "curl https://admin:s3cr3t@example.com/private",
			want:  "curl https://[REDACTED]@example.com/private",
			leaks: []string{"admin", "s3cr3t"},
		},
		{
			name:  "Should redact generic token assignments",
			input: "connect: token=cause-secret",
			leaks: []string{"cause-secret"},
		},
		{
			name:  "Should find a secret assignment after a long streaming text chunk",
			input: strings.Repeat("0123456789abcdef", 4096) + " password: tail-secret-value",
			want:  strings.Repeat("0123456789abcdef", 4096) + " password: " + Marker,
			leaks: []string{"tail-secret-value"},
		},
		{
			name: "Should redact every gateway credential shape",
			input: strings.Join([]string{
				"cpz_gwd_device-secret-material",
				"cpz_gwp_pairing-secret-material",
				"cpz_gwt_stream-ticket-material",
			}, " "),
			leaks: []string{
				"device-secret-material",
				"pairing-secret-material",
				"stream-ticket-material",
			},
		},
		{
			name: "Should redact shell flag values and bare secret binding references",
			input: "deploy --password hunter2 --secret-ref vault:bridges/slack/token " +
				"--api-key='api-flag-value' env:OPENAI_API_KEY",
			leaks: []string{
				"hunter2",
				"vault:bridges/slack/token",
				"api-flag-value",
				"env:OPENAI_API_KEY",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := String(tc.input)
			if tc.want != "" && got != tc.want {
				t.Fatal("String() did not match the expected redacted output")
			}
			for _, leak := range tc.leaks {
				if strings.Contains(got, leak) {
					t.Fatal("String() retained sensitive fixture material")
				}
			}
			if !strings.Contains(got, Marker) {
				t.Fatal("String() omitted the redaction marker")
			}
		})
	}
}

// Invariant: the candidate scan is only an optimization. For every input it must return what the
// owning expression returns over the whole text, or a secret could reach a transcript.
func TestAssignmentCandidateScanMatchesExpressions(t *testing.T) {
	t.Parallel()

	assertEqual := func(t *testing.T, input string) {
		t.Helper()
		want := assignmentPattern.ReplaceAllStringFunc(input, redactAssignment)
		if got := replaceAssignments(input); got != want {
			t.Fatalf("replaceAssignments(%q) = %q, want %q", input, got, want)
		}
		want = quotedAssignmentPattern.ReplaceAllStringFunc(input, redactQuotedAssignment)
		if got := replaceQuotedAssignments(input); got != want {
			t.Fatalf("replaceQuotedAssignments(%q) = %q, want %q", input, got, want)
		}
	}

	for _, tt := range []struct {
		name  string
		input string
	}{
		{name: "Should match the expressions for empty text", input: ""},
		{name: "Should match the expressions for a key without a separator", input: "token"},
		{name: "Should match the expressions for a separator without a value", input: "token="},
		{name: "Should match the expressions for a delimiter in place of the value", input: "token = ,value"},
		{name: "Should match the expressions for line breaks and tabs around the separator", input: "token\n:\tvalue"},
		{name: "Should match the expressions for a flag prefix", input: "--access-token=value"},
		{name: "Should match the expressions for a key that starts with punctuation", input: "._token=value"},
		{name: "Should match the expressions for a non-ASCII rune before the key", input: "\u00e9token=value"},
		{name: "Should match the expressions for a safe key before a sensitive key", input: "monkey: banana, api_key: value"},
		{name: "Should match the expressions for adjacent quoted values", input: "token=\"one two\"password='three four'"},
		{name: "Should match the expressions for an unterminated quoted value", input: "token=\"unterminated secret=value"},
		{name: "Should match the expressions for a separator inside the value", input: "token=a:password=b"},
		{name: "Should match the expressions for repeated separators", input: "token::=value"},
		{name: "Should match the expressions for a Kelvin sign in the key", input: "to\u212aen=value"},
		{name: "Should match the expressions for a long s in the key", input: "pa\u017f\u017fword=value token=other"},
		{name: "Should match the expressions for a JSON number before a JSON string", input: `{"token": 1, "password": "value"}`},
		{name: "Should match the expressions for escaped quotes and mixed quote styles", input: `{"token" : "a\\"b", 'client_secret': 'value'}`},
		{name: "Should match the expressions for an unterminated JSON string", input: `{"token": "unterminated, "secret": "value"}`},
		{name: "Should match the expressions for an empty JSON string", input: `"token":"","password":"value"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertEqual(t, tt.input)
		})
	}

	t.Run("Should match the expressions over generated assignments", func(t *testing.T) {
		t.Parallel()
		fragments := []string{
			"token", "api_key", "apikey", "SECRET", "password", "code", "verifier", "code-verifier",
			"key", "monkey", "secret_ref", "credential", "value", "x", "_", "-", ".", "--",
			":", "=", " ", "\n", "\t", "\v", "\"", "'", "\\", ",", ";", "{", "}", "\u00e9", "\u212a", "\xff", Marker,
		}
		random := rand.New(rand.NewPCG(1, 2))
		for range 20_000 {
			var input strings.Builder
			for range 1 + random.IntN(14) {
				input.WriteString(fragments[random.IntN(len(fragments))])
			}
			assertEqual(t, input.String())
		}
	})
}

func TestStringUsesDynamicSecretsAndRemainsIdempotent(t *testing.T) {
	t.Parallel()

	t.Run("Should report registered secret material until cleanup", func(t *testing.T) {
		t.Parallel()

		const secret = "registered-predicate-secret-7d1e"
		cleanup := RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)

		if !ContainsRegisteredSecret("org/model-" + secret) {
			t.Fatal("ContainsRegisteredSecret(value with secret) = false, want true")
		}
		if ContainsRegisteredSecret("org/model") {
			t.Fatal("ContainsRegisteredSecret(value without secret) = true, want false")
		}
		cleanup()
		if ContainsRegisteredSecret("org/model-" + secret) {
			t.Fatal("ContainsRegisteredSecret(after cleanup) = true, want false")
		}
	})

	t.Run("Should derive reversible encodings once per registered secret change", func(t *testing.T) {
		t.Parallel()

		const secret = "encoded-registry-secret-9c2f"
		registry := newDynamicSecretRegistry()
		registry.register(secret)
		encodings := registry.encodingsSnapshot()
		for _, want := range []string{
			base64.StdEncoding.EncodeToString([]byte(secret)),
			base64.RawURLEncoding.EncodeToString([]byte(secret)),
			strings.ToUpper(hex.EncodeToString([]byte(secret))),
		} {
			if !slices.Contains(encodings, want) {
				t.Fatalf("encodings = %q, missing %q", encodings, want)
			}
		}
		if again := registry.encodingsSnapshot(); &again[0] != &encodings[0] {
			t.Fatal("encodingsSnapshot rebuilt the encodings without a registry change")
		}
		registry.unregister(secret)
		if got := registry.encodingsSnapshot(); len(got) != 0 {
			t.Fatalf("encodings after unregister = %q, want none", got)
		}
	})

	t.Run("Should distinguish separate lifetimes of the same registered secret", func(t *testing.T) {
		t.Parallel()
		registry := newDynamicSecretRegistry()
		empty := registry.snapshot.Load().fingerprint
		registry.register("continuous-fixture")
		first := registry.snapshot.Load().fingerprint
		registry.register("continuous-fixture")
		registry.unregister("continuous-fixture")
		registry.register("temporary-fixture")
		registry.unregister("temporary-fixture")
		if got := registry.snapshot.Load().fingerprint; got != first {
			t.Fatal("an uninterrupted registration lost its fingerprint")
		}
		registry.unregister("continuous-fixture")
		registry.register("continuous-fixture")
		if got := registry.snapshot.Load().fingerprint; got == first {
			t.Fatal("a new registration reused the previous lifetime's fingerprint")
		}
		registry.unregister("continuous-fixture")
		if got := registry.snapshot.Load().fingerprint; got != empty {
			t.Fatal("the empty registry changed fingerprint")
		}
	})

	t.Run("Should distinguish token labels from credentials only in MCP metadata", func(t *testing.T) {
		t.Parallel()
		registry := newDynamicSecretRegistry()
		registry.register("role")
		view := registry.snapshot.Load()
		const prose = "element_token: AX action path"
		const input = prose + " token: role password=foo token=bar token: 'word' api_key: sample"
		const want = prose + " token: [REDACTED] password=[REDACTED] token=[REDACTED] token: '[REDACTED]' api_key: [REDACTED]"
		if got := view.MCPMetadataString(input); got != want || view.MCPMetadataString(got) != want {
			t.Fatalf("MCP metadata = %q, want %q", got, want)
		}
		for _, key := range []string{
			"auth_token", "access_token", "refresh_token", "claim_token", "api_token",
			"session_token", "secret_token", "github_token", "csrf_token",
		} {
			if got := view.MCPMetadataString(key + ": example"); got != key+": "+Marker {
				t.Fatalf("explicit credential assignment = %q", got)
			}
		}
		for _, assignment := range []string{
			"api_token: AbCdEfGhIjKlMnOpQrStUvWx", "session_token: abcdefghijklmnopq", "token: aBcDef",
			"token: aBcDef.", "token: abc.def.", "token: abcdefghijklmnopq.",
		} {
			key, _, _ := strings.Cut(assignment, ":")
			if got := view.MCPMetadataString(assignment); got != key+": "+Marker {
				t.Fatalf("opaque token assignment = %q", got)
			}
		}
		for _, label := range []string{"(token: name)", "element_token: AX.", "token: role.", "token: role?", "token: role!"} {
			if got := emptySecretSnapshot.MCPMetadataString(label); got != label {
				t.Fatalf("punctuated label = %q", got)
			}
		}
		if got := view.MCPMetadataString("token: role."); got != "token: "+Marker+"." {
			t.Fatal("punctuation exposed a registered word")
		}
		for path, want := range map[string]string{
			"/sk_live_customer_id":         "/" + Marker,
			"#/$defs/sk_test_campaign_key": "#/$defs/" + Marker,
			"/sk_customer_id/role":         "/sk_customer_id/" + Marker,
		} {
			if got := view.MCPMetadataString(path); got != want {
				t.Fatal("a pointer exposed a provider key or a registered segment")
			}
		}
		for _, nested := range []string{"token: password = hidden", "token: Basic dXNlcjpwYXNz"} {
			if got := view.MCPMetadataString(nested); got != Marker {
				t.Fatal("a label hid a second credential from the scanner")
			}
			raw, err := json.Marshal(nested)
			if err != nil {
				t.Fatal(err)
			}
			if rule, err := view.MCPMetadataRule(raw); err != nil || rule != "credential" {
				t.Fatalf("nested credential rule = %q, %v", rule, err)
			}
		}
		if got := view.ExactBinaryString(prose); got != "element_token: [REDACTED] action path" {
			t.Fatalf("strict redaction = %q", got)
		}
		for _, raw := range []string{
			`{"k":"role","k":"fine"}`, `{"r\u006fle":0}`, `["cm9sZQ=="]`, `["%72ole"]`,
		} {
			if rule, err := view.MCPMetadataRule([]byte(raw)); err != nil || rule != "registered_secret" {
				t.Fatalf("metadata scan %q = %q, %v", raw, rule, err)
			}
		}
	})

	t.Run("Should classify a private key only when the full block matches", func(t *testing.T) {
		t.Parallel()
		const header = "-----BEGIN PRIVATE KEY-----"
		const token = "ghp_0123456789sample"
		for _, prefix := range []string{"", header + " "} {
			raw, err := json.Marshal(prefix + token)
			if err != nil {
				t.Fatal(err)
			}
			if rule, err := emptySecretSnapshot.MCPMetadataRule(raw); err != nil || rule != "provider_token" {
				t.Fatalf("provider rule = %q, %v", rule, err)
			}
			if got := emptySecretSnapshot.MCPMetadataString(prefix + token); got != prefix+Marker {
				t.Fatal("the provider mask changed the public header")
			}
		}
	})

	t.Run("Should mask overlapping registered and provider credentials in MCP metadata", func(t *testing.T) {
		t.Parallel()
		const sendGrid = "SG.abcdefghijklm.nopqrstuvwxyz"
		const dotted = "sk-1234567890sample.privatepart"
		const jwe = "eyJhbGciOiJkaXIifQ..iv.ciphertext.tag"
		registry := newDynamicSecretRegistry()
		for _, secret := range []string{sendGrid, dotted, jwe, "partialfixture", "hf_transformers"} {
			registry.register(secret)
		}
		view := registry.snapshot.Load()
		for _, value := range []string{sendGrid, dotted, jwe, "ghp_partialfixture0123456", "hf_transformers"} {
			got := view.MCPMetadataString("use " + value + " now")
			if got != "use "+Marker+" now" && got != Marker {
				t.Fatal("an overlapping match exposed part of a credential")
			}
			if rule, err := view.MCPMetadataRule(
				[]byte(`{"note":"` + value + `"}`),
			); err != nil ||
				rule != "registered_secret" {
				t.Fatalf("overlap rule = %q, %v", rule, err)
			}
		}
		for _, value := range []string{
			sendGrid, jwe, "hf_abc1234567", "exa_abcDefghijk", "fal_abcdefghijklmnopq",
			"sk_live_customer_id", "sk_test_campaign_key", "sk_abcdefghijklm",
		} {
			if emptySecretSnapshot.MCPMetadataString(value) != Marker {
				t.Fatal("an unregistered provider credential was only partly masked")
			}
		}
	})

	t.Run("Should inspect every decoded string in descriptor metadata", func(t *testing.T) {
		t.Parallel()
		registry := newDynamicSecretRegistry()
		registry.register("private-value")
		registry.register("replacement-\uFFFD")
		view := registry.snapshot.Load()
		for _, tc := range []struct {
			raw             string
			unsafe, invalid bool
		}{
			{`{"k":"private-value","k":"fine"}`, true, false},
			{`{"priva\u0074e-value":0}`, true, false},
			{`["replacement-\ud800"]`, true, false},
			{"[\"replacement-\xff\"]", true, false},
			{`{"k":1e999,"k":[null,false,"fine"]}`, false, false},
			{`{"k":]}`, false, true},
		} {
			unsafe, err := view.NeedsBinaryJSONRedaction([]byte(tc.raw))
			if unsafe != tc.unsafe || (err != nil) != tc.invalid {
				t.Errorf("scan %q = %v, %v", tc.raw, unsafe, err)
			}
		}
	})

	// Invariant: after a read races a registration, keep only values safe under the
	// snapshot current at the end of validation. Owner and canonical suite: dynamic redaction.
	for _, scenario := range []struct {
		name       string
		churn      bool
		want       []int
		lockStates []bool
	}{
		{"Should validate a single registration without holding the registry lock", false, []int{0, 2}, []bool{false}},
		{"Should retain only safe metadata when registrations change during validation", true, []int{0}, []bool{false, true}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			const firstSecret = "round-six-secret-first"
			const laterSecret = "round-six-secret-later"
			registry := newDynamicSecretRegistry()
			beforeRead := registry.snapshot.Load()
			views := [][]byte{
				[]byte(`{"description":"safe tool"}`),
				fmt.Appendf(nil, `{"description":%q}`, firstSecret),
				fmt.Appendf(nil, `{"description":%q}`, laterSecret),
			}
			registry.register(firstSecret)
			if beforeRead.fingerprint == registry.snapshot.Load().fingerprint {
				t.Fatal("the registration during the read did not change the fingerprint")
			}

			var kept []int
			var lockStates []bool
			registry.withCurrentSnapshot(func(snapshot *SecretSnapshot) {
				unlocked := registry.mu.TryLock()
				if unlocked {
					registry.mu.Unlock()
				}
				lockStates = append(lockStates, !unlocked)
				kept = kept[:0]
				for i, view := range views {
					unsafe, err := snapshot.NeedsBinaryJSONRedaction(view)
					if err != nil {
						t.Fatal(err)
					}
					if !unsafe {
						kept = append(kept, i)
					}
				}
				if scenario.churn && len(lockStates) == 1 {
					if !unlocked {
						t.Fatal("the first scan blocked registrations")
					}
					registered := make(chan struct{})
					go func() {
						registry.register(laterSecret)
						close(registered)
					}()
					<-registered
				}
			})
			if !slices.Equal(lockStates, scenario.lockStates) || !slices.Equal(kept, scenario.want) {
				t.Fatalf("locked scans = %v and kept views = %v, want %v and %v",
					lockStates, kept, scenario.lockStates, scenario.want)
			}
		})
	}

	t.Run("Should redact registered dynamic secrets until cleanup", func(t *testing.T) {
		secret := "runtime-secret-material-123456"
		cleanup := RegisterDynamicSecret(secret)
		t.Cleanup(cleanup)

		got := String("provider leaked " + secret)
		if strings.Contains(got, secret) {
			t.Fatalf("String(dynamic) = %q leaked registered secret", got)
		}
		if twice := String(got); twice != got {
			t.Fatalf("String(String(value)) = %q, want idempotent %q", twice, got)
		}
	})

	t.Run("Should retain a short required secret until every registration is released", func(t *testing.T) {
		t.Parallel()

		const secret = "ACT"
		firstCleanup := RegisterRequiredSecret(secret)
		secondCleanup := RegisterRequiredSecret(secret)
		t.Cleanup(firstCleanup)
		t.Cleanup(secondCleanup)

		got := String("opaque " + secret)
		if want := "opaque " + Marker; got != want {
			t.Fatalf("String(required secret) = %q, want %q", got, want)
		}
		if twice := String(got); twice != got {
			t.Fatalf("String(String(required secret)) = %q, want idempotent %q", twice, got)
		}

		firstCleanup()
		firstCleanup()
		if got, want := String("opaque "+secret), "opaque "+Marker; got != want {
			t.Fatalf("String(after first required cleanup) = %q, want %q", got, want)
		}

		secondCleanup()
		secondCleanup()
		if got, want := String("opaque "+secret), "opaque "+secret; got != want {
			t.Fatalf("String(after final required cleanup) = %q, want %q", got, want)
		}
	})

	t.Run("Should ignore a blank required secret", func(t *testing.T) {
		t.Parallel()

		cleanup := RegisterRequiredSecret(" \t ")
		cleanup()
		cleanup()
		if got, want := String("visible"), "visible"; got != want {
			t.Fatalf("String(after blank required registration) = %q, want %q", got, want)
		}
	})

	t.Run("Should redact a required secret that contains the canonical marker", func(t *testing.T) {
		t.Parallel()

		secret := "prefix-" + Marker + "-suffix"
		cleanup := RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)

		got := String("opaque " + secret)
		if want := "opaque " + Marker; got != want {
			t.Fatalf("String(marker-bearing secret) = %q, want %q", got, want)
		}
		if twice := String(got); twice != got {
			t.Fatalf("String(String(marker-bearing secret)) = %q, want idempotent %q", twice, got)
		}
	})

	t.Run("Should expose the shared sensitive key classifier", func(t *testing.T) {
		t.Parallel()

		for _, key := range []string{
			"api-key",
			"apiKey",
			"mcp_auth_token",
			"accessToken",
			"authorization_code",
			"codeVerifier",
			"PKCE",
			"pkce_verifier",
			"Bearer",
			"client_secret_ref",
			"secretRef",
			"privateKey",
			"workspace_secret",
			"passwd",
			"key_passphrase",
			"aws-access-key",
			"Set-Cookie",
			"session_cookie",
		} {
			if !IsSensitiveKey(key) {
				t.Fatalf("IsSensitiveKey(%q) = false, want true", key)
			}
		}
		for _, key := range []string{
			"token_present", "tokenPresent", "maxInputTokens", "maxOutputTokens",
			"pass_count", "accessed_keys", "cookie_count", "cookie_import_enabled", "cookies",
		} {
			if IsSensitiveKey(key) {
				t.Fatalf("IsSensitiveKey(%q) = true, want public diagnostic key", key)
			}
		}
	})

	t.Run("Should own task claim detection and claim-only redaction", func(t *testing.T) {
		t.Parallel()

		if !ContainsRawClaimToken("prefix COMPOZY_CLAIM_secret-value suffix") {
			t.Fatal("ContainsRawClaimToken() = false, want true")
		}
		if ContainsRawClaimToken("field name compozy_claim_token") {
			t.Fatal("ContainsRawClaimToken(placeholder) = true, want false")
		}
		if got, want := ClaimTokens("COMPOZY_CLAIM_secret-value api_key=visible"),
			"compozy_claim_[REDACTED] api_key=visible"; got != want {
			t.Fatalf("ClaimTokens() = %q, want %q", got, want)
		}
	})

	t.Run("Should redact claim tokens without relying on word boundaries", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name  string
			input string
			leak  string
			want  string
		}{
			{
				name:  "Should redact a token immediately preceded by a word character",
				input: "xcompozy_claim_prefixed-secret",
				leak:  "compozy_claim_prefixed-secret",
				want:  "xcompozy_claim_[REDACTED]",
			},
			{
				name:  "Should redact a URL-safe token ending in a hyphen",
				input: "compozy_claim_trailing- suffix",
				leak:  "compozy_claim_trailing-",
				want:  "compozy_claim_[REDACTED] suffix",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if !ContainsRawClaimToken(tc.input) {
					t.Fatalf("ContainsRawClaimToken(%q) = false, want true", tc.input)
				}
				if got := ClaimTokens(tc.input); got != tc.want {
					t.Fatalf("ClaimTokens(%q) = %q, want %q", tc.input, got, tc.want)
				} else if strings.Contains(got, tc.leak) {
					t.Fatalf("ClaimTokens(%q) = %q, leaked %q", tc.input, got, tc.leak)
				}
			})
		}
	})
}

func TestClaimTokensJSON(t *testing.T) {
	t.Parallel()

	t.Run("Should remove raw claim token fields and values while preserving safe JSON", func(t *testing.T) {
		t.Parallel()

		const rawToken = "compozy_claim_json-secret"
		const largeInteger = "9007199254740993123456789"
		redacted := ClaimTokensJSON(json.RawMessage(
			`{"count":` + largeInteger + `,"claim_TOKEN":"` + rawToken + `",` +
				`"note":"provider returned ` + rawToken + `","nested":{"proof":"` + rawToken + `"},` +
				`"compozy_claim_json-key":"discarded"}`,
		))
		if strings.Contains(string(redacted), rawToken) {
			t.Fatalf("ClaimTokensJSON() = %s, leaked raw bearer", redacted)
		}
		if !json.Valid(redacted) {
			t.Fatalf("ClaimTokensJSON() = %s, want valid JSON", redacted)
		}
		if !strings.Contains(string(redacted), `"count":`+largeInteger) {
			t.Fatalf("ClaimTokensJSON() = %s, want exact number %s", redacted, largeInteger)
		}
		if strings.Contains(string(redacted), `"claim_TOKEN"`) {
			t.Fatalf("ClaimTokensJSON() = %s, want claim_token field removed", redacted)
		}
	})

	t.Run("Should encode malformed input as a redacted JSON string", func(t *testing.T) {
		t.Parallel()

		const rawToken = "compozy_claim_malformed-json-secret"
		redacted := ClaimTokensJSON(json.RawMessage(`{"note":"` + rawToken + `"`))
		if strings.Contains(string(redacted), rawToken) {
			t.Fatalf("ClaimTokensJSON() = %s, leaked raw bearer", redacted)
		}
		if !json.Valid(redacted) {
			t.Fatalf("ClaimTokensJSON() = %s, want valid JSON", redacted)
		}
	})
}

func TestEngineRedactsSeededProviderPrefixes(t *testing.T) {
	t.Parallel()

	engine := New(Options{})
	for _, secret := range seededProviderSecretsForTest() {
		t.Run("Should redact "+secret.name+" in text and named JSON content", func(t *testing.T) {
			t.Parallel()

			text := "credential=" + secret.value
			redactedText := engine.RedactString(text)
			assertRedactionRemovedValue(t, redactedText, secret.value)
			if emptySecretSnapshot.MCPMetadataString(secret.value) != Marker {
				t.Fatalf("MCP metadata retained a %s credential", secret.name)
			}

			raw, err := json.Marshal(map[string]string{
				redactionMessageFieldKey:   text,
				redactionSessionIDFieldKey: "session-visible",
			})
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			redactedJSON := engine.RedactJSON(raw, []string{redactionMessageFieldKey})
			assertRedactionRemovedValue(t, string(redactedJSON), secret.value)
		})
	}
}

// Invariant: each provider format is hidden by its own shape. The values repeat two characters, so the
// entropy rule cannot hide them, and each near miss stays readable.
func TestEngineRedactsProviderFormats(t *testing.T) {
	t.Parallel()

	engine := New(Options{})
	pair := func(count int) string { return strings.Repeat("a1", count) }
	upperPair := func(count int) string { return strings.Repeat("A1", count) }
	for _, tc := range []struct {
		name     string
		secret   string
		nearMiss string
	}{
		{name: "AWS temporary key", secret: "ASIA" + upperPair(8), nearMiss: "ASIA" + upperPair(4)},
		{name: "GitLab token", secret: "glpat-" + pair(10), nearMiss: "glpat-short"},
		{name: "GitLab routable token", secret: "glpat-" + pair(10) + ".01." + pair(4), nearMiss: "glpat-01.v2"},
		{name: "Linear key", secret: "lin_api_" + pair(10), nearMiss: "lin_api_version"},
		{name: "Stripe webhook secret", secret: "whsec_" + pair(10), nearMiss: "whsec_test"},
		{name: "Docker token", secret: "dckr_pat_" + pair(10), nearMiss: "dckr_pat_name"},
		{name: "Shopify token", secret: "shpat_" + pair(16), nearMiss: "shpat_" + pair(8)},
		{name: "Tailscale key", secret: "tskey-auth-" + pair(8), nearMiss: "tskey-auth-docs"},
		{
			name:     "Slack webhook",
			secret:   "hooks.slack.com/services/T0/B0/" + pair(8),
			nearMiss: "hooks.slack.com/services",
		},
		{name: "Telegram bot token", secret: "123456789:AA" + pair(17), nearMiss: "123456789:AAA"},
		{name: "Telegram request path", secret: "bot123456789:AA" + pair(17), nearMiss: "bot123456789:AAA"},
		{
			name:     "private key block",
			secret:   "-----BEGIN RSA PRIVATE KEY-----\n" + pair(8) + "\n-----END RSA PRIVATE KEY-----",
			nearMiss: "-----BEGIN RSA PRIVATE KEY-----",
		},
		{
			name:     "private key block in JSON text",
			secret:   `-----BEGIN PRIVATE KEY-----\n` + pair(8) + `\n-----END PRIVATE KEY-----`,
			nearMiss: "-----BEGIN PUBLIC KEY-----" + pair(8) + "-----END PUBLIC KEY-----",
		},
	} {
		t.Run("Should redact a "+tc.name, func(t *testing.T) {
			t.Parallel()
			if got, want := engine.RedactString("use "+tc.secret+" now"), "use "+Marker+" now"; got != want {
				t.Fatalf("RedactString() = %q, want %q", got, want)
			}
			if got := emptySecretSnapshot.MCPMetadataString("use " + tc.secret + " now"); got != "use "+Marker+" now" {
				t.Fatalf("MCP metadata retained a %s", tc.name)
			}
			if text := "use " + tc.nearMiss + " now"; engine.RedactString(text) != text {
				t.Fatalf("RedactString(%q) = %q, want it unchanged", text, engine.RedactString(text))
			}
		})
	}

	t.Run("Should redact a password under each of its names", func(t *testing.T) {
		t.Parallel()
		got := engine.RedactString("passwd=first ssh_passphrase: second --db-passwd third passport=visible")
		want := "passwd=" + Marker + " ssh_passphrase: " + Marker + " --db-passwd " + Marker + " passport=visible"
		if got != want {
			t.Fatalf("RedactString() = %q, want %q", got, want)
		}
	})
}

// Invariant: one classifier decides which environment variable names carry a credential.
func TestSecretNames(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"GITHUB_TOKEN": true, "SSH_PASSPHRASE": true, "GITLAB_PAT": true, "MYSQL_PWD": true, "SIGNING_KEY": true,
		"PWD": false, "OLDPWD": false, "PATH": false, "KEYBOARD_LAYOUT": false, "PATTERN": false, "": false,
	} {
		if got := IsSecretName(name); got != want {
			t.Errorf("IsSecretName(%q) = %t, want %t", name, got, want)
		}
	}
	for name, want := range map[string]bool{
		"COMPOZY_VAULT_KEY": true, "compozy_vault_key": true, "COMPOZY_INTERNAL_ACCOUNT_TOKEN": true,
		"COMPOZY_HOME": false, "OPENAI_API_KEY": false, "": false,
	} {
		if got := IsInternalName(name); got != want {
			t.Errorf("IsInternalName(%q) = %t, want %t", name, got, want)
		}
	}
}

func TestEngineComposesExactAndHeuristicRedaction(t *testing.T) {
	t.Parallel()

	t.Run("Should redact registered secrets from bytes and reversible JSON binary envelopes", func(t *testing.T) {
		t.Parallel()

		const secret = "b3?"
		cleanup := RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)

		binary := []byte("prefix " + secret + " suffix")
		redactedBytes := ExactBytes(binary)
		if bytes.Contains(redactedBytes, []byte(secret)) {
			t.Fatalf("ExactBytes() = %q, leaked registered secret", redactedBytes)
		}
		if !bytes.Contains(redactedBytes, []byte(Marker)) {
			t.Fatalf("ExactBytes() = %q, want redaction marker", redactedBytes)
		}
		if !bytes.Contains(binary, []byte(secret)) {
			t.Fatalf("ExactBytes() mutated input = %q", binary)
		}
		encodedText := strings.Join([]string{
			"prefix",
			base64.StdEncoding.EncodeToString([]byte(secret)),
			strings.ToUpper(hex.EncodeToString([]byte(secret))),
			"credential=b3%3f",
			"data:text/plain,b3%3F",
			"credential=b3%3F trailing=%",
			"suffix",
		}, " ")
		redactedText := ExactBinaryString(encodedText)
		for _, leaked := range []string{
			base64.StdEncoding.EncodeToString([]byte(secret)),
			strings.ToUpper(hex.EncodeToString([]byte(secret))),
			"b3%3f",
			"b3%3F",
		} {
			if strings.Contains(redactedText, leaked) {
				t.Fatalf("ExactBinaryString() = %q, retained reversible secret %q", redactedText, leaked)
			}
		}
		if !strings.Contains(redactedText, Marker) {
			t.Fatalf("ExactBinaryString() = %q, want redaction marker", redactedText)
		}

		raw, err := json.Marshal(map[string]string{
			"base64":                      base64.StdEncoding.EncodeToString(binary),
			"embedded_data":               "prefix data:text/plain,b3%3F suffix",
			"percent_encoded":             "credential=b3%3f",
			"percent_with_invalid_suffix": "credential=b3%3F trailing=%",
			"data_uri": "data:application/octet-stream;base64," +
				base64.StdEncoding.EncodeToString(binary),
			"hex":                  hex.EncodeToString(binary),
			"safe":                 base64.StdEncoding.EncodeToString([]byte("unrelated bytes")),
			"safe_percent":         "progress=100%25 complete",
			"safe_invalid_percent": "progress=100% complete",
		})
		if err != nil {
			t.Fatalf("json.Marshal(binary envelope) error = %v", err)
		}
		got, err := ExactBinaryJSON(raw)
		if err != nil {
			t.Fatalf("ExactBinaryJSON() error = %v", err)
		}
		for _, leaked := range []string{
			base64.StdEncoding.EncodeToString(binary),
			hex.EncodeToString(binary),
		} {
			if strings.Contains(string(got), leaked) {
				t.Fatalf("ExactBinaryJSON() = %s, retained reversible secret envelope %q", got, leaked)
			}
		}
		if safe := base64.StdEncoding.EncodeToString([]byte("unrelated bytes")); !strings.Contains(string(got), safe) {
			t.Fatalf("ExactBinaryJSON() = %s, want unrelated binary envelope %q", got, safe)
		}
		if !strings.Contains(string(got), "progress=100%25 complete") {
			t.Fatalf("ExactBinaryJSON() = %s, want unrelated percent encoding preserved", got)
		}
		if !strings.Contains(string(got), "progress=100% complete") {
			t.Fatalf("ExactBinaryJSON() = %s, want unrelated invalid percent text preserved", got)
		}
		if twice, exactErr := ExactBinaryJSON(got); exactErr != nil || !bytes.Equal(twice, got) {
			t.Fatalf("ExactBinaryJSON(ExactBinaryJSON(value)) = %s, %v; want idempotent %s", twice, exactErr, got)
		}
		for name, encodedKey := range map[string]string{
			"base64":            base64.StdEncoding.EncodeToString([]byte(secret)),
			"data URI":          "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString([]byte(secret)),
			"embedded data URI": "prefix data:text/plain,b3%3F suffix",
			"hex":               hex.EncodeToString([]byte(secret)),
			"percent encoded":   "credential=b3%3f",
		} {
			keyEnvelope, marshalErr := json.Marshal(map[string]string{encodedKey: "visible"})
			if marshalErr != nil {
				t.Fatalf("json.Marshal(%s key) error = %v", name, marshalErr)
			}
			redactedKey, redactErr := ExactBinaryJSON(keyEnvelope)
			if redactErr != nil {
				t.Fatalf("ExactBinaryJSON(%s key) error = %v", name, redactErr)
			}
			if strings.Contains(string(redactedKey), encodedKey) {
				t.Fatalf("ExactBinaryJSON(%s key) = %s, retained reversible secret key", name, redactedKey)
			}
		}

		collision, err := json.Marshal(map[string]bool{
			base64.StdEncoding.EncodeToString([]byte(secret)): true,
			Marker: false,
		})
		if err != nil {
			t.Fatalf("json.Marshal(binary key collision) error = %v", err)
		}
		_, err = ExactBinaryJSON(collision)
		if !errors.Is(err, errExactJSONKeyCollision) {
			t.Fatalf("ExactBinaryJSON(binary key collision) error = %v, want collision failure", err)
		}
		percentCollision, err := json.Marshal(map[string]bool{
			"credential=b3%3F": true,
			Marker:             false,
		})
		if err != nil {
			t.Fatalf("json.Marshal(percent key collision) error = %v", err)
		}
		_, err = ExactBinaryJSON(percentCollision)
		if !errors.Is(err, errExactJSONKeyCollision) {
			t.Fatalf("ExactBinaryJSON(percent key collision) error = %v, want collision failure", err)
		}

		const encodedMarker = "%5BREDACTED%5D"
		if idempotentMarker := ExactBinaryString(encodedMarker); idempotentMarker != encodedMarker {
			t.Fatalf("ExactBinaryString(encoded marker) = %q, want byte-identical %q", idempotentMarker, encodedMarker)
		}

		cleanup()
		const markerEncodingSecret = "W1J"
		markerCleanup := RegisterRequiredSecret(markerEncodingSecret)
		t.Cleanup(markerCleanup)
		redactedBinary := ExactBytes([]byte(markerEncodingSecret))
		encodedRedactedBinary, err := json.Marshal(redactedBinary)
		if err != nil {
			t.Fatalf("json.Marshal(redacted binary) error = %v", err)
		}
		idempotent, err := ExactBinaryJSON(encodedRedactedBinary)
		if err != nil {
			t.Fatalf("ExactBinaryJSON(redacted binary) error = %v", err)
		}
		if !bytes.Equal(idempotent, encodedRedactedBinary) {
			t.Fatalf("ExactBinaryJSON(redacted binary) = %s, want byte-identical %s", idempotent, encodedRedactedBinary)
		}
	})

	t.Run("Should redact registered secrets from exact JSON keys and values only", func(t *testing.T) {
		t.Parallel()

		const secret = "j4?"
		const highEntropyValue = "Q7mV2pL9xR4nK8sT6wY3cF5hJ1dB0zAq"
		cleanup := RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)

		raw := json.RawMessage(
			`{"j4?":"prefix j4?","entropy":"` + highEntropyValue + `","number":9007199254740993}`,
		)
		got, err := ExactJSON(raw)
		if err != nil {
			t.Fatalf("ExactJSON() error = %v", err)
		}
		if strings.Contains(string(got), secret) {
			t.Fatalf("ExactJSON() = %s, leaked registered secret", got)
		}
		for _, preserved := range []string{highEntropyValue, "9007199254740993"} {
			if !strings.Contains(string(got), preserved) {
				t.Fatalf("ExactJSON() = %s, want preserved %q", got, preserved)
			}
		}
		if twice, exactErr := ExactJSON(got); exactErr != nil || !bytes.Equal(twice, got) {
			t.Fatalf("ExactJSON(ExactJSON(value)) = %s, %v; want idempotent %s", twice, exactErr, got)
		}

		shadowed := json.RawMessage(`{"value":"j4?","value":"visible"}`)
		shadowedResult, err := ExactJSON(shadowed)
		if err != nil {
			t.Fatalf("ExactJSON(shadowed key) error = %v", err)
		}
		if strings.Contains(string(shadowedResult), secret) {
			t.Fatalf("ExactJSON(shadowed key) = %s, leaked overwritten secret", shadowedResult)
		}
	})

	t.Run("Should reject exact JSON key collisions after redaction", func(t *testing.T) {
		t.Parallel()

		const secret = "k5!"
		cleanup := RegisterRequiredSecret(secret)
		t.Cleanup(cleanup)

		_, err := ExactJSON(json.RawMessage(`{"k5!":true,"[REDACTED]":false}`))
		if !errors.Is(err, errExactJSONKeyCollision) {
			t.Fatalf("ExactJSON() error = %v, want key-collision failure", err)
		}
	})

	t.Run("Should preserve exact claim token protection", func(t *testing.T) {
		t.Parallel()

		got := New(Options{}).RedactString("claim=compozy_claim_super-secret-lease")
		assertRedactionRemovedValue(t, got, "compozy_claim_super-secret-lease")
	})

	t.Run("Should redact a generic high entropy token", func(t *testing.T) {
		t.Parallel()

		secret := "Q7mV2pL9xR4nK8sT6wY3cF5hJ1dB0zAq"
		got := New(Options{}).RedactString("opaque " + secret)
		assertRedactionRemovedValue(t, got, secret)
	})

	t.Run("Should leave non-secret code-heavy content byte identical", func(t *testing.T) {
		t.Parallel()

		fixture := strings.Join([]string{
			`func correlate(sessionID, runID string) string {`,
			`  claimTokenHash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"`,
			`  requestID := "550e8400-e29b-41d4-a716-446655440000"`,
			`  return sessionID + ":" + runID + ":" + requestID + ":" + claimTokenHash`,
			`}`,
		}, "\n")
		if got := New(Options{}).RedactString(fixture); got != fixture {
			t.Fatalf("RedactString(code fixture) = %q, want byte-identical %q", got, fixture)
		}
	})

	t.Run("Should leave filesystem paths byte identical", func(t *testing.T) {
		t.Parallel()

		for _, path := range []string{
			"/private/var/tmp/TestExecuteContextLocalDatabaseMigrationErrorsJ20270725/001/compozy.db",
			`C:\Users\runner\AppData\Local\TestExecuteContextLocalDatabaseMigrationErrorsJ20270725\compozy.db`,
		} {
			if got := New(Options{}).RedactString(path); got != path {
				t.Fatalf("RedactString(path) = %q, want byte-identical %q", got, path)
			}
		}
	})

	t.Run("Should leave whitespace-only streaming chunks byte identical", func(t *testing.T) {
		t.Parallel()

		for _, chunk := range []string{" ", "\n", "\n\n", "\t\r\n"} {
			if got := New(Options{}).RedactString(chunk); got != chunk {
				t.Fatalf("RedactString(%q) = %q, want byte-identical chunk", chunk, got)
			}
		}
	})
}

func TestEngineRedactJSONPreservesStructuredEnvelope(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "Should preserve credential requirements while redacting nested secrets",
			raw: `{"credential_requirements":[{"provider":"openai","slot":"api_key",` +
				`"missing":true,"api_key":"nested-secret"}]}`,
			want: `{"credential_requirements":[{"provider":"openai","slot":"api_key",` +
				`"missing":true,"api_key":"[REDACTED]"}]}`,
		},
		{
			name: "Should redact a numeric value under a sensitive key and keep other numbers",
			raw:  `{"password":123456,"pins":{"client_secret":[42]},"max_output_tokens":4096,"count":7}`,
			want: `{"password":"[REDACTED]","pins":{"client_secret":["[REDACTED]"]},"max_output_tokens":4096,"count":7}`,
		},
		{
			name: "Should preserve the public credential requirements discovery schema",
			raw: `{"output_schema":{"properties":{"credential_requirements":{"type":"array",` +
				`"items":{"type":"object","required":["provider","slot","missing"],` +
				`"properties":{"provider":{"type":"string"},"slot":{"type":"string"},` +
				`"missing":{"type":"boolean"}},"additionalProperties":false}}}}}`,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			want := testCase.want
			if want == "" {
				want = testCase.raw
			}
			redacted := New(Options{}).RedactJSON(json.RawMessage(testCase.raw), []string{""})
			var gotValue, wantValue any
			if err := json.Unmarshal(redacted, &gotValue); err != nil {
				t.Fatalf("json.Unmarshal(redacted) error = %v", err)
			}
			if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
				t.Fatalf("json.Unmarshal(want) error = %v", err)
			}
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Fatalf("RedactJSON() = %s, want %s", redacted, want)
			}
		})
	}

	t.Run("Should preserve protected structured envelope fields", func(t *testing.T) {
		t.Parallel()

		secret := "Q7mV2pL9xR4nK8sT6wY3cF5hJ1dB0zAq"
		wantEnvelope := map[string]string{
			"claim_token_hash":         "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"cursor":                   "eyJ2IjoyLCJraW5kIjoiYnVuZGxlIiwib2Zmc2V0IjowfQ",
			redactionSessionIDFieldKey: "550e8400-e29b-41d4-a716-446655440000",
			"run_id":                   "62f82910-18ca-4f2e-aa4a-54dcde9fe761",
			"fingerprint":              "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			"idempotency_key":          "idem_550e8400e29b41d4a716446655440000",
			"next_cursor":              "eyJ2IjoyLCJraW5kIjoiYnVuZGxlIiwib2Zmc2V0IjoxfQ",
		}
		payload := map[string]string{redactionMessageFieldKey: "leaked " + secret}
		maps.Copy(payload, wantEnvelope)
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}

		redacted := New(Options{}).RedactJSON(raw, []string{redactionMessageFieldKey})
		var got map[string]string
		if err := json.Unmarshal(redacted, &got); err != nil {
			t.Fatalf("json.Unmarshal() error = %v payload=%s", err, redacted)
		}
		assertRedactionRemovedValue(t, got[redactionMessageFieldKey], secret)
		for key, want := range wantEnvelope {
			if got[key] != want {
				t.Fatalf("RedactJSON()[%q] = %q, want intact %q", key, got[key], want)
			}
		}
	})
}

func TestEngineRedactJSONText(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should redact sensitive numbers and strings while preserving ordinary numbers and booleans",
		func(t *testing.T) {
			t.Parallel()
			const raw = `{"count":12345678,"password":12345678,` +
				`"credentials":{"enabled":true,"history":[12345678,null],"label":"private"}}`
			const want = `{"count":12345678,"credentials":{"enabled":true,` +
				`"history":["[REDACTED]",null],"label":"[REDACTED]"},"password":"[REDACTED]"}`
			got, ok := New(Options{}).RedactJSONText(raw, nil, RegisteredSecretSnapshot(), nil, nil)
			if !ok || got != want {
				t.Fatalf("RedactJSONText() = %s, %t, want %s, true", got, ok, want)
			}
		},
	)
}

func TestEngineRedactionRecursesIntoProtectedCompositeEnvelopes(t *testing.T) {
	t.Parallel()

	secret := "compozy_claim_nested-envelope-secret"
	engine := New(Options{})

	t.Run("Should redact sensitive JSON children under a protected envelope key", func(t *testing.T) {
		t.Parallel()

		raw := json.RawMessage(`{"session_id":{"claim_token":"` + secret + `","request_id":"req-1"}}`)
		redacted := engine.RedactJSON(raw, nil)
		var got map[string]map[string]string
		if err := json.Unmarshal(redacted, &got); err != nil {
			t.Fatalf("json.Unmarshal() error = %v payload=%s", err, redacted)
		}
		if got[redactionSessionIDFieldKey]["claim_token"] != Marker {
			t.Fatalf("claim_token = %q, want %q", got[redactionSessionIDFieldKey]["claim_token"], Marker)
		}
		if got[redactionSessionIDFieldKey]["request_id"] != "req-1" {
			t.Fatalf("request_id = %q, want req-1", got[redactionSessionIDFieldKey]["request_id"])
		}
	})

	t.Run("Should mask short assignments in log fields", func(t *testing.T) {
		t.Parallel()
		attr := engine.RedactLogAttr(slog.String("content", "token: value password=foo"))
		if got := attr.Value.String(); got != "token: [REDACTED] password=[REDACTED]" {
			t.Fatalf("log content = %q", got)
		}
	})

	t.Run("Should recognize only immutable protected strings in a log binding", func(t *testing.T) {
		t.Parallel()
		id := slog.String(" SESSION_ID ", secret)
		if !OnlyProtectedLogStrings([]slog.Attr{id, slog.String("cursor", "page")}) {
			t.Fatal("normalized envelope strings should be protected")
		}
		for _, other := range []slog.Attr{
			slog.String("path", secret),
			slog.String("content", secret),
			slog.Group("task_id", slog.String("claim_token", secret)),
			slog.Any("run_id", []byte(secret)),
		} {
			if OnlyProtectedLogStrings([]slog.Attr{id, other}) {
				t.Fatalf("accepted a mixed binding containing %s (%s)", other.Key, other.Value.Kind())
			}
		}
	})

	t.Run("Should redact sensitive log group children under a protected envelope key", func(t *testing.T) {
		t.Parallel()

		attrs := engine.RedactLogAttrs([]slog.Attr{slog.Group(
			redactionSessionIDFieldKey,
			slog.String("claim_token", secret),
			slog.String("request_id", "req-1"),
		)})
		group := attrs[0].Value.Group()
		if group[0].Value.String() != Marker {
			t.Fatalf("claim_token = %q, want %q", group[0].Value.String(), Marker)
		}
		if group[1].Value.String() != "req-1" {
			t.Fatalf("request_id = %q, want req-1", group[1].Value.String())
		}
	})
}

func TestProcessEnabledSnapshot(t *testing.T) {
	t.Run("Should freeze the process heuristic setting at boot", testProcessEnabledSnapshot)
}

func testProcessEnabledSnapshot(t *testing.T) {
	if os.Getenv(redactionSnapshotHelperEnv) == "1" {
		SnapshotEnabled(false)
		if Enabled() {
			t.Fatal("Enabled() = true after disabled boot snapshot")
		}
		SnapshotEnabled(true)
		if Enabled() {
			t.Fatal("Enabled() = true after runtime re-snapshot, want immutable false")
		}
		providerSecret := "AIza1234567890abcdefghijklmnopqrstuvwxyzABCD"
		if got := String(providerSecret); got != providerSecret {
			t.Fatalf("String(provider secret) = %q, want heuristic disabled", got)
		}
		claimSecret := "compozy_claim_runtime-snapshot-secret"
		assertRedactionRemovedValue(t, String(claimSecret), claimSecret)
		return
	}

	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessEnabledSnapshot$")
	cmd.Env = append(os.Environ(), redactionSnapshotHelperEnv+"=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("redaction snapshot helper error = %v output=%s", err, output)
	}
}

func BenchmarkEngineRedactString(b *testing.B) {
	engine := New(Options{})
	chunk := strings.Repeat("0123456789abcdef", 4096)
	for _, tc := range []struct {
		name    string
		payload string
	}{
		{
			name:    "provider message",
			payload: "assistant output with sk-ant-api03-abcdefghijklmnopqrstuv and visible context",
		},
		{name: "streaming text", payload: chunk},
		{name: "streaming envelope", payload: `{"type":"agent_message","text":"` + chunk + `"}`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(tc.payload)))
			b.ReportAllocs()
			for b.Loop() {
				engine.RedactString(tc.payload)
			}
		})
	}
}

func BenchmarkStringLargeToolOutput(b *testing.B) {
	// Source code names keys and tokens often, and it assigns them rarely.
	line := "func (r *registry) tokenFor(key string) (value string, ok bool) { return r.lookup(key) }\n"
	output := strings.Repeat(line, 2_000) + "client_secret=value\n"
	b.SetBytes(int64(len(output)))
	b.ReportAllocs()
	for b.Loop() {
		_ = String(output)
	}
}

func BenchmarkEngineRedactStructuredLogValue(b *testing.B) {
	engine := New(Options{})
	attrs := []slog.Attr{slog.Any("request", map[string]any{
		"claim_token": "compozy_claim_benchmark-secret",
		"metadata":    map[string]any{"request_id": "req-1", "attempt": 2},
	})}
	b.ReportAllocs()
	for b.Loop() {
		engine.RedactLogAttrs(attrs)
	}
}

type seededProviderSecret struct {
	name  string
	value string
}

func seededProviderSecretsForTest() []seededProviderSecret {
	return []seededProviderSecret{
		{name: "OpenAI and Anthropic", value: "sk-ant-api03-abcdefghijklmnopqrstuv"},
		{name: "GitHub classic PAT", value: "ghp_abcdefghijklmnopqrstuv"},
		{name: "GitHub fine-grained PAT", value: "github_pat_abcdefghijklmnopqrstuv"},
		{name: "GitHub OAuth", value: "gho_abcdefghijklmnopqrstuv"},
		{name: "GitHub user token", value: "ghu_abcdefghijklmnopqrstuv"},
		{name: "GitHub server token", value: "ghs_abcdefghijklmnopqrstuv"},
		{name: "GitHub refresh token", value: "ghr_abcdefghijklmnopqrstuv"},
		{name: "Slack app token", value: "xapp-1-abcdefghijklmnopqrstuv"},
		{name: "Slack bot token", value: "xoxb-abcdefghijklmnopqrstuv"},
		{name: "Google API key", value: "AIza1234567890abcdefghijklmnopqrstuvwxyzABCD"},
		{name: "Perplexity", value: "pplx-abcdefghijklmnopqrstuv"},
		{name: "Fal", value: "fal_abcdefghijklmnopqrstuv"},
		{name: "Firecrawl", value: "fc-abcdefghijklmnopqrstuv"},
		{name: "BrowserBase", value: "bb_live_abcdefghijklmnopqrstuv"},
		{name: "Codex encrypted token", value: "gAAAAabcdefghijklmnopqrstuv1234567890="},
		{name: "AWS access key", value: "AKIA1234567890ABCDEF"},
		{name: "Stripe live", value: "sk_live_abcdefghijklmnopqrstuv"},
		{name: "Stripe test", value: "sk_test_abcdefghijklmnopqrstuv"},
		{name: "Stripe restricted", value: "rk_live_abcdefghijklmnopqrstuv"},
		{name: "SendGrid", value: "SG.abcdefghijklmnopqrstuv"},
		{name: "Hugging Face", value: "hf_abcdefghijklmnopqrstuv"},
		{name: "Replicate", value: "r8_abcdefghijklmnopqrstuv"},
		{name: "npm", value: "npm_abcdefghijklmnopqrstuv"},
		{name: "PyPI", value: "pypi-abcdefghijklmnopqrstuv"},
		{name: "DigitalOcean PAT", value: "dop_v1_abcdefghijklmnopqrstuv"},
		{name: "DigitalOcean OAuth", value: "doo_v1_abcdefghijklmnopqrstuv"},
		{name: "AgentMail", value: "am_abcdefghijklmnopqrstuv"},
		{name: "ElevenLabs", value: "sk_abcdefghijklmnopqrstuv"},
		{name: "Tavily", value: "tvly-abcdefghijklmnopqrstuv"},
		{name: "Exa", value: "exa_abcdefghijklmnopqrstuv"},
		{name: "Groq", value: "gsk_abcdefghijklmnopqrstuv"},
		{name: "Matrix", value: "syt_abcdefghijklmnopqrstuv"},
		{name: "RetainDB", value: "retaindb_abcdefghijklmnopqrstuv"},
		{name: "Hindsight", value: "hsk-abcdefghijklmnopqrstuv"},
		{name: "Mem0", value: "mem0_abcdefghijklmnopqrstuv"},
		{name: "ByteRover", value: "brv_abcdefghijklmnopqrstuv"},
		{name: "xAI", value: "xai-abcdefghijklmnopqrstuvwxyz1234567890"},
		{name: "Notion", value: "ntn_abcdefghijklmnopqrstuv"},
		{name: "Fireworks API", value: "fw-abcdefghijklmnopqrstuvwxyz1234567890"},
		{name: "Fireworks underscore", value: "fw_abcdefghijklmnopqrstuvwxyz1234567890"},
		{name: "Fireworks project", value: "fpk_abcdefghijklmnopqrstuvwxyz1234567890"},
	}
}

func assertRedactionRemovedValue(t testing.TB, got string, secret string) {
	t.Helper()
	if strings.Contains(got, secret) {
		t.Fatalf("redacted value = %q, leaked %q", got, secret)
	}
	if !strings.Contains(got, Marker) {
		t.Fatalf("redacted value = %q, want marker %q", got, Marker)
	}
}

func BenchmarkDynamicSecretReferences(b *testing.B) {
	registry := newDynamicSecretRegistry()
	for index := range 1024 {
		registry.register(fmt.Sprintf("benchmark-secret-%04d", index))
	}
	b.ReportAllocs()
	for b.Loop() {
		registry.register("benchmark-secret-0000")
		registry.unregister("benchmark-secret-0000")
	}
	if len(registry.valuesSnapshot()) != 1024 {
		b.Fatal("reference updates changed the secret population")
	}
}

func TestArgs(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"escaped quote":      `export PASSWORD="first\"second"open; make test`,
		"adjacent fragments": `export PASSWORD="first part"open-sesame; make test`,
	} {
		t.Run("Should mask a script assignment with "+name, func(t *testing.T) {
			t.Parallel()
			got := Args([]string{"sh", "-c", script})
			want := []string{"sh", "-c", "export PASSWORD=" + Marker + "; make test"}
			if !slices.Equal(got, want) {
				t.Fatalf("Args = %q, want %q", got, want)
			}
		})
	}
	for name, prefix := range map[string]string{"with assignment": "TOKEN=foo; ", "without assignment": ""} {
		t.Run("Should mask a complete shell flag value "+name, func(t *testing.T) {
			t.Parallel()
			script := prefix + `docker login --password "first part"open-sesame registry.example; make test`
			got := Args([]string{"sh", "-c", script})
			want := "docker login --password " + Marker + " registry.example; make test"
			if prefix != "" {
				want = "TOKEN=" + Marker + "; " + want
			}
			if !slices.Equal(got, []string{"sh", "-c", want}) {
				t.Fatalf("Args = %q, want script %q", got, want)
			}
		})
	}
	t.Run("Should redact flag values without changing argument boundaries", func(t *testing.T) {
		t.Parallel()
		args := []string{
			"--token",
			"opaque-credential",
			"--label",
			" padded ",
			"",
			"--password",
			"two words",
			"--token=secret-value",
			"--token=first second",
			"--password=first,second",
			"PASSWORD=,open-sesame", "API_TOKEN=first second", "COLOR=green",
			"visible",
		}
		want := []string{
			"--token",
			Marker,
			"--label",
			" padded ",
			"",
			"--password",
			Marker,
			"--token=" + Marker,
			"--token=" + Marker,
			"--password=" + Marker,
			"PASSWORD=" + Marker, "API_TOKEN=" + Marker, "COLOR=green",
			"visible",
		}
		if got := Args(args); !slices.Equal(got, want) {
			t.Fatalf("Args = %q, want %q", got, want)
		}
		if args[1] != "opaque-credential" {
			t.Fatal("input mutated")
		}
	})
}
