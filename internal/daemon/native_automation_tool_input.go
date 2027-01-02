package daemon

import (
	"encoding/json/jsontext"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"

	automationpkg "github.com/compozy/compozy/internal/automation"
)

type automationJobIDInput struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace,omitempty"`
}

type automationJobTriggerInput struct {
	automationJobIDInput
	Wait    bool   `json:"wait,omitempty"`
	Timeout string `json:"timeout,omitempty"`
}

type automationTriggerIDInput struct {
	TriggerID   string `json:"trigger_id"`
	WorkspaceID string `json:"workspace,omitempty"`
}

type automationRunIDInput struct {
	RunID       string `json:"run_id"`
	WorkspaceID string `json:"workspace,omitempty"`
}

type automationJobCreateInput struct {
	Precheck *automationpkg.Precheck `json:"precheck,omitzero"`

	TargetInstanceScope string                           `json:"target_instance_scope,omitempty"`
	ExpiresAt           *time.Time                       `json:"expires_at,omitempty"`
	ActionID            string                           `json:"action_id,omitempty"`
	DeliveryMode        string                           `json:"delivery_mode,omitempty"`
	RequiredReads       []automationpkg.RequiredReadSpec `json:"required_reads,omitempty"`
	RespectQuietWindow  *bool                            `json:"respect_quiet_window,omitempty"`
	TargetKind          automationpkg.TargetKind         `json:"target_kind,omitempty"`
	Scope               automationpkg.Scope              `json:"scope"`
	Name                string                           `json:"name"`
	AgentName           string                           `json:"agent_name"`
	WorkspaceID         string                           `json:"workspace,omitempty"`
	Prompt              string                           `json:"prompt"`
	Schedule            automationpkg.ScheduleSpec       `json:"schedule"`
	Task                *automationpkg.JobTaskConfig     `json:"task,omitzero"`
	Enabled             *bool                            `json:"enabled,omitzero"`
	Retry               *automationpkg.RetryConfig       `json:"retry,omitzero"`
	FireLimit           *automationpkg.FireLimitConfig   `json:"fire_limit,omitzero"`
	FailureLimit        *int                             `json:"failure_limit,omitzero"`
}

func (i automationJobCreateInput) request() contract.CreateJobRequest {
	return contract.CreateJobRequest{
		Precheck: i.Precheck,

		TargetInstanceScope: i.TargetInstanceScope,
		ExpiresAt:           i.ExpiresAt,
		ActionID:            i.ActionID,
		DeliveryMode:        i.DeliveryMode,
		RequiredReads:       i.RequiredReads,
		RespectQuietWindow:  i.RespectQuietWindow,
		TargetKind:          i.TargetKind,
		Scope:               i.Scope,
		Name:                i.Name,
		AgentName:           i.AgentName,
		WorkspaceID:         i.WorkspaceID,
		Prompt:              i.Prompt,
		Schedule:            i.Schedule,
		Task:                i.Task,
		Enabled:             i.Enabled,
		Retry:               i.Retry,
		FireLimit:           i.FireLimit,
		FailureLimit:        i.FailureLimit,
	}
}

type automationJobUpdateInput struct {
	Precheck      *automationpkg.Precheck `json:"precheck,omitzero"`
	ClearPrecheck bool                    `json:"clear_precheck,omitzero"`

	TargetInstanceScope *string                           `json:"target_instance_scope,omitempty"`
	ExpiresAt           *time.Time                        `json:"expires_at,omitempty"`
	ClearExpiresAt      bool                              `json:"clear_expires_at,omitempty"`
	ActionID            *string                           `json:"action_id,omitzero"`
	DeliveryMode        *string                           `json:"delivery_mode,omitempty"`
	RequiredReads       *[]automationpkg.RequiredReadSpec `json:"required_reads,omitempty"`
	RespectQuietWindow  *bool                             `json:"respect_quiet_window,omitempty"`
	JobID               string                            `json:"job_id"`
	WorkspaceID         string                            `json:"workspace,omitempty"`
	Name                *string                           `json:"name,omitzero"`
	Prompt              *string                           `json:"prompt,omitzero"`
	Schedule            *automationpkg.ScheduleSpec       `json:"schedule,omitzero"`
	Task                *automationpkg.JobTaskConfig      `json:"task,omitzero"`
	Enabled             *bool                             `json:"enabled,omitzero"`
	Retry               *automationpkg.RetryConfig        `json:"retry,omitzero"`
	FireLimit           *automationpkg.FireLimitConfig    `json:"fire_limit,omitzero"`
	FailureLimit        *int                              `json:"failure_limit,omitzero"`
}

func (i automationJobUpdateInput) request() contract.UpdateJobRequest {
	return contract.UpdateJobRequest{
		Precheck:      i.Precheck,
		ClearPrecheck: i.ClearPrecheck,

		TargetInstanceScope: i.TargetInstanceScope,
		ExpiresAt:           i.ExpiresAt,
		ActionID:            i.ActionID,
		DeliveryMode:        i.DeliveryMode,
		RequiredReads:       i.RequiredReads,
		RespectQuietWindow:  i.RespectQuietWindow,
		ClearExpiresAt:      i.ClearExpiresAt,
		Name:                i.Name,
		Prompt:              i.Prompt,
		Schedule:            i.Schedule,
		Task:                i.Task,
		Enabled:             i.Enabled,
		Retry:               i.Retry,
		FireLimit:           i.FireLimit,
		FailureLimit:        i.FailureLimit,
	}
}

