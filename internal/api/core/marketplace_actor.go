package core

import (
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) marketplaceReadActorForScope(
	c *gin.Context, action string, scope marketplaceReadScope,
) (*actorpkg.Context, bool) {
	if scope.scope == settingspkg.ScopeUser {
		return nil, true
	}
	var err error

	action = "marketplace." + strings.TrimSpace(action)
	var actor actorpkg.Context
	if h.TaskActorContextResolver != nil {
		actor, err = h.TaskActorContextResolver(c, action)
	} else if credentials := agentCallerCredentialsFromRequest(c); hasAgentCallerIdentityCredentials(credentials) {
		caller, resolveErr := h.resolveAgentCallerForWorkspace(
			c.Request.Context(),
			credentials,
			action,
			scope.workspaceID,
		)
		err = resolveErr
		actor = caller.Actor
	} else {
		actor, err = actorpkg.DeriveHumanContextForWorkspace(
			defaultTaskActorRef,
			scope.workspaceID,
			taskOriginKindForTransport(h.transportName()),
			action,
		)
	}
	if err != nil {
		h.respondError(c, StatusForTaskError(err), err)
		return nil, false
	}
	if scope.scope != settingspkg.ScopeUser {
		readScope, resolveErr := h.resolveProfileMutationScope(c)
		if resolveErr != nil {
			h.respondProfileReadScopeError(c, resolveErr)
			return nil, false
		}
		actor.ReadScope = actorpkg.ReadScope{ProfileID: readScope.ProfileID}
	}
	if err = validateMarketplaceReadActor(scope, &actor); err != nil {
		h.respondMarketplaceError(c, err)
		return nil, false
	}
	return &actor, true
}

func validateMarketplaceReadActor(
	scope marketplaceReadScope,
	actor *actorpkg.Context,
) error {
	if scope.scope == settingspkg.ScopeUser {
		return nil
	}
	if actor == nil {
		return errors.Join(
			ErrMarketplaceUnavailable,
			errors.New("workspace marketplace actor is not configured"),
		)
	}
	if err := actor.Validate(); err != nil {
		return fmt.Errorf("validate workspace marketplace actor: %w", err)
	}
	if !actor.Authority.Read {
		return errors.Join(actorpkg.ErrPermissionDenied, errors.New("marketplace actor cannot read"))
	}
	if scope.scope == settingspkg.ScopeProfile &&
		(strings.TrimSpace(actor.ReadScope.ProfileID) == "" || actor.ReadScope.AllProfiles) {
		return errors.Join(
			actorpkg.ErrPermissionDenied,
			errors.New("profile marketplace actor does not match the requested profile"),
		)
	}
	if scope.scope == settingspkg.ScopeWorkspace && strings.TrimSpace(actor.Scope.WorkspaceID) != scope.workspaceID {
		return errors.Join(
			actorpkg.ErrPermissionDenied,
			errors.New("workspace marketplace actor does not match the requested workspace"),
		)
	}
	return nil
}
