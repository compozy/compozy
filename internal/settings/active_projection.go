package settings

import (
	"context"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

// projectActiveConfig applies the lifecycle matrix to each changed path. liveRoots names the entries
// that the caller adds or removes at once, although an edit of the same path needs a restart. The
// result is a partial configuration: fields whose change stays pending keep their active values.
func projectActiveConfig(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	liveRoots ...[]string,
) (compozyconfig.Config, error) {
	roots := slices.Concat(liveRoots, restatedProviderEntries(active, desired))
	return projectActiveConfigWith(active, desired, func(path []string) bool {
		return isLiveConfigPath(path) || slices.ContainsFunc(roots, func(root []string) bool {
			return len(path) >= len(root) && slices.Equal(path[:len(root)], root)
		})
	})
}

// projectAllowedConfig applies only the changed paths a reload may take live while another
// change stays pending for a restart.
func projectAllowedConfig(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	livePaths []string,
) (compozyconfig.Config, error) {
	allowed := make(map[string]struct{}, len(livePaths))
	for _, path := range livePaths {
		allowed[path] = struct{}{}
	}
	return projectActiveConfigWith(active, desired, func(path []string) bool {
		_, ok := allowed[strings.Join(path, ".")]
		return ok
	})
}

func projectActiveConfigWith(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	takes func([]string) bool,
) (compozyconfig.Config, error) {
	projected := compozyconfig.ProjectConfig(active, desired, takes)
	if defaultProviderMissing(&projected.Config) {
		projected = compozyconfig.ProjectConfig(active, desired, func(path []string) bool {
			return path[0] != sectionsDefaultsKey && takes(path)
		})
	}
	if err := projected.Config.Validate(); err != nil {
		return compozyconfig.Config{}, newProjectionValidationError(err)
	}
	return projected.Config, nil
}

// isLiveConfigPath reports whether the running daemon can take a change of path. A path without a
// lifecycle rule waits for a restart.
func isLiveConfigPath(path []string) bool {
	rule, err := lifecycle.ClassifyPath(strings.Join(path, "."))
	return err == nil && rule.Lifecycle != lifecycle.RestartRequired
}

// defaultProviderMissing reports a default provider whose new entry still waits for a restart.
func defaultProviderMissing(cfg *compozyconfig.Config) bool {
	provider := compozyconfig.CanonicalProviderName(strings.TrimSpace(cfg.Defaults.Provider))
	return provider != "" && !providerDeclared(cfg, provider)
}

// collectionLiveRoots names the complete entry of a provider that Settings adds or removes. A provider
// that the active config does not declare applies complete, together with an earlier pending edit.
func collectionLiveRoots(
	active *compozyconfig.Config,
	collection CollectionName,
	configLifecycle lifecycle.Lifecycle,
	name string,
) [][]string {
	if collection != CollectionProviders {
		return nil
	}
	providerID := compozyconfig.CanonicalProviderName(strings.TrimSpace(name))
	switch configLifecycle {
	case lifecycle.LiveAdd, lifecycle.LiveRemoveIfUnused:
	case lifecycle.Live:
		if providerDeclared(active, providerID) {
			return nil
		}
	default:
		return nil
	}
	return [][]string{{string(CollectionProviders), providerID}}
}

// recordMutationApply records a persisted Settings change and applies only the live part of the
// desired config.
func (s *service) recordMutationApply(
	ctx context.Context,
	result MutationResult,
	liveRoots ...[]string,
) (ApplyResult, error) {
	apply, _, err := s.recordProjectedMutationApply(ctx, result, liveRoots...)
	return apply, err
}

// recordProjectedMutationApplyFrom records a mutation whose active transition was already
// projected, so callers with a custom projector keep the same recording and runtime path.
func (s *service) recordProjectedMutationApplyFrom(
	ctx context.Context,
	result MutationResult,
	state *activeSnapshot,
	desiredHash string,
	projection *activeProjection,
) (ApplyResult, error) {
	ctx, err := s.withSkillSourceEventCorrelation(ctx, result)
	if err != nil {
		return ApplyResult{}, err
	}
	configLifecycle := mutationLifecycle(result)
	warnings := append([]string(nil), result.Warnings...)
	noChanges := mutationResultHasNoChanges(result) && projection.viewHash == state.hash
	record, plan, err := s.persistRuntimeApply(
		ctx, state, desiredHash, projection, configLifecycle, noChanges,
		result.WriteTarget, result.writePath,
	)
	if err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{
		Record:          record,
		Section:         result.Section,
		Scope:           result.Scope,
		WriteTarget:     result.WriteTarget,
		WorkspaceID:     result.WorkspaceID,
		ProfileName:     result.ProfileName,
		AgentName:       result.AgentName,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(configLifecycle, plan.status),
		RestartRequired: configLifecycle == lifecycle.RestartRequired,
		RestartScope:    restartScopeForLifecycle(configLifecycle),
		Warnings:        warnings,
		PartialFailures: plan.partialFailures,
		Skipped:         noChanges,
		SkippedReason:   skippedReason(noChanges),
		MCPServer:       cloneMCPServerItemPointer(result.MCPServer),
	}, nil
}

// recordProjectedMutationApply also returns the paths that stay pending after the apply.
func (s *service) recordProjectedMutationApply(
	ctx context.Context,
	result MutationResult,
	liveRoots ...[]string,
) (ApplyResult, []string, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, nil, err
	}
	desired, err := s.desiredStateForProfile(ctx, activeLayerFromState(&state))
	if err != nil {
		return ApplyResult{}, nil, err
	}
	// A section apply owns one allowed mutation. The projection takes only the live part of
	// the desired config over the active base, so an unrelated pending change stays pending
	// instead of reaching the runtime.
	projection, err := s.projectedActiveProjection(
		ctx, &state, &desired,
		func(active, desiredConfig *compozyconfig.Config) (compozyconfig.Config, error) {
			return projectActiveConfig(active, desiredConfig, liveRoots...)
		},
	)
	var projectionWarning string
	if err != nil {
		// A partial configuration that does not validate is a pending change, not a broken
		// file: the mutation stays pending with a warning and still records its apply. An
		// operational failure (unreadable profile layer, canceled request) stays an error.
		if !isProjectionValidationError(err) {
			return ApplyResult{}, nil, err
		}
		projection = unchangedActiveProjection(&state)
		projectionWarning = fmt.Sprintf("configuration changes were not applied live: %v", err)
	}
	ctx, err = s.withSkillSourceEventCorrelation(ctx, result)
	if err != nil {
		return ApplyResult{}, nil, err
	}
	configLifecycle := mutationLifecycle(result)
	warnings := append([]string(nil), result.Warnings...)
	if projectionWarning != "" {
		configLifecycle = lifecycle.RestartRequired
		warnings = append(warnings, projectionWarning)
	}
	noChanges := mutationResultHasNoChanges(result) && projection.viewHash == state.hash
	record, plan, err := s.persistRuntimeApply(
		ctx, &state, desired.viewHash, &projection, configLifecycle, noChanges,
		result.WriteTarget, result.writePath,
	)
	if err != nil {
		return ApplyResult{}, nil, err
	}
	return ApplyResult{
		Record:          record,
		Section:         result.Section,
		Scope:           result.Scope,
		WriteTarget:     result.WriteTarget,
		WorkspaceID:     result.WorkspaceID,
		ProfileName:     result.ProfileName,
		AgentName:       result.AgentName,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(configLifecycle, plan.status),
		RestartRequired: configLifecycle == lifecycle.RestartRequired,
		RestartScope:    restartScopeForLifecycle(configLifecycle),
		Warnings:        warnings,
		WarningCodes:    result.WarningCodes,
		PartialFailures: plan.partialFailures,
		Skipped:         noChanges,
		SkippedReason:   skippedReason(noChanges),
		MCPServer:       cloneMCPServerItemPointer(result.MCPServer),
	}, []string{}, nil
}
