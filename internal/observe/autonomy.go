package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
	taskpkg "github.com/compozy/compozy/internal/task"
)

// AutonomyEventSource reads persisted autonomy events for one workspace without
// owning the database handle; the daemon supplies the shared pool.
type AutonomyEventSource interface {
	QueryAutonomyEvents(
		ctx context.Context,
		workspaceID string,
		query workspacedb.AutonomyQuery,
	) ([]workspacedb.AutonomyEvent, error)
}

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
	ReworkRate  AutonomyMetric `json:"rework_rate"`
	BlockedRate AutonomyMetric `json:"blocked_rate"`
	// TimeToFirstEvidenceMS is the mean delay from task.Summary.CreatedAt to
	// the first sealed evidence event; tasks without a start timestamp are excluded.
	TimeToFirstEvidenceMS AutonomyMetric `json:"time_to_first_evidence_ms"`
	ComputedAt            time.Time      `json:"computed_at"`
}

// QueryAutonomy derives auditable metrics from immutable workspace autonomy events.
func (o *Observer) QueryAutonomy(ctx context.Context, query AutonomyQuery) (result AutonomyResult, err error) {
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
	storeQuery := workspacedb.AutonomyQuery{WorkspaceID: resolved.ID, From: query.From, To: query.To}
	profileID := strings.TrimSpace(query.ProfileID)
	if profileID != "" {
		storeQuery.ProfileID = &profileID
	}
	events, err := o.queryAutonomyEvents(ctx, resolved.ID, resolved.RootDir, storeQuery)
	if err != nil {
		return AutonomyResult{}, err
	}
	taskQuery := taskpkg.Query{WorkspaceID: resolved.ID}
	if profileID != "" {
		taskQuery.ReadScope = store.ReadScope{ProfileID: profileID}
	}
	tasks, err := o.registry.ListTasks(ctx, taskQuery)
	if err != nil {
		return AutonomyResult{}, fmt.Errorf("observe: list autonomy task baselines: %w", err)
	}
	return deriveAutonomy(events, taskStartTimes(tasks, query.ProfileID), o.now().UTC()), nil
}

func deriveAutonomy(
	events []workspacedb.AutonomyEvent,
	taskStarts map[string]time.Time,
	computedAt time.Time,
) AutonomyResult {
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
		TimeToFirstEvidenceMS: metricMeanDuration(firstEvidenceDurations(events, taskStarts), evidence),
		ComputedAt:            computedAt,
	}
}

func taskStartTimes(tasks []taskpkg.Summary, profileID string) map[string]time.Time {
	starts := make(map[string]time.Time, len(tasks))
	profileID = strings.TrimSpace(profileID)
	for i := range tasks {
		task := &tasks[i]
		if profileID != "" && task.ProfileID != profileID {
			continue
		}
		if !task.CreatedAt.IsZero() {
			starts[task.ID] = task.CreatedAt.UTC()
		}
	}
	return starts
}

func firstEvidenceDurations(events []workspacedb.AutonomyEvent, starts map[string]time.Time) []int64 {
	first := make(map[string]time.Time)
	for _, event := range events {
		if event.Kind != workspacedb.AutonomyEventFirstEvidence || event.TaskID == nil || event.At.IsZero() {
			continue
		}
		if existing, ok := first[*event.TaskID]; !ok || event.At.Before(existing) {
			first[*event.TaskID] = event.At
		}
	}
	durations := make([]int64, 0, len(first))
	for taskID, evidenceAt := range first {
		startedAt, ok := starts[taskID]
		if !ok || evidenceAt.Before(startedAt) {
			continue
		}
		durations = append(durations, evidenceAt.Sub(startedAt).Milliseconds())
	}
	return durations
}

// metricMeanDuration reports the mean first sealed evidence delay from task.Summary.CreatedAt.
func metricMeanDuration(durations []int64, sample int64) AutonomyMetric {
	metric := AutonomyMetric{
		Denominator: int64(len(durations)), Sample: sample,
		Source: "task_summary.created_at_to_first_sealed_evidence_ms:v1",
	}
	for _, duration := range durations {
		metric.Numerator += duration
	}
	if metric.Denominator > 0 {
		value := float64(metric.Numerator) / float64(metric.Denominator)
		metric.Value = &value
	}
	return metric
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

// queryAutonomyEvents prefers the daemon-owned pool through the injected source.
// The direct open remains for observers without a pool (tests and embedded use),
// and owns and closes its handle.
func (o *Observer) queryAutonomyEvents(
	ctx context.Context,
	workspaceID, workspaceRoot string,
	query workspacedb.AutonomyQuery,
) (events []workspacedb.AutonomyEvent, err error) {
	if o.autonomyEvents != nil {
		events, err = o.autonomyEvents.QueryAutonomyEvents(ctx, workspaceID, query)
		if err != nil {
			return nil, fmt.Errorf("observe: query autonomy events: %w", err)
		}
		return events, nil
	}
	db, err := workspacedb.Open(
		ctx,
		workspacedb.Options{HomeDir: o.homePaths.HomeDir, WorkspaceID: workspaceID, WorkspaceRoot: workspaceRoot},
	)
	if err != nil {
		return nil, fmt.Errorf("observe: open autonomy workspace database: %w", err)
	}
	defer func() {
		if closeErr := db.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("observe: close autonomy workspace database: %w", closeErr))
		}
	}()
	events, err = db.QueryAutonomyEvents(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("observe: query autonomy events: %w", err)
	}
	return events, nil
}
