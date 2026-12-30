package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

func (s *replyWatchService) Deliver(ctx context.Context, id string) error {
	ctx, finish, ok := s.admit(ctx)
	if !ok {
		return nil
	}
	defer finish()
	return s.deliver(ctx, id)
}

func (s *replyWatchService) deliver(ctx context.Context, id string) error {
	w, err := s.store.GetReplyWatch(ctx, id)
	if err != nil || w.State != store.ReplyWatchFired {
		return err
	}
	if w.Role == store.ReplyWatchRoleRemote {
		return s.deliverRemote(ctx, w)
	}
	group, err := s.replyDeliveryGroup(ctx, w)
	if err != nil || len(group) == 0 {
		return err
	}
	w, peers := groupedReplyWake(group)
	sender, ready, err := s.replySenderReady(ctx, w)
	if err != nil || !ready {
		return err
	}
	target, err := s.manager.Status(ctx, w.TargetSessionID)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return err
	}
	title, agent := "a deleted session", ""
	if target != nil {
		title, agent = target.Name, target.AgentName
	}
	inputID, err := store.NewID("inq")
	if err != nil {
		return err
	}
	turn, err := s.manager.newPromptTurnID()
	if err != nil {
		return err
	}
	meta, err := json.Marshal(acp.PromptSyntheticMeta{
		Kind:             acp.PromptSyntheticKindSessionReply,
		WakeEventID:      w.ID,
		ChildSessionID:   w.TargetSessionID,
		Reason:           w.Outcome,
		Summary:          replySummary(w),
		Hop:              replyWakeHop(w),
		ChildWorkspaceID: w.TargetWorkspaceID,
		ChildAgentName:   agent,
		ReplyTruncated:   w.ReplyTruncated,
		PromptReplyMeta:  replyWakeFacts(&w, peers),
	})
	if err != nil {
		return err
	}
	message := w.WakeMessageID()
	delivered, err := s.store.DeliverReplyWatch(ctx, w.ID, store.SessionInputQueueInsert{
		ID:        inputID,
		SessionID: sender.ID,
		OwnerKind: store.SessionInputOwnerSynthetic,
		MessageID: message,
		Priority:  1,
		TurnID:    turn,
		Mode:      store.SessionInputQueueModeQueue,
		Delivery:  store.SessionInputDeliveryAfterTurn,
		Text:      replyWakeText(group, title),
		QueueCap:  s.manager.busyInput.QueueCap,
		Now:       s.manager.now(),
		SyntheticPrompt: &store.SessionInputSyntheticPrompt{
			RunID:    message,
			Delivery: store.SessionInputDeliveryAfterTurn,
			Metadata: meta,
		},
	}, w.InterimWait != "", peers...)
	if errors.Is(err, store.ErrSessionInputQueueFull) {
		s.manager.logger.InfoContext(ctx, "reply_watch.delivery_deferred", "id", w.ID, "reason", "queue_full")
		return nil
	}
	if err != nil || !delivered {
		return err
	}
	s.manager.logger.InfoContext(ctx, "reply_watch.delivered", "id", w.ID, "route", "queued")
	s.dispatchReplyWake(sender.ID)
	return nil
}

func (s *replyWatchService) dispatchReplyWake(senderID string) {
	s.manager.startTrackedPromptTask(func() {
		s.manager.startNextQueuedInputPrompt(senderID)
		if session, ok := s.manager.Get(senderID); ok {
			s.manager.schedulePromoteLongTurnQueuedInputs(session)
		}
	})
}

func replyWakeFacts(w *store.ReplyWatch, peers []string) *acp.PromptReplyMeta {
	if w.InterimWait == "" && len(peers) == 0 {
		return nil
	}
	facts := &acp.PromptReplyMeta{ReplyInterim: w.InterimWait != ""}
	if len(peers) > 0 {
		facts.ReplyWatchIDs = append([]string{w.ID}, peers...)
	}
	return facts
}

func groupedReplyWake(group []store.ReplyWatch) (store.ReplyWatch, []string) {
	w := group[0]
	if len(group) == 1 {
		return w, nil
	}
	peers := make([]string, 0, len(group)-1)
	for _, member := range group {
		if member.ID != w.ID {
			peers = append(peers, member.ID)
		}
		w.Hop = max(w.Hop, member.Hop)
	}
	return w, peers
}

