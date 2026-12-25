package core_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func TestSettingsProviderVertexHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize vertex fields on provider reads and omit when unset", func(t *testing.T) {
		t.Parallel()

		svc := &stubSettingsService{
			ListCollectionFn: func(_ context.Context, _ settingspkg.CollectionRequest) (settingspkg.CollectionEnvelope, error) {
				return settingspkg.CollectionEnvelope{
					Collection: settingspkg.CollectionProviders,
					Scope:      settingspkg.ScopeUser,
					Providers: []settingspkg.ProviderItem{
						{
							Name:    "claude",
							Enabled: true,
							Settings: settingspkg.ProviderSettings{
								Command: "claude-code-acp",
								Vertex: &compozyconfig.ProviderVertexConfig{
									Enabled:            new(true),
									Project:            "acme-vertex-prod",
									Location:           "us-east5",
									Auth:               compozyconfig.ProviderVertexAuthADC,
									CredentialsFileRef: "vault:providers/claude/vertex_credentials_file",
								},
							},
						},
						{
							Name:    "codex",
							Enabled: true,
							Settings: settingspkg.ProviderSettings{
								Command: "codex-acp",
							},
						},
					},
				}, nil
			},
		}
		fixture := newSettingsHandlerFixture(t, "api-core-http", svc, nil)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/api/settings/providers", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("GET /api/settings/providers = %d, want 200; body=%s", resp.Code, resp.Body.String())
		}
		var listPayload contract.SettingsProvidersResponse
		decodeJSON(t, resp.Body.Bytes(), &listPayload)
		if len(listPayload.Providers) != 2 {
			t.Fatalf("providers len = %d, want 2", len(listPayload.Providers))
		}
		claudeVertex := listPayload.Providers[0].Settings.Vertex
		if claudeVertex == nil || claudeVertex.Enabled == nil || !*claudeVertex.Enabled ||
			claudeVertex.Project != "acme-vertex-prod" ||
			claudeVertex.Location != "us-east5" ||
			claudeVertex.Auth != "adc" ||
			claudeVertex.CredentialsFileRef != "vault:providers/claude/vertex_credentials_file" ||
			claudeVertex.APIKeyRef != "" {
			t.Fatalf("claude vertex payload = %#v", claudeVertex)
		}
		if listPayload.Providers[1].Settings.Vertex != nil {
			t.Fatalf("codex vertex payload = %#v, want nil", listPayload.Providers[1].Settings.Vertex)
		}
	})

	t.Run("Should map PUT vertex updates, omissions, and explicit clears", func(t *testing.T) {
		t.Parallel()

		svc := &stubSettingsService{}
		fixture := newSettingsHandlerFixture(t, "api-core-http", svc, nil)

		const secretCanary = "vertex-write-only-secret-canary"
		putVertex := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/api/settings/providers/gemini",
			mustJSON(t, contract.PutSettingsProviderRequest{
				Secrets: []contract.SettingsProviderSecretWritePayload{{
					Name: "vertex_api_key", SecretRef: "vault:providers/gemini/vertex_api_key", Value: secretCanary,
				}},
				Settings: contract.SettingsProviderWritePayload{
					Vertex: &contract.SettingsProviderVertexPayload{
						Enabled:                  new(true),
						Auth:                     "api_key",
						APIKeyRef:                "vault:providers/gemini/vertex_api_key",
						ExpressDiscoveryEndpoint: "https://example.invalid/models",
					},
				},
			}),
		)
		if putVertex.Code != http.StatusOK {
			t.Fatalf("PUT gemini vertex = %d, want 200; body=%s", putVertex.Code, putVertex.Body.String())
		}
		got := svc.LastPutCollectionRequest.Provider
		if got == nil || !got.VertexSet || got.Vertex == nil ||
			got.Vertex.Enabled == nil || !*got.Vertex.Enabled ||
			got.Vertex.Auth != compozyconfig.ProviderVertexAuthAPIKey ||
			got.Vertex.APIKeyRef != "vault:providers/gemini/vertex_api_key" ||
			got.Vertex.ExpressDiscoveryEndpoint != "https://example.invalid/models" {
			t.Fatalf("parsed vertex provider = %#v", got)
		}

		secrets := svc.LastPutCollectionRequest.ProviderSecrets
		if len(secrets) != 1 || secrets[0].Value != secretCanary ||
			strings.Contains(putVertex.Body.String(), secretCanary) {
			t.Fatal("Vertex secret must reach the write service and stay out of the response")
		}

		// Omitted vertex leaves VertexSet=false so settings service preserves existing block
		putOmit := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/api/settings/providers/gemini",
			mustJSON(t, contract.PutSettingsProviderRequest{
				Settings: contract.SettingsProviderWritePayload{
					DisplayName: "Gemini",
				},
			}),
		)
		if putOmit.Code != http.StatusOK {
			t.Fatalf("PUT gemini display_name = %d, want 200; body=%s", putOmit.Code, putOmit.Body.String())
		}
		got = svc.LastPutCollectionRequest.Provider
		if got == nil || got.VertexSet || got.Vertex != nil {
			t.Fatalf("omitted vertex provider = %#v, want VertexSet=false Vertex=nil", got)
		}

		// Explicit empty vertex object clears Vertex (VertexSet=true, Vertex=nil)
		putClear := performRequest(
			t,
			fixture.Engine,
			http.MethodPut,
			"/api/settings/providers/gemini",
			[]byte(`{"settings":{"vertex":{}}}`),
		)
		if putClear.Code != http.StatusOK {
			t.Fatalf("PUT gemini clear vertex = %d, want 200; body=%s", putClear.Code, putClear.Body.String())
		}
		got = svc.LastPutCollectionRequest.Provider
		if got == nil || !got.VertexSet || got.Vertex != nil {
			t.Fatalf("cleared vertex provider = %#v, want VertexSet=true Vertex=nil", got)
		}
	})
}
