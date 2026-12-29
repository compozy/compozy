package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
)

type backgroundUsage interface {
	ChargeBackgroundModel(context.Context, *agentinstance.Instance, *config.ResolvedAgent, string, acp.AgentEvent) error
}

func newBackgroundRunner(
	state *bootState, definitions instanceDefinitions, instances instanceRepositoryProvider,
) backgroundmodel.Runner {
	return backgroundmodel.New(
		func(ctx context.Context, req backgroundmodel.Request) (backgroundmodel.Invocation, error) {
			observer, ok := state.observer.(backgroundUsage)
			if !ok {
				return backgroundmodel.Invocation{}, errors.New("daemon: background usage accounting is unavailable")
			}
			instance, err := instances.Instances().Get(ctx, req.InstanceID)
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
			def, err := definitions.agents.ResolveAgent(instance.AgentName, &workspace)
			if err != nil {
				return backgroundmodel.Invocation{}, err
			}
			cfg := &workspace.Config
			base, err := cfg.ResolveSessionAgent(def, "")
			if err != nil {
				return backgroundmodel.Invocation{}, err
			}
			role, spawn := cfg.Roles.Background, session.SpawnRoleBackground
			if req.Role == backgroundmodel.RoleActionReview {
				role, spawn = cfg.Roles.ActionReview, session.SpawnRoleActionReview
			}
			choice, err := backgroundmodel.Select(backgroundmodel.Selection{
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
			agent.ProfileName = workspace.ProfileName
			choice.Model, choice.ReasoningEffort = agent.Model, agent.ReasoningEffort
			launch := &session.BackgroundLaunch{
				Agent: agent, ProfileID: instance.ProfileID, WorkspaceID: instance.WorkspaceID, SpawnRole: spawn,
			}
			return backgroundmodel.Invocation{
				Choice: choice,
				Execute: func(ctx context.Context, prompt string) ([]byte, acp.AgentEvent, error) {
					return definitions.sessions.RunBackgroundModel(ctx, launch, prompt)
				},
				Charge: func(ctx context.Context, terminal acp.AgentEvent) error {
					return observer.ChargeBackgroundModel(ctx, &instance, &agent, string(req.Role), terminal)
				},
			}, nil
		},
	)
}
