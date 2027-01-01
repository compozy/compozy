package core

import (
	"net/http"

	"github.com/coder/websocket"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) nativeAppTicket(c *gin.Context) {
	if !localNativeCaller(c) || nativeAppAgent(c) || h.NativeApps == nil {
		nativeAppFailure(c, nativeapps.Denied())
		return
	}
	var client nativeapps.RelayClient
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	actor, err := h.browserActor(c, "relay-ticket")
	if err != nil || !actor.IsOperator || c.ShouldBindJSON(&client) != nil {
		nativeAppFailure(c, nativeapps.Denied())
		return
	}
	ticket, err := h.NativeApps.IssueTicket(actor.ProfileID, client)
	if err != nil {
		nativeAppFailure(c, err)
		return
	}
	c.JSON(http.StatusCreated, ticket)
}
func (h *BaseHandlers) nativeAppRelay(c *gin.Context) {
	if !localNativeCaller(c) || nativeAppAgent(c) || h.NativeApps == nil || !h.NativeApps.Redeem(c.Query("ticket")) {
		nativeAppFailure(c, nativeapps.Denied())
		return
	}
	ws, err := websocket.Accept(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() { recordBrowserCloseError(c, ws.CloseNow()) }()
	if err := h.NativeApps.Serve(c.Request.Context(), ws); err != nil {
		recordBrowserCloseError(c, ws.Close(websocket.StatusGoingAway, "Desktop relay closed"))
	}
}
