package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	automation "github.com/compozy/compozy/internal/automation/model"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/testutil"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

func nilGlobalContext() context.Context {
	return nil
}

func TestGlobalDBPathAndCloseVariants(t *testing.T) {
	t.Parallel()

	var nilDB *GlobalDB
	if got := nilDB.Path(); got != "" {
		t.Fatalf("nil Path() = %q, want empty", got)
	}
	if err := nilDB.Close(testutil.Context(t)); err != nil {
		t.Fatalf("nil Close() error = %v", err)
	}

	globalDB := openTestGlobalDB(t)
	if got, want := globalDB.Path(), globalDB.path; got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
	if err := globalDB.Close(nilGlobalContext()); err == nil {
		t.Fatal("Close(nil ctx) error = nil, want non-nil")
	}
}

func TestGlobalDBTransactionCleanupHelpers(t *testing.T) {
	t.Parallel()

	ctx := testutil.Context(t)
	db, err := store.OpenSQLiteDatabase(ctx, filepath.Join(t.TempDir(), "cleanup.db"), nil)
	if err != nil {
		t.Fatalf("OpenSQLiteDatabase() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("db.Close() error = %v", closeErr)
		}
	})

	if err := rollbackTx(nil, "nil"); err != nil {
		t.Fatalf("rollbackTx(nil) error = %v", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx() error = %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	if err := rollbackTx(tx, "committed"); err != nil {
		t.Fatalf("rollbackTx(committed) error = %v", err)
	}

	if err := restoreForeignKeys(ctx, nil); err != nil {
		t.Fatalf("restoreForeignKeys(nil) error = %v", err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("Conn() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("conn.Close() error = %v", closeErr)
		}
	})
	if err := restoreForeignKeys(ctx, conn); err != nil {
		t.Fatalf("restoreForeignKeys(conn) error = %v", err)
	}

	primaryErr := errors.New("primary")
	cleanupErr := errors.New("cleanup")
	joinCleanupError(nil, cleanupErr)
	var target error
	joinCleanupError(&target, nil)
	if target != nil {
		t.Fatalf("joinCleanupError(nil cleanup) = %v, want nil", target)
	}
	joinCleanupError(&target, cleanupErr)
	if !errors.Is(target, cleanupErr) {
		t.Fatalf("joinCleanupError(cleanup only) = %v, want cleanup", target)
	}
	target = primaryErr
	joinCleanupError(&target, cleanupErr)
	if !errors.Is(target, primaryErr) || !errors.Is(target, cleanupErr) {
		t.Fatalf("joinCleanupError(joined) = %v, want primary and cleanup", target)
	}
}

func TestGlobalDBGuardClauses(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	if err := globalDB.RegisterSession(
		nilGlobalContext(),
		new(SessionInfo{ProfileID: store.DefaultProfileID}),
	); err == nil {
		t.Fatal("RegisterSession(nil ctx) error = nil, want non-nil")
	}
	if _, err := globalDB.ListSessions(nilGlobalContext(), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	}); err == nil {
		t.Fatal("ListSessions(nil ctx) error = nil, want non-nil")
	}
	if err := globalDB.WriteEventSummary(nilGlobalContext(), EventSummary{}); err == nil {
		t.Fatal("WriteEventSummary(nil ctx) error = nil, want non-nil")
	}
	if _, err := globalDB.ListEventSummaries(
		nilGlobalContext(),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
	); err == nil {
		t.Fatal("ListEventSummaries(nil ctx) error = nil, want non-nil")
	}
	if err := globalDB.UpdateTokenStats(nilGlobalContext(), TokenStatsUpdate{}); err == nil {
		t.Fatal("UpdateTokenStats(nil ctx) error = nil, want non-nil")
	}
	if _, err := globalDB.ListTokenStats(nilGlobalContext(), TokenStatsQuery{}); err == nil {
		t.Fatal("ListTokenStats(nil ctx) error = nil, want non-nil")
	}
	if err := globalDB.WritePermissionLog(nilGlobalContext(), PermissionLogEntry{}); err == nil {
		t.Fatal("WritePermissionLog(nil ctx) error = nil, want non-nil")
	}
	if _, err := globalDB.ListPermissionLog(nilGlobalContext(), PermissionLogQuery{}); err == nil {
		t.Fatal("ListPermissionLog(nil ctx) error = nil, want non-nil")
	}
}

func TestGlobalDBWorkspaceAndAutomationGuardClauses(t *testing.T) {
	t.Parallel()

	assertErr := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s error = nil, want non-nil", name)
		}
	}

	globalDB := openTestGlobalDB(t)
	assertErr("InsertWorkspace(nil ctx)", globalDB.InsertWorkspace(nilGlobalContext(), compozyworkspace.Workspace{}))
	assertErr("UpdateWorkspace(nil ctx)", globalDB.UpdateWorkspace(nilGlobalContext(), compozyworkspace.Workspace{}))
	assertErr("DeleteWorkspace(nil ctx)", globalDB.DeleteWorkspace(nilGlobalContext(), "ws-1"))
	_, err := globalDB.GetWorkspace(nilGlobalContext(), "ws-1")
	assertErr("GetWorkspace(nil ctx)", err)
	_, err = globalDB.ListWorkspaces(nilGlobalContext())
	assertErr("ListWorkspaces(nil ctx)", err)
	_, err = globalDB.CreateJob(nilGlobalContext(), Job{})
	assertErr("CreateJob(nil ctx)", err)
	_, err = globalDB.CreateTrigger(nilGlobalContext(), Trigger{})
	assertErr("CreateTrigger(nil ctx)", err)
	_, err = globalDB.CreateRun(nilGlobalContext(), Run{ProfileID: store.DefaultProfileID})
	assertErr("CreateRun(nil ctx)", err)
	_, err = globalDB.ReserveRun(nilGlobalContext(), automation.RunReservation{})
	assertErr("ReserveRun(nil ctx)", err)
	_, err = globalDB.CountRuns(nilGlobalContext(), RunQuery{ReadScope: automationAllProfiles})
	assertErr("CountRuns(nil ctx)", err)
}

