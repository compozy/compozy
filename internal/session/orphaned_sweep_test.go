package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type orphanSweepCatalog struct {
	*recordingSessionCatalog
	unresolved map[string]bool
	instance   map[string]bool
}

type orphanSweepSideCatalog struct {
	*orphanSweepCatalog
	sides     []store.SessionInfo
	sideLists int
}

func (c *orphanSweepSideCatalog) ListSessionSidesForLifecycle(
	context.Context, string, string,
) ([]store.SessionInfo, error) {
	return append([]store.SessionInfo(nil), c.sides...), nil
}

func (c *orphanSweepSideCatalog) ListSessionSides(
	context.Context, string, string, bool,
) ([]store.SessionInfo, error) {
	c.sideLists++
	return append([]store.SessionInfo(nil), c.sides...), nil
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

// markStalled retains a stall on the row, as the reconciler does when it marks
// a session whose directory is gone.
func (c *orphanSweepCatalog) markStalled(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.sessions[id]
	row.Liveness = &store.SessionLivenessMeta{StallState: store.SessionStallStateDetected}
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

func TestCatalogStatusPropagatesCatalogReadFailure(t *testing.T) {
	// Invariant: a catalog read failure is not a missing session, so the detail
	// route must not answer 404 for a row the catalog could not be read for.
	// Owner: AC-2; canonical suite: orphaned session sweep.
	t.Run("Should report the catalog failure instead of a missing session", func(t *testing.T) {
		t.Parallel()

		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)
		failure := errors.New("catalog read unavailable")
		catalog.listErr = failure

		_, err := h.manager.CatalogStatus(t.Context(), orphanSessionID)
		if !errors.Is(err, failure) {
			t.Fatalf("CatalogStatus() error = %v, want the catalog failure", err)
		}
		if errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("CatalogStatus() error = %v, want no missing-session result", err)
		}
	})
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

// Invariant: automatic orphan cleanup preserves the parent catalog row when healthy side
// sessions still need it as their discovery route. Owner: orphaned session sweep; canonical
// suite: orphaned_sweep_test.go.
func TestSweepOrphanedSessionPreservesHealthySideFamily(t *testing.T) {
	t.Parallel()

	t.Run("Should retain the missing parent while healthy side sessions reference it", func(t *testing.T) {
		t.Parallel()

		base := newOrphanSweepCatalog()
		catalog := &orphanSweepSideCatalog{orphanSweepCatalog: base}
		h := newHarness(t, WithSessionCatalog(catalog))
		parentID := "sess-orphan-parent"
		sideID := "sess-healthy-side"
		catalog.putOrphan(parentID)
		catalog.sides = []store.SessionInfo{{
			ID: sideID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			AgentName: "coder", SessionType: string(SessionTypeUser), State: string(StateActive),
			Lineage: &store.SessionLineage{
				ParentSessionID: parentID, RootSessionID: parentID, Kind: store.LineageKindSide,
			},
		}}
		catalog.mu.Lock()
		catalog.sessions[sideID] = catalog.sides[0]
		catalog.mu.Unlock()
		sideDir := filepath.Join(h.homePaths.SessionsDir, sideID)
		if err := os.MkdirAll(sideDir, 0o700); err != nil {
			t.Fatalf("create healthy side directory error = %v", err)
		}

		result, err := h.manager.SweepOrphanedSessions(t.Context())
		if err != nil {
			t.Fatalf("SweepOrphanedSessions() error = %v", err)
		}
		if len(result.Removed) != 0 || len(result.RetainedSideChats) != 1 ||
			result.RetainedSideChats[0] != parentID {
			t.Fatalf("sweep result = %+v, want parent retained for its side chats", result)
		}
		if !catalog.has(parentID) || !catalog.has(sideID) {
			t.Fatalf("catalog parent=%t side=%t, want both retained",
				catalog.has(parentID), catalog.has(sideID))
		}
		if _, err := os.Stat(sideDir); err != nil {
			t.Fatalf("healthy side directory stat error = %v", err)
		}
		retained, err := h.manager.RetainedOrphanedSessions(t.Context())
		if err != nil {
			t.Fatalf("RetainedOrphanedSessions() error = %v", err)
		}
		if len(retained) != 1 || retained[0].ID != parentID || retained[0].Reason != "side_chats" {
			t.Fatalf("retained orphan summaries = %+v, want side_chats for %q", retained, parentID)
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
	if exported[0].SessionID != "" {
		t.Fatalf("exported session = %q, want a durable workspace-scoped event", exported[0].SessionID)
	}
	if !strings.Contains(string(exported[0].Content), `"session_id":"sess-orphan"`) {
		t.Fatalf("exported payload lost the deleted parent id: %s", exported[0].Content)
	}
	if !strings.Contains(string(exported[0].Content), result) {
		t.Fatalf("exported content lost the subagent result: %s", exported[0].Content)
	}
}

func TestExportedSubagentResultsSurviveRealSessionTelemetryPurge(t *testing.T) {
	t.Run("Should retain exported results when deleting the owning session", func(t *testing.T) {
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionCatalog(db), WithEventLedger(db))
		registerManagerInputQueueWorkspace(t, db, h)
		ctx := testutil.Context(t)
		service, subagents, _ := newSubagentTestService(t)
		h.manager.SetSubagentService(service)
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: "sess-export-parent", ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			AgentName: "coder", SessionType: string(SessionTypeUser), State: string(StateOrphaned),
			RuntimeStatus: store.SessionRuntimeUnbound,
		}); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}
		childID := "sess-export-child"
		secret := "orphan-export-secret-fixture"
		unregisterSecret := redact.RegisterDynamicSecret(secret)
		t.Cleanup(unregisterSecret)
		result := "preserved child result " + secret
		subagents.rows["sub-export"] = store.SessionSubagent{
			ID: "sub-export", WorkspaceID: h.workspaceID, ParentSessionID: "sess-export-parent",
			ChildSessionID: &childID, Status: store.SubagentStatusCompleted, Result: &result,
		}
		parent := &Info{
			ID: "sess-export-parent", ProfileID: store.DefaultProfileID,
			WorkspaceID: h.workspaceID, AgentName: "coder",
		}
		if err := h.manager.exportSubagentResultsBeforeDelete(ctx, parent); err != nil {
			t.Fatalf("exportSubagentResultsBeforeDelete() error = %v", err)
		}
		for index := range 100 {
			if err := db.WriteEventSummary(ctx, store.EventSummary{
				ID:   fmt.Sprintf("sum-newer-export-%03d", index),
				Type: events.SessionSubagentsExported, AgentName: "coder",
				Outcome: string(events.OutcomeFor(events.SessionSubagentsExported)),
				Summary: "newer unrelated export", Timestamp: time.Now().Add(time.Duration(index+1) * time.Second),
				ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			}); err != nil {
				t.Fatalf("WriteEventSummary(newer %d) error = %v", index, err)
			}
		}
		if err := h.manager.exportSubagentResultsBeforeDelete(ctx, parent); err != nil {
			t.Fatalf("exportSubagentResultsBeforeDelete(retry) error = %v", err)
		}
		if err := db.DeleteSession(ctx, "sess-export-parent"); err != nil {
			t.Fatalf("DeleteSession() error = %v", err)
		}
		rows, err := db.ListEventSummaries(ctx, store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID,
			Type: events.SessionSubagentsExported, Limit: 200,
		})
		if err != nil {
			t.Fatalf("ListEventSummaries() error = %v", err)
		}
		expectedContent, err := json.Marshal(subagentResultsExportPayload{
			SessionID: "sess-export-parent",
			Subagents: []subagentResultExport{{
				ID: "sub-export", ChildSessionID: childID, Status: store.SubagentStatusCompleted,
				Result: result,
			}},
		})
		if err != nil {
			t.Fatalf("json.Marshal(expected export) error = %v", err)
		}
		expectedID := subagentResultsExportID(expectedContent)
		var exported *store.EventSummary
		for index := range rows {
			if rows[index].ID == expectedID {
				exported = &rows[index]
				break
			}
		}
		if exported == nil || exported.SessionID != "" ||
			!strings.Contains(string(exported.Content), "preserved child result") ||
			strings.Contains(string(exported.Content), secret) ||
			!strings.Contains(string(exported.Content), "sess-export-parent") {
			t.Fatalf("exported results after real session telemetry purge = %#v", exported)
		}
	})
}

