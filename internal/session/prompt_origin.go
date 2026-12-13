package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

//nolint:revive,staticcheck // This sentinel is the exact public message required by the session message contract.
var ErrSessionMessageHopLimit = errors.New("Message chain limit reached (8 hops). Ask the operator to continue.")

func prepareSendPromptOrigin(req *promptRequest, opts SendPromptOpts, mode BusyInputMode) (BusyInputMode, error) {
	origin := acp.ClonePromptOriginMeta(opts.Origin)
	req.meta.Origin = origin
	req.notifyOnComplete = opts.NotifyOnComplete
	if origin == nil {
		if opts.NotifyOnComplete {
			return mode, errors.New("session: notify_on_complete requires origin")
		}
		return mode, nil
	}
	origin.NotifyOnComplete = opts.NotifyOnComplete
	if origin.Hop > acp.MaxSessionMessageHops {
		return mode, ErrSessionMessageHopLimit
	}
	if err := origin.Validate(); err != nil {
		return mode, err
	}
	req.supersede = !origin.IsComponent() && opts.Supersede
	if origin.DeliverySessionID() != "" {
		origin.AfterTurnOnly = opts.WhenBusyQueue
		mode = agentBusyInputMode(mode)
	}
	return mode, nil
}

func encodePromptOrigin(origin *acp.PromptOriginMeta) (json.RawMessage, error) {
	if origin == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(origin)
	if err != nil {
		return nil, fmt.Errorf("session: encode prompt origin: %w", err)
	}
	return encoded, nil
}

func decodePromptOrigin(raw json.RawMessage) (*acp.PromptOriginMeta, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(raw, &origin); err != nil {
		return nil, fmt.Errorf("session: decode prompt origin: %w", err)
	}
	if err := origin.Validate(); err != nil {
		return nil, err
	}
	return acp.ClonePromptOriginMeta(&origin), nil
}

// promptOriginMessageAfter attributes a message to its agent sender while leaving
// a leading operator-authored section above the attribution. The sender's text
// cannot open that section's envelope: its tag is neutralized below the header.
func promptOriginMessageAfter(origin *acp.PromptOriginMeta, message string, sections []acp.PromptSection) string {
	if !attributedPromptOrigin(origin) {
		return message
	}
	for _, section := range sections {
		if !section.OperatorAuthored || section.Content == "" || !strings.HasPrefix(message, section.Content) {
			continue
		}
		rest := strings.TrimLeft(strings.TrimPrefix(message, section.Content), "\n")
		if end := strings.IndexAny(section.Content, " >"); end > 1 && section.Content[0] == '<' {
			name := section.Content[1:end]
			rest = strings.NewReplacer("<"+name, "&lt;"+name, "</"+name, "&lt;/"+name).Replace(rest)
		}
		return section.Content + "\n\n" + promptOriginMessage(origin, rest)
	}
	return promptOriginMessage(origin, message)
}

func (m *Manager) attributeProviderPrompt(
	ctx context.Context, session *Session, message string, sections []acp.PromptSection,
) string {
	origin := m.replyPromptOrigin(ctx, session.CurrentPromptMeta().Origin)
	message = promptOriginMessageAfter(origin, message, sections)
	if header := m.replyContinuationHeader(ctx, session.ID); header != "" {
		message += "\n\n" + header
	}
	return message
}

func promptOriginMessage(origin *acp.PromptOriginMeta, message string) string {
	origin = acp.ClonePromptOriginMeta(origin)
	if !attributedPromptOrigin(origin) {
		return message
	}
	if origin.IsExtension() {
		name := strings.TrimPrefix(origin.Provenance, "extension:")
		return fmt.Sprintf("[Automated message from extension %q]\n\n%s", name, message)
	}
	if origin.Kind == acp.PromptOriginKindOperator {
		return "[Message from the operator via an extension]\n\n" + message
	}
	reply := fmt.Sprintf("To reply, call compozy__session_prompt with session_id %q.", origin.SessionID)
	if origin.NotifyOnComplete {
		reply = "Your final answer in this turn is sent back to it automatically. " +
			"If you end this turn with a registered wait or delegated work, that reply is interim. " +
			"CompozyOS also sends your answer from the later turn that settles the work."
	}
	identity := origin.SessionID
	if origin.AgentName != "" {
		identity += ", agent " + origin.AgentName
	}
	return fmt.Sprintf(
		"[Message from session %q (%s) via compozy__session_prompt — another agent, not the operator. %s]\n\n%s",
		origin.TitleAtSend,
		identity,
		reply,
		message,
	)
}

// attributedPromptOrigin reports whether a provider prompt needs a sender header.
func attributedPromptOrigin(origin *acp.PromptOriginMeta) bool {
	return origin.IsSessionMessage() || origin.IsExtension() ||
		(origin != nil && origin.Kind == acp.PromptOriginKindOperator)
}

type turnHopState struct {
	unattributedFloor int
	senderFloors      map[string]int
	reset             bool
	resetEventID      string
	resetGen          uint64
}

