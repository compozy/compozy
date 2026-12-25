package core

import (
	"context"
	"errors"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

func updateAutomationJob(
	ctx context.Context,
	manager AutomationManager,
	current automationpkg.Job,
	req contract.UpdateJobRequest,
) (automationpkg.Job, error) {
	if current.Source == automationpkg.JobSourceConfig || current.Source == automationpkg.JobSourcePackage {
		if err := validateManagedJobUpdate(req); err != nil {
			return automationpkg.Job{}, NewAutomationValidationError(err)
		}
		return manager.SetJobEnabled(ctx, current.ID, *req.Enabled)
	}

	next, err := applyJobPatch(current, req)
	if err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	if err := next.Validate("job"); err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	if err := automationpkg.ValidateJobAgentName(next, "job"); err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	return manager.UpdateJob(ctx, next)
}

// AutomationJobFromCreateRequest converts the shared create payload into the
// canonical automation job model.
func AutomationJobFromCreateRequest(req contract.CreateJobRequest) automationpkg.Job {
	return jobFromCreateRequest(req)
}

func jobFromCreateRequest(req contract.CreateJobRequest) automationpkg.Job {
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	retry := automationpkg.DefaultRetryConfig()
	if req.Retry != nil {
		retry = *req.Retry
	}

	fireLimit := automationpkg.DefaultFireLimitConfig()
	if req.FireLimit != nil {
		fireLimit = *req.FireLimit
	}

	failureLimit := automationpkg.DefaultFailureLimit()
	if req.FailureLimit != nil {
		failureLimit = *req.FailureLimit
	}

	schedule := req.Schedule
	return automationpkg.Job{
		TargetInstanceScope: req.TargetInstanceScope, ExpiresAt: req.ExpiresAt,
		DeliveryMode: req.DeliveryMode, RequiredReads: req.RequiredReads, RespectQuietWindow: req.RespectQuietWindow,
		Scope:        req.Scope.Normalize(),
		Name:         strings.TrimSpace(req.Name),
		TargetKind:   req.TargetKind,
		AgentName:    strings.TrimSpace(req.AgentName),
		WorkspaceID:  strings.TrimSpace(req.WorkspaceID),
		Prompt:       strings.TrimSpace(req.Prompt),
		Schedule:     &schedule,
		Task:         cloneAutomationJobTaskConfig(req.Task),
		LoopTarget:   cloneAutomationLoopTarget(req.LoopTarget),
		Enabled:      enabled,
		Retry:        retry,
		FireLimit:    fireLimit,
		FailureLimit: failureLimit,
		Source:       automationpkg.JobSourceDynamic,
	}
}

// ApplyAutomationJobPatch applies the shared patch payload to an automation job model.
func ApplyAutomationJobPatch(
	current automationpkg.Job,
	req contract.UpdateJobRequest,
) (automationpkg.Job, error) {
	return applyJobPatch(current, req)
}

func applyJobPatch(current automationpkg.Job, req contract.UpdateJobRequest) (automationpkg.Job, error) {
	next := current
	if req.TargetInstanceScope != nil {
		next.TargetInstanceScope = strings.TrimSpace(*req.TargetInstanceScope)
	}
	if req.ExpiresAt != nil && req.ClearExpiresAt {
		return automationpkg.Job{}, automationpkg.ErrInvalidExpiresAt
	}
	if req.ClearExpiresAt || req.ExpiresAt != nil {
		next.ExpiresAt = req.ExpiresAt
	}
	if req.DeliveryMode != nil {
		next.DeliveryMode = *req.DeliveryMode
	}
	if req.RequiredReads != nil {
		next.RequiredReads = *req.RequiredReads
	}
	if req.RespectQuietWindow != nil {
		next.RespectQuietWindow = req.RespectQuietWindow
	}
	if req.Name != nil {
		next.Name = strings.TrimSpace(*req.Name)
	}
	if req.Prompt != nil {
		next.Prompt = strings.TrimSpace(*req.Prompt)
	}
	if req.Schedule != nil {
		schedule := *req.Schedule
		next.Schedule = &schedule
	}
	if req.Task != nil {
		next.Task = cloneAutomationJobTaskConfig(req.Task)
	}
	if req.LoopTarget != nil {
		next.LoopTarget = cloneAutomationLoopTarget(req.LoopTarget)
	}
	if req.LoopInputCommand != nil {
		if next.LoopTarget == nil {
			return automationpkg.Job{}, errors.New("loop_input_command requires a Loop target job")
		}
		target := cloneAutomationLoopTarget(next.LoopTarget)
		target.InputCommand = strings.TrimSpace(*req.LoopInputCommand)
		next.LoopTarget = target
	}
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	applyJobLimitPatch(&next, req)
	if err := automationpkg.ValidateImmutableJobTarget(current, next); err != nil {
		return automationpkg.Job{}, err
	}
	return next, nil
}

func applyJobLimitPatch(next *automationpkg.Job, req contract.UpdateJobRequest) {
	if req.Retry != nil {
		next.Retry = *req.Retry
	}
	if req.FireLimit != nil {
		next.FireLimit = *req.FireLimit
	}
	if req.FailureLimit != nil {
		next.FailureLimit = *req.FailureLimit
	}
}

// ValidateAutomationManagedJobUpdate enforces the managed job mutation policy.
func ValidateAutomationManagedJobUpdate(req contract.UpdateJobRequest) error {
	return validateManagedJobUpdate(req)
}

func validateManagedJobUpdate(req contract.UpdateJobRequest) error {
	enabled := req.Enabled
	req.Enabled = nil
	if enabled == nil || req.HasChanges() {
		return errors.New("managed automation jobs only accept enabled updates")
	}
	return nil
}
