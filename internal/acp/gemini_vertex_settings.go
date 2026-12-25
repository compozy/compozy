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
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/tailscale/hujson"
)

const defaultGeminiSettingsMaxBytes = 4 << 20

const geminiSystemSettingsEnv = "GEMINI_CLI_SYSTEM_SETTINGS_PATH"

const geminiVertexAuth = "vertex-ai"

// WithGeminiSettingsLimits sets the settings read budget and lock retry interval.
// Non-positive values retain the defaults of 4 MiB and 10 ms.
func WithGeminiSettingsLimits(maxBytes int64, retry time.Duration) Option {
	return func(d *Driver) {
		d.geminiSettingsMaxBytes = maxBytes
		d.geminiSettingsLockRetry = retry
	}
}

// User-owned files cannot supply Gemini system policy; use a separate persistent user home instead.
func (d *Driver) prepareGeminiVertexSettings(ctx context.Context, opts StartOpts) (StartOpts, func(), error) {
	cleanup := func() {}
	if opts.ProviderConfig == nil || opts.ProviderConfig.VertexRuntimeFamily(opts.ProviderName) != "gemini" {
		return opts, cleanup, nil
	}
	limit := d.geminiSettingsMaxBytes
	if limit <= 0 {
		limit = defaultGeminiSettingsMaxBytes
	}
	lookup := subprocess.LookupEnvFunc(opts.Env)
	if err := validateGeminiPolicies(ctx, opts.Cwd, lookup, limit); err != nil {
		return opts, cleanup, err
	}
	home, sourceHome, err := geminiVertexHomes(ctx, opts, lookup)
	if err != nil {
		return opts, cleanup, err
	}
	if opts.Inspection {
		cleanup = func() {
			if err := os.RemoveAll(home); err != nil {
				slog.Default().Warn("acp: remove Gemini inspection home", "error", err)
			}
		}
	}
	if err := withGeminiSettingsLock(ctx, home, d.geminiSettingsLockRetry, func() error {
		return publishGeminiSettings(ctx, sourceHome, home, opts.Cwd, lookup, limit)
	}); err != nil {
		cleanup()
		return opts, func() {}, err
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
	return opts, cleanup, nil
}

func validateGeminiPolicies(
	ctx context.Context, cwd string, lookup func(string) (string, bool), limit int64,
) error {
	systemPath, _ := lookup(geminiSystemSettingsEnv)
	if systemPath == "" {
		systemPath = geminiDefaultSystemSettingsPath()
	}
	if !filepath.IsAbs(systemPath) {
		systemPath = filepath.Join(cwd, systemPath)
	}
	for _, source := range []struct{ path, scope string }{
		{systemPath, "system"}, {filepath.Join(cwd, ".gemini", "settings.json"), "workspace"},
	} {
		settings, err := readGeminiSettings(ctx, source.path, limit)
		if err != nil {
			return err
		}
		if err := checkGeminiVertexAuth(settings, source.scope, lookup); err != nil {
			return err
		}
	}
	defaultsPath, _ := lookup("GEMINI_CLI_SYSTEM_DEFAULTS_PATH")
	if defaultsPath == "" {
		defaultsPath = filepath.Join(filepath.Dir(systemPath), "system-defaults.json")
	}
	if !filepath.IsAbs(defaultsPath) {
		defaultsPath = filepath.Join(cwd, defaultsPath)
	}
	defaults, err := readGeminiSettings(ctx, defaultsPath, limit)
	if err != nil {
		return err
	}
	defaultsSecurity, err := geminiSettingsObject(defaults, "security")
	if err != nil {
		return err
	}
	defaultsAuth, err := geminiSettingsObject(defaultsSecurity, "auth")
	if err != nil {
		return err
	}
	delete(defaultsAuth, "selectedType")
	return checkGeminiVertexAuth(defaults, "system defaults", lookup)
}

func geminiVertexHomes(
	ctx context.Context, opts StartOpts, lookup func(string) (string, bool),
) (string, string, error) {
	sourceHome, _ := lookup("GEMINI_CLI_HOME")
	if sourceHome == "" {
		sourceHome, _ = lookup("HOME")
	}
	if sourceHome == "" {
		sourceHome, _ = lookup("USERPROFILE")
	}
	if opts.ProviderAuthEnv == nil || strings.TrimSpace(opts.ProviderAuthEnv.HomePaths.HomeDir) == "" {
		return "", "", errors.New("acp: Gemini Vertex requires a trusted provider state root")
	}
	paths, err := compozyconfig.ResolveHomePathsFrom(opts.ProviderAuthEnv.HomePaths.HomeDir)
	if err != nil {
		return "", "", err
	}
	providerID := opts.ProviderName
	if providerID == "" {
		providerID = opts.AgentName
	}
	if opts.ProviderConfig.EffectiveHomePolicy() == compozyconfig.ProviderHomePolicyIsolated {
		sourceHome, err = providerenv.IsolatedGeminiSourceHome(ctx, paths, providerID)
		if err != nil {
			return "", "", fmt.Errorf("acp: resolve isolated Gemini settings: %w", err)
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
		return "", "", fmt.Errorf("acp: prepare private Gemini Vertex home: %w", err)
	}
	return home, sourceHome, nil
}

func publishGeminiSettings(
	ctx context.Context, sourceHome, home, cwd string, lookup func(string) (string, bool), limit int64,
) error {
	settings := map[string]any{
		"security": map[string]any{
			"auth": map[string]any{"selectedType": geminiVertexAuth, "enforcedType": geminiVertexAuth},
		},
	}
	// Import restrictions only; MCP credentials, dotenv, login state and extensions stay in their original home.
	if sourceHome != "" {
		if err := preserveGeminiUserRestrictions(
			ctx,
			sourceHome,
			home,
			cwd,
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
	if err := fileutil.AtomicWriteFile(filepath.Join(home, ".gemini", "settings.json"), data, 0o600); err != nil {
		return fmt.Errorf("acp: write private Gemini Vertex settings: %w", err)
	}
	return nil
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

func checkGeminiVertexAuth(settings map[string]any, scope string, lookup func(string) (string, bool)) error {
	security, err := geminiSettingsObject(settings, "security")
	if err != nil {
		return err
	}
	auth, err := geminiSettingsObject(security, "auth")
	if err != nil {
		return err
	}
	for _, key := range []string{"selectedType", "enforcedType"} {
		if !geminiAuthCompatible(auth[key], lookup) {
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
	case terminalWindowsKey:
		return `C:\ProgramData\gemini-cli\settings.json`
	default:
		return "/etc/gemini-cli/settings.json"
	}
}

func geminiAuthCompatible(raw any, lookup func(string) (string, bool)) bool {
	if raw == nil || raw == "" {
		return true
	}
	value, ok := raw.(string)
	if !ok {
		return false
	}
	expanded, resolved := expandGeminiSetting(value, lookup)
	return resolved && expanded == geminiVertexAuth
}

// Resolve against the child environment only. Never include the expanded text in a diagnostic.
func expandGeminiSetting(raw string, lookup func(string) (string, bool)) (string, bool) {
	resolved := true
	expanded := os.Expand(raw, func(expression string) string {
		name, fallback, hasFallback := strings.Cut(expression, ":-")
		value, found := lookup(name)
		if hasFallback && (!found || value == "") {
			return fallback
		}
		if !found {
			resolved = false
		}
		return value
	})
	return expanded, resolved
}