// Wait for the other consuming watches to fire. A later reconciliation retries the whole group.
func (s *replyWatchService) replyDeliveryGroup(ctx context.Context, w store.ReplyWatch) ([]store.ReplyWatch, error) {
	if w.TurnID == "" || (w.Outcome != store.ReplyOutcomeCompleted && w.Outcome != store.ReplyOutcomeFailed &&
		w.Outcome != store.ReplyOutcomeCanceled) {
		return []store.ReplyWatch{w}, nil
	}
	rows, err := s.store.ListPendingReplyWatchesByTarget(ctx, w.TargetSessionID)
	if err != nil {
		return nil, err
	}
	group := []store.ReplyWatch{w}
	for _, peer := range rows {
		if peer.ID == w.ID || !w.SameRoute(peer) {
			continue
		}
		if peer.State == store.ReplyWatchArmed {
			if peer.FollowUpAfter != 0 || s.replyWatchExpired(peer, s.manager.now()) {
				continue
			}
			turn := peer.TurnID
			if turn == "" {
				admission, inputs, err := s.store.ReplyWatchEvidence(ctx, peer)
				if err != nil {
					return nil, err
				}
				turn, err = s.manager.replyMessageTurn(ctx, peer, admission, inputs, false)
				if err != nil {
					return nil, err
				}
			}
			if turn == w.TurnID {
				return nil, nil
			}
			continue
		}
		if peer.TurnID != w.TurnID || peer.Outcome != w.Outcome {
			continue
		}
		if peer.InterimWait != "" {
			// Only the latest accepted watch retains the follow-up.
			peer, group[0] = group[0], peer
		}
		group = append(group, peer)
	}
	return group, nil
}

// replyWakeHop is the hop a reply wake carries into the sender: the sender's own hop when it sent the
// message (the message hop minus one). A completion wake hands control back to the sender, so a sequential
// orchestration (stage done → dispatch next child) restarts from the sender's depth instead of adding one
// per stage; forwarding A→B→C still adds one per send and uses the configured hop limit.
func replyWakeHop(w store.ReplyWatch) int {
	return max(w.Hop-1, 0)
}

func replyWakeText(group []store.ReplyWatch, title string) string {
	w := group[0]
	labels := make([]string, 0, len(group))
	for _, member := range group {
		outcome := member.Outcome
		if member.InterimWait != "" {
			outcome = "interim"
		}
		label := member.MessageID
		if len(group) > 1 {
			label += " (" + member.ID + ")"
		}
		labels = append(labels, label+": "+outcome)
	}
	text := fmt.Sprintf("Session %q (%s) replied to your message %s.\n---\n%s",
		title, w.TargetSessionID, strings.Join(labels, ", "), w.ReplyText)
	if len(group) > 1 && w.InterimWait != "" {
		text += "\n\nOnly watch " + w.ID + " will send a follow-up."
	}
	if w.InterimWait != "" {
		text += "\n\n" + replyInterimNotice(w.InterimWait)
	}
	if w.ReplyTruncated {
		text += fmt.Sprintf(
			"\n[Reply truncated at 12000 characters. Read compozy__session_history with session_id=%s, "+
				"type=agent_message, turn_id=%s for the full reply.]",
			w.TargetSessionID, w.TurnID,
		)
	}
	return text
}

// replySenderReady reports whether the sender can take the wake now. A gone sender abandons the watch;
// a sender CompozyOS stopped is resumed and redelivers on resume; any other stopped sender waits.
func (s *replyWatchService) replySenderReady(ctx context.Context, w store.ReplyWatch) (*Info, bool, error) {
	sender, err := s.manager.Status(ctx, w.SenderSessionID)
	if errors.Is(err, ErrSessionNotFound) || (err == nil && sender.ArchivedAt != nil) {
		return nil, false, s.abandon(ctx, w.ID, "sender_gone")
	}
	if err != nil {
		return nil, false, err
	}
	if _, live := s.manager.Get(w.SenderSessionID); live && sender.State == StateActive {
		return sender, true, nil
	}
	if replySenderWakeable(sender) && s.manager.replySenderResumable(ctx, w.SenderSessionID) {
		s.resumeSender(ctx, w.ID, w.SenderSessionID)
		return nil, false, nil
	}
	s.manager.logger.DebugContext(ctx, "reply_watch.delivery_deferred", "id", w.ID, "reason", "sender_not_live")
	return nil, false, nil
}

// replySummary is the reply body the Web card renders: empty for an empty answer, so the card shows its
// own empty state instead of the provider-facing placeholder.
func replySummary(w store.ReplyWatch) string {
	text := w.ReplyText
	if text == replyNoText {
		text = ""
	}
	if w.InterimWait != "" {
		text = replyInterimNotice(w.InterimWait) + "\n\n" + text
	}
	return text
}

func replyInterimNotice(waiting string) string {
	status := "The target is waiting on " + waiting + "."
	if waiting == replyWaitUninspected {
		status = "The remaining work could not be inspected."
	}
	return "This is an interim reply. " + status + " A follow-up reply will arrive when the target settles."
}