func TestGlobalDBDefaultsAndFilteredListings(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	base := time.Date(2026, 4, 4, 13, 0, 0, 0, time.UTC)
	callCount := 0
	globalDB.now = func() time.Time {
		callCount++
		return base.Add(time.Duration(callCount) * time.Minute)
	}

	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"filtered-workspace",
		filepath.Join(t.TempDir(), "filtered-workspace"),
	)
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-defaults",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
	})); err != nil {
		t.Fatalf("RegisterSession(defaults) error = %v", err)
	}
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-reviewer",
		AgentName:     "reviewer",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     base.Add(-time.Hour),
		UpdatedAt:     base.Add(-time.Hour),
	})); err != nil {
		t.Fatalf("RegisterSession(reviewer) error = %v", err)
	}

	sessions, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		AgentName: "coder",
		Limit:     1,
	})
	if err != nil {
		t.Fatalf("ListSessions(filtered) error = %v", err)
	}
	if got, want := len(sessions), 1; got != want {
		t.Fatalf("len(sessions) = %d, want %d", got, want)
	}
	if got, want := sessions[0].SessionType, defaultSessionType; got != want {
		t.Fatalf("sessions[0].SessionType = %q, want %q", got, want)
	}

	if err := globalDB.WriteEventSummary(testutil.Context(t), EventSummary{
		ProfileID: store.DefaultProfileID,
		SessionID: "sess-defaults",
		Type:      "agent_message",
		AgentName: "coder",
	}); err != nil {
		t.Fatalf("WriteEventSummary(default timestamp) error = %v", err)
	}
	if err := globalDB.WriteEventSummary(testutil.Context(t), EventSummary{
		ProfileID: store.DefaultProfileID,
		SessionID: "sess-reviewer",
		Type:      "tool_call",
		AgentName: "reviewer",
		Timestamp: base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("WriteEventSummary(explicit timestamp) error = %v", err)
	}

	summaries, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			AgentName: "coder",
			Type:      "agent_message",
			Since:     base,
			Limit:     1,
		},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(filtered) error = %v", err)
	}
	if got, want := len(summaries), 1; got != want {
		t.Fatalf("len(summaries) = %d, want %d", got, want)
	}
	if got, want := summaries[0].AgentName, "coder"; got != want {
		t.Fatalf("summaries[0].AgentName = %q, want %q", got, want)
	}

	if err := globalDB.UpdateTokenStats(testutil.Context(t), TokenStatsUpdate{
		SessionID:  "sess-defaults",
		AgentName:  "coder",
		CostStatus: "unknown",
		CostSource: "none",
	}); err != nil {
		t.Fatalf("UpdateTokenStats(default turns) error = %v", err)
	}
	stats, err := globalDB.ListTokenStats(testutil.Context(t), TokenStatsQuery{
		SessionID: "sess-defaults",
		AgentName: "coder",
		Limit:     1,
	})
	if err != nil {
		t.Fatalf("ListTokenStats(filtered) error = %v", err)
	}
	if got, want := len(stats), 1; got != want {
		t.Fatalf("len(stats) = %d, want %d", got, want)
	}
	if got, want := stats[0].TurnCount, int64(1); got != want {
		t.Fatalf("stats[0].TurnCount = %d, want %d", got, want)
	}

	if err := globalDB.WritePermissionLog(testutil.Context(t), PermissionLogEntry{
		SessionID:  "sess-defaults",
		AgentName:  "coder",
		Action:     "bash",
		Resource:   "/tmp/a",
		Decision:   "allow",
		PolicyUsed: "approve-reads",
	}); err != nil {
		t.Fatalf("WritePermissionLog(default timestamp) error = %v", err)
	}
	if err := globalDB.WritePermissionLog(testutil.Context(t), PermissionLogEntry{
		SessionID:  "sess-reviewer",
		AgentName:  "reviewer",
		Action:     "bash",
		Resource:   "/tmp/b",
		Decision:   "deny",
		PolicyUsed: "permissions",
		Timestamp:  base.Add(-time.Hour),
	}); err != nil {
		t.Fatalf("WritePermissionLog(explicit timestamp) error = %v", err)
	}

	entries, err := globalDB.ListPermissionLog(testutil.Context(t), PermissionLogQuery{
		AgentName: "coder",
		Decision:  "allow",
		Since:     base,
		Limit:     1,
	})
	if err != nil {
		t.Fatalf("ListPermissionLog(filtered) error = %v", err)
	}
	if got, want := len(entries), 1; got != want {
		t.Fatalf("len(entries) = %d, want %d", got, want)
	}
	if got, want := entries[0].Decision, "allow"; got != want {
		t.Fatalf("entries[0].Decision = %q, want %q", got, want)
	}
}

func TestListEventSummariesPreservesHarnessFiltersAndRecentOrdering(t *testing.T) {
	t.Parallel()

	globalDB := openTestGlobalDB(t)
	base := time.Date(2026, 4, 18, 13, 0, 0, 0, time.UTC)

	workspaceID := registerWorkspaceForGlobalTests(
		t,
		globalDB,
		"harness-observe-workspace",
		filepath.Join(t.TempDir(), "harness-observe-workspace"),
	)
	if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            "sess-harness",
		AgentName:     "coder",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		State:         "active",
		CreatedAt:     base,
		UpdatedAt:     base,
	})); err != nil {
		t.Fatalf("RegisterSession() error = %v", err)
	}

	summaries := []EventSummary{
		{
			ProfileID: store.DefaultProfileID,
			SessionID: "sess-harness",
			Type:      "harness.context_resolved",
			AgentName: "coder",
			Summary:   "surface=startup sections=memory|skills|tools",
			Timestamp: base,
		},
		{
			ProfileID: store.DefaultProfileID,
			SessionID: "sess-harness",
			Type:      "harness.section_selected",
			AgentName: "coder",
			Summary:   "selected=memory|skills|tools count=3",
			Timestamp: base.Add(time.Second),
		},
		{
			ProfileID: store.DefaultProfileID,
			SessionID: "sess-harness",
			Type:      "harness.augmenter_applied",
			AgentName: "coder",
			Summary:   "augmenter=durable_memory outcome=blank",
			Timestamp: base.Add(2 * time.Second),
		},
	}
	// The checkpointer can analyze the table after any commit. Publish the
	// fixture together so a one-row estimate cannot select the general index.
	if err := globalDB.WriteEventSummaries(testutil.Context(t), summaries); err != nil {
		t.Fatalf("WriteEventSummaries() error = %v", err)
	}

	filtered, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			SessionID: "sess-harness",
			Type:      "harness.context_resolved",
		},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(filtered) error = %v", err)
	}
	if got, want := len(filtered), 1; got != want {
		t.Fatalf("len(filtered) = %d, want %d", got, want)
	}
	if got, want := filtered[0].Summary, summaries[0].Summary; got != want {
		t.Fatalf("filtered[0].Summary = %q, want %q", got, want)
	}

	recent, err := globalDB.ListEventSummaries(
		testutil.Context(t),
		EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
			SessionID: "sess-harness",
			Limit:     2,
		},
	)
	if err != nil {
		t.Fatalf("ListEventSummaries(recent) error = %v", err)
	}
	if got, want := len(recent), 2; got != want {
		t.Fatalf("len(recent) = %d, want %d", got, want)
	}
	if got, want := recent[0].Type, "harness.section_selected"; got != want {
		t.Fatalf("recent[0].Type = %q, want %q", got, want)
	}
	if got, want := recent[1].Type, "harness.augmenter_applied"; got != want {
		t.Fatalf("recent[1].Type = %q, want %q", got, want)
	}
	if !recent[0].Timestamp.Before(recent[1].Timestamp) {
		t.Fatalf("recent timestamps = [%v %v], want ascending recent order", recent[0].Timestamp, recent[1].Timestamp)
	}

	foreignProfileID := "eeeeeeeeeeeeeeeeeeeeeeeeee"
	if _, err := globalDB.DB().ExecContext(testutil.Context(t), `
		INSERT INTO profiles (id, name, color, icon, state, created_at)
		VALUES (?, 'events-foreign', '#5FBF85', 'circle', 'active', ?)`,
		foreignProfileID,
		store.FormatTimestamp(base),
	); err != nil {
		t.Fatalf("insert foreign profile error = %v", err)
	}
	if err := globalDB.WriteEventSummary(testutil.Context(t), EventSummary{
		ProfileID: foreignProfileID,
		ID:        "sum-foreign-profile",
		Type:      "settings.changed",
		Timestamp: base.Add(3 * time.Second),
	}); err != nil {
		t.Fatalf("WriteEventSummary(foreign profile) error = %v", err)
	}
	scoped, err := globalDB.ListEventSummaries(testutil.Context(t), EventSummaryQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
	})
	if err != nil {
		t.Fatalf("ListEventSummaries(scoped) error = %v", err)
	}
	for _, summary := range scoped {
		if summary.ProfileID == foreignProfileID {
			t.Fatalf("ListEventSummaries(scoped) leaked foreign event: %+v", summary)
		}
	}
	aggregate, err := globalDB.ListEventSummaries(testutil.Context(t), EventSummaryQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		Type:      "settings.changed",
	})
	if err != nil {
		t.Fatalf("ListEventSummaries(aggregate) error = %v", err)
	}
	if len(aggregate) != 1 || aggregate[0].ProfileName != "events-foreign" ||
		aggregate[0].ProfileColor != "#5FBF85" {
		t.Fatalf("ListEventSummaries(aggregate) = %+v, want owner-labeled foreign event", aggregate)
	}

	// Invariant: recent profile/error scans satisfy timestamp and sequence ordering
	// without sorting retained history or scanning unrelated outcomes.
	// Owner: telemetry indexes. Canonical suite: recent Observe reads above.
	for _, tc := range []struct {
		name  string
		where string
		index string
		args  []any
	}{
		{
			name: "profile", where: "profile_id = ?", index: "idx_summaries_profile_timestamp",
			args: []any{store.DefaultProfileID},
		},
		{
			name: "errors", where: "outcome IN ('failure', 'warning')", index: "idx_summaries_failures_timestamp",
		},
	} {
		t.Run("Should read recent "+tc.name+" through an ordered index", func(t *testing.T) {
			plan := explainQueryPlan(t, globalDB.telemetry.DB(),
				"SELECT seq, id FROM event_summaries WHERE "+tc.where+" ORDER BY timestamp DESC, seq DESC LIMIT 100",
				tc.args...)
			if !strings.Contains(plan, tc.index) || strings.Contains(plan, "TEMP B-TREE") {
				t.Fatalf("recent %s plan = %s, want ordered filtered scan", tc.name, plan)
			}
		})
	}
}

