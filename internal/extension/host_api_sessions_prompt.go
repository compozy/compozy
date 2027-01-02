package extensionpkg

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"

	"github.com/compozy/compozy/internal/acp"
	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type promptReceiptKey struct {
	instance     InstanceKey
	session, key string
}

func promptHostInstance(ctx context.Context) InstanceKey {
	instance, _ := hostAPIInstanceKeyFromContext(ctx)
	instance.Name = hostAPIExtensionNameFromContext(ctx)
	instance.ProfileID = hostAPIProfileID(ctx)
	return instance
}

func newPromptReceiptKey(instance InstanceKey, sessionID, key string) promptReceiptKey {
	return promptReceiptKey{
		instance: ProfileInstanceKey(instance.Name, instance.ProfileID, instance.WorkspaceID),
		session:  strings.TrimSpace(sessionID), key: strings.TrimSpace(key),
	}
}

type promptReceiptActivity struct {
	active, readers int
	revision        uint64
}

// Register on the transport reader before the next frame can start a status lookup.
// The launcher supplies the instance, including its profile and workspace.
func (h *HostAPIHandler) inboundPromptTracker(instance InstanceKey) subprocess.InboundTracker {
	return func(method string, raw json.RawMessage) func() {
		if method != string(extensioncontract.HostAPIMethodSessionsPrompt) {
			return nil
		}
		var params extensioncontract.SessionPromptStatusParams
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil
		}
		return h.trackPromptAdmission(instance, params.SessionID, params.IdempotencyKey)
	}
}

func (h *HostAPIHandler) promptActivityLocked(id promptReceiptKey) *promptReceiptActivity {
	if h.promptReceipts == nil {
		h.promptReceipts = make(map[promptReceiptKey]*promptReceiptActivity)
	}
	if h.promptReceipts[id] == nil {
		h.promptReceipts[id] = &promptReceiptActivity{}
	}
	return h.promptReceipts[id]
}

func (h *HostAPIHandler) trackPromptAdmission(instance InstanceKey, sessionID, key string) func() {
	id := newPromptReceiptKey(instance, sessionID, key)
	h.promptMu.Lock()
	entry := h.promptActivityLocked(id)
	entry.active++
	entry.revision++
	h.promptMu.Unlock()
	return func() {
		h.promptMu.Lock()
		defer h.promptMu.Unlock()
		entry.active--
		if entry.active == 0 && entry.readers == 0 {
			delete(h.promptReceipts, id)
		}
	}
}

// Keep the revision until the last reader exits, including when an entire
// concurrent admission starts and finishes during the durable lookup.
func (h *HostAPIHandler) observePromptAdmission(id promptReceiptKey) func() bool {
	h.promptMu.Lock()
	entry := h.promptActivityLocked(id)
	entry.readers++
	active, revision := entry.active, entry.revision
	h.promptMu.Unlock()
	return func() bool {
		h.promptMu.Lock()
		defer h.promptMu.Unlock()
		entry.readers--
		if entry.active == 0 && entry.readers == 0 {
			delete(h.promptReceipts, id)
		}
		return active > 0 || revision != entry.revision
	}
}

