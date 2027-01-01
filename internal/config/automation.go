package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/vault"
)

// AutomationConfig holds TOML-defined automation defaults, jobs, and triggers.
type AutomationConfig struct {
	Prechecks         AutomationPrechecks           `toml:"prechecks"`
	Enabled           bool                          `toml:"enabled"`
	Timezone          string                        `toml:"timezone,omitempty"`
	MaxConcurrentJobs int                           `toml:"max_concurrent_jobs"`
	DefaultFireLimit  automationpkg.FireLimitConfig `toml:"default_fire_limit"`
	Suggestions       AutomationSuggestionsConfig   `toml:"suggestions"`
	Jobs              []AutomationJob               `toml:"jobs,omitempty"`
	Triggers          []AutomationTrigger           `toml:"triggers,omitempty"`
}

// AutomationJob holds a config-defined scheduled job before workspace resolution.
type AutomationJob struct {
	Precheck            *AutomationJobPrecheck           `toml:"precheck,omitempty"`
	TargetInstanceScope string                           `toml:"target_instance_scope,omitempty"`
	ExpiresAt           string                           `toml:"expires_at,omitempty"`
	ActionID            string                           `toml:"action_id,omitempty"`
	DeliveryMode        string                           `toml:"delivery_mode,omitempty"`
	RequiredReads       []automationpkg.RequiredReadSpec `toml:"required_reads,omitempty"`
	RespectQuietWindow  *bool                            `toml:"respect_quiet_window,omitempty"`
	Scope               automationpkg.Scope              `toml:"scope"`
	Name                string                           `toml:"name"`
	AgentName           string                           `toml:"agent"`
	Workspace           string                           `toml:"workspace,omitempty"`
	Prompt              string                           `toml:"prompt"`
	Schedule            automationpkg.ScheduleSpec       `toml:"schedule"`
	Task                *automationpkg.JobTaskConfig     `toml:"task,omitempty"`
	TargetKind          automationpkg.TargetKind         `toml:"target_kind,omitempty"`
	LoopTarget          *automationpkg.LoopTarget        `toml:"loop_target,omitempty"`
	Enabled             bool                             `toml:"enabled"`
	Retry               automationpkg.RetryConfig        `toml:"retry,omitempty"`
	FireLimit           automationpkg.FireLimitConfig    `toml:"fire_limit,omitempty"`
	FailureLimit        int                              `toml:"failure_limit,omitempty"`
	Source              automationpkg.JobSource          `toml:"-"`
}

// AutomationTrigger holds a config-defined trigger before workspace resolution.
type AutomationTrigger struct {
	TemplateID          string                        `toml:"template_id,omitempty"`
	TemplateConfig      map[string]any                `toml:"template_config,omitempty"`
	FilterRules         []automationpkg.FilterRule    `toml:"filter_rules,omitempty"`
	ActionID            string                        `toml:"action_id,omitempty"`
	DeliveryMode        string                        `toml:"delivery_mode,omitempty"`
	TargetInstanceScope string                        `toml:"target_instance_scope,omitempty"`
	Scope               automationpkg.Scope           `toml:"scope"`
	Name                string                        `toml:"name"`
	AgentName           string                        `toml:"agent"`
	Workspace           string                        `toml:"workspace,omitempty"`
	Prompt              string                        `toml:"prompt"`
	Event               string                        `toml:"event"`
	Filter              map[string]string             `toml:"filter,omitempty"`
	TargetKind          automationpkg.TargetKind      `toml:"target_kind,omitempty"`
	LoopTarget          *automationpkg.LoopTarget     `toml:"loop_target,omitempty"`
	Enabled             bool                          `toml:"enabled"`
	Retry               automationpkg.RetryConfig     `toml:"retry,omitempty"`
	FireLimit           automationpkg.FireLimitConfig `toml:"fire_limit,omitempty"`
	Source              automationpkg.JobSource       `toml:"-"`
	EndpointSlug        string                        `toml:"endpoint_slug,omitempty"`
	WebhookSecretRef    string                        `toml:"webhook_secret_ref,omitempty"`
}

