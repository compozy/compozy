package session

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/admission"
)

func TestSlotLedger(t *testing.T) {
	t.Parallel()

	t.Run("Should keep both slot counts until one grace period after a slow start", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(1000, 0)
		s := &Session{ID: "slow", State: StateStarting}
		m := &Manager{
			agentLimit: newAgentLimit(1),
			now:        func() time.Time { return now },
			sessions:   map[string]*Session{s.ID: s},
		}
		_, held := m.tryAgentSlot(1)
		if !held {
			t.Fatal("initial slot unavailable")
		}
		(&agentStartSlot{manager: m}).release(s)
		now = now.Add(2 * newAgentSlotGrace)
		if m.OccupiedSlots() != 1 || m.AgentSlotAvailable() {
			t.Fatal("lost the slot while starting")
		}
		if err := s.activate(now, false); err != nil {
			t.Fatal(err)
		}
		now = now.Add(newAgentSlotGrace - time.Second)
		if m.OccupiedSlots() != 1 || m.AgentSlotAvailable() {
			t.Fatal("lost the slot during grace")
		}
		now = now.Add(time.Second)
		if m.OccupiedSlots() != 0 || !m.AgentSlotAvailable() {
			t.Fatal("kept the idle slot after grace")
		}
	})
	for _, tt := range []struct {
		name                string
		controllers, starts int
	}{
		{"Should grant only one simultaneous local request (UT-010, UT-051)", 1, 2},
		{"Should grant only one of ten simultaneous creates from two controllers (UT-051)", 2, 10},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			m := h.manager
			results := make(chan error, tt.starts)
			start := make(chan struct{})
			for i := range tt.starts {
				go func() {
					<-start
					owner := "local"
					if tt.controllers > 1 {
						owner = fmt.Sprintf("device:%d", i%tt.controllers)
					}
					grant, err := m.ReserveSlot(SlotRequest{Owner: owner, RequestID: fmt.Sprint(i)}, 1)
					if err == nil {
						ctx, release, beginErr := m.BeginSlot(t.Context(), owner, grant.ID, 1)
						if beginErr != nil {
							results <- fmt.Errorf("begin: %v", beginErr)
							return
						}
						defer release()
						if got := m.OccupiedSlots(); got != 1 {
							results <- fmt.Errorf("start count = %d", got)
							return
						}
						_, err = m.Create(
							admission.WithBackgroundWork(ctx),
							&CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
						)
					}
					results <- err
				}()
			}
			close(start)
			refused := 0
			for range tt.starts {
				err := <-results
				if errors.Is(err, ErrAutomaticLimit) {
					refused++
				} else if err != nil {
					t.Fatal(err)
				}
			}
			if refused != tt.starts-1 || m.OccupiedSlots() != 1 {
				t.Fatalf("refused = %d, occupied = %d", refused, m.OccupiedSlots())
			}
			for _, s := range m.activeSessions() {
				cleanupSessionStop(t, h, s.ID)
			}
		})
	}

	t.Run("Should limit retries to their owner and renew a journaled grant (UT-012)", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(1000, 0)
		m := &Manager{agentLimit: newAgentLimit(0), now: func() time.Time { return now }}
		req := SlotRequest{Owner: "computer:a", RequestID: "delegation", Attempt: 1}
		grant, err := m.ReserveSlot(req, 2)
		if err != nil {
			t.Fatal(err)
		}
		again, err := m.ReserveSlot(req, 2)
		if err != nil || grant != again || m.OccupiedSlots() != 1 {
			t.Fatal(again, err)
		}
		req.Owner = "computer:b"
		other, err := m.ReserveSlot(req, 2)
		if err != nil || grant.ID == other.ID || m.OccupiedSlots() != 2 {
			t.Fatal(other, err)
		}
		now = now.Add(30 * time.Second)
		renewed, err := m.RenewSlot(grant.Owner, grant.ID)
		if err != nil || !renewed.ExpiresAt.Equal(now.Add(time.Minute)) {
			t.Fatal(renewed, err)
		}
		now = now.Add(30 * time.Second)
		if m.OccupiedSlots() != 1 {
			t.Fatal("renewal did not extend the grant")
		}
		recovered := &Manager{agentLimit: newAgentLimit(0), now: m.now}
		if err := recovered.RestoreSlot(renewed); err != nil || recovered.OccupiedSlots() != 1 {
			t.Fatal(err)
		}
		if err := recovered.ReleaseSlot(grant.Owner, grant.ID); err != nil || recovered.OccupiedSlots() != 0 {
			t.Fatal(err)
		}
	})

	t.Run("Should refuse an automatic grant when a normal start takes the last slot (UT-051)", func(t *testing.T) {
		t.Parallel()
		m := &Manager{agentLimit: newAgentLimit(1), now: time.Now}
		grant, err := m.ReserveSlot(SlotRequest{Owner: "device:controller", RequestID: "auto"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		_, release, err := m.BeginSlot(t.Context(), "local", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if _, _, err := m.BeginSlot(t.Context(), grant.Owner, grant.ID, 1); !errors.Is(err, ErrAutomaticLimit) {
			t.Fatalf("automatic start: %v", err)
		}
		if err := m.ReleaseSlot(grant.Owner, grant.ID); err != nil || m.OccupiedSlots() != 1 {
			t.Fatalf("release after refusal: %v, occupied %d", err, m.OccupiedSlots())
		}
	})

	t.Run("Should reclaim expired grants only when a slot is free (UT-011, UT-051)", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(1000, 0)
		m := &Manager{agentLimit: newAgentLimit(0), now: func() time.Time { return now }}
		req := SlotRequest{Owner: "local", RequestID: "one"}
		first, err := m.ReserveSlot(req, 1)
		if err != nil || m.OccupiedSlots() != 1 {
			t.Fatal(first, err)
		}
		now = now.Add(time.Minute)
		if m.OccupiedSlots() != 0 {
			t.Fatal("expired grant still occupies a slot")
		}
		req.RequestID = "two"
		second, err := m.ReserveSlot(req, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := m.BeginSlot(t.Context(), first.Owner, first.ID, 1); !errors.Is(err, ErrAutomaticLimit) {
			t.Fatal(err)
		}
		if err := m.ReleaseSlot(second.Owner, second.ID); err != nil {
			t.Fatal(err)
		}
		_, release, err := m.BeginSlot(t.Context(), first.Owner, first.ID, 1)
		if err != nil || m.OccupiedSlots() != 1 {
			t.Fatal(err)
		}
		release()
		release()
		if m.OccupiedSlots() != 0 {
			t.Fatal("failed start retained a slot")
		}
	})

	t.Run(
		"Should exclude waiting parents only from automatic admission and allow all_full (UT-051)",
		func(t *testing.T) {
			t.Parallel()
			m := &Manager{now: time.Now, agentLimit: newAgentLimit(2), sessions: map[string]*Session{
				"parent": {ID: "parent", State: StateActive, currentTurnID: "turn"},
			}}
			end := m.TrackSlotWait("parent")
			if m.OccupiedSlots() != 0 || m.workingAgents("") != 1 {
				t.Fatal("incorrect wait count")
			}
			end()
			for _, owner := range []string{"local", "device:controller"} {
				_, release, err := m.BeginSlot(t.Context(), owner, "", 1)
				if err != nil {
					t.Fatal(err)
				}
				if m.OccupiedSlots() != 2 || m.AgentSlotAvailable() {
					t.Fatal("all_full bypassed the hard count")
				}
				release()
			}
		},
	)
}
