package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"go.opentelemetry.io/otel/trace"
)

type remotePromptSender struct {
	key            string
	replyRequestID string
	verifiedAt     time.Time
}

type promptRequest struct {
	remote                   *remotePromptSender
	extensionReplayBinding   *string
	delivery                 PromptDelivery
	turnID                   string
	runID                    string
	target                   string
	message                  string
	authoredMessage          string
	messageID                string
	idempotencyKey           string
	expectedTurnID           string
	eventID                  string
	runtime                  *RuntimeSelection
	turnSource               TurnSource
	meta                     acp.PromptMeta
	deliveryCtx              context.Context
	prepareDelivery          PromptDeliveryPreparer
	inputRecorded            bool
	requireSenderReservation bool
	releaseSlotBeforeHooks   bool
	// rejectIfBusy refuses a busy target instead of steering or queueing.
	rejectIfBusy bool
	// forceAgentCommand marks the operator command admission path, whose exact
	// text must pass the pre-submit hook before the durable dispatch commit.
	forceAgentCommand   bool
	resumeStopped       bool
	refuseIfStoppedBy   []string
	commitDispatch      func(context.Context) error
	commitGrantDispatch func(context.Context, []commandpkg.Invocation) error
	toolGrantPlan       *store.PromptToolGrantPlan
	skillInvocations    []commandpkg.Invocation
	// mentions are the verified @-mentions of authoredMessage, resolved against the target session.
	mentions               []mention.Mention
	attachments            []AttachmentMeta
	browserAnnotationsJSON string
	// humanIngress records that the human operator authored the prompt at admission; it persists on the
	// admission and queue rows, and unknown authorship stays false so session references fail closed.
	humanIngress     bool
	humanSpawnOrigin bool
	appIngress       bool
	notifyOnComplete bool
	// supersede replaces the same sender's older undispatched message to this target.
	supersede bool
	// Accepted steering retries retain the complete normalized event, including its timestamp and correlation.
	inputIdempotent bool
	inputEvent      *acp.AgentEvent
	queueEntryID    string
	// queued holds queue-dispatch-only state behind one pointer so sendPromptPreparation stays below hugeParam.
	queued *queuedPromptDispatch
	// queuedLinks are the spans that queued this request's inputs; its turn span starts as a root linked to them.
	queuedLinks []trace.Link
}

type queuedPromptDispatch struct {
	quotaWait *store.SessionInputQuotaWait
	batch     *queuedPromptBatch
	// restoredTurnID names the refused turn that recorded the input of a restored row.
	restoredTurnID string
}

func (r *promptRequest) setRestoredTurnID(turnID string) {
	if turnID == "" {
		return
	}
	if r.queued == nil {
		r.queued = &queuedPromptDispatch{}
	}
	r.queued.restoredTurnID = turnID
}

func (r promptRequest) quotaWaitValue() *store.SessionInputQuotaWait {
	if r.queued == nil {
		return nil
	}
	return r.queued.quotaWait
}

func (r *promptRequest) setQuotaWait(wait *store.SessionInputQuotaWait) {
	if wait == nil {
		if r.queued != nil {
			r.queued.quotaWait = nil
		}
		return
	}
	if r.queued == nil {
		r.queued = &queuedPromptDispatch{}
	}
	r.queued.quotaWait = wait
}

func (r promptRequest) batchState() *queuedPromptBatch {
	if r.queued == nil {
		return nil
	}
	return r.queued.batch
}

func (r *promptRequest) setBatch(batch *queuedPromptBatch) {
	if batch == nil {
		if r.queued != nil {
			r.queued.batch = nil
		}
		return
	}
	if r.queued == nil {
		r.queued = &queuedPromptDispatch{}
	}
	r.queued.batch = batch
}

func (r promptRequest) sender() remotePromptSender {
	if r.remote == nil {
		return remotePromptSender{}
	}
	return *r.remote
}

func (m *Manager) recordPromptInputEvent(
	ctx context.Context,
	session *Session,
	req *promptRequest,
) error {
	if req.inputRecorded {
		return nil
	}
	if req.queued != nil && req.queued.restoredTurnID != "" {
		// The turn that the provider refused already recorded this input.
		req.inputRecorded = true
		return nil
	}
	if strings.TrimSpace(req.authoredMessage) == "" && len(req.attachments) == 0 && req.browserAnnotationsJSON == "" {
		return errors.New("session: authored prompt message is required")
	}
	if session == nil {
		if active, ok := m.Get(req.target); ok {
			session = active
		}
	}

	event := m.preparePromptInputEvent(session, req)
	authored := req.authoredMessage
	// Recovery context belongs to the provider. Replay already includes the original input.
	if event.Synthetic.InputKind() == restartContinuationKind && strings.HasPrefix(authored, restartUncertainInput) {
		event.Text, authored = restartContinueMessage, restartContinueMessage
	}
	if session != nil {
		if inserted, err := m.recordPromptInputWithAuthoredText(
			ctx,
			session,
			event,
			authored,
			req.eventID,
			req.inputIdempotent,
		); err == nil {
			if inserted {
				m.observeOperatorMessage(ctx, req)
				m.notifyAgentEvent(ctx, session, event)
			}
			req.inputRecorded = true
			m.markSearchPending(ctx, req.target)
			return nil
		} else if !errors.Is(err, store.ErrClosed) {
			return fmt.Errorf("session: persist prompt message for %q: %w", req.target, err)
		}
	}
	inserted, err := m.recordInactivePromptInputEvent(
		ctx,
		req.target,
		event,
		authored,
		req.eventID,
	)
	if err != nil {
		return fmt.Errorf("session: persist prompt message for %q: %w", req.target, err)
	}
	if inserted {
		m.observeOperatorMessage(ctx, req)
	}
	req.inputRecorded = true
	m.markSearchPending(ctx, req.target)
	return nil
}

