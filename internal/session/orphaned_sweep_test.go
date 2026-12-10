package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type orphanSweepCatalog struct {
	*recordingSessionCatalog
	unresolved map[string]bool
	instance   map[string]bool
}

const (
	orphanSessionID = "sess-orphan"
	removeSessionID = "sess-remove"
	budgetSessionID = "sess-budget"
	mainSessionID   = "sess-main"
	emptySessionID  = "sess-empty-dir"
)

func newOrphanSweepCatalog() *orphanSweepCatalog {
	return &orphanSweepCatalog{
		recordingSessionCatalog: newRecordingSessionCatalog(),
		unresolved:              make(map[string]bool),
		instance:                make(map[string]bool),
	}
}

func (c *orphanSweepCatalog) SessionHasUnresolvedTokenOwnership(
	_ context.Context, sessionID string,
) (bool, error) {
	return c.unresolved[sessionID], nil
}

func (c *orphanSweepCatalog) GuardInstanceMain(_ context.Context, sessionID string) error {
	if c.instance[sessionID] {
		return store.ErrSessionIsInstanceMain
	}
	return nil
}

func (c *orphanSweepCatalog) putOrphan(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessions[id] = store.SessionInfo{
		ID: id, AgentName: "coder", WorkspaceID: "ws-primary", ProfileID: store.DefaultProfileID,
		SessionType: string(SessionTypeUser), State: string(StateOrphaned),
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
}

func (c *orphanSweepCatalog) markState(id string, state State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.sessions[id]
	row.State = string(state)
	c.sessions[id] = row
}

func (c *orphanSweepCatalog) has(id string) bool {
	_, ok := c.get(id)
	return ok
}

func TestOrphanedStateIsTerminal(t *testing.T) {
	t.Parallel()

	for _, state := range []State{StateStopped, StateOrphaned} {
		if !IsTerminalState(state) {
			t.Fatalf("IsTerminalState(%q) = false, want true", state)
		}
		if IsLiveState(state) {
			t.Fatalf("IsLiveState(%q) = true, want false", state)
		}
	}
	for _, state := range []State{StateStarting, StateActive, StateStopping, ""} {
		if IsTerminalState(state) {
			t.Fatalf("IsTerminalState(%q) = true, want false", state)
		}
		if !IsLiveState(state) {
			t.Fatalf("IsLiveState(%q) = false, want true", state)
		}
	}
}

func TestCatalogStatusResolvesOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.putOrphan(orphanSessionID)

	info, err := h.manager.CatalogStatus(t.Context(), orphanSessionID)
	if err != nil {
		t.Fatalf("CatalogStatus() error = %v", err)
	}
	if info.State != StateOrphaned {
		t.Fatalf("CatalogStatus().State = %q, want %q", info.State, StateOrphaned)
	}
	if info.WorkspaceID != h.workspaceID {
		t.Fatalf("CatalogStatus().WorkspaceID = %q, want %q", info.WorkspaceID, h.workspaceID)
	}
	status, err := h.manager.Status(t.Context(), orphanSessionID)
	if err != nil || status.State != StateOrphaned {
		t.Fatalf("Status() = %+v, %v, want orphaned", status, err)
	}
	if _, err := h.manager.StoredStatus(t.Context(), orphanSessionID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("StoredStatus() error = %v, want ErrSessionNotFound", err)
	}
	if _, err := h.manager.CatalogStatus(t.Context(), "sess-unknown"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("CatalogStatus(unknown) error = %v, want ErrSessionNotFound", err)
	}
}

func TestDeleteOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.putOrphan(orphanSessionID)

	if err := h.manager.Delete(t.Context(), orphanSessionID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if catalog.has(orphanSessionID) {
		t.Fatal("Delete() left the orphaned catalog row")
	}
	if _, err := h.manager.CatalogStatus(t.Context(), orphanSessionID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("CatalogStatus(after delete) error = %v, want ErrSessionNotFound", err)
	}
}

