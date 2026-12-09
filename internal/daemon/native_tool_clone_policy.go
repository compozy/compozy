package daemon

import (
	"encoding/json"
	"errors"

	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	return new(strings.TrimSpace(*value))
}

func cloneIntPtr(value *int) *int {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneRawMessagePtr(value *json.RawMessage) *json.RawMessage {
	if value == nil {
		return nil
	}
	return new(cloneJSON(*value))
}

func cloneJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

func nativeToolPolicyInputs(cfg *compozyconfig.Config) (toolspkg.PolicyInputs, error) {
	if cfg == nil {
		return toolspkg.PolicyInputs{}, errors.New("daemon: native tool config is required")
	}
	trustedSources := make([]toolspkg.SourceGrant, 0, len(cfg.Tools.Policy.TrustedSources))
	for _, raw := range cfg.Tools.Policy.TrustedSources {
		grant, err := toolspkg.ParseSourceGrant(raw)
		if err != nil {
			return toolspkg.PolicyInputs{}, err
		}
		trustedSources = append(trustedSources, grant)
	}
	return toolspkg.PolicyInputs{
		ToolsDisabled:        !cfg.Tools.Enabled,
		SystemPermissionMode: nativeToolPermissionMode(cfg.Permissions.Mode),
		ExternalDefault:      nativeToolExternalDefault(cfg.Tools.Policy.ExternalDefault),
		TrustedSources:       trustedSources,
	}, nil
}

func nativeToolPermissionMode(mode compozyconfig.PermissionMode) toolspkg.PermissionMode {
	switch mode {
	case compozyconfig.PermissionModeDenyAll:
		return toolspkg.PermissionModeDenyAll
	case compozyconfig.PermissionModeApproveReads:
		return toolspkg.PermissionModeApproveReads
	case compozyconfig.PermissionModeApproveEdits:
		return toolspkg.PermissionModeApproveEdits
	case compozyconfig.PermissionModeAuto:
		return toolspkg.PermissionModeAuto
	case compozyconfig.PermissionModeApproveAll:
		return toolspkg.PermissionModeApproveAll
	default:
		return ""
	}
}

func nativeToolExternalDefault(value compozyconfig.ToolsExternalDefault) toolspkg.ExternalDefault {
	switch value {
	case compozyconfig.ToolsExternalDefaultAsk:
		return toolspkg.ExternalDefaultAsk
	case compozyconfig.ToolsExternalDefaultEnabled:
		return toolspkg.ExternalDefaultEnabled
	default:
		return toolspkg.ExternalDefaultDisabled
	}
}
