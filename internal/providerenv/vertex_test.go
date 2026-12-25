package providerenv

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

func TestApplyVertexEnv(t *testing.T) {
	t.Parallel()

	t.Run("Should inject Claude Vertex routing vars and unset ANTHROPIC_API_KEY", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "claude",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj-1",
				Location: "us-east5",
			},
		}
		base := []string{
			"PATH=/usr/bin",
			"ANTHROPIC_API_KEY=should-be-cleared",
			"CLAUDE_CODE_USE_BEDROCK=1",
			"CLAUDE_CODE_USE_FOUNDRY=1",
		}
		got := ApplyVertexEnv("claude-vertex", provider, base)

		assertEnvEqual(t, got, "CLAUDE_CODE_USE_VERTEX", "1")
		assertEnvAbsent(t, got, "CLAUDE_CODE_USE_BEDROCK")
		assertEnvAbsent(t, got, "CLAUDE_CODE_USE_FOUNDRY")
		assertEnvEqual(t, got, "ENABLE_PROMPT_CACHING_1H", "1")
		assertEnvEqual(t, got, "ANTHROPIC_VERTEX_PROJECT_ID", "gcp-proj-1")
		assertEnvEqual(t, got, "CLOUD_ML_REGION", "us-east5")
		assertEnvAbsent(t, got, "ANTHROPIC_API_KEY")
	})

	t.Run("Should keep an explicit Claude cache duration override", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			Vertex: &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
		}
		got := ApplyVertexEnv("claude", provider, []string{"ENABLE_PROMPT_CACHING_1H=0"})
		assertEnvEqual(t, got, "ENABLE_PROMPT_CACHING_1H", "0")
	})

	t.Run("Should inject Gemini Vertex ADC vars and clear conflicting API keys", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj-2",
				Location: "global",
				Auth:     compozyconfig.ProviderVertexAuthADC,
			},
		}
		base := []string{"GOOGLE_API_KEY=stale", "GEMINI_API_KEY=stale"}
		got := ApplyVertexEnv("gemini-vertex", provider, base)

		assertEnvEqual(t, got, "GOOGLE_GENAI_USE_VERTEXAI", "true")
		assertEnvEqual(t, got, "GOOGLE_CLOUD_PROJECT", "gcp-proj-2")
		assertEnvEqual(t, got, "GOOGLE_CLOUD_LOCATION", "global")
		assertEnvAbsent(t, got, "GOOGLE_API_KEY")
		assertEnvAbsent(t, got, "GEMINI_API_KEY")
	})

	t.Run("Should inject Gemini Vertex Express Mode vars and clear ADC conflicts", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:GOOGLE_API_KEY",
			},
		}
		base := []string{
			"GOOGLE_APPLICATION_CREDENTIALS=/tmp/sa.json",
			"GOOGLE_CLOUD_PROJECT=stale-project",
			"GOOGLE_CLOUD_LOCATION=us-central1",
			"GEMINI_API_KEY=stale",
		}
		got := ApplyVertexEnv("gemini-express", provider, base)

		assertEnvEqual(t, got, "GOOGLE_GENAI_USE_VERTEXAI", "true")
		assertEnvAbsent(t, got, "GOOGLE_APPLICATION_CREDENTIALS")
		assertEnvAbsent(t, got, "GOOGLE_CLOUD_PROJECT")
		assertEnvAbsent(t, got, "GOOGLE_CLOUD_LOCATION")
		assertEnvAbsent(t, got, "GEMINI_API_KEY")
	})

	t.Run("Should detect local ADC file via CLOUDSDK_CONFIG", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		adcPath := filepath.Join(dir, "application_default_credentials.json")
		if err := os.WriteFile(adcPath, []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
			t.Fatalf("write ADC fixture: %v", err)
		}
		if !VertexADCFilePresent(t.Context(), []string{"CLOUDSDK_CONFIG=" + dir}) {
			t.Fatal("VertexADCFilePresent() = false, want true")
		}
		if VertexADCFilePresent(t.Context(), []string{"CLOUDSDK_CONFIG=" + t.TempDir()}) {
			t.Fatal("VertexADCFilePresent() = true, want false when ADC file is absent")
		}
	})
}

