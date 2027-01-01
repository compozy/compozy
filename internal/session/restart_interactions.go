package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) commitRestartInteraction(
	ctx context.Context,
	row store.PendingInteraction,
) (store.SessionAttentionCommit, error) {
	at := m.now().UTC()
	change := terminalInteractionTransition(row, at, store.RestartPermissionCanceled)
	if change.Status != store.PendingInteractionStatusTimedOut && row.Kind == store.PendingInteractionKindClarify {
		if row.Status == store.PendingInteractionStatusOrphaned {
			return store.SessionAttentionCommit{}, nil
		}
		change = store.PendingInteractionTransition{
			InteractionID: row.InteractionID, Status: store.PendingInteractionStatusOrphaned, At: at,
		}
	}
	if row.Kind == store.PendingInteractionKindPermission && !m.daemonShuttingDown() {
		change.RestartID = m.restartBoot.id
	}
	commit, err := m.commitTransitionPendingInteraction(ctx, row.SessionID, change)
	if err != nil || commit.Interaction == nil || commit.Outcome == store.PendingInteractionOutcomeAlreadyResolved {
		return commit, err
	}
	if row.Kind == store.PendingInteractionKindClarify &&
		commit.Interaction.Status == store.PendingInteractionStatusTimedOut {
		err = m.publishOrphanClarification(ctx, *commit.Interaction)
	}
	return commit, err
}

type restartQuestionReader interface {
	NextRestartQuestion(context.Context) (string, string, time.Time, error)
}

// Boot creates all orphan deadlines before readiness. One timer is enough for all sessions.
func (m *Manager) nextQuestionExpiry(ctx context.Context) time.Duration {
	repo, ok := m.attentionStore.(restartQuestionReader)
	if !ok {
		return 0
	}
	for ctx.Err() == nil {
		sessionID, id, deadline, err := repo.NextRestartQuestion(ctx)
		if err != nil {
			m.logger.WarnContext(ctx, "session: read the next question deadline", "error", err)
			return time.Minute
		}
		if id == "" {
			return 0
		}
		at := m.now().UTC()
		if delay := deadline.Sub(at); delay > 0 {
			return delay
		}
		if err := m.expireRestartQuestion(ctx, sessionID, id, at); err != nil {
			m.logger.WarnContext(ctx, "session: expire a question", "session_id", sessionID, "error", err)
			return time.Minute
		}
	}
	return 0
}

func (m *Manager) expireRestartQuestion(ctx context.Context, sessionID, id string, at time.Time) error {
	commit, err := m.transitionPendingInteraction(ctx, sessionID, store.PendingInteractionTransition{
		InteractionID: id, At: at, Status: store.PendingInteractionStatusTimedOut,
		ResolvedBy: sessionSystemActorKind, Resolution: sessionStateExpired,
	})
	if err != nil || commit.Interaction == nil || commit.Outcome == store.PendingInteractionOutcomeAlreadyResolved {
		return err
	}
	return m.publishOrphanClarification(ctx, *commit.Interaction)
}

// Admission cancels the question and closes its interruption in the same transaction.
func (m *Manager) publishReplacedQuestion(ctx context.Context, sessionID, questionID string) {
	row, err := m.interactionForResolution(ctx, sessionID, store.PendingInteractionKindClarify, questionID)
	if err == nil && row.Status == store.PendingInteractionStatusCanceled && row.Resolution == restartSupersededReason {
		m.applyPendingInteractionCommit(sessionID, &row)
		m.publishAttentionCommit(ctx, sessionID, store.SessionAttentionCommit{Interaction: &row})
		err = m.publishOrphanClarification(ctx, row)
	}
	if err != nil {
		m.logger.WarnContext(ctx, "session: publish the replaced question", "session_id", sessionID, "error", err)
	}
}

func (m *Manager) watchRestartQuestions(ctx context.Context) {
	delay := m.nextQuestionExpiry(ctx)
	if delay <= 0 {
		return
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			delay = m.nextQuestionExpiry(ctx)
			if delay <= 0 {
				return
			}
			timer.Reset(delay)
		}
	}
}

func (m *Manager) projectRestartQuestion(ctx context.Context, update *store.InterruptionUpdate) error {
	if m.attentionStore == nil || update.State == store.InterruptionClosed {
		return nil
	}
	pending, err := m.PendingInteractions(ctx, update.SessionID, nil)
	if err != nil {
		return err
	}
	if id := restartBlockingQuestion(pending, update.TurnID); id != "" {
		update.State = store.InterruptionAsking
		update.Reason = restartPendingInteractionReason
		update.QuestionID = id
	}
	return nil
}
