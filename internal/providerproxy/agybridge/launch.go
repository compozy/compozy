package agybridge

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/providerenv"
)

const (
	managedGeminiRelativeDir = "provider-proxy"
	managedGeminiChildDir    = "agy"
	agyCLISubdir             = "antigravity-cli"
	agySettingsFile          = "settings.json"
	gatewayWireProtocol      = "genai"
)

var gatewaySettingsJSON = []byte("{\"auth\":{\"type\":\"gateway\"}}\n")

// strippedEnvKeys lists Google, Gemini, and gateway environment keys cleared from routed agy
// launches so ambient credentials never bypass the local bridge.
var strippedEnvKeys = map[string]struct{}{
	"GEMINI_API_KEY":                 {},
	"GOOGLE_API_KEY":                 {},
	"GOOGLE_GENERATIVE_AI_API_KEY":   {},
	"GOOGLE_APPLICATION_CREDENTIALS": {},
	"GOOGLE_CLOUD_API_KEY":           {},
	"GOOGLE_GEMINI_BASE_URL":         {},
	"GEMINI_BASE_URL":                {},
}

// LaunchConfig carries the per-process launch parameters for a bridge-routed agy subprocess.
type LaunchConfig struct {
	Args      []string
	Env       []string
	Token     string
	GeminiDir string
	Release   func()
}

// EnsureManagedGeminiDir creates and secures CompozyOS's dedicated --gemini-dir for routed agy
// sessions without touching the user's own Antigravity folder.
func EnsureManagedGeminiDir(homeDir string) (string, error) {
	cleanHome := filepath.Clean(strings.TrimSpace(homeDir))
	if cleanHome == "" || cleanHome == "." {
		return "", errors.New("agybridge: Compozy home directory is required")
	}
	geminiDir := filepath.Join(cleanHome, managedGeminiRelativeDir, managedGeminiChildDir)
	cliDir := filepath.Join(geminiDir, agyCLISubdir)
	if err := providerenv.EnsurePrivateDirUnder(cleanHome, geminiDir); err != nil {
		return "", fmt.Errorf("agybridge: prepare managed gemini directory: %w", err)
	}
	if err := providerenv.EnsurePrivateDirUnder(cleanHome, cliDir); err != nil {
		return "", fmt.Errorf("agybridge: prepare managed antigravity-cli directory: %w", err)
	}
	settingsPath := filepath.Join(cliDir, agySettingsFile)
	existing, err := os.ReadFile(settingsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("agybridge: read managed gateway settings: %w", err)
	}
	if err != nil || !bytes.Equal(existing, gatewaySettingsJSON) {
		if err := fileutil.AtomicWriteFile(settingsPath, gatewaySettingsJSON, 0o600); err != nil {
			return "", fmt.Errorf("agybridge: write managed gateway settings: %w", err)
		}
	}
	return geminiDir, nil
}

// InjectGeminiDirArg inserts --gemini-dir <geminiDir> before the acp subcommand, replacing any
// prior --gemini-dir flag so agy never reads or writes the user's own Antigravity folder.
func InjectGeminiDirArg(args []string, geminiDir string) []string {
	cleaned := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		lower := strings.ToLower(arg)
		if lower == "--gemini-dir" || lower == "--gemini_dir" {
			i++
			continue
		}
		if strings.HasPrefix(lower, "--gemini-dir=") || strings.HasPrefix(lower, "--gemini_dir=") {
			continue
		}
		cleaned = append(cleaned, args[i])
	}
	acpIndex := slices.IndexFunc(cleaned, func(arg string) bool {
		return strings.EqualFold(strings.TrimSpace(arg), "acp")
	})
	flagArgs := []string{"--gemini-dir", geminiDir}
	if acpIndex < 0 {
		return append(flagArgs, cleaned...)
	}
	out := make([]string, 0, len(cleaned)+2)
	out = append(out, cleaned[:acpIndex]...)
	out = append(out, flagArgs...)
	out = append(out, cleaned[acpIndex:]...)
	return out
}

// BuildLaunchEnv strips ambient Google, Gemini, and gateway variables and injects the per-process
// bridge configuration. The proxy client key never enters the subprocess environment.
func BuildLaunchEnv(baseEnv []string, bridgeURL, token string, advertisedModels []string) []string {
	env := make([]string, 0, len(baseEnv)+4)
	for _, entry := range baseEnv {
		key, _, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(key))
		if shouldStripEnvKey(upper) {
			continue
		}
		env = append(env, entry)
	}
	env = providerenv.SetEnvValue(env, "AGY_LLM_GATEWAY_URL", strings.TrimSpace(bridgeURL))
	env = providerenv.SetEnvValue(env, "AGY_LLM_GATEWAY_API_KEY", strings.TrimSpace(token))
	env = providerenv.SetEnvValue(env, "AGY_LLM_GATEWAY_WIRE_PROTOCOL", gatewayWireProtocol)
	env = providerenv.SetEnvValue(env, "AGY_LLM_GATEWAY_MODELS", strings.Join(advertisedModels, ","))
	return env
}

func shouldStripEnvKey(upperKey string) bool {
	if _, ok := strippedEnvKeys[upperKey]; ok {
		return true
	}
	return strings.HasPrefix(upperKey, "AGY_LLM_GATEWAY_")
}
