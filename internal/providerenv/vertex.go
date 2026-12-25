package providerenv

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	vertexWindowsOS   = "windows"
	vertexADCFilename = "application_default_credentials.json"
	vertexClaudeKey   = "claude"
	vertexGeminiKey   = "gemini"
)

// unsetEnvValue removes all entries matching key from env.
func unsetEnvValue(env []string, key string) []string {
	if len(env) == 0 {
		return env
	}
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if name == key || (runtime.GOOS == vertexWindowsOS && strings.EqualFold(name, key)) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

// ApplyVertexEnv projects non-secret Google Vertex AI routing variables onto env for
// Vertex-enabled claude and gemini providers and clears conflicting vendor API keys.
// Bound credentials (GOOGLE_APPLICATION_CREDENTIALS or GOOGLE_API_KEY) are injected
// separately through the secret-resolution boundary so values remain redacted.
func ApplyVertexEnv(
	providerName string,
	provider compozyconfig.ProviderConfig,
	env []string,
) []string {
	if !provider.VertexEnabled() {
		return env
	}
	vertex := provider.Vertex
	family := provider.VertexRuntimeFamily(providerName)
	switch family {
	case vertexClaudeKey:
		env = unsetEnvValue(env, "CLAUDE_CODE_USE_BEDROCK")
		env = unsetEnvValue(env, "CLAUDE_CODE_USE_FOUNDRY")
		env = SetEnvValue(env, "CLAUDE_CODE_USE_VERTEX", "1")
		if _, present := subprocess.LookupEnv(env, "ENABLE_PROMPT_CACHING_1H"); !present {
			env = SetEnvValue(env, "ENABLE_PROMPT_CACHING_1H", "1")
		}
		if project := strings.TrimSpace(vertex.Project); project != "" {
			env = SetEnvValue(env, "ANTHROPIC_VERTEX_PROJECT_ID", project)
		}
		if location := strings.TrimSpace(vertex.Location); location != "" {
			env = SetEnvValue(env, "CLOUD_ML_REGION", location)
		}
		// Prevent an ambient Anthropic direct API key from interfering with Vertex routing.
		env = unsetEnvValue(env, "ANTHROPIC_API_KEY")
		return env
	case vertexGeminiKey:
		env = SetEnvValue(env, "GOOGLE_GENAI_USE_VERTEXAI", "true")
		switch vertex.EffectiveAuth() {
		case compozyconfig.ProviderVertexAuthADC:
			if project := strings.TrimSpace(vertex.Project); project != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_PROJECT", project)
			}
			if location := strings.TrimSpace(vertex.Location); location != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_LOCATION", location)
			}
			// Clear API keys so the Google Gen AI SDK does not override ADC with Express Mode.
			env = unsetEnvValue(env, "GOOGLE_API_KEY")
			env = unsetEnvValue(env, "GEMINI_API_KEY")
		case compozyconfig.ProviderVertexAuthAPIKey:
			env = unsetEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS")
			env = unsetEnvValue(env, "GEMINI_API_KEY")
			if project := strings.TrimSpace(vertex.Project); project != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_PROJECT", project)
			} else {
				env = unsetEnvValue(env, "GOOGLE_CLOUD_PROJECT")
			}
			if location := strings.TrimSpace(vertex.Location); location != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_LOCATION", location)
			} else {
				env = unsetEnvValue(env, "GOOGLE_CLOUD_LOCATION")
			}
		}
		return env
	default:
		return env
	}
}

// defaultVertexADCPath returns the default gcloud Application Default Credentials file path
// derived from env without performing filesystem I/O.
func defaultVertexADCPath(env []string) string {
	if configDir, ok := subprocess.LookupEnv(env, "CLOUDSDK_CONFIG"); ok && strings.TrimSpace(configDir) != "" {
		return filepath.Join(strings.TrimSpace(configDir), vertexADCFilename)
	}
	if runtime.GOOS == vertexWindowsOS {
		if appData, ok := subprocess.LookupEnv(env, "APPDATA"); ok && strings.TrimSpace(appData) != "" {
			return filepath.Join(strings.TrimSpace(appData), "gcloud", vertexADCFilename)
		}
		return ""
	}
	if xdg, ok := subprocess.LookupEnv(env, "XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
		return filepath.Join(strings.TrimSpace(xdg), "gcloud", vertexADCFilename)
	}
	if home, ok := subprocess.LookupEnv(env, "HOME"); ok && strings.TrimSpace(home) != "" {
		return filepath.Join(strings.TrimSpace(home), ".config", "gcloud", vertexADCFilename)
	}
	return ""
}

// VertexADCFilePresent reports whether an Application Default Credentials JSON file is
// present on disk using GOOGLE_APPLICATION_CREDENTIALS or the standard gcloud ADC path.
func VertexADCFilePresent(ctx context.Context, env []string) bool {
	if explicit, ok := subprocess.LookupEnv(
		env,
		"GOOGLE_APPLICATION_CREDENTIALS",
	); ok &&
		strings.TrimSpace(explicit) != "" {
		return readableRegularFile(ctx, strings.TrimSpace(explicit))
	}
	candidates := vertexADCCandidatePaths(env)
	for _, candidate := range candidates {
		if readableRegularFile(ctx, candidate) {
			return true
		}
	}
	return false
}

