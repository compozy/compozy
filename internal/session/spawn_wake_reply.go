package session

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// A watch on a message queued behind this turn must not suppress this turn's completion.
func (m *Manager) creatorReplyCoversTurn(
	ctx context.Context,
	creatorSessionID string,
	childSessionID string,
	completedTurnID string,
) bool {
	turnID := strings.TrimSpace(completedTurnID)
	service, ok := m.ReplyWatches().(*replyWatchService)
	if turnID == "" || !ok || service == nil || service.store == nil {
		return false
	}
	watches, err := service.store.ListPendingReplyWatchesBySender(ctx, strings.TrimSpace(creatorSessionID))
	if err != nil {
		m.logReplyWatchLookupFailure(ctx, creatorSessionID, childSessionID, err)
		return false
	}
	for _, watch := range watches {
		if strings.TrimSpace(watch.TargetSessionID) != strings.TrimSpace(childSessionID) {
			continue
		}
		if watch.TurnID != "" {
			if watch.TurnID == turnID {
				return true
			}
			continue
		}
		admission, inputs, err := service.store.ReplyWatchEvidence(ctx, watch)
		if err != nil {
			m.logReplyWatchLookupFailure(ctx, creatorSessionID, childSessionID, err)
			continue
		}
		consumed, err := m.replyMessageTurn(ctx, watch, admission, inputs, false)
		if err != nil {
			m.logReplyWatchLookupFailure(ctx, creatorSessionID, childSessionID, err)
			continue
		}
		if consumed == turnID {
			return true
		}
	}
	return service.deliveredCreatorReply(ctx, creatorSessionID, childSessionID, turnID)
}

// A fast reply may already have left the pending index before this edge or a recovery retry.
func (s *replyWatchService) deliveredCreatorReply(
	ctx context.Context, creatorSessionID, childSessionID, turnID string,
) bool {
	matched, err := s.manager.findReplyInputTurn(ctx, childSessionID, turnID, func(event *acp.AgentEvent) bool {
		origin := event.PromptOrigin()
		if !origin.IsSessionMessage() || origin.SessionID != creatorSessionID || origin.ReplyWatchID == "" {
			return false
		}
		watch, found, err := s.store.ReplyWatchByMessage(ctx, childSessionID, event.MessageIDValue())
		if err != nil {
			s.manager.logReplyWatchLookupFailure(ctx, creatorSessionID, childSessionID, err)
			return false
		}
		return found && watch.ID == origin.ReplyWatchID && watch.SenderSessionID == creatorSessionID &&
			watch.TurnID == turnID && watch.State == store.ReplyWatchDelivered &&
			watch.Outcome == store.ReplyOutcomeCompleted
	})
	if err != nil {
		s.manager.logReplyWatchLookupFailure(ctx, creatorSessionID, childSessionID, err)
		return false
	}
	return matched == turnID
}

func (m *Manager) logReplyWatchLookupFailure(ctx context.Context, creatorSessionID, childSessionID string, err error) {
	m.logger.WarnContext(
		ctx,
		"session.spawn_wake.reply_watch_lookup_failed",
		"creator_session_id", creatorSessionID,
		"child_session_id", childSessionID,
		"error", SanitizeSpawnWakeText(err.Error()),
	)
}
