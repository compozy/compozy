package acp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"go.opentelemetry.io/otel/trace"
)

func tokenUsageFromPromptResponse(turnID string, usage *wireUsage) TokenUsage {
	if usage == nil {
		return TokenUsage{TurnID: turnID}
	}
	return TokenUsage{
		TurnID:           turnID,
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		TotalTokens:      usage.TotalTokens,
		ThoughtTokens:    usage.ThoughtTokens,
		CacheReadTokens:  usage.CachedReadTokens,
		CacheWriteTokens: usage.CachedWriteTokens,
		Timestamp:        timeNowUTC(),
	}
}

func tokenUsageFromUsageUpdate(turnID string, update wireUsageUpdate) TokenUsage {
	var amount *float64
	var currency *string
	if update.Cost != nil {
		amount = update.Cost.Amount
		currency = update.Cost.Currency
	}
	return TokenUsage{
		TurnID:       turnID,
		Meta:         decodeUsageMeta(update.Meta),
		ContextUsed:  update.Used,
		ContextSize:  update.Size,
		CostAmount:   amount,
		CostCurrency: currency,
		Timestamp:    timeNowUTC(),
	}
}

func requestError(err error) *acpsdk.RequestError {
	if err == nil {
		return nil
	}
	if requestErr, ok := errors.AsType[*acpsdk.RequestError](err); ok {
		return requestErr
	}
	if data, ok := toolErrorRequestData(err); ok {
		return acpsdk.NewInternalError(data)
	}
	if errors.Is(err, ErrPermissionDenied) || errors.Is(err, ErrInvalidPath) ||
		errors.Is(err, ErrPathOutsideWorkspace) {
		return acpsdk.NewInvalidParams(map[string]any{EventTypeError: err.Error()})
	}
	return acpsdk.NewInternalError(map[string]any{EventTypeError: err.Error()})
}

func toolErrorRequestData(err error) (map[string]any, bool) {
	if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok && toolErr != nil {
		data := map[string]any{
			EventTypeError: err.Error(),
			"tool_code":    string(toolErr.Code),
		}
		if string(toolErr.ToolID) != "" {
			data["tool_id"] = string(toolErr.ToolID)
		}
		if len(toolErr.ReasonCodes) > 0 {
			data["reason_codes"] = reasonCodesAsStrings(toolErr.ReasonCodes)
		}
		return data, true
	}
	if validation, ok := errors.AsType[*toolspkg.ValidationError](err); ok {
		data := map[string]any{
			EventTypeError: err.Error(),
			"reason":       string(validation.Reason),
		}
		if strings.TrimSpace(validation.Field) != "" {
			data["field"] = strings.TrimSpace(validation.Field)
		}
		return data, true
	}
	return nil, false
}

