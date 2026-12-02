package workspacedb

import (
	"testing"
	"time"
)

func TestAutonomyEvents(t *testing.T) {
	t.Run("Should retain distinct blocked gates while deduplicating a replay", func(t *testing.T) {
		t.Parallel()

		at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		db := openWorkspaceTestDB(t.Context(), t, Options{
			HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir(),
		})
		base := AutonomyEvent{
			WorkspaceID: "workspace-a", Kind: AutonomyEventBlocked, At: at,
			RunID: testStringPointer("run-1"),
		}
		first := base
		first.ID, first.SourceID = "blocked-quality", testStringPointer("quality:1")
		if err := db.AppendAutonomyEvent(t.Context(), first); err != nil {
			t.Fatalf("AppendAutonomyEvent(first) error = %v", err)
		}
		if err := db.AppendAutonomyEvent(t.Context(), first); err != nil {
			t.Fatalf("AppendAutonomyEvent(replay) error = %v", err)
		}
		second := base
		second.ID, second.SourceID = "blocked-security", testStringPointer("security:1")
		if err := db.AppendAutonomyEvent(t.Context(), second); err != nil {
			t.Fatalf("AppendAutonomyEvent(second) error = %v", err)
		}

		events, err := db.QueryAutonomyEvents(t.Context(), AutonomyQuery{WorkspaceID: "workspace-a"})
		if err != nil {
			t.Fatalf("QueryAutonomyEvents() error = %v", err)
		}
		if got, want := len(events), 2; got != want {
			t.Fatalf("len(QueryAutonomyEvents()) = %d, want %d", got, want)
		}
		if events[0].SourceID == nil || *events[0].SourceID != "quality:1" {
			t.Fatalf("first SourceID = %v, want quality:1", events[0].SourceID)
		}
	})

	t.Run("Should filter by window and workspace", func(t *testing.T) {
		t.Parallel()

		at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		db := openWorkspaceTestDB(t.Context(), t, Options{
			HomeDir: t.TempDir(), WorkspaceID: "workspace-a", WorkspaceRoot: t.TempDir(),
		})
		for _, event := range []AutonomyEvent{
			{ID: "before", WorkspaceID: "workspace-a", Kind: AutonomyEventDelivery, At: at.Add(-time.Hour), RunID: testStringPointer("run-before")},
			{ID: "inside", WorkspaceID: "workspace-a", Kind: AutonomyEventDelivery, At: at, RunID: testStringPointer("run-inside")},
			{ID: "after", WorkspaceID: "workspace-a", Kind: AutonomyEventDelivery, At: at.Add(time.Hour), RunID: testStringPointer("run-after")},
			{ID: "foreign", WorkspaceID: "workspace-b", Kind: AutonomyEventDelivery, At: at, RunID: testStringPointer("run-foreign")},
		} {
			if err := db.AppendAutonomyEvent(t.Context(), event); err != nil {
				t.Fatalf("AppendAutonomyEvent(%q) error = %v", event.ID, err)
			}
		}
		events, err := db.QueryAutonomyEvents(t.Context(), AutonomyQuery{
			WorkspaceID: "workspace-a", From: at, To: at,
		})
		if err != nil {
			t.Fatalf("QueryAutonomyEvents() error = %v", err)
		}
		if got, want := len(events), 1; got != want || events[0].ID != "inside" {
			t.Fatalf("QueryAutonomyEvents() = %#v, want only inside", events)
		}
	})
}

func testStringPointer(value string) *string { return &value }
