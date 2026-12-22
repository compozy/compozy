package core

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/gin-gonic/gin"
)

// mobileUnusableAuthStates are the states in which a provider cannot start a session until someone
// repairs it on the computer.
var mobileUnusableAuthStates = []string{
	contract.ProviderAuthStateNeedsLogin,
	contract.ProviderAuthStateMissingCredential,
	contract.ProviderAuthStateMissingCLI,
}

// GetMobileRuntimeOptions returns the providers and models a phone can select for a session. It
// carries names and choices only: no credential, path, environment, or provider configuration.
func (h *BaseHandlers) GetMobileRuntimeOptions(c *gin.Context) {
	ctx := c.Request.Context()
	selection, err := h.resolveProfileReadSelection(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	service, err := h.modelCatalogService()
	if err != nil {
		h.respondError(c, StatusForModelCatalogError(err), err)
		return
	}
	executionContext, err := h.modelCatalogExecutionContext(c)
	if err != nil {
		h.respondError(c, StatusForModelCatalogError(err), err)
		return
	}
	inventory, err := h.providerListResponse(ctx, selection)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	// The catalog lists the curated models of a provider first.
	models, err := service.ListModels(ctx, modelcatalog.ListOptions{
		ExecutionContext: executionContext,
		View:             modelcatalog.CatalogViewAll,
		IncludeStale:     true,
		Now:              h.nowUTC(),
	})
	if err != nil {
		h.respondError(c, StatusForModelCatalogError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.MobileRuntimeOptionsResponse{
		Providers: mobileRuntimeProviders(inventory.Providers, models),
	})
}

func mobileRuntimeProviders(
	inventory []contract.ProviderSummaryPayload,
	models []modelcatalog.Model,
) []contract.MobileRuntimeProviderOption {
	providers := make([]contract.MobileRuntimeProviderOption, 0, len(inventory))
	for i := range inventory {
		provider := &inventory[i]
		if !provider.Enabled || slices.Contains(mobileUnusableAuthStates, provider.AuthStatus.State) {
			continue
		}
		option := contract.MobileRuntimeProviderOption{
			ID:          provider.Name,
			DisplayName: cmp.Or(provider.DisplayName, provider.Name),
			Models:      []contract.MobileRuntimeModelOption{},
		}
		// A provider that manages its own model accepts no model from a client.
		if provider.RuntimeStrategy != contract.ProviderRuntimeStrategyProviderManaged {
			option.Models = mobileRuntimeModels(provider.Name, models)
		}
		providers = append(providers, option)
	}
	return providers
}

func mobileRuntimeModels(providerID string, models []modelcatalog.Model) []contract.MobileRuntimeModelOption {
	options := make([]contract.MobileRuntimeModelOption, 0)
	for i := range models {
		model := &models[i]
		if model.ProviderID != providerID || model.Hidden || !mobileModelAvailable(model) {
			continue
		}
		option := contract.MobileRuntimeModelOption{
			ID:               model.ModelID,
			DisplayName:      cmp.Or(strings.TrimSpace(model.DisplayName), model.ModelID),
			ReasoningEfforts: mobileModelEfforts(model),
			Speeds:           mobileModelSpeeds(model),
		}
		if effort := model.DefaultReasoningEffort; effort != nil && slices.Contains(option.ReasoningEfforts, *effort) {
			option.DefaultReasoningEffort = *effort
		}
		options = append(options, option)
	}
	return options
}

func mobileModelAvailable(model *modelcatalog.Model) bool {
	switch model.AvailabilityState {
	case modelcatalog.AvailabilityStateAvailableLive, modelcatalog.AvailabilityStateAvailableStale:
		return true
	case modelcatalog.AvailabilityStateUnavailableLive, modelcatalog.AvailabilityStateUnavailableStale:
		return false
	default:
		return model.Available == nil || *model.Available
	}
}

// mobileModelConfigurations returns the bindings that name a choice. When a model has one, only the
// choices that a binding names are valid.
func mobileModelConfigurations(model *modelcatalog.Model) []modelcatalog.ModelTransportBinding {
	configurations := make([]modelcatalog.ModelTransportBinding, 0, len(model.TransportBindings))
	for _, binding := range model.TransportBindings {
		if binding.ReasoningEffort != nil || binding.Fast != nil || binding.Thinking != nil {
			configurations = append(configurations, binding)
		}
	}
	return configurations
}

// mobileModelEfforts keeps the levels that the model and its configurations both take.
func mobileModelEfforts(model *modelcatalog.Model) []contract.ReasoningEffort {
	advertised := uniqueEfforts(model.ReasoningEfforts)
	configurations := mobileModelConfigurations(model)
	if len(configurations) == 0 {
		return advertised
	}
	configured := make([]contract.ReasoningEffort, 0, len(configurations))
	for _, configuration := range configurations {
		if configuration.ReasoningEffort != nil {
			configured = append(configured, *configuration.ReasoningEffort)
		}
	}
	if len(advertised) == 0 {
		return uniqueEfforts(configured)
	}
	return slices.DeleteFunc(advertised, func(effort contract.ReasoningEffort) bool {
		return !slices.Contains(configured, effort)
	})
}

func uniqueEfforts(efforts []contract.ReasoningEffort) []contract.ReasoningEffort {
	unique := make([]contract.ReasoningEffort, 0, len(efforts))
	for _, effort := range efforts {
		if !slices.Contains(unique, effort) {
			unique = append(unique, effort)
		}
	}
	return unique
}

func mobileModelSpeeds(model *modelcatalog.Model) []contract.Speed {
	configurations := mobileModelConfigurations(model)
	if len(configurations) > 0 && !slices.ContainsFunc(
		configurations,
		func(configuration modelcatalog.ModelTransportBinding) bool {
			return configuration.Fast != nil && *configuration.Fast
		},
	) {
		return []contract.Speed{contract.SpeedNormal}
	}
	return []contract.Speed{contract.SpeedNormal, contract.SpeedFast}
}
