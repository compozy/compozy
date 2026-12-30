package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	// promptDispatchIndeterminateCode matches the public prompt_dispatch_indeterminate error code.
	promptDispatchIndeterminateCode = "prompt_dispatch_indeterminate"
	promptEvidenceMessageIDKey      = "message_id"

	promptUnconfirmedSummary = "Prompt delivery could not be confirmed."
	promptUnsentSummary      = "The agent did not receive this message. Send it again."
	promptStoppedSummary     = "This message was stopped before the agent received it."
)

func bindReplyWatchResult(admission store.SessionPromptAdmission, result *SendPromptResult) error {
	result.TargetWorkspaceID = admission.WorkspaceID
	if admission.FingerprintVersion != sessionPromptFingerprintVersion {
		return nil
	}
	origin, err := decodePromptOrigin(admission.Origin)
	if err != nil {
		return err
	}
	if origin != nil && origin.NotifyOnComplete && origin.ReplyWatchID != "" {
		result.ReplyWatch = &ReplyWatchRef{ID: origin.ReplyWatchID, State: store.ReplyWatchArmed}
	}
	return nil
}

func (m *Manager) replyWatchSendResult(ctx context.Context, admission store.SessionPromptAdmission, sendErr error) {
	service := m.ReplyWatches()
	if service == nil {
		return
	}
	var result SendPromptResult
	if err := bindReplyWatchResult(admission, &result); err != nil || result.ReplyWatch == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	service.OnSendResult(cleanupCtx, result.ReplyWatch.ID, sendErr)
}

// completePromptAdmission stores the receipt of a dispatched prompt. The agent already has the message, so
// the write must not depend on a caller that can leave.
func (m *Manager) completePromptAdmission(
	ctx context.Context,
	admission store.SessionPromptAdmission,
	result SendPromptResult,
) (SendPromptResult, error) {
	ctx = context.WithoutCancel(ctx)
	if err := bindReplyWatchResult(admission, &result); err != nil {
		return SendPromptResult{}, err
	}
	stored, err := sessionPromptAdmissionResult(result)
	if err != nil {
		return SendPromptResult{}, m.promptDispatchIndeterminate(ctx, admission, err)
	}
	if _, err := m.promptAdmissionStore.CompleteSessionPromptAdmission(
		ctx,
		admission.WorkspaceID,
		admission.SessionID,
		admission.IdempotencyKey,
		stored,
		m.now(),
	); err != nil {
		return SendPromptResult{}, m.promptDispatchIndeterminate(ctx, admission, err)
	}
	result.MessageID = admission.MessageID
	result.IdempotencyKey = admission.IdempotencyKey
	return result, nil
}

func (m *Manager) promptDispatchIndeterminate(
	ctx context.Context,
	admission store.SessionPromptAdmission,
	cause error,
) error {
	return m.failCommittedPrompt(ctx, admission, cause, promptUnconfirmedSummary)
}

// directPromptDropSummary tells what is known about a direct prompt that failed after its commit. Only the
// provider call makes the delivery uncertain. An earlier failure proves that the agent has no message.
func directPromptDropSummary(cause error) string {
	if _, handedOff := errors.AsType[*promptHandoffError](cause); handedOff {
		return promptUnconfirmedSummary
	}
	if errors.Is(cause, context.Canceled) {
		return promptStoppedSummary
	}
	return promptUnsentSummary
}

// failCommittedPrompt settles an admission that failed after its at-most-once commit. summary is the text
// that the conversation shows.
func (m *Manager) failCommittedPrompt(
	ctx context.Context,
	admission store.SessionPromptAdmission,
	cause error,
	summary string,
) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	reason := summary + " Cause: " + cause.Error()
	markErr := m.promptAdmissionStore.MarkSessionPromptAdmissionIndeterminate(
		cleanupCtx,
		admission.WorkspaceID,
		admission.SessionID,
		admission.IdempotencyKey,
		reason,
		m.now(),
	)
	indeterminate := fmt.Errorf("%w: %s", store.ErrSessionPromptDispatchIndeterminate, reason)
	m.reportPromptDispatchIndeterminate(cleanupCtx, admission, cause, summary)
	return errors.Join(indeterminate, markErr)
}