type automationOverlay struct {
	Prechecks         *automationPrechecksOverlay    `toml:"prechecks"`
	Enabled           *bool                          `toml:"enabled"`
	Timezone          *string                        `toml:"timezone"`
	MaxConcurrentJobs *int                           `toml:"max_concurrent_jobs"`
	DefaultFireLimit  *automationpkg.FireLimitConfig `toml:"default_fire_limit"`
	Suggestions       *automationSuggestionsOverlay  `toml:"suggestions"`
	Jobs              []parsedAutomationJob          `toml:"jobs"`
	Triggers          []parsedAutomationTrigger      `toml:"triggers"`
}

type parsedAutomationJob struct {
	Precheck            *AutomationJobPrecheck           `toml:"precheck,omitempty"`
	TargetInstanceScope string                           `toml:"target_instance_scope,omitempty"`
	ExpiresAt           string                           `toml:"expires_at,omitempty"`
	ActionID            string                           `toml:"action_id,omitempty"`
	DeliveryMode        string                           `toml:"delivery_mode,omitempty"`
	RequiredReads       []automationpkg.RequiredReadSpec `toml:"required_reads,omitempty"`
	RespectQuietWindow  *bool                            `toml:"respect_quiet_window,omitempty"`
	Scope               automationpkg.Scope              `toml:"scope"`
	Name                string                           `toml:"name"`
	AgentName           string                           `toml:"agent"`
	Workspace           string                           `toml:"workspace"`
	Prompt              string                           `toml:"prompt"`
	Schedule            *automationpkg.ScheduleSpec      `toml:"schedule"`
	Task                *automationpkg.JobTaskConfig     `toml:"task"`
	TargetKind          automationpkg.TargetKind         `toml:"target_kind"`
	LoopTarget          *automationpkg.LoopTarget        `toml:"loop_target"`
	Enabled             *bool                            `toml:"enabled"`
	Retry               *automationpkg.RetryConfig       `toml:"retry"`
	FireLimit           *automationpkg.FireLimitConfig   `toml:"fire_limit"`
	FailureLimit        int                              `toml:"failure_limit"`
}

type parsedAutomationTrigger struct {
	TemplateID          string                         `toml:"template_id,omitempty"`
	TemplateConfig      map[string]any                 `toml:"template_config,omitempty"`
	FilterRules         []automationpkg.FilterRule     `toml:"filter_rules,omitempty"`
	ActionID            string                         `toml:"action_id,omitempty"`
	DeliveryMode        string                         `toml:"delivery_mode,omitempty"`
	TargetInstanceScope string                         `toml:"target_instance_scope,omitempty"`
	Scope               automationpkg.Scope            `toml:"scope"`
	Name                string                         `toml:"name"`
	AgentName           string                         `toml:"agent"`
	Workspace           string                         `toml:"workspace"`
	Prompt              string                         `toml:"prompt"`
	Event               string                         `toml:"event"`
	Filter              map[string]string              `toml:"filter"`
	TargetKind          automationpkg.TargetKind       `toml:"target_kind"`
	LoopTarget          *automationpkg.LoopTarget      `toml:"loop_target"`
	Enabled             *bool                          `toml:"enabled"`
	Retry               *automationpkg.RetryConfig     `toml:"retry"`
	FireLimit           *automationpkg.FireLimitConfig `toml:"fire_limit"`
	EndpointSlug        string                         `toml:"endpoint_slug"`
	WebhookSecretRef    string                         `toml:"webhook_secret_ref"`
}

// Validate ensures the automation config is internally consistent.
func (c AutomationConfig) Validate() error {
	return c.validateWithEnv(processEnvLookup)
}

