package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
)

const (
	componentLiveFrameEvent     = "component.live.frame"
	componentLiveClosedEvent    = "component.live.closed"
	componentLiveInvalidRequest = "invalid_request"
)

type componentLiveService interface {
	OpenLive(context.Context, *session.Info, string, string) (cmdpalette.ViewSessionOpenResult, error)
	LiveFrame(context.Context, *session.Info, cmdpalette.ViewFrame) contract.SessionComponentLiveFrame
	SubscribeLive(
		context.Context, components.LiveReference,
	) (cmdpalette.ViewFrame, <-chan cmdpalette.ViewFrame, func(), func() string, error)
	AdmitLiveEvent(context.Context, components.LiveReference, cmdpalette.ViewEvent) error
	CloseLive(context.Context, components.LiveReference) error
}

func (h *BaseHandlers) OpenSessionComponentLive(c *gin.Context) {
	info, _, ok := h.componentActionSession(c)
	if !ok {
		return
	}
	service, ok := h.componentLiveService(c)
	if !ok {
		return
	}
	owners, err := h.profileOwnerIdentities(c.Request.Context())
	if err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	result, err := service.OpenLive(
		c.Request.Context(),
		info,
		c.Param(componentBlockIDParam),
		owners[info.ProfileID].Name,
	)
	if err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	c.Header(cacheControlHeader, cacheControlNoStore)
	c.JSON(http.StatusOK, contract.OpenSessionComponentLiveResponse{
		ViewSession: result.Token.ViewSession, StreamToken: result.Token.StreamToken,
		LiveToken: result.Token.LiveToken, FirstFrame: service.LiveFrame(c.Request.Context(), info, result.FirstFrame),
	})
}

func (h *BaseHandlers) StreamSessionComponentLive(c *gin.Context) {
	info, ok := h.componentSession(c, false)
	if !ok {
		return
	}
	service, ok := h.componentLiveService(c)
	if !ok {
		return
	}
	ref := componentLiveReference(c, info.ID)
	ref.StreamToken = strings.TrimSpace(c.Query("token"))
	replay, frames, cancel, closeReason, err := service.SubscribeLive(c.Request.Context(), ref)
	if err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	defer cancel()
	writer, err := PrepareSSE(c)
	if err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	ctx := c.Request.Context()
	writeFrame := func(frame cmdpalette.ViewFrame) error {
		return WriteSSE(writer, SSEMessage{Name: componentLiveFrameEvent, Data: service.LiveFrame(ctx, info, frame)})
	}
	if err := writeFrame(replay); err != nil {
		h.logSSEWriteFailure(componentLiveFrameEvent, err)
		return
	}
	h.runComponentLiveStream(ctx, writer, frames, closeReason, writeFrame)
}

func (h *BaseHandlers) runComponentLiveStream(
	ctx context.Context, writer FlushWriter, frames <-chan cmdpalette.ViewFrame, closeReason func() string,
	writeFrame func(cmdpalette.ViewFrame) error,
) {
	heartbeat := time.NewTicker(eventStreamPingInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.StreamDoneChannel():
			return
		case <-heartbeat.C:
			if err := WriteSSEComment(writer, sessionStreamKeepAliveComment); err != nil {
				h.logSSEWriteFailure(componentLiveFrameEvent, err)
				return
			}
		case frame, open := <-frames:
			if !open {
				if reason := closeReason(); reason != "" {
					h.writeComponentLiveClosed(writer, reason)
				}
				return
			}
			if err := writeFrame(frame); err != nil {
				h.logSSEWriteFailure(componentLiveFrameEvent, err)
				return
			}
		}
	}
}

func (h *BaseHandlers) writeComponentLiveClosed(writer FlushWriter, reason string) {
	if err := WriteSSE(writer, SSEMessage{
		Name: componentLiveClosedEvent, Data: contract.SessionComponentLiveClosedEvent{Reason: reason},
	}); err != nil {
		h.logSSEWriteFailure(componentLiveClosedEvent, err)
	}
}

