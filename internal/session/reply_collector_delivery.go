package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

const replyPollBatch = 64
const (
	remoteComputerSenderKind = "computer"
	remoteDeviceSenderKind   = "device"
)

func computerReplyKey(computerID, sessionID string) string {
	return "cmp:" + computerID + "/" + sessionID
}

func (s *replyWatchService) collectGroup(ctx context.Context, g *replyGroup) time.Duration {
	now := s.manager.now()
	waiting := make([]store.RemoteReplyCollector, 0, len(g.rows))
	next := make(map[string]time.Time)
	acked := make(map[string]int64)
	for _, c := range g.rows {
		if ctx.Err() != nil {
			return 0
		}
		switch c.State {
		case store.RemoteReplyClosing:
			s.logError(ctx, s.ackCollector(ctx, c))
		case store.RemoteReplySending:
			if !now.Before(c.ExpiresAt) {
				continue
			}
			due := g.nextFind[c.ID]
			if !now.Before(due) {
				s.logError(ctx, s.findCollector(ctx, c))
				due = now.Add(time.Minute)
			}
			next[c.ID] = due
		case store.RemoteReplyWaiting:
			if now.Before(c.ExpiresAt) {
				waiting = append(waiting, c)
				acked[c.ID] = g.acked[c.ID]
			}
		}
	}
	g.nextFind = next
	g.acked = acked
	if len(waiting) == 0 {
		return 3 * time.Second
	}
	// Rotate bounded pages so a quiet first page cannot hide a later reply.
	start, _ := slices.BinarySearchFunc(
		waiting,
		g.after,
		func(c store.RemoteReplyCollector, id string) int { return strings.Compare(c.ID, id) },
	)
	if start == len(waiting) {
		start = 0
	}
	end := min(len(waiting), start+replyPollBatch)
	g.after = ""
	if end < len(waiting) {
		g.after = waiting[end].ID
	}
	cursors := make([]remoteproto.ReplyCursor, 0, end-start)
	watches := make(map[string]store.RemoteReplyCollector, end-start)
	for _, c := range waiting[start:end] {
		if c.LastRevision > acked[c.ID] {
			// Repeat an acknowledgement after a crash or an error, once per committed revision.
			s.ackRevision(ctx, c, acked)
		}
		watches[c.RemoteWatchID] = c
		cursors = append(cursors, remoteproto.ReplyCursor{WatchID: c.RemoteWatchID, LastRevision: c.LastRevision})
	}
	page, err := s.remote.transport.Poll(ctx, g.route, cursors)
	if err != nil {
		s.logError(ctx, err)
		return 3 * time.Second
	}
	if !s.applyReplyPage(ctx, watches, page, acked) && len(page.Replies)+len(page.Closed) > 0 {
		return time.Second
	}
	return 0
}

func (s *replyWatchService) findCollector(ctx context.Context, c store.RemoteReplyCollector) error {
	started := s.manager.now()
	found, err := s.remote.transport.Find(ctx, collectorRoute(c), c.ID)
	if err != nil {
		return err
	}
	if found.Found {
		_, err = s.remote.db.BindRemoteReplyCollector(ctx, c.ID, found.WatchID, found.SessionID)
		return err
	}
	absentBefore := started.Add(-5 * time.Minute)
	if c.CreatedAt.After(absentBefore) {
		return nil
	}
	return s.finishCollector(ctx, c, store.ReplyOutcomeUnknown, "The message may not have arrived.", absentBefore)
}

func (s *replyWatchService) ackCollector(ctx context.Context, c store.RemoteReplyCollector) error {
	if c.RemoteWatchID != "" && s.manager.now().Before(c.ExpiresAt) {
		if err := s.remote.transport.Ack(ctx, collectorRoute(c), c.RemoteWatchID, c.LastRevision); err != nil {
			return err
		}
	}
	if c.State == store.RemoteReplyClosing {
		return s.removeCollector(ctx, c)
	}
	return nil
}

