package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/gin-gonic/gin"
)

// PromptDispatch owns the delivery context for one accepted prompt response.
// Its lifecycle ends when a response writer finishes or disconnects.
type PromptDispatch struct {
	seeds          []transcript.UIMessagePart
	sessionID      string
	result         session.SendPromptResult
	cancelDelivery context.CancelFunc
}

type invalidPromptRequestError struct {
	cause error
}

func (e invalidPromptRequestError) Error() string {
	return "invalid request payload"
}

func (e invalidPromptRequestError) Unwrap() error {
	return e.cause
}

// DispatchSessionPrompt validates and dispatches one authenticated prompt with
// its detached execution and request-bound delivery lifetimes.
func (h *BaseHandlers) DispatchSessionPrompt(c *gin.Context) (*PromptDispatch, bool) {
	var request contract.SendPromptRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.Logger.Debug("api: decode prompt request failed", "transport", h.transportName(), "error", err)
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{cause: err})
		return nil, false
	}

	input, err := contract.ExtractPromptInputWithAttachmentLimit(
		request,
		h.Config.Session.Attachments.MaxFilesPerPrompt,
	)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return nil, false
	}
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return nil, false
	}
	if !h.admitMobilePromptAttachments(c, sessionID, input.Attachments) {
		return nil, false
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return nil, false
	}
	origin, err := h.sessionPromptOrigin(c, c.Param("workspace_id"), sessionID, request, input)
	if err != nil {
		h.respondPromptOriginError(c, err)
		return nil, false
	}

	// Capture the previous entry before SendPrompt can append the new user message.
	var seeds []transcript.UIMessagePart
	if c.GetHeader("Accept") != gin.MIMEJSON && !strings.EqualFold(strings.TrimSpace(c.Query("format")), "raw") {
		page, readErr := h.Sessions.TranscriptPage(c.Request.Context(), sessionID, transcript.PageQuery{Limit: 1})
		if readErr == nil && len(page.Entries) > 0 {
			seeds = page.Entries[len(page.Entries)-1].Message.Parts
		}
	}
	deliveryContext, cancelDelivery := context.WithCancel(c.Request.Context())
	result, err := h.Sessions.SendPrompt(
		context.WithoutCancel(c.Request.Context()),
		sessionID,
		session.SendPromptOpts{
			BrowserAnnotations: input.BrowserAnnotations,
			Message:            input.Message,
			MessageID:          input.MessageID,
			IdempotencyKey:     input.IdempotencyKey,
			Mode:               session.BusyInputMode(request.Mode),
			ExpectedTurnID:     request.ExpectedTurnID,
			Runtime:            PromptRuntimeSelectionFromPayload(request.Runtime),
			RuntimeSnapshot:    len(request.Messages) > 0,
			Attachments:        contract.AttachmentMetaFromRefs(input.Attachments),
			DeliveryContext:    deliveryContext,
			Caller:             caller,
			// Slash commands stay operator ingress; agent-session callers send their text verbatim.
			AllowCommands: strings.EqualFold(strings.TrimSpace(caller.Kind), "human"),
			Origin:        origin,
			Supersede:     request.Supersede,
		},
	)
	if err != nil {
		cancelDelivery()
		if side, ok := errors.AsType[*session.SidePromptError](err); ok {
			h.respondDeriveError(c, StatusForSessionError(err), DeriveFailure(err, side.Result))
			return nil, false
		}
		h.respondSessionPromptError(c, err)
		return nil, false
	}
	return &PromptDispatch{seeds: seeds, sessionID: sessionID, result: result, cancelDelivery: cancelDelivery}, true
}

func (h *BaseHandlers) respondSessionPromptError(c *gin.Context, err error) {
	status := StatusForSessionError(err)
	normalized := normalizeErrorStatus(status, err, h.MaskInternalErrors)
	_, hostedBindFailure := errors.AsType[*session.HostedMCPReadinessError](err)
	_, providerStartFailure := errors.AsType[*session.ProviderStartError](err)
	if normalized.status == http.StatusInternalServerError || requestTimedOut(status, err) ||
		hostedBindFailure || providerStartFailure {
		if restart := h.runtimeRestartStatus(c.Request.Context()); restart != nil {
			h.logServerError(c, status, err)
			guidance := "Restart the daemon before you send another message."
			if !restart.ReplacementAvailable {
				guidance = "Reinstall CompozyOS, then restart the daemon."
			}
			respondErrorWithGuidance(c, status, err, h.MaskInternalErrors, guidance)
			return
		}
	}
	h.respondError(c, status, err)
}

