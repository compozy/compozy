package providerenv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	vertexADCFilename = "application_default_credentials.json"
	vertexClaudeKey   = "claude"
	vertexGeminiKey   = "gemini"
)

// UnsetEnvValue removes all entries matching key from env.
func UnsetEnvValue(env []string, key string) []string {
	if len(env) == 0 {
		return env
	}
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if name == key || (runtime.GOOS == "windows" && strings.EqualFold(name, key)) {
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
		env = SetEnvValue(env, "CLAUDE_CODE_USE_VERTEX", "1")
		if project := strings.TrimSpace(vertex.Project); project != "" {
			env = SetEnvValue(env, "ANTHROPIC_VERTEX_PROJECT_ID", project)
		}
		if location := strings.TrimSpace(vertex.Location); location != "" {
			env = SetEnvValue(env, "CLOUD_ML_REGION", location)
		}
		// Prevent an ambient Anthropic direct API key from interfering with Vertex routing.
		env = UnsetEnvValue(env, "ANTHROPIC_API_KEY")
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
			env = UnsetEnvValue(env, "GOOGLE_API_KEY")
			env = UnsetEnvValue(env, "GEMINI_API_KEY")
		case compozyconfig.ProviderVertexAuthAPIKey:
			env = UnsetEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS")
			env = UnsetEnvValue(env, "GEMINI_API_KEY")
			if project := strings.TrimSpace(vertex.Project); project != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_PROJECT", project)
			} else {
				env = UnsetEnvValue(env, "GOOGLE_CLOUD_PROJECT")
			}
			if location := strings.TrimSpace(vertex.Location); location != "" {
				env = SetEnvValue(env, "GOOGLE_CLOUD_LOCATION", location)
			} else {
				env = UnsetEnvValue(env, "GOOGLE_CLOUD_LOCATION")
			}
		}
		return env
	default:
		return env
	}
}

// DefaultVertexADCPath returns the default gcloud Application Default Credentials file path
// derived from env without performing filesystem I/O.
func DefaultVertexADCPath(env []string) string {
	if configDir, ok := lookupEnvSlice(env, "CLOUDSDK_CONFIG"); ok && strings.TrimSpace(configDir) != "" {
		return filepath.Join(strings.TrimSpace(configDir), vertexADCFilename)
	}
	if runtime.GOOS == "windows" {
		if appData, ok := lookupEnvSlice(env, "APPDATA"); ok && strings.TrimSpace(appData) != "" {
			return filepath.Join(strings.TrimSpace(appData), "gcloud", vertexADCFilename)
		}
		return ""
	}
	if xdg, ok := lookupEnvSlice(env, "XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
		return filepath.Join(strings.TrimSpace(xdg), "gcloud", vertexADCFilename)
	}
	if home, ok := lookupEnvSlice(env, "HOME"); ok && strings.TrimSpace(home) != "" {
		return filepath.Join(strings.TrimSpace(home), ".config", "gcloud", vertexADCFilename)
	}
	return ""
}

// VertexADCFilePresent reports whether an Application Default Credentials JSON file is
// present on disk using GOOGLE_APPLICATION_CREDENTIALS or the standard gcloud ADC path.
func VertexADCFilePresent(env []string) bool {
	if explicit, ok := lookupEnvSlice(env, "GOOGLE_APPLICATION_CREDENTIALS"); ok && strings.TrimSpace(explicit) != "" {
		return readableRegularFile(strings.TrimSpace(explicit))
	}
	candidates := vertexADCCandidatePaths(env)
	for _, candidate := range candidates {
		if readableRegularFile(candidate) {
			return true
		}
	}
	return false
}

func vertexADCCandidatePaths(env []string) []string {
	candidates := make([]string, 0, 2)
	if primary := DefaultVertexADCPath(env); primary != "" {
		candidates = append(candidates, primary)
	}
	if runtime.GOOS != "windows" {
		if home, ok := lookupEnvSlice(env, "HOME"); ok && strings.TrimSpace(home) != "" {
			fallback := filepath.Join(strings.TrimSpace(home), ".config", "gcloud", vertexADCFilename)
			if len(candidates) == 0 || candidates[0] != fallback {
				candidates = append(candidates, fallback)
			}
		}
	}
	return candidates
}

func readableRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func lookupEnvSlice(env []string, key string) (string, bool) {
	found := ""
	ok := false
	for _, entry := range env {
		name, value, cut := strings.Cut(entry, "=")
		if !cut {
			continue
		}
		if name == key || (runtime.GOOS == "windows" && strings.EqualFold(name, key)) {
			found = value
			ok = true
		}
	}
	return found, ok
}
