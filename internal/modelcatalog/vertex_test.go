package modelcatalog

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
)

func TestModelsDevSourceVertex(t *testing.T) {
	t.Parallel()

	const catalogPayload = `{
		"anthropic": {
			"id": "anthropic",
			"models": {
				"claude-direct-only": {"id": "claude-direct-only", "name": "Claude Direct Only"}
			}
		},
		"google": {
			"id": "google",
			"models": {
				"gemini-direct-only": {"id": "gemini-direct-only", "name": "Gemini Direct Only"}
			}
		},
		"google-vertex": {
			"id": "google-vertex",
			"models": {
				"gemini-2.5-pro": {
					"id": "gemini-2.5-pro",
					"name": "Gemini 2.5 Pro",
					"tool_call": true,
					"limit": {"context": 1048576, "output": 65536}
				}
			}
		},
		"google-vertex-anthropic": {
			"id": "google-vertex-anthropic",
			"models": {
				"claude-sonnet-4-6@default": {
					"id": "claude-sonnet-4-6@default",
					"name": "Claude Sonnet 4.6 (Vertex)",
					"reasoning": true,
					"tool_call": true,
					"limit": {"context": 200000, "output": 64000}
				},
				"claude-3-7-sonnet@20250219": {
					"id": "claude-3-7-sonnet@20250219",
					"name": "Claude 3.7 Sonnet (Vertex)"
				}
			}
		}
	}`

	t.Run(
		"Should map Vertex catalogs to built-in claude and gemini without mixing non-Vertex rows",
		func(t *testing.T) {
			t.Parallel()

			server := modelsDevServer(t, http.StatusOK, catalogPayload)
			source := newModelsDevVertexTestSource(t, server.URL, map[string]compozyconfig.ProviderConfig{
				"claude": {
					Vertex: &compozyconfig.ProviderVertexConfig{
						Project:  "gcp-proj",
						Location: "us-east5",
					},
				},
				"gemini": {
					Vertex: &compozyconfig.ProviderVertexConfig{
						Project:  "gcp-proj",
						Location: "us-central1",
					},
				},
			})

			claudeRows, err := source.ListModels(
				testutil.Context(t),
				ListOptions{ProviderID: "claude", Refresh: true, Now: testTime(0)},
			)
			if err != nil {
				t.Fatalf("ListModels(claude) error = %v", err)
			}
			if got, want := rowModelIDs(claudeRows), []string{
				"claude-3-7-sonnet@20250219",
				"claude-sonnet-4-6@default",
			}; !slices.Equal(got, want) {
				t.Fatalf("claude Vertex rows = %v, want %v", got, want)
			}

			geminiRows, err := source.ListModels(
				testutil.Context(t),
				ListOptions{ProviderID: "gemini", Now: testTime(0)},
			)
			if err != nil {
				t.Fatalf("ListModels(gemini) error = %v", err)
			}
			if got, want := rowModelIDs(geminiRows), []string{"gemini-2.5-pro"}; !slices.Equal(got, want) {
				t.Fatalf("gemini Vertex rows = %v, want %v", got, want)
			}
		},
	)

	t.Run("Should map Vertex catalogs to overlays while keeping non-Vertex built-ins unchanged", func(t *testing.T) {
		t.Parallel()

		server := modelsDevServer(t, http.StatusOK, catalogPayload)
		source := newModelsDevVertexTestSource(t, server.URL, map[string]compozyconfig.ProviderConfig{
			"claude-vertex": {
				RuntimeProvider: "claude",
				Vertex: &compozyconfig.ProviderVertexConfig{
					Project:  "gcp-proj",
					Location: "global",
				},
			},
			"gemini-vertex": {
				RuntimeProvider: "gemini",
				Vertex: &compozyconfig.ProviderVertexConfig{
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: "env:GOOGLE_API_KEY",
				},
			},
		})

		providerIDs := source.ProviderIDs()
		if !slices.Contains(providerIDs, "claude-vertex") || !slices.Contains(providerIDs, "gemini-vertex") {
			t.Fatalf("ProviderIDs() = %v, want claude-vertex and gemini-vertex included", providerIDs)
		}

		claudeDirect, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "claude", Refresh: true, Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(claude) error = %v", err)
		}
		if got, want := rowModelIDs(claudeDirect), []string{"claude-direct-only"}; !slices.Equal(got, want) {
			t.Fatalf("non-Vertex claude rows = %v, want %v", got, want)
		}

		geminiDirect, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(gemini) error = %v", err)
		}
		if got, want := rowModelIDs(geminiDirect), []string{"gemini-direct-only"}; !slices.Equal(got, want) {
			t.Fatalf("non-Vertex gemini rows = %v, want %v", got, want)
		}

		claudeVertex, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "claude-vertex", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(claude-vertex) error = %v", err)
		}
		if got, want := rowModelIDs(claudeVertex), []string{
			"claude-3-7-sonnet@20250219",
			"claude-sonnet-4-6@default",
		}; !slices.Equal(got, want) {
			t.Fatalf("claude-vertex rows = %v, want %v", got, want)
		}

		geminiVertex, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini-vertex", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(gemini-vertex) error = %v", err)
		}
		if got, want := rowModelIDs(geminiVertex), []string{"gemini-2.5-pro"}; !slices.Equal(got, want) {
			t.Fatalf("gemini-vertex rows = %v, want %v", got, want)
		}
	})

	t.Run("Should map Vertex catalog to both built-in and overlay and respect disabled Vertex", func(t *testing.T) {
		t.Parallel()

		server := modelsDevServer(t, http.StatusOK, catalogPayload)
		source := newModelsDevVertexTestSource(t, server.URL, map[string]compozyconfig.ProviderConfig{
			"claude": {
				Vertex: &compozyconfig.ProviderVertexConfig{
					Project:  "gcp-proj",
					Location: "us-east5",
				},
			},
			"claude-vertex": {
				RuntimeProvider: "claude",
				Vertex: &compozyconfig.ProviderVertexConfig{
					Project:  "gcp-proj-2",
					Location: "global",
				},
			},
			"gemini": {
				Vertex: &compozyconfig.ProviderVertexConfig{
					Enabled:  new(false),
					Project:  "saved-project",
					Location: "us-central1",
				},
			},
		})

		claudeRows, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "claude", Refresh: true, Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(claude) error = %v", err)
		}
		overlayRows, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "claude-vertex", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(claude-vertex) error = %v", err)
		}
		wantClaude := []string{"claude-3-7-sonnet@20250219", "claude-sonnet-4-6@default"}
		if got := rowModelIDs(claudeRows); !slices.Equal(got, wantClaude) {
			t.Fatalf("claude rows = %v, want %v", got, wantClaude)
		}
		if got := rowModelIDs(overlayRows); !slices.Equal(got, wantClaude) {
			t.Fatalf("claude-vertex rows = %v, want %v", got, wantClaude)
		}

		geminiRows, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(gemini) error = %v", err)
		}
		if got, want := rowModelIDs(geminiRows), []string{"gemini-direct-only"}; !slices.Equal(got, want) {
			t.Fatalf("disabled-vertex gemini rows = %v, want %v", got, want)
		}
	})
}

