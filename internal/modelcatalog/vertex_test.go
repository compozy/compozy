package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	shellquote "github.com/kballard/go-shellquote"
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

	t.Run("Should project the same ambient or gcloud ADC file into discovery as into a session", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "application_default_credentials.json")
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex:          &compozyconfig.ProviderVertexConfig{Project: "example", Location: "global"},
		}
		for _, env := range [][]string{{"CLOUDSDK_CONFIG=" + dir}, {"GOOGLE_APPLICATION_CREDENTIALS=" + path}} {
			source := newLiveSourceForTest(
				t,
				"gemini-vertex",
				provider,
				&LiveProviderSourcesConfig{BaseEnv: env, WorkingDir: dir},
			)
			registered := ""
			child, err := source.discoveryEnv(
				t.Context(),
				provider,
				"", source.workingDir,
				func(value string) { registered = value },
			)
			if err != nil || firstEnvValue(child, "GOOGLE_APPLICATION_CREDENTIALS") != path || registered != path {
				t.Fatalf("discovery ADC path or redaction registration missing: %v", err)
			}
		}
	})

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

	t.Run("Should inject the bound Gemini Vertex Express key", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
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

		env, err := source.discoveryEnv(testutil.Context(t), provider, "", source.workingDir)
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

	for _, auth := range []compozyconfig.ProviderVertexAuth{compozyconfig.ProviderVertexAuthADC, compozyconfig.ProviderVertexAuthAPIKey} {
		t.Run("Should discover Gemini Vertex advertised ACP models using "+string(auth), func(t *testing.T) {
			t.Parallel()
			provider := compozyconfig.ProviderConfig{RuntimeProvider: "gemini", Command: "gemini --acp",
				Vertex: &compozyconfig.ProviderVertexConfig{Project: "gcp-proj", Location: "us-central1", Auth: auth}}
			targetEnv, ref, value := "GOOGLE_APPLICATION_CREDENTIALS", "env:ADC_FILE", "/bound/service-account.json"
			if auth == compozyconfig.ProviderVertexAuthAPIKey {
				targetEnv, ref, value = "GOOGLE_API_KEY", "env:EXPRESS_KEY", "express-secret"
				provider.Vertex.APIKeyRef = ref
			} else {
				provider.Vertex.CredentialsFileRef = ref
			}
			probe := &fakeACPModelProbe{
				options: []acp.SessionConfigOption{
					{
						ID:             "model",
						Category:       "model",
						Kind:           acp.SessionConfigOptionKindSelect,
						ReadOnly:       true,
						CurrentValueID: "gemini-2.5-pro",
						Values: []acp.SessionConfigOptionValue{
							{Value: "gemini-2.5-pro", Label: "Gemini Pro"},
							{Value: "gemini-2.5-flash", Label: "Gemini Flash"},
						},
					},
				},
			}
			source := newLiveSourceForTest(
				t,
				"gemini-vertex",
				provider,
				&LiveProviderSourcesConfig{
					BaseEnv:        []string{"PATH=/bin", "GEMINI_API_KEY=consumer-key"},
					SecretResolver: mapSecretResolver{ref: value},
					ACPProbe:       probe,
				},
			)
			target, err := source.discoveryTarget(provider)
			if err != nil || target.kind != liveDiscoveryACP || target.command != provider.Command ||
				target.endpoint != "" {
				t.Fatalf("target = %#v, %v", target, err)
			}
			rows, err := source.ListModels(t.Context(), ListOptions{Now: testTime(0)})
			if err != nil {
				t.Fatal(err)
			}
			if got := rowModelIDs(rows); !slices.Equal(got, []string{"gemini-2.5-flash", "gemini-2.5-pro"}) {
				t.Fatalf("models = %v", got)
			}
			request := probe.singleRequest(t)
			if firstEnvValue(request.Env, targetEnv) != value || firstEnvValue(request.Env, "GEMINI_API_KEY") != "" ||
				firstEnvValue(request.Env, "GOOGLE_GENAI_USE_VERTEXAI") != "true" {
				t.Fatalf("Vertex launch environment was not projected")
			}
			if request.ProviderConfig == nil ||
				request.ProviderConfig.VertexRuntimeFamily(request.ProviderID) != "gemini" {
				t.Fatal("ACP inspection lost Vertex configuration")
			}
		})
	}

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

	t.Run("Should reject API-key HTTP discovery on Gemini Vertex ADC", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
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
		_, err := source.discoveryTarget(provider)
		if err == nil || !strings.Contains(err.Error(), "requires the Gemini ACP command") {
			t.Fatalf("error = %v", err)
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

// Invariants: catalog credentials follow the requesting profile and diagnostics outlive redaction leases.
func TestVertexDiscoveryCredentials(t *testing.T) {
	t.Parallel()
	t.Run("Should bind ADC and ACP discovery to the registered workspace and reject stale roots", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		unknown := errors.New("unknown workspace")
		path := filepath.Join(root, "adc.json")
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{{Value: "gemini-2.5-pro"}},
		}}}
		source := newLiveSourceForTest(t, "gemini-vertex", compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini", Command: "gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{Project: "example", Location: "global"},
		}, &LiveProviderSourcesConfig{
			BaseEnv:    []string{"GOOGLE_APPLICATION_CREDENTIALS=adc.json"},
			WorkingDir: t.TempDir(), ACPProbe: probe,
			WorkspaceDir: func(_ context.Context, id string) (string, error) {
				if id != "team" {
					return "", unknown
				}
				return root, nil
			},
		})
		scope := CatalogExecutionContext{Scope: ExecutionScopeWorkspace, ProfileID: "default", WorkspaceID: "team"}
		fingerprint, err := source.ScopedCatalogExecutionFingerprint(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		scope.CommandFingerprint = fingerprint
		if _, err := source.ListModels(t.Context(), ListOptions{ExecutionContext: scope}); err != nil {
			t.Fatal(err)
		}
		request := probe.singleRequest(t)
		if request.Cwd != root || firstEnvValue(request.Env, "GOOGLE_APPLICATION_CREDENTIALS") != path {
			t.Fatal("discovery did not use the workspace for both ADC and ACP")
		}
		root = t.TempDir()
		if _, err := source.ListModels(
			t.Context(),
			ListOptions{ExecutionContext: scope},
		); err == nil ||
			!strings.Contains(err.Error(), "workspace changed during refresh") {
			t.Fatalf("expected stale workspace fingerprint rejection, got %v", err)
		}
		scope.WorkspaceID = "unknown"
		if err := source.ScopedDiscoveryPreflight(t.Context(), scope); !errors.Is(err, unknown) {
			t.Fatalf("expected workspace resolution failure, got %v", err)
		}
		probe.singleRequest(t)
	})
	for _, profile := range []string{"default", "research"} {
		t.Run("Should use the effective Vertex credential for "+profile, func(t *testing.T) {
			t.Parallel()
			ref := "vault:providers/gemini-vertex/vertex_api_key"
			profileRef := "vault:profiles/research/providers/gemini-vertex/vertex_api_key"
			resolver := catalogProfileSecrets{
				mapSecretResolver{ref: "user-express-secret", profileRef: "profile-express-secret"},
			}
			provider := compozyconfig.ProviderConfig{
				RuntimeProvider: "gemini",
				Command:         "gemini --experimental-acp",
				Vertex: &compozyconfig.ProviderVertexConfig{
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: ref,
				},
			}
			probe := &fakeACPModelProbe{
				options: []acp.SessionConfigOption{
					{
						ID:       "model",
						Category: "model",
						Kind:     acp.SessionConfigOptionKindSelect,
						Values:   []acp.SessionConfigOptionValue{{Value: "gemini-2.5-pro"}},
					},
				},
			}
			source := newLiveSourceForTest(
				t,
				"gemini-vertex",
				provider,
				&LiveProviderSourcesConfig{
					BaseEnv:        []string{"PATH=/bin"},
					SecretResolver: resolver,
					ACPProbe:       probe,
					ProfileNames:   catalogProfileNames{"opaque-default": "default", "opaque-research": "research"},
				},
			)
			_, err := source.ListModels(
				t.Context(),
				ListOptions{
					ExecutionContext: CatalogExecutionContext{
						Scope:     ExecutionScopeProfile,
						ProfileID: "opaque-" + profile,
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			want := "user-express-secret"
			if profile == "research" {
				want = "profile-express-secret"
			}
			if got := firstEnvValue(probe.singleRequest(t).Env, "GOOGLE_API_KEY"); got != want {
				t.Fatalf("credential = %q, want selected profile", got)
			}
		})
	}
	for _, secret := range []string{"/private/tenant-unique-credential-file.json", "q7.json"} {
		t.Run(
			"Should redact a resolved ADC path after discovery releases its registration for "+filepath.Base(secret),
			func(t *testing.T) {
				t.Parallel()
				provider := compozyconfig.ProviderConfig{
					RuntimeProvider: "gemini", Command: "gemini --acp",
					Vertex: &compozyconfig.ProviderVertexConfig{
						Project:            "proj",
						Location:           "global",
						CredentialsFileRef: "env:ADC",
					},
					Models: compozyconfig.ProviderModelsConfig{
						Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Command: "catalog-command"},
					},
				}
				probe := &fakeACPModelProbe{err: errors.New("cannot open " + secret)}
				source := newLiveSourceForTest(
					t,
					"gemini-vertex",
					provider,
					&LiveProviderSourcesConfig{
						SecretResolver: mapSecretResolver{"env:ADC": secret},
						ACPProbe:       probe,
					},
				)
				_, err := source.ListModels(t.Context(), ListOptions{})
				if req := probe.singleRequest(t); req.Command != provider.Command {
					t.Fatal("Vertex ADC reached a direct discovery command")
				}
				if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[REDACTED]") {
					t.Fatalf("diagnostic = %v", err)
				}
			},
		)
	}
	t.Run("Should persist missing bound credentials as auth required", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:MISSING",
			},
		}
		source := newLiveSourceForTest(
			t,
			"gemini-vertex",
			provider,
			&LiveProviderSourcesConfig{SecretResolver: mapSecretResolver{}},
		)
		service := newTestService(t, newMemoryStore(), []Source{source})
		statuses, err := service.Refresh(t.Context(), RefreshOptions{Force: true, Now: testTime(0)})
		if err == nil || !errors.Is(err, vault.ErrMissingSecret) {
			t.Fatalf("refresh error = %v", err)
		}
		if got := requireStatus(t, statuses, source.ID()).FailureReason(); got != "auth_required" {
			t.Fatalf("reason = %q", got)
		}
	})
}

