package core

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/gin-gonic/gin"
)

const cmdPaletteViewFrameEvent = "cmd_palette.view.frame"

func (h *BaseHandlers) OpenCmdPaletteViewSession(c *gin.Context) {
	var body contract.CmdPaletteViewSessionOpenRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, contract.CmdPaletteError{
			Error: cmdPaletteInvalidRequestError, Message: err.Error(),
		})
		return
	}
	workspaceID, ok := h.resolveCmdPaletteWorkspace(c, body.Workspace)
	if !ok {
		return
	}
	profileLens, ok := h.resolveCmdPaletteProfileLens(c, false)
	if !ok {
		return
	}
	service, ok := h.cmdPaletteViewSessionService(c, workspaceID)
	if !ok {
		return
	}
	result, err := service.OpenSession(c.Request.Context(), cmdpalette.ViewSessionOpenRequest{
		ProfileLens:     profileLens,
		Workspace:       workspaceID,
		View:            h.canonicalPaletteViewID(c.Request.Context(), c.Param("id")),
		Args:            body.Args,
		Capabilities:    body.Capabilities,
		AttachmentToken: strings.TrimSpace(c.GetHeader(cmdPaletteClientAttachmentHeader)),
		Owner:           cmdpalette.ViewSessionOwner{Kind: cmdpalette.ViewOwnerPaletteClient},
	})
	if err != nil {
		h.respondCmdPaletteViewSessionError(c, workspaceID, err)
		return
	}
	c.JSON(http.StatusOK, contract.CmdPaletteViewSessionOpenResponse{
		ProfileLens: result.ProfileLens,
		ViewSession: result.Token.ViewSession,
		StreamToken: result.Token.StreamToken,
		FirstFrame:  result.FirstFrame,
	})
}

func (h *BaseHandlers) StreamCmdPaletteViewSession(c *gin.Context) {
	service, ok := h.cmdPaletteViewSessionService(c, "")
	if !ok {
		return
	}
	owner := cmdpalette.ViewSessionOwner{Kind: cmdpalette.ViewOwnerPaletteClient}
	if device, bridged := bridgedViewOwner(c); bridged {
		owner = device
	}
	replay, frames, cancel, err := service.SubscribeSessionFrames(
		c.Request.Context(),
		cmdpalette.SessionToken{
			ViewSession: strings.TrimSpace(c.Param("session")),
			StreamToken: strings.TrimSpace(c.Query("token")),
			Owner:       owner,
		},
	)
	if err != nil {
		h.respondCmdPaletteViewSessionError(c, "", err)
		return
	}
	defer cancel()
	writer, err := PrepareSSE(c)
	if err != nil {
		h.respondCmdPaletteViewSessionError(c, "", err)
		return
	}
	if err := WriteSSEComment(writer, "command palette view session ready"); err != nil {
		h.logSSEWriteFailure(cmdPaletteViewFrameEvent, err)
		return
	}
	if err := WriteSSE(writer, SSEMessage{Name: cmdPaletteViewFrameEvent, Data: replay}); err != nil {
		h.logSSEWriteFailure(cmdPaletteViewFrameEvent, err)
		return
	}
	h.runCmdPaletteViewSessionStream(c.Request.Context(), writer, frames)
}

func (h *BaseHandlers) runCmdPaletteViewSessionStream(
	ctx context.Context,
	writer FlushWriter,
	frames <-chan cmdpalette.ViewFrame,
) {
	keepAlive := newSSEKeepAlive()
	defer keepAlive.Stop()
	for {
		select {
		case <-keepAlive.C:
			if err := WriteSSEComment(writer, sessionStreamKeepAliveComment); err != nil {
				return
			}
		case <-ctx.Done():
			return
		case <-h.StreamDoneChannel():
			return
		case frame, open := <-frames:
			if !open {
				return
			}
			if err := WriteSSE(writer, SSEMessage{Name: cmdPaletteViewFrameEvent, Data: frame}); err != nil {
				h.logSSEWriteFailure(cmdPaletteViewFrameEvent, err)
				return
			}
		}
	}
}

