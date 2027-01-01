package acp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/profiling"

	acpsdk "github.com/coder/acp-go-sdk"
)

const (
	PermissionProviderToolCallIDMetaKey = "provider_tool_call_id"
	sessionUpdateConfigOption           = "config_option_update"

	authStatusUpdateMethod  = acpsdk.ClientMethodAuthStatusUpdate
	quotaStatusUpdateMethod = acpsdk.ClientMethodQuotaStatusUpdate
)

// These status notifications do not change the active turn.
var ignoredInboundNotificationMethods = map[string]struct{}{
	authStatusUpdateMethod:  {},
	quotaStatusUpdateMethod: {},
}

type wireSessionNotification struct {
	SessionID acpsdk.SessionId `json:"sessionId"`
	Update    json.RawMessage  `json:"update"`
}

type wireSessionUpdateEnvelope struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type wirePromptResponse struct {
	StopReason acpsdk.StopReason `json:"stopReason"`
	Usage      *wireUsage        `json:"usage,omitzero"`
}

// Legacy adapters read additional_dirs on new and load. ACP adapters advertise additionalDirectories.
type wireSessionSetupOptions struct {
	AdditionalDirs        []string                            `json:"additional_dirs,omitempty"`
	AdditionalDirectories []string                            `json:"additionalDirectories,omitempty"`
	ConfigOptions         []acpsdk.InitialSessionConfigOption `json:"configOptions,omitempty"`
}

// New and load require an explicit mcpServers list. Resume can omit it.
type wireNewSessionRequest struct {
	Meta       any                `json:"_meta,omitempty"`
	Cwd        string             `json:"cwd"`
	McpServers []acpsdk.McpServer `json:"mcpServers"`
	wireSessionSetupOptions
}

type wireLoadSessionRequest struct {
	wireNewSessionRequest
	SessionID acpsdk.SessionId `json:"sessionId"`
}

type wireResumeSessionRequest struct {
	Meta       any                `json:"_meta,omitempty"`
	Cwd        string             `json:"cwd"`
	McpServers []acpsdk.McpServer `json:"mcpServers,omitempty"`
	SessionID  acpsdk.SessionId   `json:"sessionId"`
	wireSessionSetupOptions
}

type wireUsage struct {
	InputTokens       *int64 `json:"inputTokens,omitzero"`
	OutputTokens      *int64 `json:"outputTokens,omitzero"`
	TotalTokens       *int64 `json:"totalTokens,omitzero"`
	ThoughtTokens     *int64 `json:"thoughtTokens,omitzero"`
	CachedReadTokens  *int64 `json:"cachedReadTokens,omitzero"`
	CachedWriteTokens *int64 `json:"cachedWriteTokens,omitzero"`
}

type wireUsageUpdate struct {
	Meta          json.RawMessage `json:"_meta,omitempty"`
	SessionUpdate string          `json:"sessionUpdate"`
	Used          *int64          `json:"used,omitzero"`
	Size          *int64          `json:"size,omitzero"`
	Cost          *wireCost       `json:"cost,omitzero"`
}

type wireCost struct {
	Amount   *float64 `json:"amount,omitzero"`
	Currency *string  `json:"currency,omitzero"`
}

func (p *AgentProcess) handleInbound(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	var result any
	var err *acpsdk.RequestError
	profiling.Do(
		ctx,
		func(ctx context.Context) { result, err = p.handleInboundRequest(ctx, method, params) },
		"operation",
		"acp",
		"session_id",
		p.compozySessionID,
	)
	return result, err
}

