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

func (h *BaseHandlers) browserRemoteLimits(ctx context.Context) (config.BrowserRemoteConfig, error) {
	active, err := h.activeConfig(ctx)
	if err != nil {
		return config.BrowserRemoteConfig{}, err
	}
	return active.Browser.Remote, nil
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
	var remoteLimits config.BrowserRemoteConfig
	_, remote := remotehost.PrincipalFromContext(ctx)
	if remote {
		remoteLimits, err = h.browserRemoteLimits(ctx)
		if err != nil {
			browserError(c, err)
			return
		}
	}
	window := wire.NewFrameWindow(cancel)
	pending, err := h.Browser.PrepareStream(ctx, actor, c.Param("tab_id"), c.Query("ticket"), window)
	if err != nil {
		browserError(c, err)
		return
	}
	limits, err := bindBrowserViewer(ctx, pending.Mode(), remoteLimits, cancel)
	if err != nil {
		browserError(c, err)
		return
	}
	window.Pause(c.Query("paused") == trueValue)
	up := websocket.Upgrader{HandshakeTimeout: 10 * time.Second, CheckOrigin: h.browserOriginAllowed}
	conn, err := up.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	stream, err := pending.Start(ctx)
	if err != nil {
		if errors.Is(err, &browser.Error{Code: browser.ErrorCodeTabShownElsewhere}) {
			closeReplacedBrowser(c, conn)
		}
		recordBrowserCloseError(c, errors.Join(err, conn.Close()))
		return
	}
	defer func() {
		recordBrowserCloseError(c, stream.Close(context.WithoutCancel(ctx)))
	}()
	stream.SetRemote(remote)
	stream.SetCaptureLimits(limits.MaxWidth, limits.MaxQuality, limits.MaxFPS)
	conn.SetReadLimit(1 << 20)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		readBrowserInput(ctx, conn, stream, window, cancel)
	}()
	defer func() {
		cancel()
		select {
		case <-stream.Replaced():
			closeReplacedBrowser(c, conn)
		default:
		}
		recordBrowserCloseError(c, conn.Close())
		<-done
	}()
	writeBrowserFrames(ctx, conn, stream, window)
}

func bindBrowserViewer(
	ctx context.Context,
	mode string,
	remoteLimits config.BrowserRemoteConfig,
	cancel context.CancelFunc,
) (config.BrowserRemoteConfig, error) {
	limits, err := remotehost.BindBrowserViewer(
		ctx,
		mode,
		config.BrowserRemoteConfig{
			Enabled:    true,
			MaxFPS:     browser.DefaultStreamFPS,
			MaxQuality: browser.DefaultStreamQuality,
		},
		remoteLimits,
		func(int, string) { cancel() },
	)
	if err != nil || limits.MaxFPS <= 0 || limits.MaxQuality <= 0 {
		return config.BrowserRemoteConfig{}, browserDenied(browser.ErrorCodeRemoteScopeDenied)
	}
	return limits, nil
}

func closeReplacedBrowser(c *gin.Context, conn *websocket.Conn) {
	reason := websocket.FormatCloseMessage(websocket.CloseNormalClosure, string(browser.ErrorCodeTabShownElsewhere))
	recordBrowserCloseError(c, conn.WriteControl(websocket.CloseMessage, reason, time.Now().Add(time.Second)))
}

func readBrowserInput(
	ctx context.Context,
	conn *websocket.Conn,
	stream *browser.Stream,
	window *wire.FrameWindow,
	cancel context.CancelFunc,
) {
	q := newBrowserInputQueue(ctx)
	done := make(chan struct{})
	go func() { defer close(done); defer cancel(); q.run(ctx, stream) }()
	defer func() { cancel(); q.stop(); <-done }()
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil || kind != websocket.TextMessage {
			return
		}
		if err := q.receive(
			stream,
			window,
			data,
			time.Now(),
		); err != nil &&
			!errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
			return
		}
	}
}

func writeBrowserFrames(ctx context.Context, conn *websocket.Conn, stream *browser.Stream, window *wire.FrameWindow) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	still := time.NewTimer(0)
	defer still.Stop()
	for {
		var capture, deadline <-chan time.Time
		work, cancel := context.WithTimeout(ctx, 5*time.Second)
		delay, active, err := stream.CaptureDelay(work)
		cancel()
		if err != nil {
			return
		}
		if active {
			timer.Reset(delay)
			capture = timer.C
		} else {
			timer.Stop()
		}
		if at, ok := window.StillAt(); ok {
			still.Reset(time.Until(at))
			deadline = still.C
		}
		var messages []wire.Message
		select {
		case <-ctx.Done():
			return
		case <-stream.Done():
			return
		case <-stream.Replaced():
			return
		case <-window.WriterReady():
			messages, err = window.Next(time.Now())
		case <-deadline:
			messages, err = window.Next(time.Now())
		case <-capture:
			frameCtx, stop := context.WithTimeout(ctx, 5*time.Second)
			messages, err = stream.Next(frameCtx, time.Now())
			stop()
		}
		if err != nil || writeBrowserMessages(conn, messages, stream) != nil {
			return
		}
	}
}

func writeBrowserMessages(conn *websocket.Conn, messages []wire.Message, stream *browser.Stream) error {
	for _, msg := range messages {
		kind := websocket.TextMessage
		if msg.Binary {
			kind = websocket.BinaryMessage
		}
		if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		if err := conn.WriteMessage(kind, msg.Data); err != nil {
			return err
		}
		if msg.Binary && len(msg.Data) > 0 {
			stream.RecordSent(msg.Data, time.Now())
		}
	}
	return nil
}
