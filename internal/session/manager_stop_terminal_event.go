package session

import (
	"context"
	"errors"
	"log/slog"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

var errStopReceiptPersistence = errors.New("session: stop recovery receipt was not persisted")

func (m *Manager) recordSessionStoppedEvent(
	ctx context.Context,
	session *Session,
	waitErr error,
	promptOwnsTerminalFailure bool,
) error {
	if session.stopTerminalRecorded {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	normalizedStop := session.stopTerminalEvent
	if normalizedStop == nil {
		event, err := m.prepareSessionStoppedEvent(session, waitErr)
		if err != nil {
			return err
		}
		session.stopTerminalEvent = &event
		normalizedStop = &event
	}
	var recorderErr error
	write := func(ctx context.Context, recorder EventRecorder, event store.SessionEvent) (store.SessionEvent, error) {
		if err := m.persistActiveStopReceipt(ctx, session, &event); err != nil {
			return store.SessionEvent{}, errors.Join(errStopReceiptPersistence, err)
		}
		persisted, err := recordIdempotentSessionEvent(ctx, recorder, event)
		if err == nil {
			return persisted, nil
		}
		recorderErr = err
		persisted, _, storedErr := m.appendStoredSessionEvent(ctx, session.ID, event)
		return persisted, storedErr
	}
	if err := m.recordEventWithWriter(ctx, session, *normalizedStop, "", write); err != nil {
		return errors.Join(err, recorderErr)
	}
	if session.stopCause == CauseInactivity {
		if err := m.recordSupervisionEvent(
			ctx, session, "session.supervision_stopped", session.Info().Supervision,
		); err != nil {
			return errors.Join(err, recorderErr)
		}
	}
	session.stopTerminalRecorded = true
	m.logStoppedSession(ctx, session, waitErr)
	m.notifyAgentEvent(ctx, session, *normalizedStop)
	if kind, summary, evidence, ok := sessionStoppedTranscriptMarker(*normalizedStop); ok &&
		(!promptOwnsTerminalFailure || kind != transcript.MarkerProviderFailure) {
		m.emitTranscriptMarker(ctx, session, normalizedStop.TurnID, kind, summary, evidence)
	}
	return recorderErr
}

// Emit one lifecycle record after the durable stop receipt. A retried
// persistence pass must not repeat it. Process output stays in the crash bundle.
func (m *Manager) logStoppedSession(ctx context.Context, session *Session, waitErr error) {
	info := session.Info()
	cause, _ := session.stopCauseDetail()
	level := slog.LevelInfo
	if info.StopReason == store.StopAgentCrashed || info.StopReason == store.StopError {
		level = slog.LevelWarn
	}
	attrs := []slog.Attr{slog.String("stop_reason", string(info.StopReason)), slog.String("stop_cause", cause.String())}
	if failure := info.Failure; failure != nil {
		attrs = append(
			attrs,
			slog.String("failure_kind", string(failure.Kind)),
			slog.String("reason_code", string(failure.ReasonCode)),
		)
	}
	if waitErr != nil {
		attrs = append(attrs, slog.String("cause", diagnostics.FailureReason(waitErr)))
	}
	m.sessionLogger(session).LogAttrs(ctx, level, "session.stopped", attrs...)
}

func (m *Manager) prepareSessionStoppedEvent(session *Session, waitErr error) (acp.AgentEvent, error) {
	stopReason := store.StopReason("")
	if info := session.Info(); info != nil {
		stopReason = info.StopReason
	}
	turnID, err := m.sessionStopTurnID(session)
	if err != nil {
		return acp.AgentEvent{}, err
	}
	stopEvent := acp.AgentEvent{
		Type:       EventTypeSessionStopped,
		TurnID:     turnID,
		Timestamp:  m.now(),
		StopReason: string(stopReason),
	}
	if waitErr != nil {
		if failure := store.CloneSessionFailure(session.Info().Failure); failure != nil {
			stopEvent.Failure = failure
			stopEvent.Error = failureSummary(failure, waitErr.Error())
		} else {
			stopEvent.Error = diagnostics.RedactAndBound(waitErr.Error(), maxSessionFailureSummaryBytes)
		}
		if proc := session.processHandle(); proc != nil {
			stopEvent.Text = diagnostics.RedactAndBound(proc.Stderr(), maxCrashEvidenceBytes)
		}
	}

	normalized := m.normalizeEvent(session, stopEvent.TurnID, stopEvent).WithEventID(sessionStopEventID(turnID))
	return m.enrichRecordedAgentEvent(session, normalized), nil
}

func recordIdempotentSessionEvent(
	ctx context.Context,
	recorder EventRecorder,
	event store.SessionEvent,
) (store.SessionEvent, error) {
	if appender, ok := recorder.(idempotentSessionEventAppender); ok {
		persisted, _, err := appender.AppendEventIfAbsent(ctx, event)
		return persisted, err
	}
	return recordPersistedSessionEvent(ctx, recorder, event)
}
