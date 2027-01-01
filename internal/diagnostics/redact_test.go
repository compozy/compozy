package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFailureReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{"Should hide denied paths", &fs.PathError{Op: "read", Path: "private-name", Err: fs.ErrPermission}, "permission_denied"},
		{"Should classify a wrapped deadline", fmt.Errorf("private-token: %w", context.DeadlineExceeded), "deadline"},
		{"Should withhold a private URL", errors.New("https://private-host.example/private-path"), "*errors.errorString"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := FailureReason(tc.cause); got != tc.want {
				t.Errorf("reason=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestRedactHandlesQuotedJSONSecretsAndBounds(t *testing.T) {
	t.Parallel()

	t.Run("Should redact quoted JSON secret values", func(t *testing.T) {
		t.Parallel()

		redacted := Redact(`{"access_token":"abc","refresh_token":"def","safe":"ok"}`)
		if strings.Contains(redacted, "abc") || strings.Contains(redacted, "def") {
			t.Fatalf("Redact(JSON secrets) = %q, want token material removed", redacted)
		}
		if !strings.Contains(redacted, `"access_token":"[REDACTED]"`) ||
			!strings.Contains(redacted, `"refresh_token":"[REDACTED]"`) ||
			!strings.Contains(redacted, `"safe":"ok"`) {
			t.Fatalf("Redact(JSON secrets) = %q, want quoted redacted values and safe fields preserved", redacted)
		}
	})

	t.Run("Should preserve non JSON secret redaction shape", func(t *testing.T) {
		t.Parallel()

		if got, want := Redact("token=super-secret"), "token=[REDACTED]"; got != want {
			t.Fatalf("Redact(token=) = %q, want %q", got, want)
		}
	})

	t.Run("Should redact complete authorization header values", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name  string
			input string
			leak  string
			want  string
		}{
			{
				name:  "Should redact basic authorization header",
				input: "Authorization: Basic dXNlcjpwYXNz",
				leak:  "dXNlcjpwYXNz",
				want:  "Authorization: [REDACTED]",
			},
			{
				name:  "Should redact proxy authorization header",
				input: "Proxy-Authorization: Basic dXNlcjpwYXNz",
				leak:  "dXNlcjpwYXNz",
				want:  "Proxy-Authorization: [REDACTED]",
			},
			{
				name:  "Should redact bearer authorization token",
				input: "Authorization: Bearer token-value",
				leak:  "token-value",
				want:  "Authorization: [REDACTED]",
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				got := Redact(tc.input)
				if strings.Contains(got, tc.leak) {
					t.Fatalf("Redact(%q) = %q leaked %q", tc.input, got, tc.leak)
				}
				if got != tc.want {
					t.Fatalf("Redact(%q) = %q, want %q", tc.input, got, tc.want)
				}
			})
		}
	})

	t.Run("Should redact MCP OAuth PKCE and secret binding values", func(t *testing.T) {
		t.Parallel()

		redacted := Redact(
			`{"mcp_auth_token":"mcp-raw","authorization_code":"code-raw","code_verifier":"verifier-raw","secret_binding":"binding-raw","safe":"ok"} oauth_code=oauth-raw pkce_verifier=pkce-raw`,
		)
		for _, leaked := range []string{
			"mcp-raw",
			"code-raw",
			"verifier-raw",
			"binding-raw",
			"oauth-raw",
			"pkce-raw",
		} {
			if strings.Contains(redacted, leaked) {
				t.Fatalf("Redact(MCP/OAuth secrets) = %q leaked %q", redacted, leaked)
			}
		}
		if !strings.Contains(redacted, `"safe":"ok"`) {
			t.Fatalf("Redact(MCP/OAuth secrets) = %q, want safe field preserved", redacted)
		}
	})

	t.Run("Should redact Compozy composite secret keys and token colon assignments", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name  string
			input string
			leak  string
		}{
			{
				name:  "Should redact claim token assignment",
				input: "claim_token=compozy_claim_secret_123",
				leak:  "compozy_claim_secret_123",
			},
			{
				name:  "Should redact claim token colon assignment",
				input: "claim_token: compozy_claim_secret_456",
				leak:  "compozy_claim_secret_456",
			},
			{
				name:  "Should redact quoted claim token",
				input: `{"claim_token":"compozy_claim_secret_789","safe":"ok"}`,
				leak:  "compozy_claim_secret_789",
			},
			{
				name:  "Should redact lease token assignment",
				input: "lease_token=lease-raw-secret",
				leak:  "lease-raw-secret",
			},
			{
				name:  "Should redact client secret assignment",
				input: "client_secret=client-raw-secret",
				leak:  "client-raw-secret",
			},
			{
				name:  "Should redact OAuth client secret assignment",
				input: "oauth_client_secret: oauth-client-raw",
				leak:  "oauth-client-raw",
			},
			{
				name:  "Should redact webhook secret assignment",
				input: "webhook_secret=webhook-raw-secret",
				leak:  "webhook-raw-secret",
			},
			{
				name:  "Should redact bot token assignment",
				input: "bot_token=bot-raw-token",
				leak:  "bot-raw-token",
			},
			{
				name:  "Should redact hyphenated API key assignment",
				input: "api-key=api-raw-secret",
				leak:  "api-raw-secret",
			},
			{
				name:  "Should redact token colon assignment",
				input: `token : "token-colon-secret"`,
				leak:  "token-colon-secret",
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				redacted := Redact(tc.input)
				if strings.Contains(redacted, tc.leak) {
					t.Fatalf("Redact(%q) = %q leaked %q", tc.input, redacted, tc.leak)
				}
				if !strings.Contains(redacted, redactedValue) {
					t.Fatalf("Redact(%q) = %q, want redacted placeholder", tc.input, redacted)
				}
			})
		}
	})

	t.Run("Should preserve benign token text without assignment delimiter", func(t *testing.T) {
		t.Parallel()

		const input = "next token should remain visible"
		if got := Redact(input); got != input {
			t.Fatalf("Redact(benign token text) = %q, want %q", got, input)
		}
	})

	t.Run("Should preserve already redacted claim token markers", func(t *testing.T) {
		t.Parallel()

		const input = "task: invalid claim token: compozy_claim_[REDACTED]"
		if got := Redact(input); got != input {
			t.Fatalf("Redact(redacted claim token marker) = %q, want %q", got, input)
		}
	})

	t.Run("Should redact bare Compozy claim tokens in display text", func(t *testing.T) {
		t.Parallel()

		const leaked = "compozy_claim_display_secret_123"
		redacted := Redact("stdout returned " + leaked)
		if strings.Contains(redacted, leaked) {
			t.Fatalf("Redact(bare claim token) = %q leaked %q", redacted, leaked)
		}
		if !strings.Contains(redacted, "compozy_claim_[REDACTED]") {
			t.Fatalf("Redact(bare claim token) = %q, want claim-token placeholder", redacted)
		}
	})

	t.Run("Should keep non positive byte budgets bounded", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name     string
			maxBytes int
		}{
			{name: "Should return empty bounded result for zero bytes", maxBytes: 0},
			{name: "Should return empty bounded result for negative bytes", maxBytes: -1},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if got := RedactAndBound("token=super-secret", tc.maxBytes); got != "" {
					t.Fatalf("RedactAndBound(maxBytes=%d) = %q, want empty bounded result", tc.maxBytes, got)
				}
			})
		}
	})

	t.Run("Should append truncation marker after redacting bounded text", func(t *testing.T) {
		t.Parallel()

		redacted := RedactAndBound("prefix token=super-secret suffix", 24)
		if strings.Contains(redacted, "super-secret") {
			t.Fatalf("RedactAndBound() = %q, want token material removed", redacted)
		}
		if !strings.HasSuffix(redacted, truncationSuffix) {
			t.Fatalf("RedactAndBound() = %q, want truncation suffix", redacted)
		}
		if got, want := len(redacted), 24; got != want {
			t.Fatalf("len(RedactAndBound()) = %d, want %d", got, want)
		}
	})

	t.Run("Should keep bounded UTF8 text valid at truncation boundaries", func(t *testing.T) {
		t.Parallel()

		withoutSuffix := RedactAndBound("ééé", 3)
		if !utf8.ValidString(withoutSuffix) {
			t.Fatalf("RedactAndBound(multibyte small bound) = %q, want valid UTF-8", withoutSuffix)
		}
		if got, want := withoutSuffix, "é"; got != want {
			t.Fatalf("RedactAndBound(multibyte small bound) = %q, want %q", got, want)
		}

		withSuffix := RedactAndBound("éééééééééé", len(truncationSuffix)+3)
		if !utf8.ValidString(withSuffix) {
			t.Fatalf("RedactAndBound(multibyte suffix bound) = %q, want valid UTF-8", withSuffix)
		}
		if !strings.HasSuffix(withSuffix, truncationSuffix) {
			t.Fatalf("RedactAndBound(multibyte suffix bound) = %q, want truncation suffix", withSuffix)
		}
		if len(withSuffix) > len(truncationSuffix)+3 {
			t.Fatalf(
				"len(RedactAndBound(multibyte suffix bound)) = %d, want <= %d",
				len(withSuffix),
				len(truncationSuffix)+3,
			)
		}
	})
}

