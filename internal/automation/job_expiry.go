package automation

import (
	"context"
	"errors"
	"time"

	modelpkg "github.com/compozy/compozy/internal/automation/model"
)

type RequiredReadSpec = modelpkg.RequiredReadSpec

var ErrInvalidRequiredRead = modelpkg.ErrInvalidRequiredRead

type JobReadStatus = modelpkg.JobReadStatus

var ErrInvalidScheduleTimezone = modelpkg.ErrInvalidScheduleTimezone

// ErrInvalidScheduleTime reports a new one-time schedule whose time is in the past.
var ErrInvalidScheduleTime = modelpkg.ErrInvalidScheduleTime
var ErrInvalidExpiresAt = modelpkg.ErrInvalidExpiresAt
var ErrActionNotFound = modelpkg.ErrActionNotFound
var ErrActionNeedsCheckMode = modelpkg.ErrActionNeedsCheckMode
var ErrActRequiresSchedule = modelpkg.ErrActRequiresSchedule
var ErrJobExpired = modelpkg.ErrJobExpired

func isJobExpired(job Job, now time.Time) bool { return modelpkg.IsJobExpired(job, now) }

func expireJob(ctx context.Context, storage SchedulerStore, job Job, now time.Time) error {
	if storage == nil {
		return nil
	}
	if repo, ok := storage.(interface {
		ExpireJob(context.Context, Job, time.Time) error
	}); ok {
		return repo.ExpireJob(ctx, job, now)
	}
	if repo, ok := storage.(Store); ok {
		if isOverlayManagedSource(job.Source) {
			_, err := repo.SetJobEnabledOverlay(ctx, JobEnabledOverlay{JobID: job.ID, UpdatedAt: now})
			if err != nil {
				return err
			}
		} else {
			job.Enabled = false
			if _, err := repo.UpdateJob(ctx, job); err != nil {
				return err
			}
		}
	}
	return storage.DeleteSchedulerState(ctx, job.ID)
}

func (m *Manager) manualJob(ctx context.Context, id string) (Job, error) {
	job, err := m.effectiveJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	now := m.now()
	if !isJobExpired(job, now) {
		return job, nil
	}
	return Job{}, errors.Join(ErrJobExpired, expireJob(ctx, m.store, job, now))
}

func (m *Manager) projectInstanceJobs(ctx context.Context, jobs []Job) error {
	repo, ok := m.store.(interface {
		ProjectInstanceJobs(context.Context, []Job, []string) error
	})
	if !ok {
		return nil
	}
	current := map[string]bool{}
	var instances []Job
	for _, job := range jobs {
		if job.TargetKind == TargetKindAgentInstance {
			current[job.ID] = true
			instances = append(instances, job)
		}
	}
	var removed []string
	for _, job := range m.projectedJobDefinitions() {
		if job.TargetKind == TargetKindAgentInstance && !current[job.ID] {
			removed = append(removed, job.ID)
		}
	}
	if len(instances)+len(removed) == 0 {
		return nil
	}
	return repo.ProjectInstanceJobs(ctx, instances, removed)
}