// subagentParentLockRefs reports how many finalizers hold or await the parent's
// subagent lock, so a test can wait for a delete's lock holder deterministically.
func subagentParentLockRefs(service *subagentService, parent string) int {
	service.mu.Lock()
	defer service.mu.Unlock()
	if lock := service.parents[parent]; lock != nil {
		return lock.refs
	}
	return 0
}

// subagentParentLockHeld reports whether the parent's subagent lock is held.
func subagentParentLockHeld(service *subagentService, parent string) bool {
	service.mu.Lock()
	lock := service.parents[parent]
	service.mu.Unlock()
	if lock == nil {
		return false
	}
	select {
	case <-lock.token:
		lock.token <- struct{}{}
		return false
	default:
		return true
	}
}

// gatedSubagentStore snapshots the parent's rows and then pauses before the
// catalog cascade, so a child finalizer can be driven into the window between
// the export snapshot and the delete.
type gatedSubagentStore struct {
	*memorySubagents
	entered   chan struct{}
	release   chan struct{}
	childSeen chan struct{}
	childID   string
	childOnce sync.Once
	mu        sync.Mutex
	// snapshot and cascade delimit the window a committed result must never
	// enter: exporting before the delete, cascading with it.
	snapshot bool
	cascade  bool
	violated bool
	exported int
}