func (h *BaseHandlers) AdmitSessionComponentLiveEvent(c *gin.Context) {
	info, _, ok := h.componentActionSession(c)
	if !ok {
		return
	}
	service, ok := h.componentLiveService(c)
	if !ok {
		return
	}
	const maxLiveEventBytes = 64 << 10
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLiveEventBytes)
	var body contract.SessionComponentLiveEventRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		c.JSON(
			http.StatusBadRequest,
			contract.ErrorPayload{Code: componentLiveInvalidRequest, Error: "Invalid live event."},
		)
		return
	}
	err := service.AdmitLiveEvent(c.Request.Context(), componentLiveReference(c, info.ID), cmdpalette.ViewEvent{
		Handler: body.Handler, Args: body.Args, Revision: body.Revision, Seq: body.Seq,
		AckEffects: body.AckEffects, EffectResult: body.EffectResult,
	})
	if err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, contract.SessionComponentLiveEventResponse{Accepted: true})
}

func (h *BaseHandlers) CloseSessionComponentLive(c *gin.Context) {
	info, _, ok := h.componentActionSession(c)
	if !ok {
		return
	}
	service, ok := h.componentLiveService(c)
	if !ok {
		return
	}
	if err := service.CloseLive(c.Request.Context(), componentLiveReference(c, info.ID)); err != nil {
		h.respondComponentLiveError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.CloseSessionComponentLiveResponse{Closed: true})
}

func (h *BaseHandlers) componentLiveService(c *gin.Context) (componentLiveService, bool) {
	service, ok := h.SessionComponents.(componentLiveService)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("component live runtime unavailable"))
	}
	return service, ok
}

func componentLiveReference(c *gin.Context, sessionID string) components.LiveReference {
	return components.LiveReference{
		SessionID: sessionID, BlockID: c.Param(componentBlockIDParam), ViewSession: c.Param("view_session"),
		LiveToken: strings.TrimSpace(c.GetHeader(contract.SessionComponentLiveTokenHeader)),
	}
}

func (h *BaseHandlers) respondComponentLiveError(c *gin.Context, err error) {
	for _, failure := range []struct {
		err     error
		status  int
		code    string
		message string
	}{
		{components.ErrActionBlockNotFound, http.StatusNotFound, components.ErrActionBlockNotFound.Error(),
			"Component block not found."},
		{cmdpalette.ErrLiveViewNotFound, http.StatusNotFound, cmdpalette.ErrLiveViewNotFound.Error(),
			"Component live session not found."},
		{components.ErrComponentNotLive, http.StatusConflict, components.ErrComponentNotLive.Error(),
			"The component is unavailable for live updates."},
		{
			extensionpkg.ErrComponentExtensionInactive, http.StatusConflict,
			extensionpkg.ErrComponentExtensionInactive.Error(), "The extension is inactive.",
		},
		{
			cmdpalette.ErrViewSessionForbidden, http.StatusForbidden,
			"component_live_forbidden", "Invalid component live token.",
		},
		{cmdpalette.ErrViewSessionGone, http.StatusGone, "component_live_closed", "The component live session closed."},
		{cmdpalette.ErrViewEventRevisionStale, http.StatusConflict, components.ErrActionStale.Error(),
			"The component has updated. Read the current frame and try again."},
		{cmdpalette.ErrViewBusy, http.StatusConflict, "component_live_busy", "A live event is already in flight."},
		{cmdpalette.ErrLiveViewLimit, http.StatusTooManyRequests, cmdpalette.ErrLiveViewLimit.Error(),
			"The session has reached its live component limit."},
		{cmdpalette.ErrViewEventInvalid, http.StatusBadRequest, componentLiveInvalidRequest, "Invalid live event."},
		{cmdpalette.ErrViewEventSeqNotIncreasing, http.StatusBadRequest, componentLiveInvalidRequest,
			"The live event sequence must increase."},
	} {
		if errors.Is(err, failure.err) {
			c.JSON(failure.status, contract.ErrorPayload{Code: failure.code, Error: failure.message})
			return
		}
	}
	h.respondError(c, http.StatusServiceUnavailable, err)
}
