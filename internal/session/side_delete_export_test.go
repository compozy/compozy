package session

import (
	"strings"
	"testing"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// TestSideFamilyDeleteExportsSubagentResults covers the side-family delete path of a
// catalog-only owner.
//
// Invariant: the family cascade erases the members' `session_subagents` rows, so a
// member's completed results are exported to the audit ledger first. A result the
// cascade would erase is never lost silently. A failed export leaves the family
// intact.
// Owner: session side-family delete; canonical suite: side_delete_family_test.go.
func TestSideFamilyDeleteExportsSubagentResults(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	// The export writes to the audit ledger, so the harness carries one that
	// records the rows the test reads back.
	ledger := &recordingEventLedger{}
	h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option {
		return WithEventLedger(ledger)
	})
	// The export reads the subagent results through the subagent service, so the
	// harness carries one that serves the rows the test writes.
	service, subagents, _ := newSubagentTestService(t)
	h.manager.SetSubagentService(service)
	main := h.newDeriveSource(t)
	side := h.openSide(t, main, "exported-side")

	// The side chat owns a completed subagent whose result the cascade would erase.
	result := "the delegated child finished the review"
	child := h.sideDelegate(t, side)
	childID := child.ID
	row := store.SessionSubagent{
		ID: "sub-" + side.ID, WorkspaceID: h.workspaceID, ParentSessionID: side.ID,
		ParentTurnID: "turn", Origin: store.SubagentOriginDelegated, IdempotencyKey: childID,
		RequestFingerprint: childID, Title: "child", Depth: 1,
		WakePolicy: store.SubagentWakePolicySettledOnly,
	}
	if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
		t.Fatalf("ReserveSubagent() error = %v", err)
	}
	// The export reads the result from the subagent service's store, so the
	// settled row carries the result the finalize wrote.
	settled := row
	settled.Status = store.SubagentStatusCompleted
	settled.Result = &result
	subagents.rows["sub-"+side.ID] = settled
	if _, err := h.db.LinkChild(ctx, row.ID, childID, side.Info().CreatedAt); err != nil {
		t.Fatalf("LinkChild() error = %v", err)
	}
	if err := h.manager.Stop(ctx, side.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if _, _, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
		ID: row.ID, Status: store.SubagentStatusCompleted,
		ChildActivity: store.SubagentChildActivityStopped, Result: &result,
	}); err != nil {
		t.Fatalf("FinalizeSubagent() error = %v", err)
	}

	preview := h.sidePreview(t, main, side, false)
	if _, err := h.deleteSide(t, main, side, preview.DeleteFamilyRevision); err != nil {
		t.Fatalf("deleteSide() error = %v", err)
	}

	ledger.mu.Lock()
	rows := append([]store.EventSummary(nil), ledger.rows...)
	ledger.mu.Unlock()
	var exported []store.EventSummary
	for _, row := range rows {
		if row.Type == eventspkg.SessionSubagentsExported {
			exported = append(exported, row)
		}
	}
	if len(exported) == 0 {
		t.Fatal("the side-family delete exported no subagent results")
	}
	if exported[0].SessionID != "" {
		t.Fatalf("exported session = %q, want a durable workspace-scoped event", exported[0].SessionID)
	}
	if !strings.Contains(string(exported[0].Content), `"session_id":"`+side.ID+`"`) {
		t.Fatalf("exported content lost the side parent id: %s", exported[0].Content)
	}
	if !strings.Contains(string(exported[0].Content), result) {
		t.Fatalf("exported content lost the subagent result: %s", exported[0].Content)
	}
}