func TestSweepOrphanedSessions(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.putOrphan(removeSessionID)
	catalog.putOrphan(budgetSessionID)
	catalog.putOrphan(mainSessionID)
	catalog.putOrphan(emptySessionID)
	if err := os.MkdirAll(filepath.Join(h.homePaths.SessionsDir, emptySessionID), 0o700); err != nil {
		t.Fatal(err)
	}
	catalog.unresolved[budgetSessionID] = true
	catalog.instance[mainSessionID] = true

	// AC-9: a row whose directory still exists never enters the sweep, even if a
	// catalog projection wrongly says orphaned.
	live := createSession(t, h)
	catalog.markState(live.ID, StateOrphaned)

	result, err := h.manager.SweepOrphanedSessions(t.Context())
	if err != nil {
		t.Fatalf("SweepOrphanedSessions() error = %v", err)
	}
	if len(result.Removed) != 1 || result.Removed[0] != removeSessionID {
		t.Fatalf("removed = %v, want [sess-remove]", result.Removed)
	}
	if len(result.RetainedBudget) != 1 || result.RetainedBudget[0] != budgetSessionID {
		t.Fatalf("retained budget = %v, want [sess-budget]", result.RetainedBudget)
	}
	if len(result.RetainedInstanceMain) != 1 || result.RetainedInstanceMain[0] != mainSessionID {
		t.Fatalf("retained instance main = %v, want [sess-main]", result.RetainedInstanceMain)
	}
	if !catalog.has(budgetSessionID) || !catalog.has(mainSessionID) || !catalog.has(live.ID) ||
		!catalog.has(emptySessionID) {
		t.Fatal("sweep removed a retained or live row")
	}
	if catalog.has(removeSessionID) {
		t.Fatal("sweep left the removable orphaned row")
	}

	retained, err := h.manager.RetainedOrphanedSessions(t.Context())
	if err != nil {
		t.Fatalf("RetainedOrphanedSessions() error = %v", err)
	}
	reasons := make(map[string]string, len(retained))
	for _, row := range retained {
		reasons[row.ID] = row.Reason
	}
	if reasons[budgetSessionID] != "budget_unresolved" || reasons[mainSessionID] != "instance_main" {
		t.Fatalf("retained reasons = %v", reasons)
	}

	// AC-6: the sweep is idempotent.
	second, err := h.manager.SweepOrphanedSessions(t.Context())
	if err != nil {
		t.Fatalf("second SweepOrphanedSessions() error = %v", err)
	}
	if len(second.Removed) != 0 {
		t.Fatalf("second sweep removed = %v, want none", second.Removed)
	}
}

func TestSweepOrphanedSessionsRequiresOwnershipReader(t *testing.T) {
	t.Run("Should retain the catalog row when ownership cannot be checked", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		catalog.sessions[orphanSessionID] = store.SessionInfo{
			ID: orphanSessionID, State: string(StateOrphaned), WorkspaceID: "ws-primary",
			ProfileID: store.DefaultProfileID,
		}
		h := newHarness(t, WithSessionCatalog(catalog))
		result, err := h.manager.SweepOrphanedSessions(t.Context())
		if err == nil || !strings.Contains(err.Error(), "token ownership reader is unavailable") ||
			len(result.Removed) != 0 {
			t.Fatalf("SweepOrphanedSessions() = %+v, %v, want refusal", result, err)
		}
		if _, ok := catalog.get(orphanSessionID); !ok {
			t.Fatal("sweep removed a row without checking ownership")
		}
	})
}

func TestExportSubagentResultsBeforeDelete(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	ledger := &recordingEventLedger{}
	h := newHarness(t, WithSessionCatalog(catalog), WithEventLedger(ledger))
	service, db, _ := newSubagentTestService(t)
	h.manager.SetSubagentService(service)
	catalog.putOrphan(orphanSessionID)

	result := "child finished the review"
	childID := "sess-child"
	db.rows["sub-1"] = store.SessionSubagent{
		ID: "sub-1", WorkspaceID: h.workspaceID, ParentSessionID: orphanSessionID,
		ChildSessionID: &childID, Status: store.SubagentStatusCompleted, Result: &result,
	}
	if err := h.manager.Delete(t.Context(), orphanSessionID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	ledger.mu.Lock()
	rows := append([]store.EventSummary(nil), ledger.rows...)
	ledger.mu.Unlock()
	var exported []store.EventSummary
	for _, row := range rows {
		if row.Type == events.SessionSubagentsExported {
			exported = append(exported, row)
		}
	}
	if len(exported) != 1 {
		t.Fatalf("exported ledger rows = %d, want 1", len(exported))
	}
	if exported[0].SessionID != orphanSessionID {
		t.Fatalf("exported session = %q, want sess-orphan", exported[0].SessionID)
	}
	if !strings.Contains(string(exported[0].Content), result) {
		t.Fatalf("exported content lost the subagent result: %s", exported[0].Content)
	}
}

func TestRecoverPendingStopsSkipsMissingSessionDirectory(t *testing.T) {
	t.Parallel()

	catalog := newOrphanSweepCatalog()
	h := newHarness(t, WithSessionCatalog(catalog))
	catalog.putOrphan(orphanSessionID)
	catalog.markState(orphanSessionID, StateStopping)

	if err := h.manager.RecoverPendingStops(testutil.Context(t)); err != nil {
		t.Fatalf("RecoverPendingStops() error = %v", err)
	}
	if _, ok := h.manager.Get(orphanSessionID); ok {
		t.Fatal("recovery started a session without a directory")
	}
}
