package core

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
)

func (h *BaseHandlers) ConfirmComputerMove(c *gin.Context) {
	if !h.moveOperator(c) || !h.moveReady(c) {
		return
	}
	var input contract.ConfirmComputerMoveRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		respondMoveError(c, invalidMoveBody())
		return
	}
	result, err := h.MoveCoordinator.Confirm(c.Request.Context(), c.Param("move_id"), input)
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) DismissComputerMove(c *gin.Context) {
	if !h.moveOperator(c) || !h.moveReady(c) {
		return
	}
	var input contract.DismissComputerMoveRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		respondMoveError(c, invalidMoveBody())
		return
	}
	result, err := h.MoveCoordinator.Dismiss(c.Request.Context(), c.Param("request_id"), input)
	respondMove(c, http.StatusOK, result, err)
}