func newGatedSubagentStore(db *memorySubagents) *gatedSubagentStore {
	return &gatedSubagentStore{
		memorySubagents: db,
		entered:         make(chan struct{}),
		release:         make(chan struct{}),
		childSeen:       make(chan struct{}),
	}
}

func (g *gatedSubagentStore) GetSubagentByChild(
	ctx context.Context, child string,
) (store.SessionSubagent, error) {
	if child == g.childID {
		g.childOnce.Do(func() { close(g.childSeen) })
	}
	return g.memorySubagents.GetSubagentByChild(ctx, child)
}

func (g *gatedSubagentStore) ListSubagents(
	ctx context.Context, q store.SubagentListQuery,
) (store.SubagentPage, error) {
	page, err := g.memorySubagents.ListSubagents(ctx, q)
	if err != nil || q.ParentSessionID == "" {
		return page, err
	}
	g.mu.Lock()
	first := !g.snapshot
	g.snapshot = true
	g.exported = len(subagentResultExports(page.Items))
	g.mu.Unlock()
	if !first {
		return page, nil
	}
	close(g.entered)
	select {
	case <-g.release:
		return page, nil
	case <-ctx.Done():
		return store.SubagentPage{}, ctx.Err()
	}
}

func (g *gatedSubagentStore) FinalizeSubagent(
	ctx context.Context, in store.SubagentFinalize,
) (store.SessionSubagent, bool, error) {
	g.mu.Lock()
	if g.snapshot && !g.cascade {
		g.violated = true
	}
	g.mu.Unlock()
	return g.memorySubagents.FinalizeSubagent(ctx, in)
}

func (g *gatedSubagentStore) markCascade() {
	g.mu.Lock()
	g.cascade = true
	g.mu.Unlock()
}

func (g *gatedSubagentStore) snapshotViolated() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.violated
}

func (g *gatedSubagentStore) snapshotExported() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.exported
}

// lockAssertingSubagentStore records whether the delete held the parent
// finalization lock while it snapshotted subagent results.
type lockAssertingSubagentStore struct {
	*memorySubagents
	service  *subagentService
	parent   string
	observed bool
	held     bool
}

func (s *lockAssertingSubagentStore) ListSubagents(
	ctx context.Context, q store.SubagentListQuery,
) (store.SubagentPage, error) {
	if q.ParentSessionID == s.parent && !s.observed {
		s.observed = true
		s.held = subagentParentLockHeld(s.service, s.parent)
	}
	return s.memorySubagents.ListSubagents(ctx, q)
}

