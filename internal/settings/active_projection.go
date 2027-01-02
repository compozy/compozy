package settings

import (
	"context"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

// activeProjection is the config that the running daemon holds after it takes the live changes of the
// desired file. Each other change stays pending, so the status never hides a necessary restart.
type activeProjection struct {
	config compozyconfig.Config
	hash   string
	// applied and pending name the changed TOML paths.
	applied []string
	pending []string
	// warnings tells why the daemon cannot take the live changes before a restart.
	warnings []string
}

// projectActiveConfig applies the lifecycle matrix to each changed path. liveRoots names the entries
// that the caller adds or removes at once, although an edit of the same path needs a restart.
func projectActiveConfig(
	state *activeSnapshot,
	desiredHash string,
	desired *compozyconfig.Config,
	liveRoots ...[]string,
) (activeProjection, error) {
	roots := slices.Concat(liveRoots, restatedProviderEntries(&state.config, desired))
	takes := func(path []string) bool {
		return isLiveConfigPath(path) || slices.ContainsFunc(roots, func(root []string) bool {
			return len(path) >= len(root) && slices.Equal(path[:len(root)], root)
		})
	}
	projected := compozyconfig.ProjectConfig(&state.config, desired, takes)
	if defaultProviderMissing(&projected.Config) {
		projected = compozyconfig.ProjectConfig(&state.config, desired, func(path []string) bool {
			return path[0] != sectionsDefaultsKey && takes(path)
		})
	}
	if len(projected.Pending) == 0 {
		return activeProjection{config: *desired, hash: desiredHash, applied: projected.Applied}, nil
	}
	unchanged := activeProjection{config: state.config, hash: state.hash, pending: projected.Pending}
	if len(projected.Applied) == 0 {
		return unchanged, nil
	}
	if err := projected.Config.Validate(); err != nil {
		unchanged.pending = slices.Concat(projected.Applied, projected.Pending)
		unchanged.warnings = []string{fmt.Sprintf("configuration changes were not applied live: %v", err)}
		return unchanged, nil
	}
	hash, err := hashConfigSnapshot(&projected.Config)
	if err != nil {
		return activeProjection{}, err
	}
	return activeProjection{
		config: projected.Config, hash: hash, applied: projected.Applied, pending: projected.Pending,
	}, nil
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
	apply, pending, err := s.recordProjectedMutationApply(ctx, result, liveRoots...)
	// A mixed patch can apply live fields and defer others. Report only restarts
	// requested by this patch. HasPendingConfigRestart tracks daemon-wide changes.
	if err == nil && result.RestartRequired && len(pending) > 0 && result.canApplyLiveFields() {
		reportPendingRestart(&apply)
	}
	return apply, err
}

func (result *MutationResult) canApplyLiveFields() bool {
	return result.Section == SectionAlwaysOn || result.hasLiveChanges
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
	desiredHash, desiredConfig, err := s.currentDesiredConfigHash()
	if err != nil {
		return ApplyResult{}, nil, err
	}
	projection, err := projectActiveConfig(&state, desiredHash, &desiredConfig, liveRoots...)
	if err != nil {
		return ApplyResult{}, nil, err
	}
	ctx, err = s.withSkillSourceEventCorrelation(ctx, result)
	if err != nil {
		return ApplyResult{}, nil, err
	}
	configLifecycle := mutationLifecycle(result)
	if result.canApplyLiveFields() && len(projection.applied) > 0 {
		configLifecycle = lifecycleForChangedPaths(projection.applied, configLifecycle)
	}
	warnings := append([]string(nil), result.Warnings...)
	if configLifecycle != lifecycle.RestartRequired && len(projection.warnings) > 0 {
		configLifecycle = lifecycle.RestartRequired
		warnings = append(warnings, projection.warnings...)
	}
	// An earlier apply can fail after the file write. The same save then applies the value again.
	noChanges := mutationResultHasNoChanges(result) && projection.hash == state.hash
	record, plan, err := s.persistRuntimeApply(
		ctx,
		&state,
		desiredHash,
		projection.hash,
		&projection.config,
		configLifecycle,
		noChanges,
		result.WriteTarget,
		result.writePath,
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
	}, projection.pending, nil
}

// reportPendingRestart tells the caller of a live apply that other changes still wait for a restart.
func reportPendingRestart(apply *ApplyResult) {
	apply.RestartRequired = true
	apply.RestartScope = restartScopeDaemon
	if apply.NextAction != lifecycle.NextActionRetry {
		apply.NextAction = lifecycle.NextActionRestartDaemon
	}
}
