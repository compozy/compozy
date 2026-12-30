package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

const approvalEditNotAllowed = "approval_edit_not_allowed"

func (h *BaseHandlers) approvalContext(c *gin.Context) (context.Context, bool) {
	if !h.mobileActionOperator(c) {
		return nil, false
	}
	if h.ApprovalCoordinator == nil {
		h.respondPendingToolApprovalError(c, errors.New("tool approval coordinator is unavailable"))
		return nil, false
	}
	lens, ok := h.resolveCmdPaletteProfileLens(c, true)
	if !ok {
		return nil, false
	}
	return toolspkg.WithApprovalProfile(c.Request.Context(), string(lens.ID)), true
}

func (h *BaseHandlers) canReadHeldAction(
	ctx context.Context,
	caller approvalCaller,
	status *toolspkg.ApprovalStatus,
) bool {
	return !caller.agent || (caller.session.ID != "" && h.Sessions != nil &&
		session.CanAccessHeldApproval(ctx, h.Sessions.Status, caller.session.ID, status.SessionID))
}

func (h *BaseHandlers) ListPendingToolApprovals(c *gin.Context) {
	ctx, ok := h.approvalContext(c)
	if !ok {
		return
	}
	caller, ok := h.resolveApprovalCaller(c, "tool.approvals.list")
	if !ok {
		return
	}
	held, ok := h.ApprovalCoordinator.(toolspkg.HeldApprovalCoordinator)
	if !ok {
		h.respondPendingToolApprovalError(c, errors.New("held approvals are unavailable"))
		return
	}
	rows, err := held.List(ctx, toolspkg.ApprovalFilter{
		InstanceID: c.Query("instance_id"), SessionID: c.Query("session_id"), State: c.Query("state"),
	})
	if err != nil {
		h.respondPendingToolApprovalError(c, err)
		return
	}
	response := contract.ToolApprovalListResponse{Approvals: make([]contract.ToolApprovalStatusResponse, 0, len(rows))}
	for i := range rows {
		row := &rows[i]
		if row.Origin.Held() && h.mobileApprovalVisible(ctx, row) && h.canReadHeldAction(ctx, caller, row) {
			response.Approvals = append(response.Approvals, contract.ToolApprovalStatusFromDomain(row))
		}
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) GetPendingToolApproval(c *gin.Context) {
	ctx, ok := h.approvalContext(c)
	if !ok {
		return
	}
	status, err := h.ApprovalCoordinator.Status(ctx, strings.TrimSpace(c.Param("id")))
	if err != nil {
		h.respondPendingToolApprovalError(c, err)
		return
	}
	if !h.mobileApprovalVisible(ctx, &status) {
		h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
		return
	}
	if status.Origin.Held() {
		caller, ok := h.resolveApprovalCaller(c, "tool.approvals.show")
		if !ok {
			return
		}
		if !h.canReadHeldAction(ctx, caller, &status) {
			h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
			return
		}
	}
	writeApprovalLifecycle(c, &status)
}

func (h *BaseHandlers) ResolvePendingToolApproval(c *gin.Context) {
	var request contract.ResolveToolApprovalRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		c.JSON(
			http.StatusBadRequest,
			contract.CmdPaletteError{Error: cmdPaletteInvalidRequestError, Message: err.Error()},
		)
		return
	}
	if request.Decision != toolspkg.ApprovalApproved && request.Decision != toolspkg.ApprovalDenied {
		c.JSON(
			http.StatusBadRequest,
			contract.CmdPaletteError{
				Error:   cmdPaletteInvalidRequestError,
				Message: "decision must be approved or denied",
			},
		)
		return
	}
	h.decidePendingToolApproval(c, request)
}

func (h *BaseHandlers) CancelPendingToolApproval(c *gin.Context) {
	h.decidePendingToolApproval(c, contract.ResolveToolApprovalRequest{Decision: toolspkg.ApprovalCanceled})
}

func (h *BaseHandlers) decidePendingToolApproval(c *gin.Context, request contract.ResolveToolApprovalRequest) {
	ctx, ok := h.approvalContext(c)
	if !ok {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	current, err := h.ApprovalCoordinator.Status(ctx, id)
	if err != nil {
		h.respondPendingToolApprovalError(c, err)
		return
	}
	if !h.mobileApprovalVisible(ctx, &current) {
		h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
		return
	}
	if current.Origin.Held() {
		if !h.resolveHeldAction(ctx, c, id, &current, request) {
			return
		}
	} else {
		if request.Decision == toolspkg.ApprovalApproved && !h.requirePendingApprovalOperator(c) {
			return
		}
		if len(request.Edits) > 0 || request.Note != "" {
			respondApprovalEditDenied(c)
			return
		}
		if request.Decision == toolspkg.ApprovalCanceled {
			err = h.ApprovalCoordinator.Cancel(ctx, id)
		} else {
			err = h.ApprovalCoordinator.Resolve(ctx, id, request.Decision)
		}
		if err != nil {
			h.respondApprovalDecisionError(ctx, c, id, &current, false, err)
			return
		}
	}
	updated, err := h.ApprovalCoordinator.Status(ctx, id)
	if err != nil {
		h.respondPendingToolApprovalError(c, err)
		return
	}
	if !h.mobileApprovalVisible(ctx, &updated) {
		h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
		return
	}
	writeApprovalLifecycle(c, &updated)
}

func (h *BaseHandlers) resolveHeldAction(
	ctx context.Context, c *gin.Context, id string, current *toolspkg.ApprovalStatus,
	request contract.ResolveToolApprovalRequest,
) bool {
	caller, ok := h.resolveApprovalCaller(c, "tool.approvals.resolve")
	if !ok {
		return false
	}
	resolution := toolspkg.ApprovalResolution{
		Outcome:   request.Decision,
		Edits:     request.Edits,
		Note:      request.Note,
		DecidedBy: "human",
	}
	if caller.agent {
		if request.Decision != toolspkg.ApprovalCanceled {
			h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalUnauthorized)
			return false
		}
		if !h.canReadHeldAction(ctx, caller, current) {
			h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
			return false
		}
		resolution.DecidedBy = "session:" + caller.session.ID
	}
	held, ok := h.ApprovalCoordinator.(toolspkg.HeldApprovalCoordinator)
	if !ok {
		h.respondPendingToolApprovalError(c, errors.New("held approvals are unavailable"))
		return false
	}
	if len(request.Edits) > 0 &&
		(request.Decision != toolspkg.ApprovalApproved || current.Origin != toolspkg.ApprovalOriginHostedTool) {
		respondApprovalEditDenied(c)
		return false
	}
	if err := held.ResolveWith(ctx, id, resolution); err != nil {
		h.respondApprovalDecisionError(ctx, c, id, current, len(request.Edits) > 0, err)
		return false
	}
	return true
}

