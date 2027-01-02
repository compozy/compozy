package settings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

func (s *service) updateConfigBackedSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	switch req.Section {
	case SectionGeneral:
		return s.updateGeneralSection(ctx, req)
	case SectionPersona:
		return s.updatePersonaSection(ctx, req)
	case SectionRoles:
		return s.updateRolesSection(ctx, req)
	case SectionAlwaysOn:
		return s.updateAlwaysOnSection(ctx, req)
	case SectionAutomation:
		return s.updateAutomationSection(ctx, req)
	case SectionWindowManager:
		return s.updateWindowManagerSection(ctx, req)
	case SectionCmdPalette:
		return s.updateCmdPaletteSection(ctx, req)
	case SectionAttention:
		return s.updateAttentionSection(ctx, req)
	case SectionProviderUsage:
		return s.updateProviderUsageSection(ctx, req)
	case SectionProviderAdapters:
		return s.updateProviderAdaptersSection(ctx, req)
	case SectionShell:
		return s.updateShellSection(ctx, req)
	case SectionObservability:
		return s.updateObservabilitySection(ctx, req)
	case SectionHooksExtensions:
		return s.updateHooksExtensionsSection(ctx, req)
	case SectionMarketplace:
		return s.updateMarketplaceSection(ctx, req)
	default:
		return MutationResult{}, notFoundError(fmt.Errorf("settings: unknown section %q", req.Section))
	}
}

func (s *service) updateRolesSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	loaded, err := s.loadRolesSectionUpdate(
		ctx,
		req.Scope,
		req.WorkspaceID,
	)
	if err != nil {
		return MutationResult{}, err
	}
	if req.Roles == nil {
		return MutationResult{}, validationError(errors.New("settings: roles section payload is required"))
	}
	desired := req.Roles.merge(&loaded.config.Roles)
	if err := desired.Validate("roles", &loaded.config); err != nil {
		return MutationResult{}, validationError(err)
	}
	changed := diffRolesSettings(&loaded.config.Roles, &desired)
	result, err := s.updateScopedConfigSection(
		ctx,
		req.Section,
		changed,
		loaded.target,
		loaded.scope,
		loaded.workspaceID,
		loaded.workspaceRoot,
		func(editor *compozyconfig.OverlayEditor) error {
			return applyRolesSettings(editor, &desired, changed)
		},
	)
	if result.projectWrite != nil {
		before := projectConfigWrite(
			loaded.workspaceRoot,
			result.writePath,
			&loaded.config,
			"role",
			string(compozyconfig.RoleAutoTitle),
		)
		if before != nil && before.Digest == result.projectWrite.Digest {
			result.projectWrite = nil
		}
	}
	return result, err
}

func (s *service) updateGeneralSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.General == nil {
		return MutationResult{}, validationError(errors.New("settings: general section payload is required"))
	}
	desired := *req.General
	desired.Daemon.ReloadTimeouts = normalizeDaemonReloadTimeouts(desired.Daemon.ReloadTimeouts)
	if desired.Terminal == (compozyconfig.TerminalConfig{}) {
		desired.Terminal = cfg.Terminal
	} else {
		if desired.PreserveTerminalAppearance {
			desired.Terminal.Appearance = cfg.Terminal.Appearance
		}
		if desired.PreserveTerminalAgentIdleTTL {
			desired.Terminal.AgentIdleTTL = cfg.Terminal.AgentIdleTTL
		}
	}
	if desired.Browser != nil {
		b := *desired.Browser
		if desired.PreserveIdleTabTimeout {
			b.IdleTabTimeout = cfg.Browser.IdleTabTimeout
		}
		if desired.PreserveFinishedTabTimeout {
			b.FinishedTabTimeout = cfg.Browser.FinishedTabTimeout
		}
		if desired.PreserveHumanControlTimeout {
			b.HumanControlTimeout = cfg.Browser.HumanControlTimeout
		}
		desired.Browser = &b
	}
	changes, err := desired.generalChanges(&cfg)
	if err != nil {
		return MutationResult{}, err
	}
	changed := append(diffGeneralSettings(&cfg, desired), changes.paths...)
	write := func(editor *compozyconfig.OverlayEditor) error {
		if err := changes.apply(editor); err != nil {
			return err
		}
		return applyGeneralSettings(editor, desired, changed)
	}
	result, err := s.updateConfigSection(ctx, req.Section, changed, target, write)
	result.hasLiveChanges = changes.hasLiveFields()
	return result, err
}