func TestRedactHandlesRuntimeRegisteredSecrets(t *testing.T) {
	t.Parallel()

	t.Run("Should redact dynamic provider secret values", func(t *testing.T) {
		t.Parallel()

		secret := "runtime-dynamic-provider-secret-123456"
		cleanup := RegisterDynamicSecret(secret)
		t.Cleanup(cleanup)

		redacted := Redact("provider stderr leaked " + secret)
		if strings.Contains(redacted, secret) {
			t.Fatalf("Redact(dynamic secret) = %q leaked registered value", redacted)
		}
		if !strings.Contains(redacted, "[REDACTED]") {
			t.Fatalf("Redact(dynamic secret) = %q, want redacted placeholder", redacted)
		}
	})

	t.Run("Should unregister dynamic provider secret values", func(t *testing.T) {
		t.Parallel()

		secret := "runtime-dynamic-provider-secret-cleanup-123456"
		cleanup := RegisterDynamicSecret(secret)
		cleanup()

		redacted := Redact("provider stderr contains " + secret)
		if !strings.Contains(redacted, secret) {
			t.Fatalf("Redact(after cleanup) = %q, want unregistered value unchanged", redacted)
		}
	})

	t.Run("Should keep duplicate dynamic secrets registered until final cleanup", func(t *testing.T) {
		t.Parallel()

		secret := "runtime-dynamic-provider-secret-refcount-123456"
		firstCleanup := RegisterDynamicSecret(secret)
		secondCleanup := RegisterDynamicSecret(secret)
		firstCleanup()

		redacted := Redact("provider stderr contains " + secret)
		if strings.Contains(redacted, secret) {
			t.Fatalf("Redact(after first cleanup) = %q leaked registered value", redacted)
		}

		secondCleanup()
		redacted = Redact("provider stderr contains " + secret)
		if !strings.Contains(redacted, secret) {
			t.Fatalf("Redact(after final cleanup) = %q, want unregistered value unchanged", redacted)
		}
	})

	t.Run("Should redact longer dynamic secrets before prefix secrets", func(t *testing.T) {
		t.Parallel()

		shortSecret := "runtime-dynamic-prefix-material"
		longSecret := shortSecret + "-with-long-tail"
		shortCleanup := RegisterDynamicSecret(shortSecret)
		longCleanup := RegisterDynamicSecret(longSecret)
		t.Cleanup(shortCleanup)
		t.Cleanup(longCleanup)

		if got, want := Redact("leaked "+longSecret), "leaked [REDACTED]"; got != want {
			t.Fatalf("Redact(prefix dynamic secret) = %q, want %q", got, want)
		}
	})

	t.Run("Should ignore blank and short dynamic secrets", func(t *testing.T) {
		t.Parallel()

		blankCleanup := RegisterDynamicSecret("   ")
		shortCleanup := RegisterDynamicSecret("short")
		blankCleanup()
		shortCleanup()

		if got, want := Redact("short"), "short"; got != want {
			t.Fatalf("Redact(short dynamic secret) = %q, want %q", got, want)
		}
	})
}

