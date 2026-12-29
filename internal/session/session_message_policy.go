package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

var (
	// ErrSessionMessageSelfTarget rejects a session message addressed to the calling session.
	//nolint:revive,staticcheck // This sentinel is the exact public message of the session message contract.
	ErrSessionMessageSelfTarget = errors.New("session_prompt cannot target the calling session.")
	// ErrSessionMessageRateLimited reports an exhausted per sender→target message budget.
	ErrSessionMessageRateLimited = errors.New("session message rate limit reached")
)

// MessageRateLimitError carries the budget that refused a session message.
type MessageRateLimitError struct {
	TargetSessionID string
	Limit           int
	Window          time.Duration
	RetryAfter      time.Duration
}

func (e *MessageRateLimitError) Error() string {
	return fmt.Sprintf(
		"Message rate limit reached: %d messages to session %s within %s. Retry after %s, "+
			"and send fewer, milestone-level messages.",
		e.Limit, e.TargetSessionID, e.Window, e.RetryAfter,
	)
}

func (e *MessageRateLimitError) Unwrap() error { return ErrSessionMessageRateLimited }

// MessageOriginRequest describes one agent session sending a message to another session.
type MessageOriginRequest struct {
	SenderSessionID  string
	AgentName        string
	TargetSessionID  string
	InReplyTo        string
	NotifyOnComplete bool
	// CoordinatedNamespace excludes subordinate turn hops in that extension's group.
	CoordinatedNamespace string
}

// SessionMessageOrigin stamps the immutable sender origin for one agent-to-agent message.
//
// A message answering a session that drives the sender's active turn, or one whose in_reply_to names a
// message that target sent to the sender, keeps the turn's hop instead of adding one: hop measures
// forwarding depth, not conversation length. The per sender→target rate budget is the flood guard.
func (m *Manager) SessionMessageOrigin(
	ctx context.Context,
	req MessageOriginRequest,
) (*acp.PromptOriginMeta, error) {
	sender := strings.TrimSpace(req.SenderSessionID)
	target := strings.TrimSpace(req.TargetSessionID)
	inReplyTo := strings.TrimSpace(req.InReplyTo)
	if sender == "" || target == "" {
		return nil, errors.New("session: message sender and target are required")
	}
	if err := acp.ValidatePromptOriginInReplyTo(inReplyTo); err != nil {
		return nil, err
	}
	if sender == target {
		m.logger.WarnContext(ctx, "session.message.rejected", "reason", "self_target", "sender_session_id", sender)
		return nil, ErrSessionMessageSelfTarget
	}
	turn, err := m.currentTurnMessageContext(ctx, sender)
	if err != nil {
		return nil, err
	}
	senderInfo, err := m.Status(ctx, sender)
	if err != nil {
		return nil, err
	}
	answer := turn.drivenBy(target)
	if !answer && inReplyTo != "" {
		answer, err = m.repliesToTargetMessage(ctx, senderInfo.WorkspaceID, sender, target, inReplyTo)
		if err != nil {
			return nil, err
		}
	}
	baseHop, targetInfo, err := m.messageOriginBaseHop(ctx, req.CoordinatedNamespace, senderInfo, target, turn)
	if err != nil {
		return nil, err
	}
	hop := baseHop + 1
	if answer {
		hop = max(baseHop, 1)
	}
	if limit := m.messagingConfig().MaxHops; hop > limit {
		m.logger.WarnContext(ctx, "session.message.rejected", "reason", "hop_limit", "sender_session_id", sender)
		return nil, &MessageHopLimitError{Limit: limit}
	}
	if err := m.checkSessionMessageBudgetForTarget(ctx, sender, target, targetInfo); err != nil {
		return nil, err
	}
	origin := acp.PromptOriginMeta{
		Kind:             acp.PromptOriginKindSession,
		SessionID:        sender,
		WorkspaceID:      senderInfo.WorkspaceID,
		ProfileID:        senderInfo.ProfileID,
		AgentName:        senderInfo.AgentName,
		TitleAtSend:      senderInfo.Name,
		Hop:              hop,
		SenderTurnID:     senderInfo.ActiveTurnID,
		NotifyOnComplete: req.NotifyOnComplete,
		InReplyTo:        inReplyTo,
	}.Normalize()
	if senderInfo.Liveness != nil && senderInfo.Liveness.Activity != nil && senderInfo.Liveness.Activity.TurnID != "" {
		origin.SenderTurnID = senderInfo.Liveness.Activity.TurnID
	}
	if err := origin.Validate(); err != nil {
		return nil, err
	}
	return &origin, nil
}

// CanReplyToSession verifies a reply against durable incoming message provenance.
func (m *Manager) CanReplyToSession(ctx context.Context, sender, target, messageID string) (bool, error) {
	if sender == "" || target == "" || messageID == "" || sender == target {
		return false, nil
	}
	if err := acp.ValidatePromptOriginInReplyTo(messageID); err != nil {
		return false, err
	}
	info, err := m.Status(ctx, sender)
	if err != nil {
		return false, err
	}
	return m.repliesToTargetMessage(ctx, info.WorkspaceID, sender, target, messageID)
}

