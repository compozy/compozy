package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (h *HostAPIHandler) handleSessionsInputsList(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionInputsListParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	manager, err := h.scopedPendingInputManager(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	inputs, err := manager.ListPendingInputs(ctx, params.SessionID)
	if err != nil {
		return nil, err
	}
	result := hostAPISessionInputListResult{Inputs: make([]hostAPISessionInput, 0, len(inputs))}
	for _, input := range inputs {
		result.Inputs = append(result.Inputs, hostAPISessionInputFromPending(input))
	}
	return result, nil
}

func (h *HostAPIHandler) handleSessionsInputsReplace(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionInputReplaceParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := validateHostAPISessionInputTarget(params.WorkspaceID, params.SessionID, params.QueueEntryID); err != nil {
		return nil, err
	}
	request := apicontract.ReplaceSessionInputRequest{
		Text: params.Text, MessageID: params.MessageID, IdempotencyKey: params.IdempotencyKey,
	}
	if err := request.Validate(); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	manager, err := h.scopedPendingInputManager(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	input, err := manager.ReplacePendingInput(
		ctx,
		params.SessionID,
		params.QueueEntryID,
		session.ReplacePendingInputOpts{
			Text: request.Text, MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
		},
	)
	if err != nil {
		return nil, err
	}
	return hostAPISessionInputResult{Input: hostAPISessionInputFromPending(input)}, nil
}

func (h *HostAPIHandler) handleSessionsInputsCancel(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionInputTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := validateHostAPISessionInputTarget(params.WorkspaceID, params.SessionID, params.QueueEntryID); err != nil {
		return nil, err
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	manager, err := h.pendingInputManager()
	if err != nil {
		return nil, err
	}
	result, err := manager.CancelQueuedPrompt(ctx, params.SessionID, params.QueueEntryID)
	if err != nil {
		return nil, err
	}
	return hostAPISessionPromptResultFromAdmission(result), nil
}

func (h *HostAPIHandler) handleSessionsInputsPromote(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionInputPromoteParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := validateHostAPISessionInputTarget(params.WorkspaceID, params.SessionID, params.QueueEntryID); err != nil {
		return nil, err
	}
	request := apicontract.PromoteSessionInputRequest{
		Text: params.Text, MessageID: params.MessageID, IdempotencyKey: params.IdempotencyKey,
		ExpectedTurnID: params.ExpectedTurnID,
	}
	if err := request.Validate(); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	manager, err := h.scopedPendingInputManager(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	result, err := manager.PromotePendingInputToSteer(
		ctx,
		params.SessionID,
		params.QueueEntryID,
		session.PromotePendingInputOpts{
			Text: request.Text, MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
			ExpectedTurnID: request.ExpectedTurnID,
		},
	)
	if err != nil {
		return nil, err
	}
	return hostAPISessionPromptResultFromAdmission(result), nil
}

func validateHostAPISessionInputTarget(workspaceID string, sessionID string, queueEntryID string) error {
	if strings.TrimSpace(workspaceID) == "" {
		return invalidParamsRPCError(errors.New("workspace_id is required"))
	}
	if strings.TrimSpace(sessionID) == "" {
		return invalidParamsRPCError(errors.New("session_id is required"))
	}
	if strings.TrimSpace(queueEntryID) == "" {
		return invalidParamsRPCError(errors.New("queue_entry_id is required"))
	}
	return nil
}

func (h *HostAPIHandler) scopedPendingInputManager(
	ctx context.Context, workspaceID, sessionID string,
) (hostAPIPendingInputSessionManager, error) {
	info, err := h.requireHostAPISessionWorkspace(ctx, workspaceID, sessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	return h.pendingInputManager()
}

func (h *HostAPIHandler) pendingInputManager() (hostAPIPendingInputSessionManager, error) {
	if h == nil || h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	manager, ok := h.sessions.(hostAPIPendingInputSessionManager)
	if !ok {
		return nil, errors.New("extension: session manager does not support durable pending input")
	}
	return manager, nil
}

func hostAPIInputOrigin(raw json.RawMessage) *extensioncontract.SessionInputOrigin {
	var origin acp.PromptOriginMeta
	if len(raw) == 0 || json.Unmarshal(raw, &origin) != nil || origin.Validate() != nil {
		return nil
	}
	origin = origin.Normalize()
	result := &extensioncontract.SessionInputOrigin{Kind: origin.Kind}
	switch origin.Kind {
	case acp.PromptOriginKindSession:
		result.SessionID = diagnostics.Redact(origin.SessionID)
	case acp.PromptOriginKindExtension, acp.PromptOriginKindComponent:
		result.Provenance = diagnostics.Redact(origin.Provenance)
	}
	return result
}

func hostAPISessionInputFromPending(input session.PendingInput) hostAPISessionInput {
	result := hostAPISessionInput{
		Origin:          hostAPIInputOrigin(input.Origin),
		OwnerKind:       input.OwnerKind,
		SyntheticKind:   input.SyntheticKind,
		CoalescedWakes:  input.CoalescedWakes,
		ID:              input.ID,
		SessionID:       input.SessionID,
		MessageID:       input.MessageID,
		IdempotencyKey:  input.IdempotencyKey,
		TargetTurnID:    input.TargetTurnID,
		Status:          input.Status,
		Mode:            apicontract.PromptMode(input.Mode),
		Delivery:        apicontract.PromptDelivery(input.Delivery),
		SteerDelivery:   input.SteerDelivery,
		Text:            input.Text,
		QueueGeneration: input.QueueGeneration,
		EnqueuedAt:      input.EnqueuedAt,
	}
	result.Runtime = apicontract.PromptRuntimeSelectionPayloadFromSelection(input.Runtime)
	return result
}

func (h *HostAPIHandler) handleSessionsStop(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	if _, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID); err != nil {
		return nil, err
	}
	if err := h.captureProcessesBeforeStop(ctx, params.SessionID); err != nil {
		return nil, err
	}
	if err := h.sessions.Stop(
		session.WithExtensionStopActor(ctx, hostAPIExtensionNameFromContext(ctx)),
		params.SessionID,
	); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (h *HostAPIHandler) handleSessionsStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionTargetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}

	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	return hostAPISessionStatusFromInfo(info), nil
}

func (h *HostAPIHandler) handleSessionsEvents(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionEventsParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	events, err := h.sessions.Events(ctx, params.SessionID, store.EventQuery{
		Type:          strings.TrimSpace(params.Type),
		Types:         params.Types,
		AgentName:     strings.TrimSpace(params.AgentName),
		TurnID:        strings.TrimSpace(params.TurnID),
		Since:         params.Since,
		Limit:         params.Limit,
		AfterSequence: params.Offset,
		Forward:       params.Forward,
		TopLevelOnly:  params.TopLevelOnly,
	})
	if err != nil {
		return nil, err
	}

	result := make([]hostAPISessionEvent, 0, len(events))
	for _, event := range events {
		result = append(result, hostAPISessionEvent{
			Sequence:  event.Sequence,
			TurnID:    event.TurnID,
			Type:      event.Type,
			Timestamp: event.Timestamp,
			Data:      decodeJSONValue(transcript.DisplayEventContent(event)),
		})
	}
	return result, nil
}

func hostAPISideFamily(info *session.Info, byID map[string]*session.Info) bool {
	visited := map[string]bool{}
	for info != nil && info.Lineage != nil && !visited[info.ID] {
		if info.Lineage.Kind == store.LineageKindSide {
			return true
		}
		visited[info.ID] = true
		// A continued or forked session is a new top-level session, also when its source is a side chat.
		info = byID[store.HierarchyParentSessionID(info.Lineage)]
	}
	return false
}
