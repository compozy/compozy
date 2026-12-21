package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func (s *replyWatchService) fireTurnReply(
	ctx context.Context, w store.ReplyWatch, turn string, result TurnResult, waiting string,
) error {
	f := store.ReplyWatchFire{Outcome: result.Outcome, Text: result.Text, TurnID: turn}
	if result.Outcome == store.ReplyOutcomeFailed && (result.Text == "" || w.FollowUpAfter == 0) {
		f.Text = result.Error
	} else if result.answerID != "" {
		sender, err := s.manager.StoredStatus(ctx, w.SenderSessionID)
		if errors.Is(err, ErrSessionNotFound) {
			return s.abandon(ctx, w.ID, "sender_gone")
		}
		if err != nil {
			return err
		}
		f.Marker = &store.SessionReplySent{
			WatchID: w.ID, MessageID: w.MessageID, SenderSessionID: w.SenderSessionID,
			SenderWorkspaceID: w.WorkspaceID, SenderTitle: sender.Name,
			TurnID: turn, AnswerID: result.answerID, Outcome: result.Outcome,
		}
	}
	if waiting != "" && result.Sequence > 0 {
		f.FollowUpAfter, f.InterimWait = result.Sequence, waiting
	}
	return s.fireResult(ctx, w, f)
}

// The fired watch retains the marker across a crash until the target ledger commits it.
// A retry after commit uses the original timestamp and payload, even after a sender rename.
func (s *replyWatchService) appendReplyMarker(ctx context.Context, w store.ReplyWatch) error {
	if w.PendingReplyMarker == "" {
		return nil
	}
	if w.FiredAt == nil {
		return errors.New("session: missing fire time for pending reply marker")
	}
	event := store.SessionEvent{
		ID:        store.SessionReplySentEvent + ":" + w.ID + ":" + w.TurnID,
		SessionID: w.TargetSessionID, TurnID: w.TurnID, Type: store.SessionReplySentEvent,
		AgentName: sessionDaemonActorID, Timestamp: *w.FiredAt, Content: w.PendingReplyMarker,
	}
	persisted, inserted, err := s.manager.appendDurableSessionEvent(ctx, w.TargetSessionID, event)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if inserted {
		s.manager.publishSessionEventByID(ctx, w.TargetSessionID, persisted)
	}
	return s.store.ClearReplyMarker(ctx, w.ID, w.PendingReplyMarker)
}
