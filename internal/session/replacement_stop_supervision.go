package session

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	replacementStopRetryInitial = 5 * time.Second
	replacementStopRetryMaximum = 5 * time.Minute
)

// WithReplacementStopRetryDelays sets the initial and maximum retry delay for unfinished replacement stops.
func WithReplacementStopRetryDelays(initial, maximum time.Duration) Option {
	return func(m *Manager) {
		if initial > 0 {
			m.replacementStopInitialDelay = initial
		}
		if maximum > 0 {
			m.replacementStopMaximumDelay = maximum
		}
		m.replacementStopMaximumDelay = max(m.replacementStopMaximumDelay, m.replacementStopInitialDelay)
	}
}

type replacementStopRetry struct {
	next  time.Time
	delay time.Duration
	state string
}

// SweepReplacementStops retries unfinished stops independently of session supervision.
func (m *Manager) SweepReplacementStops(ctx context.Context, now time.Time) error {
	m.replacementStopSweepMu.Lock()
	defer m.replacementStopSweepMu.Unlock()
	started := m.now()
	edges, err := m.pendingReplacementStops(ctx)
	if err != nil {
		return err
	}
	if m.replacementStopRetries == nil {
		m.replacementStopRetries = make(map[store.SessionReplacementEdge]replacementStopRetry)
	}
	for edge := range m.replacementStopRetries {
		if !slices.Contains(edges, edge) {
			delete(m.replacementStopRetries, edge)
		}
	}
	for _, edge := range edges {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		retry := m.replacementStopRetries[edge]
		if now.Before(retry.next) || m.replacementAdmissionInProgress(edge.SourceID) {
			continue
		}
		m.retryReplacementStop(ctx, edge, retry, now, started)
	}
	return nil
}

func (m *Manager) pendingReplacementStops(ctx context.Context) ([]store.SessionReplacementEdge, error) {
	derivations, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok {
		return nil, nil
	}
	edges, err := derivations.PendingReplacementStops(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	stopIDs := make([]string, 0, len(m.stopRuns)+len(m.finalizing))
	for id := range m.stopRuns {
		stopIDs = append(stopIDs, id)
	}
	for id := range m.finalizing {
		if m.stopRuns[id] == nil {
			stopIDs = append(stopIDs, id)
		}
	}
	m.mu.RUnlock()
	for _, id := range stopIDs {
		if !m.hasPendingStopSettlement(id) {
			continue
		}
		child, err := derivations.SessionReplacement(ctx, id)
		if err != nil {
			return nil, err
		}
		edge := store.SessionReplacementEdge{SourceID: id, ChildID: child}
		if child != "" && !slices.Contains(edges, edge) {
			edges = append(edges, edge)
		}
	}
	return edges, nil
}

func (m *Manager) retryReplacementStop(
	ctx context.Context, edge store.SessionReplacementEdge, retry replacementStopRetry, now, sweepStarted time.Time,
) {
	err := m.stopReplacedSource(ctx, edge.SourceID, edge.ChildID)
	if err == nil {
		if retry.state != "" {
			m.logger.InfoContext(ctx, "session: replacement stop settled",
				"source_session_id", edge.SourceID, "child_session_id", edge.ChildID)
		}
		delete(m.replacementStopRetries, edge)
		return
	}
	state := "stop_failed"
	switch {
	case m.hasPendingStopSettlement(edge.SourceID) || errors.Is(err, ErrRecoveryPersistence):
		state = "persistence_pending"
	case errors.Is(err, ErrStopVerificationFailed):
		state = "exit_unverified"
	case m.classifyRecoveredStopError(ctx, edge.SourceID, err) == nil:
		state = "exit_verified"
	}
	if retry.state != state {
		m.logger.WarnContext(ctx, "session: replacement stop incomplete",
			"source_session_id", edge.SourceID, "child_session_id", edge.ChildID, "state", state, "error", err)
	}
	delay := m.replacementStopMaximumDelay
	if retry.delay <= delay/2 {
		delay = max(m.replacementStopInitialDelay, retry.delay*2)
	}
	// Include earlier attempts when translating completion to the caller's clock.
	elapsed := max(m.now().Sub(sweepStarted), 0)
	m.replacementStopRetries[edge] = replacementStopRetry{next: now.Add(elapsed + delay), delay: delay, state: state}
}

func (m *Manager) prepareReplacementStopSettlement(
	ctx context.Context, run *sessionStopRun,
) {
	session := run.session
	m.lifecycleMu.Lock()
	current, active := m.Get(session.ID)
	err := errStopDeclined
	if active && current == session {
		err = run.guard.check(ctx, session.Info())
	}
	m.lifecycleMu.Unlock()
	if err != nil {
		m.failStopPreparation(run, err)
		return
	}
	run.stopCommitted = true
	run.outcome.FinalState, run.outcome.Verified = StateStopped, true
	run.outcome.Cause, _ = session.stopCauseDetail()
	run.notifyCommitted()
	close(run.ready)
	m.startTrackedPromptTask(func() {
		defer close(run.done)
		run.err = m.finalizeStopped(context.WithoutCancel(ctx), session, nil)
	})
}
