package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type PromptAdmissionState string

const (
	PromptAdmissionUnknown   PromptAdmissionState = "unknown"
	PromptAdmissionQueued    PromptAdmissionState = "queued"
	PromptAdmissionRunning   PromptAdmissionState = "running"
	PromptAdmissionCompleted PromptAdmissionState = "completed"
	PromptAdmissionFailed    PromptAdmissionState = "failed"
	PromptAdmissionCanceled  PromptAdmissionState = "canceled"
)

type PromptAdmissionStatus struct {
	ReceiptMissing       bool
	ReservationRetryable bool
	State                PromptAdmissionState
	TurnID               string
	QueueEntryID         string
}

// PromptAdmissionStatus reports the durable outcome of one prompt for the specified session.
func (m *Manager) PromptAdmissionStatus(
	ctx context.Context, workspaceID, sessionID, key string,
) (PromptAdmissionStatus, error) {
	lookup, ok := m.promptAdmissionStore.(promptAdmissionLookup)
	if !ok {
		return PromptAdmissionStatus{}, errors.New("session: prompt admission lookup is not configured")
	}
	admission, found, err := lookup.LookupSessionPromptAdmission(ctx, workspaceID, sessionID, key)
	if err != nil {
		return PromptAdmissionStatus{}, err
	}
	if !found || admission.State == store.SessionPromptAdmissionReserved {
		return PromptAdmissionStatus{
			State: PromptAdmissionUnknown, ReceiptMissing: !found, ReservationRetryable: found,
		}, nil
	}
	if admission.Result != nil && admission.Result.QueueEntryID != "" {
		return m.queuedPromptAdmissionStatus(ctx, sessionID, admission.Result.QueueEntryID)
	}
	return m.promptAdmissionTurnStatus(ctx, sessionID, PromptAdmissionStatus{TurnID: admission.TurnID})
}

func (m *Manager) queuedPromptAdmissionStatus(
	ctx context.Context, sessionID, entryID string,
) (PromptAdmissionStatus, error) {
	if m.inputQueueStore == nil {
		return PromptAdmissionStatus{}, errors.New("session: input queue store is not configured")
	}
	entry, err := m.inputQueueStore.GetSessionInputQueueEntry(ctx, sessionID, entryID)
	if err != nil {
		return PromptAdmissionStatus{}, err
	}
	result := PromptAdmissionStatus{QueueEntryID: entryID}
	switch entry.Status {
	case store.SessionInputQueueStatusQueued, store.SessionInputQueueStatusDispatching:
		result.State = PromptAdmissionQueued
	case store.SessionInputQueueStatusCanceled:
		result.State = PromptAdmissionCanceled
	case store.SessionInputQueueStatusFailed:
		result.State = PromptAdmissionFailed
	case store.SessionInputQueueStatusSent:
		result.TurnID = entry.TurnID
		return m.promptAdmissionTurnStatus(ctx, sessionID, result)
	default:
		return PromptAdmissionStatus{}, errors.New("session: unknown input queue status")
	}
	return result, nil
}

func (m *Manager) promptAdmissionTurnStatus(
	ctx context.Context, sessionID string, result PromptAdmissionStatus,
) (PromptAdmissionStatus, error) {
	if result.TurnID == "" {
		return PromptAdmissionStatus{}, errors.New("session: admitted prompt has no turn identity")
	}
	// Inspect the live turn first so concurrent completion is still visible in the durable query.
	result.State = PromptAdmissionFailed
	if active, ok := m.Get(sessionID); ok && active.CurrentTurnID() == result.TurnID {
		result.State = PromptAdmissionRunning
	}
	events, err := m.Events(ctx, sessionID, store.EventQuery{
		TurnID: result.TurnID,
		Types:  []string{acp.EventTypeDone, acp.EventTypeError, restartInterruptedEvent, restartSkippedEvent},
		Limit:  1,
	})
	if err != nil {
		return PromptAdmissionStatus{}, err
	}
	if len(events) == 0 {
		return result, nil
	}
	switch events[0].Type {
	case acp.EventTypeError:
		result.State = PromptAdmissionFailed
		return result, nil
	case restartInterruptedEvent, restartSkippedEvent:
		result.State = PromptAdmissionCanceled
		return result, nil
	}
	event, err := transcript.UnmarshalAgentEvent(events[0].Content)
	if err != nil {
		return PromptAdmissionStatus{}, err
	}
	result.State = PromptAdmissionCompleted
	if event.PromptStopReason == acp.PromptStopReasonCancelled ||
		event.StopReason == string(acp.PromptStopReasonCancelled) {
		result.State = PromptAdmissionCanceled
	}
	return result, nil
}