type catalogProfileSecrets struct{ mapSecretResolver }

func (s catalogProfileSecrets) GetMetadata(_ context.Context, ref string) (vault.Metadata, error) {
	_, ok := s.mapSecretResolver[ref]
	return vault.Metadata{Present: ok}, nil
}

func vertexTLSServer(t *testing.T, body func(*http.Request) string) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := fmt.Fprint(w, body(req)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestVertexHTTPPagination(t *testing.T) {
	t.Parallel()
	for _, failure := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should publish only complete publisher model pages with failure %t", failure),
			func(t *testing.T) {
				t.Parallel()
				var secondPage atomic.Bool
				server := vertexTLSServer(t, func(r *http.Request) string {
					if r.Header.Get("x-goog-api-key") != "express-secret" {
						t.Error("page missing credential")
					}
					switch r.URL.Query().Get("pageToken") {
					case "next":
						secondPage.Store(true)
						if failure {
							return `{"publisherModels":invalid}`
						}
						return `{"nextPageToken":"more"}`
					case "more":
						return `{"publisherModels":[{"name":"gemini-pro"},{"name":"gemini-flash"}],"nextPageToken":"end"}`
					case "end":
						return `{}`
					}
					return `{"publisherModels":[{"name":"publishers/google/models/gemini-pro"}],"nextPageToken":"next"}`
				})
				provider := compozyconfig.ProviderConfig{
					RuntimeProvider: "gemini",
					Vertex: &compozyconfig.ProviderVertexConfig{
						Auth:                     compozyconfig.ProviderVertexAuthAPIKey,
						APIKeyRef:                "env:KEY",
						ExpressDiscoveryEndpoint: strings.Replace(server.URL, "https://", "HTTPS://", 1),
					},
				}
				source := newLiveSourceForTest(
					t,
					"gemini-vertex",
					provider,
					&LiveProviderSourcesConfig{
						HTTPClient:     server.Client(),
						SecretResolver: mapSecretResolver{"env:KEY": "express-secret"},
					},
				)
				rows, err := source.ListModels(t.Context(), ListOptions{Now: testTime(0)})
				if failure {
					if !secondPage.Load() || err == nil ||
						!strings.Contains(err.Error(), "did not contain model rows") ||
						len(rows) != 0 {
						t.Fatalf("partial rows published: %v, %v", rows, err)
					}
					return
				}
				if err != nil || !slices.Equal(rowModelIDs(rows), []string{"gemini-flash", "gemini-pro"}) {
					t.Fatalf("rows = %v, %v", rowModelIDs(rows), err)
				}
			},
		)
	}
}