func (s *service) updateAutomationSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.Automation == nil {
		return MutationResult{}, validationError(errors.New("settings: automation section payload is required"))
	}
	desired := *req.Automation
	desired.Timezone = automationTimezoneOverride(&cfg, desired)
	changes, err := desired.precheckChanges(cfg.Automation.Prechecks)
	if err != nil {
		return MutationResult{}, err
	}
	changed := append(diffAutomationSettings(&cfg, desired), changes.paths...)
	write := func(editor *compozyconfig.OverlayEditor) error {
		if err := changes.apply(editor); err != nil {
			return err
		}
		return applyAutomationSettings(editor, desired)
	}
	result, err := s.updateConfigSection(ctx, req.Section, changed, target, write)
	result.hasLiveChanges = changes.hasLiveFields()
	return result, err
}

func (s *service) updateShellSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.Shell == nil {
		return MutationResult{}, validationError(errors.New("settings: shell section payload is required"))
	}
	desired := *req.Shell
	scopeWritten := desired.Sessions.Scope != ""
	if desired.Sessions.Sort == "" {
		desired.Sessions.Sort = cfg.Shell.Sessions.Sort
	}
	if !scopeWritten {
		desired.Sessions.Scope = cfg.Shell.Sessions.Scope
	}
	desired.Sessions.ScopeExplicit = scopeWritten
	if desired.Sessions.GroupBy == "" {
		desired.Sessions.GroupBy = cfg.Shell.Sessions.GroupBy
		desired.Sessions.GroupByExplicit = cfg.Shell.Sessions.GroupByExplicit
	} else {
		desired.Sessions.GroupByExplicit = true
	}
	desired.Sessions.ResolveGroupBy()
	if !desired.Sessions.ComputersExplicit {
		desired.Sessions.Computers = cfg.Shell.Sessions.Computers
		desired.Sessions.ComputersExplicit = cfg.Shell.Sessions.ComputersExplicit
	}
	if !desired.Sessions.AlwaysOnExplicit {
		desired.Sessions.AlwaysOn = cfg.Shell.Sessions.AlwaysOn
		desired.Sessions.AlwaysOnExplicit = cfg.Shell.Sessions.AlwaysOnExplicit
	}
	if !desired.Appearance.UIFontExplicit {
		desired.Appearance.UIFont = cfg.Shell.Appearance.UIFont
	}
	if !desired.Appearance.MonoFontExplicit {
		desired.Appearance.MonoFont = cfg.Shell.Appearance.MonoFont
	}
	if !desired.Appearance.TextSizeExplicit {
		desired.Appearance.TextSize = cfg.Shell.Appearance.TextSize
	}
	if !desired.Appearance.LetterSpacingExplicit {
		desired.Appearance.LetterSpacing = cfg.Shell.Appearance.LetterSpacing
	}
	if err := desired.Validate(); err != nil {
		return MutationResult{}, validationError(err)
	}
	changed := diffShellSettings(cfg.Shell, desired)
	result, err := s.updateConfigSection(
		ctx,
		req.Section,
		changed,
		target,
		func(editor *compozyconfig.OverlayEditor) error {
			return applyShellSettings(editor, desired)
		},
	)
	if err != nil {
		return result, err
	}
	if scopeWritten {
		result.Warnings = append(result.Warnings, compozyconfig.ShellScopeDeprecationWarning)
		if err := s.bumpShellScopeRevision(ctx); err != nil {
			return MutationResult{}, err
		}
	}
	return result, nil
}