func TestParseClaudeModelRowsVertex(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve exact Vertex Anthropic model IDs including @ suffixes", func(t *testing.T) {
		t.Parallel()

		modelsCfg := compozyconfig.ProviderModelsConfig{
			Curated: []compozyconfig.ProviderModelConfig{
				{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6"},
				{ID: "claude-opus-4-6", DisplayName: "Claude Opus 4.6"},
			},
		}
		option := acp.SessionConfigOption{
			ID:             "model",
			Category:       "model",
			Kind:           acp.SessionConfigOptionKindSelect,
			CurrentValueID: "claude-sonnet-4-6@default",
			Values: []acp.SessionConfigOptionValue{
				{Value: "claude-sonnet-4-6@default", Label: "Sonnet 4.6"},
				{Value: "claude-sonnet-4-6@default[1m]", Label: "Sonnet 4.6 (1M)"},
				{Value: "claude-3-7-sonnet@20250219", Label: "Sonnet 3.7"},
				{Value: "claude-opus-4-6", Label: "Opus 4.6"},
			},
		}

		rows := parseClaudeModelRows("claude-vertex", modelsCfg, option, testTime(0))
		if got, want := rowModelIDs(rows), []string{
			"claude-3-7-sonnet@20250219",
			"claude-opus-4-6",
			"claude-sonnet-4-6@default",
		}; !slices.Equal(got, want) {
			t.Fatalf("rowModelIDs = %v, want %v", got, want)
		}

		sonnetDefault := requireModelRow(t, rows, "claude-sonnet-4-6@default")
		assertClaudeTransportBinding(t, sonnetDefault, "claude-sonnet-4-6@default")
		assertClaudeTransportBinding(t, sonnetDefault, "claude-sonnet-4-6@default[1m]")
		if !sonnetDefault.ExplicitlyCurated {
			t.Fatal("claude-sonnet-4-6@default ExplicitlyCurated = false, want true")
		}
		if sonnetDefault.Featured == nil || *sonnetDefault.Featured {
			t.Fatalf("claude-sonnet-4-6@default Featured = %v, want false for exact ID", sonnetDefault.Featured)
		}

		sonnet37 := requireModelRow(t, rows, "claude-3-7-sonnet@20250219")
		assertClaudeTransportBinding(t, sonnet37, "claude-3-7-sonnet@20250219")
		if sonnet37.DisplayName != "Sonnet 3.7" {
			t.Fatalf("DisplayName = %q, want Sonnet 3.7", sonnet37.DisplayName)
		}

		opus := requireModelRow(t, rows, "claude-opus-4-6")
		assertClaudeTransportBinding(t, opus, "claude-opus-4-6")
	})

	t.Run("Should keep non-Vertex Claude alias resolution intact", func(t *testing.T) {
		t.Parallel()

		modelsCfg := compozyconfig.ProviderModelsConfig{
			Curated: []compozyconfig.ProviderModelConfig{
				{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6"},
			},
		}
		option := acp.SessionConfigOption{
			ID:       "model",
			Category: "model",
			Kind:     acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{
				{Value: "sonnet", Label: "Sonnet 4.6"},
				{Value: "claude-sonnet-4-6", Label: "Sonnet 4.6"},
			},
		}

		rows := parseClaudeModelRows("claude", modelsCfg, option, testTime(0))
		row := requireSingleRow(t, rows)
		if row.ModelID != "claude-sonnet-4-6" {
			t.Fatalf("ModelID = %q, want claude-sonnet-4-6", row.ModelID)
		}
		assertClaudeTransportBinding(t, row, "sonnet")
		assertClaudeTransportBinding(t, row, "claude-sonnet-4-6")
		if row.Featured == nil || !*row.Featured {
			t.Fatalf("Featured = %v, want true when alias maps to curated release", row.Featured)
		}
	})
}