type failingVertexHistoryStore struct{ *memoryStore }

func (s *failingVertexHistoryStore) ListRows(ctx context.Context, opts ListOptions) ([]ModelRow, error) {
	if opts.ProviderID == "gemini" && opts.SourceID == SourceIDModelsDev {
		return nil, errors.New("history unavailable")
	}
	return s.memoryStore.ListRows(ctx, opts)
}

func TestModelsDevVertexReload(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a permanent failure only when the enrichment route matches", func(t *testing.T) {
		t.Parallel()
		previous := SourceStatus{
			RefreshState: RefreshStateFailed,
			LastRefresh:  testTime(1),
			LastError:    "invalid endpoint",
		}
		current := previous
		current.EnrichmentRoute = "gemini"
		if unchangedPermanentFailure(previous, current) || !unchangedPermanentFailure(current, current) {
			t.Fatal("permanent failure reuse did not respect route identity")
		}
	})
	t.Run("Should invalidate fresh empty enrichment after the backend changes", func(t *testing.T) {
		t.Parallel()
		vertex := newModelsDevVertexTestSource(t, "https://example.invalid", map[string]compozyconfig.ProviderConfig{
			"gemini": {Vertex: &compozyconfig.ProviderVertexConfig{Project: "test", Location: "global"}},
		})
		direct := newModelsDevVertexTestSource(t, "https://example.invalid", nil)
		status := sourceStatus(
			&sourceRefreshSnapshot{Source: vertex},
			"gemini",
			testTime(0),
			0,
			false,
			"",
			RefreshStateSucceeded,
		)
		if status.EnrichmentRoute != "gemini" || !compatibleEnrichmentStatus(vertex, status) ||
			compatibleEnrichmentStatus(direct, status) {
			t.Fatalf("empty Vertex status lost its route: %#v", status)
		}
	})
	t.Run("Should invalidate positive status for a removed direct provider", func(t *testing.T) {
		t.Parallel()
		status := SourceStatus{ProviderID: "google-vertex", RowCount: 1}
		before := newModelsDevVertexTestSource(
			t,
			"https://example.invalid",
			map[string]compozyconfig.ProviderConfig{"google-vertex": {Command: "custom"}},
		)
		after := newModelsDevVertexTestSource(t, "https://example.invalid", nil)
		if !compatibleEnrichmentStatus(before, status) || compatibleEnrichmentStatus(after, status) {
			t.Fatal("nonempty status ignored provider membership")
		}
	})
	t.Run("Should replace still-fresh direct enrichment when a cold restart selects Vertex", func(t *testing.T) {
		t.Parallel()
		server := modelsDevServer(
			t,
			http.StatusOK,
			`{"google":{"models":{"direct":{"id":"direct"}}},"google-vertex":{"models":{"vertex":{"id":"vertex"}}}}`,
		)
		store := newMemoryStore()
		old := newTestService(t, store, []Source{newModelsDevVertexTestSource(t, server.URL, nil)})
		if _, err := old.Refresh(
			t.Context(),
			RefreshOptions{ProviderID: "gemini", SourceID: SourceIDModelsDev, Force: true, Now: testTime(0)},
		); err != nil {
			t.Fatal(err)
		}
		enabled := map[string]compozyconfig.ProviderConfig{
			"gemini": {Vertex: &compozyconfig.ProviderVertexConfig{Project: "test", Location: "global"}},
		}
		service := newTestService(t, store, []Source{newModelsDevVertexTestSource(t, server.URL, enabled)})
		statuses, err := service.ListSourceStatus(t.Context(), StatusOptions{ProviderID: "gemini"})
		if err != nil || len(statuses) != 1 || statuses[0].FreshAt(testTime(1)) {
			t.Fatalf("old route still fresh: %v %v", statuses, err)
		}
		rows, err := service.ListModels(
			t.Context(),
			ListOptions{ProviderID: "gemini", SourceID: SourceIDModelsDev, Now: testTime(1), IncludeAll: true},
		)
		if err != nil || len(rows) != 1 || rows[0].ModelID != "vertex" {
			t.Fatalf("refresh after restart: %v %v", rows, err)
		}
	})
	t.Run("Should refuse an incomplete generation after a fallback read fails", func(t *testing.T) {
		t.Parallel()
		store := &failingVertexHistoryStore{newMemoryStore()}
		source := &fakeSource{id: SourceIDModelsDev, kind: SourceKindModelsDev, priority: PriorityModelsDev,
			providers: []string{"claude", "gemini"}, err: errors.New("offline")}
		service := newTestService(t, store, []Source{source})
		plan, err := service.NewRefreshPlan()
		if err != nil {
			t.Fatal(err)
		}
		statuses, err := plan.Refresh(
			t.Context(),
			source,
			RefreshOptions{ExecutionContext: GlobalCatalogExecutionContext(), Force: true},
		)
		if err == nil || !strings.Contains(err.Error(), "history unavailable") || len(statuses) != 0 {
			t.Fatalf("partial generation: %v, %v", statuses, err)
		}
		if err := service.CommitRefreshPlan(
			t.Context(),
			plan,
		); err == nil || !strings.Contains(err.Error(), "history unavailable") ||
			store.replaceCount != 0 {
			t.Fatalf("partial commit: %v", err)
		}
	})
	t.Run(
		"Should reject incompatible enrichment after a cold restart and preserve same-route history",
		func(t *testing.T) {
			t.Parallel()
			server := modelsDevServer(
				t,
				http.StatusOK,
				`{"google":{"models":{"direct":{"id":"direct"}}},"google-vertex":{"models":{"vertex":{"id":"vertex"}}}}`,
			)
			enabled := map[string]compozyconfig.ProviderConfig{
				"gemini": {Vertex: &compozyconfig.ProviderVertexConfig{Project: "test", Location: "global"}},
			}
			for _, providers := range []map[string]compozyconfig.ProviderConfig{nil, enabled} {
				source := newModelsDevVertexTestSource(t, server.URL, providers)
				rows, err := source.ListModels(
					t.Context(),
					ListOptions{ProviderID: "gemini", Refresh: true, Now: testTime(0)},
				)
				if err != nil || len(rows) != 1 {
					t.Fatalf("initial enrichment: %v %v", rows, err)
				}
				same := newModelsDevVertexTestSource(t, server.URL, providers)
				if len(same.filterFallbackRows(rows)) != 1 {
					t.Fatal("lost compatible persisted route")
				}
				other := enabled
				if providers != nil {
					other = nil
				}
				restarted := newModelsDevVertexTestSource(t, server.URL, other)
				if len(restarted.filterFallbackRows(rows)) != 0 {
					t.Fatal("retained stale enrichment from another backend")
				}
			}
		},
	)
	t.Run("Should reproject cached enrichment and preserve the previous generation", func(t *testing.T) {
		t.Parallel()
		server := modelsDevServer(
			t,
			http.StatusOK,
			`{"google":{"models":{"direct":{"id":"direct"}}},"google-vertex":{"models":{"vertex":{"id":"vertex"}}}}`,
		)
		source := newModelsDevVertexTestSource(t, server.URL, nil)
		if _, err := source.ListModels(t.Context(), ListOptions{Refresh: true, Now: testTime(0)}); err != nil {
			t.Fatal(err)
		}
		next, changed := source.CloneWithProviders(
			map[string]compozyconfig.ProviderConfig{
				"gemini":        {Vertex: &compozyconfig.ProviderVertexConfig{Project: "proj", Location: "global"}},
				"google-vertex": {Command: "custom"},
			},
		)
		if !changed {
			t.Fatal("routing change was ignored")
		}
		rows, err := next.ListModels(t.Context(), ListOptions{ProviderID: "gemini", Now: testTime(0).Add(time.Minute)})
		if err != nil || !slices.Equal(rowModelIDs(rows), []string{"vertex"}) {
			t.Fatalf("new rows = %v, %v", rowModelIDs(rows), err)
		}
		rows, err = source.ListModels(t.Context(), ListOptions{ProviderID: "gemini", Now: testTime(0).Add(time.Minute)})
		if err != nil || !slices.Equal(rowModelIDs(rows), []string{"direct"}) {
			t.Fatalf("previous rows = %v, %v", rowModelIDs(rows), err)
		}
		rows, err = next.ListModels(
			t.Context(),
			ListOptions{ProviderID: "google-vertex", Now: testTime(0).Add(time.Minute)},
		)
		if err != nil || !slices.Equal(rowModelIDs(rows), []string{"vertex"}) {
			t.Fatalf("exact-name custom rows = %v, %v", rowModelIDs(rows), err)
		}
	})
}

