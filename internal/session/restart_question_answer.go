package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	restartQuestionSkipped = "skipped"
	restartAnswerHeader    = "[COMPOZY ANSWER - QUESTION FROM BEFORE A RESTART]\n"
)

func (m *Manager) answerRestartQuestion(
	ctx context.Context,
	interaction store.PendingInteraction,
	question toolspkg.ClarifyQuestion,
	answer toolspkg.ClarifyAnswer,
) (toolspkg.ClarifyAnswerResult, bool, error) {
	var empty toolspkg.ClarifyAnswerResult
	if interaction.Status == store.PendingInteractionStatusCanceled &&
		interaction.Resolution == restartQuestionSkipped {
		return restartAnswerResult(interaction, store.PendingInteractionOutcomeAlreadyResolved), true, nil
	}
	if interaction.Status != store.PendingInteractionStatusOrphaned {
		return empty, false, nil
	}
	row, err := m.checkedInterruption(ctx, interaction.SessionID, false)
	if err != nil {
		return empty, true, err
	}
	if row == nil || row.State != store.InterruptionAsking || row.QuestionID != interaction.InteractionID {
		// An earlier answer may have won between the question read and the interruption read.
		current, readErr := m.interactionForResolution(
			ctx,
			interaction.SessionID,
			interaction.Kind,
			interaction.InteractionID,
		)
		if readErr != nil {
			return empty, true, readErr
		}
		if current.Status == store.PendingInteractionStatusResolved || current.Resolution == restartQuestionSkipped {
			return restartAnswerResult(current, store.PendingInteractionOutcomeAlreadyResolved), true, nil
		}
		// An independent question has no interrupted turn. Its normal answer path owns the queue.
		return empty, false, nil
	}
	at := m.now().UTC()
	if interaction.ExpiresAt != nil && !at.Before(*interaction.ExpiresAt) {
		err := m.expireRestartQuestion(ctx, interaction.SessionID, interaction.InteractionID, at)
		return empty, true, errors.Join(toolspkg.ErrClarifyCanceled, err)
	}
	change := store.PendingInteractionTransition{
		InteractionID: interaction.InteractionID, ResolvedBy: resolvedByFromContext(ctx, "operator:control"),
		Resolver: m.interactionResolver(ctx), At: at,
	}
	var message string
	if answer.Canceled {
		change.Status, change.Resolution = store.PendingInteractionStatusCanceled, restartQuestionSkipped
		message = restartSkipMessage(question)
	} else {
		change.Status, change.Resolution = store.PendingInteractionStatusResolved, answer.Resolution(question)
		change.Answer = storedClarifyAnswer(answer)
		change.AnswerIndices = clarifyAnswerIndices(&answer)
		change.AnswerText = clarifyAnswerText(&answer)
		message = restartAnswerMessage(question, change.Resolution)
	}
	result, err := m.claimQuestionAnswer(ctx, interaction, row.ID, message, &change)
	return result, true, err
}

func canResumeForQuestion(meta *store.SessionMeta) bool {
	reason := sessionMetaStopReason(meta)
	return State(meta.State) == StateStopped &&
		(reason == store.StopAgentCrashed || isDaemonShutdownStop(reason, meta.StopActor, meta.StopDetail))
}

// A question can survive a completed turn without an interruption. Start its provider
// before accepting the answer, then dispatch the input committed with the resolution.
func (m *Manager) resolveIndependentQuestion(
	ctx context.Context,
	meta *store.SessionMeta,
	interaction store.PendingInteraction,
	question toolspkg.ClarifyQuestion,
	answer toolspkg.ClarifyAnswer,
) (PendingInteractionResolution, error) {
	orphan := interaction.Status == store.PendingInteractionStatusOrphaned
	_, active := m.Get(meta.ID)
	resume := orphan && !active
	if resume {
		if interaction.ExpiresAt != nil && !m.now().Before(*interaction.ExpiresAt) {
			err := m.expireRestartQuestion(ctx, meta.ID, interaction.InteractionID, m.now().UTC())
			return PendingInteractionResolution{}, errors.Join(toolspkg.ErrClarifyCanceled, err)
		}
		if !canResumeForQuestion(meta) {
			return PendingInteractionResolution{}, toolspkg.ErrClarifyCanceled
		}
		if _, err := m.resumeUnlessHeld(ctx, meta.ID, resumeForQuestion); err != nil {
			return PendingInteractionResolution{}, err
		}
	}
	resolution, err := m.resolveOrphanedInteraction(
		ctx,
		interaction,
		answer.Resolution(question),
		resolvedByFromContext(ctx, "operator:control"),
		clarifyAnswerIndices(&answer),
		clarifyAnswerText(&answer),
		storedClarifyAnswer(answer),
	)
	if err == nil && resolution.Outcome == store.PendingInteractionOutcomeResolvedAfterRestart {
		if resume {
			m.afterSessionResumed(ctx, meta.ID)
		} else if active {
			m.startNextQueuedInputPromptWithContext(ctx, meta.ID)
		}
	}
	return resolution, err
}