func (s *replyWatchService) ackRevision(ctx context.Context, c store.RemoteReplyCollector, acked map[string]int64) {
	if err := s.ackCollector(ctx, c); err != nil {
		s.logError(ctx, err)
		return
	}
	acked[c.ID] = c.LastRevision
}

func (s *replyWatchService) applyReplyPage(
	ctx context.Context,
	watches map[string]store.RemoteReplyCollector,
	page remoteproto.ReplyPage,
	acked map[string]int64,
) bool {
	progress := false
	seen := make(map[string]bool)
	for _, r := range page.Replies {
		c, ok := watches[r.WatchID]
		if !ok {
			continue
		}
		seen[r.WatchID] = true
		if r.Revision <= c.LastRevision {
			continue
		}
		if r.Revision != c.LastRevision+1 || r.Final == r.Interim || r.From.SessionID != c.TargetSessionID ||
			(c.LastRevision > 0 && r.Hop != c.Hop) {
			delete(watches, r.WatchID)
			continue
		}
		changed, err := s.collectReply(ctx, c, r, false, time.Time{})
		if err != nil || !changed {
			if !errors.Is(err, store.ErrSessionInputQueueFull) {
				s.logError(ctx, err)
			}
			delete(watches, r.WatchID)
			continue
		}
		progress = true
		c.Hop = r.Hop
		c.LastRevision = r.Revision
		if r.Final {
			c.State = store.RemoteReplyClosing
			delete(watches, r.WatchID)
		} else {
			watches[r.WatchID] = c
		}
		s.ackRevision(ctx, c, acked)
	}
	for _, closed := range page.Closed {
		if c, ok := watches[closed.WatchID]; ok && !seen[closed.WatchID] {
			if err := s.removeCollector(ctx, c); err != nil {
				s.logError(ctx, err)
			} else {
				progress = true
			}
		}
	}
	return progress
}

func (s *replyWatchService) finishCollector(
	ctx context.Context,
	c store.RemoteReplyCollector,
	outcome, text string,
	absentBefore time.Time,
) error {
	target := c.TargetSessionID
	if target == "" {
		target = c.TargetAddress
	}
	_, err := s.collectReply(ctx, c, remoteproto.RemoteReply{
		WatchID: cmp.Or(
			c.RemoteWatchID,
			c.ID,
		),
		Revision: c.LastRevision + 1,
		Final:    true,
		Outcome:  outcome,
		Text:     text,
		Hop:      c.Hop,
		From:     remoteproto.ReplySource{SessionID: target, Title: c.TargetAddress},
	}, true, absentBefore)
	return err
}

func (s *replyWatchService) collectReply(
	ctx context.Context,
	c store.RemoteReplyCollector,
	r remoteproto.RemoteReply,
	local bool,
	absentBefore time.Time,
) (bool, error) {
	name := ""
	if s.remote.links != nil {
		name = s.remote.links.ReplyComputerName(ctx, collectorRoute(c).Computer)
	}
	entry, err := s.remoteWake(c, r, name)
	if err != nil {
		return false, err
	}
	receipt := store.SessionMessageReceipt{
		ItemID: store.SessionAnswerReceiptID(
			store.RemoteReplyWatchID(c.TargetComputerID, r.WatchID),
			r.Revision,
		),
		Kind:               "answer",
		CreatedAt:          entry.Now,
		ReceiverSessionID:  c.SenderSessionID,
		SenderKind:         remoteComputerSenderKind,
		SenderComputerName: name,
		SenderKey:          computerReplyKey(c.TargetComputerID, r.From.SessionID),
		SenderComputerID:   c.TargetComputerID,
		SenderSessionID:    r.From.SessionID,
		SenderWorkspaceID:  r.From.WorkspaceID,
		SenderAgentName:    r.From.AgentName,
		SenderTitle:        r.From.Title,
	}
	var changed bool
	if local {
		changed, err = s.remote.db.EndRemoteReplyCollector(ctx, c, absentBefore, entry, receipt)
	} else {
		changed, err = s.remote.db.CollectRemoteReply(
			ctx,
			c.ID,
			&r,
			replyAckDeadline(entry.Now, c.ExpiresAt),
			entry,
			receipt,
		)
	}
	if err != nil || !changed {
		return false, err
	}
	s.manager.logger.InfoContext(
		ctx,
		"session.reply.collected",
		"watch",
		r.WatchID,
		"computer",
		c.TargetComputerID,
		"wait",
		entry.Now.Sub(c.CreatedAt),
	)
	s.activateReplySender(ctx, c)
	return true, nil
}

