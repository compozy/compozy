package acp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

func preserveGeminiUserRestrictions(sourceHome, home, cwd string, lookup func(string) (string, bool), settings map[string]any) error {
	sourceDir := filepath.Join(sourceHome, ".gemini")
	source, err := readGeminiSettings(filepath.Join(sourceDir, "settings.json"))
	if err != nil {
		return err
	}
	for _, key := range []string{"policyPaths", "adminPolicyPaths"} {
		values, exists := source[key]
		if !exists || values == nil {
			continue
		}
		paths, ok := values.([]any)
		if !ok {
			return errors.New("acp: invalid personal Gemini policy paths")
		}
		normalized := make([]any, 0, len(paths))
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
	policyPath := filepath.Join(sourceDir, "policies")
	policyDir, err := fileutil.OpenDirectory(policyPath)
	if err == nil {
		if err := policyDir.Close(); err != nil {
			return errors.New("acp: cannot close personal Gemini policy directory")
		}
		paths, _ := settings["policyPaths"].([]any)
		settings["policyPaths"] = append(paths, policyPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("acp: cannot safely inspect personal Gemini policies")
	}
	userSecurity, err := geminiSettingsObject(source, "security")
	if err != nil {
		return err
	}
	auth, err := geminiSettingsObject(userSecurity, "auth")
	if err != nil {
		return err
	}
	if enforced, exists := auth["enforcedType"]; exists && enforced != nil && enforced != "" && enforced != "vertex-ai" {
		return errors.New("acp: personal Gemini enforced authentication conflicts with Vertex")
	}
	security, err := geminiSettingsObject(settings, "security")
	if err != nil {
		return err
	}
	for _, key := range []string{"folderTrust", "environmentVariableRedaction", "enablePermanentToolApproval", "blockGitExtensions", "allowedExtensions", "toolSandboxing", "disableYoloMode", "disableAlwaysAllow", "enableConseca"} {
		if value, exists := userSecurity[key]; exists {
			security[key] = value
		}
	}
	userTools, err := geminiSettingsObject(source, "tools")
	if err != nil {
		return err
	}
	tools, err := geminiSettingsObject(settings, "tools")
	if err != nil {
		return err
	}
	for _, key := range []string{"core", "exclude", "confirmationRequired", "sandbox"} {
		if value, exists := userTools[key]; exists {
			tools[key] = value
		}
	}
	userMCP, err := geminiSettingsObject(source, "mcp")
	if err != nil {
		return err
	}
	mcp, err := geminiSettingsObject(settings, "mcp")
	if err != nil {
		return err
	}
	for _, key := range []string{"excluded", "allowed"} {
		if value, exists := userMCP[key]; exists {
			mcp[key] = value
		}
	}
	general, err := geminiSettingsObject(source, "general")
	if err != nil {
		return err
	}
	if mode, ok := general["defaultApprovalMode"].(string); ok && mode == "plan" {
		settings["general"] = map[string]any{"defaultApprovalMode": "plan"}
	}
	trust, _, err := fileutil.ReadRegularFile(filepath.Join(sourceDir, "trustedFolders.json"), 4<<20)
	if errors.Is(err, os.ErrNotExist) {
		trust = []byte(`{}`)
		err = nil
	}
	if err != nil {
		return errors.New("acp: cannot safely read Gemini folder trust")
	}
	return fileutil.AtomicWriteFile(filepath.Join(home, ".gemini", "trustedFolders.json"), trust, 0o600)
}