// repliesToTargetMessage checks delivery from the exact target, including queue replacements.
func (m *Manager) repliesToTargetMessage(
	ctx context.Context,
	senderWorkspaceID, sender, target, messageID string,
) (bool, error) {
	ledger, ok := m.promptAdmissionStore.(store.SessionMessageLedger)
	if !ok {
		return false, nil
	}
	raw, err := ledger.DeliveredSessionMessageOrigin(ctx, senderWorkspaceID, sender, messageID, target)
	if err != nil || len(raw) == 0 {
		return false, err
	}
	origin, err := decodePromptOrigin(raw)
	if err != nil {
		return false, err
	}
	return origin.IsSessionMessage() && originAddress(origin) == target, nil
}

func (m *Manager) messagingConfig() compozyconfig.SessionMessagingConfig {
	return m.messaging.Normalize()
}

// messageOriginBaseHop excludes subordinate hops in the calling extension's annotated group.
func (m *Manager) messageOriginBaseHop(
	ctx context.Context,
	coordinatedNamespace string,
	senderInfo *Info,
	targetID string,
	turn turnMessageContext,
) (int, *Info, error) {
	namespace := strings.TrimSpace(coordinatedNamespace)
	if namespace == "" || len(turn.senderHops) == 0 ||
		senderInfo == nil || senderInfo.Annotation == nil ||
		senderInfo.Annotation.Namespace != namespace || senderInfo.Annotation.Key == "" {
		return turn.effectiveHop(), nil, nil
	}
	targetInfo, err := m.Status(ctx, targetID)
	if err != nil {
		return 0, nil, fmt.Errorf("session: load target session %s status: %w", targetID, err)
	}
	if !coordinatedSubordinate(namespace, senderInfo, targetInfo) {
		return turn.effectiveHop(), targetInfo, nil
	}
	hop := turn.hop
	for turnSenderID, senderHop := range turn.senderHops {
		if senderHop <= hop {
			continue
		}
		// A remote sender cannot be a local subordinate, even if the session IDs match.
		if strings.HasPrefix(turnSenderID, "cmp:") {
			hop = max(hop, senderHop)
			continue
		}
		var turnSenderInfo *Info
		if turnSenderID == targetID {
			turnSenderInfo = targetInfo
		} else {
			turnSenderInfo, err = m.Status(ctx, turnSenderID)
			if err != nil {
				if errors.Is(err, ErrSessionNotFound) {
					hop = max(hop, senderHop)
					continue
				}
				return 0, nil, fmt.Errorf("session: load turn sender session %s status: %w", turnSenderID, err)
			}
		}
		if coordinatedSubordinate(namespace, senderInfo, turnSenderInfo) {
			continue
		}
		hop = max(hop, senderHop)
	}
	return hop, targetInfo, nil
}

func coordinatedSubordinate(namespace string, coordinator, member *Info) bool {
	if coordinator == nil || member == nil ||
		coordinator.Annotation == nil || member.Annotation == nil {
		return false
	}
	if cmp.Or(strings.TrimSpace(coordinator.ProfileID), store.DefaultProfileID) !=
		cmp.Or(strings.TrimSpace(member.ProfileID), store.DefaultProfileID) ||
		coordinator.WorkspaceID != member.WorkspaceID {
		return false
	}
	if coordinator.Annotation.Namespace != namespace || member.Annotation.Namespace != namespace ||
		coordinator.Annotation.Key == "" || coordinator.Annotation.Key != member.Annotation.Key ||
		member.ID == coordinator.ID {
		return false
	}
	if member.Lineage != nil && member.Lineage.ParentSessionID == coordinator.ID {
		return true
	}
	return !coordinator.Annotation.Subordinate() && member.Annotation.Subordinate()
}

// checkSessionMessageBudget refuses a send once the sender spent its budget for this target.
func (m *Manager) checkSessionMessageBudget(ctx context.Context, sender, target string) error {
	return m.checkSessionMessageBudgetForTarget(ctx, sender, target, nil)
}

func (m *Manager) checkSessionMessageBudgetForTarget(
	ctx context.Context, sender, target string, targetInfo *Info,
) error {
	cfg := m.messagingConfig()
	ledger, ok := m.promptAdmissionStore.(store.SessionMessageLedger)
	if !ok || cfg.RateLimitMessages == compozyconfig.SessionMessagingRateLimitDisabled {
		return nil
	}
	if targetInfo == nil {
		var err error
		targetInfo, err = m.Status(ctx, target)
		if err != nil {
			return err
		}
	}
	now := m.now()
	window, err := ledger.SessionMessageWindow(
		ctx, targetInfo.WorkspaceID, target, sender, now.Add(-cfg.RateLimitWindow),
	)
	if err != nil {
		return err
	}
	if window.Count < cfg.RateLimitMessages {
		return nil
	}
	retryAfter := time.Second
	if !window.OldestAt.IsZero() {
		retryAfter = max(window.OldestAt.Add(cfg.RateLimitWindow).Sub(now), time.Second).Round(time.Second)
	}
	m.logger.WarnContext(
		ctx, "session.message.rejected", "reason", "rate_limited",
		"target_session_id", target, "count", window.Count,
	)
	return &MessageRateLimitError{
		TargetSessionID: target, Limit: cfg.RateLimitMessages, Window: cfg.RateLimitWindow, RetryAfter: retryAfter,
	}
}
