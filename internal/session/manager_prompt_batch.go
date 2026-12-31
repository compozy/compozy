package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) handlePromptPumpChunkBatch(
	ctx context.Context,
	deliveryCtx context.Context,
	session *Session,
	turnState *promptTurnDispatchState,
	out chan<- acp.AgentEvent,
	loop *promptPumpLoopState,
	events []acp.AgentEvent,
	fatal *promptPumpFatal,
) (*store.SessionFailure, string, bool) {
	if len(events) > 0 && m.discardStoppedPromptEvent(ctx, session, turnState.turnID, events[0].Type) {
		return nil, "", false
	}
	normalized := make([]acp.AgentEvent, 0, len(events))
	for _, event := range events {
		next, skip := m.preparePromptPumpEventForDelivery(ctx, session, turnState, loop, event, false, false, fatal)
		if skip {
			continue
		}
		if err := normalizePromptCost(ctx, turnState, &next); err != nil {
			if m.discardPromptEventAfterStop(ctx, session, turnState.turnID, next.Type, err) {
				return nil, "", false
			}
			failure, errorText := m.promptPersistenceFailure(session, turnState.turnID, err)
			return failure, errorText, true
		}
		normalized = append(normalized, next)
	}
	if len(normalized) == 0 {
		return nil, "", false
	}

	if loop.activity != nil {
		loop.activity.observeEventBatch(normalized)
	}
	if err := m.recordPromptEventBatch(ctx, session, normalized); err != nil {
		if m.discardPromptEventAfterStop(ctx, session, turnState.turnID, normalized[0].Type, err) {
			return nil, "", false
		}
		failure, errorText := m.promptPersistenceFailure(session, turnState.turnID, err)
		return failure, errorText, true
	}

	for _, event := range normalized {
		if m.discardStoppedPromptEvent(ctx, session, turnState.turnID, event.Type) {
			return nil, "", false
		}
		m.observeQuotaTurnEvent(ctx, session, turnState, &event)
		turnState.recovery.observeDelivered(event.Type)
		loop.fileMutations.Observe(event)
		m.emitFileMutationMarkerBeforeTerminalNotification(ctx, session, turnState, loop, event)
		m.notifyManagedPromptEvent(ctx, session, turnState, event)
		if kind, summary, evidence, ok := promptTranscriptMarker(event); ok {
			m.emitTranscriptMarker(ctx, session, turnState.turnID, kind, summary, evidence)
		}
		fatalPromptFailure := promptFatalFailure(event)
		if stop := m.sendPromptPumpEvent(ctx, deliveryCtx, out, loop, event, false); stop {
			return fatalPromptFailure, event.Error, true
		}
		if stop := m.finishPromptTurnIfNeeded(ctx, turnState, loop, event); stop {
			return fatalPromptFailure, event.Error, true
		}
	}
	return nil, "", false
}

func (m *Manager) recordPromptEventBatch(
	ctx context.Context,
	session *Session,
	events []acp.AgentEvent,
) error {
	recorder := session.recorderHandle()
	if recorder == nil {
		return errors.New("session: event recorder is not available")
	}

	storeEvents := make([]store.SessionEvent, 0, len(events))
	for _, event := range events {
		enriched := m.enrichRecordedAgentEvent(session, event)
		payload, err := marshalAgentEvent(enriched)
		if err != nil {
			return err
		}
		m.dispatchEventPreRecord(ctx, session, enriched, payload)
		storeEvents = append(storeEvents, store.SessionEvent{
			ID:        strings.TrimSpace(enriched.EventIDValue()),
			TurnID:    enriched.TurnID,
			Type:      enriched.Type,
			AgentName: session.currentAgentName(),
			Content:   payload,
			Timestamp: enriched.Timestamp,
		})
	}

	persisted, err := recordPersistedSessionEventBatch(ctx, recorder, storeEvents)
	if err != nil {
		return err
	}
	for _, event := range events {
		m.recordPromptTokenUsageProjection(ctx, session, recorder, event)
	}
	for _, event := range events {
		if err := m.persistAdvertisedCommandsFromEvent(ctx, session, event); err != nil {
			return err
		}
	}

	for _, event := range persisted {
		m.dispatchPersistedRecordedEvent(ctx, session, event)
	}
	return nil
}

func (m *Manager) dispatchPersistedRecordedEvent(
	ctx context.Context,
	session *Session,
	persisted store.SessionEvent,
) {
	event, err := transcript.UnmarshalAgentEvent(persisted.Content)
	if err != nil {
		m.sessionLogger(session).Warn(
			"session: unmarshal persisted prompt event failed",
			"sequence",
			persisted.Sequence,
			"error",
			err,
		)
		event = acp.AgentEvent{}
	}
	if event.Type == "" {
		event.Type = persisted.Type
	}
	if event.TurnID == "" {
		event.TurnID = persisted.TurnID
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = persisted.Timestamp
	}

	m.recordPersistedWorkProgress(session, event)
	m.publishNativeSubagentEvent(ctx, session, persisted, event)
	m.dispatchEventPostRecord(ctx, session, event, persisted.Content, persisted.Sequence)
	m.dispatchSessionMessagePersisted(ctx, session, event, persisted, persisted.Content)
	m.publishSessionEvent(ctx, session, persisted)
	m.publishSessionCatalogWakeForEvent(session, event)
}

type persistedSessionEventBatchRecorder interface {
	RecordPersistedBatch(context.Context, []store.SessionEvent) ([]store.SessionEvent, error)
}

func recordPersistedSessionEventBatch(
	ctx context.Context,
	recorder EventRecorder,
	events []store.SessionEvent,
) ([]store.SessionEvent, error) {
	if batchRecorder, ok := recorder.(persistedSessionEventBatchRecorder); ok {
		return batchRecorder.RecordPersistedBatch(ctx, events)
	}
	persisted := make([]store.SessionEvent, 0, len(events))
	for _, event := range events {
		row, err := recordPersistedSessionEvent(ctx, recorder, event)
		if err != nil {
			return nil, err
		}
		persisted = append(persisted, row)
	}
	return persisted, nil
}