func (h *HostAPIHandler) handleSessionsPrompt(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPISessionPromptParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if err := validateHostAPIPrompt(params); err != nil {
		return nil, invalidParamsRPCError(err)
	}
	if subprocess.InboundRequestID(ctx) == "" {
		// In-process callers do not pass through the subprocess reader.
		defer h.trackPromptAdmission(promptHostInstance(ctx), params.SessionID, params.IdempotencyKey)()
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	origin, err := h.hostAPIPromptOrigin(ctx, info, params)
	if err != nil {
		return nil, hostAPIPromptRPCError(err)
	}
	binding, err := hostAPIPromptReplayBinding(ctx, params, origin)
	if err != nil {
		return nil, hostAPIPromptRPCError(err)
	}
	submission, err := h.submitPrompt(ctx, info.ID, hostAPIPromptRequest{
		RequireSenderReservation: params.RequireSenderReservation,
		ReplayBinding:            binding,
		Message:                  params.Message,
		MessageID:                params.MessageID,
		IdempotencyKey:           params.IdempotencyKey,
		Mode:                     session.BusyInputMode(strings.TrimSpace(string(params.Mode))),
		ExpectedTurnID:           params.ExpectedTurnID,
		Runtime:                  hostAPIPromptRuntimeSelection(params.Runtime),
		Origin:                   origin,
		AdmissionOnly:            params.Wait == extensioncontract.PromptWaitAdmission,
		RefuseIfStoppedBy:        params.RefuseIfStoppedBy,
		WhenBusyQueue:            params.WhenBusy == extensioncontract.PromptWhenBusyQueue,
	})
	if err != nil {
		return nil, hostAPIPromptRPCError(err)
	}
	return hostAPISessionPromptResultFromSubmission(submission), nil
}

// The host identifies the extension instance. A restarted instance can repeat
// the same request without the expired invocation. The receipt owns attribution.
func hostAPIPromptReplayBinding(
	ctx context.Context, params hostAPISessionPromptParams, origin *acp.PromptOriginMeta,
) (string, error) {
	if params.InvocationID != "" && origin.DeliverySessionID() == "" {
		return "", nil
	}
	if !usesQueuedAdmission(params) {
		return "", nil
	}
	instance := promptHostInstance(ctx)
	// The recovery guard restricts admission and does not change the original request.
	params.InvocationID, params.ExtensionNotice, params.RequireSenderReservation = "", false, false
	payload, err := json.Marshal(struct {
		Instance InstanceKey
		Request  hostAPISessionPromptParams
	}{instance, params})
	if err != nil {
		return "", fmt.Errorf("extension: encode prompt replay identity: %w", err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func usesQueuedAdmission(params hostAPISessionPromptParams) bool {
	return params.Wait == extensioncontract.PromptWaitAdmission &&
		params.WhenBusy == extensioncontract.PromptWhenBusyQueue
}

func validateHostAPIPrompt(params hostAPISessionPromptParams) error {
	for _, field := range []struct{ name, value string }{
		{"session_id", params.SessionID},
		{"message", params.Message},
		{"message_id", params.MessageID},
		{"idempotency_key", params.IdempotencyKey},
	} {
		if strings.TrimSpace(field.value) == "" {
			return errors.New(field.name + " is required")
		}
	}
	if params.RequireSenderReservation {
		background := params.InvocationID == "" && !params.ExtensionNotice
		if !background || !usesQueuedAdmission(params) {
			return errors.New("require_sender_reservation requires a background admission with when_busy set to queue")
		}
	}
	for _, actor := range params.RefuseIfStoppedBy {
		if !session.ValidStopActor(actor) {
			return errors.New("refuse_if_stopped_by contains an invalid stop actor")
		}
	}
	mode := session.BusyInputMode(strings.TrimSpace(string(params.Mode)))
	if (mode == session.BusyInputModeSteer || mode == session.BusyInputModeInterrupt) &&
		strings.TrimSpace(params.ExpectedTurnID) == "" {
		return errors.New("expected_turn_id is required for steer and interrupt mode")
	}
	switch {
	case params.Wait != "" && params.Wait != extensioncontract.PromptWaitTurn &&
		params.Wait != extensioncontract.PromptWaitAdmission:
		return errors.New("wait must be turn or admission")
	case params.WhenBusy != "" && params.WhenBusy != extensioncontract.PromptWhenBusyQueue:
		return errors.New("when_busy must be queue")
	case params.WhenBusy != "" && mode != "":
		return errors.New("mode and when_busy are mutually exclusive")
	}
	return nil
}

var errHostAPIInvocationNotFound = errors.New("extension: active tool invocation not found")

// ErrPromptAdmissionStatusUnsupported indicates that the session manager cannot read prompt receipts.
var ErrPromptAdmissionStatusUnsupported = errors.New("extension: session manager does not support prompt status")

// HostAPIPromptOriginManager builds or recovers the origin of an invocation's prompt.
type HostAPIPromptOriginManager interface {
	SessionMessageOrigin(context.Context, session.MessageOriginRequest) (*acp.PromptOriginMeta, error)
	PromptAdmissionReplayOrigin(context.Context, string, string, string, string) (bool, *acp.PromptOriginMeta, error)
}

// HostAPIPromptAdmissionStatusManager reads a prompt's durable admission status.
type HostAPIPromptAdmissionStatusManager interface {
	PromptAdmissionStatus(context.Context, string, string, string) (session.PromptAdmissionStatus, error)
}

var (
	_ HostAPIPromptOriginManager          = (*session.Manager)(nil)
	_ HostAPIPromptAdmissionStatusManager = (*session.Manager)(nil)
)

func (h *HostAPIHandler) hostAPIPromptOrigin(
	ctx context.Context, target *session.Info, params hostAPISessionPromptParams,
) (*acp.PromptOriginMeta, error) {
	if err := requireHostAPIPromptProfile(ctx, target); err != nil {
		return nil, err
	}
	if params.InvocationID == "" {
		// The host binds the manifest name separately from its profile/workspace grant ID.
		return acp.ExtensionPromptOrigin(hostAPIExtensionNameFromContext(ctx)), nil
	}
	invocation, ok := h.activeToolInvocation(ctx, params.InvocationID)
	if !ok {
		return nil, errHostAPIInvocationNotFound
	}
	if invocation.sessionID == "" {
		if params.ExtensionNotice {
			return acp.ExtensionPromptOrigin(invocation.instance.Name), nil
		}
		return &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator}, nil
	}
	sender, err := h.sessions.Status(ctx, invocation.sessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, sender); err != nil {
		return nil, err
	}
	manager, ok := h.sessions.(HostAPIPromptOriginManager)
	if !ok {
		return nil, errors.New("extension: session manager does not support prompt origins")
	}
	found, origin, err := manager.PromptAdmissionReplayOrigin(ctx, target.WorkspaceID, target.ID,
		strings.TrimSpace(params.MessageID), strings.TrimSpace(params.IdempotencyKey))
	if err != nil {
		return nil, err
	}
	if found && hostAPIPromptReplayMatches(origin, sender.ID, invocation.instance.Name, params.ExtensionNotice) {
		return origin, nil
	}
	// A tool-triggered notice still goes through the invoking session's delivery policy.
	origin, err = manager.SessionMessageOrigin(ctx, session.MessageOriginRequest{
		SenderSessionID:      sender.ID,
		AgentName:            sender.AgentName,
		TargetSessionID:      target.ID,
		CoordinatedNamespace: hostAPIExtensionNameFromContext(ctx),
	})
	if err != nil || !params.ExtensionNotice {
		return origin, err
	}
	if !origin.IsSessionMessage() || origin.SessionID != sender.ID {
		return nil, errors.New("extension: missing invocation sender origin")
	}
	notice := acp.ExtensionPromptOrigin(invocation.instance.Name)
	notice.InvocationSessionID, notice.Hop = sender.ID, origin.Hop
	return notice, nil
}

func hostAPIPromptReplayMatches(origin *acp.PromptOriginMeta, senderID, extensionName string, notice bool) bool {
	if notice {
		return origin.IsExtension() && origin.InvocationSessionID == senderID &&
			origin.Provenance == acp.ExtensionPromptOrigin(extensionName).Provenance
	}
	return origin.IsSessionMessage() && origin.SessionID == senderID
}

func hostAPIPromptRPCError(err error) error {
	switch {
	case errors.Is(err, store.ErrDailyBudgetTurnBlocked), errors.Is(err, store.ErrDailyBudgetRecoveryPending):
		return childBudgetError()
	case errors.Is(err, session.ErrSessionStoppedByActor):
		return hostAPICodedError(HostAPIInvalidParamsCode, "Invalid params", "session_stopped", err)
	case errors.Is(err, errHostAPIInvocationNotFound):
		return hostAPICodedError(HostAPINotFoundCode, "Not found", "invocation_not_found", err)
	case errors.Is(err, session.ErrSessionMessageHopLimit):
		return hostAPICodedError(HostAPIInvalidParamsCode, "Invalid params",
			string(toolspkg.ErrorCodeSessionMessageHopLimit), err)
	case errors.Is(err, session.ErrSessionMessageRateLimited):
		return hostAPICodedError(HostAPIRateLimitedCode, "Rate limited",
			string(toolspkg.ErrorCodeSessionMessageRateLimited), err)
	case errors.Is(err, session.ErrSessionMessageSelfTarget):
		return invalidParamsRPCError(err)
	default:
		return err
	}
}

func (h *HostAPIHandler) handleSessionsPromptStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.SessionPromptStatusParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(params.IdempotencyKey)
	if key == "" {
		return nil, invalidParamsRPCError(errors.New("idempotency_key is required"))
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	manager, ok := h.sessions.(HostAPIPromptAdmissionStatusManager)
	if !ok {
		return nil, unavailableRPCError(ErrPromptAdmissionStatusUnsupported)
	}
	finish := h.observePromptAdmission(newPromptReceiptKey(promptHostInstance(ctx), info.ID, key))
	result, err := manager.PromptAdmissionStatus(ctx, info.WorkspaceID, info.ID, key)
	overlapped := finish()
	if errors.Is(err, ErrPromptAdmissionStatusUnsupported) {
		return nil, unavailableRPCError(err)
	}
	if err != nil {
		return nil, err
	}
	if overlapped {
		result.ReceiptMissing = false
		result.ReservationRetryable = false
	}
	return extensioncontract.SessionPromptStatusResult(result), nil
}

func requireHostAPIPromptProfile(ctx context.Context, info *session.Info) error {
	if cmp.Or(strings.TrimSpace(info.ProfileID), store.DefaultProfileID) != hostAPIProfileID(ctx) {
		return notFoundRPCError("session", info.ID, session.ErrSessionNotFound)
	}
	return nil
}

func hostAPIPromptRuntimeSelection(
	payload *apicontract.PromptRuntimeSelectionPayload,
) *session.RuntimeSelection {
	return apicontract.PromptRuntimeSelectionFromPayload(payload)
}

func hostAPISessionPromptResultFromSubmission(
	submission hostAPIPromptSubmission,
) hostAPISessionPromptResult {
	admission := submission.Admission
	outcome := admission.Outcome()
	turnID := strings.TrimSpace(submission.TurnID)
	if turnID == "" {
		turnID = outcome.TurnID
	}

	result := hostAPISessionPromptResult{
		WaitingForOperator: outcome.WaitingForOperator, StopReason: outcome.StopReason,
		Disposition:           outcome.Disposition,
		SteerDelivery:         admission.SteerDelivery,
		EntryID:               admission.QueueEntryID,
		Status:                strings.TrimSpace(admission.Status),
		Mode:                  apicontract.PromptMode(admission.Mode),
		Delivery:              apicontract.PromptDelivery(admission.Delivery),
		MessageID:             admission.MessageID,
		IdempotencyKey:        admission.IdempotencyKey,
		Replayed:              admission.Replayed,
		TurnID:                turnID,
		QueueEntryID:          strings.TrimSpace(admission.QueueEntryID),
		QueuePosition:         admission.QueuePosition,
		QueueGeneration:       admission.QueueGeneration,
		PreviousTurnID:        strings.TrimSpace(admission.PreviousTurnID),
		CanceledQueuedEntries: admission.CanceledQueuedEntries,
	}
	if admission.EstimatedSendAt != nil {
		result.EstimatedSendAt = new(admission.EstimatedSendAt.UTC())
	}
	return result
}

func hostAPISessionPromptResultFromAdmission(
	admission session.SendPromptResult,
) hostAPISessionPromptResult {
	return hostAPISessionPromptResultFromSubmission(hostAPIPromptSubmission{Admission: admission})
}
