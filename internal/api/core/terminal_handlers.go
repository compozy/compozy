package core

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

type createTerminalRequest = contract.TerminalCreateRequest
type closeTerminalRequest = contract.TerminalCloseRequest
type attachTicketRequest = contract.TerminalAttachTicketRequest

func (h *BaseHandlers) CreateTerminal(c *gin.Context) {
	service, profileID, ok := h.terminalService(c, true)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	actor, ok := h.terminalActor(c, workspaceID, profileID, "terminal.open")
	if !ok {
		return
	}
	var request createTerminalRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	// Validate the projection before the process starts.
	if _, err := requestedTerminalProjection(c); err != nil {
		h.respondTerminalError(c, err)
		return
	}
	actor, err := h.bindTerminalHumanClient(c, workspaceID, profileID, request.ClientID, actor)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	handle, err := service.Open(c.Request.Context(), terminalpkg.OpenRequest{
		WS: workspaceID, Worktree: strings.TrimSpace(request.Worktree), Cwd: request.Cwd, Shell: request.Shell,
		Cols: request.Cols, Rows: request.Rows, Title: terminalpkg.SanitizeTitle(request.Title),
		Actor: actor, SessionID: strings.TrimSpace(c.Query("session_id")),
	})
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	payload, err := h.terminalInfoPayload(c, handle.Info())
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{terminalPayloadKey: payload})
}

func (h *BaseHandlers) ListTerminals(c *gin.Context) {
	service, scope, ok := h.terminalReadService(c)
	if !ok {
		return
	}
	items, err := service.List(c.Request.Context(), strings.TrimSpace(c.Param("workspace_id")), scope)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	payloads, err := h.terminalInfoPayloads(c, items)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{terminalsKey: payloads})
}

func (h *BaseHandlers) GetTerminal(c *gin.Context) {
	service, scope, ok := h.terminalReadService(c)
	if !ok {
		return
	}
	info, err := h.terminalInScope(
		c.Request.Context(), service, strings.TrimSpace(c.Param("workspace_id")), scope,
		terminalpkg.ID(strings.TrimSpace(c.Param("id"))),
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	payload, err := h.terminalInfoPayload(c, *info)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{terminalPayloadKey: payload})
}

func (h *BaseHandlers) GetTerminalActivity(c *gin.Context) {
	service, profileID, ok := h.terminalService(c, false)
	if !ok {
		return
	}
	activity, err := service.Activity(
		c.Request.Context(), strings.TrimSpace(c.Param("workspace_id")), profileID,
		terminalpkg.ID(strings.TrimSpace(c.Param("id"))),
	)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.Header(cacheControlHeader, cacheControlNoStore)
	c.JSON(http.StatusOK, contract.TerminalActivityResponse{Activity: contract.TerminalActivityFromDomain(activity)})
}

func (h *BaseHandlers) DeleteTerminal(c *gin.Context) {
	service, profileID, ok := h.terminalService(c, true)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	actor, ok := h.terminalActor(c, workspaceID, profileID, "terminal.close")
	if !ok {
		return
	}
	request := closeTerminalRequest{Signal: contract.TerminalSignal(terminalpkg.SignalHUP)}
	if err := decodeStrictJSONBody(c, &request); err != nil && !errors.Is(err, io.EOF) {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	if !validTerminalSignal(terminalpkg.Signal(request.Signal)) {
		h.respondTerminalError(c, terminalRequestError(errors.New("signal must be INT, TERM, KILL, or HUP")))
		return
	}
	id := terminalpkg.ID(strings.TrimSpace(c.Param("id")))
	actor.TerminalRun = request.Run
	signal := terminalpkg.Signal(request.Signal)
	withCleanup, err := terminalCleanupRequested(c)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	var exit *terminalpkg.Exit
	if request.IfIdleRevision != "" {
		if signal != terminalpkg.SignalHUP {
			h.respondTerminalError(c, terminalRequestError(errors.New("if_idle_revision requires HUP")))
			return
		}
		exit, err = service.CloseIfIdle(
			c.Request.Context(),
			workspaceID,
			id,
			actor,
			signal,
			string(request.IfIdleRevision),
		)
	} else {
		exit, err = service.Close(c.Request.Context(), workspaceID, id, actor, signal)
	}
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	payload := terminalExitForClient(contract.TerminalExitPayloadFromDomain(exit), withCleanup)
	c.JSON(http.StatusOK, contract.TerminalExitResponse{Exit: payload})
}

func (h *BaseHandlers) MintTerminalAttachTicket(c *gin.Context) {
	service, profileID, ok := h.terminalService(c, true)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	terminalID := terminalpkg.ID(strings.TrimSpace(c.Param("id")))
	actor, ok := h.terminalActor(c, workspaceID, profileID, "terminal.attach")
	if !ok {
		return
	}
	var request attachTicketRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondTerminalError(c, terminalRequestError(err))
		return
	}
	if request.Mode != contract.TerminalAttachModeRead && request.Mode != contract.TerminalAttachModeWrite {
		h.respondTerminalError(
			c,
			fmt.Errorf("terminal attach mode must be read or write: %w", terminalpkg.ErrUnsupported),
		)
		return
	}
	actor, err := h.bindTerminalHumanClient(c, workspaceID, profileID, request.ClientID, actor)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	ticket, err := service.MintAttachTicket(c.Request.Context(), terminalpkg.AttachTicketBinding{
		WorkspaceID: workspaceID, ProfileID: profileID, TerminalID: terminalID, Mode: string(request.Mode),
	}, actor)
	if err != nil {
		h.respondTerminalError(c, err)
		return
	}
	c.Header(cacheControlHeader, cacheControlNoStore)
	c.Header("Referrer-Policy", "no-referrer")
	c.JSON(http.StatusCreated, gin.H{"ticket": ticket.Token, "expires_at": ticket.ExpiresAt})
}

func (h *BaseHandlers) terminalInfoPayload(c *gin.Context, info terminalpkg.Info) (terminalInfoPayload, error) {
	projection, err := requestedTerminalProjection(c)
	if err != nil {
		return terminalInfoPayload{}, err
	}
	identities, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		return terminalInfoPayload{}, err
	}
	if info.Ended != nil && (!projection.withRun || !h.canReadEnded(c, info)) {
		return terminalInfoPayload{}, endedTerminalHidden()
	}
	return projection.info(info, identities[info.ProfileID].Name), nil
}

func (h *BaseHandlers) terminalInfoPayloads(c *gin.Context, infos []terminalpkg.Info) ([]terminalInfoPayload, error) {
	projection, err := requestedTerminalProjection(c)
	if err != nil {
		return nil, err
	}
	identities, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		return nil, err
	}
	payloads := make([]terminalInfoPayload, 0, len(infos))
	for _, info := range infos {
		if info.Ended != nil && (!projection.withRun || !h.canReadEnded(c, info)) {
			continue
		}
		payloads = append(payloads, projection.info(info, identities[info.ProfileID].Name))
	}
	return payloads, nil
}

func (h *BaseHandlers) terminalListInScope(
	c *gin.Context,
	service terminalpkg.Manager,
	workspaceID string,
	scope store.ReadScope,
) ([]terminalInfoPayload, error) {
	infos, err := service.List(c.Request.Context(), workspaceID, scope)
	if err != nil {
		return nil, err
	}
	return h.terminalInfoPayloads(c, infos)
}