func TestLiveProviderSourceVertexDiscoveryEnv(t *testing.T) {
	t.Parallel()

	t.Run("Should inject Claude Vertex env and credentials_file_ref under native_cli auth mode", func(t *testing.T) {
		t.Parallel()

		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{
				{
					ID:             "model",
					Category:       "model",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: "claude-sonnet-4-6@default",
					Values: []acp.SessionConfigOptionValue{
						{Value: "claude-sonnet-4-6@default", Label: "Sonnet 4.6"},
					},
				},
			},
		}
		provider := compozyconfig.ProviderConfig{
			Command:         "claude-acp",
			RuntimeProvider: "claude",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:            "gcp-claude-proj",
				Location:           "us-east5",
				Auth:               compozyconfig.ProviderVertexAuthADC,
				CredentialsFileRef: "env:VERTEX_SA_JSON",
			},
		}
		source := newLiveSourceForTest(t, "claude-vertex", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{
				"PATH=/bin",
				"ANTHROPIC_API_KEY=ambient-direct-key",
			},
			SecretResolver: mapSecretResolver{
				"env:VERTEX_SA_JSON": "/secure/vertex-sa.json",
			},
			ACPProbe: probe,
		})

		rows, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "claude-vertex", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		row := requireSingleRow(t, rows)
		if row.ProviderID != "claude-vertex" || row.ModelID != "claude-sonnet-4-6@default" {
			t.Fatalf("row = %#v, want claude-vertex/claude-sonnet-4-6@default", row)
		}

		req := probe.singleRequest(t)
		if got := firstEnvValue(req.Env, "CLAUDE_CODE_USE_VERTEX"); got != "1" {
			t.Fatalf("CLAUDE_CODE_USE_VERTEX = %q, want 1", got)
		}
		if got := firstEnvValue(req.Env, "ANTHROPIC_VERTEX_PROJECT_ID"); got != "gcp-claude-proj" {
			t.Fatalf("ANTHROPIC_VERTEX_PROJECT_ID = %q, want gcp-claude-proj", got)
		}
		if got := firstEnvValue(req.Env, "CLOUD_ML_REGION"); got != "us-east5" {
			t.Fatalf("CLOUD_ML_REGION = %q, want us-east5", got)
		}
		if got := firstEnvValue(req.Env, "GOOGLE_APPLICATION_CREDENTIALS"); got != "/secure/vertex-sa.json" {
			t.Fatalf("GOOGLE_APPLICATION_CREDENTIALS = %q, want /secure/vertex-sa.json", got)
		}
		if got := firstEnvValue(req.Env, "ANTHROPIC_API_KEY"); got != "" {
			t.Fatalf("ANTHROPIC_API_KEY = %q, want unset", got)
		}
	})

	t.Run("Should inject Gemini Vertex Express GOOGLE_API_KEY under native_cli auth mode", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "vault:providers/gemini-vertex/api-key",
			},
		}
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{
				"PATH=/bin",
				"GEMINI_API_KEY=stale-gemini-key",
				"GOOGLE_APPLICATION_CREDENTIALS=/stale/adc.json",
			},
			SecretResolver: mapSecretResolver{
				"vault:providers/gemini-vertex/api-key": "vertex-express-key",
			},
		})

		env, err := source.discoveryEnv(testutil.Context(t), provider)
		if err != nil {
			t.Fatalf("discoveryEnv() error = %v", err)
		}
		if got := firstEnvValue(env, "GOOGLE_GENAI_USE_VERTEXAI"); got != "true" {
			t.Fatalf("GOOGLE_GENAI_USE_VERTEXAI = %q, want true", got)
		}
		if got := firstEnvValue(env, "GOOGLE_API_KEY"); got != "vertex-express-key" {
			t.Fatalf("GOOGLE_API_KEY = %q, want vertex-express-key", got)
		}
		if got := firstEnvValue(env, "GEMINI_API_KEY"); got != "" {
			t.Fatalf("GEMINI_API_KEY = %q, want unset", got)
		}
		if got := firstEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS"); got != "" {
			t.Fatalf("GOOGLE_APPLICATION_CREDENTIALS = %q, want unset", got)
		}
	})
}

