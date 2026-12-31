package session

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	// quotaContinuePromptHeader is the fixed operator-approved prompt sent when resuming after partial output.
	quotaContinuePromptHeader = "The provider account had no quota and the turn stopped. " +
		"Quota is available again. Check the present state of your work, then continue from where you stopped. " +
		"Do not repeat completed steps."

	// quotaContinueSyntheticReason identifies why a synthetic continue prompt was queued after quota wait.
	quotaContinueSyntheticReason = "provider_quota_reopened"

	// quotaContinueUnknownResult marks a tool call that has no recorded result in the transcript.
	quotaContinueUnknownResult = "result unknown, check before you repeat it"

	// quotaContinueMaxToolCalls caps the number of recent tool calls appended to a continue prompt.
	quotaContinueMaxToolCalls = 5

	// quotaContinueSummaryMaxBytes bounds each redacted tool summary and result snippet.
	quotaContinueSummaryMaxBytes = 256

	quotaEvidenceModeKey    = "mode"
	quotaEvidenceStatusKey  = "status"
	quotaEvidenceAttemptKey = "attempt"
	quotaEvidenceReasonKey  = "reason"
)

func snapshotQuotaTurnInput(req promptRequest, message string) *quotaTurnInputSnapshot {
	var origin json.RawMessage
	if req.meta.Origin != nil {
		if encoded, err := json.Marshal(req.meta.Origin); err == nil {
			origin = encoded
		}
	}
	var syntheticKind string
	if req.meta.Synthetic != nil {
		syntheticKind = strings.TrimSpace(req.meta.Synthetic.Kind)
	}
	var runtime store.SessionInputRuntime
	if req.runtime != nil {
		runtime = store.SessionInputRuntime{
			Provider:        req.runtime.Provider,
			Model:           req.runtime.Model,
			ReasoningEffort: req.runtime.ReasoningEffort,
			Speed:           string(req.runtime.Speed),
			ACPOptions:      storeOptionSelectionsFromACP(req.runtime.ACPOptions),
		}
	}
	attachments := make([]store.SessionInputAttachment, 0, len(req.attachments))
	for _, att := range req.attachments {
		attachments = append(attachments, store.SessionInputAttachment{
			ID:       att.ID,
			Name:     att.Name,
			MIMEType: att.MIMEType,
			Bytes:    att.Bytes,
			SHA256:   att.SHA256,
			Kind:     att.Kind,
			Width:    att.Width,
			Height:   att.Height,
		})
	}
	return &quotaTurnInputSnapshot{
		text:                   cmp.Or(req.authoredMessage, message),
		authoredText:           cmp.Or(req.authoredMessage, message),
		runtime:                runtime,
		skillInvocations:       append([]commandpkg.Invocation(nil), req.skillInvocations...),
		mentions:               cloneMentions(req.mentions),
		browserAnnotationsJSON: req.browserAnnotationsJSON,
		humanIngress:           req.humanIngress,
		appIngress:             req.appIngress,
		attachments:            attachments,
		origin:                 origin,
		turnSource:             req.turnSource,
		delivery:               req.delivery,
		synthetic:              clonePromptSyntheticMeta(req.meta.Synthetic),
		syntheticKind:          syntheticKind,
		refused:                refusedBatchOf(&req),
		messageID:              req.messageID,
	}
}

func (m *Manager) enqueueQuotaWaitForTurn(
	ctx context.Context,
	turnState *promptTurnDispatchState,
	wait *store.SessionInputQuotaWait,
) (store.SessionInputQueueEntry, bool, error) {
	if m == nil || m.inputQueue == nil || turnState == nil || turnState.session == nil || wait == nil {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf("session: quota wait queue is unavailable")
	}
	return m.enqueueQuotaWaitForInput(
		ctx,
		turnState.session.ID,
		turnState.quotaInput,
		turnState.userMessage,
		turnState.turnSource,
		wait,
	)
}

