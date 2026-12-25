package automation

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

func normalizeScheduledJob(job Job) (Job, error) {
	job.ID = strings.TrimSpace(job.ID)
	if job.ID == "" {
		return Job{}, errors.New("automation: job.id is required for scheduler registration")
	}
	if job.IsRetiredTaskTarget() {
		if err := job.ValidateLoaded("job"); err != nil {
			return Job{}, err
		}
		return job, nil
	}
	if err := job.Validate("job"); err != nil {
		return Job{}, err
	}
	return job, nil
}

func predictNextRun(job Job, registeredAt time.Time, location *time.Location) time.Time {
	if job.Schedule == nil {
		return time.Time{}
	}

	switch job.Schedule.Mode {
	case ScheduleModeCron:
		fires, err := newCronFires(
			job.Schedule.Expr,
			resolveJobLocation(job.Schedule.Timezone, location),
			registeredAt,
		)
		if err != nil {
			return time.Time{}
		}
		return fires.next(registeredAt)
	case ScheduleModeEvery:
		interval, err := time.ParseDuration(strings.TrimSpace(job.Schedule.Interval))
		if err != nil {
			return time.Time{}
		}
		return registeredAt.Add(interval)
	case ScheduleModeAt:
		atTime, err := time.Parse(time.RFC3339, strings.TrimSpace(job.Schedule.Time))
		if err != nil {
			return time.Time{}
		}
		return atTime
	default:
		return time.Time{}
	}
}

func nextRunAfter(job Job, scheduledAt time.Time, location *time.Location) *time.Time {
	if job.Schedule == nil {
		return nil
	}

	var next time.Time
	switch job.Schedule.Mode {
	case ScheduleModeCron:
		fires, err := newCronFires(job.Schedule.Expr, resolveJobLocation(job.Schedule.Timezone, location), scheduledAt)
		if err != nil {
			return nil
		}
		next = fires.next(scheduledAt)
	case ScheduleModeEvery:
		interval, err := time.ParseDuration(strings.TrimSpace(job.Schedule.Interval))
		if err != nil || interval <= 0 {
			return nil
		}
		next = scheduledAt.Add(interval)
	case ScheduleModeAt:
		return nil
	default:
		return nil
	}
	if next.IsZero() {
		return nil
	}
	return new(next)
}

func schedulerCatchUpPolicyOrDefault(
	policy SchedulerCatchUpPolicy,
	fallback SchedulerCatchUpPolicy,
) SchedulerCatchUpPolicy {
	if policy == "" {
		if fallback != "" {
			return fallback
		}
		return SchedulerCatchUpPolicySkipMissed
	}
	return policy
}

func cloneTimePointer(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	return new(*value)
}

func unregisteredJobState(jobID string) ScheduledJobState {
	return ScheduledJobState{
		JobID:      jobID,
		Registered: false,
	}
}

func resolveJobLocation(zone string, fallback *time.Location) *time.Location {
	if zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			return loc
		}
	}
	return fallback
}

// validateOneTimeSchedule refuses a one-time schedule that can never run. A stored job keeps its past
// time, so only a new or changed time is checked. previous is nil for a new job.
func validateOneTimeSchedule(previous *ScheduleSpec, next *ScheduleSpec, now time.Time) error {
	at, oneTime := oneTimeScheduleTime(next)
	if !oneTime || at.After(now) {
		return nil
	}
	if saved, ok := oneTimeScheduleTime(previous); ok && saved.Equal(at) {
		return nil
	}
	return fmt.Errorf(
		"%w: job.schedule.time %s is in the past, choose a later time",
		ErrInvalidScheduleTime,
		at.Format(time.RFC3339),
	)
}

func oneTimeScheduleTime(schedule *ScheduleSpec) (time.Time, bool) {
	if schedule == nil || schedule.Mode != ScheduleModeAt {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(schedule.Time))
	return at, err == nil
}
