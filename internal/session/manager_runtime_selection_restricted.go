package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ErrRuntimeSelectionWidensPermissions reports a restricted change that would drop an ACP option
// that limits what the session may do without approval.
var ErrRuntimeSelectionWidensPermissions = errors.New(
	"session: this runtime change would drop a permission setting of the session; change it on the computer",
)

// SetRestrictedRuntimeSelection selects a runtime for a caller that never sees or sends ACP options.
// The session keeps its options with the same provider, and starts without them on another one.
// The change is refused when it would drop an option that limits the session's permissions.
func (m *Manager) SetRestrictedRuntimeSelection(
	ctx context.Context,
	id string,
	selection RuntimeSelection,
	expectedRevision int64,
) (*Info, error) {
	selection.ACPOptions = nil
	normalized, err := canonicalRuntimeSelection(selection)
	if err != nil {
		return nil, err
	}
	return m.updateRuntimeSelection(ctx, id, normalized, expectedRevision, true)
}

// ClearRestrictedRuntimeSelection removes the saved selection under the same permission rule.
func (m *Manager) ClearRestrictedRuntimeSelection(
	ctx context.Context,
	id string,
	expectedRevision int64,
) (*Info, error) {
	return m.updateRuntimeSelection(ctx, id, nil, expectedRevision, true)
}

// admitRuntimeSelection validates a selection and returns the one to save. Nil clears the saved one.
func (m *Manager) admitRuntimeSelection(
	ctx context.Context,
	active *Session,
	meta *store.SessionMeta,
	selection *RuntimeSelection,
	restricted bool,
) (*RuntimeSelection, error) {
	if !restricted {
		if selection == nil {
			return nil, nil
		}
		return selection, m.validateRuntimeModelAtAdmission(ctx, active, *selection, meta)
	}
	workspace, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		return nil, err
	}
	next := effectiveRuntimeFromMeta(meta)
	if selection != nil {
		selection.ACPOptions = m.keptRuntimeOptions(ctx, meta, &workspace, *selection)
		if err := m.validateRuntimeModelAtAdmission(ctx, active, *selection, meta); err != nil {
			return nil, err
		}
		next = selection
	}
	if err := m.refuseWiderRuntimePermissions(meta, &workspace, *next); err != nil {
		return nil, err
	}
	return selection, nil
}

// keptRuntimeOptions returns the options of the session's current runtime that the next one takes.
// Options belong to a provider. The catalog names the options of each model but omits modes, so an
// option that it never described stays.
func (m *Manager) keptRuntimeOptions(
	ctx context.Context,
	meta *store.SessionMeta,
	workspace *workspacepkg.ResolvedWorkspace,
	next RuntimeSelection,
) []acp.SessionConfigOptionSelection {
	current := nextPromptRuntimeFromMeta(meta)
	if compozyconfig.CanonicalProviderName(current.Provider) != next.Provider {
		return nil
	}
	options := acp.CloneSessionConfigOptionSelections(current.ACPOptions)
	if m.modelCatalog == nil || len(options) == 0 || strings.TrimSpace(current.Model) == next.Model {
		return options
	}
	models, err := m.modelCatalog.ListModels(ctx, modelcatalog.ListOptions{
		ProviderID:       next.Provider,
		ExecutionContext: modelCatalogExecutionContext(meta.ProfileID, meta.WorkspaceID),
		View:             modelcatalog.CatalogViewAll, SkipRefreshIfEmpty: true, Now: m.now(),
	})
	if err != nil {
		m.logger.Warn("session: keep runtime options without a model catalog", "session_id", meta.ID, "error", err)
		return options
	}
	target := slices.IndexFunc(models, func(model modelcatalog.Model) bool { return model.ModelID == next.Model })
	if target < 0 {
		return options
	}
	// Cursor describes every option that it accepts.
	described := runtimeProviderName(workspace, next.Provider) == cursorRuntimeProvider
	return slices.DeleteFunc(options, func(option acp.SessionConfigOptionSelection) bool {
		if descriptor, ok := modelOptionDescriptor(models[target], option.ID); ok {
			return validateCursorModelOptionSelection(descriptor, modelcatalog.ModelOptionSelection{
				ID: option.ID, ValueID: option.ValueID, BoolValue: option.BoolValue,
			}) != nil
		}
		return described || slices.ContainsFunc(models, func(model modelcatalog.Model) bool {
			_, ok := modelOptionDescriptor(model, option.ID)
			return ok
		})
	})
}