func assertEnvEqual(t *testing.T, env []string, key, want string) {
	t.Helper()
	got, ok := subprocess.LookupEnv(env, key)
	if !ok {
		t.Fatalf("env %s missing, want %q", key, want)
	}
	if got != want {
		t.Fatalf("env %s = %q, want %q", key, got, want)
	}
}

func assertEnvAbsent(t *testing.T, env []string, key string) {
	t.Helper()
	if got, ok := subprocess.LookupEnv(env, key); ok {
		t.Fatalf("env %s = %q, want absent", key, got)
	}
}

func TestVertexADCSelection(t *testing.T) {
	t.Run("Should match command declarations with platform environment semantics", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			Command:    "cloudsdk_config=other gemini --acp",
			SessionEnv: compozyconfig.SessionEnv{"CLOUDSDK_CONFIG": {Ref: "env:TEAM", Required: true}},
		}
		env, _ := vertexADCSelectors(provider, []string{"CLOUDSDK_CONFIG=team"})
		assertEnvEqual(t, env, "CLOUDSDK_CONFIG", "team")
		command, err := provider.SessionEnv.LaunchCommand(provider.Command)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := compozyconfig.ParseLaunchCommand(command)
		if err != nil || (len(parsed.Environment) == 0) != (runtime.GOOS == "windows") {
			t.Fatalf("command assignment casing mismatch: %v", err)
		}
	})
	t.Run("Should honor an empty final directory assignment", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		env := []string{"HOME=" + home, "CLOUDSDK_CONFIG=previous", "APPDATA=" + home}
		provider := compozyconfig.ProviderConfig{Command: "CLOUDSDK_CONFIG=stale CLOUDSDK_CONFIG= gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"}}
		got := ApplyVertexADCEnv(t.Context(), provider, env, nil, home)
		assertEnvEqual(t, got, "CLOUDSDK_CONFIG", "")
		assertEnvEqual(
			t,
			got,
			"GOOGLE_APPLICATION_CREDENTIALS",
			defaultVertexADCPath([]string{"HOME=" + home, "APPDATA=" + home}),
		)
	})
	t.Parallel()
	t.Run("Should refuse a missing declared ADC file instead of using the operator account", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		operator := filepath.Join(home, ".config", "gcloud")
		if err := os.MkdirAll(operator, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(operator, vertexADCFilename), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		team := t.TempDir()
		provider := compozyconfig.ProviderConfig{
			Vertex:     &compozyconfig.ProviderVertexConfig{Project: "team", Location: "global"},
			SessionEnv: compozyconfig.SessionEnv{"CLOUDSDK_CONFIG": {Ref: "env:TEAM_GCLOUD_DIR", Required: true}},
		}
		env := ApplyVertexADCEnv(t.Context(), provider, []string{"HOME=" + home, "CLOUDSDK_CONFIG=" + team}, nil, home)
		assertEnvEqual(t, env, "GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(team, vertexADCFilename))
		if VertexADCFilePresent(t.Context(), env) {
			t.Fatal("missing team credential fell back to the operator account")
		}
	})
	t.Run("Should project custom ADC and reject directories", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, vertexADCFilename)
		if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.ProviderConfig{
			Vertex: &compozyconfig.ProviderVertexConfig{Project: "project", Location: "global"},
		}
		got := ApplyVertexADCEnv(t.Context(), provider, []string{"CLOUDSDK_CONFIG=" + dir}, nil, dir)
		assertEnvEqual(t, got, "GOOGLE_APPLICATION_CREDENTIALS", path)
		if !ReadableVertexFile(t.Context(), vertexADCFilename, dir) || ReadableVertexFile(t.Context(), dir, dir) {
			t.Fatal("file readiness must use child cwd and regular files")
		}
		got = ApplyVertexADCEnv(
			t.Context(),
			provider,
			nil,
			[]string{"GOOGLE_APPLICATION_CREDENTIALS=" + vertexADCFilename},
			dir,
		)
		assertEnvEqual(t, got, "GOOGLE_APPLICATION_CREDENTIALS", path)
		provider.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
		got = ApplyVertexADCEnv(t.Context(), provider, nil, []string{"GOOGLE_APPLICATION_CREDENTIALS=" + path}, dir)
		assertEnvAbsent(t, got, "GOOGLE_APPLICATION_CREDENTIALS")
	})
}
