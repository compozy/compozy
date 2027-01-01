package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (s *replyWatchService) reconcileFollowUp(
	ctx context.Context, w store.ReplyWatch, target *Info, pass replyWatchPass,
) error {
	if target.State == StateStopped {
		return s.reconcileStoppedFollowUp(ctx, w, target)
	}
	if target.State != StateActive {
		return nil
	}
	terminal, terminalErr := s.latestReplyTerminal(ctx, w)
	if terminalErr != nil {
		return s.settleReplyAfterGrace(ctx, w, pass, replySettlement{condition: replyTerminalLookupFailed}, terminalErr)
	}
	active, err := s.manager.ActivePromptRun(ctx, target.ID)
	if !errors.Is(err, ErrPromptNotActive) || s.manager.IsPrompting(target.ID) {
		s.settleGrace.Delete(w.ID)
		if err == nil {
			return s.replyToOpenInteractions(ctx, &w, active.TurnID)
		}
		if errors.Is(err, ErrPromptNotActive) {
			return nil
		}
		return err
	}
	waiting, err := s.replyContinuationWork(ctx, w)
	if waiting != "" || err != nil {
		s.settleGrace.Delete(w.ID)
		return err
	}
	var result TurnResult
	var resultErr error
	if terminal.TurnID != "" {
		result, resultErr = s.manager.replyTurnResult(ctx, w.TargetSessionID, terminal.TurnID, pass == replyWatchEvent)
	}
	// Work may have completed while it was inspected or the answer was read.
	latest, err := s.latestReplyTerminal(ctx, w)
	if err != nil || latest.ID != terminal.ID || latest.Sequence != terminal.Sequence ||
		s.manager.IsPrompting(target.ID) {
		s.settleGrace.Delete(w.ID)
		return err
	}
	// Read the wait after the terminal event. The wait row of a refused turn exists before its error event.
	if refused, err := s.manager.quotaWaitContinues(ctx, target.ID); refused || err != nil {
		s.settleGrace.Delete(w.ID)
		return err
	}
	if terminal.TurnID == "" {
		return s.settleReplyAfterGrace(ctx, w, pass, replySettlement{condition: replyNoContinuationTerminal}, nil)
	}
	if resultErr != nil || result.Outcome == "" {
		return s.settleReplyAfterGrace(ctx, w, pass, replySettlement{
			condition: replyTerminalUnreadable, turnID: terminal.TurnID, terminalID: terminal.ID,
		}, resultErr)
	}
	return s.fireTurnReply(ctx, w, terminal.TurnID, result, "")
}

func (s *replyWatchService) reconcileStoppedFollowUp(
	ctx context.Context, w store.ReplyWatch, target *Info,
) error {
	if refused, err := s.manager.quotaWaitContinues(ctx, target.ID); refused || err != nil {
		return err
	}
	if target.StopReason == store.StopShutdown {
		s.lifecycleMu.Lock()
		closed := s.closeDone != nil
		s.lifecycleMu.Unlock()
		if closed {
			return nil
		}
		waiting, err := s.replyContinuationWork(ctx, w)
		if waiting != "" || err != nil {
			return err
		}
	}
	return s.replyAfterTargetStop(ctx, w, target)
}

func (s *replyWatchService) replyAfterTargetStop(ctx context.Context, w store.ReplyWatch, target *Info) error {
	result := TurnResult{Outcome: store.ReplyOutcomeCanceled}
	if target.Failure != nil && target.Failure.Kind != store.FailureCanceled {
		result.Outcome, result.Error = store.ReplyOutcomeFailed, target.Failure.Summary
	}
	terminal, err := s.latestReplyTerminal(ctx, w)
	s.logWatchError(ctx, w, err)
	turn := terminal.TurnID
	if turn != "" {
		later, err := s.manager.replyTurnResult(ctx, w.TargetSessionID, turn, false)
		s.logWatchError(ctx, w, err)
		result.Text, result.answerID = later.Text, later.answerID
	}
	return s.fireTurnReply(ctx, w, turn, result, "")
}