// reportPromptDispatchIndeterminate leaves a durable, operator-visible trace of a prompt whose
// dispatch failed after the at-most-once boundary; the HTTP answer alone is lost when the
// caller has already gone away (issue #815).
func (m *Manager) reportPromptDispatchIndeterminate(
	ctx context.Context,
	admission store.SessionPromptAdmission,
	cause error,
	summary string,
) {
	session, _ := m.Get(admission.SessionID)
	attrs := []any{
		promptEvidenceMessageIDKey, admission.MessageID,
		turnIDFieldKey, admission.TurnID,
		errorFieldKey, cause,
	}
	if session == nil {
		// sessionLogger names the session itself only when it is live.
		attrs = append([]any{sessionIDFieldKey, admission.SessionID}, attrs...)
	}
	m.sessionLogger(session).WarnContext(ctx, "session: prompt dispatch indeterminate", attrs...)
	if session == nil {
		return
	}
	m.emitTranscriptMarker(
		ctx,
		session,
		admission.TurnID,
		transcript.MarkerPromptDropped,
		summary,
		map[string]any{
			reportEvidenceCodeKey:      promptDispatchIndeterminateCode,
			promptEvidenceMessageIDKey: admission.MessageID,
			"operation":                admission.Operation,
			jsonReasonFieldReason:      diagnostics.RedactAndBound(cause.Error(), 2048),
		},
	)
}

// refreshReplyWatchResult reports the persisted watch state on a send receipt. A read failure after
// dispatch must not turn a delivered message into a send error, so it keeps the admission-time state.
func (m *Manager) refreshReplyWatchResult(ctx context.Context, result *SendPromptResult) {
	if result.ReplyWatch == nil {
		return
	}
	watches, ok := m.inputQueueStore.(store.ReplyWatchStore)
	if !ok {
		return
	}
	watch, err := watches.GetReplyWatch(ctx, result.ReplyWatch.ID)
	if err != nil {
		m.logger.WarnContext(ctx, "reply_watch.state_refresh_failed", "id", result.ReplyWatch.ID, "error", err)
		return
	}
	result.ReplyWatch.State = watch.State
}

func (m *Manager) replyWatchSteerResolved(ctx context.Context, sessionID string) {
	if service := m.ReplyWatches(); service != nil {
		service.OnSteerResolved(ctx, sessionID, "")
	}
}

func (m *Manager) replyWatchSessionDeleted(ctx context.Context, sessionID string) {
	if service := m.ReplyWatches(); service != nil {
		service.OnTargetGone(ctx, sessionID)
		if err := service.OnSenderGone(ctx, sessionID); err != nil {
			m.logger.ErrorContext(ctx, "reply_watch.abandon_failed", "session_id", sessionID, "error", err)
		}
	}
}

func (s *replyWatchService) OnSendResult(ctx context.Context, id string, sendErr error) {
	if errors.Is(sendErr, store.ErrDailyBudgetTurnBlocked) || errors.Is(sendErr, store.ErrDailyBudgetRecoveryPending) {
		return // The reserved send can still finish after the budget hold clears.
	}
	ctx, finish, ok := s.admit(ctx)
	if !ok {
		return
	}
	defer finish()
	w, err := s.store.GetReplyWatch(ctx, id)
	if err != nil {
		w.ID = id
		s.logWatchError(ctx, w, err)
	}
	if sendErr != nil && !errors.Is(sendErr, store.ErrSessionPromptDispatchIndeterminate) {
		s.logWatchError(ctx, w, s.abandon(ctx, id, "send_failed"))
		return
	}
	if sendErr == nil {
		s.logWatchError(ctx, w, s.store.SupersedeReplyWatchFollowUps(ctx, id))
	}
	if err != nil {
		return
	}
	if sendErr == nil {
		s.manager.logger.InfoContext(ctx, "reply_watch.registered", "id", id,
			"turn_id", w.TurnID, "queue_entry_id", w.QueueEntryID)
	}
	s.logWatchError(ctx, w, s.reconcile(ctx, id, replyWatchEvent))
}