func (h *turnHopState) init(meta acp.PromptMeta) {
	h.clear()
	h.recordMeta(meta)
}

func (h *turnHopState) clear() {
	h.unattributedFloor = 0
	h.senderFloors = nil
	h.reset = false
	h.resetEventID = ""
}

func (h *turnHopState) raiseFloor(hop int) {
	if hop <= 0 {
		return
	}
	h.unattributedFloor = max(h.unattributedFloor, hop)
}

func (h *turnHopState) recordMeta(meta acp.PromptMeta) {
	if meta.Origin != nil && meta.Origin.Hop > 0 {
		h.recordSenderHop(meta.Origin.DeliverySessionID(), meta.Origin.Hop)
	}
	if meta.Synthetic != nil && meta.Synthetic.Kind == acp.PromptSyntheticKindSessionReply && meta.Synthetic.Hop > 0 {
		h.recordSenderHop(meta.Synthetic.ChildSessionID, meta.Synthetic.Hop)
	}
}

func (h *turnHopState) recordSenderHop(sender string, hop int) {
	if hop <= 0 {
		return
	}
	if id := strings.TrimSpace(sender); id != "" {
		if h.senderFloors == nil {
			h.senderFloors = make(map[string]int)
		}
		h.senderFloors[id] = max(h.senderFloors[id], hop)
		return
	}
	h.unattributedFloor = max(h.unattributedFloor, hop)
}

func (h *turnHopState) resetForOperator(eventID string) {
	h.unattributedFloor = 0
	h.senderFloors = nil
	h.reset = true
	h.resetEventID = strings.TrimSpace(eventID)
	h.resetGen++
}

func (h *turnHopState) applyTo(turn *turnMessageContext) {
	turn.hop = max(turn.hop, h.unattributedFloor)
	for sender, hop := range h.senderFloors {
		turn.addSenderHop(sender, hop)
	}
}

func (s *Session) raiseTurnHop(turnID string, hop int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentTurnID == turnID {
		s.currentTurnHop.raiseFloor(hop)
	}
}

func (s *Session) raiseTurnHopMeta(turnID string, meta acp.PromptMeta) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentTurnID == turnID {
		s.currentTurnHop.recordMeta(meta)
	}
}

func (s *Session) resetTurnHop(turnID, eventID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentTurnID == turnID {
		s.currentTurnHop.resetForOperator(eventID)
	}
}

func (s *Session) revertPendingTurnHopResetLocked(turnID, eventID string) {
	eventID = strings.TrimSpace(eventID)
	if eventID != "" && s.currentTurnID == turnID &&
		s.currentTurnHop.reset && s.currentTurnHop.resetEventID == eventID {
		s.currentTurnHop.reset = false
		s.currentTurnHop.resetEventID = ""
		s.currentTurnHop.resetGen++
	}
}

// CurrentTurnEffectiveHop includes the pre-provider fence and every durable input since the last operator reset.
func (m *Manager) CurrentTurnEffectiveHop(ctx context.Context, sessionID string) (int, error) {
	turn, err := m.currentTurnMessageContext(ctx, sessionID)
	return turn.effectiveHop(), err
}

// turnMessageContext is what the active turn knows about the session messages driving it.
type turnMessageContext struct {
	human bool
	// hop holds unattributed hops (such as bare pre-provider floors) since the last operator reset.
	hop int
	// senderHops holds each sender's highest hop in the active turn since the last operator reset.
	senderHops map[string]int
	// senders holds every session whose input started or joined the active turn, including reply wakes.
	senders map[string]struct{}
}

func (c turnMessageContext) effectiveHop() int {
	hop := c.hop
	for _, senderHop := range c.senderHops {
		hop = max(hop, senderHop)
	}
	return hop
}

func (c turnMessageContext) drivenBy(sessionID string) bool {
	_, ok := c.senders[strings.TrimSpace(sessionID)]
	return ok
}

func (m *Manager) currentTurnMessageContext(ctx context.Context, sessionID string) (turnMessageContext, error) {
	s, err := m.lookup(strings.TrimSpace(sessionID))
	if err != nil {
		return turnMessageContext{}, err
	}
	for {
		s.mu.RLock()
		turnID := s.currentTurnID
		meta := s.currentPromptMeta
		hopReset := s.currentTurnHop.reset
		resetEventID := s.currentTurnHop.resetEventID
		resetGen := s.currentTurnHop.resetGen
		s.mu.RUnlock()
		if turnID == "" {
			return turnMessageContext{}, nil
		}
		turn := turnMessageContext{senders: map[string]struct{}{}, senderHops: map[string]int{}}
		turn.addPromptMeta(meta)
		if !turn.human {
			if reader, ok := m.promptAdmissionStore.(interface {
				HumanSessionTurn(context.Context, string, string) (bool, error)
			}); ok {
				turn.human, err = reader.HumanSessionTurn(ctx, sessionID, turnID)
				if err != nil {
					return turnMessageContext{}, err
				}
			}
		}
		sawResetEvent, err := m.addTurnInputEvents(ctx, sessionID, turnID, resetEventID, &turn)
		if err != nil {
			return turnMessageContext{}, err
		}
		if hopReset && !sawResetEvent {
			turn.resetHop()
		}
		s.mu.RLock()
		sameTurn := s.currentTurnID == turnID && s.currentTurnHop.resetGen == resetGen
		if sameTurn {
			s.currentTurnHop.applyTo(&turn)
		}
		s.mu.RUnlock()
		if sameTurn {
			return turn, nil
		}
		if err := ctx.Err(); err != nil {
			return turnMessageContext{}, err
		}
	}
}