func (s *service) updateObservabilitySection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.Observability == nil {
		return MutationResult{}, validationError(
			errors.New("settings: observability section payload is required"),
		)
	}
	changed := diffObservabilitySettings(cfg.Observability, *req.Observability)
	result, err := s.updateConfigSection(
		ctx,
		req.Section,
		changed,
		target,
		func(editor *compozyconfig.OverlayEditor) error {
			return applyObservabilitySettings(editor, *req.Observability, changed)
		},
	)
	if err == nil && slices.ContainsFunc(changed, func(path string) bool {
		return strings.HasPrefix(path, observabilityTranscriptsPrefix)
	}) {
		result.Warnings = append(result.Warnings, observabilityTranscriptsWarning)
	}
	return result, err
}

func (s *service) updateHooksExtensionsSection(
	ctx context.Context,
	req SectionUpdateRequest,
) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.HooksExtensions == nil {
		return MutationResult{}, validationError(
			errors.New("settings: hooks-extensions section payload is required"),
		)
	}
	changed := diffExtensionsSettings(cfg.Extensions, *req.HooksExtensions)
	return s.updateConfigSection(ctx, req.Section, changed, target, func(editor *compozyconfig.OverlayEditor) error {
		return applyExtensionsSettings(editor, *req.HooksExtensions)
	})
}

func (s *service) loadGlobalSectionUpdate(
	ctx context.Context,
	section SectionName,
	scope ScopeKind,
	workspaceID string,
) (compozyconfig.Config, compozyconfig.WriteTarget, error) {
	loaded, err := s.loadScopedSectionUpdate(ctx, section, scope, workspaceID, ScopeUser)
	if err != nil {
		return compozyconfig.Config{}, compozyconfig.WriteTarget{}, err
	}
	return loaded.config, loaded.target, nil
}

type scopedSectionUpdate struct {
	config        compozyconfig.Config
	target        compozyconfig.WriteTarget
	scope         ScopeKind
	workspaceID   string
	profileName   string
	workspaceRoot string
}

func (s *service) loadScopedSectionUpdate(
	ctx context.Context,
	section SectionName,
	scope ScopeKind,
	workspaceID string,
	allowedScopes ...ScopeKind,
) (scopedSectionUpdate, error) {
	return s.loadScopedSectionUpdateForProfile(
		ctx, section, scope, workspaceID, "", allowedScopes...,
	)
}

func (s *service) loadScopedSectionUpdateForProfile(
	ctx context.Context,
	section SectionName,
	scope ScopeKind,
	workspaceID string,
	profileName string,
	allowedScopes ...ScopeKind,
) (scopedSectionUpdate, error) {
	normalizedScope, normalizedWorkspaceID, err := s.normalizeReadScope(scope, workspaceID)
	if err != nil {
		return scopedSectionUpdate{}, fmt.Errorf("settings: update section %q: %w", section, err)
	}
	supported := slices.Contains(allowedScopes, normalizedScope)
	if !supported {
		return scopedSectionUpdate{}, conflictError(
			fmt.Errorf("settings: section %q does not support %s scope", section, normalizedScope),
		)
	}

	cfg, resolved, err := s.loadConfig(ctx, normalizedScope, normalizedWorkspaceID, profileName)
	if err != nil {
		return scopedSectionUpdate{}, fmt.Errorf(
			"settings: load section %q config: %w",
			section,
			err,
		)
	}

	writeScope := compozyconfig.WriteScopeUser
	workspaceRoot := ""
	if resolved != nil {
		workspaceRoot = resolved.RootDir
	}
	if normalizedScope == ScopeWorkspace {
		if resolved == nil {
			return scopedSectionUpdate{}, errors.New("settings: resolved workspace is required for section update")
		}
		writeScope = compozyconfig.WriteScopeWorkspace
	}
	if normalizedScope == ScopeProfile {
		writeScope = compozyconfig.WriteScopeProfile
	}
	target, err := compozyconfig.ResolveConfigWriteTarget(s.homePaths, workspaceRoot, writeScope, profileName)
	if err != nil {
		return scopedSectionUpdate{}, fmt.Errorf(
			"settings: resolve section %q write target: %w",
			section,
			err,
		)
	}

	return scopedSectionUpdate{
		config:        cfg,
		target:        target,
		scope:         normalizedScope,
		workspaceID:   normalizedWorkspaceID,
		profileName:   strings.TrimSpace(profileName),
		workspaceRoot: workspaceRoot,
	}, nil
}

