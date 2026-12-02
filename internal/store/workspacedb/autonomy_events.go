package workspacedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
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
	RunID, Commit              *string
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
	_, err := d.db.ExecContext(
		ctx,
		`INSERT INTO autonomy_events (id, workspace_id, profile_id, task_set, task_id, kind, at, run_id, commit, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		event.ID,
		event.WorkspaceID,
		nullString(
			event.ProfileID,
		),
		nullString(event.TaskSet),
		nullString(event.TaskID),
		event.Kind,
		event.At.UTC().UnixMilli(),
		nullString(event.RunID),
		nullString(event.Commit),
		nullReason(event.Reason),
	)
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
	args := []any{query.WorkspaceID}
	where := []string{"workspace_id = ?"}
	if query.ProfileID != nil {
		where = append(where, "profile_id = ?")
		args = append(args, *query.ProfileID)
	}
	if !query.From.IsZero() {
		where = append(where, "at >= ?")
		args = append(args, query.From.UTC().UnixMilli())
	}
	if !query.To.IsZero() {
		where = append(where, "at <= ?")
		args = append(args, query.To.UTC().UnixMilli())
	}
	rows, err := d.db.QueryContext(
		ctx,
		`SELECT id, workspace_id, profile_id, task_set, task_id, kind, at, run_id, commit, reason FROM autonomy_events WHERE `+strings.Join(
			where,
			" AND ",
		)+` ORDER BY at ASC, id ASC`,
		args...)
	if err != nil {
		return nil, fmt.Errorf("store: query autonomy events: %w", err)
	}
	defer rows.Close()
	result := make([]AutonomyEvent, 0)
	for rows.Next() {
		var event AutonomyEvent
		var profileID, taskSet, taskID, runID, commit, reason sql.NullString
		var at int64
		if err := rows.Scan(
			&event.ID,
			&event.WorkspaceID,
			&profileID,
			&taskSet,
			&taskID,
			&event.Kind,
			&at,
			&runID,
			&commit,
			&reason,
		); err != nil {
			return nil, fmt.Errorf("store: scan autonomy event: %w", err)
		}
		event.ProfileID = pointerString(profileID)
		event.TaskSet = pointerString(taskSet)
		event.TaskID = pointerString(taskID)
		event.At = time.UnixMilli(at).UTC()
		event.RunID = pointerString(runID)
		event.Commit = pointerString(commit)
		if reason.Valid {
			value := AutonomyReason(reason.String)
			event.Reason = &value
		}
		result = append(result, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate autonomy events: %w", err)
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

func nullString(value *string) any {
	if value == nil {
		return nil
	}
	return strings.TrimSpace(*value)
}
func nullReason(value *AutonomyReason) any {
	if value == nil {
		return nil
	}
	return string(*value)
}
func pointerString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	result := value.String
	return &result
}
