package redact

import (
	"slices"
	"strings"
)

const (
	// InternalEnvPrefix marks one-shot handoff variables between a CompozyOS process and its child.
	InternalEnvPrefix = "COMPOZY_INTERNAL_"

	vaultKeyEnvName = "COMPOZY_VAULT_KEY"
)

// secretNameNeedles and secretNameSuffixes are the shared classifier of environment variables that
// carry a credential.
var (
	secretNameNeedles = []string{
		"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "API_KEY", "APIKEY", "ACCESS_KEY",
		"PRIVATE_KEY", "PRIVATEKEY", "AUTHORIZATION", "BEARER", "CREDENTIAL", "COOKIE",
	}
	secretNameSuffixes = []string{"_KEY", "_PAT", "_PWD"}
)

// IsSecretName reports whether an environment variable name conventionally carries a credential.
func IsSecretName(name string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(name))
	return slices.ContainsFunc(secretNameNeedles, func(needle string) bool {
		return strings.Contains(normalized, needle)
	}) || slices.ContainsFunc(secretNameSuffixes, func(suffix string) bool {
		return strings.HasSuffix(normalized, suffix)
	})
}

// IsInternalName reports whether CompozyOS keeps an environment variable for itself: the key of the
// vault and the one-shot handoffs. No configuration, extension or child process may read it.
func IsInternalName(name string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(name))
	return normalized == vaultKeyEnvName || strings.HasPrefix(normalized, InternalEnvPrefix)
}