func TestLiveCatalogFingerprintCompatibility(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the pre Vertex persisted context fingerprint for a direct provider", func(t *testing.T) {
		t.Parallel()
		source := newLiveSourceForTest(
			t,
			"openai",
			compozyconfig.ProviderConfig{},
			&LiveProviderSourcesConfig{WorkingDir: "/catalog"},
		)
		got, err := source.CatalogExecutionFingerprint()
		const previousFingerprint = "a8d494fe34bb24a14528901de23088ded5d984dfaca5c809a32426e262843e4f"
		if err != nil || got != previousFingerprint {
			t.Fatalf("fingerprint = %q, %v; prior snapshots would be unreachable", got, err)
		}
	})
}

type catalogProfileNames map[string]string

func (n catalogProfileNames) ProfileName(_ context.Context, id string) (string, error) {
	name, ok := n[id]
	if !ok {
		return "", fmt.Errorf("unknown profile %q", id)
	}
	return name, nil
}

func TestVertexProfileCatalogIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should separate Vertex families behind the same registered provider and command", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			Command: "common-acp",
			Vertex:  &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
		}
		first := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{})
		provider.RuntimeProvider = "claude"
		second := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{})
		target, err := second.discoveryTarget(provider)
		if err != nil || target.kind != liveDiscoveryACP || second.adapter.parseACPModelRows == nil {
			t.Fatalf("Claude route did not use its ACP adapter: %v, %v", target, err)
		}
		before, err := first.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		after, err := second.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		if before == after || second.CanReuseHistory(first) {
			t.Fatal("different Vertex families shared an execution context or fallback rows")
		}
	})
	t.Run("Should preflight the executable using preserved command assignments", func(t *testing.T) {
		t.Parallel()
		path, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		command := shellquote.Join(
			"HOME=/operator",
			"KEEP=ok",
			"PATH="+filepath.Dir(path),
			filepath.Base(path),
			"--acp",
		)
		team := t.TempDir()
		provider := compozyconfig.ProviderConfig{RuntimeProvider: "gemini", Command: command,
			Vertex:     &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
			SessionEnv: compozyconfig.SessionEnv{"HOME": {Ref: "env:TEAM_HOME", Required: true}},
		}
		source := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{
			SecretResolver: mapSecretResolver{"env:TEAM_HOME": team},
			BaseEnv:        []string{"PATH=" + t.TempDir()}, ACPProbe: &fakeACPModelProbe{},
		})
		if err := source.DiscoveryPreflight(t.Context()); err != nil {
			t.Fatalf("assignment-prefixed preflight: %v", err)
		}
	})
	t.Run("Should preserve only unclaimed command assignments during scoped discovery", func(t *testing.T) {
		t.Parallel()
		team := t.TempDir()
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Command:         "HOME=/operator KEEP=ok gemini --acp",
			Vertex:          &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
			SessionEnv: compozyconfig.SessionEnv{
				"HOME": {Ref: "vault:profiles/research/providers/gemini/team_home", Required: true},
			},
		}
		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{
				{
					ID:       "model",
					Category: "model",
					Kind:     acp.SessionConfigOptionKindSelect,
					Values:   []acp.SessionConfigOptionValue{{Value: "gemini-pro"}},
				},
			},
		}
		source := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{
			SecretResolver: mapSecretResolver{"vault:profiles/research/providers/gemini/team_home": team},
			ProfileNames:   catalogProfileNames{"owner": "research"}, ACPProbe: probe,
		})
		if !source.PreflightUsesProfileCredentials() {
			t.Fatal("profile directory needs scoped preflight")
		}
		scope := CatalogExecutionContext{Scope: ExecutionScopeProfile, ProfileID: "owner"}
		if _, err := source.ListModels(t.Context(), ListOptions{ExecutionContext: scope}); err != nil {
			t.Fatal(err)
		}
		request := probe.singleRequest(t)
		parsed, err := compozyconfig.ParseLaunchCommand(request.Command)
		if err != nil || !slices.Equal(parsed.Environment, []string{"KEEP=ok"}) ||
			firstEnvValue(request.Env, "HOME") != team {
			t.Fatalf("discovery did not preserve selector precedence: %v", err)
		}
	})
	t.Run("Should scope discovery and cached models to the declared ADC directory", func(t *testing.T) {
		t.Parallel()
		team := t.TempDir()
		path := filepath.Join(team, "application_default_credentials.json")
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Command:         "gemini --acp",
			Vertex:          &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
			SessionEnv: compozyconfig.SessionEnv{
				"CLOUDSDK_CONFIG": {Ref: "env:TEAM_DIR", Required: true},
				"UNRELATED":       {Ref: "env:UNRELATED", Required: true},
			},
		}
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"CLOUDSDK_CONFIG=" + t.TempDir(), "GOOGLE_APPLICATION_CREDENTIALS=operator.json"},
			SecretResolver: mapSecretResolver{"env:TEAM_DIR": team},
		})
		env, err := source.discoveryEnv(t.Context(), provider, "", source.workingDir)
		if err != nil || firstEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS") != path ||
			firstEnvValue(env, "CLOUDSDK_CONFIG") != team {
			t.Fatalf("team directory was not selected: %v", err)
		}
		before := liveVertexFingerprint("gemini", provider)
		provider.SessionEnv["CLOUDSDK_CONFIG"] = compozyconfig.SessionEnvBinding{Ref: "env:OTHER_DIR", Required: true}
		if liveVertexFingerprint("gemini", provider) == before {
			t.Fatal("different ADC selectors reused an account partition")
		}
		if _, err := source.discoveryEnv(
			t.Context(),
			provider,
			"", source.workingDir,
		); err == nil ||
			!strings.Contains(err.Error(), "CLOUDSDK_CONFIG") {
			t.Fatalf("missing declared directory: %v", err)
		}
	})
	t.Run("Should isolate unavailable Vertex bindings when reading or refreshing other providers", func(t *testing.T) {
		t.Parallel()
		missing := newLiveSourceForTest(t, "gemini-vertex", compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini", Command: "synthetic-acp",
			Vertex: &compozyconfig.ProviderVertexConfig{APIKeyRef: "vault:providers/gemini-vertex/vertex_api_key"},
		}, &LiveProviderSourcesConfig{
			SecretResolver: catalogProfileSecrets{mapSecretResolver{}}, ProfileNames: catalogProfileNames{},
		})
		openai := &fakeSource{
			id:        SourceKindProviderLiveID("openai"),
			kind:      SourceKindProviderLive,
			priority:  PriorityProviderLive,
			providers: []string{"openai"},
			rows:      []ModelRow{{ProviderID: "openai", ModelID: "model-a", Available: new(true)}},
		}
		service := newTestService(t, newMemoryStore(), []Source{missing, openai})
		scope := CatalogExecutionContext{Scope: ExecutionScopeProfile, ProfileID: "removed-profile"}
		if _, err := service.Refresh(
			t.Context(),
			RefreshOptions{ExecutionContext: scope, ProviderID: "openai", Force: true},
		); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"openai", ""} {
			rows, err := service.ListModels(
				t.Context(),
				ListOptions{ExecutionContext: scope, ProviderID: id, IncludeAll: true},
			)
			if err != nil || len(rows) != 1 || rows[0].ProviderID != "openai" {
				t.Fatalf("list %q: %v, %v", id, rows, err)
			}
			statuses, err := service.ListSourceStatus(
				t.Context(),
				StatusOptions{ExecutionContext: scope, ProviderID: id},
			)
			if err != nil || len(statuses) != 1 || statuses[0].ProviderID != "openai" {
				t.Fatalf("status %q: %v, %v", id, statuses, err)
			}
		}
		if _, err := service.ListModels(
			t.Context(),
			ListOptions{ExecutionContext: scope, ProviderID: "gemini-vertex"},
		); err == nil ||
			!strings.Contains(err.Error(), "unknown profile") {
			t.Fatalf("unverified provider must fail closed: %v", err)
		}
	})
	t.Run(
		"Should partition cached observations when a named profile override appears or disappears",
		func(t *testing.T) {
			t.Parallel()
			provider := compozyconfig.ProviderConfig{
				RuntimeProvider: "gemini",
				Command:         "synthetic-acp",
				Vertex: &compozyconfig.ProviderVertexConfig{
					Auth:      compozyconfig.ProviderVertexAuthAPIKey,
					APIKeyRef: "vault:providers/gemini-vertex/vertex_api_key",
				},
			}
			secrets := mapSecretResolver{"vault:providers/gemini-vertex/vertex_api_key": "user-key-value"}
			probe := &fakeACPModelProbe{
				options: []acp.SessionConfigOption{
					{
						ID:       "model",
						Category: "model",
						Kind:     acp.SessionConfigOptionKindSelect,
						Values:   []acp.SessionConfigOptionValue{{Value: "user-account-model"}},
					},
				},
			}
			root := t.TempDir()
			source := newLiveSourceForTest(
				t,
				"gemini-vertex",
				provider,
				&LiveProviderSourcesConfig{
					WorkspaceDir:   func(context.Context, string) (string, error) { return root, nil },
					SecretResolver: catalogProfileSecrets{secrets},
					ProfileNames:   catalogProfileNames{"opaque-owner": "research"},
					ACPProbe:       probe,
				},
			)
			scope := CatalogExecutionContext{
				Scope:       ExecutionScopeWorkspace,
				ProfileID:   "opaque-owner",
				WorkspaceID: "workspace-1",
			}
			store := newMemoryStore()
			service := newTestService(t, store, []Source{source})
			if _, err := service.Refresh(
				t.Context(),
				RefreshOptions{ExecutionContext: scope, Force: true, Now: testTime(0)},
			); err != nil {
				t.Fatal(err)
			}
			before, err := source.ScopedCatalogExecutionFingerprint(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			ref := "vault:profiles/research/providers/gemini-vertex/vertex_api_key"
			secrets[ref] = "profile-key-value"
			after, err := source.ScopedCatalogExecutionFingerprint(t.Context(), scope)
			if err != nil || after == before {
				t.Fatalf("profile override did not change fingerprint: %q, %v", after, err)
			}
			offline := errors.New("profile account offline")
			probe.err = offline
			if _, err := service.Refresh(
				t.Context(),
				RefreshOptions{ExecutionContext: scope, Force: true, Now: testTime(1)},
			); !errors.Is(err, offline) {
				t.Fatalf("expected account failure, got %v", err)
			}
			rows, err := service.ListModels(
				t.Context(),
				ListOptions{
					ExecutionContext:   scope,
					IncludeAll:         true,
					IncludeStale:       true,
					SkipRefreshIfEmpty: true,
					Now:                testTime(1),
				},
			)
			if err != nil || len(rows) != 0 {
				t.Fatalf("wrong account snapshot = %#v, %v", rows, err)
			}
			delete(secrets, ref)
			restored, err := source.ScopedCatalogExecutionFingerprint(t.Context(), scope)
			if err != nil || restored != before {
				t.Fatalf("fallback identity = %q, %v", restored, err)
			}
			rows, err = service.ListModels(
				t.Context(),
				ListOptions{
					ExecutionContext:   scope,
					IncludeAll:         true,
					IncludeStale:       true,
					SkipRefreshIfEmpty: true,
					Now:                testTime(1),
				},
			)
			if err != nil || len(rows) != 1 || rows[0].ModelID != "user-account-model" {
				t.Fatalf("original partition lost: %#v, %v", rows, err)
			}
		},
	)
}

