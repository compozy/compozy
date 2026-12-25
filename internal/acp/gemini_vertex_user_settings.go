package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/dirpublish"
	"github.com/compozy/compozy/internal/fileutil"
)

func preserveGeminiUserRestrictions(
	ctx context.Context,
	sourceHome, home, cwd string,
	lookup func(string) (string, bool),
	settings map[string]any,
	limit int64,
) error {
	sourceDir := filepath.Join(sourceHome, ".gemini")
	source, err := readGeminiSettings(ctx, filepath.Join(sourceDir, "settings.json"), limit)
	if err != nil {
		return err
	}
	if err := importGeminiPolicyPaths(source, settings, sourceHome, cwd, lookup); err != nil {
		return err
	}
	policyPath := filepath.Join(sourceDir, "policies")
	if err := ctx.Err(); err != nil {
		return err
	}
	policyDir, err := fileutil.OpenDirectory(policyPath)
	if err == nil {
		if err := policyDir.Close(); err != nil {
			return fmt.Errorf("acp: cannot close personal Gemini policy directory: %w", err)
		}
		paths, ok := settings["policyPaths"].([]string)
		if !ok && settings["policyPaths"] != nil {
			return errors.New("acp: invalid personal Gemini policy paths")
		}
		settings["policyPaths"] = append(paths, policyPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("acp: cannot safely inspect personal Gemini policies: %w", err)
	}
	if err := copyGeminiRestrictions(source, settings); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	trust, _, err := fileutil.ReadRegularFile(filepath.Join(sourceDir, "trustedFolders.json"), limit)
	if errors.Is(err, os.ErrNotExist) {
		trust = []byte(`{}`)
		err = nil
	}
	if err != nil {
		return fmt.Errorf("acp: cannot safely read Gemini folder trust: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(filepath.Join(home, ".gemini", "trustedFolders.json"), trust, 0o600)
}

func importGeminiPolicyPaths(
	source, settings map[string]any, sourceHome, cwd string, lookup func(string) (string, bool),
) error {
	for _, key := range []string{"policyPaths", "adminPolicyPaths"} {
		values, exists := source[key]
		if !exists || values == nil {
			continue
		}
		paths, ok := values.([]any)
		if !ok {
			return errors.New("acp: invalid personal Gemini policy paths")
		}
		normalized := make([]string, 0, len(paths))
		for _, raw := range paths {
			path, ok := raw.(string)
			if !ok {
				return errors.New("acp: invalid personal Gemini policy path")
			}
			missing := false
			path = os.Expand(path, func(key string) string {
				value, ok := lookup(key)
				if !ok {
					missing = true
				}
				return value
			})
			if missing {
				return errors.New("acp: personal Gemini policy path has an unresolved environment variable")
			}
			if path == "~" {
				path = sourceHome
			} else if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
				path = filepath.Join(sourceHome, path[2:])
			}
			if !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}
			normalized = append(normalized, path)
		}
		settings[key] = normalized
	}
	return nil
}

func copyGeminiRestrictions(source, settings map[string]any) error {
	userSecurity, err := geminiSettingsObject(source, "security")
	if err != nil {
		return err
	}
	auth, err := geminiSettingsObject(userSecurity, "auth")
	if err != nil {
		return err
	}
	if enforced, exists := auth["enforcedType"]; exists && enforced != nil && enforced != "" &&
		enforced != geminiVertexAuth {
		return errors.New("acp: personal Gemini enforced authentication conflicts with Vertex")
	}
	for _, section := range []struct {
		name string
		keys []string
	}{
		{"security", []string{
			"folderTrust", "environmentVariableRedaction", "enablePermanentToolApproval",
			"blockGitExtensions", "allowedExtensions", "toolSandboxing",
			"disableYoloMode", "disableAlwaysAllow", "enableConseca",
		}},
		{"tools", []string{"core", "exclude", "confirmationRequired", "sandbox"}},
		{"mcp", []string{"excluded", "allowed"}},
		{"advanced", []string{"ignoreLocalEnv", "excludedEnvVars"}},
	} {
		original, err := geminiSettingsObject(source, section.name)
		if err != nil {
			return err
		}
		managed, err := geminiSettingsObject(settings, section.name)
		if err != nil {
			return err
		}
		for _, key := range section.keys {
			if value, exists := original[key]; exists {
				managed[key] = value
			}
		}
	}
	general, err := geminiSettingsObject(source, "general")
	if err != nil {
		return err
	}
	if mode, ok := general["defaultApprovalMode"].(string); ok && mode == "plan" {
		settings["general"] = map[string]any{"defaultApprovalMode": mode}
	}
	return nil
}

// Hold the same route's publication lock from the first policy read through both atomic writes.
func withGeminiSettingsLock(ctx context.Context, home string, retry time.Duration, write func() error) (err error) {
	if retry <= 0 {
		retry = 10 * time.Millisecond
	}
	dir, err := fileutil.OpenDirectory(home)
	if err != nil {
		return fmt.Errorf("acp: open private Gemini home: %w", err)
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	var lock *dirpublish.Lock
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		lock, err = dirpublish.AcquireLock(dir, ".gemini")
		if err == nil {
			break
		}
		if !errors.Is(err, dirpublish.ErrBusy) {
			return fmt.Errorf("acp: lock Gemini settings: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retry):
		}
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return write()
}
