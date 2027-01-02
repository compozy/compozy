package session

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

const SlotGrantTTL = time.Minute

var (
	ErrAutomaticLimit  = errors.New("automatic_limit_reached")
	ErrSlotReservation = errors.New("invalid_reservation")
)

// SlotRequest identifies one attempt. Prefix remote owners with device: or computer:.
type SlotRequest struct {
	Owner     string
	RequestID string
	Attempt   int
}

type SlotGrant struct {
	SlotRequest
	ID        string
	ExpiresAt time.Time
}

func (m *Manager) AgentHardLimit() int { return m.agentLimit.max }

func (m *Manager) OccupiedSlots() int {
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	return m.countAgentsLocked("", true)
}

func (m *Manager) ReserveSlot(req SlotRequest, limit int) (SlotGrant, error) {
	if strings.TrimSpace(req.Owner) == "" || strings.TrimSpace(req.RequestID) == "" || req.Attempt < 0 {
		return SlotGrant{}, ErrSlotReservation
	}
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	now := m.now()
	for id, grant := range l.grants {
		if grant.SlotRequest == req {
			if now.Before(grant.ExpiresAt) || l.queued[id] {
				return grant, nil
			}
			delete(l.grants, id)
		}
	}
	if m.automaticFullLocked(limit) {
		return SlotGrant{}, ErrAutomaticLimit
	}
	grant := SlotGrant{SlotRequest: req, ID: "slot_" + rand.Text(), ExpiresAt: now.Add(SlotGrantTTL).UTC()}
	l.grants[grant.ID] = grant
	return grant, nil
}

func (m *Manager) automaticFullLocked(limit int) bool {
	if hard := m.agentLimit.max; hard > 0 {
		limit = min(hard, limit)
	}
	return m.countAgentsLocked("", true) >= limit
}

// RestoreSlot restores only journaled grants before the daemon accepts work.
func (m *Manager) RestoreSlot(grant SlotGrant) error {
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	if grant.ID == "" || grant.Owner == "" || grant.RequestID == "" || grant.Attempt < 0 ||
		!m.now().Before(grant.ExpiresAt) {
		return ErrSlotReservation
	}
	for _, current := range l.grants {
		if (current.ID == grant.ID || current.SlotRequest == grant.SlotRequest) && current != grant {
			return ErrSlotReservation
		}
	}
	l.grants[grant.ID] = grant
	return nil
}

func (m *Manager) RenewSlot(owner, id string) (SlotGrant, error) {
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	grant, ok := l.grants[id]
	now := m.now()
	if !ok || owner != grant.Owner || !now.Before(grant.ExpiresAt) {
		return SlotGrant{}, ErrSlotReservation
	}
	grant.ExpiresAt = now.Add(SlotGrantTTL).UTC()
	l.grants[id] = grant
	return grant, nil
}

func (m *Manager) ReleaseSlot(owner, id string) error {
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	grant, ok := l.grants[id]
	if !ok || owner != grant.Owner || l.queued[id] {
		return ErrSlotReservation
	}
	delete(l.grants, id)
	return nil
}

// BeginSlot returns a context for one create or spawn. Always defer the returned release.
// An empty reservation selects normal hard-limit admission for all_full.
func (m *Manager) BeginSlot(ctx context.Context, owner, id string, limit int) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if id == "" {
		admitted, release, err := m.holdAgentSlot(
			ctx,
			spawnAgentLimitWait,
			func() error { return m.checkSessionCreationAdmission(ctx) },
		)
		if err != nil {
			return nil, nil, err
		}
		return admitted, func() { release(nil) }, nil
	}
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.queued[id] {
		return nil, nil, ErrSlotReservation
	}
	slot, err := m.consumeSlotLocked(owner, id, limit, l.max)
	if err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, agentSlotKey{}, slot), func() { slot.release(nil) }, nil
}

func (m *Manager) consumeSlotLocked(owner, id string, limit, hard int) (*agentStartSlot, error) {
	l := m.agentLimit
	grant, ok := l.grants[id]
	if !ok || grant.Owner != owner {
		return nil, ErrSlotReservation
	}
	if !m.now().Before(grant.ExpiresAt) && m.automaticFullLocked(limit) {
		return nil, ErrAutomaticLimit
	}
	// A normal start can take the last hard slot after reservation. No create has started,
	// so the controller can release this grant and try the next computer.
	if hard > 0 && m.countAgentsLocked("", false) >= hard {
		return nil, ErrAutomaticLimit
	}
	delete(l.grants, id)
	l.starting++
	return &agentStartSlot{manager: m}, nil
}

type agentStartSlot struct {
	manager *Manager
	settled bool
}

func (s *agentStartSlot) release(created *Session) {
	l := s.manager.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	s.finishLocked(created)
}

func (s *agentStartSlot) finishLocked(created *Session) {
	if s.settled {
		return
	}
	s.settled = true
	l := s.manager.agentLimit
	l.starting--
	if created != nil {
		l.started[created.ID] = struct{}{}
	}
}

func (m *Manager) registerSlot(ctx context.Context, created *Session) error {
	slot, ok := ctx.Value(agentSlotKey{}).(*agentStartSlot)
	if !ok {
		return m.registerStarting(created)
	}
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot.manager != m || slot.settled {
		return ErrSlotReservation
	}
	if err := m.registerStarting(created); err != nil {
		return err
	}
	slot.finishLocked(created)
	return nil
}

// TrackSlotWait excludes a synchronous parent only from automatic placement.
func (m *Manager) TrackSlotWait(parent string) func() {
	l := m.agentLimit
	l.mu.Lock()
	l.waiting[parent]++
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.waiting[parent]--
		if l.waiting[parent] == 0 {
			delete(l.waiting, parent)
		}
	}
}

type subagentSlotKey struct{}
type subagentReservation struct {
	grant SlotGrant
	limit int
}

// WithSubagentSlot transfers a local grant to the queue on successful admission.
func WithSubagentSlot(ctx context.Context, grant SlotGrant, limit int) context.Context {
	return context.WithValue(ctx, subagentSlotKey{}, subagentReservation{grant: grant, limit: limit})
}

func (m *Manager) queueSlot(reservation subagentReservation, maxWorking int) (*agentStartSlot, bool) {
	if reservation.grant.ID == "" {
		if _, held := m.tryAgentSlot(maxWorking); !held {
			return nil, false
		}
		return &agentStartSlot{manager: m}, true
	}
	l := m.agentLimit
	l.mu.Lock()
	defer l.mu.Unlock()
	grant := reservation.grant
	slot, err := m.consumeSlotLocked(grant.Owner, grant.ID, reservation.limit, maxWorking)
	return slot, err == nil
}
