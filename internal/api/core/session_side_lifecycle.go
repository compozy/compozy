package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

type SessionSideLifecycle interface {
	PromoteSide(ctx context.Context, workspace, profile, id string) (session.PromoteSideResult, error)
	DeleteSideFamily(
		ctx context.Context,
		workspace, profile, parent, id, revision string,
	) (session.DeleteSideFamilyResult, error)
}

var _ SessionSideLifecycle = (*session.Manager)(nil)

func (h *BaseHandlers) PromoteSessionSide(c *gin.Context) {
	scope, id, info, ok := h.routeSessionInProfileOrError(c, true, session.ErrSessionNotFound)
	if !ok || !h.bindReparentActor(c) {
		return
	}
	manager, ok := h.Sessions.(SessionSideLifecycle)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errDeriveUnavailable)
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	result, err := manager.PromoteSide(ctx, scope.SessionWorkspaceID(), info.ProfileID, id)
	if err != nil {
		if errors.Is(err, session.ErrSessionArchived) {
			c.JSON(
				http.StatusConflict,
				contract.ErrorPayload{
					Code:  deriveCodeSessionArchived,
					Error: "Reopen this side chat before promoting it.",
				},
			)
			return
		}
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, PromotedSidePayload(result, h.Config.Session.Spawn.MaxChildren))
}

func PromotedSidePayload(
	result session.PromoteSideResult,
	spawnMaxChildren int,
) contract.PromoteSessionSideResponse {
	return contract.PromoteSessionSideResponse{
		Session:               SessionPayloadFromInfo(result.Session, spawnMaxChildren),
		FormerParentSessionID: result.FormerParentSessionID,
	}
}

func DeletedSidePayload(result session.DeleteSideFamilyResult) contract.DeleteSideFamilyResponse {
	return contract.DeleteSideFamilyResponse{DeletedSessionID: result.DeletedSessionID,
		DeletedSubagentIDs: result.DeletedSubagentIDs, DeletedPredecessorIDs: result.DeletedPredecessorIDs}
}

func (h *BaseHandlers) DeleteSessionSide(c *gin.Context) {
	scope, parent, info, ok := h.routeSessionInProfileOrError(c, true, session.ErrSessionNotFound)
	if !ok || !h.bindReparentActor(c) {
		return
	}
	manager, ok := h.Sessions.(SessionSideLifecycle)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errDeriveUnavailable)
		return
	}
	expected := c.Query("expected_family_revision")
	if strings.TrimSpace(expected) == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("expected_family_revision is required"))
		return
	}
	id := strings.TrimSpace(c.Param("side_id"))
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	result, err := manager.DeleteSideFamily(
		ctx,
		scope.SessionWorkspaceID(),
		info.ProfileID,
		parent,
		id,
		expected,
	)
	if err == nil {
		c.JSON(http.StatusOK, DeletedSidePayload(result))
		return
	}
	if errors.Is(err, session.ErrNotSide) {
		c.JSON(
			http.StatusConflict,
			contract.ErrorPayload{
				Code:  "session_not_side",
				Error: "This side chat was already promoted or is not a side chat.",
			},
		)
		return
	}
	if StatusForSessionError(err) == http.StatusInternalServerError || errors.Is(err, session.ErrSideDeletePartial) {
		payload := contract.DeleteSideFamilyPartialErrorPayload{
			Code:       sideCodeDeletePartial,
			Message:    "The side chat deletion failed.",
			Phase:      "rolled_back",
			DeletedIDs: []string{},
			FailedID:   id,
		}
		if partial, ok := errors.AsType[*session.SideDeletePartialError](err); ok {
			payload.Message = partial.Error()
			payload.Phase = partial.Phase
			payload.DeletedIDs = partial.DeletedIDs
			payload.FailedID = partial.FailedID
		}
		c.JSON(FailureStatus(c, http.StatusInternalServerError, err), payload)
		return
	}
	h.respondError(c, StatusForSessionError(err), err)
}
