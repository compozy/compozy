package settings

import (
	"context"
	"errors"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

const (
	configApplyNoChangesReason = "no_changes_detected"
)

// ApplySection persists a section mutation through the config apply lifecycle.
func (s *service) ApplySection(ctx context.Context, req SectionUpdateRequest) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if _, err := s.ensureActiveConfigState(ctx); err != nil {
		return ApplyResult{}, err
	}
	configLifecycle := s.classifySectionApplyRequest(ctx, req)
	result, err := s.updateSection(ctx, req, true)
	if err != nil {
		if _, ok := errors.AsType[*StaleRevisionError](err); ok {
			return ApplyResult{}, err
		}
		return s.recordFailedApply(ctx, req.Section, req.Scope, req.WorkspaceID, configLifecycle, err)
	}
	applied, err := s.recordMutationApply(ctx, result)
	if err != nil {
		return applied, err
	}
	if result.projectionErr != nil {
		return ApplyResult{}, result.projectionErr
	}
	if result.Revision == "" || (!sectionRevisionWithoutRuntimeStatus(req.Section) && result.Envelope == nil) {
		return ApplyResult{}, fmt.Errorf("settings: committed section %q revision is missing", req.Section)
	}
	applied.Revision = result.Revision
	applied.Envelope = result.Envelope
	return applied, nil
}

// ApplyCollectionItem persists a collection upsert through the config apply lifecycle.
func (s *service) ApplyCollectionItem(ctx context.Context, req CollectionItemPutRequest) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	before, err := s.collectionItemExistsBeforeMutation(ctx, req.CollectionRequest, req.Name)
	if err != nil {
		return ApplyResult{}, err
	}
	expected := applyCollectionLifecycle(MutationResult{}, req.Collection, collectionMutationPut, before)
	result, err := s.PutCollectionItem(ctx, req)
	if err != nil {
		return s.recordFailedApply(
			ctx,
			SectionName(req.Collection),
			req.Scope,
			req.WorkspaceID,
			expected.Lifecycle,
			err,
		)
	}
	if isExtensionMCPMutation(result) {
		return s.recordExtensionMCPApply(ctx, result)
	}
	result = applyCollectionLifecycle(result, req.Collection, collectionMutationPut, before)
	return s.recordMutationApply(
		ctx, result, collectionLiveRoots(&state.config, req.Collection, result.Lifecycle, req.Name)...,
	)
}

// ApplyCollectionDelete persists a collection deletion through the config apply lifecycle.
func (s *service) ApplyCollectionDelete(
	ctx context.Context,
	req CollectionItemDeleteRequest,
) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	expected := applyCollectionLifecycle(MutationResult{}, req.Collection, collectionMutationDelete, true)
	result, err := s.DeleteCollectionItem(ctx, req)
	if err != nil {
		return s.recordFailedApply(
			ctx,
			SectionName(req.Collection),
			req.Scope,
			req.WorkspaceID,
			expected.Lifecycle,
			err,
		)
	}
	if isExtensionMCPMutation(result) {
		return s.recordExtensionMCPApply(ctx, result)
	}
	result = applyCollectionLifecycle(result, req.Collection, collectionMutationDelete, true)
	return s.recordMutationApply(
		ctx, result, collectionLiveRoots(&state.config, req.Collection, result.Lifecycle, req.Name)...,
	)
}

// BootReload reconciles the desired config at boot. It reads the active profile the way
// the boot does: an unresolved layer leaves the boot running with the global layer.
func (s *service) BootReload(ctx context.Context) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	for {
		state, layer, err := s.ensureBootActiveConfigState(ctx)
		if err != nil {
			return ApplyResult{}, err
		}
		// The boot reload reads the same layer the snapshot was initialized with: an unresolved
		// layer keeps its journaled directory instead of falling back to the profile's current
		// name, which would silently drop the profile's overrides from the reconciled snapshot.
		desired, err := s.bootDesiredStateForProfile(ctx, layer)
		if err != nil {
			return ApplyResult{}, err
		}
		// A rename can move the layer after the boot resolution; revalidate the identity and
		// location before comparing and publishing so a moved directory is not read as empty.
		changed, err := s.activeProfileLayerChanged(ctx, layer, s.bootProfileLayer)
		if err != nil {
			return ApplyResult{}, err
		}
		if changed {
			continue
		}
		if desired.globalHash == state.globalHash && desired.viewHash == state.reconciledHash {
			return skippedReloadResult(&state, desired.viewHash), nil
		}
		return s.reloadWithState(ctx, &state, &desired)
	}
}