func (p *AgentProcess) handleInboundRequest(
	ctx context.Context,
	method string,
	params json.RawMessage,
) (any, *acpsdk.RequestError) {
	if method == acpsdk.ClientMethodSessionUpdate {
		if err := p.handleSessionUpdate(params); err != nil {
			return nil, requestError(err)
		}
		return nil, nil
	}
	if _, ignored := ignoredInboundNotificationMethods[method]; ignored {
		p.usageLogger().DebugContext(ctx, inboundNotificationIgnoredLog, "method", method)
		return nil, nil
	}
	if reqErr := p.rejectNonBoundSessionCallback(method, params); reqErr != nil {
		return nil, reqErr
	}

	switch method {
	case acpsdk.ClientMethodFsReadTextFile:
		return handleInboundRequest(ctx, params, p.handleReadTextFile)
	case acpsdk.ClientMethodFsWriteTextFile:
		return handleInboundRequest(ctx, params, p.handleWriteTextFile)
	case acpsdk.ClientMethodSessionRequestPermission:
		return handleInboundRequest(ctx, params, p.handleRequestPermission)
	case acpsdk.ClientMethodElicitationCreate:
		return p.handleCreateElicitation(ctx, params)
	case acpsdk.ClientMethodTerminalCreate:
		return handleInboundRequest(ctx, params, p.handleCreateTerminal)
	case acpsdk.ClientMethodTerminalKill:
		return handleInboundRequest(ctx, params, p.handleKillTerminal)
	case acpsdk.ClientMethodTerminalOutput:
		return handleInboundRequest(ctx, params, p.handleTerminalOutput)
	case acpsdk.ClientMethodTerminalWaitForExit:
		return handleInboundRequest(ctx, params, p.handleWaitForTerminalExit)
	case acpsdk.ClientMethodTerminalRelease:
		return handleInboundRequest(ctx, params, p.handleReleaseTerminal)
	case claudeSDKMessageMethod:
		if err := p.handleClaudeSDKMessage(params); err != nil {
			return nil, acpsdk.NewInvalidParams(map[string]any{EventTypeError: err.Error()})
		}
		return nil, nil
	default:
		return nil, acpsdk.NewMethodNotFound(method)
	}
}

func handleInboundRequest[Req any, Resp any](
	ctx context.Context,
	params json.RawMessage,
	fn func(context.Context, Req) (Resp, error),
) (any, *acpsdk.RequestError) {
	var request Req
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, acpsdk.NewInvalidParams(map[string]any{EventTypeError: err.Error()})
	}

	response, err := fn(ctx, request)
	if err != nil {
		return nil, requestError(err)
	}
	return response, nil
}

type readTextFileToolInput struct {
	Path  string  `json:"path"`
	Line  *uint32 `json:"line,omitzero"`
	Limit *uint32 `json:"limit,omitzero"`
}

type writeTextFileToolInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type createTerminalToolInput struct {
	Command         string               `json:"command"`
	Args            []string             `json:"args,omitempty"`
	Cwd             *string              `json:"cwd,omitzero"`
	Env             []acpsdk.EnvVariable `json:"env,omitempty"`
	OutputByteLimit *uint64              `json:"outputByteLimit,omitzero"`
}

func (p *AgentProcess) handleReadTextFile(
	ctx context.Context,
	request acpsdk.ReadTextFileRequest,
) (acpsdk.ReadTextFileResponse, error) {
	if p.firstTask != nil {
		path := request.Path
		if filepath.IsAbs(path) {
			rel, err := filepath.Rel(p.firstTask.Root, path)
			if err != nil {
				return acpsdk.ReadTextFileResponse{}, ErrPermissionDenied
			}
			path = rel
		}
		text, err := p.firstTask.Read(filepath.ToSlash(path))
		return acpsdk.ReadTextFileResponse{Content: text}, err
	}
	request, err := p.interceptReadTextFileRequest(ctx, request)
	if err != nil {
		return acpsdk.ReadTextFileResponse{}, err
	}

	host, err := p.toolHostOrDefault()
	if err != nil {
		return acpsdk.ReadTextFileResponse{}, err
	}
	content, err := host.ReadTextFile(ctx, request)
	if err != nil {
		return acpsdk.ReadTextFileResponse{}, err
	}
	return acpsdk.ReadTextFileResponse{Content: content}, nil
}

func (p *AgentProcess) handleWriteTextFile(
	ctx context.Context,
	request acpsdk.WriteTextFileRequest,
) (acpsdk.WriteTextFileResponse, error) {
	request, err := p.interceptWriteTextFileRequest(ctx, request)
	if err != nil {
		return acpsdk.WriteTextFileResponse{}, err
	}
	host, err := p.toolHostOrDefault()
	if err != nil {
		return acpsdk.WriteTextFileResponse{}, err
	}
	if err := host.WriteTextFile(ctx, request.Path, request.Content); err != nil {
		return acpsdk.WriteTextFileResponse{}, err
	}
	return acpsdk.WriteTextFileResponse{}, nil
}

