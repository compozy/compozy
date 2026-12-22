package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/gin-gonic/gin"
)

var (
	// ErrProviderAdapterConflict marks an action that the present adapter state does not allow.
	ErrProviderAdapterConflict = errors.New("provider adapter conflict")
	// ErrProviderAdapterRegistry marks a check that the npm registry did not answer.
	ErrProviderAdapterRegistry = errors.New("provider adapter registry check failed")
	// ErrProviderAdapterNotManaged means that the user or the provider selects the command.
	ErrProviderAdapterNotManaged = errors.New("CompozyOS does not manage the adapter of this provider")
)

// ProviderAdapterService reads and changes the ACP adapters that CompozyOS installs.
type ProviderAdapterService interface {
	// ProviderAdapter returns nil when the provider has no managed adapter.
	ProviderAdapter(provider compozyconfig.ProviderConfig) *contract.ProviderAdapterPayload
	CheckProviderAdapter(ctx context.Context, provider compozyconfig.ProviderConfig) error
	// UpdateProviderAdapter starts an install and returns before it ends.
	UpdateProviderAdapter(provider compozyconfig.ProviderConfig) error
	RollbackProviderAdapter(provider compozyconfig.ProviderConfig) error
}

// CheckProviderAdapter reads the npm registry now.
func (h *BaseHandlers) CheckProviderAdapter(c *gin.Context) {
	h.changeProviderAdapter(c, http.StatusOK, func(provider compozyconfig.ProviderConfig) error {
		return h.ProviderAdapters.CheckProviderAdapter(c.Request.Context(), provider)
	})
}

// UpdateProviderAdapter starts an install of the newest release.
func (h *BaseHandlers) UpdateProviderAdapter(c *gin.Context) {
	h.changeProviderAdapter(c, http.StatusAccepted, func(provider compozyconfig.ProviderConfig) error {
		return h.ProviderAdapters.UpdateProviderAdapter(provider)
	})
}

// RollbackProviderAdapter selects the previous version for new sessions.
func (h *BaseHandlers) RollbackProviderAdapter(c *gin.Context) {
	h.changeProviderAdapter(c, http.StatusOK, func(provider compozyconfig.ProviderConfig) error {
		return h.ProviderAdapters.RollbackProviderAdapter(provider)
	})
}

func (h *BaseHandlers) changeProviderAdapter(
	c *gin.Context,
	status int,
	change func(compozyconfig.ProviderConfig) error,
) {
	selection, err := h.resolveProfileReadSelection(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	cfg, err := h.profileProviderConfig(c.Request.Context(), selection)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	providerName, provider, err := resolveProvider(&cfg, c.Param("provider_id"))
	if err != nil {
		h.respondProviderResolutionError(c, err, strings.TrimSpace(c.Param("provider_id")))
		return
	}
	if h.providerAdapterPayload(provider) == nil {
		h.respondError(c, http.StatusConflict, ErrProviderAdapterNotManaged)
		return
	}
	if err := change(provider); err != nil {
		h.respondError(c, statusForProviderAdapterError(err), err)
		return
	}
	adapter := h.providerAdapterPayload(provider)
	if adapter == nil {
		h.respondError(c, http.StatusConflict, ErrProviderAdapterNotManaged)
		return
	}
	c.JSON(status, contract.ProviderAdapterResponse{Provider: providerName, Adapter: *adapter})
}

func (h *BaseHandlers) providerAdapterPayload(
	provider compozyconfig.ProviderConfig,
) *contract.ProviderAdapterPayload {
	if h.ProviderAdapters == nil {
		return nil
	}
	return h.ProviderAdapters.ProviderAdapter(provider)
}

func statusForProviderAdapterError(err error) int {
	switch {
	case errors.Is(err, ErrProviderAdapterConflict), errors.Is(err, ErrProviderAdapterNotManaged):
		return http.StatusConflict
	case errors.Is(err, ErrProviderAdapterRegistry):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}
