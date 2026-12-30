package daemon

import (
	"cmp"
	"context"
	"math"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
)

func routineModelReader(
	definitions instanceDefinitions,
	catalog backgroundmodel.Catalog,
) func(context.Context, agentinstance.Instance) *contract.RoutineModel {
	return func(ctx context.Context, instance agentinstance.Instance) *contract.RoutineModel {
		workspace, err := definitions.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
		if err != nil {
			return nil
		}
		def, err := definitions.agents.ResolveAgent(instance.AgentName, &workspace)
		if err != nil {
			return nil
		}
		cfg := &workspace.Config
		main, err := cfg.ResolveSessionAgent(def, "")
		if err != nil {
			return nil
		}
		route, err := cfg.ResolveSessionAgent(def, config.CanonicalProviderName(cfg.Agents.Heartbeat.TriageProvider))
		if err != nil {
			return nil
		}
		route, err = backgroundmodel.RoleAgent(cfg, cfg.Roles.Background, &def, route, config.RuntimeOverrides{})
		if err != nil {
			return nil
		}
		selection := backgroundmodel.Selection{
			Role:        cfg.Roles.Background,
			Provider:    route.Provider,
			Model:       route.Model,
			TriageModel: cfg.Agents.Heartbeat.TriageModels[route.Provider],
			Catalog: backgroundmodel.ListForAgent(
				ctx,
				catalog,
				cfg,
				route,
				instance.ProfileID,
				instance.WorkspaceID,
			),
		}
		return describeRoutineModel(selection, main)
	}
}

func describeRoutineModel(selection backgroundmodel.Selection, main config.ResolvedAgent) *contract.RoutineModel {
	choice := backgroundmodel.SelectTriage(selection)
	if choice.Model == "" {
		return nil
	}
	result := &contract.RoutineModel{Model: choice.Model, AgentModel: main.Model,
		UsesAgentModel: choice.Model == main.Model && choice.Provider == main.Provider}
	var regular, routine *float64
	for i := range selection.Catalog {
		model := &selection.Catalog[i]
		if model.ProviderID == main.Provider && model.ModelID == main.Model {
			result.AgentModel = cmp.Or(model.DisplayName, main.Model)
			regular = model.CostInputPerMillion
		}
		if model.ProviderID == choice.Provider && model.ModelID == choice.Model {
			result.Model = cmp.Or(model.DisplayName, choice.Model)
			routine = model.CostInputPerMillion
		}
	}
	if regular != nil && routine != nil && *regular > 0 && *routine >= 0 && *routine < *regular &&
		!math.IsInf(*regular, 0) {
		if percent := int(math.Round(100 * (1 - *routine / *regular))); percent > 0 {
			result.SavingPercent = &percent
		}
	}
	return result
}