// Reload reconciles desired config.toml with the daemon active generation.
func (s *service) Reload(ctx context.Context) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	for {
		state, layer, err := s.ensureProfileConfigStateWithLayer(
			ctx, s.activeProfileLayer, s.desiredStateForProfile, s.readProfileView,
		)
		if err != nil {
			return ApplyResult{}, err
		}
		desired, err := s.desiredStateForProfile(ctx, layer)
		if err != nil {
			return s.recordFailedApply(ctx, "", ScopeUser, "", lifecycle.RestartRequired, err)
		}
		changed, err := s.activeProfileLayerChanged(ctx, layer, s.activeProfileLayer)
		if err != nil {
			return ApplyResult{}, err
		}
		if changed {
			continue
		}
		return s.reloadWithState(ctx, &state, &desired)
	}
}

// reloadWithState advances the layers a reload owns. The caller holds the apply lock and
// supplies the snapshot the desired state is compared against.
func (s *service) reloadWithState(
	ctx context.Context,
	state *activeSnapshot,
	desired *desiredConfigState,
) (ApplyResult, error) {
	// Compare the candidate to the last reconciled snapshot, and check the global divergence
	// separately so a profile overlay cannot mask a pending restart-required global write.
	globalDiverged := desired.globalHash != state.globalHash
	viewDiverged := desired.viewHash != state.reconciledHash
	if !globalDiverged && !viewDiverged {
		return skippedReloadResult(state, desired.viewHash), nil
	}
	// Both sources name the changed paths: the diff helpers cover the sections they know, and
	// the projection covers every mapped path. A path only one of them sees still decides
	// whether a restart is owed.
	globalChanges := append(
		reloadChangedPaths(&state.global, &desired.global),
		globalChangedPaths(&state.global, &desired.global)...,
	)
	changed := append([]string(nil), globalChanges...)
	if viewDiverged {
		changed = append(changed, reloadChangedPaths(&state.reconciled, &desired.view)...)
		changed = append(changed, configChangedPaths(&state.reconciled, &desired.view)...)
	}
	// Concrete changed paths decide whether a restart is still owed. An empty or unknown diff
	// stays pending conservatively.
	pendingRestart := len(changed) == 0 || len(pendingRestartPaths(changed)) > 0

	// The enabled split owns providers.*.enabled on a restart-required reload, and composes
	// the remaining live global edits over its projection. A warning or a projection that
	// moved no layer keeps the whole reload pending; it must not fall through to the generic
	// live projection.
	if pendingRestart {
		if ids := reloadEnabledProjectionIDs(state, desired); len(ids) > 0 {
			split, splitWarnings, applied, splitErr := s.reloadWithEnabledProjection(
				ctx, state, desired, ids, liveReloadPaths(globalChanges),
			)
			if splitErr != nil {
				return ApplyResult{}, splitErr
			}
			if applied {
				return split, nil
			}
			return s.pendingReloadResult(ctx, state, desired, splitWarnings)
		}
	}

	// A reload that still owes a restart takes only live edits of the global file over the
	// three layers. View-only differences (a profile overlay) stay pending with the restart.
	projection, err := s.projectReload(
		ctx, state, desired, globalChanges, pendingRestart,
	)
	if err != nil {
		if isProjectionValidationError(err) {
			warning := fmt.Sprintf("configuration changes were not applied live: %v", err)
			return s.pendingReloadResult(ctx, state, desired, []string{warning})
		}
		return ApplyResult{}, err
	}

	appliedPaths := configChangedPaths(&state.global, &projection.global)
	appliedPaths = append(appliedPaths, configChangedPaths(&state.reconciled, &projection.reconciled)...)
	appliedPaths = append(appliedPaths, configChangedPaths(&state.config, &projection.view)...)
	configLifecycle := lifecycle.RestartRequired
	if len(appliedPaths) > 0 || !pendingRestart {
		configLifecycle = lifecycleForChangedPaths(appliedPaths, lifecycle.RestartRequired)
	}
	record, plan, err := s.persistRuntimeApply(
		ctx, state, desired.viewHash, &projection, configLifecycle, false, "", "",
	)
	if err != nil {
		return ApplyResult{}, err
	}
	result := ApplyResult{
		Record:          record,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(configLifecycle, plan.status),
		RestartRequired: configLifecycle == lifecycle.RestartRequired,
		RestartScope:    restartScopeForLifecycle(configLifecycle),
		PartialFailures: plan.partialFailures,
	}
	if pendingRestart && !result.RestartRequired {
		result.RestartRequired = true
		result.RestartScope = restartScopeForLifecycle(lifecycle.RestartRequired)
		if result.NextAction != lifecycle.NextActionRetry {
			result.NextAction = lifecycle.NextActionRestartDaemon
		}
	}
	return result, nil
}

