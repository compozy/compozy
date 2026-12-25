package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/gin-gonic/gin"
)

type ExtensionComponentService interface {
	ListExtensionComponents(context.Context, actorpkg.Context, string) (contract.ExtensionComponentsResponse, error)
	RenderExtensionComponent(
		context.Context, actorpkg.Context, contract.RenderExtensionComponentRequest,
	) (contract.RenderExtensionComponentResponse, error)
}

func (h *BaseHandlers) ListExtensionComponents(c *gin.Context) {
	service, ok := h.extensionComponentService(c)
	if !ok {
		return
	}
	actor, ok := h.extensionScopedActorContextWithWorkspace(
		c,
		"components.list",
		c.Query(workspaceQueryKey),
		false,
		true,
	)
	if !ok {
		return
	}
	response, err := service.ListExtensionComponents(
		c.Request.Context(),
		actor,
		strings.TrimSpace(c.Query("extension")),
	)
	if err != nil {
		h.respondExtensionError(c, ExtensionStatusCode(err), err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) RenderExtensionComponent(c *gin.Context) {
	service, ok := h.extensionComponentService(c)
	if !ok {
		return
	}
	var req contract.RenderExtensionComponentRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		h.respondExtensionError(c, http.StatusBadRequest, err)
		return
	}
	actor, ok := h.extensionScopedActorContextWithWorkspace(c, "components.render", req.Workspace, false, true)
	if !ok {
		return
	}
	req.Component = strings.TrimSpace(req.Component)
	response, err := service.RenderExtensionComponent(c.Request.Context(), actor, req)
	if err != nil {
		h.respondComponentRenderError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) extensionComponentService(c *gin.Context) (ExtensionComponentService, bool) {
	service, ok := h.extensionService(c)
	if !ok {
		return nil, false
	}
	components, ok := service.(ExtensionComponentService)
	if !ok {
		h.respondExtensionError(c, http.StatusServiceUnavailable, errors.New("extension components are unavailable"))
	}
	return components, ok
}

func (h *BaseHandlers) extensionActorMatchesWorkspace(
	c *gin.Context, actor actorpkg.Context, ref string,
) bool {
	if strings.TrimSpace(ref) == "" {
		return true
	}
	id, err := h.resolveExpectedWorkspaceID(c.Request.Context(), ref)
	if err != nil {
		h.respondExtensionError(c, http.StatusBadRequest, err)
		return false
	}
	if id != actor.Scope.WorkspaceID {
		h.respondExtensionError(c, http.StatusForbidden, extensionpkg.ErrExtensionWorkspaceDenied)
		return false
	}
	return true
}

func (h *BaseHandlers) respondComponentRenderError(c *gin.Context, err error) {
	var status int
	var code, message string
	switch {
	case errors.Is(err, extensionpkg.ErrComponentUnknown):
		status, code = http.StatusUnprocessableEntity, extensionpkg.ErrComponentUnknown.Error()
	case errors.Is(err, extensionpkg.ErrComponentPropsInvalid):
		status, code = http.StatusUnprocessableEntity, extensionpkg.ErrComponentPropsInvalid.Error()
	case errors.Is(err, extensionpkg.ErrComponentExtensionInactive):
		status, code = http.StatusConflict, extensionpkg.ErrComponentExtensionInactive.Error()
	case errors.Is(err, extensionpkg.ErrComponentRenderTimeout):
		status, code = http.StatusGatewayTimeout, extensionpkg.ErrComponentRenderTimeout.Error()
		message = code
	case errors.Is(err, extensionpkg.ErrComponentExtensionUnavailable):
		status, code = http.StatusServiceUnavailable, extensionpkg.ErrComponentExtensionUnavailable.Error()
		message = code
	default:
		if _, ok := errors.AsType[*transcriptblock.ValidationError](err); !ok {
			h.respondExtensionError(c, ExtensionStatusCode(err), err)
			return
		}
		status, code = http.StatusUnprocessableEntity, transcriptblock.InvalidCode
	}
	payload := ErrorPayloadForStatus(status, err, h.MaskInternalErrors)
	payload.Code = code
	if message != "" {
		payload.Error = message
	}
	c.JSON(FailureStatus(c, status, err), payload)
}
