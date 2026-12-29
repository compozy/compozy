package session

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// RemoteMessageOrigin uses only the verified caller. The source supplies the hop before delivery.
func (m *Manager) RemoteMessageOrigin(
	c *toolspkg.RemoteCaller, inReplyTo string, notify bool,
) (*acp.PromptOriginMeta, error) {
	if c == nil || (c.ComputerID == "" && c.DeviceID == "") {
		return nil, errors.New("session: a remote message requires a verified sender")
	}
	if strings.ContainsAny(c.SessionID, "\r\n\x00") || c.SessionID != strings.TrimSpace(c.SessionID) {
		return nil, errors.New("session: invalid remote sender session ID")
	}
	if limit := m.messagingConfig().MaxHops; c.Hop >= limit {
		return nil, &MessageHopLimitError{Limit: limit}
	}
	origin := acp.PromptOriginMeta{
		Kind: acp.PromptOriginKindSession, SessionID: c.SessionID, WorkspaceID: c.WorkspaceID,
		ComputerID: c.ComputerID, ComputerName: strings.Join(strings.Fields(c.DisplayName), " "),
		ProfileID: c.ProfileID, AgentName: strings.Join(strings.Fields(c.AgentName), " "), TitleAtSend: c.Title,
		SenderTurnID: c.TurnID, Hop: c.Hop + 1, InReplyTo: inReplyTo, NotifyOnComplete: notify,
	}.Normalize()
	if origin.ComputerName == "" {
		origin.ComputerName = "Another device"
	}
	if err := origin.Validate(); err != nil {
		return nil, err
	}
	return &origin, nil
}

// A device has no public address. Its hop contributes to the floor but cannot prove a reply.
func originAddress(origin *acp.PromptOriginMeta) string {
	if origin.IsSessionMessage() {
		if origin.ComputerID != "" {
			return remoteAddress(origin.ComputerID, origin.SessionID)
		}
		if origin.ComputerName != "" {
			return ""
		}
	}
	return origin.DeliverySessionID()
}

func remoteAddress(computerID, sessionID string) string {
	return (toolspkg.RemoteCaller{ComputerID: computerID, SessionID: sessionID}).SenderKey()
}

// RemoteMessageHop returns the hop to sign and whether the request proves a text reply.
// Only the destination increments the hop. Non-prompt operations never inherit reply authority.
func (m *Manager) RemoteMessageHop(ctx context.Context, sender string, req *toolspkg.CallRequest) (int, bool, error) {
	turn, err := m.currentTurnMessageContext(ctx, sender)
	if err != nil {
		return 0, false, err
	}
	hop := turn.effectiveHop()
	var proved bool
	switch req.ToolID {
	case toolspkg.ToolIDSessionPrompt:
		var input struct {
			SessionID string `json:"session_id"`
			InReplyTo string `json:"in_reply_to"`
		}
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return 0, false, err
		}
		proved, err = m.CanReplyToRemoteSession(ctx, sender, req.ForwardComputer, req.Input)
		if err != nil {
			return 0, false, err
		}
		target := strings.TrimSpace(input.SessionID)
		current := input.InReplyTo == "" && target != "" && turn.drivenBy(remoteAddress(req.ForwardComputer, target))
		if hop > 0 && (proved || current) {
			hop--
		}
	case toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork, toolspkg.ToolIDSessionCreate,
		toolspkg.ToolIDSessionSpawn, toolspkg.ToolIDSessionSideOpen:
		var input struct {
			Message     string           `json:"message"`
			Prompt      string           `json:"prompt"`
			Attachments []jsontext.Value `json:"attachments"`
		}
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return 0, false, err
		}
		if strings.TrimSpace(input.Message) == "" && strings.TrimSpace(input.Prompt) == "" &&
			len(input.Attachments) == 0 {
			return hop, false, nil
		}
	}
	if limit := m.messagingConfig().MaxHops; hop >= limit {
		return 0, false, &MessageHopLimitError{Limit: limit}
	}
	return hop, proved, nil
}

// CanReplyToRemoteSession exempts only the reach decision. The caller must resolve the
// computer and enforce folder access, tool policy and approval independently.
func (m *Manager) CanReplyToRemoteSession(ctx context.Context, sender, computerID string, input []byte) (bool, error) {
	target, message, ok := RemoteReplyAddress(input)
	if computerID == "" || !ok {
		return false, nil
	}
	return m.CanReplyToSession(ctx, sender, remoteAddress(computerID, target), message)
}

// RemoteReplyAddress accepts only text replies. The source must also prove receipt of the message.
func RemoteReplyAddress(input []byte) (string, string, bool) {
	var reply struct {
		Computer       string         `json:"computer"`
		SessionID      string         `json:"session_id"`
		Message        string         `json:"message"`
		InReplyTo      string         `json:"in_reply_to"`
		MessageID      string         `json:"message_id"`
		IdempotencyKey string         `json:"idempotency_key"`
		Notify         bool           `json:"notify_on_complete"`
		Mode           jsontext.Value `json:"mode"`
	}
	if json.Unmarshal(input, &reply, json.RejectUnknownMembers(true)) != nil ||
		strings.TrimSpace(reply.Message) == "" || strings.TrimSpace(reply.SessionID) == "" ||
		!validReplyMode(reply.Mode) {
		return "", "", false
	}
	message := strings.TrimSpace(reply.InReplyTo)
	return strings.TrimSpace(reply.SessionID), message, message != ""
}