func (m *Manager) enqueueQuotaWaitForInput(
	ctx context.Context,
	sessionID string,
	snap *quotaTurnInputSnapshot,
	fallbackMessage string,
	fallbackSource TurnSource,
	wait *store.SessionInputQuotaWait,
) (store.SessionInputQueueEntry, bool, error) {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" || wait == nil {
		return store.SessionInputQueueEntry{}, false, fmt.Errorf("session: quota wait queue is unavailable")
	}
	gen, err := m.currentInputGeneration(ctx, sessionID)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	insert, err := m.buildQuotaWaitInsert(sessionID, gen, snap, fallbackMessage, fallbackSource, wait)
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	return m.inputQueue.EnqueueQuotaWait(ctx, insert)
}

func (m *Manager) buildQuotaWaitInsert(
	sessionID string,
	generation int64,
	snap *quotaTurnInputSnapshot,
	fallbackMessage string,
	fallbackSource TurnSource,
	wait *store.SessionInputQuotaWait,
) (store.SessionInputQueueInsert, error) {
	now := m.now().UTC()
	if wait.Mode == store.SessionInputQuotaWaitModeContinue {
		return m.buildContinueQuotaWaitInsert(sessionID, generation, snap, wait, now)
	}
	return m.buildReplayQuotaWaitInsert(sessionID, generation, snap, fallbackMessage, fallbackSource, wait, now)
}

func (m *Manager) buildContinueQuotaWaitInsert(
	sessionID string,
	generation int64,
	snap *quotaTurnInputSnapshot,
	wait *store.SessionInputQuotaWait,
	now time.Time,
) (store.SessionInputQueueInsert, error) {
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	runID, err := m.newPromptRunID()
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	metaJSON, err := json.Marshal(acp.PromptSyntheticMeta{
		Kind:   store.ProviderQuotaResumeKind,
		Reason: quotaContinueSyntheticReason,
	})
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	var runtime *store.SessionInputRuntime
	if snap != nil {
		r := snap.runtime
		runtime = &r
	}
	return store.SessionInputQueueInsert{
		SessionID:         sessionID,
		MessageID:         store.QuotaWaitMessageID(wait.SourceTurnID),
		TurnID:            turnID,
		Mode:              store.SessionInputQueueModeQueue,
		Delivery:          store.SessionInputDeliveryAfterTurn,
		Text:              quotaContinuePromptHeader,
		Runtime:           runtime,
		OwnerKind:         store.SessionInputOwnerSynthetic,
		SyntheticPrompt:   &store.SessionInputSyntheticPrompt{RunID: runID, Metadata: metaJSON},
		QuotaWait:         wait.Clone(),
		SessionGeneration: generation,
		OriginClass:       store.SessionInputOriginClassSynthetic,
		Now:               now,
	}, nil
}

func (m *Manager) buildReplayQuotaWaitInsert(
	sessionID string,
	generation int64,
	snap *quotaTurnInputSnapshot,
	fallbackMessage string,
	fallbackSource TurnSource,
	wait *store.SessionInputQuotaWait,
	now time.Time,
) (store.SessionInputQueueInsert, error) {
	if snap == nil {
		snap = &quotaTurnInputSnapshot{
			text:         fallbackMessage,
			authoredText: fallbackMessage,
			turnSource:   fallbackSource,
			humanIngress: fallbackSource != TurnSourceSynthetic,
		}
	}
	var mentionsJSON string
	if len(snap.mentions) > 0 {
		if encoded, err := json.Marshal(snap.mentions); err == nil {
			mentionsJSON = string(encoded)
		}
	}
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	refused, err := m.refusedBatchWithTurns(snap.refused)
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	r := snap.runtime
	enqueuedAt := now
	if !wait.WaitStartedAt.IsZero() {
		enqueuedAt = wait.WaitStartedAt.UTC()
	}
	insert := store.SessionInputQueueInsert{
		Refused:                refused,
		SessionID:              sessionID,
		MessageID:              store.QuotaWaitMessageID(wait.SourceTurnID),
		TurnID:                 turnID,
		Mode:                   store.SessionInputQueueModeQueue,
		Delivery:               store.SessionInputDeliveryAfterTurn,
		Text:                   cmp.Or(snap.authoredText, snap.text),
		Runtime:                &r,
		SkillInvocations:       append([]commandpkg.Invocation(nil), snap.skillInvocations...),
		MentionsJSON:           mentionsJSON,
		BrowserAnnotationsJSON: snap.browserAnnotationsJSON,
		HumanIngress:           snap.humanIngress,
		AppIngress:             snap.appIngress,
		Origin:                 append(json.RawMessage(nil), snap.origin...),
		Attachments:            append([]store.SessionInputAttachment(nil), snap.attachments...),
		SessionGeneration:      generation,
		QuotaWait:              wait.Clone(),
		Now:                    enqueuedAt,
	}
	if snap.turnSource == TurnSourceSynthetic {
		insert.OriginClass = store.SessionInputOriginClassSynthetic
		if err := m.attachSyntheticReplayPrompt(&insert, snap); err != nil {
			return store.SessionInputQueueInsert{}, err
		}
	}
	return insert, nil
}

