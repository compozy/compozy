package core

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

// HandleListSessionInputs returns authoritative daemon-owned pending input.
func (h *BaseHandlers) HandleListSessionInputs(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	inputs, err := h.Sessions.ListPendingInputs(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	payloads := make([]contract.SessionInputPayload, 0, len(inputs))
	for _, input := range inputs {
		payloads = append(payloads, SessionInputPayloadFromSession(input))
	}
	summary, err := h.Sessions.InputQueueSummary(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionInputListResponse{
		Inputs: payloads,
		Queue:  &contract.SessionQueueSummaryPayload{Entries: len(inputs), Cap: summary.Cap},
	})
}

func (h *BaseHandlers) HandleClearSessionInputs(c *gin.Context) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return
	}
	expected, err := expectedQueuedIDs(c.Request.URL.RawQuery)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	result, err := h.Sessions.ClearPendingInputs(c.Request.Context(), sessionID, caller, expected...)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, SessionInputClearPayload(result))
}

// A 400 response exposes Error() verbatim. Keep request fragments in the cause only.
type queueClearParseError struct {
	message string
	cause   error
}

func (e queueClearParseError) Error() string { return e.message }
func (e queueClearParseError) Unwrap() error { return e.cause }

func expectedQueuedIDs(rawQuery string) ([]string, error) {
	// URL.Query silently drops malformed parameters. Never downgrade a bad guard to an unconditional clear.
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, queueClearParseError{message: "invalid queue clear query", cause: err}
	}
	values, present := query["expected_queued_ids"]
	if !present {
		return nil, nil
	}
	const invalidArray = "expected_queued_ids must be a JSON array of queue entry IDs"
	if len(values) != 1 {
		return nil, errors.New(invalidArray)
	}
	var ids []string
	if err := json.Unmarshal([]byte(values[0]), &ids); err != nil {
		return nil, queueClearParseError{message: invalidArray, cause: err}
	}
	if ids == nil {
		return nil, errors.New(invalidArray)
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; duplicate || strings.TrimSpace(id) == "" {
			return nil, errors.New("expected_queued_ids must contain unique nonempty IDs")
		}
		seen[id] = struct{}{}
	}
	return ids, nil
}

func SessionInputClearPayload(result session.ClearPendingInputsResult) contract.SessionInputClearResponse {
	payload := contract.SessionInputClearResponse{
		Inputs:       make([]contract.SessionInputPayload, 0, len(result.Inputs)),
		ClearedCount: result.ClearedCount, QueueGeneration: result.QueueGeneration,
	}
	for _, input := range result.Inputs {
		payload.Inputs = append(payload.Inputs, SessionInputPayloadFromSession(input))
	}
	return payload
}

// HandleReplaceSessionInput atomically replaces one queued input.
func (h *BaseHandlers) HandleReplaceSessionInput(c *gin.Context) {
	sessionID, entryID, ok := h.requireSessionInputRoute(c)
	if !ok {
		return
	}
	var request contract.ReplaceSessionInputRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{cause: err})
		return
	}
	if err := request.Validate(); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return
	}
	input, err := h.Sessions.ReplacePendingInput(
		c.Request.Context(),
		sessionID,
		entryID,
		session.ReplacePendingInputOpts{
			Text: request.Text, MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
			AllowCommands: true,
			Caller:        caller,
		},
	)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionInputResponse{Input: SessionInputPayloadFromSession(input)})
}

// HandlePromoteSessionInput atomically promotes queued input to steering.
func (h *BaseHandlers) HandlePromoteSessionInput(c *gin.Context) {
	sessionID, entryID, ok := h.requireSessionInputRoute(c)
	if !ok {
		return
	}
	var request contract.PromoteSessionInputRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{cause: err})
		return
	}
	if err := request.Validate(); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	caller, err := h.PromptCallerForWorkspace(c, c.Param("workspace_id"))
	if err != nil {
		h.respondError(c, http.StatusForbidden, err)
		return
	}
	result, err := h.Sessions.PromotePendingInputToSteer(
		c.Request.Context(),
		sessionID,
		entryID,
		session.PromotePendingInputOpts{
			Text: request.Text, MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
			ExpectedTurnID: request.ExpectedTurnID, AllowCommands: true, Caller: caller,
		},
	)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	RespondPromptResult(c, result, h.MaskInternalErrors)
}

// SessionInputPayloadFromSession maps daemon state into the public contract.
func SessionInputPayloadFromSession(input session.PendingInput) contract.SessionInputPayload {
	payload := contract.SessionInputPayload{
		HeldReason: input.HeldReason, HeldInstanceID: input.HeldInstanceID,
		Held: input.Held, HeldUntil: input.HeldUntil,
		ID: input.ID, SessionID: input.SessionID, MessageID: input.MessageID,
		Origin:         storedPromptOriginPayload(input.Origin),
		SyntheticKind:  input.SyntheticKind,
		IdempotencyKey: input.IdempotencyKey, TargetTurnID: input.TargetTurnID,
		Status: contract.SessionInputStatus(input.Status), Mode: contract.PromptMode(input.Mode),
		OwnerKind: input.OwnerKind, OwnerID: input.OwnerID,
		Delivery: contract.PromptDelivery(input.Delivery), Text: input.Text,
		SteerDelivery:   input.SteerDelivery,
		QueueGeneration: input.QueueGeneration, EnqueuedAt: input.EnqueuedAt,
		CoalescedWakes: input.CoalescedWakes,
	}
	if input.Runtime != nil {
		payload.Runtime = contract.PromptRuntimeSelectionPayloadFromSelection(input.Runtime)
	}
	payload.BrowserAnnotations = input.BrowserAnnotations
	payload.Attachments = contract.PromptAttachmentRefsFromMeta(input.Attachments)
	for _, invocation := range input.SkillInvocations {
		payload.SkillInvocations = append(payload.SkillInvocations, contract.SessionSkillInvocationPayload{
			CommandID: invocation.Ref.CommandID, Token: invocation.Token, Name: invocation.Ref.Name,
			Source: contract.SessionCommandSource{
				Kind: invocation.Ref.Source.Kind, ID: invocation.Ref.Source.ID,
				Key: invocation.Ref.Source.Key, Scope: invocation.Ref.Source.Scope,
				Origin: invocation.Ref.Source.Origin,
			},
			Start: invocation.Start, End: invocation.End,
		})
	}
	for _, item := range input.Mentions {
		payload.Mentions = append(payload.Mentions, contract.SessionInputMentionPayload{
			Kind: contract.SessionMentionKind(item.Kind), Token: item.Token, Target: item.Target,
			Label: item.Label, Start: item.Start, End: item.End,
		})
	}
	return payload
}

func (h *BaseHandlers) requireSessionInputRoute(c *gin.Context) (string, string, bool) {
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return "", "", false
	}
	entryID := strings.TrimSpace(c.Param("queue_entry_id"))
	if entryID == "" {
		h.respondError(c, http.StatusBadRequest, invalidPromptRequestError{})
		return "", "", false
	}
	return sessionID, entryID, true
}