// Invariant: each ledger read is one bounded page of the newest arrivals, and its cursor reaches
// every other matching row once. Owner: ObserveRepo. Canonical suite: the ledger reads above.
func TestListEventSummariesReadsBoundedPages(t *testing.T) {
	t.Parallel()

	base := time.Date(2026, 4, 18, 13, 0, 0, 0, time.UTC)
	allProfiles := store.ReadScope{AllProfiles: true}
	eventIDs := func(events []EventSummary) string {
		ids := make([]string, 0, len(events))
		for _, event := range events {
			ids = append(ids, event.ID)
		}
		return strings.Join(ids, " ")
	}
	// The fourth arrival is late: its event time is before the second one.
	seedLedger := func(t *testing.T) (*GlobalDB, string) {
		t.Helper()
		globalDB := openTestGlobalDB(t)
		root := t.TempDir()
		first := registerWorkspaceForGlobalTests(t, globalDB, "pages-first", filepath.Join(root, "first"))
		second := registerWorkspaceForGlobalTests(t, globalDB, "pages-second", filepath.Join(root, "second"))
		summaries := make([]EventSummary, 0, 7)
		for _, row := range []struct {
			id, eventType, workspaceID, outcome string
			minute                              int
		}{
			{id: "a", eventType: "settings.changed", workspaceID: first, minute: 0},
			{id: "b", eventType: "hook.dispatch.start", workspaceID: second, minute: 10},
			{id: "c", eventType: "hook.dispatch.complete", workspaceID: first, outcome: "failure", minute: 20},
			{id: "late", eventType: "settings.changed", workspaceID: first, minute: 5},
			{id: "d", eventType: "hook.dispatch.start", minute: 30},
			{id: "e", eventType: "hook.dispatch.complete", workspaceID: first, outcome: "success", minute: 40},
			{id: "f", eventType: "settings.changed", workspaceID: second, outcome: "warning", minute: 50},
		} {
			summaries = append(summaries, EventSummary{
				ID: row.id, ProfileID: store.DefaultProfileID, WorkspaceID: row.workspaceID,
				Type: row.eventType, Outcome: row.outcome,
				Timestamp: base.Add(time.Duration(row.minute) * time.Minute),
			})
		}
		if err := globalDB.WriteEventSummaries(testutil.Context(t), summaries); err != nil {
			t.Fatalf("WriteEventSummaries() error = %v", err)
		}
		return globalDB, first
	}

	t.Run("Should reach each row once in both directions", func(t *testing.T) {
		t.Parallel()
		globalDB, _ := seedLedger(t)
		ctx := testutil.Context(t)

		var pages []string
		query := EventSummaryQuery{ReadScope: allProfiles, Limit: 3}
		for {
			page, err := store.ReadEventSummaryPage(ctx, query, globalDB.ListEventSummaries)
			if err != nil {
				t.Fatalf("ReadEventSummaryPage(%d) error = %v", query.BeforeSequence, err)
			}
			pages = append(pages, eventIDs(page.Events))
			if !page.Truncated {
				break
			}
			query.BeforeSequence = page.NextBeforeSequence
		}
		if got, want := strings.Join(pages, " | "), "d e f | late b c | a"; got != want {
			t.Fatalf("pages to older rows = %q, want %q", got, want)
		}

		pages = nil
		query = EventSummaryQuery{ReadScope: allProfiles, Limit: 3, Forward: true}
		for {
			page, err := store.ReadEventSummaryPage(ctx, query, globalDB.ListEventSummaries)
			if err != nil {
				t.Fatalf("ReadEventSummaryPage(%d) error = %v", query.AfterSequence, err)
			}
			pages = append(pages, eventIDs(page.Events))
			if !page.Truncated {
				break
			}
			query.AfterSequence = page.NextAfterSequence
		}
		if got, want := strings.Join(pages, " | "), "a b c | late d e | f"; got != want {
			t.Fatalf("pages to newer rows = %q, want %q", got, want)
		}
	})

	t.Run("Should return the newest matches of each filter", func(t *testing.T) {
		t.Parallel()
		globalDB, workspaceID := seedLedger(t)
		ownProfile := store.ReadScope{ProfileID: store.DefaultProfileID}
		for _, tc := range []struct {
			name  string
			query EventSummaryQuery
			want  string
		}{
			{name: "profile", query: EventSummaryQuery{ReadScope: ownProfile, Limit: 2}, want: "e f"},
			{
				name:  "workspace",
				query: EventSummaryQuery{ReadScope: ownProfile, WorkspaceID: workspaceID, Limit: 2}, want: "late e",
			},
			{
				name:  "user scope",
				query: EventSummaryQuery{ReadScope: ownProfile, WorkspaceID: workspaceaccess.UserSelector}, want: "d",
			},
			{
				name:  "type",
				query: EventSummaryQuery{ReadScope: allProfiles, Type: "settings.changed", Limit: 2}, want: "late f",
			},
			{
				name:  "component with two types",
				query: EventSummaryQuery{ReadScope: allProfiles, Component: "hook", Limit: 3}, want: "c d e",
			},
			{
				name: "component of a workspace",
				query: EventSummaryQuery{
					ReadScope: allProfiles, Component: "hook", WorkspaceID: workspaceID,
				},
				want: "c e",
			},
			{
				name:  "component of another type",
				query: EventSummaryQuery{ReadScope: allProfiles, Component: "hook", Type: "settings.changed"},
			},
			{name: "errors", query: EventSummaryQuery{ReadScope: allProfiles, ErrorOnly: true}, want: "c f"},
			{
				name:  "one outcome",
				query: EventSummaryQuery{ReadScope: allProfiles, Outcome: "failure", ErrorOnly: true}, want: "c",
			},
			{
				name:  "contradicting outcome",
				query: EventSummaryQuery{ReadScope: allProfiles, Outcome: "success", ErrorOnly: true},
			},
			{
				name:  "time window with a late arrival",
				query: EventSummaryQuery{ReadScope: ownProfile, Since: base.Add(10 * time.Minute)}, want: "b c d e f",
			},
			{
				name:  "time window without rows",
				query: EventSummaryQuery{ReadScope: ownProfile, Since: base.Add(time.Hour)},
			},
			{
				name: "arrival order",
				query: EventSummaryQuery{
					ReadScope: allProfiles, SequenceOrder: true, Limit: 5,
				},
				want: "c late d e f",
			},
		} {
			events, err := globalDB.ListEventSummaries(testutil.Context(t), tc.query)
			if err != nil {
				t.Fatalf("%s: ListEventSummaries() error = %v", tc.name, err)
			}
			if got := eventIDs(events); got != tc.want {
				t.Fatalf("%s: events = %q, want %q", tc.name, got, tc.want)
			}
		}
	})

	t.Run("Should look for the start of a time window once for all its pages", func(t *testing.T) {
		t.Parallel()
		globalDB, _ := seedLedger(t)
		ctx := testutil.Context(t)
		floorOf := func(since time.Time) int64 {
			t.Helper()
			floor, found, err := globalDB.eventSummaryFloor(
				ctx,
				EventSummaryQuery{ReadScope: allProfiles, Since: since},
			)
			if err != nil || !found {
				t.Fatalf("eventSummaryFloor(%s) = %d, %t, %v, want a floor", since, floor, found, err)
			}
			return floor
		}
		window := base.Add(10 * time.Minute)
		first := floorOf(window)
		// A row that disappears without a cleanup shows which floor comes from the first page.
		if _, err := globalDB.telemetry.DB().ExecContext(
			ctx, `DELETE FROM event_summaries WHERE seq = ?`, first,
		); err != nil {
			t.Fatalf("delete the first row of the window: %v", err)
		}
		if next := floorOf(window); next != first {
			t.Fatalf("floor of the next page = %d, want %d without another read of the window", next, first)
		}
		if other := floorOf(window.Add(time.Second)); other <= first {
			t.Fatalf("floor of another window = %d, want a sequence above %d", other, first)
		}
	})

	t.Run("Should bound a read with no limit and with a very large one", func(t *testing.T) {
		t.Parallel()
		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		const rows = store.MaxEventSummaryLimit + 5
		summaries := make([]EventSummary, 0, rows)
		for index := range rows {
			summaries = append(summaries, EventSummary{
				ID: fmt.Sprintf("bound-%04d", index), ProfileID: store.DefaultProfileID,
				Type: "settings.changed", Timestamp: base.Add(time.Duration(index) * time.Second),
			})
		}
		if err := globalDB.WriteEventSummaries(ctx, summaries); err != nil {
			t.Fatalf("WriteEventSummaries() error = %v", err)
		}
		for _, tc := range []struct {
			name             string
			limit, wantCount int
		}{
			{name: "no limit", wantCount: store.DefaultEventSummaryLimit},
			{name: "large limit", limit: 1 << 30, wantCount: store.MaxEventSummaryLimit},
		} {
			page, err := store.ReadEventSummaryPage(ctx, EventSummaryQuery{
				ReadScope: allProfiles, Limit: tc.limit,
			}, globalDB.ListEventSummaries)
			if err != nil {
				t.Fatalf("%s: ReadEventSummaryPage() error = %v", tc.name, err)
			}
			if len(page.Events) != tc.wantCount || !page.Truncated ||
				page.Events[len(page.Events)-1].ID != summaries[rows-1].ID ||
				page.NextBeforeSequence != page.Events[0].Sequence {
				t.Fatalf("%s: page has %d events, truncated = %t, next = %d; want the newest %d and a cursor",
					tc.name, len(page.Events), page.Truncated, page.NextBeforeSequence, tc.wantCount)
			}
		}
	})
}