func TestTailBuffer(t *testing.T) {
	t.Parallel()

	t.Run("Should keep only whole lines once the tail drops bytes", func(t *testing.T) {
		t.Parallel()
		tail := NewTailBuffer(16)
		if _, err := tail.Write([]byte("token=abcdefghij\nlast line\n")); err != nil {
			t.Fatal(err)
		}
		if got := tail.String(); got != "last line\n" {
			t.Fatalf("tail = %q, want the cut first line dropped", got)
		}
	})

	t.Run("Should keep the first line when the cut lands on a line boundary", func(t *testing.T) {
		t.Parallel()
		tail := NewTailBuffer(5)
		if _, err := tail.Write([]byte("aaaa\nbbbb\n")); err != nil {
			t.Fatal(err)
		}
		if got := tail.String(); got != "bbbb\n" {
			t.Fatalf("tail = %q, want the whole retained line", got)
		}
	})

	t.Run("Should return nothing when the kept tail is one cut line", func(t *testing.T) {
		t.Parallel()
		tail := NewTailBuffer(8)
		if _, err := tail.Write([]byte("Authorization: Bearer abcdefghijklmnop")); err != nil {
			t.Fatal(err)
		}
		if got := tail.String(); got != "" {
			t.Fatalf("tail = %q, want no credential fragment", got)
		}
	})

	t.Run("Should keep everything while under the limit", func(t *testing.T) {
		t.Parallel()
		tail := NewTailBuffer(64)
		if _, err := tail.Write([]byte("partial")); err != nil {
			t.Fatal(err)
		}
		if got := tail.String(); got != "partial" {
			t.Fatalf("tail = %q, want the full output", got)
		}
	})
}

