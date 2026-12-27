package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
)

const sessionPromptFingerprintVersion = "session-prompt/v5"

var errPromptAdmissionStoreUnavailable = errors.New("session: prompt admission store is not configured")

type promptAdmissionLock struct {
	mu   sync.Mutex
	refs int
}

func (r promptRequest) hasPromptAdmissionIdentity() bool {
	return strings.TrimSpace(r.messageID) != "" && strings.TrimSpace(r.idempotencyKey) != ""
}

func (r promptRequest) validatePromptAdmissionIdentity() error {
	messageID := strings.TrimSpace(r.messageID)
	idempotencyKey := strings.TrimSpace(r.idempotencyKey)
	if (messageID == "") == (idempotencyKey == "") {
		return nil
	}
	return errors.New("session: message id and idempotency key must be provided together")
}

func (m *Manager) lockPromptAdmission(workspaceID string, sessionID string, idempotencyKey string) func() {
	return m.lockPromptKey(strings.Join([]string{
		strings.TrimSpace(workspaceID),
		strings.TrimSpace(sessionID),
		strings.TrimSpace(idempotencyKey),
	}, "\x00"))
}

func (m *Manager) lockPromptKey(key string) func() {
	m.promptAdmissionMu.Lock()
	lock := m.promptAdmissionLocks[key]
	if lock == nil {
		lock = &promptAdmissionLock{}
		m.promptAdmissionLocks[key] = lock
	}
	lock.refs++
	m.promptAdmissionMu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		m.promptAdmissionMu.Lock()
		lock.refs--
		if lock.refs == 0 && m.promptAdmissionLocks[key] == lock {
			delete(m.promptAdmissionLocks, key)
		}
		m.promptAdmissionMu.Unlock()
	}
}

// sessionPromptWorkspaceID returns the admission scope of a live session; "" is the User scope.
func sessionPromptWorkspaceID(session *Session) (string, error) {
	if session == nil || session.Info() == nil {
		return "", errors.New("session: prompt workspace is unavailable")
	}
	return strings.TrimSpace(session.Info().WorkspaceID), nil
}

func (m *Manager) newPromptAdmissionRequest(
	workspaceID string,
	req promptRequest,
	operation string,
	mode BusyInputMode,
) (store.SessionPromptAdmissionRequest, error) {
	fingerprint, err := promptAdmissionFingerprint(operation, mode, req)
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, err
	}
	annotations, err := redactBrowserAnnotations(req.browserAnnotationsJSON)
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, err
	}
	var legacyFingerprint string
	if annotations == "" {
		legacyFingerprint, err = promptAdmissionFingerprintVersion(operation, mode, req, "session-prompt/v4")
		if err != nil {
			return store.SessionPromptAdmissionRequest{}, err
		}
	}
	var unattributedFingerprint string
	if req.meta.Origin.IsExtension() && req.meta.Origin.InvocationSessionID == "" {
		previous := req
		previous.meta.Origin = nil
		unattributedFingerprint, err = promptAdmissionFingerprint(operation, mode, previous)
		if err != nil {
			return store.SessionPromptAdmissionRequest{}, err
		}
	}
	originMeta := acp.ClonePromptOriginMeta(req.meta.Origin)
	if originMeta != nil && originMeta.NotifyOnComplete {
		originMeta.ReplyWatchID = store.ReplyWatchID(req.target, req.messageID)
	}
	origin, err := encodeAdmissionOrigin(originMeta, req.extensionReplayBinding)
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, err
	}
	mentionsJSON, err := inputqueue.EncodeMentions(req.mentions)
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, fmt.Errorf("session: encode admitted mentions: %w", err)
	}
	admissionID, err := store.NewID("pad")
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, fmt.Errorf("session: generate prompt admission id: %w", err)
	}
	eventID, err := store.NewID("ev")
	if err != nil {
		return store.SessionPromptAdmissionRequest{}, fmt.Errorf("session: generate prompt admission event id: %w", err)
	}
	var toolGrantPlan store.PromptToolGrantPlan
	if req.toolGrantPlan != nil {
		toolGrantPlan = *req.toolGrantPlan
	}
	return store.SessionPromptAdmissionRequest{
		HumanSpawnOrigin:         req.humanSpawnOrigin,
		ToolGrantPlan:            toolGrantPlan,
		ID:                       admissionID,
		WorkspaceID:              workspaceID,
		SessionID:                req.target,
		MessageID:                req.messageID,
		IdempotencyKey:           req.idempotencyKey,
		Operation:                operation,
		FingerprintVersion:       sessionPromptFingerprintVersion,
		RequestFingerprint:       fingerprint,
		LegacyRequestFingerprint: legacyFingerprint,
		UnattributedFingerprint:  unattributedFingerprint,
		Origin:                   origin,
		Mode:                     string(mode),
		AuthoredText:             req.authoredMessage,
		Runtime:                  storeRuntimeSelection(req.runtime),
		SkillInvocations:         append([]commandpkg.Invocation(nil), req.skillInvocations...),
		MentionsJSON:             mentionsJSON,
		BrowserAnnotationsJSON:   annotations,
		HumanIngress:             req.humanIngress,
		AppIngress:               req.appIngress,
		Attachments:              storeAttachments(req.attachments),
		TurnID:                   req.turnID,
		EventID:                  eventID,
		Now:                      m.now(),
	}, nil
}

