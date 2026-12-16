package session

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func TestChildSettleWakeSkipsOrphanedParent(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.mu.Lock()
	catalog.sessions[orphanSessionID] = store.SessionInfo{
		ID: orphanSessionID, AgentName: "coder", WorkspaceID: h.workspaceID,
		ProfileID: store.DefaultProfileID, SessionType: string(SessionTypeUser),
		State: string(StateOrphaned), InstanceID: "inst-main",
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	catalog.mu.Unlock()

	child := &Info{
		ID: "sess-wake-child", WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID,
		Type: SessionTypeUser,
		Lineage: &store.SessionLineage{
			Kind: store.LineageKindProvenance, ParentSessionID: orphanSessionID,
		},
	}
	if err := h.manager.registerChildSettleWake(t.Context(), child); err != nil {
		t.Fatalf("registerChildSettleWake() error = %v", err)
	}
	eligible, err := h.manager.automaticChildWake(t.Context(), child)
	if err != nil || eligible {
		t.Fatalf("automaticChildWake() = %v, %v, want false, nil", eligible, err)
	}
}
