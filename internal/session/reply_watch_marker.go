package session

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// WithReplyWatchMarkerTimeout limits the time that one batch can spend on receiver ledgers.
func WithReplyWatchMarkerTimeout(timeout time.Duration) ReplyWatchOption {
	return func(s *replyWatchService) {
		if timeout > 0 {
			s.markerTimeout = timeout
		}
	}
}

func (s *replyWatchService) fireTurnReply(
	ctx context.Context, w store.ReplyWatch, turn string, result TurnResult, waiting string,
) error {
	f := store.ReplyWatchFire{Outcome: result.Outcome, Text: result.Text, TurnID: turn}
	if result.Outcome == store.ReplyOutcomeFailed && (result.Text == "" || w.FollowUpAfter == 0) {
		f.Text = result.Error
	} else if result.answerID != "" {
		f.Marker = &store.SessionReplySent{
			WatchID: w.ID, MessageID: w.MessageID, SenderSessionID: w.SenderSessionID,
			SenderWorkspaceID: w.WorkspaceID,
			TurnID:            turn, AnswerID: result.answerID, Outcome: result.Outcome,
		}
	}
	if waiting != "" && result.Sequence > 0 {
		f.FollowUpAfter, f.InterimWait = result.Sequence, waiting
	}
	return s.fireResult(ctx, w, f)
}

// A marker write failure must not prevent the sender wake. Recovery and sweeps
// retry every pending turn, including watches already delivered or abandoned.
func (s *replyWatchService) drainReplyMarkers(ctx context.Context, watch string) {
	// Share one deadline across the batch. Delivery keeps the caller's context.
	ctx, cancel := context.WithTimeout(ctx, s.markerTimeout)
	defer cancel()
	markers, err := s.store.ListPendingReplyMarkers(ctx, watch)
	if err != nil {
		s.logError(ctx, err)
		return
	}
	start := 0
	if watch == "" {
		start = s.markerRetryStart(markers)
	}
	for i := range markers {
		if ctx.Err() != nil {
			return
		}
		marker := markers[(start+i)%len(markers)]
		s.logError(ctx, s.appendReplyMarker(ctx, marker))
		if watch == "" && ctx.Err() != nil {
			target := marker.TargetSessionID
			s.markerAfter.Store(&target)
			return
		}
	}
}

// After a timeout, resume at the next receiver and wrap around. The stable sort
// preserves fire order within each receiver, even if the pending rows changed.
func (s *replyWatchService) markerRetryStart(markers []store.PendingReplyMarker) int {
	after := s.markerAfter.Swap(nil)
	if after == nil {
		return 0
	}
	slices.SortStableFunc(markers, func(a, b store.PendingReplyMarker) int {
		return strings.Compare(a.TargetSessionID, b.TargetSessionID)
	})
	return sort.Search(len(markers), func(i int) bool {
		return markers[i].TargetSessionID > *after
	})
}

func (s *replyWatchService) appendReplyMarker(ctx context.Context, marker store.PendingReplyMarker) error {
	event := store.SessionEvent{
		ID:        store.SessionReplySentEvent + ":" + marker.WatchID + ":" + marker.TurnID,
		SessionID: marker.TargetSessionID, TurnID: marker.TurnID, Type: store.SessionReplySentEvent,
		AgentName: sessionDaemonActorID, Timestamp: marker.FiredAt, Content: marker.Content,
	}
	persisted, _, err := s.manager.appendDurableSessionEvent(ctx, marker.TargetSessionID, event)
	// The writer can commit before a timeout hides its result. Replay returns the same
	// durable sequence. Raw subscribers drop seen sequences and projection wakes read the ledger.
	if persisted.Sequence > 0 {
		s.manager.publishSessionEventByID(ctx, marker.TargetSessionID, persisted)
	}
	if err != nil && !errors.Is(err, ErrSessionNotFound) && !errors.Is(err, store.ErrReplyAnswerGone) {
		return err
	}
	return s.store.ClearReplyMarker(ctx, marker.WatchID, marker.TurnID)
}