func (s *replyWatchService) latestReplyTerminal(
	ctx context.Context, w store.ReplyWatch,
) (store.EventMetadata, error) {
	query := store.EventQuery{
		Types:         []string{acp.EventTypeDone, acp.EventTypeError, EventTypeSessionStopped},
		SequenceFloor: w.FollowUpAfter,
		TopLevelOnly:  true, ExcludeTurnID: w.TurnID, Limit: 16,
	}
	for {
		events, err := s.manager.EventMetadata(ctx, w.TargetSessionID, query)
		if err != nil {
			return store.EventMetadata{}, err
		}
		for _, event := range slices.Backward(events) {
			if event.Sequence <= w.FollowUpAfter {
				return store.EventMetadata{}, nil
			}
			if event.TurnID == "" {
				return event, nil
			}
			eligible, err := s.canAnswerFollowUp(ctx, w.TargetSessionID, event.TurnID)
			if err != nil {
				return store.EventMetadata{}, err
			}
			if eligible {
				return event, nil
			}
		}
		if len(events) < query.Limit {
			return store.EventMetadata{}, nil
		}
		query.BeforeSequence = events[0].Sequence
	}
}

// Exclude only turns with peer inputs alone. A steer can share a turn with an operator input or a wake.
func (s *replyWatchService) canAnswerFollowUp(ctx context.Context, sessionID, turnID string) (bool, error) {
	query := store.EventQuery{
		TurnID: turnID, TopLevelOnly: true, Forward: true, Limit: 16,
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
	}
	for {
		inputs, err := s.manager.TurnEvents(ctx, sessionID, query)
		if err != nil {
			return false, err
		}
		for _, event := range inputs {
			if event.Type == acp.EventTypeSyntheticReentry {
				return true, nil
			}
			input, err := transcript.UnmarshalAgentEvent(event.Content)
			if err != nil {
				return false, err
			}
			if isOperatorPromptMeta(acp.PromptMeta{Origin: input.PromptOrigin()}) {
				return true, nil
			}
		}
		if len(inputs) < query.Limit {
			// Older transcripts can lack input events.
			return len(inputs) == 0 && query.AfterSequence == 0, nil
		}
		query.AfterSequence = inputs[len(inputs)-1].Sequence
	}
}

func (m *Manager) replyContinuationHeader(ctx context.Context, sessionID string) string {
	if m.ReplyWatches() == nil {
		return ""
	}
	db, ok := m.inputQueueStore.(store.ReplyWatchStore)
	if !ok {
		return ""
	}
	watches, err := db.ListPendingReplyWatchesByTarget(ctx, sessionID)
	if err != nil {
		m.logger.WarnContext(
			ctx,
			"reply_watch.continuation_header_failed",
			"target_session_id",
			sessionID,
			"error",
			err,
		)
		return ""
	}
	var lines []string
	for _, w := range watches {
		if w.FollowUpAfter == 0 || (w.State == store.ReplyWatchFired && w.InterimWait == "") ||
			m.replyWatchPastTTL(w) {
			continue
		}
		lines = append(
			lines,
			fmt.Sprintf("Session %q is awaiting a follow-up to message %q.", w.SenderSessionID, w.MessageID),
		)
	}
	if len(lines) == 0 {
		return ""
	}
	return "[Pending session replies. " + strings.Join(lines, " ") +
		" CompozyOS sends your answer automatically when this session settles. If you end this turn with " +
		"another registered wait, it stays outstanding.]"
}

func (m *Manager) replyPromptOrigin(ctx context.Context, origin *acp.PromptOriginMeta) *acp.PromptOriginMeta {
	if origin == nil || !origin.NotifyOnComplete {
		return origin
	}
	if db, ok := m.inputQueueStore.(store.ReplyWatchStore); ok {
		w, err := db.GetReplyWatch(ctx, origin.ReplyWatchID)
		if err == nil && w.State == store.ReplyWatchArmed && !m.replyWatchPastTTL(w) {
			return origin
		}
	}
	display := *origin
	display.NotifyOnComplete = false
	return &display
}

func (m *Manager) replyWatchPastTTL(w store.ReplyWatch) bool {
	ttl := m.messagingConfig().ReplyWatchTTL
	return ttl > 0 && m.now().Sub(w.CreatedAt) >= ttl
}
