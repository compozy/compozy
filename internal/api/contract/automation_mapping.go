package contract

import (
	"errors"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
)

// AutomationJobFromCreateRequest converts the shared create payload into the canonical automation job
// model. The caller sets the profile and, when it accepts workspace references, the workspace ID.
func AutomationJobFromCreateRequest(req CreateJobRequest) automationpkg.Job {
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
		Precheck:            req.Precheck,
		TargetInstanceScope: strings.TrimSpace(req.TargetInstanceScope),
		ExpiresAt:           req.ExpiresAt,
		ActionID:            req.ActionID,
		DeliveryMode:        req.DeliveryMode,
		RequiredReads:       req.RequiredReads,
		RespectQuietWindow:  req.RespectQuietWindow,
		Scope:               req.Scope.Normalize(),
		Name:                strings.TrimSpace(req.Name),
		TargetKind:          req.TargetKind,
		AgentName:           strings.TrimSpace(req.AgentName),
		WorkspaceID:         strings.TrimSpace(req.WorkspaceID),
		Prompt:              strings.TrimSpace(req.Prompt),
		Schedule:            &schedule,
		Task:                cloneJobTaskConfig(req.Task),
		LoopTarget:          cloneLoopTarget(req.LoopTarget),
		Enabled:             enabled,
		Retry:               retry,
		FireLimit:           fireLimit,
		FailureLimit:        failureLimit,
		Source:              automationpkg.JobSourceDynamic,
	}
}

// ApplyAutomationJobPatch applies the shared patch payload to an automation job model.
func ApplyAutomationJobPatch(current automationpkg.Job, req UpdateJobRequest) (automationpkg.Job, error) {
	next := current
	if req.ClearPrecheck && req.Precheck != nil {
		return automationpkg.Job{}, errors.New("use either precheck or clear_precheck")
	}
	if req.ClearPrecheck || req.Precheck != nil {
		next.Precheck = req.Precheck
	}
	if req.TargetInstanceScope != nil {
		next.TargetInstanceScope = strings.TrimSpace(*req.TargetInstanceScope)
	}
	if req.ExpiresAt != nil && req.ClearExpiresAt {
		return automationpkg.Job{}, automationpkg.ErrInvalidExpiresAt
	}
	if req.ClearExpiresAt || req.ExpiresAt != nil {
		next.ExpiresAt = req.ExpiresAt
	}
	applyAutomationDeliveryPatch(&next, &req)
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
		next.Task = cloneJobTaskConfig(req.Task)
	}
	if req.LoopTarget != nil {
		next.LoopTarget = cloneLoopTarget(req.LoopTarget)
	}
	if req.LoopInputCommand != nil {
		if next.LoopTarget == nil {
			return automationpkg.Job{}, errors.New("loop_input_command requires a Loop target job")
		}
		target := cloneLoopTarget(next.LoopTarget)
		target.InputCommand = strings.TrimSpace(*req.LoopInputCommand)
		next.LoopTarget = target
	}
	applyAutomationJobPolicyPatch(&next, &req)
	if err := automationpkg.ValidateImmutableJobTarget(current, next); err != nil {
		return automationpkg.Job{}, err
	}
	return next, nil
}