func TestGlobalDBWorkspaceHelperUtilities(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize and validate encoded workspace directories", func(t *testing.T) {
		t.Parallel()

		dirs, err := decodeWorkspaceDirs(`[" /tmp/a ","","/tmp/b"]`)
		if err != nil {
			t.Fatalf("decodeWorkspaceDirs(valid) error = %v", err)
		}
		if !testutil.EqualStringSlices(dirs, []string{"/tmp/a", "/tmp/b"}) {
			t.Fatalf("decodeWorkspaceDirs(valid) = %#v", dirs)
		}
		if _, err := decodeWorkspaceDirs(`{`); err == nil {
			t.Fatal("decodeWorkspaceDirs(invalid) error = nil, want non-nil")
		}
	})
}
func TestUserEventSummarySelection(t *testing.T) {
	t.Parallel()
	t.Run("Should select only User events within the requested profile", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		at := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
		foreign := "eeeeeeeeeeeeeeeeeeeeeeeeee"
		if _, err := db.DB().
			ExecContext(ctx, `INSERT INTO profiles (id,name,color,icon,state,created_at) VALUES (?, 'user-events-foreign','#5FBF85','circle','active',?)`, foreign, store.FormatTimestamp(at)); err != nil {
			t.Fatal(err)
		}
		workspace := registerWorkspaceForGlobalTests(t, db, "event-project", t.TempDir())
		for _, event := range []EventSummary{
			{ID: "user-default", ProfileID: store.DefaultProfileID, Type: "workspace.access_granted", Timestamp: at},
			{ID: "user-foreign", ProfileID: foreign, Type: "workspace.access_granted", Timestamp: at},
			{ID: "project-default", ProfileID: store.DefaultProfileID, WorkspaceID: workspace, Type: "workspace.access_granted", Timestamp: at},
		} {
			if err := db.WriteEventSummary(ctx, event); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.ListEventSummaries(
			ctx,
			EventSummaryQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceaccess.UserSelector,
			},
		)
		if err != nil || len(rows) != 1 || rows[0].ID != "user-default" {
			t.Fatalf("User events = %#v, %v", rows, err)
		}
		rows, err = db.ListEventSummaries(
			ctx,
			EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceaccess.UserSelector},
		)
		if err != nil || len(rows) != 2 {
			t.Fatalf("all-profile User events = %#v, %v", rows, err)
		}
		rows, err = db.ListEventSummaries(
			ctx,
			EventSummaryQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}},
		)
		if err != nil || len(rows) != 2 {
			t.Fatalf("unfiltered events = %#v, %v", rows, err)
		}
	})

	t.Run("Should retain session events of a User-scope session without a workspace", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		at := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
		if err := db.RegisterSession(ctx, new(SessionInfo{
			ID:            "sess-user-events",
			ProfileID:     store.DefaultProfileID,
			Name:          "User",
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			SessionType:   defaultSessionType,
			State:         "active",
			CreatedAt:     at,
			UpdatedAt:     at,
		})); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}
		for _, eventType := range []string{"tool_call", "tool_result", "usage"} {
			if err := db.WriteEventSummary(ctx, EventSummary{
				ID: "user-" + eventType, ProfileID: store.DefaultProfileID, SessionID: "sess-user-events",
				Type: eventType, AgentName: "coder", Timestamp: at,
			}); err != nil {
				t.Fatalf("WriteEventSummary(%s) error = %v", eventType, err)
			}
		}
		rows, err := db.ListEventSummaries(ctx, EventSummaryQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceaccess.UserSelector,
			SessionID:   "sess-user-events",
		})
		if err != nil || len(rows) != 3 {
			t.Fatalf("User session events = %#v, %v; want 3", rows, err)
		}
		err = db.WriteEventSummary(ctx, EventSummary{
			ProfileID: store.DefaultProfileID, SessionID: "sess-unregistered",
			Type: "tool_call", AgentName: "coder", Timestamp: at,
		})
		if err == nil || !strings.Contains(err.Error(), "event summary workspace_id is required") {
			t.Fatalf("unregistered session without workspace error = %v, want workspace_id required", err)
		}
	})
}

