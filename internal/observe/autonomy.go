package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

// AutonomyQuery filters workspace autonomy facts. The profile and time bounds are optional.
type AutonomyQuery struct {
	WorkspaceID string
	ProfileID   string
	From        time.Time
	To          time.Time
}

// AutonomyMetric exposes an auditable rate or duration. Value is nil when its denominator is zero.
type AutonomyMetric struct {
	Value       *float64 `json:"value"`
	Numerator   int64    `json:"numerator"`
	Denominator int64    `json:"denominator"`
	Sample      int64    `json:"sample"`
	Source      string   `json:"source"`
}

// AutonomyResult is the derived, versioned consumer-autonomy series.
type AutonomyResult struct {
	ReworkRate            AutonomyMetric `json:"rework_rate"`
	BlockedRate           AutonomyMetric `json:"blocked_rate"`
	TimeToFirstEvidenceMS AutonomyMetric `json:"time_to_first_evidence_ms"`
	ComputedAt            time.Time      `json:"computed_at"`
}

// QueryAutonomy derives auditable metrics from immutable workspace autonomy events.
func (o *Observer) QueryAutonomy(ctx context.Context, query AutonomyQuery) (AutonomyResult, error) {
	if o == nil || o.workspaceResolver == nil {
		return AutonomyResult{}, errors.New("observe: workspace resolver is required")
	}
	workspaceID := strings.TrimSpace(query.WorkspaceID)
	if workspaceID == "" {
		return AutonomyResult{}, errors.New("observe: autonomy workspace id is required")
	}
	resolved, err := o.workspaceResolver.Resolve(ctx, workspaceID)
	if err != nil {
		return AutonomyResult{}, fmt.Errorf("observe: resolve autonomy workspace %q: %w", workspaceID, err)
	}
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: o.homePaths.HomeDir, WorkspaceID: resolved.ID, WorkspaceRoot: resolved.RootDir},
	)
	if err != nil {
		return AutonomyResult{}, fmt.Errorf("observe: open autonomy workspace database: %w", err)
	}
	defer db.Close(context.WithoutCancel(ctx))
	storeQuery := workspacedb.AutonomyQuery{WorkspaceID: resolved.ID, From: query.From, To: query.To}
	if profileID := strings.TrimSpace(query.ProfileID); profileID != "" {
		storeQuery.ProfileID = &profileID
	}
	events, err := db.QueryAutonomyEvents(ctx, storeQuery)
	if err != nil {
		return AutonomyResult{}, fmt.Errorf("observe: query autonomy events: %w", err)
	}
	return deriveAutonomy(events, o.now().UTC()), nil
}

func deriveAutonomy(events []workspacedb.AutonomyEvent, computedAt time.Time) AutonomyResult {
	var deliveries, rework, blocked, evidence int64
	for _, event := range events {
		switch event.Kind {
		case workspacedb.AutonomyEventDelivery:
			deliveries++
		case workspacedb.AutonomyEventRework:
			rework++
		case workspacedb.AutonomyEventBlocked:
			blocked++
		case workspacedb.AutonomyEventFirstEvidence:
			evidence++
		}
	}
	return AutonomyResult{
		ReworkRate: metricRate(rework, deliveries, int64(len(events)), "events:rework_per_delivery:v1"),
		BlockedRate: metricRate(
			blocked,
			deliveries+blocked,
			int64(len(events)),
			"events:blocked_per_delivery_or_blocked:v1",
		),
		// No task-start timestamp is recorded, so the evidence duration is unknown rather than zero.
		TimeToFirstEvidenceMS: AutonomyMetric{
			Numerator:   0,
			Denominator: 0,
			Sample:      evidence,
			Source:      "events:first_evidence_duration_unavailable:v1",
		},
		ComputedAt: computedAt,
	}
}

func metricRate(numerator, denominator, sample int64, source string) AutonomyMetric {
	metric := AutonomyMetric{Numerator: numerator, Denominator: denominator, Sample: sample, Source: source}
	if denominator == 0 {
		return metric
	}
	value := float64(numerator) / float64(denominator)
	metric.Value = &value
	return metric
}
