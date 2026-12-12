package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestProviderVertexSettingsLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should round-trip Claude Vertex ADC settings and preserve when omitted", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		credsFile := filepath.Join(t.TempDir(), "vertex-sa.json")
		writeFile(t, credsFile, `{"type":"service_account"}`)

		service := testService(t, homePaths, Dependencies{
			CommandLookPath: func(command string) (string, error) {
				return "/usr/local/bin/" + command, nil
			},
			ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return "/usr/local/bin/" + command, nil
			},
			LookupEnv: func(key string) (string, bool) {
				if key == "VERTEX_SA_JSON" {
					return credsFile, true
				}
				return "", false
			},
		})

		_, err := service.PutCollectionItem(ctx, CollectionItemPutRequest{
			CollectionRequest: CollectionRequest{Collection: CollectionProviders},
			Name:              "claude",
			Provider: &ProviderSettings{
				VertexSet: true,
				Vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:            new(true),
					Project:            "acme-vertex-prod",
					Location:           "us-east5",
					Auth:               compozyconfig.ProviderVertexAuthADC,
					CredentialsFileRef: "env:VERTEX_SA_JSON",
				},
			},
		})
		if err != nil {
			t.Fatalf("PutCollectionItem(claude vertex) error = %v", err)
		}

		rawConfig, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatalf("ReadFile(config.toml) error = %v", err)
		}
		configText := string(rawConfig)
		for _, want := range []string{
			"[providers.claude.vertex]",
			`project = "acme-vertex-prod"`,
			`location = "us-east5"`,
			`auth = "adc"`,
			`credentials_file_ref = "env:VERTEX_SA_JSON"`,
		} {
			if !strings.Contains(configText, want) {
				t.Fatalf("config.toml missing %q:\n%s", want, configText)
			}
		}

		envelope, err := service.ListCollection(ctx, CollectionRequest{Collection: CollectionProviders})
		if err != nil {
			t.Fatalf("ListCollection(providers) error = %v", err)
		}
		claude := mustFindProviderItem(t, envelope.Providers, "claude")
		if claude.Settings.Vertex == nil {
			t.Fatal("claude.Settings.Vertex = nil, want populated Vertex config")
		}
		if claude.Settings.Vertex.Enabled == nil || !*claude.Settings.Vertex.Enabled ||
			claude.Settings.Vertex.Project != "acme-vertex-prod" ||
			claude.Settings.Vertex.Location != "us-east5" ||
			claude.Settings.Vertex.Auth != compozyconfig.ProviderVertexAuthADC ||
			claude.Settings.Vertex.CredentialsFileRef != "env:VERTEX_SA_JSON" {
			t.Fatalf("claude.Settings.Vertex = %#v", claude.Settings.Vertex)
		}
		if got, want := claude.AuthStatus.State, "authenticated"; got != want {
			t.Fatalf("claude.AuthStatus.State = %q, want %q (message=%q)", got, want, claude.AuthStatus.Message)
		}
		if len(claude.Credentials) != 1 || claude.Credentials[0].SecretRef != "env:VERTEX_SA_JSON" ||
			!claude.Credentials[0].Present {
			t.Fatalf("claude.Credentials = %#v, want present env:VERTEX_SA_JSON slot", claude.Credentials)
		}

		// Saving unrelated provider fields with Vertex omitted must preserve the existing Vertex block.
		_, err = service.PutCollectionItem(ctx, CollectionItemPutRequest{
			CollectionRequest: CollectionRequest{Collection: CollectionProviders},
			Name:              "claude",
			Provider: &ProviderSettings{
				DisplayName: "Claude (Vertex)",
			},
		})
		if err != nil {
			t.Fatalf("PutCollectionItem(claude display_name) error = %v", err)
		}

		envelope, err = service.ListCollection(ctx, CollectionRequest{Collection: CollectionProviders})
		if err != nil {
			t.Fatalf("ListCollection(providers after omission save) error = %v", err)
		}
		claude = mustFindProviderItem(t, envelope.Providers, "claude")
		if claude.Settings.DisplayName != "Claude (Vertex)" {
			t.Fatalf("claude.Settings.DisplayName = %q, want Claude (Vertex)", claude.Settings.DisplayName)
		}
		if claude.Settings.Vertex == nil || claude.Settings.Vertex.Project != "acme-vertex-prod" ||
			claude.Settings.Vertex.CredentialsFileRef != "env:VERTEX_SA_JSON" {
			t.Fatalf(
				"claude.Settings.Vertex after omission save = %#v, want preserved Vertex block",
				claude.Settings.Vertex,
			)
		}

		// Explicitly disabling Vertex persists enabled = false without requiring project/location.
		_, err = service.PutCollectionItem(ctx, CollectionItemPutRequest{
			CollectionRequest: CollectionRequest{Collection: CollectionProviders},
			Name:              "claude",
			Provider: &ProviderSettings{
				DisplayName: "Claude (Direct)",
				VertexSet:   true,
				Vertex: &compozyconfig.ProviderVertexConfig{
					Enabled: new(false),
				},
			},
		})
		if err != nil {
			t.Fatalf("PutCollectionItem(claude disable vertex) error = %v", err)
		}

		envelope, err = service.ListCollection(ctx, CollectionRequest{Collection: CollectionProviders})
		if err != nil {
			t.Fatalf("ListCollection(providers after disable) error = %v", err)
		}
		claude = mustFindProviderItem(t, envelope.Providers, "claude")
		if claude.Settings.Vertex == nil || claude.Settings.Vertex.Enabled == nil || *claude.Settings.Vertex.Enabled {
			t.Fatalf("claude.Settings.Vertex after disable = %#v, want enabled=false", claude.Settings.Vertex)
		}

		// Explicitly clearing Vertex (VertexSet=true, Vertex=nil) removes the vertex table.
		_, err = service.PutCollectionItem(ctx, CollectionItemPutRequest{
			CollectionRequest: CollectionRequest{Collection: CollectionProviders},
			Name:              "claude",
			Provider: &ProviderSettings{
				DisplayName: "Claude (Cleared)",
				VertexSet:   true,
				Vertex:      nil,
			},
		})
		if err != nil {
			t.Fatalf("PutCollectionItem(claude clear vertex) error = %v", err)
		}

		envelope, err = service.ListCollection(ctx, CollectionRequest{Collection: CollectionProviders})
		if err != nil {
			t.Fatalf("ListCollection(providers after clear) error = %v", err)
		}
		claude = mustFindProviderItem(t, envelope.Providers, "claude")
		if claude.Settings.Vertex != nil {
			t.Fatalf("claude.Settings.Vertex after clear = %#v, want nil", claude.Settings.Vertex)
		}
	})

	t.Run("Should round-trip Gemini Vertex Express Mode API key with vault secret reference only", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		homePaths := testHomePaths(t)
		writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
		secretStore := newFakeProviderSecretStore()

		service := testService(t, homePaths, Dependencies{
			ProviderSecrets: secretStore,
			CommandLookPath: func(command string) (string, error) {
				return "/usr/local/bin/" + command, nil
			},
			ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return "/usr/local/bin/" + command, nil
			},
		})

		const secretCanary = "vertex-express-api-key-canary"
		const secretRef = "vault:providers/gemini/vertex_api_key"
		_, err := service.PutCollectionItem(ctx, CollectionItemPutRequest{
			CollectionRequest: CollectionRequest{Collection: CollectionProviders},
			Name:              "gemini",
			Provider: &ProviderSettings{
				VertexSet: true,
				Vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:   new(true),
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: secretRef,
				},
			},
			ProviderSecrets: []ProviderSecretWrite{
				{
					Name:      "vertex_api_key",
					SecretRef: secretRef,
					Kind:      "api_key",
					Value:     secretCanary,
				},
			},
		})
		if err != nil {
			t.Fatalf("PutCollectionItem(gemini vertex api_key) error = %v", err)
		}

		rawConfig, err := os.ReadFile(homePaths.ConfigFile)
		if err != nil {
			t.Fatalf("ReadFile(config.toml) error = %v", err)
		}
		if strings.Contains(string(rawConfig), secretCanary) {
			t.Fatal("config.toml leaked plaintext Vertex API key")
		}
		if !strings.Contains(string(rawConfig), `api_key_ref = "vault:providers/gemini/vertex_api_key"`) {
			t.Fatalf("config.toml missing api_key_ref:\n%s", string(rawConfig))
		}

		envelope, err := service.ListCollection(ctx, CollectionRequest{Collection: CollectionProviders})
		if err != nil {
			t.Fatalf("ListCollection(providers) error = %v", err)
		}
		gemini := mustFindProviderItem(t, envelope.Providers, "gemini")
		if gemini.Settings.Vertex == nil || gemini.Settings.Vertex.APIKeyRef != secretRef ||
			gemini.Settings.Vertex.Auth != compozyconfig.ProviderVertexAuthAPIKey {
			t.Fatalf("gemini.Settings.Vertex = %#v, want api_key ref", gemini.Settings.Vertex)
		}
		if got, want := gemini.AuthStatus.State, "authenticated"; got != want {
			t.Fatalf("gemini.AuthStatus.State = %q, want %q (message=%q)", got, want, gemini.AuthStatus.Message)
		}
		if len(gemini.Credentials) != 1 || gemini.Credentials[0].SecretRef != secretRef ||
			!gemini.Credentials[0].Present {
			t.Fatalf("gemini.Credentials = %#v, want present vault vertex_api_key slot", gemini.Credentials)
		}
	})

	t.Run("Should propagate Vertex config validation errors on provider write", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name        string
			provider    string
			vertex      *compozyconfig.ProviderVertexConfig
			wantMessage string
		}{
			{
				name:     "unsupported provider",
				provider: "codex",
				vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:  new(true),
					Project:  "acme-proj",
					Location: "us-central1",
				},
				wantMessage: "supported only for claude and gemini",
			},
			{
				name:     "missing project for adc",
				provider: "claude",
				vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:  new(true),
					Location: "us-east5",
					Auth:     compozyconfig.ProviderVertexAuthADC,
				},
				wantMessage: "project is required",
			},
			{
				name:     "api_key rejected for claude",
				provider: "claude",
				vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:   new(true),
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: "env:GOOGLE_API_KEY",
				},
				wantMessage: "supported only for gemini",
			},
			{
				name:     "invalid auth method",
				provider: "gemini",
				vertex: &compozyconfig.ProviderVertexConfig{
					Enabled: new(true),
					Auth:    compozyconfig.ProviderVertexAuth("oauth"),
				},
				wantMessage: "must be one of adc or api_key",
			},
			{
				name:     "invalid api_key_ref format",
				provider: "gemini",
				vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:   new(true),
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: "plaintext-secret-value",
				},
				wantMessage: "must be env:VAR or vault:providers/<provider>/<slot>",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				ctx := t.Context()
				homePaths := testHomePaths(t)
				writeFile(t, homePaths.ConfigFile, baseSettingsConfig())
				service := testService(t, homePaths, Dependencies{})

				_, err := service.PutCollectionItem(ctx, CollectionItemPutRequest{
					CollectionRequest: CollectionRequest{Collection: CollectionProviders},
					Name:              tc.provider,
					Provider: &ProviderSettings{
						VertexSet: true,
						Vertex:    tc.vertex,
					},
				})
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("PutCollectionItem(%s) error = %v, want ErrValidation", tc.provider, err)
				}
				if !strings.Contains(err.Error(), tc.wantMessage) {
					t.Fatalf(
						"PutCollectionItem(%s) error = %q, want substring %q",
						tc.provider,
						err.Error(),
						tc.wantMessage,
					)
				}
			})
		}
	})
}