func (m *Manager) attachSyntheticReplayPrompt(
	insert *store.SessionInputQueueInsert,
	snap *quotaTurnInputSnapshot,
) error {
	if snap.synthetic == nil {
		return nil
	}
	runID := strings.TrimSpace(snap.synthetic.TaskRunID)
	if runID == "" {
		var err error
		if runID, err = m.newPromptRunID(); err != nil {
			return err
		}
	}
	metaJSON, err := json.Marshal(snap.synthetic)
	if err != nil {
		return err
	}
	insert.OwnerKind = store.SessionInputOwnerSynthetic
	insert.SyntheticPrompt = &store.SessionInputSyntheticPrompt{
		Delivery: string(snap.delivery),
		RunID:    runID,
		Metadata: metaJSON,
	}
	return nil
}

// buildQuotaContinuePrompt constructs the continue prompt at dispatch time with up to 5 recent tool calls.
func (m *Manager) buildQuotaContinuePrompt(ctx context.Context, sessionID string) string {
	calls := m.recentToolCallsForQuotaContinue(ctx, sessionID, quotaContinueMaxToolCalls)
	if len(calls) == 0 {
		return quotaContinuePromptHeader
	}
	var b strings.Builder
	b.WriteString(quotaContinuePromptHeader)
	b.WriteString("\n\nRecent tool calls:\n")
	for _, call := range calls {
		b.WriteString("- ")
		b.WriteString(call.name)
		if call.summary != "" {
			b.WriteString(" (")
			b.WriteString(call.summary)
			b.WriteString(")")
		}
		b.WriteString(": ")
		if call.hasResult {
			b.WriteString(call.result)
		} else {
			b.WriteString(quotaContinueUnknownResult)
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

type quotaContinueToolCall struct {
	id        string
	name      string
	summary   string
	result    string
	hasResult bool
}

func (m *Manager) recentToolCallsForQuotaContinue(
	ctx context.Context,
	sessionID string,
	limit int,
) []quotaContinueToolCall {
	if m == nil || strings.TrimSpace(sessionID) == "" || limit <= 0 {
		return nil
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	events, err := m.Events(readCtx, sessionID, store.EventQuery{
		Limit: 200,
		Types: []string{acp.EventTypeToolCall, acp.EventTypeToolResult},
	})
	if err != nil || len(events) == 0 {
		return nil
	}
	resultsByID := make(map[string]string)
	ordered := make([]quotaContinueToolCall, 0, len(events))
	for _, row := range events {
		ev, decErr := transcript.UnmarshalAgentEvent(row.Content)
		if decErr != nil {
			continue
		}
		callID := strings.TrimSpace(ev.ToolCallID)
		switch row.Type {
		case acp.EventTypeToolResult:
			if callID != "" {
				resText := firstTrimmedNonEmpty(ev.Error, ev.Text, string(ev.Raw))
				if resText == "" {
					resText = cmp.Or(strings.TrimSpace(ev.ToolStatus()), "completed")
				}
				resultsByID[callID] = diagnostics.RedactAndBound(resText, quotaContinueSummaryMaxBytes)
			}
		case acp.EventTypeToolCall:
			name := firstTrimmedNonEmpty(ev.ToolName(), ev.Title, "tool")
			summary := diagnostics.RedactAndBound(
				firstTrimmedNonEmpty(ev.Title, ev.Text, string(ev.Raw)),
				quotaContinueSummaryMaxBytes,
			)
			ordered = append(ordered, quotaContinueToolCall{
				id:      callID,
				name:    diagnostics.RedactAndBound(name, 80),
				summary: summary,
			})
		}
	}
	if len(ordered) > limit {
		ordered = ordered[len(ordered)-limit:]
	}
	for i := range ordered {
		if ordered[i].id != "" {
			if res, ok := resultsByID[ordered[i].id]; ok {
				ordered[i].hasResult = true
				ordered[i].result = res
			}
		}
	}
	return ordered
}

func formatQuotaWaitDuration(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	totalMinutes := int(d.Round(time.Minute) / time.Minute)
	hours := totalMinutes / 60
	minutes := totalMinutes % 60
	if hours == 0 {
		return fmt.Sprintf("%dm", minutes)
	}
	if minutes == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh %dm", hours, minutes)
}

func (m *Manager) emitQuotaWaitStartedMarker(
	ctx context.Context,
	target *Session,
	turnID string,
	key quotaGateKey,
	mode string,
	until *time.Time,
) {
	evidence := map[string]any{
		runtimeChangedEvidenceProviderKey: key.provider,
		quotaEvidenceModeKey:              mode,
		quotaEvidenceStatusKey:            "started",
	}
	if until != nil && !until.IsZero() {
		evidence["until"] = until.UTC().Format(time.RFC3339)
	}
	m.emitTranscriptMarker(
		ctx, target, turnID, transcript.MarkerProviderQuotaWait,
		"Waiting for provider quota.",
		evidence,
	)
}

func (m *Manager) logQuotaWaitStarted(
	ctx context.Context, target *Session, key quotaGateKey, mode string, attempt int, until *time.Time, entryID string,
) {
	attrs := []any{
		runtimeChangedEvidenceProviderKey, key.provider, "model", key.model,
		quotaEvidenceModeKey, mode, quotaEvidenceAttemptKey, attempt, "entry_id", entryID,
	}
	if until != nil && !until.IsZero() {
		attrs = append(attrs, "until", until.UTC().Format(time.RFC3339))
	}
	m.sessionLogger(target).InfoContext(ctx, "session.quota_wait.started", attrs...)
}

func (m *Manager) logQuotaWaitResumed(
	ctx context.Context, target *Session, key quotaGateKey, mode string, attempt int, waited time.Duration,
) {
	m.sessionLogger(target).InfoContext(ctx, "session.quota_wait.resumed",
		runtimeChangedEvidenceProviderKey, key.provider, "model", key.model,
		quotaEvidenceModeKey, mode, quotaEvidenceAttemptKey, attempt,
		"waited_ms", waited.Milliseconds(),
	)
}

func (m *Manager) logQuotaWaitEnded(
	ctx context.Context, target *Session, key quotaGateKey, mode string, attempt int, reason string,
) {
	m.sessionLogger(target).InfoContext(ctx, "session.quota_wait.ended",
		runtimeChangedEvidenceProviderKey, key.provider, "model", key.model,
		quotaEvidenceModeKey, mode, quotaEvidenceAttemptKey, attempt, "reason", reason,
	)
}

func (m *Manager) hasMoreQueuedRowsForSession(ctx context.Context, sessionID string) bool {
	if m == nil || m.inputQueue == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	_, ok, err := m.inputQueue.PeekNext(ctx, sessionID)
	return err == nil && ok
}

func (m *Manager) refreshQuotaWaitSession(ctx context.Context, target *Session) {
	if m == nil || target == nil {
		return
	}
	wait, _, waitErr := m.QuotaWaitForSession(ctx, target.ID)
	var state *SupervisionState
	if m.workSignals.hasExternalSources() {
		state = m.workSignals.Inspect(ctx, target.ID, m.now().UTC())
	}
	target.mu.Lock()
	if waitErr == nil {
		target.quotaWait = wait.Clone()
	}
	if state != nil {
		target.installSupervisionLocked(state)
	}
	target.mu.Unlock()
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, target.Info()))
}

func (m *Manager) refreshQuotaWaitSessionsForProvider(providerID string) {
	if m == nil {
		return
	}
	ctx := m.fallbackLifecycleContext()
	for _, s := range m.List() {
		if s == nil {
			continue
		}
		if providerID != "" && s.Provider != providerID {
			continue
		}
		if live, ok := m.Get(s.ID); ok {
			m.refreshQuotaWaitSession(ctx, live)
		}
	}
}