// handleRequestPermission serves the agent's inbound session/request_permission
// callback. Only the bound ACP session may ask the operator; a fork clone or
// foreign id is canceled before it reaches the active turn (ADR-003).
func (p *AgentProcess) handleRequestPermission(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
) (acpsdk.RequestPermissionResponse, error) {
	if !p.permissionRequestIsBound(request.SessionId) {
		return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeCancelled()}, nil
	}
	if p.isAgyInteractionQuestion(request) {
		// An Antigravity question is not a tool approval: under every policy, triage included,
		// only the operator picks its answer.
		return p.answerAgyInteractionQuestion(ctx, request), nil
	}
	return p.resolvePermissionRequest(ctx, request, permissionActorProvider)
}

// resolvePermissionRequest decides one permission request through the provider
// interceptor, the tool-host policy, or the operator prompt.
func (p *AgentProcess) resolvePermissionRequest(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
	cancellationActor string,
) (acpsdk.RequestPermissionResponse, error) {
	if p.executionPolicy == ExecutionPolicyTriage {
		return p.triagePermission(ctx, request)
	}
	turnID, turnSpan := p.permissionTraceContext(request, cancellationActor)
	display, approvedCall := p.attributedPermission(request, cancellationActor)
	resource, title := permissionRequestDisplay(display)
	sessionID := string(request.SessionId)
	toolCallID := strings.TrimSpace(string(request.ToolCall.ToolCallId))
	requestID := p.nextPermissionRequestID(turnID, request)
	// Provider requests cannot assert a daemon-owned link.
	providerID := ""
	if cancellationActor == permissionActorSystem {
		var value string
		if request.Meta.Get(PermissionProviderToolCallIDMetaKey, &value) == nil {
			providerID = value
		}
	}
	if cancellationActor == permissionActorProvider && p.denyRepeatedCall(turnID, request) {
		return p.rejectRepeatedCall(turnID, requestID, display), nil
	}
	if response, err := p.interceptPermissionResponse(
		ctx,
		request, display,
		turnID,
		requestID,
		providerID,
	); response != nil ||
		err != nil {
		if response != nil {
			return *response, err
		}
		return acpsdk.RequestPermissionResponse{}, err
	}

	result, interactive, err := p.gatePermission(ctx, request, &display, turnID, cancellationActor)
	if err != nil {
		return acpsdk.RequestPermissionResponse{}, err
	}
	decision, resolvedBy := result.Decision, result.Source
	if interactive && p.answeredByHostedToolGate(request, cancellationActor, resolvedBy) {
		// The native tool policy decides this call (or the operator already did),
		// so no prompt and no second receipt for the same call.
		outcome, _ := selectPermissionOutcome(request.Options, decisionAllowOnce)
		return acpsdk.RequestPermissionResponse{Outcome: outcome}, nil
	}

	if !interactive {
		outcome, appliedDecision, raw := p.automaticPermissionOutcome(requestID, display, decision, resolvedBy)
		p.emitPermissionEvent(
			sessionID,
			turnID,
			requestID,
			title,
			toolCallID,
			resource,
			appliedDecision,
			resolvedBy,
			permissionReceipt(raw, providerID, result.originalDenialActor),
		)
		response := acpsdk.RequestPermissionResponse{Outcome: outcome}
		if result.Reason != "" && decision == decisionRejectOnce {
			response.Meta, err = acpsdk.NewMeta(map[string]any{"compozy_reason": result.Reason})
		}
		return response, err
	}

	return p.resolveInteractivePermission(ctx, display, permissionResolutionInput{
		hold: result.Hold, answered: result.Answered,
		hosted:            approvedCall,
		turnID:            turnID,
		turnSpan:          turnSpan,
		requestID:         requestID,
		title:             title,
		toolCallID:        toolCallID,
		resource:          resource,
		providerID:        providerID,
		cancellationActor: cancellationActor,
	})
}