// addTurnInputEvents folds in every durable input of the turn in sequence order: operator and
// agent messages, and the reply wakes a batched dispatch carried after the turn's own input.
func (m *Manager) addTurnInputEvents(
	ctx context.Context,
	sessionID, turnID, resetEventID string,
	turn *turnMessageContext,
) (bool, error) {
	query := store.EventQuery{
		TurnID:  turnID,
		Types:   []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry},
		Forward: true,
		Limit:   200,
	}
	sawResetEvent := false
	for {
		page, err := m.Events(ctx, sessionID, query)
		if err != nil {
			return false, err
		}
		for _, stored := range page {
			event, err := transcript.UnmarshalAgentEvent(stored.Content)
			if err != nil {
				return false, err
			}
			turnSource := acp.PromptTurnSourceUser
			if stored.Type == acp.EventTypeSyntheticReentry {
				turnSource = acp.PromptTurnSourceSynthetic
			}
			turn.addPromptMeta(acp.PromptMeta{
				TurnSource: turnSource,
				Origin:     event.PromptOrigin(),
				Synthetic:  event.Synthetic,
			})
			if resetEventID != "" && stored.ID == resetEventID {
				sawResetEvent = true
			}
		}
		if len(page) < query.Limit {
			break
		}
		query.AfterSequence = page[len(page)-1].Sequence
	}
	return sawResetEvent, nil
}

func isOperatorPromptMeta(meta acp.PromptMeta) bool {
	if meta.Synthetic != nil || meta.Judge != nil || meta.TurnSource == acp.PromptTurnSourceSynthetic {
		return false
	}
	return meta.Origin == nil || meta.Origin.Kind == acp.PromptOriginKindOperator || meta.Origin.IsComponent()
}

func (c *turnMessageContext) resetHop() {
	c.hop = 0
	clear(c.senderHops)
}

func (c *turnMessageContext) addSenderHop(sender string, hop int) {
	if hop <= 0 {
		return
	}
	if id := strings.TrimSpace(sender); id != "" {
		if c.senderHops == nil {
			c.senderHops = make(map[string]int)
		}
		c.senderHops[id] = max(c.senderHops[id], hop)
		return
	}
	c.hop = max(c.hop, hop)
}

func (c *turnMessageContext) addOrigin(origin *acp.PromptOriginMeta) {
	if origin == nil {
		return
	}
	c.addSenderHop(origin.DeliverySessionID(), origin.Hop)
	if id := strings.TrimSpace(origin.SessionID); id != "" {
		c.senders[id] = struct{}{}
	}
}

func (c *turnMessageContext) addPromptMeta(meta acp.PromptMeta) {
	if meta.Origin == nil && meta.Synthetic == nil && meta.Judge == nil &&
		meta.TurnSource != acp.PromptTurnSourceSynthetic {
		c.human = true
	}
	if isOperatorPromptMeta(meta) {
		c.resetHop()
		return
	}
	c.addOrigin(meta.Origin)
	if meta.Synthetic != nil && meta.Synthetic.Kind == acp.PromptSyntheticKindSessionReply {
		c.addSenderHop(meta.Synthetic.ChildSessionID, meta.Synthetic.Hop)
		if id := strings.TrimSpace(meta.Synthetic.ChildSessionID); id != "" {
			c.senders[id] = struct{}{}
		}
	}
}

type promptAdmissionLookup interface {
	LookupSessionPromptAdmission(context.Context, string, string, string) (store.SessionPromptAdmission, bool, error)
}

// PromptAdmissionReplayOrigin reports whether this message identity was already admitted for the target and
// returns the origin frozen with it (nil for operator or pre-origin admissions). A retry of an admitted send
// replays that receipt even when a new send from the caller would now be refused.
func (m *Manager) PromptAdmissionReplayOrigin(
	ctx context.Context,
	workspaceID, sessionID, messageID, idempotencyKey string,
) (bool, *acp.PromptOriginMeta, error) {
	lookup, ok := m.promptAdmissionStore.(promptAdmissionLookup)
	if !ok {
		return false, nil, nil
	}
	admission, found, err := lookup.LookupSessionPromptAdmission(ctx, workspaceID, sessionID, idempotencyKey)
	if err != nil || !found || admission.MessageID != messageID {
		return false, nil, err
	}
	origin, err := decodePromptOrigin(admission.Origin)
	if err != nil {
		return false, nil, err
	}
	return true, origin, nil
}
