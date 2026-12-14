package acp

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/tailscale/hujson"
)

const defaultGeminiSettingsMaxBytes = 4 << 20

const geminiSystemSettingsEnv = "GEMINI_CLI_SYSTEM_SETTINGS_PATH"

// User-owned files cannot supply Gemini system policy; use a separate persistent user home instead.
func prepareGeminiVertexSettings(ctx context.Context, opts StartOpts) (StartOpts, func(), error) {
	cleanup := func() {}
	if opts.ProviderConfig == nil || opts.ProviderConfig.VertexRuntimeFamily(opts.ProviderName) != "gemini" {
		return opts, cleanup, nil
	}
	limit := opts.GeminiSettingsMaxBytes
	if limit <= 0 {
		limit = defaultGeminiSettingsMaxBytes
	}
	lookup := subprocess.LookupEnvFunc(opts.Env)
	systemPath, _ := lookup(geminiSystemSettingsEnv)
	if systemPath == "" {
		systemPath = geminiDefaultSystemSettingsPath()
	}
	if !filepath.IsAbs(systemPath) {
		systemPath = filepath.Join(opts.Cwd, systemPath)
	}
	for _, source := range []struct{ path, scope string }{
		{systemPath, "system"}, {filepath.Join(opts.Cwd, ".gemini", "settings.json"), "workspace"},
	} {
		settings, err := readGeminiSettings(ctx, source.path, limit)
		if err != nil {
			return opts, cleanup, err
		}
		if err := checkGeminiVertexAuth(settings, source.scope); err != nil {
			return opts, cleanup, err
		}
	}
	defaultsPath, _ := lookup("GEMINI_CLI_SYSTEM_DEFAULTS_PATH")
	if defaultsPath == "" {
		defaultsPath = filepath.Join(filepath.Dir(systemPath), "system-defaults.json")
	}
	if !filepath.IsAbs(defaultsPath) {
		defaultsPath = filepath.Join(opts.Cwd, defaultsPath)
	}
	defaults, err := readGeminiSettings(ctx, defaultsPath, limit)
	if err != nil {
		return opts, cleanup, err
	}
	defaultsSecurity, err := geminiSettingsObject(defaults, "security")
	if err != nil {
		return opts, cleanup, err
	}
	defaultsAuth, err := geminiSettingsObject(defaultsSecurity, "auth")
	if err != nil {
		return opts, cleanup, err
	}
	delete(defaultsAuth, "selectedType")
	if err := checkGeminiVertexAuth(defaults, "system defaults"); err != nil {
		return opts, cleanup, err
	}
	sourceHome, _ := lookup("GEMINI_CLI_HOME")
	if sourceHome == "" {
		sourceHome, _ = lookup("HOME")
	}
	if sourceHome == "" {
		sourceHome, _ = lookup("USERPROFILE")
	}
	if strings.TrimSpace(opts.ProviderStateRoot) == "" {
		return opts, cleanup, errors.New("acp: Gemini Vertex requires a trusted provider state root")
	}
	paths, err := compozyconfig.ResolveHomePathsFrom(opts.ProviderStateRoot)
	if err != nil {
		return opts, cleanup, err
	}
	providerID := opts.ProviderName
	if providerID == "" {
		providerID = opts.AgentName
	}
	if opts.ProviderConfig.EffectiveHomePolicy() == compozyconfig.ProviderHomePolicyIsolated {
		sourceHome, err = providerenv.IsolatedGeminiSourceHome(ctx, paths, providerID)
		if err != nil {
			return opts, cleanup, fmt.Errorf("acp: resolve isolated Gemini settings: %w", err)
		}
	}
	identity := append(
		[]string{
			providerID,
			opts.ProfileID,
			opts.WorkspaceID,
			sourceHome,
			opts.Command,
			string(opts.ProviderConfig.EffectiveHomePolicy()),
		},
		opts.ProviderConfig.Vertex.IdentityParts()...)
	if opts.Inspection {
		identity = append(identity, "inspection", rand.Text())
	}
	home, err := providerenv.PrepareGeminiVertexHome(
		ctx,
		paths,
		strings.TrimPrefix(compozyconfig.CommandFingerprint(strings.Join(identity, "\x00")), "sha256:"),
	)
	if err != nil {
		return opts, cleanup, fmt.Errorf("acp: prepare private Gemini Vertex home: %w", err)
	}
	if opts.Inspection {
		cleanup = func() {
			if err := os.RemoveAll(home); err != nil {
				slog.Default().Warn("acp: remove Gemini inspection home", "error", err)
			}
		}
	}
	succeeded := false
	defer func() {
		if !succeeded {
			cleanup()
		}
	}()
	if err := withGeminiSettingsLock(ctx, home, opts.GeminiSettingsLockRetry, func() error {
		target := filepath.Join(home, ".gemini", "settings.json")
		settings := map[string]any{}
		security, err := geminiSettingsObject(settings, "security")
		if err != nil {
			return err
		}
		auth, err := geminiSettingsObject(security, "auth")
		if err != nil {
			return err
		}
		auth["selectedType"] = "vertex-ai"
		auth["enforcedType"] = "vertex-ai"
		// Import restrictions only; MCP credentials, dotenv, login state and extensions stay in their original home.
		if sourceHome != "" {
			if err := preserveGeminiUserRestrictions(
				ctx,
				sourceHome,
				home,
				opts.Cwd,
				lookup,
				settings,
				limit,
			); err != nil {
				return err
			}
		} else {
			if err := fileutil.AtomicWriteFile(
				filepath.Join(home, ".gemini", "trustedFolders.json"),
				[]byte(`{}`),
				0o600,
			); err != nil {
				return err
			}
		}
		data, err := json.Marshal(settings)
		if err != nil {
			return errors.New("acp: encode private Gemini settings")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fileutil.AtomicWriteFile(target, data, 0o600); err != nil {
			return fmt.Errorf("acp: write private Gemini Vertex settings: %w", err)
		}
		return nil
	}); err != nil {
		return opts, cleanup, err
	}
	opts.Env = setEnvValue(opts.Env, "GEMINI_CLI_HOME", home)
	// Gemini's ACP model list is read-only. Select the transport ID before session/new.
	if model := strings.TrimSpace(opts.PreferredModel); model != "" && !opts.Inspection {
		opts.Env = setEnvValue(opts.Env, "GEMINI_MODEL", model)
	}
	// Gemini fills missing variables from workspace dotenv files, even after the parent filters its environment.
	opts.Env = setEnvValue(opts.Env, "GEMINI_API_KEY", "")
	if opts.ProviderConfig.Vertex.EffectiveAuth() == compozyconfig.ProviderVertexAuthADC {
		opts.Env = setEnvValue(opts.Env, "GOOGLE_API_KEY", "")
	} else {
		opts.Env = setEnvValue(opts.Env, "GOOGLE_APPLICATION_CREDENTIALS", "")
	}
	succeeded = true
	return opts, cleanup, nil
}

func readGeminiSettings(ctx context.Context, path string, limit int64) (map[string]any, error) {
	settings := map[string]any{}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, _, err := fileutil.ReadRegularFile(path, limit)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return nil, fmt.Errorf("acp: cannot safely read Gemini settings: %w", err)
	}
	data, err = hujson.Standardize(data)
	if err != nil || json.Unmarshal(data, &settings) != nil || settings == nil {
		return nil, errors.New("acp: invalid Gemini settings")
	}
	return settings, nil
}

func checkGeminiVertexAuth(settings map[string]any, scope string) error {
	security, err := geminiSettingsObject(settings, "security")
	if err != nil {
		return err
	}
	auth, err := geminiSettingsObject(security, "auth")
	if err != nil {
		return err
	}
	for _, key := range []string{"selectedType", "enforcedType"} {
		if value, exists := auth[key]; exists && value != nil && value != "" && value != "vertex-ai" {
			return fmt.Errorf(
				"acp: Gemini %s security.auth.%s conflicts with Vertex; configure vertex-ai in the owning settings",
				scope,
				key,
			)
		}
	}
	return nil
}

func geminiSettingsObject(parent map[string]any, key string) (map[string]any, error) {
	if value, exists := parent[key]; exists {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("acp: invalid Gemini settings object")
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