func TestVertexDiscoveryHTTPBoundary(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver the Express key only to the session executable", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini", Command: "approved-gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{APIKeyRef: "env:KEY"},
			Models: compozyconfig.ProviderModelsConfig{
				Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Command: "direct-catalog"},
			},
		}
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{{Value: "gemini-2.5-pro"}},
		}}}
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			SecretResolver: mapSecretResolver{"env:KEY": "placeholder"}, ACPProbe: probe,
			CommandExecutor: &fakeDiscoveryExecutor{},
		})
		if _, err := source.ListModels(t.Context(), ListOptions{}); err != nil {
			t.Fatal(err)
		}
		req := probe.singleRequest(t)
		if req.Command != provider.Command || firstEnvValue(req.Env, "GOOGLE_API_KEY") != "placeholder" {
			t.Fatal("Express discovery used a different credential recipient")
		}
	})
	t.Run("Should never give the direct discovery endpoint an Express key", func(t *testing.T) {
		t.Parallel()
		var reached atomic.Bool
		server := vertexTLSServer(t, func(*http.Request) string { reached.Store(true); return "{}" })
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini", Command: "gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{APIKeyRef: "env:KEY"},
			Models: compozyconfig.ProviderModelsConfig{
				Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Endpoint: server.URL},
			},
		}
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{{Value: "gemini-2.5-pro"}},
		}}}
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			HTTPClient: server.Client(), SecretResolver: mapSecretResolver{"env:KEY": "placeholder"}, ACPProbe: probe,
		})
		if _, err := source.ListModels(t.Context(), ListOptions{}); err != nil {
			t.Fatal(err)
		}
		probe.singleRequest(t)
		if reached.Load() {
			t.Fatal("direct provider endpoint received an Express request")
		}
	})
	t.Run("Should reject a cleartext Vertex request before sending a credential", func(t *testing.T) {
		t.Parallel()
		var reached atomic.Bool
		server := liveJSONServer(t, func(*http.Request) string { reached.Store(true); return "{}" })
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				APIKeyRef:                "env:KEY",
				ExpressDiscoveryEndpoint: server.URL,
			},
			Models: compozyconfig.ProviderModelsConfig{
				Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Endpoint: server.URL},
			},
		}
		source := newLiveSourceForTest(t, "gemini-vertex", provider, &LiveProviderSourcesConfig{
			SecretResolver: mapSecretResolver{"env:KEY": "placeholder"},
		})
		_, err := source.ListModels(t.Context(), ListOptions{})
		if err == nil || !strings.Contains(err.Error(), "HTTPS") || reached.Load() {
			t.Fatalf("expected HTTPS refusal before request, got %v", err)
		}
	})
	t.Run("Should refuse cross origin redirects before forwarding the Vertex API key", func(t *testing.T) {
		t.Parallel()
		var received atomic.Bool
		destination := httptest.NewServer(
			http.HandlerFunc(
				func(w http.ResponseWriter, _ *http.Request) { received.Store(true); w.WriteHeader(http.StatusOK) },
			),
		)
		t.Cleanup(destination.Close)
		redirect := httptest.NewTLSServer(
			http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) },
			),
		)
		t.Cleanup(redirect.Close)
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:KEY", ExpressDiscoveryEndpoint: redirect.URL,
			},
		}
		source := newLiveSourceForTest(
			t,
			"gemini-vertex",
			provider,
			&LiveProviderSourcesConfig{
				HTTPClient:     redirect.Client(),
				SecretResolver: mapSecretResolver{"env:KEY": "express-secret"},
			},
		)
		rows, err := source.ListModels(t.Context(), ListOptions{})
		if err == nil || !strings.Contains(err.Error(), "cross-origin") || received.Load() || len(rows) != 0 {
			t.Fatalf("redirect boundary failed: %v, destination reached=%t", err, received.Load())
		}
	})
	t.Run("Should bound the entire paginated Vertex payload", func(t *testing.T) {
		t.Parallel()
		padding := strings.Repeat("x", maxLiveDiscoveryPayloadSize/2)
		server := vertexTLSServer(t, func(r *http.Request) string {
			suffix := ""
			if r.URL.Query().Get("pageToken") == "" {
				suffix = `,"nextPageToken":"next"`
			}
			return `{"publisherModels":[{"name":"publishers/google/models/gemini-pro"}],"padding":"` + padding + `"` + suffix + `}`
		})
		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:KEY", ExpressDiscoveryEndpoint: server.URL,
			},
		}
		source := newLiveSourceForTest(
			t,
			"gemini-vertex",
			provider,
			&LiveProviderSourcesConfig{
				HTTPClient:     server.Client(),
				SecretResolver: mapSecretResolver{"env:KEY": "express-secret"},
			},
		)
		rows, err := source.ListModels(t.Context(), ListOptions{})
		if err == nil || !strings.Contains(err.Error(), "exceeds size limit") || len(rows) != 0 {
			t.Fatalf("oversized pages published: %v, %v", rows, err)
		}
	})
}
