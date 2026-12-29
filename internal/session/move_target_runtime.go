package session

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

// MovePolicyPathError carries the specific absolute workspace atom that a
// target cannot apply, so the refusal can name the directory the user must fix.
type MovePolicyPathError struct {
	Path string
}

func (e *MovePolicyPathError) Error() string {
	return e.Path
}

func (s *MoveService) checkTargetAvailable(ctx context.Context) error {
	if s.env.TargetAvailable != nil {
		return s.env.TargetAvailable(ctx)
	}
	if err := s.manager.checkNewWorkAdmission(ctx); err != nil {
		return &MoveError{Code: "move_target_not_admitting", Cause: err}
	}
	if s.manager.localExecution != nil {
		if err := s.manager.localExecution(); err != nil {
			code := "move_target_not_admitting"
			if errors.Is(err, admission.ErrLocalExecutionDisabled) {
				code = "move_target_runs_no_agents"
			}
			return &MoveError{Code: code, Cause: err}
		}
	}
	return nil
}

func (s *MoveService) resolveMoveRuntime(
	ctx context.Context, target MoveTarget, agent string, policy store.SessionPermissionPolicy, requested MoveRuntime,
) (MoveRuntime, error) {
	lineage := &store.SessionLineage{
		Kind:             store.LineageKindMove,
		RootSessionID:    "move-preflight",
		PermissionPolicy: store.FreezePermissionPolicy(policy),
	}
	if err := store.ValidateSessionLineage("move-preflight", lineage); err != nil {
		return MoveRuntime{}, &MoveError{Code: movePolicyUnsupportedCode, Cause: err}
	}
	if idx := slices.IndexFunc(policy.WorkspacePaths, filepath.IsAbs); idx >= 0 {
		return MoveRuntime{}, &MoveError{
			Code:  movePolicyUnsupportedCode,
			Cause: &MovePolicyPathError{Path: filepath.Clean(policy.WorkspacePaths[idx])},
		}
	}
	if s.env.ResolveRuntime != nil {
		return s.env.ResolveRuntime(ctx, target, agent, policy, requested)
	}
	workspace, err := resolveStoredSessionWorkspace(ctx, &store.SessionMeta{
		WorkspaceID: target.WorkspaceID, ProfileID: target.ProfileID,
	}, s.manager.workspace, s.manager.profileNames)
	if err != nil {
		return MoveRuntime{}, &MoveError{Code: moveProfileUnavailableCode, Cause: err}
	}
	artifacts, err := s.manager.resolveWorkspaceAgentArtifactsForSession(agent, SessionTypeUser, &workspace)
	if err != nil {
		return MoveRuntime{}, &MoveError{Code: "move_agent_missing", Cause: err}
	}
	resolved, err := workspace.Config.ResolveAgent(artifacts.Agent)
	if err != nil {
		return MoveRuntime{}, &MoveError{Code: "move_agent_missing", Cause: err}
	}
	fallback := MoveRuntime{
		Provider: resolved.Provider, Model: resolved.Model, ReasoningEffort: resolved.ReasoningEffort,
		Speed: resolved.SpeedValue(), Fallback: true, RequestedModel: cmp.Or(requested.RequestedModel, requested.Model),
	}
	preStarter := providers.NewPreStarter(providers.WithAuthVerdicts(s.manager.providerAuthVerdicts))
	start := automaticProviderStartContext{profileName: workspace.ProfileName, cwd: workspace.RootDir}
	checkAuth := func(runtime MoveRuntime) (MoveRuntime, error) {
		if s.manager.automaticProviderCandidateReadiness(
			ctx,
			preStarter,
			&workspace.Config,
			runtime.Provider,
			start,
			os.Environ(),
		) == automaticProviderNotReady {
			return MoveRuntime{}, moveError("move_provider_unauthenticated")
		}
		return runtime, nil
	}
	if requested.Provider == "" || requested.Model == "" {
		return checkAuth(fallback)
	}
	provider, err := workspace.Config.ResolveProvider(requested.Provider)
	if err != nil ||
		requireEnabledRuntimeProvider(
			&workspace.Config,
			requested.Provider,
			admissionRuntimeChange,
			s.manager.logger,
		) != nil {
		return checkAuth(fallback)
	}
	var model *config.ProviderModelConfig
	for _, item := range provider.Models.Curated {
		if item.ID == requested.Model {
			model = &item
			break
		}
	}
	if model == nil && requested.Model != provider.Models.Default &&
		(requested.Provider != resolved.Provider || requested.Model != resolved.Model) {
		if !s.hasMoveRuntimeModel(ctx, target, requested) {
			return checkAuth(fallback)
		}
	}
	return checkAuth(normalizeMoveRuntime(requested, model, fallback.Speed))
}

func normalizeMoveRuntime(
	requested MoveRuntime, model *config.ProviderModelConfig, defaultSpeed speed.Speed,
) MoveRuntime {
	if model != nil && len(model.ReasoningEfforts) > 0 && requested.ReasoningEffort != "" &&
		!slices.Contains(model.ReasoningEfforts, requested.ReasoningEffort) {
		requested.ReasoningEffort = model.DefaultReasoningEffort
	}
	if _, err := speed.Parse(string(requested.Speed)); requested.Speed != "" && err != nil {
		requested.Speed = defaultSpeed
	}
	return requested
}

func (s *MoveService) hasMoveRuntimeModel(ctx context.Context, target MoveTarget, requested MoveRuntime) bool {
	models, err := s.manager.listLiveProviderModels(ctx, requested.Provider, requested.Model,
		modelCatalogExecutionContext(target.ProfileID, target.WorkspaceID))
	if err != nil {
		return false
	}
	for _, candidate := range models {
		if candidate.ModelID == requested.Model {
			return true
		}
	}
	return false
}
