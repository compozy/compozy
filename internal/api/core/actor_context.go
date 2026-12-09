package core

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

const (
	defaultActorRef       = "local-user"
	actionOverview        = "overview"
	actionSchedulerStatus = "scheduler_status"
	actionSchedulerPause  = "scheduler_pause"
	actionSchedulerResume = "scheduler_resume"
	actionSchedulerDrain  = "scheduler_drain"
)

// ActorContextResolver derives the trusted actor envelope for one API request.
type ActorContextResolver func(c *gin.Context, action string) (actorpkg.Context, error)

func (h *BaseHandlers) requireObserver(c *gin.Context) (Observer, bool) {
	if h.Observer == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			fmt.Errorf("%s: observe service is not configured", h.transportName()),
		)
		return nil, false
	}
	return h.Observer, true
}

func (h *BaseHandlers) actorContext(c *gin.Context, action string) (actorpkg.Context, error) {
	return h.actorContextForWorkspace(c, action, "")
}

func (h *BaseHandlers) actorContextForWorkspace(
	c *gin.Context,
	action string,
	expectedWorkspaceRef string,
) (actorpkg.Context, error) {
	readScope, err := h.resolveActionProfileScope(c, action)
	if err != nil {
		return actorpkg.Context{}, err
	}
	var resolved actorpkg.Context
	if h.ActorContextResolver != nil {
		resolved, err = h.ActorContextResolver(c, action)
		if err != nil {
			return actorpkg.Context{}, err
		}
		resolved.ReadScope = readScope
		return resolved, resolved.Validate()
	}
	credentials := agentCallerCredentialsFromRequest(c)
	if hasAgentCallerIdentityCredentials(credentials) {
		caller, resolveErr := h.resolveAgentCallerForWorkspace(
			c.Request.Context(),
			credentials,
			strings.TrimSpace(action),
			expectedWorkspaceRef,
		)
		if resolveErr != nil {
			return actorpkg.Context{}, resolveErr
		}
		resolved = caller.Actor
		resolved.ReadScope = readScope
		return resolved, resolved.Validate()
	}
	resolved, err = actorpkg.DeriveHumanContext(
		defaultActorRef,
		originKindForTransport(h.transportName()),
		strings.TrimSpace(action),
	)
	if err != nil {
		return actorpkg.Context{}, err
	}
	resolved.ReadScope = readScope
	return resolved, resolved.Validate()
}

func (h *BaseHandlers) resolveActionProfileScope(
	c *gin.Context,
	action string,
) (store.ReadScope, error) {
	if isReadOnlyAction(action) {
		return h.resolveProfileReadScope(c)
	}
	return h.resolveProfileMutationScope(c)
}

func isReadOnlyAction(action string) bool {
	switch strings.TrimSpace(action) {
	case actionOverview, actionSchedulerStatus, loopActionNodeList:
		return true
	default:
		return false
	}
}

func originKindForTransport(name string) actorpkg.OriginKind {
	normalized := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(normalized, "uds"):
		return actorpkg.OriginKindUDS
	case strings.Contains(normalized, "web"):
		return actorpkg.OriginKindWeb
	case strings.Contains(normalized, "cli"):
		return actorpkg.OriginKindCLI
	default:
		return actorpkg.OriginKindHTTP
	}
}

// NewActorValidationError wraps a validation failure with actor.ErrValidation.
func NewActorValidationError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", actorpkg.ErrValidation, err)
}

// StatusForActorError maps actor, workspace, identity, and session failures to transport statuses.
func StatusForActorError(err error) int {
	if _, ok := errors.AsType[*workspaceBreadthError](err); ok {
		return http.StatusBadRequest
	}
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, admission.ErrDraining), errors.Is(err, admission.ErrStarting):
		return http.StatusServiceUnavailable
	case errors.Is(err, workspacepkg.ErrWorkspaceReserved),
		errors.Is(err, actorpkg.ErrValidation):
		return http.StatusBadRequest
	case errors.Is(err, actorpkg.ErrPermissionDenied):
		return http.StatusForbidden
	case errors.Is(err, errAgentIdentityUnavailable),
		errors.Is(err, agentidentity.ErrIdentityLookupUnavailable),
		errors.Is(err, workspacepkg.ErrWorkspaceResolverUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, agentidentity.ErrIdentityUnauthorized):
		return http.StatusForbidden
	case errors.Is(err, agentidentity.ErrIdentityRequired),
		errors.Is(err, agentidentity.ErrIdentityMismatch),
		errors.Is(err, agentidentity.ErrIdentityStale):
		return http.StatusUnauthorized
	case errors.Is(err, workspacepkg.ErrWorkspaceNotFound),
		errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionNotFound),
		errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, workspacepkg.ErrWorkspaceRootMissing):
		return http.StatusGone
	case errors.Is(err, store.ErrSessionAttachLocked),
		errors.Is(err, store.ErrSessionNotAttachable):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func decodeOptionalJSON(c *gin.Context, dest any) error {
	if err := decodeStrictJSONBody(c, dest); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func optionalTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return new(value)
}
