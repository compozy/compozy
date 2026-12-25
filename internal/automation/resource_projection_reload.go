package automation

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/resources"
)

func (m *Manager) setJobResourceEnabled(ctx context.Context, id string, enabled bool) (Job, error) {
	current, err := m.projectedJobDefinition(id)
	if err != nil {
		return Job{}, err
	}
	if isOverlayManagedSource(current.Source) {
		m.resourceOverlayMu.Lock()
		defer m.resourceOverlayMu.Unlock()
		current, err = m.projectedJobDefinition(id)
		if err != nil {
			return Job{}, err
		}
		if err := m.persistJobOverlay(ctx, current, enabled); err != nil {
			return Job{}, err
		}
		currentEffective, err := m.effectiveJob(ctx, current.ID)
		if err != nil {
			return Job{}, err
		}
		if err := m.applyJobToRuntime(ctx, currentEffective); err != nil {
			return Job{}, err
		}
		return currentEffective, nil
	}

	return m.switchJobResource(ctx, current.ID, enabled)
}

// switchJobResource stores the enabled state of one dynamic job and changes only its own registration.
// The complete projection replaces the scheduler, which cancels the scheduled runs of every other job.
func (m *Manager) switchJobResource(ctx context.Context, id string, enabled bool) (Job, error) {
	m.resourceOverlayMu.Lock()
	defer m.resourceOverlayMu.Unlock()
	current, err := m.jobResources.Get(ctx, m.resourceActor, id)
	if err != nil {
		return Job{}, err
	}
	next := cloneJob(current.Spec)
	next.ID, next.Enabled = current.ID, enabled
	next.CreatedAt, next.UpdatedAt = current.CreatedAt.UTC(), m.now().UTC()
	if err := m.validateJobUpdate(ctx, current.Spec, next); err != nil {
		return Job{}, err
	}
	updated, err := m.jobResources.Put(ctx, currentResourceActor(current.Source, m.resourceActor), resources.Draft[Job]{
		ID:              current.ID,
		Scope:           current.Scope,
		ExpectedVersion: current.Version,
		Spec:            next,
	})
	if err != nil {
		return Job{}, err
	}
	effective, err := m.projectSwitchedJob(ctx, updated)
	if err != nil {
		persistCtx, cancelPersist := persistenceContext(ctx)
		defer cancelPersist()
		return Job{}, errors.Join(
			err,
			restoreUpdatedResourceRecord(persistCtx, m.jobResources, m.resourceActor, current, updated),
		)
	}
	return effective, nil
}

