package acp

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/compozy/compozy/internal/subprocess"
	"github.com/tailscale/hujson"
)

const geminiSystemSettingsEnv = "GEMINI_CLI_SYSTEM_SETTINGS_PATH"

// Gemini reloads settings for every ACP session; a read-only system overlay avoids changing the saved user login.
func prepareGeminiVertexSettings(opts StartOpts) (StartOpts, func(), error) {
	cleanup := func() {}
	if opts.ProviderConfig == nil || opts.ProviderConfig.VertexRuntimeFamily(opts.ProviderName) != "gemini" {
		return opts, cleanup, nil
	}
	lookup := subprocess.LookupEnvFunc(opts.Env)
	systemPath, _ := lookup(geminiSystemSettingsEnv)
	if strings.TrimSpace(systemPath) == "" {
		systemPath = geminiDefaultSystemSettingsPath()
	}
	if !filepath.IsAbs(systemPath) {
		systemPath = filepath.Join(opts.Cwd, systemPath)
	}
	settings := map[string]any{}
	data, err := os.ReadFile(systemPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return opts, cleanup, errors.New("acp: cannot read Gemini system settings for Vertex")
	}
	if err == nil {
		data, err = hujson.Standardize(data)
		if err != nil || json.Unmarshal(data, &settings) != nil || settings == nil {
			return opts, cleanup, errors.New("acp: invalid Gemini system settings; cannot select Vertex safely")
		}
	}
	security, err := geminiSettingsObject(settings, "security")
	if err != nil {
		return opts, cleanup, err
	}
	auth, err := geminiSettingsObject(security, "auth")
	if err != nil {
		return opts, cleanup, err
	}
	for _, key := range []string{"selectedType", "enforcedType"} {
		if value, exists := auth[key]; exists && value != "" && value != nil && value != "vertex-ai" {
			return opts, cleanup, fmt.Errorf("acp: Gemini system security.auth.%s conflicts with Vertex; ask the administrator to allow vertex-ai", key)
		}
	}
	auth["selectedType"] = "vertex-ai"
	data, err = json.Marshal(settings)
	if err != nil {
		return opts, cleanup, errors.New("acp: cannot encode Gemini Vertex settings")
	}
	dir, err := os.MkdirTemp("", "compozy-gemini-vertex-*")
	if err != nil {
		return opts, cleanup, fmt.Errorf("acp: create Gemini Vertex settings: %w", err)
	}
	cleanup = func() {
		if err := os.RemoveAll(dir); err != nil {
			// Report cleanup failure without logging settings contents.
			slog.Default().Warn("acp: remove Gemini Vertex settings", "error", err)
		}
	}
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, data, 0o400); err != nil {
		cleanup()
		return opts, func() {}, fmt.Errorf("acp: write Gemini Vertex settings: %w", err)
	}
	opts.Env = setEnvValue(opts.Env, geminiSystemSettingsEnv, path)
	// Changing the system file path must not change the default-policy directory.
	if value, _ := lookup("GEMINI_CLI_SYSTEM_DEFAULTS_PATH"); value == "" {
		opts.Env = setEnvValue(opts.Env, "GEMINI_CLI_SYSTEM_DEFAULTS_PATH", filepath.Join(filepath.Dir(systemPath), "system-defaults.json"))
	}
	return opts, cleanup, nil
}

func geminiSettingsObject(parent map[string]any, key string) (map[string]any, error) {
	if value, exists := parent[key]; exists {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("acp: invalid Gemini system authentication settings")
		}
		return object, nil
	}
	object := map[string]any{}
	parent[key] = object
	return object, nil
}

func geminiDefaultSystemSettingsPath() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/GeminiCli/settings.json"
	case "windows":
		return `C:\ProgramData\gemini-cli\settings.json`
	default:
		return "/etc/gemini-cli/settings.json"
	}
}