func (c AutomationConfig) validateWithEnv(lookup envLookup) error {
	if err := ValidateTimezone(configAutomationTimezonePath, c.Timezone); err != nil {
		return err
	}
	if c.Prechecks != (AutomationPrechecks{}) {
		if err := c.Prechecks.Validate(); err != nil {
			return err
		}
	}
	if c.MaxConcurrentJobs <= 0 {
		return fmt.Errorf("automation.max_concurrent_jobs must be positive: %d", c.MaxConcurrentJobs)
	}
	if err := c.DefaultFireLimit.Validate("automation.default_fire_limit"); err != nil {
		return err
	}
	if err := c.Suggestions.validate("automation.suggestions"); err != nil {
		return err
	}

	for i, job := range c.Jobs {
		if err := job.Validate(fmt.Sprintf("automation.jobs[%d]", i)); err != nil {
			return err
		}
	}
	for i, trigger := range c.Triggers {
		if err := trigger.validateWithEnv(fmt.Sprintf("automation.triggers[%d]", i), lookup); err != nil {
			return err
		}
	}

	return nil
}

// Validate ensures the config-defined job is internally consistent before runtime resolution.
func (j AutomationJob) Validate(path string) error {
	if strings.TrimSpace(j.Name) == "" {
		return errors.New(path + ".name is required")
	}
	check, err := j.Precheck.Model()
	if err != nil {
		return err
	}
	if err := check.Validate(j.Workspace); err != nil {
		return err
	}
	if err := j.validateTarget(path); err != nil {
		return err
	}
	if err := automationpkg.ValidateScopeBinding(j.Scope, j.Workspace, path, "workspace"); err != nil {
		return err
	}
	if err := j.Source.Validate(path + ".source"); err != nil {
		return err
	}
	if err := j.Schedule.Validate(path + ".schedule"); err != nil {
		return err
	}
	if err := j.Retry.Validate(path + ".retry"); err != nil {
		return err
	}
	if err := j.FireLimit.Validate(path + ".fire_limit"); err != nil {
		return err
	}
	if j.Task != nil {
		if err := j.Task.Validate(path + ".task"); err != nil {
			return err
		}
		if j.Retry.Strategy != automationpkg.RetryStrategyNone {
			return fmt.Errorf(
				"%s.strategy must be %q when %s is configured",
				path+".retry",
				automationpkg.RetryStrategyNone,
				path+".task",
			)
		}
	}

	return nil
}

func (j AutomationJob) validateTarget(path string) error {
	targetKind := normalizeConfigAutomationTargetKind(j.TargetKind, j.LoopTarget)
	if err := targetKind.Validate(path + ".target_kind"); err != nil {
		return err
	}
	options := automationpkg.Job{
		Prompt:              j.Prompt,
		Scope:               j.Scope,
		WorkspaceID:         strings.TrimSpace(j.Workspace),
		TargetKind:          targetKind,
		Schedule:            &j.Schedule,
		TargetInstanceScope: j.TargetInstanceScope,
		ActionID:            j.ActionID,
		DeliveryMode:        j.DeliveryMode,
		RequiredReads:       j.RequiredReads,
		RespectQuietWindow:  j.RespectQuietWindow,
		FailureLimit:        j.FailureLimit,
	}
	if j.ExpiresAt != "" {
		expiry, err := automationpkg.ParseJobExpiry(j.ExpiresAt)
		if err != nil {
			return fmt.Errorf("%s.expires_at: %w", path, err)
		}
		options.ExpiresAt = expiry
	}
	if err := options.ValidateActionLink(); err != nil {
		return err
	}
	if err := options.ValidateResponsibility(path); err != nil {
		return err
	}
	if targetKind == automationpkg.TargetKindAgentInstance && j.Task != nil {
		return errors.New(path + ".task conflicts with agent_instance")
	}
	if targetKind == automationpkg.TargetKindAgent || targetKind == automationpkg.TargetKindAgentInstance {
		return j.validateAgentTarget(path)
	}
	return j.validateLoopTarget(path)
}

func (j AutomationJob) validateLoopTarget(path string) error {
	if j.LoopTarget == nil {
		return errors.New(path + ".loop_target is required when target_kind is \"loop\"")
	}
	if strings.TrimSpace(j.AgentName) != "" {
		return fmt.Errorf("%s.agent must be empty when target_kind is %q", path, automationpkg.TargetKindLoop)
	}
	if strings.TrimSpace(j.Prompt) != "" {
		return fmt.Errorf("%s.prompt must be empty when target_kind is %q", path, automationpkg.TargetKindLoop)
	}
	if j.Task != nil {
		return fmt.Errorf("%s.task must be empty when target_kind is %q", path, automationpkg.TargetKindLoop)
	}
	return validateConfigLoopTarget(j.LoopTarget, path+".loop_target", true)
}