type automationTriggerCreateInput struct {
	TemplateID     string                     `json:"template_id,omitzero"`
	TemplateConfig jsontext.Value             `json:"template_config,omitzero"`
	FilterRules    []automationpkg.FilterRule `json:"filter_rules,omitzero"`

	ActionID string `json:"action_id,omitempty"`

	DeliveryMode        string                         `json:"delivery_mode,omitempty"`
	TargetKind          automationpkg.TargetKind       `json:"target_kind,omitempty"`
	TargetInstanceScope string                         `json:"target_instance_scope,omitempty"`
	Scope               automationpkg.Scope            `json:"scope"`
	Name                string                         `json:"name"`
	AgentName           string                         `json:"agent_name"`
	WorkspaceID         string                         `json:"workspace,omitempty"`
	Prompt              string                         `json:"prompt"`
	Event               string                         `json:"event"`
	Filter              map[string]string              `json:"filter,omitempty"`
	Enabled             *bool                          `json:"enabled,omitzero"`
	Retry               *automationpkg.RetryConfig     `json:"retry,omitzero"`
	FireLimit           *automationpkg.FireLimitConfig `json:"fire_limit,omitzero"`
	WebhookID           string                         `json:"webhook_id,omitempty"`
	EndpointSlug        string                         `json:"endpoint_slug,omitempty"`
	WebhookSecretValue  *string                        `json:"webhook_secret_value,omitzero"`
}

func (i automationTriggerCreateInput) request() contract.CreateTriggerRequest {
	return contract.CreateTriggerRequest{
		TemplateID:     i.TemplateID,
		TemplateConfig: i.TemplateConfig,
		FilterRules:    i.FilterRules,

		ActionID:            i.ActionID,
		DeliveryMode:        i.DeliveryMode,
		TargetKind:          i.TargetKind,
		TargetInstanceScope: i.TargetInstanceScope,
		Scope:               i.Scope,
		Name:                i.Name,
		AgentName:           i.AgentName,
		WorkspaceID:         i.WorkspaceID,
		Prompt:              i.Prompt,
		Event:               i.Event,
		Filter:              i.Filter,
		Enabled:             i.Enabled,
		Retry:               i.Retry,
		FireLimit:           i.FireLimit,
		WebhookID:           i.WebhookID,
		EndpointSlug:        i.EndpointSlug,
	}
}

func (i automationTriggerCreateInput) webhookSecretWrite() automationpkg.WebhookSecretWrite {
	write := automationpkg.WebhookSecretWrite{}
	if i.WebhookSecretValue != nil {
		value := strings.TrimSpace(*i.WebhookSecretValue)
		write.Value = &value
	}
	return write
}

type automationTriggerUpdateInput struct {
	TemplateID     *string                     `json:"template_id,omitzero"`
	TemplateConfig jsontext.Value              `json:"template_config,omitzero"`
	FilterRules    *[]automationpkg.FilterRule `json:"filter_rules,omitzero"`

	ActionID *string `json:"action_id,omitzero"`

	DeliveryMode        *string                        `json:"delivery_mode,omitempty"`
	TargetInstanceScope *string                        `json:"target_instance_scope,omitzero"`
	TriggerID           string                         `json:"trigger_id"`
	WorkspaceID         string                         `json:"workspace,omitempty"`
	Name                *string                        `json:"name,omitzero"`
	Prompt              *string                        `json:"prompt,omitzero"`
	Event               *string                        `json:"event,omitzero"`
	Filter              map[string]string              `json:"filter,omitempty"`
	Enabled             *bool                          `json:"enabled,omitzero"`
	Retry               *automationpkg.RetryConfig     `json:"retry,omitzero"`
	FireLimit           *automationpkg.FireLimitConfig `json:"fire_limit,omitzero"`
	WebhookID           *string                        `json:"webhook_id,omitzero"`
	EndpointSlug        *string                        `json:"endpoint_slug,omitzero"`
	WebhookSecretValue  *string                        `json:"webhook_secret_value,omitzero"`
}

func (i automationTriggerUpdateInput) request() contract.UpdateTriggerRequest {
	return contract.UpdateTriggerRequest{
		TemplateID:     i.TemplateID,
		TemplateConfig: i.TemplateConfig,
		FilterRules:    i.FilterRules,

		ActionID:            i.ActionID,
		DeliveryMode:        i.DeliveryMode,
		TargetInstanceScope: i.TargetInstanceScope,
		Name:                i.Name,
		Prompt:              i.Prompt,
		Event:               i.Event,
		Filter:              i.Filter,
		Enabled:             i.Enabled,
		Retry:               i.Retry,
		FireLimit:           i.FireLimit,
		WebhookID:           i.WebhookID,
		EndpointSlug:        i.EndpointSlug,
		WebhookSecretValue:  i.WebhookSecretValue,
	}
}

func (i automationTriggerUpdateInput) webhookSecretWrite() *automationpkg.WebhookSecretWrite {
	if i.WebhookSecretValue == nil {
		return nil
	}
	return &automationpkg.WebhookSecretWrite{Value: new(strings.TrimSpace(*i.WebhookSecretValue))}
}