func TestOrphanedDeleteSerializesConcurrentSubagentFinalization(t *testing.T) {
	// Invariant: a child result committed while its orphaned parent is deleted is
	// either exported or refused, never erased silently by the catalog cascade.
	// Owner: AC-8 and SPEC section 5; canonical suite: orphaned session sweep.
	t.Run("Should block a child finalizer until the parent cascade commits", func(t *testing.T) {
		t.Parallel()

		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		service, db, runtime := newSubagentTestService(t)
		h.manager.SetSubagentService(service)
		catalog.putOrphan(orphanSessionID)

		gate := newGatedSubagentStore(db)
		service.store = gate
		childID := "sess-child-race"
		gate.childID = childID
		db.mu.Lock()
		db.rows["sub-race"] = store.SessionSubagent{
			ID: "sub-race", WorkspaceID: h.workspaceID, ParentSessionID: orphanSessionID,
			ChildSessionID: &childID, Status: store.SubagentStatusRunning,
			Origin: store.SubagentOriginDelegated,
		}
		db.mu.Unlock()
		runtime.mu.Lock()
		runtime.snapshots[childID] = subagentSnapshot{
			Info: &Info{
				ID: childID, WorkspaceID: h.workspaceID, State: StateStopped,
				StopReason: store.StopCompleted,
			},
		}
		runtime.results[childID] = "late review verdict"
		runtime.mu.Unlock()

		catalog.deleteHook = func(context.Context, string) error {
			gate.markCascade()
			// ON DELETE CASCADE removes the parent's subagent rows in the real store.
			db.mu.Lock()
			for subID, row := range db.rows {
				if row.ParentSessionID == orphanSessionID {
					delete(db.rows, subID)
				}
			}
			db.mu.Unlock()
			return nil
		}

		deleted := make(chan error, 1)
		go func() { deleted <- h.manager.Delete(t.Context(), orphanSessionID) }()
		select {
		case <-gate.entered:
		case <-testutil.Context(t).Done():
			t.Fatal("delete never reached the subagent export snapshot")
		}
		if gate.snapshotExported() != 0 {
			t.Fatalf("export snapshot rows = %d, want none before the child settles", gate.snapshotExported())
		}

		finalized := make(chan error, 1)
		go func() { finalized <- service.OnChildSettled(t.Context(), childID) }()
		select {
		case <-gate.childSeen:
		case <-testutil.Context(t).Done():
			t.Fatal("child finalizer never read its roster row")
		}
		waitForCondition(t, "child finalizer waiting on the parent finalization lock", func() bool {
			return subagentParentLockRefs(service, orphanSessionID) > 1
		})
		if gate.snapshotViolated() {
			t.Fatal("child result committed between the export snapshot and the catalog cascade")
		}

		close(gate.release)
		if err := <-deleted; err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if err := <-finalized; !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("OnChildSettled() error = %v, want the cascaded row to be gone", err)
		}
		if gate.snapshotViolated() {
			t.Fatal("child result committed between the export snapshot and the catalog cascade")
		}
	})
}

func TestDeletePreparedSessionHoldsSubagentLockAcrossExport(t *testing.T) {
	// Invariant: the live-history delete path also keeps the parent finalization
	// lock across its subagent export. Owner: AC-8; canonical suite: deletion.
	t.Run("Should export subagent results while holding the parent finalization lock", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		created := createSession(t, h)
		if err := h.manager.Stop(t.Context(), created.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		info, _, err := h.manager.prepareSessionDelete(t.Context(), created.ID)
		if err != nil {
			t.Fatalf("prepareSessionDelete() error = %v", err)
		}
		service, db, _ := newSubagentTestService(t)
		h.manager.SetSubagentService(service)
		observer := &lockAssertingSubagentStore{memorySubagents: db, service: service, parent: created.ID}
		service.store = observer

		if err := h.manager.deletePreparedSession(
			t.Context(), created.ID, info, sessionDeleteOptions{},
		); err != nil {
			t.Fatalf("deletePreparedSession() error = %v", err)
		}
		if !observer.observed {
			t.Fatal("live-history delete never exported subagent results")
		}
		if !observer.held {
			t.Fatal("live-history delete exported subagent results without the parent finalization lock")
		}
	})
}