func reasonCodesAsStrings(reasons []toolspkg.ReasonCode) []string {
	values := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if trimmed := strings.TrimSpace(string(reason)); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

func extractContentText(block acpsdk.ContentBlock) string {
	switch {
	case block.Text != nil:
		return block.Text.Text
	case block.ResourceLink != nil:
		return block.ResourceLink.Uri
	default:
		return ""
	}
}

func fallbackPermissionEventRaw(requestID string, decision permissionDecision) json.RawMessage {
	var builder strings.Builder
	builder.WriteString(`{"request_id":`)
	builder.WriteString(strconv.Quote(requestID))
	if decision != "" && decision != decisionPending {
		builder.WriteString(`,"decision":`)
		builder.WriteString(strconv.Quote(string(decision)))
	}
	builder.WriteByte('}')
	return json.RawMessage(builder.String())
}

func mustMarshalJSON(value any) json.RawMessage {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return encoded
}

func timeNowUTC() time.Time {
	return time.Now().UTC()
}

func (p *AgentProcess) activeTurnID() string {
	return p.currentPrompt().id()
}

func (a *activePromptState) id() string {
	if a == nil {
		return ""
	}
	return a.turnID
}

// activeTraceContext returns the active prompt's turn ID with the span context of the turn that sent it, read together
// so a permission wait is never parented to another turn.
func (p *AgentProcess) activeTraceContext() (string, trace.SpanContext) {
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	active := p.activePrompt
	if active == nil {
		return "", trace.SpanContext{}
	}
	return active.turnID, active.traceCtx
}

func (p *AgentProcess) permissionTraceContext(
	request RequestPermissionRequest,
	actor string,
) (string, trace.SpanContext) {
	turnID, span := p.activeTraceContext()
	if _, bound := request.Meta[PermissionTurnIDMetaKey]; bound && actor == permissionActorSystem {
		var origin string
		if request.Meta.Get(PermissionTurnIDMetaKey, &origin) != nil {
			origin = ""
		}
		if origin = strings.TrimSpace(origin); origin != turnID {
			turnID, span = origin, trace.SpanContext{}
		}
	}
	if turnID == "" {
		// Keep both permission events together without borrowing a prompt's identity.
		return "permission:" + rand.Text(), trace.SpanContext{}
	}
	return turnID, span
}

func (p *AgentProcess) activeRunIdentity() (string, int64) {
	p.promptMu.RLock()
	defer p.promptMu.RUnlock()
	active := p.activePrompt
	if active == nil {
		return "", 0
	}
	return strings.TrimSpace(active.runID), active.generation
}

type permissionResolutionInput struct {
	hold              *ProviderHold
	answered          func(context.Context, bool) error
	hosted            hostedToolCall
	turnID            string
	turnSpan          trace.SpanContext
	requestID         string
	title             string
	toolCallID        string
	resource          string
	providerID        string
	cancellationActor string
}

func (p *AgentProcess) resolveInteractivePermission(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
	in permissionResolutionInput,
) (acpsdk.RequestPermissionResponse, error) {
	sessionID := string(request.SessionId)
	digest := permissionRequestDigest(request)
	denialEpoch := p.permissionDenials.Epoch()
	if denialActor, denied := p.permissionDenials.lookup(digest); denied && (in.hold == nil || !in.hold.Approved) {
		slog.InfoContext(ctx, "permission.repeat_denied", "session_id", sessionID, "request_id", in.requestID)
		outcome, appliedDecision := selectPermissionOutcome(request.Options, decisionRejectOnce)
		raw := buildPermissionEventRaw(in.requestID, appliedDecision, request)
		p.emitPermissionEvent(sessionID, in.turnID, in.requestID, in.title, in.toolCallID, in.resource,
			appliedDecision, permissionSourceRepeatDenied, permissionReceipt(raw, in.providerID, denialActor))
		if in.cancellationActor == permissionActorSystem && denialActor == permissionActorTimeout {
			return acpsdk.RequestPermissionResponse{Outcome: outcome}, ErrPermissionExpired
		}
		return acpsdk.RequestPermissionResponse{Outcome: outcome}, nil
	}
	requestID, pending, err := p.registerPendingPermission(in.turnID, request)
	if err != nil {
		return acpsdk.RequestPermissionResponse{}, err
	}
	defer p.clearPendingPermission(pending)
	announce := func() {
		raw := buildPermissionEventRaw(requestID, decisionPending, request)
		expiresAt := pending.expiresAt
		p.emitPermissionEvent(
			sessionID,
			in.turnID,
			requestID,
			in.title,
			in.toolCallID,
			in.resource,
			"",
			"",
			permissionReceipt(raw, in.providerID, ""),
			expiresAt,
		)
	}
	waitSpan := startPermissionWaitSpan(ctx, in.turnSpan)
	decision, actor := p.awaitProviderHold(ctx, pending, in.cancellationActor, in.hold, announce)
	outcome, appliedDecision := selectPermissionOutcome(request.Options, decision)
	if appliedDecision == "" {
		appliedDecision = decisionCanceled
	}
	endPermissionWaitSpan(waitSpan, appliedDecision)
	// Reach has its own place cache. A timeout must permit a fresh question.
	_, reach := pending.supportedDecisions[PermissionDecisionAllowSession]
	if (!reach || in.cancellationActor != permissionActorSystem) &&
		p.permissionExpiryCountsAsDenial(actor, decision) {
		p.permissionDenials.record(digest, denialEpoch, actor)
	}
	if in.hosted.toolID != "" && (appliedDecision == decisionAllowOnce || appliedDecision == decisionAllowAlways) {
		p.hostedApprovals.record(in.hosted, timeNowUTC())
	}
	raw := buildPermissionEventRaw(requestID, appliedDecision, request)
	p.deliverPermissionEvent(newPermissionEvent(
		sessionID,
		in.turnID,
		requestID,
		in.title,
		in.toolCallID,
		in.resource,
		appliedDecision,
		actor,
		permissionReceipt(raw, in.providerID, ""),
	).WithResolver(pending.resolver))
	if in.cancellationActor == permissionActorSystem && actor == permissionActorTimeout {
		return acpsdk.RequestPermissionResponse{Outcome: outcome}, ErrPermissionExpired
	}
	response := acpsdk.RequestPermissionResponse{Outcome: outcome}
	if actor == permissionActorDeferred {
		response.Meta, err = acpsdk.NewMeta(map[string]any{"compozy_reason": permissionActorDeferred})
	} else if in.answered != nil && response.Outcome.Selected != nil {
		err = in.answered(ctx, permissionAnswerAllowed(response, request.Options))
	}
	return response, err
}