func (s *service) loadRolesSectionUpdate(
	ctx context.Context,
	scope ScopeKind,
	workspaceID string,
) (scopedSectionUpdate, error) {
	return s.loadScopedSectionUpdate(ctx, SectionRoles, scope, workspaceID, ScopeUser, ScopeWorkspace)
}

func (s *service) updateConfigSection(
	ctx context.Context,
	section SectionName,
	changed []string,
	target compozyconfig.WriteTarget,
	mutate func(*compozyconfig.OverlayEditor) error,
) (MutationResult, error) {
	return s.updateScopedConfigSection(ctx, section, changed, target, ScopeUser, "", "", mutate)
}

func (s *service) updateScopedConfigSection(
	ctx context.Context,
	section SectionName,
	changed []string,
	target compozyconfig.WriteTarget,
	scope ScopeKind,
	workspaceID string,
	workspaceRoot string,
	mutate func(*compozyconfig.OverlayEditor) error,
) (MutationResult, error) {
	return s.updateScopedConfigSectionForProfile(
		ctx, section, changed, target, scope, workspaceID, "", workspaceRoot, mutate,
	)
}

func (s *service) updateScopedConfigSectionForProfile(
	ctx context.Context,
	section SectionName,
	changed []string,
	target compozyconfig.WriteTarget,
	scope ScopeKind,
	workspaceID string,
	profileName string,
	workspaceRoot string,
	mutate func(*compozyconfig.OverlayEditor) error,
) (MutationResult, error) {
	if len(changed) == 0 {
		return MutationResult{
			Section:     section,
			Scope:       scope,
			WriteTarget: target.Kind(),
			WorkspaceID: workspaceID,
			ProfileName: strings.TrimSpace(profileName),
			Behavior:    MutationBehaviorAppliedNow,
			Applied:     true,
			Warnings:    []string{sectionsNoChangesValue},
			Lifecycle:   lifecycle.Live,
			DiffClass:   lifecycle.DiffClassForRoot(string(section)),
			writePath:   target.Path(),
		}, nil
	}

	classification, err := ClassifyMutation(MutationDescriptor{Section: section, ChangedFields: changed})
	if err != nil {
		return MutationResult{}, err
	}

	committed, err := s.editConfigOverlay(ctx, workspaceRoot, target, mutate)
	if err != nil {
		return MutationResult{}, fmt.Errorf("settings: write section %q: %w", section, err)
	}

	result := MutationResult{
		Section:         section,
		Scope:           scope,
		WriteTarget:     target.Kind(),
		WorkspaceID:     workspaceID,
		ProfileName:     strings.TrimSpace(profileName),
		Behavior:        classification.Behavior,
		Applied:         classification.Applied,
		RestartRequired: classification.RestartRequired,
		RestartScope:    classification.RestartScope,
		Lifecycle:       classification.Lifecycle,
		DiffClass:       classification.DiffClass,
		writePath:       target.Path(),
	}
	if section == SectionRoles && slices.Contains(changed, "roles.auto_title.fallback_chain") {
		result.projectWrite = projectConfigWrite(
			workspaceRoot,
			result.writePath,
			&committed,
			"role",
			string(compozyconfig.RoleAutoTitle),
		)
	}
	return result, nil
}