func modelOptionDescriptor(model modelcatalog.Model, optionID string) (modelcatalog.ModelOptionDescriptor, bool) {
	index := slices.IndexFunc(model.ConfigOptions, func(descriptor modelcatalog.ModelOptionDescriptor) bool {
		return strings.TrimSpace(descriptor.ID) == optionID
	})
	if index < 0 {
		return modelcatalog.ModelOptionDescriptor{}, false
	}
	return model.ConfigOptions[index], true
}

func runtimeProviderName(workspace *workspacepkg.ResolvedWorkspace, providerID string) string {
	provider, err := workspace.Config.ResolveProvider(providerID)
	if err != nil {
		return providerID
	}
	return provider.RuntimeProviderName(providerID)
}

// refuseWiderRuntimePermissions compares what both runtimes start with. An approve-all session runs
// the provider unrestricted unless an option says otherwise, so a dropped option widens it.
func (m *Manager) refuseWiderRuntimePermissions(
	meta *store.SessionMeta,
	workspace *workspacepkg.ResolvedWorkspace,
	next RuntimeSelection,
) error {
	artifacts, err := m.resolveWorkspaceAgentArtifactsForSession(
		meta.AgentName, normalizeSessionType(Type(meta.SessionType)), workspace,
	)
	if err != nil {
		return fmt.Errorf("session: resolve workspace agent %q: %w", meta.AgentName, err)
	}
	current := nextPromptRuntimeFromMeta(meta)
	before, err := m.runtimePermissionOptions(meta, workspace, artifacts.Agent, *current)
	if err != nil {
		// The current runtime can no longer start, so only the options it saved can limit it.
		before = current.ACPOptions
	}
	after, err := m.runtimePermissionOptions(meta, workspace, artifacts.Agent, next)
	if err != nil {
		return err
	}
	provider := runtimeProviderName(workspace, current.Provider)
	for _, option := range before {
		if !compozyconfig.IsPermissionACPOption(option.ID) ||
			compozyconfig.IsUnrestrictedACPOption(provider, option.ID, option.ValueID) {
			continue
		}
		if !slices.ContainsFunc(after, func(candidate acp.SessionConfigOptionSelection) bool {
			return candidate.ID == option.ID && candidate.ValueID == option.ValueID
		}) {
			return ErrRuntimeSelectionWidensPermissions
		}
	}
	return nil
}

// runtimePermissionOptions merges the agent's options under the runtime's own, as a start does.
func (m *Manager) runtimePermissionOptions(
	meta *store.SessionMeta,
	workspace *workspacepkg.ResolvedWorkspace,
	agent compozyconfig.AgentDef,
	runtime RuntimeSelection,
) ([]acp.SessionConfigOptionSelection, error) {
	resolved, err := workspace.Config.ResolveSessionAgentWithRuntime(agent, compozyconfig.RuntimeOverrides{
		Provider: runtime.Provider, Model: runtime.Model, Reasoning: runtime.ReasoningEffort,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidRuntimeOverride, err)
	}
	permissions := m.startPermissions(cmp.Or(strings.TrimSpace(meta.EffectivePermissionsValue()), resolved.Permissions))
	inherited := RestrictInheritedACPOptions(
		resolved.Provider, permissions, ACPOptionSelectionsFromConfig(resolved.ACPOptionsValue()),
	)
	options, err := MergeRuntimeACPOptions(inherited, runtime.ACPOptions)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidRuntimeOverride, err)
	}
	return options, nil
}