func validReplyMode(raw jsontext.Value) bool {
	if len(raw) == 0 {
		return true
	}
	var mode string
	return json.Unmarshal(raw, &mode) == nil && (mode == "queue" || mode == "steer")
}

func (m *Manager) queueAuthor(ctx context.Context, target string) (*acp.PromptOriginMeta, error) {
	if remote := ActingRemoteCaller(ctx); remote != nil {
		return m.RemoteMessageOrigin(remote, "", false)
	}
	sender := actingSessionID(ctx)
	if sender == "" {
		return nil, nil
	}
	if sender == target {
		// Editing one's own queue does not send a message to a different session.
		return m.localActionOrigin(ctx, sender)
	}
	return m.SessionMessageOrigin(ctx, MessageOriginRequest{SenderSessionID: sender, TargetSessionID: target})
}

func (m *Manager) localActionOrigin(ctx context.Context, sender string) (*acp.PromptOriginMeta, error) {
	actor, err := m.Status(ctx, sender)
	if err != nil {
		return nil, err
	}
	hop := 0
	if _, active := m.Get(sender); active {
		hop, err = m.CurrentTurnEffectiveHop(ctx, sender)
		if err != nil {
			return nil, err
		}
	}
	if limit := m.messagingConfig().MaxHops; hop >= limit {
		return nil, &MessageHopLimitError{Limit: limit}
	}
	return &acp.PromptOriginMeta{
		Kind:         acp.PromptOriginKindSession,
		SessionID:    actor.ID,
		WorkspaceID:  actor.WorkspaceID,
		ProfileID:    actor.ProfileID,
		AgentName:    actor.AgentName,
		TitleAtSend:  actor.Name,
		SenderTurnID: actor.ActiveTurnID,
		Hop:          hop + 1,
	}, nil
}

// RemoteMessageIDs isolates the two admission identifiers from all other senders.
func RemoteMessageIDs(c *toolspkg.RemoteCaller, messageID, key string) (string, string) {
	sender := c.SenderKey()
	messageID = remoteproto.RemoteID(sender, strings.TrimSpace(messageID))
	key = remoteproto.RemoteID(sender, strings.TrimSpace(key))
	return messageID, key
}

func remoteSenderKey(ctx context.Context) string {
	if c := ActingRemoteCaller(ctx); c != nil {
		return c.SenderKey()
	}
	return ""
}

func (m *Manager) requireQueueOwner(ctx context.Context, target, entryID string) error {
	if sender := remoteSenderKey(ctx); sender != "" {
		entry, err := m.inputQueue.Get(ctx, target, strings.TrimSpace(entryID))
		if err != nil {
			return err
		}
		if entry.OriginSenderKey != sender || entry.OriginClass != store.SessionInputOriginClassAgent {
			return store.ErrSessionInputProtected
		}
	}
	return nil
}

func (m *Manager) mutationAuthor(
	ctx context.Context, target, entryID string, messageID, key *string,
) (inputqueue.MentionAdmission, error) {
	if err := m.requireQueueOwner(ctx, target, entryID); err != nil {
		return inputqueue.MentionAdmission{}, err
	}
	origin, err := m.queueAuthor(ctx, target)
	if err != nil {
		return inputqueue.MentionAdmission{}, err
	}
	raw, err := encodePromptOrigin(origin)
	if err != nil {
		return inputqueue.MentionAdmission{}, err
	}
	sender := actingSessionID(ctx)
	if remote := ActingRemoteCaller(ctx); remote != nil {
		*messageID, *key = RemoteMessageIDs(remote, *messageID, *key)
	}
	return inputqueue.MentionAdmission{Origin: raw, SenderKey: sender}, nil
}

// A retry restores the original author even if the source has since changed its title or turn.
func (req *promptRequest) bindMessageSender(ctx context.Context, opts *SendPromptOpts) error {
	sender := req.sender()
	if fp := opts.firstPrompt; fp != nil {
		origin, err := decodePromptOrigin(fp.Origin)
		if err != nil {
			return err
		}
		opts.Origin = origin
		sender.key, sender.verifiedAt = fp.OriginSenderKey, fp.RemoteVerifiedAt
	}
	if remote := ActingRemoteCaller(ctx); remote != nil && opts.Origin.IsSessionMessage() {
		if opts.firstPrompt != nil && sender.key != remote.SenderKey() {
			return store.ErrSessionPromptIdempotencyConflict
		}
		sender = remotePromptSender{
			key: remote.SenderKey(), replyRequestID: remote.ReplyRequestID, verifiedAt: remote.VerifiedAt,
		}
	}
	if sender != (remotePromptSender{}) {
		req.remote = &sender
	}
	if sender.key != "" && opts.NotifyOnComplete && strings.TrimSpace(sender.replyRequestID) == "" {
		return errors.New("session: a remote reply watch requires a request ID")
	}
	if sender.key != "" && sender.verifiedAt.IsZero() {
		return errors.New("session: remote prompt requires verification time")
	}
	return nil
}
