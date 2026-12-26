package procutil

import (
	"os"
	"path"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/redact"
)

// InternalHandoffEnvPrefix marks variables that carry one-shot handoff state between a
// CompozyOS process and the specific process it launches. They must never reach ordinary children.
const InternalHandoffEnvPrefix = redact.InternalEnvPrefix

const InternalAccountTokenEnv = "COMPOZY_INTERNAL_ACCOUNT_TOKEN"

// caTrustEnvKeys name the CA bundles that let children trust a TLS-inspecting network (Netskope,
// Zscaler, corporate proxies). They hold public file paths, never sensitive values.
var caTrustEnvKeys = []string{"NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE", "SSL_CERT_DIR", "SSL_CERT_FILE"}

// CATrustEnvKeys returns the CA trust variables every allowlisted child environment passes through.
func CATrustEnvKeys() []string {
	return slices.Clone(caTrustEnvKeys)
}

// FilteredDaemonEnv returns process environment entries safe to pass to child processes.
// It drops credential-shaped variables and internal handoff variables.
func FilteredDaemonEnv(base []string) []string {
	return filterDaemonEnv(base, ordinaryChild)
}

// WithoutInternalHandoffEnv returns a copy of env without internal handoff variables.
func WithoutInternalHandoffEnv(env []string) []string {
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if InternalHandoffEnvName(name) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

// InternalHandoffEnvName reports whether name is an internal handoff variable.
func InternalHandoffEnvName(name string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), InternalHandoffEnvPrefix)
}

type envTarget uint8

const (
	ordinaryChild envTarget = iota
	detachedChild
	daemonChild
)

func (target envTarget) allows(name string) bool {
	if target == daemonChild {
		// Only the internal handoff carries the account token. The daemon has no session identity.
		switch strings.ToUpper(name) {
		case "COMPOZY_ACCOUNT_TOKEN", "COMPOZY_SESSION_ID", "COMPOZY_AGENT":
			return false
		}
		return true
	}
	if target == detachedChild && name == InternalAccountTokenEnv {
		return true
	}
	return !SensitiveEnvName(name) && (target == detachedChild || !InternalHandoffEnvName(name))
}

func filterDaemonEnv(base []string, target envTarget) []string {
	env := base
	if env == nil {
		env = os.Environ()
	}

	appImage, appDir := "", ""
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		switch name {
		case "APPIMAGE":
			appImage = value
		case "APPDIR":
			appDir = value
		}
	}
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			continue
		}
		if !target.allows(parts[0]) {
			continue
		}
		if appImage != "" {
			switch parts[0] {
			case "APPIMAGE", "APPDIR", "ARGV0", "OWD":
				continue
			case "LD_LIBRARY_PATH":
				value := appImageLibraryPath(parts[1], appDir)
				if value == "" {
					continue
				}
				entry = "LD_LIBRARY_PATH=" + value
			}
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func appImageLibraryPath(value, appDir string) string {
	appDir = path.Clean(appDir)
	kept := make([]string, 0)
	for entry := range strings.SplitSeq(strings.ReplaceAll(value, ";", ":"), ":") {
		cleaned := path.Clean(entry)
		if path.IsAbs(appDir) && appDir != "/" &&
			(cleaned == appDir || strings.HasPrefix(cleaned, appDir+"/")) {
			continue
		}
		mounted := false
		// Old AppImage mounts can survive in the inherited library search path.
		if path.IsAbs(cleaned) {
			for component := range strings.SplitSeq(cleaned, "/") {
				if strings.HasPrefix(component, ".mount_") {
					mounted = true
					break
				}
			}
		}
		if !mounted {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, ":")
}

// IsolatedDaemonEnv returns only the fixed operational environment allowlist
// needed to launch local subprocesses. It intentionally drops all non-allowlisted
// daemon variables, including provider CLI credentials.
func IsolatedDaemonEnv(base []string) []string {
	env := base
	if env == nil {
		env = os.Environ()
	}

	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(parts[0]))
		if SensitiveEnvName(name) || InternalHandoffEnvName(name) || !safeDaemonEnvName(name) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, childNetworkEntries(env)...)
}

// SensitiveEnvName reports whether an environment variable name commonly carries credentials.
func SensitiveEnvName(name string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(name))
	if normalized == "" {
		return false
	}
	// A child process can lose a harmless AUTH or SESSION variable, so this filter is wider than the
	// shared classifier.
	return redact.IsSecretName(normalized) ||
		strings.Contains(normalized, "AUTH") || strings.Contains(normalized, "SESSION")
}

func safeDaemonEnvName(name string) bool {
	switch name {
	case "PATH",
		"HOME",
		"USER",
		"LOGNAME",
		"SHELL",
		"TMPDIR",
		"TMP",
		"TEMP",
		"LANG",
		"LC_ALL",
		"LC_CTYPE",
		"TERM",
		"COLORTERM",
		"NO_COLOR",
		"FORCE_COLOR",
		"COMPOZY_HOME",
		"COMPOZY_CONFIG",
		"COMPOZY_LOG_LEVEL",
		"PROVIDER_HOME",
		"PROVIDER_CODEX_HOME":
		return true
	default:
		return strings.HasPrefix(name, "LC_") ||
			strings.HasPrefix(name, "XDG_")
	}
}