func (m *Manager) projectSwitchedJob(ctx context.Context, record resources.Record[Job]) (Job, error) {
	job := cloneJob(record.Spec)
	job.ID = strings.TrimSpace(record.ID)
	job.CreatedAt, job.UpdatedAt = record.CreatedAt.UTC(), record.UpdatedAt.UTC()
	if job.TargetKind == TargetKindAgentInstance {
		jobs := slices.DeleteFunc(m.projectedJobDefinitions(), func(item Job) bool { return item.ID == job.ID })
		if err := m.projectInstanceJobs(ctx, append(jobs, job)); err != nil {
			return Job{}, err
		}
	}
	effective, err := m.effectiveJobFromStored(ctx, job)
	if err != nil {
		return Job{}, err
	}
	if err := m.applyJobToRuntime(ctx, effective); err != nil {
		return Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.projectedJobs == nil {
		m.projectedJobs = make(map[string]Job, 1)
	}
	m.projectedJobs[job.ID] = job
	m.jobRevision = max(m.jobRevision, record.Version)
	return effective, nil
}

func (m *Manager) setTriggerResourceEnabled(ctx context.Context, id string, enabled bool) (Trigger, error) {
	current, err := m.projectedTriggerDefinition(id)
	if err != nil {
		return Trigger{}, err
	}
	if isOverlayManagedSource(current.Source) {
		m.resourceOverlayMu.Lock()
		defer m.resourceOverlayMu.Unlock()
		current, err = m.projectedTriggerDefinition(id)
		if err != nil {
			return Trigger{}, err
		}
		if err := m.persistTriggerOverlay(ctx, current, enabled); err != nil {
			return Trigger{}, err
		}
		currentEffective, err := m.effectiveTrigger(ctx, current.ID)
		if err != nil {
			return Trigger{}, err
		}
		if err := m.applyTriggerToRuntime(currentEffective); err != nil {
			return Trigger{}, err
		}
		return currentEffective, nil
	}

	current.Enabled = enabled
	return m.updateTriggerResource(ctx, current, nil)
}

func (m *Manager) applyJobResourcesFromStore(ctx context.Context) error {
	records, err := m.jobResources.List(ctx, m.resourceActor, resources.ResourceFilter{Kind: JobResourceKind})
	if err != nil {
		return err
	}
	plan, err := m.BuildJobResourceState(ctx, records)
	if err != nil {
		return err
	}
	return m.ApplyJobResourceState(ctx, plan)
}

func (m *Manager) applyTriggerResourcesFromStore(ctx context.Context) error {
	records, err := m.triggerResources.List(ctx, m.resourceActor, resources.ResourceFilter{Kind: TriggerResourceKind})
	if err != nil {
		return err
	}
	plan, err := m.BuildTriggerResourceState(ctx, records)
	if err != nil {
		return err
	}
	return m.ApplyTriggerResourceState(ctx, plan)
}

func (m *Manager) loadProjectedJobDefinitionsFromStore(ctx context.Context) ([]Job, int64, error) {
	records, err := m.jobResources.List(ctx, m.resourceActor, resources.ResourceFilter{Kind: JobResourceKind})
	if err != nil {
		return nil, 0, err
	}

	jobs := make([]Job, 0, len(records))
	var revision int64
	for _, record := range records {
		revision = max(revision, record.Version)
		job := cloneJob(record.Spec)
		job.ID = strings.TrimSpace(record.ID)
		job.CreatedAt = record.CreatedAt.UTC()
		job.UpdatedAt = record.UpdatedAt.UTC()
		jobs = append(jobs, job)
	}
	sortJobs(jobs)
	return jobs, revision, nil
}

func (m *Manager) loadProjectedTriggerDefinitionsFromStore(ctx context.Context) ([]Trigger, int64, error) {
	records, err := m.triggerResources.List(ctx, m.resourceActor, resources.ResourceFilter{Kind: TriggerResourceKind})
	if err != nil {
		return nil, 0, err
	}

	triggers := make([]Trigger, 0, len(records))
	var revision int64
	for _, record := range records {
		revision = max(revision, record.Version)
		trigger := cloneTrigger(record.Spec)
		trigger.ID = strings.TrimSpace(record.ID)
		trigger.CreatedAt = record.CreatedAt.UTC()
		trigger.UpdatedAt = record.UpdatedAt.UTC()
		if strings.EqualFold(strings.TrimSpace(trigger.Event), "webhook") &&
			strings.TrimSpace(trigger.WebhookID) == "" {
			trigger.WebhookID = stableConfigID("wbh", trigger.ID)
		}
		triggers = append(triggers, trigger)
	}
	sortTriggers(triggers)
	return triggers, revision, nil
}

func (m *Manager) triggerResourceReconcile(ctx context.Context, kind resources.ResourceKind) error {
	if m == nil || m.resourceTrigger == nil {
		return nil
	}
	return m.resourceTrigger(ctx, kind, resources.ReconcileReasonWrite)
}

func (m *Manager) ReconcileProfileAutomations(ctx context.Context, profileID string) error {
	if m.resourceDefinitionsEnabled() {
		if err := m.applyJobResourcesFromStore(ctx); err != nil {
			return err
		}
		if err := m.applyTriggerResourcesFromStore(ctx); err != nil {
			return err
		}
	}
	m.resourceOverlayMu.Lock()
	defer m.resourceOverlayMu.Unlock()
	jobs, err := m.Jobs(ctx)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if job.ProfileID == profileID {
			if err := m.applyJobToRuntime(ctx, job); err != nil {
				return err
			}
		}
	}
	triggers, err := m.Triggers(ctx)
	if err != nil {
		return err
	}
	for _, trigger := range triggers {
		if trigger.ProfileID == profileID {
			if err := m.applyTriggerToRuntime(trigger); err != nil {
				return err
			}
		}
	}
	return nil
}