func (s *replyWatchService) activateReplySender(ctx context.Context, c store.RemoteReplyCollector) {
	sender, err := s.manager.StoredStatus(ctx, c.SenderSessionID)
	if err != nil {
		return
	}
	if replySenderWakeable(sender) && s.manager.replySenderResumable(ctx, sender.ID) {
		s.resumeSender(ctx, c.ID, sender.ID)
		return
	}
	if sender.State == StateActive {
		s.dispatchReplyWake(sender.ID)
	}
}

func (s *replyWatchService) remoteWake(
	c store.RemoteReplyCollector,
	r remoteproto.RemoteReply,
	name string,
) (store.SessionInputQueueInsert, error) {
	id, err := store.NewID("inq")
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	turn, err := s.manager.newPromptTurnID()
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	w := store.ReplyWatch{
		ID:              store.RemoteReplyWakeID(c.TargetComputerID, r.WatchID, r.Revision),
		MessageID:       c.MessageID,
		TargetSessionID: r.From.SessionID,
		Hop:             r.Hop,
		Outcome:         r.Outcome,
		ReplyText:       r.Text,
		ReplyTruncated:  r.Truncated,
	}
	if r.Interim {
		switch r.Outcome {
		case store.PendingInteractionKindClarify:
			w.InterimWait = "an answer"
		case store.PendingInteractionKindPermission:
			w.InterimWait = "an approval"
		default:
			w.InterimWait = "other work"
		}
	}
	if r.Revision > 1 {
		w.FollowUpAfter = 1
	}
	// The wake ID changes with each revision. Only a bound collector has the original watch ID.
	facts := &acp.PromptReplyMeta{ReplyInterim: r.Interim}
	if c.RemoteWatchID != "" {
		facts.ReplyWatchIDs = []string{c.RemoteWatchID}
	}
	meta, err := json.Marshal(acp.PromptSyntheticMeta{
		Kind: acp.PromptSyntheticKindSessionReply, WakeEventID: w.ID, ChildSessionID: r.From.SessionID,
		ChildComputerID: c.TargetComputerID, ChildComputerName: name, ChildTitle: r.From.Title,
		ChildWorkspaceID: r.From.WorkspaceID, ChildAgentName: r.From.AgentName, Reason: r.Outcome,
		Summary: replySummary(w), Hop: replyWakeHop(w), ReplyTruncated: r.Truncated,
		PromptReplyMeta: facts,
	})
	if err != nil {
		return store.SessionInputQueueInsert{}, err
	}
	message := w.WakeMessageID()
	w.ReplyTruncated = false
	text := fmt.Sprintf("Computer %q. %s", c.TargetComputerID, replyWakeText([]store.ReplyWatch{w}, r.From.Title))
	if r.Truncated {
		text += fmt.Sprintf(
			"\n[Reply truncated. Read compozy__session_history with computer=%q and session_id=%q.]",
			c.TargetComputerID,
			r.From.SessionID,
		)
	}
	return store.SessionInputQueueInsert{
		ID:        id,
		SessionID: c.SenderSessionID,
		OwnerKind: store.SessionInputOwnerSynthetic,
		MessageID: message,
		Priority:  1,
		TurnID:    turn,
		Mode:      store.SessionInputQueueModeQueue,
		Delivery:  store.SessionInputDeliveryAfterTurn,
		Text:      text,
		QueueCap:  s.manager.busyInput.QueueCap,
		Now:       s.manager.now(),
		SyntheticPrompt: &store.SessionInputSyntheticPrompt{
			RunID:    message,
			Delivery: store.SessionInputDeliveryAfterTurn,
			Metadata: meta,
		},
	}, nil
}
