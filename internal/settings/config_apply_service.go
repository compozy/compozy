package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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
		if _, ok := errors.AsType[*StaleRevisionError](err); ok || errors.Is(err, ErrNativeAppsForbidden) {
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
	if req.Collection != CollectionHooks {
		return s.applyCollectionItem(ctx, req)
	}
	var pending []func() error
	result, err := s.applyCollectionItem(context.WithValue(ctx, projectHookPublicationWaitKey{}, &pending), req)
	var publicationErr error
	for _, finish := range pending {
		publicationErr = errors.Join(publicationErr, finish())
	}
	if publicationErr != nil {
		slog.WarnContext(ctx, "settings: cannot confirm hook publication",
			"workspace_id", req.WorkspaceID, "hook_name", req.Name, "error", publicationErr)
		result.WarningCodes, result.Warnings = appendProjectWarning(
			result.WarningCodes, result.Warnings, ProjectHookPublicationFailedCode, ProjectHookPublicationMessage,
		)
		if err != nil {
			err = errors.Join(err, ErrProjectHookPublication)
		}
	}
	return result, err
}

func (s *service) applyCollectionItem(ctx context.Context, req CollectionItemPutRequest) (ApplyResult, error) {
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
	applied, err := s.recordMutationApply(
		ctx, result, collectionLiveRoots(&state.config, req.Collection, result.Lifecycle, req.Name)...,
	)
	if err != nil && slices.Contains(result.WarningCodes, ProjectHookPublicationFailedCode) {
		err = errors.Join(err, ErrProjectHookPublication)
	}
	return applied, err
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

type reloadPathKey struct{}

// WithReloadPath limits a native config write to its named key or table.
func WithReloadPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, reloadPathKey{}, path)
}

var ErrOtherLiveChanges = errors.New("settings: other live changes require an operator reload")

// Reload reconciles desired config.toml with the daemon active generation.
func (s *service) Reload(ctx context.Context) (ApplyResult, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	desiredHash, desiredConfig, err := s.currentDesiredConfigHash()
	if err != nil {
		return s.recordFailedApply(ctx, "", ScopeUser, "", lifecycle.RestartRequired, err)
	}
	if desiredHash == state.hash {
		return skippedReloadResult(&state, desiredHash), nil
	}

	projection, err := projectActiveConfig(&state, desiredHash, &desiredConfig)
	if err != nil {
		return ApplyResult{}, err
	}
	// Check the same snapshot that we apply under applyMu. A separate preflight
	// could miss edits between the path check and the reload.
	if path, limited := ctx.Value(reloadPathKey{}).(string); limited {
		for _, changed := range projection.applied {
			if changed != path && !strings.HasPrefix(changed, path+".") {
				return ApplyResult{}, ErrOtherLiveChanges
			}
		}
	}
	configLifecycle := lifecycle.RestartRequired
	if len(projection.applied) > 0 || len(projection.pending) == 0 {
		configLifecycle = lifecycleForChangedPaths(projection.applied, lifecycle.RestartRequired)
	}
	record, plan, err := s.persistRuntimeApply(
		ctx,
		&state,
		desiredHash,
		projection.hash,
		&projection.config,
		configLifecycle,
		false,
		"",
		"",
	)
	if err != nil {
		return ApplyResult{}, err
	}
	result := ApplyResult{
		Record:          record,
		Applied:         plan.applied,
		NextAction:      lifecycle.NextActionForLifecycle(configLifecycle, plan.status),
		Warnings:        projection.warnings,
		PartialFailures: plan.partialFailures,
	}
	if len(projection.pending) > 0 {
		reportPendingRestart(&result)
	}
	return result, nil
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
