package observe

import (
	"context"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
	taskpkg "github.com/compozy/compozy/internal/task"
)

func TestDeriveAutonomy(t *testing.T) {
	t.Run("Should return null values when no events exist", func(t *testing.T) {
		t.Parallel()

		result := deriveAutonomy(nil, nil, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
		if result.ReworkRate.Value != nil || result.BlockedRate.Value != nil ||
			result.TimeToFirstEvidenceMS.Value != nil {
			t.Fatalf("zero-event metric values = %#v, want all nil", result)
		}
	})

	t.Run("Should compute deliveries rework blocked and first evidence metrics", func(t *testing.T) {
		t.Parallel()

		created := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		taskID := "task-1"
		events := []workspacedb.AutonomyEvent{
			{ID: "delivery-1", Kind: workspacedb.AutonomyEventDelivery, At: created.Add(time.Minute)},
			{ID: "delivery-2", Kind: workspacedb.AutonomyEventDelivery, At: created.Add(2 * time.Minute)},
			{ID: "rework", Kind: workspacedb.AutonomyEventRework, At: created.Add(3 * time.Minute)},
			{ID: "blocked", Kind: workspacedb.AutonomyEventBlocked, At: created.Add(4 * time.Minute)},
			{
				ID:     "evidence-first",
				Kind:   workspacedb.AutonomyEventFirstEvidence,
				TaskID: &taskID,
				At:     created.Add(5 * time.Minute),
			},
			{
				ID:     "evidence-later",
				Kind:   workspacedb.AutonomyEventFirstEvidence,
				TaskID: &taskID,
				At:     created.Add(10 * time.Minute),
			},
		}
		result := deriveAutonomy(
			events,
			taskStartTimes([]taskpkg.Summary{{ID: taskID, CreatedAt: created}}, ""),
			created,
		)
		assertMetric(t, result.ReworkRate, 0.5, 1, 2)
		assertMetric(t, result.BlockedRate, 1.0/3.0, 1, 3)
		assertMetric(t, result.TimeToFirstEvidenceMS, 300000, 300000, 1)
	})
}

func TestQueryAutonomyProfileScope(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	foreignProfileID := "01J8ZQ00000000000000000000"
	seedObserveProfile(t, h.registry, foreignProfileID, h.now)
	db, err := workspacedb.Open(t.Context(), workspacedb.Options{
		HomeDir: h.home.HomeDir, WorkspaceID: h.workspaceID, WorkspaceRoot: h.workspace,
	})
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	if err := db.AppendAutonomyEvent(t.Context(), workspacedb.AutonomyEvent{
		ID:          "foreign-delivery",
		WorkspaceID: h.workspaceID,
		ProfileID:   &foreignProfileID,
		Kind:        workspacedb.AutonomyEventDelivery,
		At:          h.now,
	}); err != nil {
		t.Fatalf("AppendAutonomyEvent() error = %v", err)
	}

	result, err := h.observer.QueryAutonomy(t.Context(), AutonomyQuery{
		WorkspaceID: h.workspaceID,
		ProfileID:   store.DefaultProfileID,
	})
	if err != nil {
		t.Fatalf("QueryAutonomy() error = %v", err)
	}
	if result.ReworkRate.Sample != 0 || result.ReworkRate.Value != nil ||
		result.BlockedRate.Sample != 0 || result.BlockedRate.Value != nil ||
		result.TimeToFirstEvidenceMS.Sample != 0 || result.TimeToFirstEvidenceMS.Value != nil {
		t.Fatalf("QueryAutonomy() = %#v, want empty metrics for the caller profile", result)
	}
}

func assertMetric(t *testing.T, metric AutonomyMetric, want float64, numerator, denominator int64) {
	t.Helper()
	if metric.Value == nil || *metric.Value != want || metric.Numerator != numerator ||
		metric.Denominator != denominator {
		t.Fatalf("metric = %#v, want value=%v numerator=%d denominator=%d", metric, want, numerator, denominator)
	}
}
