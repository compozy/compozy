package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type backgroundUsage interface {
	ChargeBackgroundModel(context.Context, *agentinstance.Instance, *config.ResolvedAgent, string, acp.AgentEvent) error
}

func backgroundModelPreparation(
	state *bootState, definitions instanceDefinitions, instances instanceRepositoryProvider,
) backgroundmodel.Prepare {
	return func(ctx context.Context, req backgroundmodel.Request) (backgroundmodel.Invocation, error) {
		observer, ok := state.observer.(backgroundUsage)
		if !ok {
			return backgroundmodel.Invocation{}, errors.New("daemon: background usage accounting is unavailable")
		}
		instance, route, err := backgroundOwner(ctx, req, definitions.sessions, instances)
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		if instance.MainSessionID == "" || instance.ArchivedAt != nil {
			return backgroundmodel.Invocation{}, errors.New(
				"daemon: background work requires an active main session",
			)
		}
		workspace, err := definitions.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		cfg := &workspace.Config
		role, spawn := cfg.Roles.Background, session.SpawnRoleBackground
		if req.Role == backgroundmodel.RoleActionReview {
			role, spawn = cfg.Roles.ActionReview, session.SpawnRoleActionReview
		}
		if !role.Enabled {
			return backgroundmodel.Invocation{}, backgroundmodel.ErrDisabled
		}
		def, err := definitions.agents.ResolveAgent(instance.AgentName, &workspace)
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		choice, err := selectBackgroundModel(ctx, state, cfg, role, &def, route, &instance)
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		if err := cfg.RequireEnabledProvider(choice.Provider); err != nil {
			return backgroundmodel.Invocation{}, err
		}
		agent, err := cfg.ResolveSessionAgentWithRuntime(def, config.RuntimeOverrides{
			Provider: choice.Provider, Model: choice.Model, Reasoning: choice.ReasoningEffort,
		})
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		if route.Provider != "" && agent.Provider == route.Provider {
			// A review cannot switch the account that the active session selected.
			route.Model, route.ReasoningEffort = agent.Model, agent.ReasoningEffort
			agent = route
		}
		agent.ProfileName = workspace.ProfileName
		choice.Model, choice.ReasoningEffort = agent.Model, agent.ReasoningEffort
		launch := &session.BackgroundLaunch{
			Started: req.Started,
			Agent:   agent, ProfileID: instance.ProfileID, WorkspaceID: instance.WorkspaceID, SpawnRole: spawn,
		}
		return backgroundmodel.Invocation{
			Choice:        choice,
			ObservedModel: &launch.Agent.Model,
			Execute: func(ctx context.Context, prompt string) ([]byte, acp.AgentEvent, error) {
				if instance.ID != "" {
					if err := admitBackgroundBudget(ctx, state, instances, instance.MainSessionID, req); err != nil {
						return nil, acp.AgentEvent{}, err
					}
				}
				return definitions.sessions.RunBackgroundModel(ctx, launch, prompt)
			},
			Charge: func(ctx context.Context, terminal acp.AgentEvent) error {
				return observer.ChargeBackgroundModel(ctx, &instance, &launch.Agent, string(req.Role), terminal)
			},
		}, nil
	}
}

func selectBackgroundModel(
	ctx context.Context,
	state *bootState,
	cfg *config.Config,
	role config.RoleConfig,
	def *config.AgentDef,
	base config.ResolvedAgent,
	instance *agentinstance.Instance,
) (backgroundmodel.Choice, error) {
	var err error
	if base.Provider == "" {
		base, err = cfg.ResolveSessionAgent(*def, "")
		if err != nil {
			return backgroundmodel.Choice{}, err
		}
	}
	base, err = backgroundmodel.RoleAgent(cfg, role, def, base, config.RuntimeOverrides{})
	if err != nil {
		return backgroundmodel.Choice{}, err
	}
	return backgroundmodel.Select(backgroundmodel.Selection{
		Role:     role,
		Provider: base.Provider,
		Model:    base.Model,
		Catalog: backgroundmodel.ListForAgent(
			ctx,
			state.deps.ModelCatalog,
			cfg,
			base,
			instance.ProfileID,
			instance.WorkspaceID,
		),
	})
}

func backgroundOwner(
	ctx context.Context,
	req backgroundmodel.Request,
	sessions *session.Manager,
	repo instanceRepositoryProvider,
) (agentinstance.Instance, config.ResolvedAgent, error) {
	var route config.ResolvedAgent
	if req.Role == backgroundmodel.RoleActionReview && req.SessionID != "" {
		active, ok := sessions.Get(req.SessionID)
		if !ok {
			return agentinstance.Instance{}, route, session.ErrPromptNotActive
		}
		info, err := actionSession(ctx, sessions.Status, active.Info())
		if err != nil {
			return agentinstance.Instance{}, route, err
		}
		if info.InstanceID != req.InstanceID {
			return agentinstance.Instance{}, route, agentinstance.ErrScopeMismatch
		}
		route = active.ReviewRoute()
		if route.Provider == "" || route.Provider != info.Provider {
			return agentinstance.Instance{}, route, errors.New("daemon: cannot verify the review account")
		}
		route.Model = info.Model
		if info.InstanceID == "" {
			return agentinstance.Instance{
				ProfileID:     info.ProfileID,
				WorkspaceID:   info.WorkspaceID,
				MainSessionID: info.ID,
				AgentName:     info.AgentName,
			}, route, nil
		}
	}
	instance, err := repo.Instances().Get(ctx, req.InstanceID)
	return instance, route, err
}

// The shared admission lock covers the decision, never the provider call.
func admitBackgroundBudget(
	ctx context.Context,
	state *bootState,
	instances instanceRepositoryProvider,
	sessionID string,
	req backgroundmodel.Request,
) error {
	// Reviews belong to an admitted turn. Only new autonomous work needs another budget decision.
	if req.Role == backgroundmodel.RoleActionReview || req.OperatorTurn {
		return nil
	}
	var trip *store.InstancePauseTrip
	commit := func(locked context.Context) error {
		allowed, paused, err := instances.Instances().AdmitDailyBudgetTurn(locked, sessionID)
		if err != nil {
			return err
		}
		trip = paused
		if !allowed {
			return &store.DailyBudgetTurnBlockedError{PausedInstance: paused}
		}
		return nil
	}
	var err error
	if fence, ok := state.observer.(interface {
		WithDailyBudgetAdmission(context.Context, string, func(context.Context) error) error
	}); ok {
		err = fence.WithDailyBudgetAdmission(ctx, sessionID, commit)
	} else {
		err = commit(ctx)
	}
	if trip != nil && state.agentInstances != nil && state.agentInstances.Service != nil {
		err = errors.Join(err, state.agentInstances.Service.AfterPause(ctx, *trip))
	}
	return err
}
