package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

func applyWorkspaceConfigOverlayFile(path string, dst *Config) error {
	return applyWorkspaceConfigOverlayFileTracked(path, dst, nil)
}

func applyWorkspaceConfigOverlayFileTracked(path string, dst *Config, cacheable *bool) error {
	if dst == nil {
		return errors.New("config: destination config is required")
	}
	warned := false
	overlay, migrated, err := loadPersistedConfigOverlayTracked(
		path,
		func(contents []byte, source string) (configOverlay, error) {
			return loadWorkspaceConfigOverlayBytesTracked(contents, source, &warned)
		},
		false,
	)
	if err != nil {
		return err
	}
	if (migrated || warned) && cacheable != nil {
		*cacheable = false
	}
	if err := applyConfigOverlayTracked(dst, &overlay, RoleFieldSourceWorkspace, cacheable); err != nil {
		return err
	}
	return nil
}

func loadWorkspaceOverlayForWrite(
	path string,
	target WriteTarget,
	rendered []byte,
) (configOverlay, error) {
	if target.isConfigTarget() && samePath(target.path, path) {
		return loadWorkspaceConfigOverlayBytes(rendered, path)
	}
	return loadPersistedConfigOverlayLocked(path, loadWorkspaceConfigOverlayBytes)
}

func loadWorkspaceConfigOverlayBytes(contents []byte, source string) (configOverlay, error) {
	return loadWorkspaceConfigOverlayBytesTracked(contents, source, nil)
}

func loadWorkspaceConfigOverlayBytesTracked(
	contents []byte,
	source string,
	warned *bool,
) (configOverlay, error) {
	overlay, err := loadConfigOverlayBytes(contents, source)
	if err != nil {
		if _, ok := errors.AsType[*UnknownKeysError](err); ok {
			return configOverlay{}, fmt.Errorf(
				"%w: %w. Remove the unknown keys, or rename or remove this file "+
					"if it belongs to the legacy CLI. CompozyOS does not support legacy CLI configuration",
				ErrWorkspaceConfigInvalid,
				err,
			)
		}
		return configOverlay{}, err
	}
	if err := validateWorkspaceConfigOverlayTracked(source, &overlay, warned); err != nil {
		return configOverlay{}, err
	}
	return overlay, nil
}

func validateWorkspaceConfigOverlay(path string, overlay *configOverlay) error {
	return validateWorkspaceConfigOverlayTracked(path, overlay, nil)
}

func validateWorkspaceConfigOverlayTracked(path string, overlay *configOverlay, warned *bool) error {
	if overlay == nil {
		return nil
	}
	ignoreWorkspaceReviewerModes(path, overlay, warned)
	if overlay.HTTP.Enabled != nil {
		return fmt.Errorf("workspace config %q: http.enabled is global-only", path)
	}
	if overlay.Session.AuthRecovery != (sessionAuthRecoveryOverlay{}) {
		return fmt.Errorf("workspace config %q: session.auth_recovery settings are global-only", path)
	}
	if overlay.Session.Messaging.MaxHops != nil {
		return fmt.Errorf("workspace config %q: session.messaging.max_hops is global-only", path)
	}
	if overlay.Session.Spawn != (sessionSpawnOverlay{}) {
		return fmt.Errorf("workspace config %q: session.spawn settings are global-only", path)
	}
	if overlay.ProviderProxy != nil {
		return fmt.Errorf("workspace config %q: provider_proxy requires user scope", path)
	}
	if overlay.ProviderUsage != nil {
		return fmt.Errorf("workspace config %q: provider_usage settings are global-only", path)
	}
	if overlay.ProviderAdapters != nil {
		return fmt.Errorf("workspace config %q: provider_adapters settings are global-only", path)
	}
	if overlay.Marketplace != nil {
		return fmt.Errorf("workspace config %q: marketplace catalog settings are global-only", path)
	}
	if overlay.Client.RequestTimeout != nil {
		return fmt.Errorf("workspace config %q: client settings are global-only", path)
	}
	if err := validateWorkspaceGlobalOnlySections(path, overlay); err != nil {
		return err
	}
	if err := validateWorkspaceObservability(path, &overlay.Observability); err != nil {
		return err
	}
	if overlay.MCP.StatusProbeTimeout != nil || overlay.MCP.ToolCallTimeout != nil ||
		overlay.MCP.Stdio != (mcpStdioOverlay{}) {
		return fmt.Errorf(
			"workspace config %q: mcp.status_probe_timeout, mcp.tool_call_timeout and mcp.stdio settings are global-only",
			path,
		)
	}
	return nil
}

func validateWorkspaceGlobalOnlySections(path string, overlay *configOverlay) error {
	if overlay.Shell != nil {
		return fmt.Errorf("workspace config %q: shell settings are global-only", path)
	}
	if key := overlay.Browser.globalKey(); key != "" {
		return fmt.Errorf("workspace config %q: browser.%s is global-only", path, key)
	}
	if overlay.Daemon.Restart.AskAfter != nil {
		return fmt.Errorf("workspace config %q: daemon.restart.ask_after is global-only", path)
	}
	if overlay.Daemon.KeepAwake != nil {
		return fmt.Errorf("workspace config %q: daemon.keep_awake is global-only", path)
	}
	if overlay.Desktop != nil {
		return fmt.Errorf("workspace config %q: desktop settings are global-only", path)
	}
	if overlay.Credentials != nil {
		return fmt.Errorf("workspace config %q: credentials require user scope", path)
	}
	if overlay.Vault != nil {
		return fmt.Errorf("workspace config %q: vault key settings are global-only", path)
	}
	return nil
}

func validateWorkspaceObservability(path string, overlay *observabilityOverlay) error {
	switch {
	case overlay.Pyroscope != nil:
		return fmt.Errorf("workspace config %q: %w", path, ErrPyroscopeGlobal)
	case overlay.Slow != nil:
		return fmt.Errorf(
			"workspace config %q: %w", path, ObservabilitySettingError("observability.slow settings are global-only"),
		)
	case overlay.Capture != nil:
		return fmt.Errorf(
			"workspace config %q: %w",
			path,
			ObservabilitySettingError("observability.capture settings are global-only"),
		)
	case overlay.OTel != nil:
		return fmt.Errorf("workspace config %q: observability.otel settings are global-only", path)
	}
	return nil
}

func ignoreWorkspaceReviewerModes(path string, overlay *configOverlay, warned *bool) {
	for name, provider := range overlay.Providers {
		if provider.ReviewerMode != nil {
			slog.Warn(
				"workspace reviewer_mode ignored; configure it globally or in a profile",
				"provider",
				name,
				"path",
				path,
			)
			if warned != nil {
				*warned = true
			}
			provider.ReviewerMode = nil
			overlay.Providers[name] = provider
		}
	}
}

func applyWorkspaceConfigWrite(
	workspaceRoot string,
	target WriteTarget,
	rendered []byte,
	cfg *Config,
) error {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	overlay, err := loadWorkspaceOverlayForWrite(workspaceConfigFile(workspaceRoot), target, rendered)
	if err != nil {
		return err
	}
	if err := applyConfigOverlay(cfg, &overlay, RoleFieldSourceWorkspace); err != nil {
		return fmt.Errorf("apply workspace config overlay: %w", err)
	}
	if err := applyConfigMCPSidecarContent(
		workspaceMCPJSONFile(workspaceRoot),
		target,
		rendered,
		cfg,
	); err != nil {
		return fmt.Errorf("load workspace MCP JSON: %w", err)
	}
	return nil
}
