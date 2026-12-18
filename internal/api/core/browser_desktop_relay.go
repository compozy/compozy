package core

import (
	"context"
	"io"

	"github.com/coder/websocket"
	"github.com/compozy/compozy/internal/browser"
	"github.com/gin-gonic/gin"
)

type desktopRelayService interface {
	ServeDesktopRelay(context.Context, browser.Actor, string, io.ReadWriteCloser) error
}

// DesktopRelay is registered only on the local Unix socket.
func (h *BaseHandlers) DesktopRelay(c *gin.Context) {
	actor, err := h.browserActor(c, "desktop-relay")
	if err != nil {
		browserError(c, err)
		return
	}
	svc, ok := h.Browser.(desktopRelayService)
	if !ok || !actor.IsOperator || actor.ID != "operator" || c.Query("ticket") == "" {
		browserError(c, browserDenied(browser.ErrorCodeOperatorOnly))
		return
	}
	ctx := c.Request.Context()
	if c.Query("replace") == "true" {
		ctx = browser.WithRelayReplacement(ctx)
	}
	ws, err := websocket.Accept(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer func() {
		if err := ws.CloseNow(); err != nil {
			_ = c.Error(err)
		}
	}()
	conn := websocket.NetConn(ctx, ws, websocket.MessageText)
	ws.SetReadLimit(64 << 20)
	if err := svc.ServeDesktopRelay(ctx, actor, c.Query("ticket"), conn); err != nil {
		_ = ws.Close(websocket.StatusPolicyViolation, "Relay connection rejected")
	}
}
