package settings

import (
	"context"
	"errors"
	"fmt"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

const (
	configApplyNoChangesReason = "no_changes_detected"
)

type activeConfigState struct {
	mu          sync.Mutex
	initialized bool
	hash        string
	generation  int64
	config      compozyconfig.Config
	// profileName is the installation profile layer the cached config was loaded with. A
	// different active profile invalidates the cached generation on the next read.
	profileName string
	// Scoped overlays are outside the global config hash and become active on daemon boot.
	scopedRestartRequired bool
}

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
	var applied ApplyResult
	switch {
	case result.Section == SectionWindowManager && result.Scope == ScopeUser:
		applied, err = s.recordWindowManagerSectionApply(ctx, result)
	case result.Section == SectionAttention:
		applied, err = s.recordAttentionSectionApply(ctx, result)
	case result.Section == SectionProviderUsage:
		applied, err = s.recordProviderUsageSectionApply(ctx, result)
	case result.Section == SectionShell:
		applied, err = s.recordShellSectionApply(ctx, result)
	default:
		applied, err = s.recordMutationApply(ctx, result)
	}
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

	if _, err := s.ensureActiveConfigState(ctx); err != nil {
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
	if req.Collection == CollectionProviders &&
		result.Lifecycle == lifecycle.Live &&
		!mutationResultHasNoChanges(result) {
		return s.recordProviderModelsMutationApply(ctx, result, req.Name)
	}
	return s.recordMutationApply(ctx, result)
}

// ApplyCollectionDelete persists a collection deletion through the config apply lifecycle.
func (s *service) ApplyCollectionDelete(
	ctx context.Context,
	req CollectionItemDeleteRequest,
) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if _, err := s.ensureActiveConfigState(ctx); err != nil {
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
	return s.recordMutationApply(ctx, result)
}

// Reload reconciles desired config.toml with the daemon active generation.
func (s *service) Reload(ctx context.Context) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	desiredHash, desiredConfig, err := s.currentDesiredConfigHash(ctx)
	if err != nil {
		return s.recordFailedApply(ctx, "", ScopeUser, "", lifecycle.RestartRequired, err)
	}
	if desiredHash == state.hash {
		return skippedReloadResult(&state, desiredHash), nil
	}

	configLifecycle := classifyReloadLifecycle(&state.config, &desiredConfig)
	var warnings []string
	if configLifecycle == lifecycle.RestartRequired {
		if ids := changedProviderEnabledIDs(&state.config, &desiredConfig); len(ids) > 0 {
			split, splitWarnings, applied, splitErr := s.reloadWithEnabledProjection(
				ctx, &state, desiredHash, &desiredConfig, ids,
			)
			if splitErr != nil || applied {
				return split, splitErr
			}
			warnings = splitWarnings
		}
	}
	record, plan, err := s.persistRuntimeApply(
		ctx,
		&state,
		desiredHash,
		desiredHash,
		&desiredConfig,
		configLifecycle,
		false,
		"",
		"",
	)
	if err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{
		Record:          record,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(configLifecycle, plan.status),
		RestartRequired: configLifecycle == lifecycle.RestartRequired,
		RestartScope:    restartScopeForLifecycle(configLifecycle),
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