func TestLiveProviderSourceGeminiVertex(t *testing.T) {
	t.Parallel()

	t.Run("Should target Vertex Express default endpoint and parse publisher model paths", func(t *testing.T) {
		t.Parallel()

		var requestedPath string
		var gotAPIKey string
		server := liveJSONServer(t, func(r *http.Request) string {
			requestedPath = r.URL.Path
			gotAPIKey = r.Header.Get("x-goog-api-key")
			return `{"publisherModels":[` +
				`{"name":"publishers/google/models/gemini-2.5-pro","displayName":"Gemini 2.5 Pro",` +
				`"inputTokenLimit":1048576,"outputTokenLimit":65536,` +
				`"supportedGenerationMethods":["generateContent"]},` +
				`{"name":"projects/gcp-proj/locations/us-central1/publishers/google/models/gemini-2.5-flash"}` +
				`]}`
		})

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:GOOGLE_API_KEY",
			},
		}
		defaultSource := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:GOOGLE_API_KEY": "express-secret"},
		})
		target, err := defaultSource.discoveryTarget(provider)
		if err != nil {
			t.Fatalf("discoveryTarget() error = %v", err)
		}
		if target.kind != liveDiscoveryHTTP {
			t.Fatalf("target.kind = %q, want %q", target.kind, liveDiscoveryHTTP)
		}
		if target.endpoint != geminiVertexExpressDefaultEndpoint {
			t.Fatalf("target.endpoint = %q, want %q", target.endpoint, geminiVertexExpressDefaultEndpoint)
		}

		// Point BaseURL at the test server to verify default endpoint path, auth header, and payload parsing.
		provider.BaseURL = server.URL
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin", "GEMINI_API_KEY=must-not-be-used"},
			SecretResolver: mapSecretResolver{"env:GOOGLE_API_KEY": "express-secret"},
		})

		rows, err := source.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini-vertex", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if requestedPath != "/v1beta1/publishers/google/models" {
			t.Fatalf("requested path = %q, want /v1beta1/publishers/google/models", requestedPath)
		}
		if gotAPIKey != "express-secret" {
			t.Fatalf("x-goog-api-key = %q, want express-secret", gotAPIKey)
		}
		if got, want := rowModelIDs(rows), []string{"gemini-2.5-flash", "gemini-2.5-pro"}; !slices.Equal(got, want) {
			t.Fatalf("rowModelIDs = %v, want %v", got, want)
		}
		pro := requireModelRow(t, rows, "gemini-2.5-pro")
		if pro.DisplayName != "Gemini 2.5 Pro" {
			t.Fatalf("pro.DisplayName = %q, want Gemini 2.5 Pro", pro.DisplayName)
		}
		if pro.MaxInputTokens == nil || *pro.MaxInputTokens != 1048576 {
			t.Fatalf("pro.MaxInputTokens = %v, want 1048576", pro.MaxInputTokens)
		}
		flash := requireModelRow(t, rows, "gemini-2.5-flash")
		if flash.DisplayName != "gemini-2.5-flash" {
			t.Fatalf("flash.DisplayName = %q, want gemini-2.5-flash", flash.DisplayName)
		}
	})

	t.Run("Should preserve provider/model IDs while stripping Vertex publisher prefixes", func(t *testing.T) {
		t.Parallel()

		payload := []byte(`{"models":[` +
			`{"name":"publishers/google/models/gemini-2.5-pro"},` +
			`{"id":"google/gemini-2.5-pro"},` +
			`{"id":"anthropic/claude-sonnet-4-6"}` +
			`]}`)
		rows, err := parseLiveModelPayload("openrouter", payload, testTime(0))
		if err != nil {
			t.Fatalf("parseLiveModelPayload() error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{
			"anthropic/claude-sonnet-4-6",
			"gemini-2.5-pro",
			"google/gemini-2.5-pro",
		}; !slices.Equal(got, want) {
			t.Fatalf("rowModelIDs = %v, want %v", got, want)
		}
	})

	t.Run("Should disable Gemini Vertex ADC live HTTP discovery and fall back to models.dev", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj",
				Location: "us-central1",
				Auth:     compozyconfig.ProviderVertexAuthADC,
			},
		}
		liveSource := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})

		if _, err := liveSource.discoveryTarget(provider); !errors.Is(err, ErrSourceDisabled) {
			t.Fatalf("discoveryTarget(gemini ADC) error = %v, want ErrSourceDisabled", err)
		}
		if err := liveSource.DiscoveryPreflight(testutil.Context(t)); !errors.Is(err, ErrSourceDisabled) {
			t.Fatalf("DiscoveryPreflight(gemini ADC) error = %v, want ErrSourceDisabled", err)
		}
		if _, err := liveSource.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini", Now: testTime(0)},
		); !errors.Is(err, ErrSourceDisabled) {
			t.Fatalf("ListModels(gemini ADC) error = %v, want ErrSourceDisabled", err)
		}

		server := modelsDevServer(t, http.StatusOK, `{
			"google-vertex": {
				"id": "google-vertex",
				"models": {
					"gemini-2.5-pro": {"id": "gemini-2.5-pro", "name": "Gemini 2.5 Pro"}
				}
			}
		}`)
		modelsDev := newModelsDevVertexTestSource(t, server.URL, map[string]compozyconfig.ProviderConfig{
			"gemini": provider,
		})
		service := newTestService(t, newMemoryStore(), []Source{liveSource, modelsDev})

		statuses, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "gemini", Force: true, Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("Refresh(gemini ADC) error = %v", err)
		}
		liveStatus := requireStatus(t, statuses, SourceKindProviderLiveID("gemini"))
		if liveStatus.RefreshState != RefreshStateDisabled {
			t.Fatalf("live RefreshState = %q, want %q", liveStatus.RefreshState, RefreshStateDisabled)
		}
		if strings.TrimSpace(liveStatus.LastError) != "" {
			t.Fatalf("live LastError = %q, want empty", liveStatus.LastError)
		}

		models, err := service.ListModels(
			testutil.Context(t),
			ListOptions{ProviderID: "gemini", Now: testTime(0)},
		)
		if err != nil {
			t.Fatalf("ListModels(gemini ADC service) error = %v", err)
		}
		model := requireSingleModel(t, models)
		if model.ProviderID != "gemini" || model.ModelID != "gemini-2.5-pro" {
			t.Fatalf("model = %#v, want gemini/gemini-2.5-pro", model)
		}
	})

	t.Run("Should allow custom discovery endpoint on Gemini Vertex ADC", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj",
				Location: "us-central1",
				Auth:     compozyconfig.ProviderVertexAuthADC,
			},
			Models: compozyconfig.ProviderModelsConfig{
				Discovery: compozyconfig.ProviderModelsDiscoveryConfig{
					Endpoint: "https://models.internal.example/v1/models",
				},
			},
		}
		source := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})
		target, err := source.discoveryTarget(provider)
		if err != nil {
			t.Fatalf("discoveryTarget(custom endpoint) error = %v", err)
		}
		if target.kind != liveDiscoveryHTTP || target.endpoint != "https://models.internal.example/v1/models" {
			t.Fatalf("target = %#v, want custom HTTP endpoint", target)
		}
	})

	t.Run("Should detect Vertex config changes in ReplaceProvider and CatalogExecutionFingerprint", func(t *testing.T) {
		t.Parallel()

		base := compozyconfig.BuiltinProviders()["claude"]
		source := newLiveSourceForTest(t, "claude", base, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})
		beforeFP, err := source.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint(before) error = %v", err)
		}

		withVertex := compozyconfig.CloneProviderConfig(base)
		withVertex.Vertex = &compozyconfig.ProviderVertexConfig{
			Project:  "gcp-proj",
			Location: "us-east5",
		}
		if changed := source.ReplaceProvider(withVertex); !changed {
			t.Fatal("ReplaceProvider(vertex enabled) = false, want true")
		}
		afterFP, err := source.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint(after) error = %v", err)
		}
		if beforeFP == afterFP {
			t.Fatalf("CatalogExecutionFingerprint did not change when Vertex config was enabled (%s)", beforeFP)
		}
	})
}

func newModelsDevVertexTestSource(
	t *testing.T,
	endpoint string,
	providers map[string]compozyconfig.ProviderConfig,
) *ModelsDevSource {
	t.Helper()

	enabled := true
	source, err := NewModelsDevSource(providers, compozyconfig.ModelsDevSourceConfig{
		Enabled:  &enabled,
		Endpoint: endpoint,
		TTL:      "1h",
		Timeout:  "1s",
	})
	if err != nil {
		t.Fatalf("NewModelsDevSource() error = %v", err)
	}
	return source
}
