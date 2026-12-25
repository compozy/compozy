package extensionpkg

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/vault"
)

const envTemplatePrefix = "{{env:"

// ErrInternalEnvTemplate reports a manifest template that reads the vault key or a daemon handoff.
var ErrInternalEnvTemplate = errors.New("extension: CompozyOS keeps this variable for itself")

func resolveManifestCommand(
	rootDir string,
	value string,
	getenv func(string) string,
	compozyExecutable func() (string, error),
) (string, error) {
	resolved, err := resolveManifestString(rootDir, value, getenv, compozyExecutable)
	if err != nil {
		return "", err
	}
	if resolved == "" {
		return "", nil
	}
	if filepath.IsAbs(resolved) {
		return filepath.Clean(resolved), nil
	}
	if strings.ContainsRune(resolved, filepath.Separator) || strings.HasPrefix(resolved, ".") {
		return resolvePathWithinRoot(rootDir, resolved)
	}
	return resolved, nil
}

func resolveManifestStringSlice(
	rootDir string,
	values []string,
	getenv func(string) string,
	compozyExecutable func() (string, error),
) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}

	resolved := make([]string, 0, len(values))
	for _, value := range values {
		item, err := resolveManifestString(rootDir, value, getenv, compozyExecutable)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, item)
	}
	return resolved, nil
}

func resolveManifestStringMap(
	rootDir string,
	env map[string]string,
	getenv func(string) string,
	compozyExecutable func() (string, error),
) (map[string]string, error) {
	if len(env) == 0 {
		return nil, nil
	}

	resolved := make(map[string]string, len(env))
	for key, value := range env {
		item, err := resolveManifestString(rootDir, value, getenv, compozyExecutable)
		if err != nil {
			return nil, err
		}
		resolved[key] = item
	}
	return resolved, nil
}

func resolveManifestString(
	rootDir string,
	value string,
	getenv func(string) string,
	compozyExecutable func() (string, error),
) (string, error) {
	resolved := strings.TrimSpace(value)
	if resolved == "" {
		return "", nil
	}

	resolved = strings.ReplaceAll(resolved, "{{config_dir}}", rootDir)
	if strings.Contains(resolved, "{{compozy_executable}}") {
		executable, err := resolveCompozyExecutable(compozyExecutable)
		if err != nil {
			return "", err
		}
		resolved = strings.ReplaceAll(resolved, "{{compozy_executable}}", executable)
	}
	for {
		start := strings.Index(resolved, envTemplatePrefix)
		if start < 0 {
			break
		}
		end := strings.Index(resolved[start:], "}}")
		if end < 0 {
			return "", fmt.Errorf("invalid env template %q", value)
		}
		end += start
		key := strings.TrimSpace(strings.TrimPrefix(resolved[start:end], envTemplatePrefix))
		if err := checkEnvTemplate(rootDir, key); err != nil {
			return "", err
		}
		resolved = resolved[:start] + getenvValue(getenv, key) + resolved[end+2:]
	}
	return resolved, nil
}

func checkEnvTemplate(rootDir string, name string) error {
	switch {
	case redact.IsInternalName(name):
		return fmt.Errorf("env template %q: %w", name, ErrInternalEnvTemplate)
	case vault.SecretLikeEnvName(name):
		return fmt.Errorf("env template %q must use secret_env", name)
	case vault.CredentialEnvName(name):
		slog.Warn("extension env template reads a credential; declare it in secret_env before v0.9.0",
			"name", name, "extension_dir", rootDir)
	}
	return nil
}

// envTemplateNames returns the daemon variables that a manifest value reads.
func envTemplateNames(value string) []string {
	var names []string
	for {
		_, rest, found := strings.Cut(value, envTemplatePrefix)
		name, tail, closed := strings.Cut(rest, "}}")
		if !found || !closed {
			return names
		}
		names = append(names, strings.TrimSpace(name))
		value = tail
	}
}

func resolveCompozyExecutable(compozyExecutable func() (string, error)) (string, error) {
	if compozyExecutable == nil {
		compozyExecutable = os.Executable
	}
	executable, err := compozyExecutable()
	if err != nil {
		return "", fmt.Errorf("resolve compozy executable template: %w", err)
	}
	trimmed := strings.TrimSpace(executable)
	if trimmed == "" {
		return "", errors.New("resolve compozy executable template: executable path is required")
	}
	if isGoTestBinary(trimmed) {
		return "", fmt.Errorf(
			"resolve compozy executable template: %q is a Go test binary, not a compozy executable",
			trimmed,
		)
	}
	return trimmed, nil
}

func isGoTestBinary(path string) bool {
	return strings.HasSuffix(filepath.Base(strings.TrimSpace(path)), ".test")
}

func getenvValue(getenv func(string) string, key string) string {
	if getenv == nil {
		return ""
	}
	return getenv(key)
}