func TestRedactArgs(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"escaped quote":      `export PASSWORD="first\"second"open; make test`,
		"adjacent fragments": `export PASSWORD="first part"open-sesame; make test`,
	} {
		t.Run("Should mask a script assignment with "+name, func(t *testing.T) {
			t.Parallel()
			got := RedactArgs([]string{"sh", "-c", script})
			want := []string{"sh", "-c", "export PASSWORD=" + redactedValue + "; make test"}
			if !slices.Equal(got, want) {
				t.Fatalf("Args = %q, want %q", got, want)
			}
		})
	}
	for name, tc := range map[string]struct{ prefix, flag string }{
		"with assignment":    {"TOKEN=foo; ", "--password"},
		"without assignment": {"", "--password"},
		"with single dash":   {"", "-password"},
		"with quoted name":   {"", `--pass"word"`},
		"with dynamic name":  {"", `--pass${suffix}`},
	} {
		t.Run("Should mask a complete shell flag value "+name, func(t *testing.T) {
			t.Parallel()
			script := tc.prefix + "docker login " + tc.flag + ` "first part"open-sesame registry.example; make test`
			got := RedactArgs([]string{"sh", "-c", script})
			want := "docker login " + tc.flag + " " + redactedValue + " registry.example; make test"
			if tc.prefix != "" {
				want = "TOKEN=" + redactedValue + "; " + want
			}
			if !slices.Equal(got, []string{"sh", "-c", want}) {
				t.Fatalf("Args = %q, want script %q", got, want)
			}
		})
	}
	for name, prefix := range map[string][]string{
		"env":             {"env", "sh", "-c"},
		"nested wrappers": {"/usr/bin/timeout", "30", "env", "-i", "LANG=C", "/bin/bash", "-lc"},
	} {
		t.Run("Should mask the entire shell word through "+name, func(t *testing.T) {
			t.Parallel()
			argv := append(
				slices.Clone(prefix),
				`docker login --password "first part"open-sesame registry.example; make test`,
			)
			want := append(
				slices.Clone(prefix),
				"docker login --password "+redactedValue+" registry.example; make test",
			)
			if got := RedactArgs(argv); !slices.Equal(got, want) {
				t.Fatalf("RedactArgs = %q", got)
			}
			if got := RedactCommandArgs(argv[0], argv[1:]); !slices.Equal(got, want[1:]) {
				t.Fatalf("RedactCommandArgs = %q", got)
			}
		})
	}
	for name, opts := range map[string][]string{
		"cluster":                  {"-euo", "pipefail"},
		"option":                   {"-o", "pipefail"},
		"disabled option":          {"+o", "pipefail"},
		"extended option":          {"-O", "extglob"},
		"disabled extended option": {"+O", "extglob"},
		"rcfile":                   {"--rcfile", "custom.rc"},
		"init file":                {"--init-file", "custom.rc"},
	} {
		t.Run("Should find the shell script after "+name, func(t *testing.T) {
			t.Parallel()
			argv := append([]string{"bash"}, opts...)
			argv = append(argv, "-c", `PASSWORD="first part"suffix; echo visible`)
			idx := len(argv) - 1
			want := "PASSWORD=" + redactedValue + "; echo visible"
			stored := RedactArgs(argv)
			shown, script := RedactReviewArgs(argv)
			if script != idx || stored[idx] != want || shown[idx] != want {
				t.Fatalf("script=%d stored=%q review=%q", script, stored, shown)
			}
		})
	}
	t.Run("Should omit an unparseable script from persisted diagnostics", func(t *testing.T) {
		t.Parallel()
		got := RedactArgs([]string{"bash", "-c", "echo visible\n)"})
		if !slices.Equal(got, []string{"bash", "-c", redactedValue}) {
			t.Fatal(got)
		}
	})
	t.Run("Should treat the curl cookie jar as a filename", func(t *testing.T) {
		t.Parallel()
		argv := []string{"curl", "-c", "cookies=)"}
		if got := RedactArgs(argv); !slices.Equal(got, argv) {
			t.Fatal(got)
		}
	})
	t.Run("Should omit the full flag value from stored shell diagnostics", func(t *testing.T) {
		t.Parallel()
		got := RedactCommandArgs("/bin/sh", []string{"-lc", `tool --token="private"$(id)private; ./check`})
		if !slices.Equal(got, []string{"-lc", "tool --token=" + redactedValue + "; ./check"}) {
			t.Fatal(got)
		}
	})
	t.Run("Should redact flag values without changing argument boundaries", func(t *testing.T) {
		t.Parallel()
		args := []string{
			"-password", "opaque-single-dash",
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
			"-password", redactedValue,
			"--token",
			redactedValue,
			"--label",
			" padded ",
			"",
			"--password",
			redactedValue,
			"--token=" + redactedValue,
			"--token=" + redactedValue,
			"--password=" + redactedValue,
			"PASSWORD=" + redactedValue, "API_TOKEN=" + redactedValue, "COLOR=green",
			"visible",
		}
		if got := RedactArgs(args); !slices.Equal(got, want) {
			t.Fatalf("Args = %q, want %q", got, want)
		}
		if args[1] != "opaque-single-dash" || args[3] != "opaque-credential" {
			t.Fatal("input mutated")
		}
	})
}