func TestDeleteReturnsWhenSubagentFinalizationLockIsCanceled(t *testing.T) {
	// Invariant: a delete that waits for the parent finalization lock honors the
	// caller's cancellation instead of blocking until the holder is done.
	// Owner: deletion stability; canonical suite: orphaned session sweep.
	t.Run("Should abort the delete without exporting when the lock wait is canceled", func(t *testing.T) {
		t.Parallel()

		catalog := newOrphanSweepCatalog()
		ledger := &recordingEventLedger{}
		h := newHarness(t, WithSessionCatalog(catalog), WithEventLedger(ledger))
		service, db, _ := newSubagentTestService(t)
		h.manager.SetSubagentService(service)
		catalog.putOrphan(orphanSessionID)

		// A completed result the export would write, so a canceled delete that
		// exported anyway would leave an audit row behind.
		result := "child finished the review"
		childID := "sess-child-canceled"
		db.mu.Lock()
		db.rows["sub-canceled"] = store.SessionSubagent{
			ID: "sub-canceled", WorkspaceID: h.workspaceID, ParentSessionID: orphanSessionID,
			ChildSessionID: &childID, Status: store.SubagentStatusCompleted, Result: &result,
		}
		db.mu.Unlock()

		held := service.lock(orphanSessionID)
		t.Cleanup(held)

		ctx, cancel := context.WithCancel(t.Context())
		// The delete holds the conversation lock first, so cancel only after it
		// is held: the parent finalization lock is the wait under test.
		canceled := make(chan error, 1)
		go func() { canceled <- h.manager.Delete(ctx, orphanSessionID) }()
		waitForCondition(t, "delete waiting on the parent finalization lock", func() bool {
			return subagentParentLockRefs(service, orphanSessionID) > 1
		})
		cancel()

		select {
		case err := <-canceled:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Delete() error = %v, want the cancellation", err)
			}
		case <-testutil.Context(t).Done():
			t.Fatal("Delete() did not return after the parent finalization lock wait was canceled")
		}
		if !catalog.has(orphanSessionID) {
			t.Fatal("Delete() removed the catalog row after the lock wait was canceled")
		}
		for _, row := range ledger.fallbackRows() {
			if row.Type == events.SessionSubagentsExported {
				t.Fatalf("audit row = %+v, want no export after the cancellation", row)
			}
		}
	})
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

func TestGetSessionHealthReadsOrphanedCatalogRow(t *testing.T) {
	// Invariant: a residual catalog row keeps a readable health row, so the
	// session detail can show it instead of answering 404. Owner: AC-2;
	// canonical suite: orphaned session sweep.
	t.Run("Should derive health from the catalog row when the directory is gone", func(t *testing.T) {
		t.Parallel()

		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)

		health, err := h.manager.GetSessionHealth(t.Context(), orphanSessionID)
		if err != nil {
			t.Fatalf("GetSessionHealth() error = %v, want the orphaned row to stay readable", err)
		}
		if health.SessionID != orphanSessionID {
			t.Fatalf("health.SessionID = %q, want %q", health.SessionID, orphanSessionID)
		}
		if health.WorkspaceID != h.workspaceID {
			t.Fatalf("health.WorkspaceID = %q, want %q", health.WorkspaceID, h.workspaceID)
		}
		if health.State != heartbeat.SessionHealthStateDetached {
			t.Fatalf("health.State = %q, want %q", health.State, heartbeat.SessionHealthStateDetached)
		}
		if health.Health != heartbeat.SessionHealthUnknown {
			t.Fatalf("health.Health = %q, want %q", health.Health, heartbeat.SessionHealthUnknown)
		}
		if health.EligibleForWake || health.Attachable || health.ActivePrompt {
			t.Fatalf("health = %#v, want a residual row that can never be woken or attached", health)
		}
	})

	t.Run("Should ignore a retained stall when the directory is gone", func(t *testing.T) {
		t.Parallel()

		// The reconciler keeps the liveness fields of the row it marks, so an
		// orphaned row can carry a stall it detected before its directory was
		// gone. That stall describes a process that no longer runs.
		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		catalog.putOrphan(orphanSessionID)
		catalog.markStalled(orphanSessionID)

		health, err := h.manager.GetSessionHealth(t.Context(), orphanSessionID)
		if err != nil {
			t.Fatalf("GetSessionHealth() error = %v, want the orphaned row to stay readable", err)
		}
		if health.Health != heartbeat.SessionHealthUnknown {
			t.Fatalf("health.Health = %q, want %q", health.Health, heartbeat.SessionHealthUnknown)
		}
		if health.IneligibilityReason != string(heartbeat.SessionHealthReasonUnknown) {
			t.Fatalf("health.IneligibilityReason = %q, want %q", health.IneligibilityReason,
				heartbeat.SessionHealthReasonUnknown)
		}
		if health.EligibleForWake {
			t.Fatalf("health = %#v, want a residual row that can never be woken", health)
		}
	})

	t.Run("Should still report a missing session that no catalog row owns", func(t *testing.T) {
		t.Parallel()

		catalog := newOrphanSweepCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))

		if _, err := h.manager.GetSessionHealth(t.Context(), "sess-unknown"); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("GetSessionHealth() error = %v, want ErrSessionNotFound", err)
		}
	})
}
