package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const agentActionNotify = "agent.notify"

type agentNotificationPublisher interface {
	PublishOperatorNotification(context.Context, session.NotifyRequest) (session.NotifyResult, error)
}

// AgentNotify publishes a bounded notification for the validated agent caller.
func (h *BaseHandlers) AgentNotify(c *gin.Context) {
	publisher, ok := h.Sessions.(agentNotificationPublisher)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: notification service is not configured"))
		return
	}
	caller, ok := h.requireAgentCaller(c, agentActionNotify)
	if !ok {
		return
	}
	var req contract.AgentNotifyRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		h.respondError(c, http.StatusUnprocessableEntity, err)
		return
	}
	targetID := caller.Session.ID
	targetProfileID := caller.Session.ProfileID
	targetWorkspaceID := caller.Session.WorkspaceID
	if requestedTargetID := strings.TrimSpace(
		req.TargetSessionID,
	); requestedTargetID != "" &&
		requestedTargetID != caller.Session.ID {
		resolvedTarget, err := h.resolveAgentNotifyTarget(c.Request.Context(), caller.Session, requestedTargetID)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, session.ErrInvalidNotification) {
				status = http.StatusUnprocessableEntity
			}
			h.respondError(c, status, err)
			return
		}
		targetID = resolvedTarget.ID
		targetProfileID = resolvedTarget.ProfileID
		targetWorkspaceID = resolvedTarget.WorkspaceID
	}
	result, err := publisher.PublishOperatorNotification(c.Request.Context(), session.NotifyRequest{
		SessionID:          targetID,
		RateLimitSessionID: caller.Session.ID,
		ProfileID:          targetProfileID,
		WorkspaceID:        targetWorkspaceID,
		Title:              req.Title,
		Body:               req.Body,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, session.ErrInvalidNotification) {
			status = http.StatusUnprocessableEntity
		}
		h.respondError(c, status, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentNotifyResponse{
		Outcome: string(result.Outcome), RetryAfterMS: result.RetryAfterMS,
	})
}

func (h *BaseHandlers) resolveAgentNotifyTarget(
	ctx context.Context,
	caller agentidentity.SessionSnapshot,
	targetID string,
) (*session.Info, error) {
	target, err := h.Sessions.Status(ctx, targetID)
	if errors.Is(err, session.ErrSessionNotFound) {
		return nil, fmt.Errorf(
			"%w: target_session_id must be the caller session or a descendant",
			session.ErrInvalidNotification,
		)
	}
	if err != nil {
		return nil, err
	}
	if target == nil || target.ProfileID != caller.ProfileID || target.WorkspaceID != caller.WorkspaceID {
		return nil, fmt.Errorf(
			"%w: target_session_id must be the caller session or a descendant",
			session.ErrInvalidNotification,
		)
	}
	current := target
	visited := make(map[string]struct{})
	for current != nil && current.ID != "" {
		if _, seen := visited[current.ID]; seen {
			break
		}
		visited[current.ID] = struct{}{}
		if current.ID == caller.ID {
			return target, nil
		}
		parentID := strings.TrimSpace(store.HierarchyParentSessionID(current.Lineage))
		if parentID == "" {
			break
		}
		if parentID == caller.ID {
			return target, nil
		}
		next, nextErr := h.Sessions.Status(ctx, parentID)
		if errors.Is(nextErr, session.ErrSessionNotFound) {
			break
		}
		if nextErr != nil {
			return nil, nextErr
		}
		current = next
	}
	return nil, fmt.Errorf(
		"%w: target_session_id must be the caller session or a descendant",
		session.ErrInvalidNotification,
	)
}