// Validate ensures the config-defined trigger is internally consistent before runtime resolution.
func (t AutomationTrigger) Validate(path string) error {
	return t.validateWithEnv(path, processEnvLookup)
}

func (t AutomationTrigger) validateWithEnv(path string, _ envLookup) error {
	if t.ActionID != "" {
		return automationpkg.ErrActionNeedsCheckMode
	}
	if err := automationpkg.ValidateTriggerDeliveryMode(t.DeliveryMode); err != nil {
		return err
	}
	if strings.TrimSpace(t.Name) == "" {
		return errors.New(path + ".name is required")
	}
	targetKind, err := t.validateTarget(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(t.Event) == "" {
		return errors.New(path + ".event is required")
	}
	if err := automationpkg.ValidateTriggerEvent(t.Event, path); err != nil {
		return err
	}
	if err := automationpkg.ValidateScopeBinding(t.Scope, t.Workspace, path, "workspace"); err != nil {
		return err
	}
	if err := t.Source.Validate(path + ".source"); err != nil {
		return err
	}
	if err := t.Retry.Validate(path + ".retry"); err != nil {
		return err
	}
	if err := t.FireLimit.Validate(path + ".fire_limit"); err != nil {
		return err
	}
	if err := automationpkg.ValidateTriggerFilter(t.Filter, path+".filter"); err != nil {
		return err
	}
	if targetKind == automationpkg.TargetKindAgent ||
		(targetKind == automationpkg.TargetKindAgentInstance && strings.TrimSpace(t.Prompt) != "") {
		if err := automationpkg.ValidateTriggerPromptTemplate(t.Prompt); err != nil {
			return fmt.Errorf("%s.prompt is invalid: %w", path, err)
		}
	}

	return t.validateWebhookFields(path)
}

func (t AutomationTrigger) validateWebhookFields(path string) error {
	event := strings.TrimSpace(t.Event)
	if event == "webhook" {
		if strings.TrimSpace(t.EndpointSlug) == "" {
			return errors.New(path + ".endpoint_slug is required when event is \"webhook\"")
		}
		secretRef := strings.TrimSpace(t.WebhookSecretRef)
		if secretRef == "" {
			return errors.New(path + ".webhook_secret_ref is required when event is \"webhook\"")
		}
		if err := vault.ValidateRefNamespace(secretRef, "automation"); err != nil {
			return fmt.Errorf("%s.webhook_secret_ref is invalid: %w", path, err)
		}
		return nil
	}
	if strings.TrimSpace(t.EndpointSlug) != "" {
		return fmt.Errorf("%s.endpoint_slug must be empty when event is %q", path, event)
	}
	if strings.TrimSpace(t.WebhookSecretRef) != "" {
		return fmt.Errorf("%s.webhook_secret_ref must be empty when event is %q", path, event)
	}
	return nil
}

func (o automationOverlay) Apply(dst *AutomationConfig) error {
	if dst == nil {
		return errors.New("automation config is required")
	}

	if o.Enabled != nil {
		dst.Enabled = *o.Enabled
	}
	if o.Timezone != nil {
		dst.Timezone = *o.Timezone
	}
	o.Prechecks.apply(&dst.Prechecks)
	if o.MaxConcurrentJobs != nil {
		dst.MaxConcurrentJobs = *o.MaxConcurrentJobs
	}
	if o.DefaultFireLimit != nil {
		dst.DefaultFireLimit = *o.DefaultFireLimit
	}
	o.Suggestions.apply(&dst.Suggestions)

	for _, raw := range o.Jobs {
		dst.Jobs = append(dst.Jobs, raw.toAutomationJob(dst.DefaultFireLimit))
	}
	for _, raw := range o.Triggers {
		dst.Triggers = append(dst.Triggers, raw.toAutomationTrigger(dst.DefaultFireLimit))
	}

	return nil
}

// Remove this warning with automation-delivery-mode-default in v0.10.0.
var warnedDeliveryDefaults sync.Map

func (j parsedAutomationJob) toAutomationJob(defaultFireLimit automationpkg.FireLimitConfig) AutomationJob {
	if j.TargetKind.Normalize() == automationpkg.TargetKindAgentInstance && j.DeliveryMode == "" {
		key := [3]string{string(j.Scope), j.Workspace, j.Name}
		if _, warned := warnedDeliveryDefaults.LoadOrStore(key, struct{}{}); !warned {
			slog.Warn(
				`The default changes to "act" in v0.10.0. Set delivery_mode = "check" in config.toml to keep "check".`,
				"job",
				j.Name,
			)
		}
	}
	job := AutomationJob{
		Precheck:            j.Precheck,
		TargetInstanceScope: j.TargetInstanceScope,
		ExpiresAt:           j.ExpiresAt,
		ActionID:            j.ActionID,
		DeliveryMode:        j.DeliveryMode,
		RequiredReads:       j.RequiredReads,
		RespectQuietWindow:  j.RespectQuietWindow,
		Scope:               j.Scope,
		Name:                j.Name,
		AgentName:           j.AgentName,
		Workspace:           j.Workspace,
		Prompt:              j.Prompt,
		TargetKind:          j.TargetKind,
		LoopTarget:          cloneAutomationLoopTarget(j.LoopTarget),
		Enabled:             true,
		Retry:               automationpkg.DefaultRetryConfig(),
		FireLimit:           defaultFireLimit,
		FailureLimit:        j.FailureLimit,
		Source:              automationpkg.JobSourceConfig,
	}
	if j.Schedule != nil {
		job.Schedule = *j.Schedule
	}
	job.Task = cloneParsedJobTaskConfig(j.Task)
	if j.Enabled != nil {
		job.Enabled = *j.Enabled
	}
	if j.Retry != nil {
		job.Retry = *j.Retry
	}
	if j.FireLimit != nil {
		job.FireLimit = *j.FireLimit
	}

	return job
}

func cloneParsedJobTaskConfig(config *automationpkg.JobTaskConfig) *automationpkg.JobTaskConfig {
	if config == nil {
		return nil
	}
	cloned := *config
	if config.Owner != nil {
		cloned.Owner = new(*config.Owner)
	}
	return &cloned
}

func cloneAutomationLoopTarget(target *automationpkg.LoopTarget) *automationpkg.LoopTarget {
	if target == nil {
		return nil
	}
	cloned := *target
	cloned.Inputs = cloneConfigAnyMap(target.Inputs)
	cloned.InputMapping = mergeStringMaps(nil, target.InputMapping)
	return &cloned
}

func normalizeConfigAutomationTargetKind(
	kind automationpkg.TargetKind,
	target *automationpkg.LoopTarget,
) automationpkg.TargetKind {
	normalized := automationpkg.TargetKind(strings.TrimSpace(string(kind)))
	if normalized != "" {
		return normalized
	}
	if target != nil {
		return automationpkg.TargetKindLoop
	}
	return automationpkg.TargetKindAgent
}

func validateConfigLoopTarget(target *automationpkg.LoopTarget, path string, scheduleOnly bool) error {
	if target == nil {
		return errors.New(path + " is required")
	}
	if strings.TrimSpace(target.WorkspaceID) == "" {
		return errors.New(path + ".workspace_id is required")
	}
	if strings.TrimSpace(target.LoopName) == "" {
		return errors.New(path + ".loop_name is required")
	}
	for key := range target.Inputs {
		if strings.TrimSpace(key) == "" {
			return errors.New(path + ".inputs keys must be non-empty")
		}
	}
	if scheduleOnly && len(target.InputMapping) > 0 {
		return errors.New(path + ".input_mapping must be empty for scheduled loop targets")
	}
	if err := automationpkg.ValidateLoopTargetInputCommand(target.InputCommand, path+".input_command"); err != nil {
		return err
	}
	for key, value := range target.InputMapping {
		if strings.TrimSpace(key) == "" {
			return errors.New(path + ".input_mapping keys must be non-empty")
		}
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s.input_mapping[%q] is required", path, key)
		}
	}
	return nil
}
