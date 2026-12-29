// Package backgroundmodel selects and runs isolated model calls for one agent.
package backgroundmodel

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
)

type Catalog interface {
	ListModels(context.Context, modelcatalog.ListOptions) ([]modelcatalog.Model, error)
}

// List reads only the current account observations. A missing catalog disables automatic selection.
func List(ctx context.Context, catalog Catalog, provider, profileID, workspaceID string) []modelcatalog.Model {
	if catalog == nil || profileID == "" {
		return nil
	}
	scope := modelcatalog.CatalogExecutionContext{
		Scope: modelcatalog.ExecutionScopeProfile, ProfileID: profileID, WorkspaceID: workspaceID,
	}
	if workspaceID != "" {
		scope.Scope = modelcatalog.ExecutionScopeWorkspace
	}
	models, err := catalog.ListModels(ctx, modelcatalog.ListOptions{
		ProviderID: provider, ExecutionContext: scope, SkipRefreshIfEmpty: true, View: modelcatalog.CatalogViewAll,
	})
	if err != nil {
		return nil
	}
	return models
}

type Selection struct {
	Role                         config.RoleConfig
	Provider, Model, TriageModel string
	Catalog                      []modelcatalog.Model
}

type Choice struct {
	Provider, Model, ReasoningEffort string
	Economy                          bool
}

var ErrDisabled = errors.New("background model role is disabled")

func Select(s Selection) (Choice, error) {
	if !s.Role.Enabled {
		return Choice{}, ErrDisabled
	}
	choice := Choice{Provider: s.Provider, Model: s.Model, ReasoningEffort: strings.TrimSpace(s.Role.ReasoningEffort)}
	provider := config.CanonicalProviderName(s.Role.Provider)
	if provider != "" && provider != s.Provider {
		choice.Provider, choice.Model = provider, strings.TrimSpace(s.Role.Model)
		return choice, nil
	}
	if model := strings.TrimSpace(s.Role.Model); model != "" {
		choice.Model = model
	} else if model := strings.TrimSpace(s.TriageModel); model != "" {
		choice.Model = model
	} else if model := modelcatalog.EconomyModel(s.Catalog, s.Provider, s.Model); model != "" {
		choice.Model, choice.Economy = model, true
	}
	return choice, nil
}

// RoleAgent resolves an explicit provider before price comparison. A different
// provider owns its default model and command, even when the role omits a model.
func RoleAgent(
	cfg *config.Config, role config.RoleConfig, def *config.AgentDef, base config.ResolvedAgent,
	overrides config.RuntimeOverrides,
) (config.ResolvedAgent, error) {
	provider := config.CanonicalProviderName(role.Provider)
	if !role.Enabled || provider == "" || provider == base.Provider {
		return base, nil
	}
	overrides.Provider, overrides.Model, overrides.Reasoning = provider, role.Model, role.ReasoningEffort
	return cfg.ResolveSessionAgentWithRuntime(*def, overrides)
}

// ListForAgent checks the account command. Catalog discovery does not apply
// session_env, even when every binding comes from the provider definition.
func ListForAgent(
	ctx context.Context, catalog Catalog, cfg *config.Config, agent config.ResolvedAgent, profileID, workspaceID string,
) []modelcatalog.Model {
	provider, err := cfg.ResolveProvider(agent.Provider)
	if err != nil || len(agent.SessionEnv) != 0 ||
		strings.TrimSpace(provider.Command) != strings.TrimSpace(agent.Command) {
		return nil
	}
	return List(ctx, catalog, agent.Provider, profileID, workspaceID)
}

// SelectTriage retains the existing check-in route when automatic background work is disabled.
func SelectTriage(s Selection) Choice {
	choice, err := Select(s)
	if err != nil {
		return Choice{Provider: s.Provider, Model: cmp.Or(s.TriageModel, s.Model)}
	}
	return choice
}