func (m *Manager) preparePromptInputEvent(session *Session, req *promptRequest) acp.AgentEvent {
	event := acp.AgentEvent{
		Type:      acp.EventTypeUserMessage,
		TurnID:    req.turnID,
		Timestamp: m.now(),
		Text:      req.message,
	}
	event = event.WithPromptOrigin(req.meta.Origin)
	event = event.WithPromptRuntime(promptRuntimeFromSelectionPointer(req.runtime))
	event = event.WithSkillInvocations(req.skillInvocations)
	event = event.WithMentions(req.mentions)
	if req.browserAnnotationsJSON != "" {
		event = event.WithBrowserAnnotations([]byte(req.browserAnnotationsJSON))
	}
	event = event.WithAttachments(promptEventAttachments(req.attachments))
	if messageID := strings.TrimSpace(req.messageID); messageID != "" {
		event = event.WithMessageID(messageID)
	}
	if req.turnSource == TurnSourceSynthetic {
		event.Type = acp.EventTypeSyntheticReentry
		event.Synthetic = clonePromptSyntheticMeta(req.meta.Synthetic)
		if event.Synthetic != nil {
			event.Synthetic.Goal = nil
		}
	}
	event = m.normalizeEvent(session, req.turnID, event)
	if req.inputIdempotent {
		if req.inputEvent == nil {
			prepared := m.enrichRecordedAgentEvent(session, event)
			req.inputEvent = &prepared
		}
		event = *req.inputEvent
	}
	return event
}

func promptEventAttachments(attachments []AttachmentMeta) []acp.EventAttachment {
	if len(attachments) == 0 {
		return nil
	}
	result := make([]acp.EventAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		result = append(result, acp.EventAttachment{
			ID:       attachment.ID,
			Name:     attachment.Name,
			MIMEType: attachment.MIMEType,
			Bytes:    attachment.Bytes,
			SHA256:   attachment.SHA256,
			Kind:     attachment.Kind,
			Width:    attachment.Width,
			Height:   attachment.Height,
		})
	}
	return result
}

func (m *Manager) recordInactivePromptInputEvent(
	ctx context.Context,
	sessionID string,
	event acp.AgentEvent,
	authoredText string,
	eventID string,
) (bool, error) {
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		return false, err
	}
	event.SessionID = sessionID
	payload, err := marshalAgentEventPreservingAuthoredText(event, authoredText)
	if err != nil {
		return false, err
	}
	persistedEventID, err := promptEventID(eventID)
	if err != nil {
		return false, err
	}
	persisted, inserted, err := m.appendDurableSessionEvent(ctx, sessionID, store.SessionEvent{
		ID:        persistedEventID,
		SessionID: sessionID,
		TurnID:    event.TurnID,
		Type:      event.Type,
		AgentName: meta.AgentName,
		Content:   payload,
		Timestamp: event.Timestamp,
	})
	if err != nil {
		return false, err
	}
	if !inserted {
		return false, nil
	}
	m.publishSessionEventByID(ctx, sessionID, persisted)
	m.notifyAgentEventFromInfo(ctx, m.sessionInfoFromMeta(ctx, &meta), event)
	return true, nil
}

func promptEventID(eventID string) (string, error) {
	if normalized := strings.TrimSpace(eventID); normalized != "" {
		return normalized, nil
	}
	generatedID, err := store.NewID("ev")
	if err != nil {
		return "", fmt.Errorf("session: generate prompt event id: %w", err)
	}
	return generatedID, nil
}

func clonePromptSyntheticMeta(meta *acp.PromptSyntheticMeta) *acp.PromptSyntheticMeta {
	if meta == nil {
		return nil
	}
	cloned := meta.Normalize()
	if cloned.IsZero() {
		return nil
	}
	return &cloned
}

// WithOperatorMessageObserver observes a new persisted operator message once.
func WithOperatorMessageObserver(observe func(context.Context, string)) Option {
	return func(m *Manager) { m.operatorMessageObserver = observe }
}

func (m *Manager) observeOperatorMessage(ctx context.Context, req *promptRequest) {
	if m.operatorMessageObserver != nil && req.operatorAuthored() && isOperatorPromptMeta(req.meta) &&
		!req.appIngress &&
		(req.meta.Origin == nil || req.meta.Origin.Kind == acp.PromptOriginKindOperator) {
		m.operatorMessageObserver(ctx, req.target)
	}
}
