package contract

import (
	"math"
	"time"
)

// SchedulerDrainTimeoutMaxSeconds is the largest whole-second timeout that can be represented by time.Duration.
const SchedulerDrainTimeoutMaxSeconds int64 = math.MaxInt64 / int64(time.Second)

// SchedulerStatusPayload exposes scheduler-wide pause state and Loop execution queue pressure.
type SchedulerStatusPayload struct {
	Counters               *SchedulerCountersPayload `json:"counters,omitzero"`
	Paused                 bool                      `json:"paused"`
	PausedBy               string                    `json:"paused_by,omitempty"`
	PausedAt               *time.Time                `json:"paused_at,omitempty"`
	PausedReason           string                    `json:"paused_reason,omitempty"`
	ActiveClaimCount       int                       `json:"active_claim_count"`
	QueuedRunCount         int                       `json:"queued_run_count"`
	NeedsAttentionRunCount int                       `json:"needs_attention_run_count"`
	AsOf                   time.Time                 `json:"as_of"`
}

// SchedulerStatusResponse wraps scheduler status.
type SchedulerStatusResponse struct {
	Scheduler SchedulerStatusPayload `json:"scheduler"`
}

// SchedulerPauseRequest captures scheduler-wide pause input.
type SchedulerPauseRequest struct {
	Reason string `json:"reason,omitempty"`
}

// SchedulerResumeRequest captures scheduler-wide resume input.
type SchedulerResumeRequest struct {
	Reason string `json:"reason,omitempty"`
}

// SchedulerDrainRequest captures scheduler drain input.
type SchedulerDrainRequest struct {
	Reason         string `json:"reason,omitempty"`
	TimeoutSeconds *int64 `json:"timeout_seconds,omitzero"`
}

// SchedulerDrainResponse wraps the final drain result.
type SchedulerDrainResponse struct {
	Scheduler       SchedulerStatusPayload `json:"scheduler"`
	Completed       bool                   `json:"completed"`
	TimedOut        bool                   `json:"timed_out,omitzero"`
	RemainingClaims int                    `json:"remaining_claims"`
	StartedAt       time.Time              `json:"started_at"`
	CompletedAt     time.Time              `json:"completed_at"`
}