func promptAdmissionFingerprint(
	operation string,
	mode BusyInputMode,
	req promptRequest,
) (string, error) {
	return promptAdmissionFingerprintVersion(operation, mode, req, sessionPromptFingerprintVersion)
}

func promptAdmissionFingerprintVersion(
	operation string,
	mode BusyInputMode,
	req promptRequest,
	version string,
) (string, error) {
	runtime := storeRuntimeSelection(req.runtime).Normalize()
	attachmentIdentities := attachmentFingerprintIdentities(req.attachments)
	slices.Sort(attachmentIdentities)
	canonical := struct {
		Actor              string                            `json:"actor,omitempty"`
		NotifyOnComplete   *bool                             `json:"notify_on_complete,omitempty"`
		Version            string                            `json:"version"`
		Operation          string                            `json:"operation"`
		MessageID          string                            `json:"message_id"`
		AuthoredText       string                            `json:"authored_text"`
		Mode               string                            `json:"mode"`
		Provider           string                            `json:"provider"`
		Model              string                            `json:"model"`
		ReasoningEffort    string                            `json:"reasoning_effort"`
		Speed              string                            `json:"speed"`
		ACPOptions         []store.SessionACPOptionSelection `json:"acp_options,omitempty"`
		ExpectedTurnID     string                            `json:"expected_turn_id,omitempty"`
		SkillInvocations   []commandpkg.Invocation           `json:"skill_invocations,omitempty"`
		AttachmentIDs      []string                          `json:"attachment_ids,omitempty"`
		BrowserAnnotations json.RawMessage                   `json:"browser_annotations,omitempty"`
		// InReplyTo and Supersede are omitted when unset, so receipts admitted before they existed keep
		// their fingerprint.
		InReplyTo     string          `json:"in_reply_to,omitempty"`
		AfterTurnOnly bool            `json:"after_turn_only,omitempty"`
		Supersede     bool            `json:"supersede,omitempty"`
		SurfaceAction json.RawMessage `json:"surface_action,omitempty"`
	}{
		Version: version, Operation: strings.TrimSpace(operation),
		MessageID: strings.TrimSpace(req.messageID), AuthoredText: strings.TrimSpace(req.authoredMessage),
		Mode: strings.TrimSpace(string(mode)), Provider: runtime.Provider, Model: runtime.Model,
		ReasoningEffort: runtime.ReasoningEffort, Speed: runtime.Speed,
		ACPOptions:         store.CloneSessionACPOptionSelections(runtime.ACPOptions),
		ExpectedTurnID:     strings.TrimSpace(req.expectedTurnID),
		SkillInvocations:   append([]commandpkg.Invocation(nil), req.skillInvocations...),
		AttachmentIDs:      attachmentIdentities,
		BrowserAnnotations: json.RawMessage(store.NormalizeBrowserAnnotationsJSON(req.browserAnnotationsJSON)),
	}
	if version == sessionPromptFingerprintVersion {
		switch {
		case req.meta.Origin.IsComponent():
			canonical.Actor = req.meta.Origin.Provenance
			canonical.AuthoredText = req.authoredMessage
		case req.meta.Origin.IsExtension():
			canonical.Actor = store.ExtensionPromptActor(
				req.meta.Origin.Provenance,
				req.meta.Origin.InvocationSessionID,
			)
		case req.meta.Origin.IsSessionMessage():
			canonical.Actor = req.meta.Origin.Kind + ":" + req.meta.Origin.SessionID
		default:
			canonical.Actor = "operator"
		}
		canonical.NotifyOnComplete = new(req.notifyOnComplete)
		if req.meta.Origin != nil {
			canonical.InReplyTo = strings.TrimSpace(req.meta.Origin.InReplyTo)
			canonical.AfterTurnOnly = req.meta.Origin.AfterTurnOnly
		}
		canonical.Supersede = req.supersede
	}
	if req.surfaceAction != nil {
		actionIdentity, err := surfaceActionIdentity(req.surfaceAction)
		if err != nil {
			return "", err
		}
		canonical.AuthoredText = "compozy-surface-action"
		canonical.SurfaceAction = actionIdentity
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("session: encode prompt admission fingerprint: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

// surfaceActionIdentity encodes the surface, revision and action envelope one
// surface action admission binds to. It keeps the fingerprint stable for the
// same action and distinct for a different surface, revision or action.
func surfaceActionIdentity(action *SurfaceActionAdmission) (json.RawMessage, error) {
	encoded, err := json.Marshal(struct {
		SurfaceID string          `json:"surface_id"`
		Revision  int             `json:"revision"`
		Action    json.RawMessage `json:"action"`
	}{
		SurfaceID: action.SurfaceID,
		Revision:  action.ExpectedRevision,
		Action:    action.Action,
	})
	if err != nil {
		return nil, fmt.Errorf("session: encode surface action identity: %w", err)
	}
	return encoded, nil
}

func (m *Manager) claimPromptAdmission(
	ctx context.Context,
	req store.SessionPromptAdmissionRequest,
) (store.SessionPromptAdmission, *SendPromptResult, error) {
	if m.promptAdmissionStore == nil {
		return store.SessionPromptAdmission{}, nil, errPromptAdmissionStoreUnavailable
	}
	admission, _, err := m.promptAdmissionStore.ClaimSessionPromptAdmission(ctx, req)
	if err != nil {
		return store.SessionPromptAdmission{}, nil, err
	}
	if admission.State != store.SessionPromptAdmissionCompleted {
		return admission, nil, nil
	}
	replayed, err := sendPromptResultFromAdmission(admission)
	if err != nil {
		return store.SessionPromptAdmission{}, nil, err
	}
	replayed.Replayed = true
	return admission, &replayed, nil
}

func bindPromptAdmissionRequest(req promptRequest, admission store.SessionPromptAdmission) (promptRequest, error) {
	origin, err := decodePromptOrigin(admission.Origin)
	if err != nil {
		return req, err
	}
	req.meta.Origin = origin
	req.turnID = admission.TurnID
	req.eventID = admission.EventID
	req.messageID = admission.MessageID
	req.idempotencyKey = admission.IdempotencyKey
	req.runtime = runtimeSelectionFromStore(admission.Runtime)
	req.skillInvocations = append([]commandpkg.Invocation(nil), admission.SkillInvocations...)
	mentions, err := inputqueue.DecodeMentions(admission.MentionsJSON)
	if err != nil {
		return req, fmt.Errorf("session: restore admitted mentions: %w", err)
	}
	req.mentions = mentions
	req.browserAnnotationsJSON = admission.BrowserAnnotationsJSON
	req.humanIngress = admission.HumanIngress
	req.appIngress = admission.AppIngress
	req.attachments = attachmentMetaFromStore(admission.Attachments)
	return req, nil
}

// sendPromptResultFromAdmission replays the durable admission-time delivery and hold diagnostics.
func sendPromptResultFromAdmission(admission store.SessionPromptAdmission) (SendPromptResult, error) {
	if admission.Result == nil {
		return SendPromptResult{}, errors.New("session: completed prompt admission has no result")
	}
	stored := admission.Result
	result := SendPromptResult{
		TargetSessionID: admission.SessionID,
		ToolGrant:       stored.ToolGrant,
		Status:          stored.Status, Mode: BusyInputMode(stored.Mode),
		HeldReason: stored.HeldReason, HeldInstanceID: stored.HeldInstanceID,
		Delivery:      stored.Delivery,
		SteerDelivery: stored.SteerDelivery,
		MessageID:     admission.MessageID, IdempotencyKey: admission.IdempotencyKey,
		QueueEntryID: stored.QueueEntryID, QueuePosition: stored.QueuePosition,
		QueueGeneration: stored.QueueGeneration, PreviousTurnID: stored.PreviousTurnID,
		NewTurnID: stored.NewTurnID, CanceledQueuedEntries: stored.CanceledQueuedEntries,
	}
	if err := bindReplyWatchResult(admission, &result); err != nil {
		return SendPromptResult{}, err
	}
	if len(stored.Goal) > 0 {
		var goal GoalCommandResult
		if err := json.Unmarshal(stored.Goal, &goal); err != nil {
			return SendPromptResult{}, fmt.Errorf("session: decode replayed Goal result: %w", err)
		}
		result.Goal = &goal
	}
	return result, nil
}

// sessionPromptAdmissionResult encodes delivery and Goal data for durable idempotent replay.
func sessionPromptAdmissionResult(result SendPromptResult) (store.SessionPromptAdmissionResult, error) {
	stored := store.SessionPromptAdmissionResult{
		ToolGrant:  result.ToolGrant,
		HeldReason: result.HeldReason, HeldInstanceID: result.HeldInstanceID,
		Status: result.Status, Mode: string(result.Mode), Delivery: result.Delivery,
		SteerDelivery: result.SteerDelivery,
		QueueEntryID:  result.QueueEntryID,
		QueuePosition: result.QueuePosition, QueueGeneration: result.QueueGeneration,
		PreviousTurnID: result.PreviousTurnID, NewTurnID: result.NewTurnID,
		CanceledQueuedEntries: result.CanceledQueuedEntries,
	}
	if result.Goal != nil {
		encoded, err := json.Marshal(result.Goal)
		if err != nil {
			return store.SessionPromptAdmissionResult{}, fmt.Errorf("session: encode Goal prompt result: %w", err)
		}
		stored.Goal = encoded
	}
	return stored, nil
}