func restartAnswerMessage(question toolspkg.ClarifyQuestion, resolution string) string {
	const instruction = "\nContinue the interrupted work. Verify the current state before you repeat an action."
	if len(question.Questions) != 0 {
		return restartAnswerHeader + resolution + instruction
	}
	return fmt.Sprintf(
		"%sYou asked: %s\nThe operator answered: %s%s",
		restartAnswerHeader,
		question.Question,
		resolution,
		instruction,
	)
}

func restartSkipMessage(question toolspkg.ClarifyQuestion) string {
	const skipped = "You asked: %s\nThe operator skipped this question.\n"
	var message strings.Builder
	message.WriteString(restartAnswerHeader)
	if len(question.Questions) == 0 {
		fmt.Fprintf(&message, skipped, question.Question)
	}
	for _, item := range question.Questions {
		fmt.Fprintf(&message, skipped, item.Question)
	}
	message.WriteString("Continue the interrupted work without an answer. Do not ask any skipped question again. " +
		"Verify the current state before you repeat an action.")
	return message.String()
}

func (m *Manager) claimQuestionAnswer(
	ctx context.Context,
	interaction store.PendingInteraction,
	id, message string,
	change *store.PendingInteractionTransition,
) (toolspkg.ClarifyAnswerResult, error) {
	var empty toolspkg.ClarifyAnswerResult
	before, err := m.attentionStore.GetSessionAttention(ctx, interaction.SessionID)
	if err != nil {
		return empty, err
	}
	result, claimErr := m.ClaimInterruption(ctx, InterruptionClaim{
		SessionID:      interaction.SessionID,
		InterruptionID: id,
		Actor:          restartOperator,
		Question:       change,
		Message:        message,
	})
	// Another device can win between the first read and admission. Return only the committed answer.
	winner, err := m.interactionForResolution(ctx, interaction.SessionID, interaction.Kind, interaction.InteractionID)
	if err != nil {
		return empty, errors.Join(claimErr, err)
	}
	switch winner.Status {
	case store.PendingInteractionStatusOrphaned:
		if at := m.now().UTC(); winner.ExpiresAt != nil && !at.Before(*winner.ExpiresAt) {
			err := m.expireRestartQuestion(ctx, winner.SessionID, winner.InteractionID, at)
			return empty, errors.Join(toolspkg.ErrClarifyCanceled, err)
		}
		if errors.Is(claimErr, store.ErrSessionInputQueueFull) {
			return restartAnswerResult(winner, store.PendingInteractionOutcomeQueueFull), nil
		}
		if claimErr != nil {
			return empty, claimErr
		}
		return empty, toolspkg.ErrClarifyNotFound
	case store.PendingInteractionStatusTimedOut:
		return empty, toolspkg.ErrClarifyCanceled
	case store.PendingInteractionStatusCanceled:
		if winner.Resolution != restartQuestionSkipped {
			return empty, toolspkg.ErrClarifyCanceled
		}
	}
	outcome := store.PendingInteractionOutcomeAlreadyResolved
	if result.Status == "continuing" {
		outcome = store.PendingInteractionOutcomeResolvedAfterRestart
		if winner.Status == store.PendingInteractionStatusCanceled {
			outcome = winner.Status
		}
		m.applyPendingInteractionCommit(winner.SessionID, &winner)
		m.publishAttentionCommit(
			ctx,
			winner.SessionID,
			store.SessionAttentionCommit{Before: before, Interaction: &winner, Outcome: outcome},
		)
		if err := m.publishOrphanClarification(ctx, winner); err != nil {
			return empty, err
		}
	}
	return restartAnswerResult(winner, outcome), nil
}

func restartAnswerResult(row store.PendingInteraction, outcome string) toolspkg.ClarifyAnswerResult {
	answer := restoredClarifyAnswer(row.Payload.Answer)
	answer.Canceled = row.Status == store.PendingInteractionStatusCanceled
	return toolspkg.ClarifyAnswerResult{
		ClarifyAnswer: answer, RequestID: row.ProviderRequestID, InteractionID: row.InteractionID, Outcome: outcome,
		ResolvedAnswer: answer.Resolution(storedClarifyQuestion(row)),
	}
}

// An expired question or a full queue can prevent admission after the provider starts.
// Keep the original stop available for Continue or another answer. Never stop a newer turn.
func (m *Manager) stopUnclaimedRestart(
	ctx context.Context,
	active *Session,
	claim InterruptionClaim,
	cause error,
) error {
	stopCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	guard := &stopGuard{idleOnly: true, check: func(ctx context.Context, info *Info) error {
		if current, ok := m.Get(info.ID); !ok || current != active {
			return errStopDeclined
		}
		row, err := m.interruptions().SessionInterruption(ctx, info.ID, claim.InterruptionID)
		if err != nil {
			return err
		}
		if row != nil && (row.State == store.InterruptionClaimed || row.State == store.InterruptionContinued ||
			row.Reason == restartSupersededReason) {
			return errStopDeclined
		}
		return nil
	}}
	_, err := m.guardedStopWithCauseReceipt(
		stopCtx,
		claim.SessionID,
		CauseShutdown,
		"Restart admission deferred.",
		guard,
		nil,
	)
	if errors.Is(err, errStopDeclined) || errors.Is(err, errStopDeclinedEnded) {
		return cause
	}
	return errors.Join(cause, err)
}
