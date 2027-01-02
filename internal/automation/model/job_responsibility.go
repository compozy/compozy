package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const DeliveryModeAct = "act"

const deliveryModeCheck = "check"

var (
	ErrActionNeedsCheckMode    = errors.New("action_needs_check_mode")
	ErrActionNotFound          = errors.New("action_not_found")
	ErrActRequiresSchedule     = errors.New("act_mode_requires_schedule")
	ErrInvalidScheduleTimezone = errors.New("invalid_schedule_timezone")
	ErrInvalidScheduleTime     = errors.New("invalid_schedule_time")
	ErrInvalidExpiresAt        = errors.New("invalid_expires_at")
	ErrJobExpired              = errors.New("automation_job_expired")
)

// A copied job can share evidence. A new author replaces the entire record.
type jobAuthorEvidence struct {
	instanceID string
	wordsJSON  string
}

// SetAuthorEvidence records the author instance and the verified operator words together.
func (j *Job) SetAuthorEvidence(instanceID, wordsJSON string) {
	if instanceID == "" && wordsJSON == "" {
		j.authorEvidence = nil
		return
	}
	j.authorEvidence = &jobAuthorEvidence{instanceID: instanceID, wordsJSON: wordsJSON}
}

// AuthorInstanceID identifies the instance that supplied the instruction.
func (j *Job) AuthorInstanceID() string {
	if j.authorEvidence == nil {
		return ""
	}
	return j.authorEvidence.instanceID
}

// AuthorWordsJSON returns the saved operator words without the scheduled prompt.
func (j *Job) AuthorWordsJSON() string {
	if j.authorEvidence == nil {
		return ""
	}
	return j.authorEvidence.wordsJSON
}

type JobReadStatus struct {
	OccurrenceID     string            `json:"occurrence_id"`
	CheckedAt        time.Time         `json:"checked_at"`
	VerifiedAt       *time.Time        `json:"verified_at,omitempty"`
	ReadStatus       string            `json:"read_status"`
	ErrorCode        string            `json:"error_code,omitempty"`
	UnsatisfiedReads []UnsatisfiedRead `json:"unsatisfied_reads"`
}

func ParseJobExpiry(raw string) (*time.Time, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: use an RFC3339 timestamp", ErrInvalidExpiresAt)
	}
	return new(t.UTC()), nil
}

func (j Job) SameExpiry(other Job) bool {
	if j.ExpiresAt == nil || other.ExpiresAt == nil {
		return j.ExpiresAt == other.ExpiresAt
	}
	return j.ExpiresAt.Equal(*other.ExpiresAt)
}

func (j Job) EffectiveDeliveryMode() string {
	if j.DeliveryMode == "" {
		return deliveryModeCheck
	}
	return j.DeliveryMode
}

func (j Job) RespectsQuietWindow() bool { return j.RespectQuietWindow == nil || *j.RespectQuietWindow }

// IsJobExpired uses the same inclusive deadline for a definition and its delivered snapshot.
func IsJobExpired(job Job, now time.Time) bool {
	return job.ExpiresAt != nil && !now.Before(*job.ExpiresAt)
}

func (j Job) ValidateActionLink() error {
	if j.ActionID != "" && (j.Schedule == nil || *j.Schedule == (ScheduleSpec{}) ||
		j.TargetKind.Normalize() != TargetKindAgentInstance ||
		j.EffectiveDeliveryMode() != deliveryModeCheck || j.LoopTarget != nil) {
		return ErrActionNeedsCheckMode
	}
	return nil
}

func (j Job) ValidateResponsibility(path string) error {
	if j.DeliveryMode == DeliveryModeAct && strings.TrimSpace(j.Prompt) == "" {
		return errors.New(nestedPath(path, "prompt") + " is required for Act mode")
	}
	if j.FailureLimit < 0 || j.FailureLimit > maxFailureLimit {
		return fmt.Errorf("%s must be between 0 and %d", nestedPath(path, "failure_limit"), maxFailureLimit)
	}
	if err := ValidateRequiredReads(j.RequiredReads); err != nil {
		return err
	}
	if len(j.RequiredReads) > 0 && j.TargetKind.Normalize() != TargetKindAgentInstance {
		return ErrInvalidRequiredRead
	}
	scope := strings.TrimSpace(j.TargetInstanceScope)
	if j.TargetKind.Normalize() != TargetKindAgentInstance {
		if scope != "" || j.EffectiveDeliveryMode() != deliveryModeCheck || !j.RespectsQuietWindow() {
			return errors.New(path + " requires an agent_instance target for instance options")
		}
	} else {
		expected := j.WorkspaceID
		if j.Scope == AutomationScopeGlobal {
			expected = "global"
		}
		if scope != "" && scope != expected {
			return errors.New(nestedPath(path, "target_instance_scope") + " must match the job scope")
		}
		switch j.EffectiveDeliveryMode() {
		case deliveryModeCheck, "report_always", DeliveryModeAct:
		default:
			return errors.New(nestedPath(path, "delivery_mode") + " must be act, check or report_always")
		}
	}
	return j.validateExpiry(path)
}

func (j Job) validateExpiry(path string) error {
	if j.ExpiresAt == nil {
		return nil
	}
	if j.ExpiresAt.IsZero() || (j.Source == JobSourceDynamic && IsJobExpired(j, j.CreatedAt)) {
		return fmt.Errorf("%w: %s must follow job creation", ErrInvalidExpiresAt, nestedPath(path, "expires_at"))
	}
	if j.Schedule != nil && j.Schedule.Mode == ScheduleModeAt {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(j.Schedule.Time))
		if err == nil && IsJobExpired(j, at) {
			return fmt.Errorf(
				"%w: %s must follow the scheduled time",
				ErrInvalidExpiresAt,
				nestedPath(path, "expires_at"),
			)
		}
	}
	return nil
}

// ValidateTriggerDeliveryMode prevents an external event from starting an Act turn.
func ValidateTriggerDeliveryMode(mode string) error {
	if mode == DeliveryModeAct {
		return ErrActRequiresSchedule
	}
	if mode != "" {
		return errors.New("delivery_mode requires a schedule")
	}
	return nil
}
