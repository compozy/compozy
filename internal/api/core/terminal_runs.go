package core

import (
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

func endedTerminalHidden() error {
	return &terminalpkg.Error{
		Code:    terminalpkg.ErrorCodeNotFound,
		Message: "Terminal not found.",
		Err:     terminalpkg.ErrNotFound,
	}
}

func (h *BaseHandlers) terminalRunTarget(
	c *gin.Context,
	run int,
	action string,
) (terminalpkg.RunManager, terminalpkg.RunRef, terminalpkg.Actor, bool) {
	var ref terminalpkg.RunRef
	service, profile, ok := h.terminalService(c, true)
	if !ok {
		return nil, ref, terminalpkg.Actor{}, false
	}
	ref = terminalpkg.RunRef{
		WorkspaceID: strings.TrimSpace(c.Param("workspace_id")),
		ProfileID:   profile,
		ID:          terminalpkg.ID(c.Param("id")),
		Run:         run,
	}
	actor, ok := h.terminalActor(c, ref.WorkspaceID, profile, action)
	if !ok {
		return nil, ref, actor, false
	}
	runs, ok := service.(terminalpkg.RunManager)
	if !ok {
		h.respondTerminalUnavailable(c)
	}
	return runs, ref, actor, ok
}

func (h *BaseHandlers) RunTerminalAgain(c *gin.Context) {
	var request contract.TerminalRunAgainRequest
	if err := decodeStrictJSONBody(c, &request); err != nil || request.Run < 1 {
		h.respondTerminalError(c, terminalRequestError(errors.New("Specify a positive terminal run.")))
		return
	}
	runs, ref, actor, ok := h.terminalRunTarget(c, request.Run, "terminal.exec")
	if !ok {
		return
	}
	names, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	info, err := runs.Relaunch(c.Request.Context(), ref, actor)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(
		http.StatusOK,
		contract.TerminalResponse{Terminal: contract.TerminalInfoPayloadFromDomain(info, names[ref.ProfileID].Name)},
	)
}

func (h *BaseHandlers) DismissTerminalRecord(c *gin.Context) {
	run, err := ParseOptionalInt(c.Query("run"))
	if err != nil || run < 1 {
		h.respondTerminalError(c, terminalRequestError(errors.New("Specify a positive terminal run.")))
		return
	}
	runs, ref, actor, ok := h.terminalRunTarget(c, run, "terminal.close")
	if !ok {
		return
	}
	if err := runs.Dismiss(c.Request.Context(), ref, actor); err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