func (h *BaseHandlers) AdmitCmdPaletteViewSessionEvent(c *gin.Context) {
	var body contract.CmdPaletteViewSessionEventRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, contract.CmdPaletteError{
			Error: cmdPaletteInvalidRequestError, Message: err.Error(),
		})
		return
	}
	service, ok := h.cmdPaletteViewSessionService(c, "")
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(c.Param("session"))
	err := service.AdmitEvent(c.Request.Context(), viewSessionControlToken(c, sessionID), cmdpalette.ViewEvent{
		ViewSession: sessionID,
		Handler:     strings.TrimSpace(body.Handler), Args: body.Args,
		Revision: strings.TrimSpace(body.Revision), Seq: body.Seq,
		AckEffects: body.AckEffects, EffectResult: body.EffectResult,
	})
	if err != nil {
		h.respondCmdPaletteViewSessionError(c, "", err)
		return
	}
	c.JSON(http.StatusAccepted, contract.CmdPaletteViewSessionAccepted{Accepted: true})
}

func (h *BaseHandlers) CloseCmdPaletteViewSession(c *gin.Context) {
	service, ok := h.cmdPaletteViewSessionService(c, "")
	if !ok {
		return
	}
	token := viewSessionControlToken(c, strings.TrimSpace(c.Param("session")))
	err := service.CloseSession(c.Request.Context(), token, "")
	if err != nil {
		h.respondCmdPaletteViewSessionError(c, "", err)
		return
	}
	c.JSON(http.StatusOK, contract.CmdPaletteViewSessionClosed{Closed: true})
}

// viewSessionControlToken proves the caller of a view session event or close. A request that a
// controller computer sends through its remote bridge proves the remote device. Any other caller
// proves its client attachment.
func viewSessionControlToken(c *gin.Context, viewSession string) cmdpalette.SessionToken {
	if owner, bridged := bridgedViewOwner(c); bridged {
		return cmdpalette.SessionToken{ViewSession: viewSession, Owner: owner}
	}
	return cmdpalette.SessionToken{
		ViewSession:     viewSession,
		AttachmentToken: strings.TrimSpace(c.GetHeader(cmdPaletteClientAttachmentHeader)),
		Owner:           cmdpalette.ViewSessionOwner{Kind: cmdpalette.ViewOwnerPaletteClient},
	}
}

// bridgedViewOwner returns the remote device owner of a request from a controller bridge. A hosted
// browser registers its own client on this daemon, so it keeps the client attachment proof.
func bridgedViewOwner(c *gin.Context) (cmdpalette.ViewSessionOwner, bool) {
	return remoteDeviceViewOwner(remotehost.PrincipalFromContext(c.Request.Context()))
}

// remoteDeviceViewOwner maps an authenticated remote principal to its panel view owner. Only a
// controller device qualifies: a local caller has no principal and a hosted browser has a client.
func remoteDeviceViewOwner(principal remotehost.Principal, remote bool) (cmdpalette.ViewSessionOwner, bool) {
	if !remote || principal.Browser || strings.TrimSpace(string(principal.DeviceID)) == "" {
		return cmdpalette.ViewSessionOwner{}, false
	}
	return cmdpalette.RemoteDeviceViewOwner(string(principal.DeviceID)), true
}

func (h *BaseHandlers) respondCmdPaletteViewSessionError(
	c *gin.Context,
	workspaceID cmdpalette.WorkspaceID,
	err error,
) {
	status, code := cmdPaletteViewSessionStatus(err)
	addWorkspaceAttr(c, status, string(workspaceID))
	c.JSON(FailureStatus(c, status, err), contract.CmdPaletteError{Error: code, Message: err.Error()})
}

func (h *BaseHandlers) cmdPaletteViewSessionService(
	c *gin.Context,
	workspaceID cmdpalette.WorkspaceID,
) (cmdpalette.ViewSessionService, bool) {
	service, ok := h.CmdPalette.(cmdpalette.ViewSessionService)
	if !ok {
		h.respondCmdPaletteViewSessionError(
			c,
			workspaceID,
			errors.New("cmd palette view session service is unavailable"),
		)
		return nil, false
	}
	return service, true
}
