package providers

import (
	pathpkg "path"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerauth"
)

// ProviderLoginPresence is the safe tri-state availability of a configured login executable.
type ProviderLoginPresence string

const (
	ProviderLoginPresencePresent ProviderLoginPresence = "present"
	ProviderLoginPresenceMissing ProviderLoginPresence = "missing"
	ProviderLoginPresenceUnknown ProviderLoginPresence = "unknown"
)

// ProviderLoginDescriptor is the only public-safe projection of auth_login_command.
type ProviderLoginDescriptor struct {
	Configured        bool                  `json:"configured"`
	Source            string                `json:"source,omitempty"`
	Executable        string                `json:"executable,omitempty"`
	Presence          ProviderLoginPresence `json:"presence"`
	RecommendedAction ProviderFailureAction `json:"recommended_action,omitempty"`
}

// DescribeProviderLogin derives safe login metadata without retaining the command line.
func DescribeProviderLogin(
	provider compozyconfig.ProviderConfig,
	nativeCLI *providerauth.NativeCLIStatus,
	classification Classification,
) ProviderLoginDescriptor {
	if provider.VertexEnabled() {
		return ProviderLoginDescriptor{
			Presence:          ProviderLoginPresenceUnknown,
			RecommendedAction: actionForClassification(classification),
		}
	}
	command := strings.TrimSpace(provider.AuthLoginCmd)
	if command == "" {
		return describeACPMethodLogin(provider, nativeCLI, classification)
	}
	descriptor := ProviderLoginDescriptor{
		Configured:        true,
		Presence:          ProviderLoginPresenceUnknown,
		RecommendedAction: actionForClassification(classification),
	}
	descriptor.Source = providerauth.NativeCLISourceAuthLogin
	parsed, err := providerauth.ParseCommand(command)
	if err != nil {
		return withParseFallback(descriptor, classification)
	}
	return finishLoginDescriptor(descriptor, parsed.Executable, nativeCLI)
}

// describeACPMethodLogin derives the safe descriptor for protocol-owned login:
// only the launch executable basename and its presence, never arguments,
// paths, environment, or account identity.
func withParseFallback(descriptor ProviderLoginDescriptor, classification Classification) ProviderLoginDescriptor {
	if descriptor.RecommendedAction == ProviderFailureActionNone &&
		classification.State != ProviderAuthStateAuthenticated &&
		classification.State != ProviderAuthStateNone {
		descriptor.RecommendedAction = ProviderFailureActionInspect
	}
	return descriptor
}

func describeACPMethodLogin(
	provider compozyconfig.ProviderConfig,
	nativeCLI *providerauth.NativeCLIStatus,
	classification Classification,
) ProviderLoginDescriptor {
	descriptor := ProviderLoginDescriptor{
		Presence:          ProviderLoginPresenceUnknown,
		RecommendedAction: actionForClassification(classification),
	}
	if strings.TrimSpace(provider.AuthACPMethod) == "" {
		return descriptor
	}
	descriptor.Configured = true
	descriptor.Source = providerauth.NativeCLISourceAuthACPMethod
	parsed, err := providerauth.ParseCommand(provider.Command)
	if err != nil {
		return withParseFallback(descriptor, classification)
	}
	return finishLoginDescriptor(descriptor, parsed.Executable, nativeCLI)
}

func finishLoginDescriptor(
	descriptor ProviderLoginDescriptor,
	executable string,
	nativeCLI *providerauth.NativeCLIStatus,
) ProviderLoginDescriptor {
	descriptor.Executable = providerLoginExecutableBase(executable)
	if nativeCLI == nil || providerLoginExecutableBase(nativeCLI.Command) != descriptor.Executable {
		return descriptor
	}
	if strings.TrimSpace(nativeCLI.Error) != "" {
		return descriptor
	}
	if nativeCLI.Present {
		// A resolved path that is not the named executable (for example the npm
		// runner behind an inherited OpenCode command) is not login proof.
		resolvedBase := providerLoginExecutableBase(nativeCLI.Path)
		if resolvedBase != "" && !sameProviderLoginExecutable(descriptor.Executable, resolvedBase) {
			return descriptor
		}
		descriptor.Presence = ProviderLoginPresencePresent
	} else {
		descriptor.Presence = ProviderLoginPresenceMissing
	}
	return descriptor
}

// sameProviderLoginExecutable compares names ignoring case and a platform suffix.
func sameProviderLoginExecutable(expected string, resolved string) bool {
	strip := func(value string) string {
		value = strings.ToLower(value)
		return strings.TrimSuffix(value, strings.ToLower(pathpkg.Ext(value)))
	}
	return strip(expected) == strip(resolved)
}

func providerLoginExecutableBase(executable string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(executable), `\`, "/")
	if normalized == "" {
		return ""
	}
	base := pathpkg.Base(normalized)
	if base == "." || base == "/" {
		return ""
	}
	return base
}
