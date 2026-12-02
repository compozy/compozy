package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// AutonomyEventKind identifies one durable consumer-autonomy fact.
type AutonomyEventKind string

const (
	AutonomyEventDelivery      AutonomyEventKind = "delivery"
	AutonomyEventRework        AutonomyEventKind = "rework"
	AutonomyEventBlocked       AutonomyEventKind = "blocked"
	AutonomyEventFirstEvidence AutonomyEventKind = "first_evidence"
)

// AutonomyReason is a closed, non-PII explanation for a recorded fact.
type AutonomyReason string

const (
	AutonomyReasonGateRejected  AutonomyReason = "gate_rejected"
	AutonomyReasonReviewRework  AutonomyReason = "review_rework"
	AutonomyReasonInvalidOutput AutonomyReason = "invalid_output"
)

// AutonomyEvent is one append-only, workspace-scoped autonomy fact.
type AutonomyEvent struct {
	ID, WorkspaceID            string
	ProfileID, TaskSet, TaskID *string
	Kind                       AutonomyEventKind
	At                         time.Time
	RunID, Commit, SourceID    *string
	Reason                     *AutonomyReason
}

// AutonomyQuery filters durable autonomy facts. A zero window endpoint is unbounded.
type AutonomyQuery struct {
	WorkspaceID string
	ProfileID   *string
	From, To    time.Time
}

func (d *DB) AppendAutonomyEvent(ctx context.Context, event AutonomyEvent) error {
	if d == nil || d.db == nil {
		return errors.New("store: workspace database is required")
	}
	if err := validateAutonomyEvent(event); err != nil {
		return err
	}
	err := sqlcgen.New(d.db).InsertAutonomyEvent(ctx, sqlcgen.InsertAutonomyEventParams{
		ID:          event.ID,
		WorkspaceID: event.WorkspaceID,
		ProfileID:   nullableString(event.ProfileID),
		TaskSet:     nullableString(event.TaskSet),
		TaskID:      nullableString(event.TaskID),
		Kind:        string(event.Kind),
		At:          event.At.UTC().UnixMilli(),
		RunID:       nullableString(event.RunID),
		Commit:      nullableString(event.Commit),
		SourceID:    nullableString(event.SourceID),
		Reason:      nullableReason(event.Reason),
	})
	if err != nil {
		return fmt.Errorf("store: append autonomy event %q: %w", event.ID, err)
	}
	return nil
}

func (d *DB) QueryAutonomyEvents(ctx context.Context, query AutonomyQuery) ([]AutonomyEvent, error) {
	if d == nil || d.db == nil {
		return nil, errors.New("store: workspace database is required")
	}
	if strings.TrimSpace(query.WorkspaceID) == "" {
		return nil, errors.New("store: autonomy workspace id is required")
	}
	rows, err := sqlcgen.New(d.db).ListAutonomyEvents(ctx, sqlcgen.ListAutonomyEventsParams{
		WorkspaceID: query.WorkspaceID,
		ProfileID:   nullableString(query.ProfileID),
		FromAt:      nullableLowerBound(query.From),
		ToAt:        nullableTime(query.To),
	})
	if err != nil {
		return nil, fmt.Errorf("store: query autonomy events: %w", err)
	}
	result := make([]AutonomyEvent, 0, len(rows))
	for _, row := range rows {
		event := AutonomyEvent{
			ID:          row.ID,
			WorkspaceID: row.WorkspaceID,
			Kind:        AutonomyEventKind(row.Kind),
			At:          time.UnixMilli(row.At).UTC(),
			ProfileID:   pointerString(row.ProfileID),
			TaskSet:     pointerString(row.TaskSet),
			TaskID:      pointerString(row.TaskID),
			RunID:       pointerString(row.RunID),
			Commit:      pointerString(row.Commit),
			SourceID:    pointerString(row.SourceID),
		}
		if row.Reason.Valid {
			value := AutonomyReason(row.Reason.String)
			event.Reason = &value
		}
		result = append(result, event)
	}
	return result, nil
}

func validateAutonomyEvent(event AutonomyEvent) error {
	if strings.TrimSpace(event.ID) == "" || strings.TrimSpace(event.WorkspaceID) == "" || event.At.IsZero() {
		return errors.New("store: autonomy event id, workspace id, and timestamp are required")
	}
	switch event.Kind {
	case AutonomyEventDelivery, AutonomyEventRework, AutonomyEventBlocked, AutonomyEventFirstEvidence:
	default:
		return fmt.Errorf("store: invalid autonomy event kind %q", event.Kind)
	}
	if event.Reason != nil {
		switch *event.Reason {
		case AutonomyReasonGateRejected, AutonomyReasonReviewRework, AutonomyReasonInvalidOutput:
		default:
			return fmt.Errorf("store: invalid autonomy reason %q", *event.Reason)
		}
	}
	return nil
}

func nullableReason(value *AutonomyReason) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(*value), Valid: true}
}

func nullableTime(value time.Time) sql.NullInt64 {
	if value.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: value.UTC().UnixMilli(), Valid: true}
}

func pointerString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	result := value.String
	return &result
}

// nullableLowerBound converts an inclusive lower bound to milliseconds without
// widening it: a sub-millisecond bound rounds up so events before the request
// are not included.
func nullableLowerBound(value time.Time) sql.NullInt64 {
	if value.IsZero() {
		return sql.NullInt64{}
	}
	utc := value.UTC()
	ms := utc.UnixMilli()
	if utc.Truncate(time.Millisecond).Before(utc) {
		ms++
	}
	return sql.NullInt64{Int64: ms, Valid: true}
}
