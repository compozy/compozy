package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
	skillspkg "github.com/compozy/compozy/internal/skills"
)

const skillSourceRollbackTimeout = 5 * time.Second

type stagedSkillResourceRepublisher interface {
	SyncSkillsStaged(context.Context) (func(context.Context) error, error)
}

// skillsEnabledForConfig reports whether a config snapshot enables skills.
//
// The switch is a per-scope choice, so a snapshot states it for the scope it was resolved for.
func skillsEnabledForConfig(cfg *compozyconfig.Config) bool {
	if cfg == nil {
		return false
	}
	return cfg.Skills.Enabled
}

func (a daemonSettingsRuntimeApplier) applySkillSourceConfigChange(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
	base *compozyconfig.Config,
) []settingspkg.ApplyFailure {
	if a.state.skillsRegistry == nil {
		// The shared registry is created whenever some scope can have skills enabled, so a nil
		// registry means no scope can. A change that would turn skills on for a scope cannot be
		// published live, and the daemon keeps serving the scopes that already had them: the
		// registry is shared, so destroying it would strip the skills of every other profile.
		// The pending restart reports the change instead of silently dropping it.
		if skillsEnabledForConfig(next) && !skillsEnabledForConfig(previous) {
			return skillSourceApplyFailures(errors.New(
				"daemon: skills cannot be enabled live because the shared skills registry is not running",
			))
		}
		return nil
	}
	registryConfig := a.daemon.skillsRegistryConfig(base)
	if !skillSourceApplyRequired(ctx, previous, next, a.state.skillsRegistry, registryConfig) {
		return nil
	}
	if a.state.workspaceResolver != nil {
		a.state.workspaceResolver.InvalidateAll()
	}
	generation := skillspkg.ConfigGenerationFromContext(ctx)
	if generation <= 0 {
		generation = a.state.skillsRegistry.ConfigGeneration() + 1
		ctx = skillspkg.WithConfigGeneration(ctx, generation)
	}
	needsPublication, err := a.state.skillsRegistry.ApplyConfigGeneration(
		ctx,
		generation,
		registryConfig,
	)
	if err != nil {
		return skillSourceApplyFailures(a.state.skillsRegistry.SourceApplyFailureError(ctx, generation, err))
	}
	if !needsPublication {
		return nil
	}
	rollback, err := syncSkillResourcesStaged(ctx, a.state.agentSkillResources)
	if err != nil {
		return a.abortAndRestoreSkillSources(
			ctx,
			generation,
			a.state.skillsRegistry.SourceApplyFailureError(ctx, generation, err),
			rollback,
		)
	}
	if err := a.state.skillsRegistry.CommitConfigGeneration(ctx, generation); err != nil {
		return a.abortAndRestoreSkillSources(
			ctx,
			generation,
			a.state.skillsRegistry.SourceApplyFailureError(ctx, generation, err),
			rollback,
		)
	}
	return nil
}

// skillSourceApplyRequired reports whether the shared registry must be rebuilt. The registry
// publishes the profile-free global base, so the candidate base is compared against the policy the
// registry actually installed: a global-only change is invisible in the profile-aware snapshots and
// would otherwise leave the registry on the previous base while Settings records the new one.
func skillSourceApplyRequired(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
	registry *skillspkg.Registry,
	candidate skillspkg.RegistryConfig,
) bool {
	if skillRegistryConfigChanged(previous, next) {
		return true
	}
	if registryBaseChanged(registry, candidate) {
		return true
	}
	scope := skillspkg.SourceEventCorrelationFromContext(ctx).Scope
	return scope == string(settingspkg.ScopeProfile) || scope == string(settingspkg.ScopeWorkspace)
}

// registryBaseChanged reports whether the registry still carries the candidate profile-free base.
func registryBaseChanged(registry *skillspkg.Registry, candidate skillspkg.RegistryConfig) bool {
	if registry == nil {
		return false
	}
	installedDisabled, installedRoots := registry.InstalledGlobalPolicy()
	if !slices.Equal(installedDisabled, candidate.DisabledSkills) {
		return true
	}
	return !slices.Equal(installedRoots, candidate.GlobalSkillRoots)
}

func (a daemonSettingsRuntimeApplier) abortAndRestoreSkillSources(
	ctx context.Context,
	generation int64,
	cause error,
	rollback func(context.Context) error,
) []settingspkg.ApplyFailure {
	a.state.skillsRegistry.AbortConfigGeneration(generation)
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), skillSourceRollbackTimeout)
	defer cancel()
	if rollback != nil {
		if cleanupErr := rollback(cleanupCtx); cleanupErr != nil {
			cause = errors.Join(cause, fmt.Errorf("restore previous skill resources: %w", cleanupErr))
		}
	}
	return skillSourceApplyFailures(cause)
}

func syncSkillResourcesStaged(
	ctx context.Context,
	publisher agentSkillPublisher,
) (func(context.Context) error, error) {
	if publisher == nil {
		return nil, errors.New("daemon: skill resource publisher is unavailable")
	}
	if staged, ok := publisher.(stagedSkillResourceRepublisher); ok {
		return staged.SyncSkillsStaged(ctx)
	}
	if err := syncSkillResources(ctx, publisher); err != nil {
		return nil, err
	}
	return nil, nil
}

func syncSkillResources(ctx context.Context, publisher agentSkillPublisher) error {
	if publisher == nil {
		return errors.New("daemon: skill resource publisher is unavailable")
	}
	return ignoreHeldExtensions(publisher.SyncSkills(ctx))
}

func skillRegistryConfigChanged(previous *compozyconfig.Config, next *compozyconfig.Config) bool {
	if previous == nil || next == nil {
		return previous != next
	}
	return !slices.Equal(previous.Skills.Sources, next.Skills.Sources) ||
		!slices.Equal(previous.Skills.CustomSources, next.Skills.CustomSources) ||
		!slices.Equal(previous.Skills.DisabledSkills, next.Skills.DisabledSkills)
}

func skillSourceApplyFailures(err error) []settingspkg.ApplyFailure {
	return []settingspkg.ApplyFailure{configApplyFailure(
		"skill_sources",
		"Skill source sync failed",
		err,
	)}
}
