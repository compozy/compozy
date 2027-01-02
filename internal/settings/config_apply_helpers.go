package settings

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

func (s *service) classifySectionApplyRequest(
	ctx context.Context,
	req SectionUpdateRequest,
) lifecycle.Lifecycle {
	switch req.Section {
	case SectionSkills:
		if req.Skills == nil {
			return lifecycle.Live
		}
		return s.classifySkillsRequest(ctx, req)
	case SectionAutomation:
		return s.classifyAutomationRequest(ctx, req)
	case SectionGeneral:
		if req.General == nil {
			return lifecycle.RestartRequired
		}
		return s.classifyGeneralRequest(ctx, req)
	case SectionPersona:
		if req.Persona == nil {
			return lifecycle.Live
		}
		return s.classifyPersonaRequest(ctx, req)
	case SectionRoles:
		if req.Roles == nil {
			return lifecycle.Live
		}
		return s.classifyRolesRequest(ctx, req)
	case SectionHooksExtensions:
		if req.HooksExtensions == nil {
			return lifecycle.RestartRequired
		}
		return s.classifyHooksExtensionsRequest(ctx, req)
	default:
		return s.classifyRuntimeSectionApplyRequest(ctx, req)
	}
}

func (s *service) classifyRuntimeSectionApplyRequest(
	ctx context.Context,
	req SectionUpdateRequest,
) lifecycle.Lifecycle {
	switch req.Section {
	case SectionAlwaysOn:
		if req.AlwaysOn == nil {
			return lifecycle.Live
		}
		cfg, _, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
		if err != nil {
			return lifecycle.RestartRequired
		}
		_, changed := alwaysOnChanges(&cfg, req.AlwaysOn)
		return lifecycleForChangedPaths(changed, lifecycle.RestartRequired)
	case SectionWindowManager:
		if !hasWindowManagerMutation(req) {
			return lifecycle.Live
		}
		return s.classifyWindowManagerRequest(ctx, req)
	case SectionCmdPalette:
		if req.CmdPalette == nil {
			return lifecycle.Live
		}
		return s.classifyCmdPaletteRequest(ctx, req)
	case SectionAttention:
		if req.Attention == nil {
			return lifecycle.Live
		}
		return s.classifyAttentionRequest(ctx, req)
	case SectionProviderUsage, SectionProviderAdapters:
		return lifecycle.Live
	case SectionMarketplace:
		return lifecycle.Live
	case SectionShell:
		return lifecycleForChangedPaths([]string{
			"shell.sessions.sort",
			"shell.sessions.scope",
			"shell.appearance.ui_font",
			"shell.appearance.mono_font",
			"shell.appearance.text_size",
			"shell.appearance.letter_spacing",
		}, lifecycle.Live)
	default:
		return lifecycle.RestartRequired
	}
}

func lifecycleForChangedPaths(paths []string, fallback lifecycle.Lifecycle) lifecycle.Lifecycle {
	if len(paths) == 0 {
		return lifecycle.Live
	}
	configLifecycle, _, err := lifecycle.ClassifyPaths(paths)
	if err != nil {
		return fallback
	}
	return configLifecycle
}

func (s *service) collectionItemExistsBeforeMutation(
	ctx context.Context,
	req CollectionRequest,
	name string,
) (bool, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return false, nil
	}
	if req.Collection == CollectionMCPServers {
		scope, workspaceID, err := s.normalizeReadScope(req.Scope, req.WorkspaceID)
		if err != nil {
			return false, err
		}
		profileName, err := normalizeSettingsProfileName(scope, req.ProfileName)
		if err != nil {
			return false, err
		}
		_, err = s.resolveMCPAuthDefinition(ctx, MCPAuthTargetRequest{
			Scope: scope, WorkspaceID: workspaceID, ProfileName: profileName,
			Name: trimmedName, Owner: req.Owner,
		})
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	envelope, err := s.ListCollection(ctx, req)
	if err != nil {
		return false, err
	}
	switch req.Collection {
	case CollectionProviders:
		for i := range envelope.Providers {
			item := &envelope.Providers[i]
			if item.Name == trimmedName {
				return true, nil
			}
		}
	case CollectionHooks:
		for i := range envelope.Hooks {
			item := &envelope.Hooks[i]
			if item.Name == trimmedName {
				return true, nil
			}
		}
	}
	return false, nil
}

func automationSettingsFromConfig(cfg *compozyconfig.Config) AutomationSettings {
	return AutomationSettings{
		Enabled:                   cfg.Automation.Enabled,
		Timezone:                  cfg.AutomationTimezone(),
		PrechecksEnabled:          new(cfg.Automation.Prechecks.Enabled),
		PrechecksTimeout:          new(cfg.Automation.Prechecks.Timeout),
		PrechecksMaxConcurrent:    new(cfg.Automation.Prechecks.MaxConcurrent),
		PrechecksMinInterval:      new(cfg.Automation.Prechecks.MinInterval),
		PrechecksFailureThreshold: new(cfg.Automation.Prechecks.FailureThreshold),
		TimezoneInherited:         strings.TrimSpace(cfg.Automation.Timezone) == "",
		MaxConcurrentJobs:         cfg.Automation.MaxConcurrentJobs,
		DefaultFireLimit:          cfg.Automation.DefaultFireLimit,
	}
}

func cloneActiveConfig(cfg *compozyconfig.Config) compozyconfig.Config {
	cloned := *cfg
	cloned.Tools.Terminal = cfg.Tools.Terminal.Clone()
	cloned.ProviderProxy.Providers = maps.Clone(cfg.ProviderProxy.Providers)
	cloned.ProviderUsage = cfg.ProviderUsage.Clone()
	cloned.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
	// slices.Clone keeps an empty list different from an unset one, so a clone never looks like a change.
	cloned.MCPServers = slices.Clone(cfg.MCPServers)
	cloned.Hooks.Declarations = slices.Clone(cfg.Hooks.Declarations)
	cloned.Roles = compozyconfig.CloneRolesConfig(&cfg.Roles)
	cloned.RoleSources = compozyconfig.CloneRoleFieldSources(cfg.RoleSources)
	cloned.WindowManager = cloneWindowManagerConfig(cfg.WindowManager)
	cloned.CmdPalette = compozyconfig.CloneCmdPaletteConfig(cfg.CmdPalette)
	cloned.Attention = cloneAttentionConfig(cfg.Attention)
	return cloned
}