// Invariant: core contention cannot stall telemetry; committed lifecycle events
// survive failed delivery and replay once. Owner: global observation store.
func TestGlobalDBTelemetryDelivery(t *testing.T) {
	t.Run("Should close the core database while telemetry waits for its only connection", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		if err := db.SetAppMetadata(ctx, "close.receipt", "saved"); err != nil {
			t.Fatal(err)
		}
		telemetry := db.telemetry.DB()
		held, err := telemetry.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = held.Close() })
		waits := telemetry.Stats().WaitCount
		done := make(chan error, 1)
		go func() { done <- db.Close(ctx) }()
		testutil.Eventually(t, "core close during the telemetry checkpoint", 5*time.Second, func() bool {
			return telemetry.Stats().WaitCount > waits && db.DB().Stats().OpenConnections == 0
		})
		select {
		case err := <-done:
			t.Fatalf("Close returned before telemetry finished: %v", err)
		default:
		}
		if err := held.Close(); err != nil {
			t.Fatal(err)
		}
		if err := testutil.Receive(t, "telemetry close", 5*time.Second, done); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, db.Path())
		value, found, err := reopened.GetAppMetadata(ctx, "close.receipt")
		if err != nil || !found || value != "saved" {
			t.Fatalf("receipt after reopen = %q, found = %t, error = %v", value, found, err)
		}
	})

	t.Run("Should report both checkpoint failures when cancellation interrupts both waits", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		core, telemetry := db.DB(), db.telemetry.DB()
		core.SetMaxOpenConns(1)
		for _, pool := range []*sql.DB{core, telemetry} {
			conn, err := pool.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := conn.Close(); err != nil {
					t.Error(err)
				}
				testutil.Eventually(t, "release of the canceled database", 5*time.Second, func() bool {
					return pool.Stats().OpenConnections == 0
				})
			})
		}
		coreWaits, telemetryWaits := core.Stats().WaitCount, telemetry.Stats().WaitCount
		done := make(chan error, 1)
		go func() { done <- db.Close(ctx) }()
		testutil.Eventually(t, "both checkpoint requests", 5*time.Second, func() bool {
			return core.Stats().WaitCount > coreWaits && telemetry.Stats().WaitCount > telemetryWaits
		})
		cancel()
		err := testutil.Receive(t, "canceled database close", 5*time.Second, done)
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "core database") ||
			!strings.Contains(err.Error(), "telemetry database") {
			t.Fatalf("Close lost a checkpoint error: %v", err)
		}
	})

	t.Run("Should purge the entire deleted side chain even when the owner needs a retry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "parent")
		now := time.Now().UTC()
		register := func(id, role string) {
			t.Helper()
			lineage := store.SessionLineage{
				ParentSessionID: "parent", RootSessionID: "parent", SpawnDepth: 1,
				Kind: store.LineageKindSide, OriginAgentName: "coder",
			}
			kind := userSessionType
			if role != "" {
				kind = "spawned"
				lineage.OriginAgentName = ""
				lineage.ParentSessionID, lineage.SpawnDepth = "owner", 2
				lineage.Kind, lineage.SpawnRole = store.LineageKindSpawn, role
			}
			if err := db.RegisterSession(ctx, new(SessionInfo{
				ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: ws, AgentName: "coder",
				Provider: "claude", RuntimeStatus: store.SessionRuntimeUnbound, SessionType: kind,
				State: globalDBSessionStateStopped, Lineage: &lineage, CreatedAt: now, UpdatedAt: now,
			})); err != nil {
				t.Fatal(err)
			}
		}
		register("previous", "")
		register("owner", "")
		register("delegate", store.SubagentSpawnRole)
		register("helper", "auto-title")
		if _, err := db.DB().ExecContext(ctx,
			"INSERT INTO session_replacements VALUES ('previous','owner')"); err != nil {
			t.Fatal(err)
		}
		chain, err := db.OwnedSideChain(ctx, ws, "owner")
		if err != nil || len(chain.MemberIDs()) != 4 {
			t.Fatalf("side chain = %+v, %v", chain, err)
		}
		for _, id := range append(chain.MemberIDs(), "parent") {
			if err := db.WriteEventSummary(ctx, store.EventSummary{
				ID: "event-" + id, SessionID: id, ProfileID: store.DefaultProfileID, WorkspaceID: ws,
				AgentName: "coder", Type: "agent_message", Summary: "chain text", Timestamp: now,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.telemetry.DB().ExecContext(ctx, `CREATE TRIGGER block_owner BEFORE DELETE ON event_summaries
			WHEN OLD.session_id='owner' BEGIN SELECT RAISE(ABORT, 'owner cleanup interrupted'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteOwnedSideChainTx(ctx, chain, false); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]int{"owner": 1, "parent": 1, "previous": 0, "delegate": 0, "helper": 0} {
			var got int
			err := db.telemetry.DB().QueryRowContext(ctx,
				`SELECT COUNT(*) FROM event_summaries WHERE id=?`, "event-"+id).Scan(&got)
			if err != nil || got != want {
				t.Fatalf("physical summaries for %q = %d, %v, want %d", id, got, err, want)
			}
		}
	})

	t.Run("Should hide a deleted session before physical purge and reject late publications", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		var late store.EventSummary
		for _, id := range []string{"removed", "sibling", "target", "survivor"} {
			ws := registerSessionForGlobalTests(t, db, id)
			summary := store.EventSummary{
				SessionID:   id,
				ID:          "event-" + id,
				WorkspaceID: ws,
				ProfileID:   store.DefaultProfileID,
				AgentName:   "coder",
				Type:        "agent_message",
				Summary:     "session text",
				Timestamp:   time.Now().UTC(),
			}
			if err := db.WriteEventSummary(ctx, summary); err != nil {
				t.Fatal(err)
			}
			if id == "removed" {
				late = summary
				late.ID = "late"
			}
		}
		if _, err := db.telemetry.DB().
			ExecContext(ctx, `CREATE TRIGGER fail_session_purge BEFORE DELETE ON event_summaries
			WHEN OLD.session_id IN ('removed','sibling') BEGIN SELECT RAISE(ABORT, 'cleanup interrupted'); END`); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"removed", "sibling"} {
			if err := db.DeleteSession(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.telemetry.DB().ExecContext(ctx, `DROP TRIGGER fail_session_purge;
            CREATE TRIGGER fail_session_purge BEFORE DELETE ON event_summaries
            WHEN OLD.session_id = 'removed' BEGIN SELECT RAISE(ABORT, 'cleanup interrupted'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, "target"); err != nil {
			t.Fatal(err)
		}
		requirePhysicalRows := func(id string, want int) {
			t.Helper()
			var rows int
			err := db.telemetry.DB().QueryRowContext(ctx,
				`SELECT COUNT(*) FROM event_summaries WHERE session_id=? AND type='agent_message'`, id).Scan(&rows)
			if err != nil || rows != want {
				t.Fatalf("physical rows for %q = %d, want %d, error = %v", id, rows, want, err)
			}
		}
		requirePhysicalRows("target", 0)
		requirePhysicalRows("sibling", 1)
		if err := db.PurgeDeletedTelemetry(ctx); err == nil {
			t.Fatal("retry did not report the blocked deletion")
		}
		requirePhysicalRows("sibling", 0)
		rows, err := db.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, SessionID: "removed"},
		)
		if err != nil || len(rows) != 0 {
			t.Fatalf("visible rows = %d, err = %v", len(rows), err)
		}
		var physical int
		if err := db.telemetry.DB().
			QueryRowContext(ctx, `SELECT COUNT(*) FROM event_summaries WHERE session_id='removed'`).
			Scan(&physical); err != nil ||
			physical != 1 {
			t.Fatalf("pending rows = %d, err = %v", physical, err)
		}
		if _, err := db.telemetry.DB().ExecContext(ctx, `DROP TRIGGER fail_session_purge`); err != nil {
			t.Fatal(err)
		}
		if err := db.PurgeDeletedTelemetry(ctx); err != nil {
			t.Fatal(err)
		}
		if err := db.WriteEventSummary(ctx, late); err == nil {
			t.Fatal("accepted a late event for a deleted session")
		}
		if err := db.ObserveRepo.deliverEventSummaryBatch(ctx, []store.EventSummary{late}); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]int{"removed": 0, "survivor": 1} {
			if err := db.telemetry.DB().
				QueryRowContext(ctx, `SELECT COUNT(*) FROM event_summaries WHERE session_id=? AND type='agent_message'`, id).
				Scan(&physical); err != nil ||
				physical != want {
				t.Fatalf("physical summaries for %q = %d, want %d, err = %v", id, physical, want, err)
			}
		}
	})
	// Invariant: durable ingestion reclaims burst WAL allocation after an observer releases its snapshot.
	// Owner: telemetry store lifecycle. Canonical suite: TestGlobalDBTelemetryDelivery.
	t.Run("Should reclaim telemetry WAL bursts and preserve acknowledged events on reopen", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		path := telemetrydb.Path(db.Path())
		readDB, err := store.OpenSQLiteReadPool(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := readDB.Close(); err != nil {
				t.Error(err)
			}
		})
		reader, err := readDB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reader.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
				t.Error(err)
			}
		})
		var count int
		if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM event_summaries").Scan(&count); err != nil {
			t.Fatal(err)
		}
		initial := count
		payload := []byte(`"` + strings.Repeat("x", 1<<20) + `"`)
		for i := range 20 {
			summary := store.EventSummary{
				ID:        fmt.Sprintf("wal-burst-%d", i),
				ProfileID: store.DefaultProfileID,
				Type:      "settings.changed",
			}
			summary.SetContent(payload)
			if err := db.telemetry.Write(
				ctx,
				[]store.EventSummary{summary},
				func(context.Context) error { return nil },
			); err != nil {
				t.Fatal(err)
			}
		}
		before, err := os.Stat(path + "-wal")
		if err != nil || before.Size() <= 16<<20 {
			t.Fatalf("burst WAL = %v, error=%v", before, err)
		}
		if err := reader.Rollback(); err != nil {
			t.Fatal(err)
		}
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			info, err := os.Stat(path + "-wal")
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() <= 16<<20 {
				t.Logf("telemetry WAL reclaimed: %d -> %d bytes", before.Size(), info.Size())
				break
			}
			select {
			case <-waitCtx.Done():
				t.Fatal("telemetry maintenance did not reclaim burst allocation", waitCtx.Err())
			case <-ticker.C:
			}
		}
		var synchronous int
		if err := db.telemetry.DB().
			QueryRowContext(ctx, "PRAGMA synchronous").
			Scan(&synchronous); err != nil ||
			synchronous != 2 {
			t.Fatalf("synchronous=%d, error=%v, want FULL", synchronous, err)
		}
		if err := readDB.Close(); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := telemetrydb.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		var bytes int
		if err := reopened.DB().
			QueryRowContext(ctx, "SELECT count(*), sum(length(content_json)) FROM event_summaries WHERE id LIKE 'wal-burst-%'").
			Scan(&count, &bytes); err != nil || count != 20 ||
			bytes != 20*len(payload) {
			t.Fatalf("reopened events=%d, bytes=%d, error=%v", count, bytes, err)
		}
		if err := reopened.DB().
			QueryRowContext(ctx, "SELECT count(*) FROM event_summaries").
			Scan(&count); err != nil ||
			count != initial+20 {
			t.Fatalf("reopened rows=%d, error=%v", count, err)
		}
		var integrity string
		if err := reopened.DB().
			QueryRowContext(ctx, "PRAGMA integrity_check").
			Scan(&integrity); err != nil ||
			integrity != "ok" {
			t.Fatalf("integrity=%q, error=%v", integrity, err)
		}
	})
	t.Run("Should wait only for publication attempts visible to the reader scope", func(t *testing.T) {
		db := openTestGlobalDB(t)
		workspaceA := registerWorkspaceForGlobalTests(t, db, "publication-a", t.TempDir())
		workspaceB := registerWorkspaceForGlobalTests(t, db, "publication-b", t.TempDir())
		summary := store.EventSummary{ID: "unrelated-publication", ProfileID: store.DefaultProfileID,
			WorkspaceID: workspaceB, Type: "settings.changed"}
		summary.SetContent([]byte(`{}`))
		if err := db.WriteEventSummary(t.Context(), summary); err != nil {
			t.Fatal(err)
		}
		// Hold the real publication barrier at the core-commit/auxiliary-commit
		// boundary. Public readers must not inherit another scope's pending work.
		finish := db.ObserveRepo.summaryPublications.begin(store.DefaultProfileID, workspaceA)
		defer finish()
		for _, query := range []store.EventSummaryQuery{
			{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspaceB},
			{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceB},
			{ReadScope: store.ReadScope{ProfileID: "unrelated-profile"}},
		} {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			rows, err := db.ListEventSummaries(ctx, query)
			cancel()
			if err != nil {
				t.Fatalf("unrelated scope blocked: %#v: %v", query, err)
			}
			if query.WorkspaceID == workspaceB && (len(rows) != 1 || rows[0].ID != summary.ID) {
				t.Fatalf("unrelated scope lost committed rows: %#v", rows)
			}
		}
		watch := looppkg.WatchEventsQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceB, Streams: map[string]int64{looppkg.WatchEventsObserveStream: 0},
			Kinds: []string{summary.Type}, Limit: 10}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		cursors, err := db.ReadCursors(ctx, watch)
		if err != nil || cursors[looppkg.WatchEventsObserveStream] == 0 {
			t.Fatalf("unrelated watch cursor = %#v, %v", cursors, err)
		}
		matches, err := db.ReadMatches(ctx, watch)
		if err != nil || len(matches) != 1 {
			t.Fatalf("unrelated watch events = %#v, %v", matches, err)
		}
		for _, query := range []store.EventSummaryQuery{
			{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: workspaceA},
			{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}},
			{ReadScope: store.ReadScope{AllProfiles: true}},
		} {
			waiting, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
			_, err := db.ListEventSummaries(waiting, query)
			stop()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("matching scope bypassed publication or cancellation: %v", err)
			}
		}
	})
	t.Run("Should read and append events while the entire core writer pool is reserved", func(t *testing.T) {
		db := openTestGlobalDB(t)
		db.db.SetMaxOpenConns(1)
		conn, err := db.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		defer conn.ExecContext(context.Background(), "ROLLBACK")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := db.WriteEventSummary(
			ctx,
			store.EventSummary{ID: "independent", ProfileID: store.DefaultProfileID, Type: "settings.changed"},
		); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ListEventSummaries(ctx, store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}})
		if err != nil || len(rows) != 1 || rows[0].ID != "independent" {
			t.Fatalf("independent Observe read = %#v, %v", rows, err)
		}
		// Force another physical read connection to initialize its attachment and guards.
		reader, err := db.readDB.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		var count int
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summaries").
			Scan(&count); err != nil ||
			count != 1 {
			t.Fatalf("recycled view = %d, %v", count, err)
		}
		if _, err := db.readDB.ExecContext(ctx, "DELETE FROM telemetry.event_summaries"); err == nil {
			t.Fatal("read pool permitted telemetry mutation")
		}
	})
	t.Run("Should hide a deleted workspace before physical telemetry cleanup", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		workspaceID := registerWorkspaceForGlobalTests(t, db, "telemetry-deletion", t.TempDir())
		workspace, err := db.GetWorkspace(ctx, workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		summary := store.EventSummary{
			ID:          "deleted-workspace-event",
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceID,
			Type:        "settings.changed",
		}
		if err := db.WriteEventSummary(ctx, summary); err != nil {
			t.Fatal(err)
		}
		head, err := db.EventSummaryHeadSequence(ctx)
		if err != nil || head <= 0 {
			t.Fatalf("physical ledger head = %d, %v, want positive sequence", head, err)
		}
		if err := db.StageWorkspaceDeletion(ctx, workspaceID); err != nil {
			t.Fatal(err)
		}
		var physical int
		if err := db.telemetry.DB().
			QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summaries").
			Scan(&physical); err != nil ||
			physical != 1 {
			t.Fatalf("pending cleanup = %d, %v", physical, err)
		}
		rows, err := db.ListEventSummaries(ctx, store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}})
		if err != nil || len(rows) != 0 {
			t.Fatalf("deleted workspace leaked events: %#v, %v", rows, err)
		}
		if hiddenHead, err := db.EventSummaryHeadSequence(ctx); err != nil || hiddenHead != head {
			t.Fatalf("head with hidden workspace rows = %d, %v, want %d", hiddenHead, err, head)
		}
		summary.ID = "late"
		if err := db.WriteEventSummary(ctx, summary); err == nil {
			t.Fatal("late observation accepted for deleted workspace")
		}
		if err := db.CompleteWorkspaceDeletion(ctx, workspaceID); err != nil {
			t.Fatal(err)
		}
		if err := db.telemetry.DB().
			QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summaries").
			Scan(&physical); err != nil ||
			physical != 0 {
			t.Fatalf("final cleanup = %d, %v", physical, err)
		}
		if err := db.InsertWorkspace(ctx, workspace); err != nil {
			t.Fatal(err)
		}
		summary.ID = "registered-again"
		if err := db.WriteEventSummary(ctx, summary); err != nil {
			t.Fatal(err)
		}
		rows, err = db.ListEventSummaries(ctx, store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}})
		if err != nil || len(rows) != 1 || rows[0].ID != summary.ID {
			t.Fatalf("re-registered telemetry = %#v, %v; want only the new observation", rows, err)
		}
	})
	t.Run("Should retain and replay a committed outbox after delivery fails", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		summary := store.EventSummary{
			ID:        "outbox-delivery",
			ProfileID: store.DefaultProfileID,
			Type:      "settings.changed",
		}
		if err := db.prepareEventSummary(ctx, &summary); err != nil {
			t.Fatal(err)
		}
		if _, err := db.telemetry.DB().
			ExecContext(ctx, `CREATE TRIGGER fail_delivery BEFORE INSERT ON event_summaries BEGIN SELECT RAISE(ABORT,'injected telemetry delivery failure'); END`); err != nil {
			t.Fatal(err)
		}
		if err := store.ExecuteWriteOperation(
			ctx,
			db.db,
			"commit lifecycle outbox",
			func(ctx context.Context, tx *store.WriteTx) error {
				return insertEventSummary(ctx, sqlcgen.New(tx), summary)
			},
		); err != nil {
			t.Fatal(err)
		}
		if err := db.ObserveRepo.flushEventSummaryOutbox(ctx); err == nil {
			t.Fatal("delivery failure ignored")
		}
		var pending int
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summary_outbox").
			Scan(&pending); err != nil ||
			pending != 1 {
			t.Fatalf("durable outbox = %d, %v", pending, err)
		}
		if _, err := db.telemetry.DB().ExecContext(ctx, "DROP TRIGGER fail_delivery"); err != nil {
			t.Fatal(err)
		}
		// Simulate target commit followed by interruption before source acknowledgement.
		if err := errors.Join(db.telemetry.WriteOutbox(ctx, []store.EventSummary{summary}, nil)...); err != nil {
			t.Fatal(err)
		}
		path := db.Path()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, path)
		rows, err := reopened.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
		)
		if err != nil || len(rows) != 1 || rows[0].ID != summary.ID {
			t.Fatalf("replayed events = %#v, %v", rows, err)
		}
		if err := reopened.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summary_outbox").
			Scan(&pending); err != nil ||
			pending != 0 {
			t.Fatalf("acknowledged outbox = %d, %v", pending, err)
		}
	})
	t.Run("Should bound each outbox pass and drain the remaining backlog on clean close", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		db.summaryRetry.cancel()
		<-db.summaryRetry.done
		if _, err := db.db.ExecContext(ctx, `WITH RECURSIVE rows(n) AS (
			SELECT 1 UNION ALL SELECT n+1 FROM rows WHERE n<129
		) INSERT INTO event_summary_outbox(id,profile_id,type,timestamp)
		SELECT 'batch-'||n,?,'settings.changed','2026-11-03T19:00:00Z' FROM rows`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if err := db.ObserveRepo.flushEventSummaryOutbox(ctx); err != nil {
			t.Fatal(err)
		}
		var pending int
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summary_outbox").
			Scan(&pending); err != nil ||
			pending != 1 {
			t.Fatalf("remaining bounded backlog = %d, %v; want one row", pending, err)
		}
		path := db.Path()
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened := openGlobalDBForTest(t, path)
		rows, err := reopened.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
		)
		if err != nil || len(rows) != 129 {
			t.Fatalf("events after clean close = %d, %v; want 129", len(rows), err)
		}
	})
	t.Run("Should acknowledge successful outbox items when another item fails", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		db.summaryRetry.cancel()
		<-db.summaryRetry.done
		if _, err := db.db.ExecContext(ctx, `INSERT INTO event_summary_outbox(id,profile_id,type,timestamp)
			VALUES('failing',?,'settings.changed','2026-11-03T19:00:00Z'),
			('successful',?,'settings.changed','2026-11-03T19:00:00Z')`, store.DefaultProfileID, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.telemetry.DB().
			ExecContext(ctx, `CREATE TRIGGER fail_one_delivery BEFORE INSERT ON event_summaries
			WHEN NEW.id='failing' BEGIN SELECT RAISE(ABORT,'one delivery failed'); END`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.telemetry.DB().
				ExecContext(context.Background(), "DROP TRIGGER IF EXISTS fail_one_delivery"); err != nil {
				t.Error(err)
			}
		})
		if err := db.ObserveRepo.flushEventSummaryOutbox(
			ctx,
		); err == nil ||
			!strings.Contains(err.Error(), "one delivery failed") {
			t.Fatalf("failed item outcome = %v", err)
		}
		var pending string
		if err := db.readDB.QueryRowContext(ctx, "SELECT id FROM event_summary_outbox").
			Scan(&pending); err != nil ||
			pending != "failing" {
			t.Fatalf("retained item = %q, %v", pending, err)
		}
		rows, err := db.ListEventSummaries(ctx, store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}})
		if err != nil || len(rows) != 1 || rows[0].ID != "successful" {
			t.Fatalf("independent delivery = %#v, %v", rows, err)
		}
	})
	t.Run("Should open with a failed durable delivery and retry it without a restart", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		db.summaryRetry.cancel()
		<-db.summaryRetry.done
		if _, err := db.db.ExecContext(ctx, `INSERT INTO event_summary_outbox(id,profile_id,type,timestamp)
			VALUES('retry-after-open',?,'settings.changed','2026-11-03T19:00:00Z')`, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.telemetry.DB().ExecContext(ctx, `CREATE TRIGGER fail_retry BEFORE INSERT ON event_summaries
			BEGIN SELECT RAISE(ABORT,'retry unavailable'); END`); err != nil {
			t.Fatal(err)
		}
		path := db.Path()
		if err := db.Close(ctx); err == nil || !strings.Contains(err.Error(), "retry unavailable") {
			t.Fatalf("clean-close failure = %v, want durable delivery error", err)
		}
		reopened := openGlobalDBForTest(t, path)
		if err := reopened.SetAppMetadata(ctx, "delivery.core-available", "yes"); err != nil {
			t.Fatal(err)
		}
		if _, err := reopened.telemetry.DB().ExecContext(ctx, "DROP TRIGGER fail_retry"); err != nil {
			t.Fatal(err)
		}
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var pending int
			if err := reopened.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_summary_outbox").
				Scan(&pending); err != nil {
				t.Fatal(err)
			}
			if pending == 0 {
				break
			}
			select {
			case <-deadline.C:
				t.Fatal("owned retry did not acknowledge the retained event")
			case <-ticker.C:
			}
		}
		rows, err := reopened.ListEventSummaries(
			ctx,
			store.EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}},
		)
		if err != nil || len(rows) != 1 || rows[0].ID != "retry-after-open" {
			t.Fatalf("retry publication = %#v, %v", rows, err)
		}
	})
	t.Run("Should finalize one workspace independently of another failed telemetry purge", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		workspaceA := registerWorkspaceForGlobalTests(t, db, "purge-a", t.TempDir())
		workspaceB := registerWorkspaceForGlobalTests(t, db, "purge-b", t.TempDir())
		for i, workspaceID := range []string{workspaceA, workspaceB} {
			if err := db.WriteEventSummary(ctx, store.EventSummary{
				ID: fmt.Sprintf(
					"purge-%d",
					i,
				),
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspaceID,
				Type:        "settings.changed",
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.StageWorkspaceDeletion(ctx, workspaceID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.telemetry.DB().
			ExecContext(ctx, `CREATE TRIGGER fail_unrelated_purge BEFORE DELETE ON event_summaries
			WHEN OLD.id='purge-1' BEGIN SELECT RAISE(ABORT,'unrelated purge failed'); END`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.telemetry.DB().
				ExecContext(context.Background(), "DROP TRIGGER IF EXISTS fail_unrelated_purge"); err != nil {
				t.Error(err)
			}
		})
		if err := db.CompleteWorkspaceDeletion(ctx, workspaceA); err != nil {
			t.Fatal(err)
		}
		if _, err := db.GetWorkspaceDeletionIntent(
			ctx,
			workspaceA,
		); !errors.Is(
			err,
			compozyworkspace.ErrWorkspaceDeletionIntentNotFound,
		) {
			t.Fatalf("completed workspace intent = %v", err)
		}
		if err := db.CompleteWorkspaceDeletion(
			ctx,
			workspaceB,
		); err == nil ||
			!strings.Contains(err.Error(), "unrelated purge failed") {
			t.Fatalf("failed scope cleanup = %v", err)
		}
		if _, err := db.GetWorkspaceDeletionIntent(ctx, workspaceB); err != nil {
			t.Fatal(err)
		}
	})
}