// projectReload projects the layers a reload may advance. A reload that still owes a restart
// takes only the live edits of the global file; every other reload takes the live part of the
// desired config.
func (s *service) projectReload(
	ctx context.Context,
	state *activeSnapshot,
	desired *desiredConfigState,
	globalChanges []string,
	pendingRestart bool,
) (activeProjection, error) {
	if pendingRestart {
		livePaths := liveReloadPaths(globalChanges)
		return s.projectedActiveProjection(
			ctx, state, desired,
			func(active, desiredConfig *compozyconfig.Config) (compozyconfig.Config, error) {
				return projectAllowedConfig(active, desiredConfig, livePaths)
			},
		)
	}
	return s.projectedActiveProjection(
		ctx, state, desired,
		func(active, desiredConfig *compozyconfig.Config) (compozyconfig.Config, error) {
			return projectActiveConfig(active, desiredConfig)
		},
	)
}

// pendingReloadResult records a reload that still owes a restart without advancing any layer.
func (s *service) pendingReloadResult(
	ctx context.Context,
	state *activeSnapshot,
	desired *desiredConfigState,
	warnings []string,
) (ApplyResult, error) {
	projection := unchangedActiveProjection(state)
	record, plan, err := s.persistRuntimeApply(
		ctx, state, desired.viewHash, &projection, lifecycle.RestartRequired, false, "", "",
	)
	if err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{
		Record:          record,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(lifecycle.RestartRequired, plan.status),
		RestartRequired: true,
		RestartScope:    restartScopeForLifecycle(lifecycle.RestartRequired),
		Warnings:        warnings,
		PartialFailures: plan.partialFailures,
	}, nil
}

// ActiveConfig returns the daemon's last successfully applied config generation.
func (s *service) ActiveConfig(ctx context.Context) (compozyconfig.Config, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return compozyconfig.Config{}, err
	}
	return state.config, nil
}

// ReconciledConfig returns the snapshot last applied to runtime dependencies.
func (s *service) ReconciledConfig(ctx context.Context) (compozyconfig.Config, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return compozyconfig.Config{}, err
	}
	return state.reconciled, nil
}

// ListApplyRecords returns apply history rows.
func (s *service) ListApplyRecords(
	ctx context.Context,
	filter ApplyRecordFilter,
) ([]ApplyRecord, error) {
	if s.applyRecords == nil {
		return nil, errors.New("settings: config apply records are not configured")
	}
	return s.applyRecords.ListApplyRecords(ctx, filter)
}