// RespondPromptV1 writes the AI SDK v1 stream or the prompt admission result.
func (h *BaseHandlers) RespondPromptV1(c *gin.Context, dispatch *PromptDispatch) {
	defer dispatch.cancelDelivery()
	result := dispatch.result
	resultOnly := c.GetHeader("Accept") == gin.MIMEJSON
	if resultOnly {
		result.TargetSessionID = cmp.Or(result.TargetSessionID, dispatch.sessionID)
	}
	if resultOnly || result.Events == nil {
		RespondPromptResult(c, result, h.MaskInternalErrors)
		return
	}
	turnID, err := AcceptedPromptStreamTurnID(result)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}

	c.Header("x-vercel-ai-ui-message-stream", "v1")
	writer, err := PrepareSSE(c)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	encoder := NewPromptStreamEncoder(h.Now)
	encoder.SetSessionID(dispatch.sessionID)
	encoder.SeedUnresolvedTools(dispatch.seeds)
	dispatch.seeds = nil
	if err := encoder.Start(writer, turnID); err != nil {
		h.Logger.Debug("api: prompt stream start failed", "transport", h.transportName(), "error", err)
		return
	}
	DeliverPromptEventStream(
		c.Request.Context(), h.StreamDoneChannel(), result.Events, dispatch.cancelDelivery, encoder, writer,
	)
}

// RespondPromptRaw writes an accepted prompt as raw ACP event frames or its
// non-streaming prompt-result envelope.
func (h *BaseHandlers) RespondPromptRaw(c *gin.Context, dispatch *PromptDispatch) {
	defer dispatch.cancelDelivery()
	if dispatch.result.Events == nil {
		RespondPromptResult(c, dispatch.result, h.MaskInternalErrors)
		return
	}

	writer, err := PrepareSSE(c)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	keepAlive := newSSEKeepAlive()
	defer keepAlive.Stop()
	for {
		select {
		case <-keepAlive.C:
			if err := WriteSSEComment(writer, sessionStreamKeepAliveComment); err != nil {
				return
			}
		case <-c.Request.Context().Done():
			return
		case <-h.StreamDoneChannel():
			return
		case event, ok := <-dispatch.result.Events:
			if !ok {
				return
			}
			if err := WriteSSE(
				writer,
				SSEMessage{Name: event.Type, Data: AgentEventPayloadFromEvent(event)},
			); err != nil {
				return
			}
		}
	}
}

// DispatchSessionSteer validates and dispatches one detached steering command.
func (h *BaseHandlers) DispatchSessionSteer(c *gin.Context) (session.SendPromptResult, bool) {
	var request contract.SteerPromptRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.Logger.Debug("api: decode steer request failed", "transport", h.transportName(), "error", err)
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{cause: err})
		return session.SendPromptResult{}, false
	}
	request.Attachments = request.PromptAttachments()
	if err := request.Validate(); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return session.SendPromptResult{}, false
	}
	if err := contract.ValidatePromptAttachments(
		request.Attachments,
		h.Config.Session.Attachments.MaxFilesPerPrompt,
	); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return session.SendPromptResult{}, false
	}
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return session.SendPromptResult{}, false
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return session.SendPromptResult{}, false
	}
	result, err := h.Sessions.SteerPrompt(
		context.WithoutCancel(c.Request.Context()),
		sessionID,
		session.SteerPromptOpts{
			BrowserAnnotations: request.BrowserAnnotations,
			Message:            request.Text, MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
			Attachments:    contract.AttachmentMetaFromRefs(request.Attachments),
			ExpectedTurnID: request.ExpectedTurnID, AllowCommands: true, Caller: caller,
		},
	)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return session.SendPromptResult{}, false
	}
	return result, true
}
