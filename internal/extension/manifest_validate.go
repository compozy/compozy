package extensionpkg

import (
	"strings"

	"github.com/compozy/compozy/internal/extension/surfaces"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

func validateManifestIdentity(manifest *Manifest) error {
	if err := requireField(manifestNameKey, manifest.Name); err != nil {
		return err
	}
	if manifest.Format == FormatAgentPlugin && strings.TrimSpace(manifest.Version) == "" {
		return nil
	}
	if err := requireField(manifestVersionKey, manifest.Version); err != nil {
		return err
	}
	return validateSemanticVersionField(manifestVersionKey, manifest.Version)
}

// validateManifestRuntime checks native compatibility and subprocess declarations before resource loading.
func validateManifestRuntime(manifest *Manifest) error {
	if err := validateManifestProfiles(manifest); err != nil {
		return err
	}
	if manifest.Format != FormatAgentPlugin {
		if err := validateNativeManifestCompatibility(manifest); err != nil {
			return err
		}
	}
	if err := validateEnvRequirements("requires_env", manifest.RequiresEnv); err != nil {
		return err
	}
	return validateManifestEnvMaps(
		"subprocess", "extensions", manifest.Subprocess.Env, manifest.Subprocess.SecretEnv,
	)
}

// validateNativeManifestCompatibility requires a native minimum and verifies it against the running build.
func validateNativeManifestCompatibility(manifest *Manifest) error {
	if err := requireField(manifestMinCompozyVersionKey, manifest.MinCompozyVersion); err != nil {
		return err
	}
	if err := validateSemanticVersionField(manifestMinCompozyVersionKey, manifest.MinCompozyVersion); err != nil {
		return err
	}
	for _, tool := range manifest.Resources.Tools {
		if !tool.OperatorOnly {
			continue
		}
		if err := validateFeatureFloor(
			manifest.MinCompozyVersion, "operator-only tools", extensionprotocol.OperatorOnlyFloor,
		); err != nil {
			return err
		}
		break
	}
	return ValidateDaemonCompatibility(manifest.MinCompozyVersion)
}

func validateManifestResources(manifest *Manifest) error {
	if err := ValidateManifestInputs(manifest); err != nil {
		return err
	}
	if err := validateManifestRequires(manifest); err != nil {
		return err
	}
	if err := validateManifestMCPPolicies(manifest.Resources.MCPServers); err != nil {
		return err
	}
	if err := validateScopedHooks(manifest); err != nil {
		return err
	}
	if err := validateManifestHookEnv(manifest.Resources.Hooks); err != nil {
		return err
	}
	if err := validateManifestMCPServerEnv(manifest); err != nil {
		return err
	}
	if err := validateManifestCommandResources(manifest); err != nil {
		return err
	}
	if err := validateManifestTranscript(manifest); err != nil {
		return err
	}
	if _, err := validateManifestCmdPalette(manifest); err != nil {
		return err
	}
	return validateManifestSessionPanels(manifest)
}

func validateScopedHooks(manifest *Manifest) error {
	for i := range manifest.Resources.Hooks {
		hook := &manifest.Resources.Hooks[i]
		if !hook.Matcher.OwnSessionAnnotation {
			continue
		}
		if err := validateFeatureFloor(
			manifest.MinCompozyVersion, "annotation-scoped hooks", extensionprotocol.ScopedHookFloor,
		); err != nil {
			return err
		}
		if !hookspkg.MatcherFieldAllowedForEvent(hookspkg.HookEvent(hook.Event), "own_session_annotation") {
			return &ManifestValidationError{
				Field: "resources.hooks.matcher.own_session_annotation",
				Value: hook.Event, Message: "requires tool.pre_call, tool.post_call or turn.end",
			}
		}
	}
	return nil
}

func validateManifestCapabilities(manifest *Manifest) error {
	if err := validateDottedIdentifiers(
		manifestFieldCapabilitiesProvides, manifest.Capabilities.Provides, false,
	); err != nil {
		return err
	}
	if err := validateProvideCapabilities(manifest.Capabilities.Provides); err != nil {
		return err
	}
	if err := manifest.validateModelSourceCapability(); err != nil {
		return err
	}
	return nil
}

func validateManifestPermissions(manifest *Manifest) error {
	if err := validateSlashIdentifiers("permissions.requires", manifest.Permissions.Requires); err != nil {
		return err
	}
	return validatePermissionMethods(manifest.Permissions.Requires)
}

func validateManifestPublication(manifest *Manifest) error {
	if _, err := surfaces.ResolveManifestRequest(
		manifest.Resources.Publish.Families,
		manifest.Resources.Publish.MaxScope,
	); err != nil {
		return &ManifestValidationError{Field: manifestResourcesPublishPath, Message: err.Error()}
	}
	return nil
}