func (h *BaseHandlers) respondApprovalDecisionError(
	ctx context.Context, c *gin.Context, id string, current *toolspkg.ApprovalStatus, edited bool, err error,
) {
	if errors.Is(err, toolspkg.ErrApprovalTerminal) && current.Origin.Held() {
		// Read the winner after the conditional update, including a concurrent expiry.
		final, readErr := h.ApprovalCoordinator.Status(ctx, id)
		if readErr != nil {
			h.respondPendingToolApprovalError(c, readErr)
			return
		}
		if !h.mobileApprovalVisible(ctx, &final) {
			h.respondPendingToolApprovalError(c, toolspkg.ErrApprovalNotFound)
			return
		}
		c.JSON(http.StatusConflict, contract.CmdPaletteError{
			Error: "approval_terminal", Message: "This action already has a final decision.",
			ApprovalStatus: final.ApprovalStatus, DecidedBy: final.DecidedBy, Edited: new(len(final.OriginalArgs) > 0),
		})
		return
	}
	if field, ok := errors.AsType[*toolspkg.ApprovalEditError](err); ok && field.Path != "" {
		for _, declared := range current.EditableInput {
			if declared.Path == field.Path {
				c.JSON(
					http.StatusBadRequest,
					contract.CmdPaletteError{
						Error:   approvalEditNotAllowed,
						Message: "This approval does not permit the requested changes.",
						Fields:  map[string]string{field.Path: approvalEditNotAllowed},
					},
				)
				return
			}
		}
	}
	if edited && errors.Is(err, toolspkg.ErrApprovalInvalid) {
		respondApprovalEditDenied(c)
		return
	}
	h.respondPendingToolApprovalError(c, err)
}

func writeApprovalLifecycle(c *gin.Context, status *toolspkg.ApprovalStatus) {
	if status.Origin.Held() && status.ExecutionStatus == toolspkg.ApprovalFailed {
		var failure struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(status.Error, &failure) == nil && failure.Code == toolspkg.ErrApprovalNoLongerValid.Error() {
			c.JSON(http.StatusConflict, contract.CmdPaletteError{
				Error:          failure.Code,
				Message:        "The action no longer meets the current rules. It did not run.",
				ApprovalStatus: status.ApprovalStatus,
				DecidedBy:      status.DecidedBy,
				Edited:         new(len(status.OriginalArgs) > 0),
			})
			return
		}
	}
	c.JSON(http.StatusOK, contract.ToolApprovalStatusFromDomain(status))
}

func respondApprovalEditDenied(c *gin.Context) {
	c.JSON(
		http.StatusBadRequest,
		contract.CmdPaletteError{
			Error:   approvalEditNotAllowed,
			Message: "This approval does not permit the requested changes.",
		},
	)
}

func (h *BaseHandlers) respondPendingToolApprovalError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, toolspkg.ErrApprovalNoLongerValid):
		c.JSON(
			http.StatusConflict,
			contract.CmdPaletteError{
				Error:   toolspkg.ErrApprovalNoLongerValid.Error(),
				Message: "The action no longer meets the current rules. It did not run.",
			},
		)
	case errors.Is(err, toolspkg.ErrApprovalUnauthorized):
		c.JSON(
			http.StatusForbidden,
			contract.CmdPaletteError{Error: personOnlyErrorCode, Message: "Only the operator can decide this action."},
		)
	case errors.Is(err, toolspkg.ErrCannotDeferSecrets):
		c.JSON(
			http.StatusBadRequest,
			contract.CmdPaletteError{Error: "cannot_defer_secrets", Message: "Remove credentials from the request."},
		)
	case errors.Is(err, toolspkg.ErrApprovalInvalid):
		c.JSON(
			http.StatusBadRequest,
			contract.CmdPaletteError{Error: cmdPaletteInvalidRequestError, Message: "The approval request is invalid."},
		)
	case errors.Is(err, toolspkg.ErrApprovalNotFound):
		c.JSON(
			http.StatusNotFound,
			contract.CmdPaletteError{Error: "approval_not_found", Message: "approval not found"},
		)
	case errors.Is(err, toolspkg.ErrApprovalTerminal):
		c.JSON(
			http.StatusConflict,
			contract.CmdPaletteError{Error: "approval_terminal", Message: "approval is already terminal"},
		)
	default:
		c.JSON(FailureStatus(c, http.StatusServiceUnavailable, err), contract.CmdPaletteError{
			Error: runtimeUnavailableErrorCode, Message: "tool approval runtime is unavailable",
		})
	}
}
