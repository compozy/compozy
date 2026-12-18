package core

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func (h *BaseHandlers) browserOriginAllowed(r *http.Request) bool {
	if token, ok := AppTokenFromContext(r.Context()); ok {
		// App-token middleware validates the origin and binds the stream to token revocation.
		origin := r.Header.Get("Origin")
		return token.ID != "" && token.RevokedAt.IsZero() &&
			(origin == "" || slices.Contains(token.Origins, origin) || h.terminalRequestAllowed(r))
	}
	return h.terminalRequestAllowed(r)
}

func (h *BaseHandlers) StreamBrowser(c *gin.Context) {
	if !h.browserOriginAllowed(c.Request) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if h.Browser == nil {
		browserError(c, browserDenied(browser.ErrorCodeDisabled))
		return
	}
	actor, err := h.browserActor(c, "stream")
	if err != nil {
		browserError(c, err)
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	window := wire.NewFrameWindow(cancel)
	stream, err := h.Browser.Attach(ctx, actor, c.Param("tab_id"), c.Query("ticket"), window)
	if err != nil {
		browserError(c, err)
		return
	}
	defer func() {
		if err := stream.Close(context.WithoutCancel(ctx)); err != nil {
			_ = c.Error(err)
		}
	}()
	limits, err := remotehost.BindBrowserViewer(
		ctx,
		stream.Mode(),
		config.BrowserRemoteConfig{Enabled: true, MaxFPS: 12, MaxQuality: 80},
		h.Config.Browser.Remote,
		func(int, string) { cancel() },
	)
	if err != nil || limits.MaxFPS <= 0 || limits.MaxQuality <= 0 {
		browserError(c, browserDenied(browser.ErrorCodeRemoteScopeDenied))
		return
	}
	stream.SetCaptureLimits(limits.MaxWidth, limits.MaxQuality)
	up := websocket.Upgrader{HandshakeTimeout: 10 * time.Second, CheckOrigin: h.browserOriginAllowed}
	conn, err := up.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		readBrowserInput(ctx, conn, stream)
	}()
	defer func() {
		cancel()
		if err := conn.Close(); err != nil {
			_ = c.Error(err)
		}
		<-done
	}()
	writeBrowserFrames(ctx, conn, stream, limits.MaxFPS)
}

func readBrowserInput(ctx context.Context, conn *websocket.Conn, stream *browser.Stream) {
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage {
			return
		}
		if err := stream.Handle(ctx, data); err != nil {
			if !errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
				return
			}
		}
	}
}

func writeBrowserFrames(ctx context.Context, conn *websocket.Conn, stream *browser.Stream, maxFPS int) {
	ticker := time.NewTicker(time.Second / time.Duration(maxFPS))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			frameCtx, stop := context.WithTimeout(ctx, 5*time.Second)
			messages, err := stream.Next(frameCtx, now)
			stop()
			if err != nil {
				return
			}
			for _, msg := range messages {
				kind := websocket.TextMessage
				if msg.Binary {
					kind = websocket.BinaryMessage
				}
				if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
					return
				}
				if err := conn.WriteMessage(kind, msg.Data); err != nil {
					return
				}
			}
		}
	}
}