func (p *AgentProcess) gatePermission(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
	display *acpsdk.RequestPermissionRequest,
	turnID, actor string,
) (ProviderActionResult, bool, error) {
	host, err := p.toolHostOrDefault()
	if err != nil {
		return ProviderActionResult{}, false, err
	}
	decision, interactive, source := resolveHostPermissionDecision(ctx, host, request, actor)
	switch {
	case actor == permissionActorProvider && p.hasProviderGate() && !p.defersHostedTool(request):
		result, err := p.providerAction(ctx, request, turnID, decision, source)
		if err != nil {
			return ProviderActionResult{}, false, err
		}
		interactive = result.Decision == decisionPending
		if !interactive || result.OnceOnly && offersAllowOnce(display.Options) {
			display.Options = onceOptions(display.Options)
		}
		return result, interactive, nil
	case actor == permissionActorSystem && ctx.Value(hostedQuestionKey{}) == true &&
		decision != decisionRejectOnce && decision != decisionRejectAlways:
		decision, interactive, source = decisionPending, true, "action_gate"
	case source == permissionSourceInspection && p.permissionDenials.Contains(permissionRequestDigest(request)):
		decision, interactive, source = decisionRejectOnce, false, permissionSourceRepeatDenied
	}
	return ProviderActionResult{Decision: decision, Source: source}, interactive, nil
}

// awaitPendingPermission waits for an answer to one registered permission
// request, expiring it on timeout, disconnect, or cancellation.
func (p *AgentProcess) awaitPendingPermission(
	ctx context.Context,
	pending *pendingPermission,
	wait time.Duration,
	cancellationActor string,
) (permissionDecision, string) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case decision := <-pending.response:
		return decision, pending.resolvedBy
	case <-timer.C:
		return p.expirePendingPermission(pending, decisionRejectOnce, permissionActorTimeout)
	case <-p.permissionConnectionDone():
		return p.expirePendingPermission(pending, decisionCanceled, permissionActorSystem)
	case <-ctx.Done():
		if p.stopWasRequested() || p.permissionConnectionClosed() {
			cancellationActor = permissionActorSystem
		}
		if cancellationActor == permissionActorSystem && errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			cancellationActor = permissionActorTimeout
		}
		return p.expirePendingPermission(pending, decisionCanceled, cancellationActor)
	}
}

func (p *AgentProcess) interceptPermissionResponse(
	ctx context.Context,
	request, display acpsdk.RequestPermissionRequest,
	turnID, requestID, providerID string,
) (*acpsdk.RequestPermissionResponse, error) {
	handled, err := p.interceptProviderNativePermissionRequest(ctx, request)
	if !handled || err == nil {
		return nil, nil
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return &acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeCancelled()}, nil
	case errors.Is(err, ErrPermissionDenied):
		outcome, applied := selectPermissionOutcome(request.Options, decisionRejectOnce)
		resource, title := permissionRequestDisplay(display)
		p.emitPermissionEvent(string(request.SessionId), turnID, requestID, title,
			strings.TrimSpace(string(request.ToolCall.ToolCallId)), resource, applied, permissionActorProvider,
			permissionReceipt(buildPermissionEventRaw(requestID, applied, display), providerID, ""))
		return &acpsdk.RequestPermissionResponse{Outcome: outcome}, nil
	default:
		return nil, err
	}
}

func permissionRequestDisplay(request acpsdk.RequestPermissionRequest) (string, string) {
	title, _ := request.ToolCall.Title.Value()
	resource := title
	if locations, ok := request.ToolCall.Locations.Value(); ok && len(locations) > 0 {
		resource = locations[0].Path
	}
	return resource, title
}

// permissionReceipt adds daemon attribution to the generated receipt before either delivery path runs.
func permissionReceipt(raw json.RawMessage, providerID, prior string) json.RawMessage {
	if providerID == "" && prior == "" {
		return raw
	}
	var receipt map[string]json.RawMessage
	if json.Unmarshal(raw, &receipt) != nil || receipt == nil {
		return raw
	}
	if providerID != "" {
		receipt[PermissionProviderToolCallIDMetaKey] = mustMarshalJSON(providerID)
	}
	if prior != "" {
		receipt["original_denial_actor"] = mustMarshalJSON(prior)
	}
	return mustMarshalJSON(receipt)
}
