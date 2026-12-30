package session

import (
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

type pendingTurnHopReset struct {
	eventID           string
	unattributedFloor int
	senderFloors      map[string]int
	reset             bool
	resetEventID      string
}

type turnHopState struct {
	unattributedFloor int
	senderFloors      map[string]int
	reset             bool
	resetEventID      string
	resetGen          uint64
	pendingResets     []pendingTurnHopReset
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
	h.pendingResets = nil
}

func (h *turnHopState) raiseFloor(hop int) {
	if hop <= 0 {
		return
	}
	h.unattributedFloor = max(h.unattributedFloor, hop)
}

func replyChildAddress(meta *acp.PromptSyntheticMeta) string {
	id := strings.TrimSpace(meta.ChildSessionID)
	if id != "" && meta.ChildComputerID != "" {
		return remoteAddress(meta.ChildComputerID, id)
	}
	return id
}

func (h *turnHopState) recordMeta(meta acp.PromptMeta) {
	if meta.Origin != nil && meta.Origin.Hop > 0 {
		h.recordSenderHop(originAddress(meta.Origin), meta.Origin.Hop)
	}
	if meta.Synthetic != nil && meta.Synthetic.Kind == acp.PromptSyntheticKindSessionReply && meta.Synthetic.Hop > 0 {
		h.recordSenderHop(replyChildAddress(meta.Synthetic), meta.Synthetic.Hop)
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

func (h *turnHopState) resetForOperator(eventID string, pending bool) {
	eventID = strings.TrimSpace(eventID)
	if pending && eventID != "" {
		h.pendingResets = append(h.pendingResets, pendingTurnHopReset{
			eventID:           eventID,
			unattributedFloor: h.unattributedFloor,
			senderFloors:      maps.Clone(h.senderFloors),
			reset:             h.reset,
			resetEventID:      h.resetEventID,
		})
	} else {
		h.pendingResets = nil
	}
	h.unattributedFloor = 0
	h.senderFloors = nil
	h.reset = true
	h.resetEventID = eventID
	h.resetGen++
}

func (h *turnHopState) confirmPendingReset(eventID string) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return
	}
	idx := slices.IndexFunc(h.pendingResets, func(p pendingTurnHopReset) bool {
		return p.eventID == eventID
	})
	if idx < 0 {
		return
	}
	h.pendingResets = h.pendingResets[idx+1:]
}

func (h *turnHopState) revertPendingReset(eventID string) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return
	}
	idx := slices.IndexFunc(h.pendingResets, func(p pendingTurnHopReset) bool {
		return p.eventID == eventID
	})
	if idx < 0 {
		return
	}
	failed := h.pendingResets[idx]
	if idx == len(h.pendingResets)-1 {
		h.unattributedFloor = max(h.unattributedFloor, failed.unattributedFloor)
		for sender, hop := range failed.senderFloors {
			h.recordSenderHop(sender, hop)
		}
		h.reset = failed.reset
		h.resetEventID = failed.resetEventID
		h.pendingResets = h.pendingResets[:idx]
		h.resetGen++
		return
	}
	next := &h.pendingResets[idx+1]
	next.unattributedFloor = max(next.unattributedFloor, failed.unattributedFloor)
	for sender, hop := range failed.senderFloors {
		if next.senderFloors == nil {
			next.senderFloors = make(map[string]int)
		}
		next.senderFloors[sender] = max(next.senderFloors[sender], hop)
	}
	next.reset = failed.reset
	next.resetEventID = failed.resetEventID
	h.pendingResets = slices.Delete(h.pendingResets, idx, idx+1)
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

func (s *Session) resetTurnHop(turnID, eventID string, pending bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentTurnID == turnID {
		s.currentTurnHop.resetForOperator(eventID, pending)
		if !pending {
			s.repeat.reset(turnID)
		}
	}
}

func (s *Session) settlePendingTurnHopResetLocked(
	turnID, eventID string, delivery store.SteerDeliveryMode,
) {
	if s.currentTurnID != turnID {
		return
	}
	switch delivery {
	case store.SteerDeliveryInjected:
		if slices.ContainsFunc(
			s.currentTurnHop.pendingResets,
			func(reset pendingTurnHopReset) bool { return reset.eventID == eventID },
		) {
			s.repeat.reset(turnID)
		}
		s.currentTurnHop.confirmPendingReset(eventID)
	case store.SteerDeliveryInterruptFallback:
		s.currentTurnHop.revertPendingReset(eventID)
	}
}
