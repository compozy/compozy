package core

import (
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) requireLoopRunProfile(c *gin.Context, service LoopService, mutation bool) bool {
	return h.requireLoopRunProfileByID(c, service, c.Param("run_id"), mutation)
}

func (h *BaseHandlers) requireLoopRunProfileByID(
	c *gin.Context,
	service LoopService,
	runID string,
	mutation bool,
) bool {
	_, ok := h.requireLoopRunProfileWithResponder(c, service, runID, mutation, h.respondLoopError)
	return ok
}

func (h *BaseHandlers) requireLoopRunProfileWithResponder(
	c *gin.Context,
	service LoopService,
	runID string,
	mutation bool,
	respond func(*gin.Context, error),
) (actorpkg.ReadScope, bool) {
	var (
		scope actorpkg.ReadScope
		err   error
	)
	if mutation {
		scope, err = h.resolveProfileMutationScope(c)
	} else {
		scope, err = h.resolveProfileReadScope(c)
	}
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return actorpkg.ReadScope{}, false
	}
	response, err := service.GetLoopRun(
		c.Request.Context(),
		c.Param("workspace_id"),
		strings.TrimSpace(runID),
		scope,
	)
	if err != nil {
		respond(c, err)
		return actorpkg.ReadScope{}, false
	}
	if !scope.Matches(response.Run.ProfileID) {
		respond(c, looppkg.ErrRunNotFound)
		return actorpkg.ReadScope{}, false
	}
	return scope, true
}