func vertexADCCandidatePaths(env []string) []string {
	candidates := make([]string, 0, 2)
	if primary := defaultVertexADCPath(env); primary != "" {
		candidates = append(candidates, primary)
	}
	if runtime.GOOS != vertexWindowsOS {
		if home, ok := subprocess.LookupEnv(env, "HOME"); ok && strings.TrimSpace(home) != "" {
			fallback := filepath.Join(strings.TrimSpace(home), ".config", "gcloud", vertexADCFilename)
			if len(candidates) == 0 || candidates[0] != fallback {
				candidates = append(candidates, fallback)
			}
		}
	}
	return candidates
}

// ReadableVertexFile checks the exact child-relative ADC file without opening special files.
func ReadableVertexFile(ctx context.Context, path, cwd string) bool {
	if ctx.Err() != nil {
		return false
	}
	if !filepath.IsAbs(path) && cwd != "" {
		path = filepath.Join(cwd, path)
	}
	info, err := os.Stat(path)
	if ctx.Err() != nil || err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	return file.Close() == nil
}

func readableRegularFile(ctx context.Context, path string) bool {
	return ReadableVertexFile(ctx, path, "")
}

// ApplyVertexADCEnv selects the same default credential file for diagnostics and the SDK.
// Ambient explicit credentials are allowed only with operator-home, inherited environment policy.
func ApplyVertexADCEnv(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env, ambient []string,
	cwd string,
) []string {
	if !provider.VertexEnabled() {
		return env
	}
	if provider.EffectiveHomePolicy() == compozyconfig.ProviderHomePolicyIsolated {
		env = unsetEnvValue(env, "CLOUDSDK_CONFIG")
		if runtime.GOOS == vertexWindowsOS {
			if home, ok := subprocess.LookupEnv(env, "HOME"); ok && home != "" {
				env = SetEnvValue(env, "APPDATA", filepath.Join(home, "AppData", "Roaming"))
			} else {
				env = unsetEnvValue(env, "APPDATA")
			}
		}
	}
	if provider.Vertex.EffectiveAuth() != compozyconfig.ProviderVertexAuthADC ||
		strings.TrimSpace(provider.Vertex.CredentialsFileRef) != "" {
		return env
	}
	var selected bool
	if provider.EffectiveHomePolicy() != compozyconfig.ProviderHomePolicyIsolated {
		env, selected = vertexADCSelectors(provider, env)
	}
	path, _ := subprocess.LookupEnv(env, "GOOGLE_APPLICATION_CREDENTIALS")
	switch {
	case selected:
		// Pin a declared directory even when its file is missing, so readiness cannot fall back to another account.
		env = unsetEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS")
		path = defaultVertexADCPath(env)
	case provider.EffectiveHomePolicy() == compozyconfig.ProviderHomePolicyIsolated ||
		provider.EffectiveEnvPolicy() == compozyconfig.ProviderEnvPolicyIsolated:
		path = ""
		env = unsetEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS")
	case path == "":
		path, _ = subprocess.LookupEnv(ambient, "GOOGLE_APPLICATION_CREDENTIALS")
	}
	if path == "" {
		for _, candidate := range vertexADCCandidatePaths(env) {
			if ReadableVertexFile(ctx, candidate, cwd) {
				path = candidate
				break
			}
		}
	}
	if path != "" {
		if !filepath.IsAbs(path) && cwd != "" {
			path = filepath.Join(cwd, path)
		}
		env = SetEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS", path)
	}
	return env
}

// Project leading command selectors before the launcher applies the same assignments.
func vertexADCSelectors(provider compozyconfig.ProviderConfig, env []string) ([]string, bool) {
	explicit := false
	for key := range provider.SessionEnv {
		if value, ok := subprocess.LookupEnv(env, key); ok && strings.TrimSpace(value) != "" &&
			compozyconfig.VertexADCSelector(key) {
			explicit = true
		}
	}
	if parsed, err := compozyconfig.ParseLaunchCommand(provider.Command); err == nil {
		for _, assignment := range parsed.Environment {
			key, value, _ := strings.Cut(assignment, "=")
			if provider.SessionEnv.Declares(key) {
				continue
			}
			if compozyconfig.VertexADCSelector(key) {
				env = SetEnvValue(env, key, value)
				explicit = true
			}
		}
	}
	return env, explicit
}

// ProjectVertexADCSelectors removes inherited targets, including missing optional declarations.
func ProjectVertexADCSelectors(env []string, declarations compozyconfig.SessionEnv, values map[string]string) []string {
	for name := range declarations {
		env = unsetEnvValue(env, name)
		if value, ok := values[name]; ok {
			env = subprocess.SetEnvValue(env, name, value)
		}
	}
	return env
}
