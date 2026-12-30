package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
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
		workspace, err := definitions.resolveWorkspace(ctx, instance.ProfileID, route.workspaceID)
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
		def, err := route.definition(ctx, definitions, &instance, &workspace)
		if err != nil {
			return backgroundmodel.Invocation{}, err
		}
		choice, err := selectBackgroundModel(
			ctx,
			state,
			cfg,
			role,
			&def,
			route.ResolvedAgent,
			instance.ProfileID,
			route.workspaceID,
		)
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
			agent = route.ResolvedAgent
		}
		agent.ProfileName = workspace.ProfileName
		choice.Model, choice.ReasoningEffort = agent.Model, agent.ReasoningEffort
		launch := &session.BackgroundLaunch{
			Started: req.Started,
			Agent:   agent, ProfileID: instance.ProfileID, WorkspaceID: route.workspaceID, SpawnRole: spawn,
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

// Doctor checks the same account without a model call or a budget charge.
func checkModelRole(ctx context.Context, prepare backgroundmodel.Prepare, req backgroundmodel.Request) error {
	call, err := prepare(ctx, req)
	if errors.Is(err, backgroundmodel.ErrDisabled) {
		return nil
	}
	if err == nil && call.Choice.Provider == "" {
		return errors.New("daemon: no provider for the model role")
	}
	return err
}

func selectBackgroundModel(
	ctx context.Context,
	state *bootState,
	cfg *config.Config,
	role config.RoleConfig,
	def *config.AgentDef,
	base config.ResolvedAgent,
	profileID, workspaceID string,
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
	// Only the isolated roles require deny-all. Triage has its own tool policy.
	if config.IsNativeAgyACPCommand(base.Command) {
		return backgroundmodel.Choice{}, fmt.Errorf(
			"daemon: tool-free roles require a compatible provider or a host-mediated ACP command: %w",
			acp.ErrNativeAgyToolPolicyUnsupported,
		)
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
			profileID,
			workspaceID,
		),
	})
}

// The session selects the review policy. The owner supplies the agent definition and pays for the call.
type backgroundRoute struct {
	config.ResolvedAgent
	workspaceID string
}

func reviewRoute(
	instance *agentinstance.Instance,
	info *session.Info,
	agent config.ResolvedAgent,
) (backgroundRoute, error) {
	if instance.ProfileID != info.ProfileID || instance.ID != info.InstanceID {
		return backgroundRoute{}, agentinstance.ErrScopeMismatch
	}
	if agent.Provider == "" || agent.Provider != info.Provider {
		return backgroundRoute{}, errors.New("daemon: cannot verify the review account")
	}
	agent.Model = info.Model
	return backgroundRoute{ResolvedAgent: agent, workspaceID: info.WorkspaceID}, nil
}

func (r *backgroundRoute) definition(
	ctx context.Context,
	definitions instanceDefinitions,
	instance *agentinstance.Instance,
	workspace *workspacepkg.ResolvedWorkspace,
) (config.AgentDef, error) {
	if r.workspaceID != instance.WorkspaceID {
		owner, err := definitions.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
		if err != nil {
			return config.AgentDef{}, err
		}
		workspace = &owner
	}
	return definitions.agents.ResolveAgent(instance.AgentName, workspace)
}

func backgroundOwner(
	ctx context.Context,
	req backgroundmodel.Request,
	sessions *session.Manager,
	repo instanceRepositoryProvider,
) (agentinstance.Instance, backgroundRoute, error) {
	var route backgroundRoute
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
		instance := agentinstance.Instance{
			ProfileID:     info.ProfileID,
			WorkspaceID:   info.WorkspaceID,
			MainSessionID: info.ID,
			AgentName:     info.AgentName,
		}
		if info.InstanceID != "" {
			instance, err = repo.Instances().Get(ctx, req.InstanceID)
			if err != nil {
				return agentinstance.Instance{}, route, err
			}
		}
		route, err = reviewRoute(&instance, info, active.ReviewRoute())
		return instance, route, err
	}
	instance, err := repo.Instances().Get(ctx, req.InstanceID)
	route.workspaceID = instance.WorkspaceID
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