func applyAutomationDeliveryPatch(next *automationpkg.Job, req *UpdateJobRequest) {
	if req.ActionID != nil {
		next.ActionID = *req.ActionID
		next.ActionLinkedBy = ""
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
}

func applyAutomationJobPolicyPatch(next *automationpkg.Job, req *UpdateJobRequest) {
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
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

// ValidateAutomationManagedJobUpdate accepts only an enabled update for a job that config.toml or an
// extension package manages.
func ValidateAutomationManagedJobUpdate(req UpdateJobRequest) error {
	enabled := req.Enabled
	req.Enabled = nil
	if enabled == nil || req.HasChanges() {
		return errors.New("managed automation jobs only accept enabled updates")
	}
	return nil
}

// AutomationTriggerFromCreateRequest converts the shared create payload into the canonical automation
// trigger model. The caller sets the profile and, when it accepts workspace references, the workspace ID.
func AutomationTriggerFromCreateRequest(req CreateTriggerRequest) automationpkg.Trigger {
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
	if req.TemplateID != "" && req.Event == "" {
		req.Event = "source.changed"
	}
	return automationpkg.Trigger{
		FilterRules:         req.FilterRules,
		TemplateID:          req.TemplateID,
		TemplateConfig:      req.TemplateConfig,
		ActionID:            req.ActionID,
		DeliveryMode:        req.DeliveryMode,
		TargetInstanceScope: strings.TrimSpace(req.TargetInstanceScope),
		Scope:               req.Scope.Normalize(),
		Name:                strings.TrimSpace(req.Name),
		TargetKind:          req.TargetKind,
		AgentName:           strings.TrimSpace(req.AgentName),
		WorkspaceID:         strings.TrimSpace(req.WorkspaceID),
		Prompt:              strings.TrimSpace(req.Prompt),
		Event:               req.Event,
		Filter:              cloneTriggerFilter(req.Filter),
		LoopTarget:          cloneLoopTarget(req.LoopTarget),
		Enabled:             enabled,
		Retry:               retry,
		FireLimit:           fireLimit,
		Source:              automationpkg.JobSourceDynamic,
		WebhookID:           strings.TrimSpace(req.WebhookID),
		EndpointSlug:        strings.TrimSpace(req.EndpointSlug),
	}
}

// ApplyAutomationTriggerPatch applies the shared patch payload to an automation trigger model.
func ApplyAutomationTriggerPatch(
	current automationpkg.Trigger,
	req UpdateTriggerRequest,
) (automationpkg.Trigger, error) {
	if req.ActionID != nil && *req.ActionID != "" {
		return automationpkg.Trigger{}, automationpkg.ErrActionNeedsCheckMode
	}
	if req.DeliveryMode != nil {
		if err := automationpkg.ValidateTriggerDeliveryMode(*req.DeliveryMode); err != nil {
			return automationpkg.Trigger{}, err
		}
	}
	next := current
	if req.TargetInstanceScope != nil {
		next.TargetInstanceScope = strings.TrimSpace(*req.TargetInstanceScope)
	}
	if req.Name != nil {
		next.Name = strings.TrimSpace(*req.Name)
	}
	if req.Prompt != nil {
		next.Prompt = strings.TrimSpace(*req.Prompt)
	}
	applyTriggerSourcePatch(&next, req)
	if req.LoopTarget != nil {
		next.LoopTarget = cloneLoopTarget(req.LoopTarget)
	}
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	if req.Retry != nil {
		next.Retry = *req.Retry
	}
	if req.FireLimit != nil {
		next.FireLimit = *req.FireLimit
	}
	if err := automationpkg.ValidateImmutableTriggerTarget(current, next); err != nil {
		return automationpkg.Trigger{}, err
	}
	if err := automationpkg.ValidateTriggerEvent(next.Event, "trigger"); err != nil {
		return automationpkg.Trigger{}, err
	}
	applyTriggerWebhookPatch(&next, req)
	return next, nil
}

func applyTriggerSourcePatch(next *automationpkg.Trigger, req UpdateTriggerRequest) {
	if req.FilterRules != nil {
		next.FilterRules = *req.FilterRules
	}
	if req.TemplateID != nil {
		if next.TemplateID != *req.TemplateID {
			next.TemplateConfig = nil
		}
		next.TemplateID = *req.TemplateID
		if next.TemplateID != "" && req.Event == nil {
			next.Event = "source.changed"
		}
	}
	if len(req.TemplateConfig) > 0 {
		next.TemplateConfig = req.TemplateConfig
	}
	if req.Event != nil {
		next.Event = *req.Event
	}
	if req.Filter != nil {
		next.Filter = cloneTriggerFilter(req.Filter)
	}
}

// applyTriggerWebhookPatch drops the webhook identity when the trigger listens to another event.
func applyTriggerWebhookPatch(next *automationpkg.Trigger, req UpdateTriggerRequest) {
	webhook := strings.EqualFold(strings.TrimSpace(next.Event), "webhook")
	if req.WebhookID != nil {
		next.WebhookID = strings.TrimSpace(*req.WebhookID)
	} else if !webhook {
		next.WebhookID = ""
	}
	if req.EndpointSlug != nil {
		next.EndpointSlug = strings.TrimSpace(*req.EndpointSlug)
	} else if !webhook {
		next.EndpointSlug = ""
	}
	if !webhook {
		next.WebhookSecretRef = ""
	}
}

// ValidateAutomationManagedTriggerUpdate accepts only an enabled update for a trigger that config.toml
// or an extension package manages.
func ValidateAutomationManagedTriggerUpdate(req UpdateTriggerRequest) error {
	enabled := req.Enabled
	req.Enabled = nil
	if enabled == nil || req.HasChanges() {
		return errors.New("managed automation triggers only accept enabled updates")
	}
	return nil
}

// WebhookSecretWriteFromCreateRequest returns the write-only webhook secret of a create payload.
// The runtime reads a stored secret without surrounding whitespace, so the write trims it too.
func WebhookSecretWriteFromCreateRequest(req CreateTriggerRequest) automationpkg.WebhookSecretWrite {
	value := strings.TrimSpace(req.WebhookSecretValue)
	if value == "" {
		return automationpkg.WebhookSecretWrite{}
	}
	return automationpkg.WebhookSecretWrite{Value: &value}
}

// WebhookSecretWriteFromUpdateRequest returns the webhook secret mutation of a patch payload, or nil
// when the patch keeps the stored secret.
func WebhookSecretWriteFromUpdateRequest(req UpdateTriggerRequest) *automationpkg.WebhookSecretWrite {
	if req.WebhookSecretValue == nil {
		return nil
	}
	value := strings.TrimSpace(*req.WebhookSecretValue)
	return &automationpkg.WebhookSecretWrite{Value: &value}
}

func cloneJobTaskConfig(config *automationpkg.JobTaskConfig) *automationpkg.JobTaskConfig {
	if config == nil {
		return nil
	}
	cloned := *config
	cloned.Title = strings.TrimSpace(cloned.Title)
	cloned.Description = strings.TrimSpace(cloned.Description)
	if config.Owner != nil {
		owner := *config.Owner
		owner.Kind = strings.TrimSpace(owner.Kind)
		owner.Ref = strings.TrimSpace(owner.Ref)
		cloned.Owner = &owner
	}
	return &cloned
}
