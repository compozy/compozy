package model

import (
	"encoding/json/jsontext"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

// DefaultTimezone is the default schedule timezone used by automation config.
const DefaultTimezone = "UTC"

// DefaultMaxConcurrentJobs is the default global automation concurrency limit.
const DefaultMaxConcurrentJobs = 5

// Scope identifies the visibility boundary of an automation resource.
type Scope string

// Normalize translates public User aliases into the persisted scope.
func (s Scope) Normalize() Scope {
	value := Scope(strings.TrimSpace(string(s)))
	if value == "user" || value == workspaceaccess.UserSelector {
		return AutomationScopeGlobal
	}
	return value
}

const (
	// AutomationScopeGlobal targets daemon-wide automation without a workspace binding.
	AutomationScopeGlobal Scope = "global"
	// AutomationScopeWorkspace targets automation bound to a specific workspace.
	AutomationScopeWorkspace Scope = "workspace"
)

// JobSource identifies where a job or trigger definition originated.
type JobSource string

const (
	// JobSourceConfig identifies a TOML-backed automation definition.
	JobSourceConfig JobSource = "config"
	// JobSourcePackage identifies a definition managed by an extension package.
	JobSourcePackage JobSource = "package"
	// JobSourceDynamic identifies a runtime-created automation definition.
	JobSourceDynamic JobSource = "dynamic"
)

// TargetKind identifies which runtime primitive an automation delegates to.
type TargetKind string

const (
	// TargetKindAgent starts the existing agent-session automation path.
	TargetKindAgent TargetKind = "agent"
	// TargetKindLoop starts a declared Loop through loop.Service.Start.
	TargetKindLoop          TargetKind = "loop"
	TargetKindAgentInstance TargetKind = "agent_instance"
	// TargetKindRetired marks a preserved, inert automation targeting a permanently retired surface (such as job.task).
	TargetKindRetired TargetKind = "retired_target"
)

// ScheduleMode identifies how a scheduled job determines its next fire time.
type ScheduleMode string

const (
	// ScheduleModeCron evaluates a cron expression.
	ScheduleModeCron ScheduleMode = "cron"
	// ScheduleModeEvery evaluates a Go duration interval.
	ScheduleModeEvery ScheduleMode = "every"
	// ScheduleModeAt evaluates a one-shot RFC3339 timestamp.
	ScheduleModeAt ScheduleMode = "at"
)

// RetryStrategy identifies how failed runs should be retried.
type RetryStrategy string

const (
	// RetryStrategyNone disables retries after a failed run.
	RetryStrategyNone RetryStrategy = "none"
	// RetryStrategyBackoff retries failed runs with exponential backoff.
	RetryStrategyBackoff RetryStrategy = "backoff"
)

// RunStatus identifies the current lifecycle state of an automation run.
type RunStatus string

const (
	// RunScheduled reports a run that has been accepted but not yet started.
	RunScheduled RunStatus = "scheduled"
	// RunRunning reports a run that is actively dispatching or executing.
	RunRunning RunStatus = "running"
	// RunDelegated reports an automation activation that delegated execution into the task domain.
	RunDelegated RunStatus = "delegated"
	// RunCompleted reports a run that finished successfully.
	RunCompleted RunStatus = "completed"
	// RunFailed reports a run that finished with an error.
	RunFailed RunStatus = "failed"
	// RunCancelled reports a run that was canceled before completion.
	RunCancelled RunStatus = "canceled"
)

// SchedulerCatchUpPolicy identifies how missed scheduled fires are reconciled
// after daemon downtime.
type SchedulerCatchUpPolicy string

const (
	// SchedulerCatchUpPolicySkipMissed dispatches the latest missed fire within
	// grace and otherwise advances after recording a durable skip.
	SchedulerCatchUpPolicySkipMissed SchedulerCatchUpPolicy = "skip_missed"
	// SchedulerCatchUpPolicyCoalesce dispatches one fire for the most recent missed instant.
	SchedulerCatchUpPolicyCoalesce SchedulerCatchUpPolicy = "coalesce"
	// SchedulerCatchUpPolicyReplay dispatches missed instants chronologically.
	SchedulerCatchUpPolicyReplay SchedulerCatchUpPolicy = "replay"
	// SchedulerCatchUpPolicyRunOnce dispatches only the latest missed instant.
	SchedulerCatchUpPolicyRunOnce SchedulerCatchUpPolicy = "run_once_on_catchup"
)

// SchedulerSkipReason identifies why a scheduled fire advanced without dispatch.
type SchedulerSkipReason string

const (
	// SchedulerSkipReasonGraceExceeded reports a missed fire outside its grace window.
	SchedulerSkipReasonGraceExceeded SchedulerSkipReason = "misfire_grace_exceeded"
	// SchedulerSkipReasonSelfOverlap reports that the same job still has an active prior run.
	SchedulerSkipReasonSelfOverlap    SchedulerSkipReason = "self_overlap"
	SchedulerSkipReasonSignInRequired SchedulerSkipReason = "sign_in_required"
	// SchedulerSkipReasonMetadataKey is the automation-run metadata key for durable skip evidence.
	SchedulerSkipReasonMetadataKey = "reason"
)

// ActivationSource identifies which ingress path produced an activation envelope.
type ActivationSource string

const (
	// ActivationSourceObserver identifies observer-backed trigger ingress.
	ActivationSourceObserver ActivationSource = "observer"
	// ActivationSourceHook identifies hook-backed trigger ingress.
	ActivationSourceHook ActivationSource = "hook"
	// ActivationSourceWebhook identifies external webhook ingress.
	ActivationSourceWebhook ActivationSource = "webhook"
	// ActivationSourceExtension identifies extension-provided ingress.
	ActivationSourceExtension ActivationSource = "extension"
)

// JobTaskOwnership preserves historical job.task owner metadata on decode without importing internal/task.
type JobTaskOwnership struct {
	Kind string `json:"kind,omitempty" toml:"kind,omitempty"`
	Ref  string `json:"ref,omitempty"  toml:"ref,omitempty"`
}

// JobTaskConfig preserves historical direct automation-to-task config for load-time retirement decoding.
type JobTaskConfig struct {
	Title       string            `json:"title,omitempty"       toml:"title,omitempty"`
	Description string            `json:"description,omitempty" toml:"description,omitempty"`
	Owner       *JobTaskOwnership `json:"owner,omitempty"       toml:"owner,omitempty"`
}

// LoopTarget configures an automation fire to start a Loop instead of an agent session.
type LoopTarget struct {
	WorkspaceID string `json:"workspace_id" toml:"workspace_id"`

	LoopName string `json:"loop_name" toml:"loop_name"`

	Inputs map[string]any `json:"inputs,omitempty" toml:"inputs,omitempty"`

	InputMapping map[string]string `json:"input_mapping,omitempty" toml:"input_mapping,omitempty"`

	// InputCommand resolves Loop inputs at each fire instead of only using the static Inputs.
	// The daemon runs it in the target workspace and parses key=value lines from stdout.
	InputCommand string `json:"input_command,omitempty" toml:"input_command,omitempty"`
}

// Job is the canonical scheduled automation definition used by runtime and storage layers.
type Job struct {
	Precheck            *Precheck          `json:"precheck,omitempty"`
	ActionLinkedBy      string             `json:"action_linked_by,omitempty"`
	AuthoredBy          string             `json:"authored_by,omitempty"`
	AuthorLevel         string             `json:"author_level,omitempty"`
	AuthorInstanceID    string             `json:"-"`
	AuthorWordsJSON     string             `json:"-"`
	Warning             string             `json:"warning,omitempty"`
	TargetInstanceScope string             `json:"target_instance_scope,omitempty"`
	ExpiresAt           *time.Time         `json:"expires_at,omitempty"`
	ActionID            string             `json:"action_id,omitempty"`
	DeliveryMode        string             `json:"delivery_mode,omitempty"`
	RequiredReads       []RequiredReadSpec `json:"required_reads,omitempty"`
	RespectQuietWindow  *bool              `json:"respect_quiet_window,omitempty"`
	LastReadStatus      *JobReadStatus     `json:"-"`
	GrantCeiling        string             `json:"grant_ceiling"`
	ID                  string             `json:"id"`
	ProfileID           string             `json:"profile_id"`
	Scope               Scope              `json:"scope"`
	Name                string             `json:"name"`
	TargetKind          TargetKind         `json:"target_kind"`
	AgentName           string             `json:"agent_name"`
	WorkspaceID         string             `json:"workspace_id,omitempty"`
	Prompt              string             `json:"prompt"`
	Schedule            *ScheduleSpec      `json:"schedule,omitempty"`
	Task                *JobTaskConfig     `json:"task,omitempty"`
	RetiredTarget       bool               `json:"retired_target,omitempty"`
	LoopTarget          *LoopTarget        `json:"loop_target,omitempty"`
	Enabled             bool               `json:"enabled"`
	Retry               RetryConfig        `json:"retry"`
	FireLimit           FireLimitConfig    `json:"fire_limit"`
	// FailureLimit pauses the job after this many failed scheduled runs in sequence. Zero never pauses it.
	FailureLimit int       `json:"failure_limit,omitempty"`
	Source       JobSource `json:"source"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ScheduleSpec describes how a job should be scheduled.
type ScheduleSpec struct {
	Timezone            string                 `json:"timezone,omitempty"              toml:"timezone,omitempty"`
	Mode                ScheduleMode           `json:"mode"                            toml:"mode"`
	Expr                string                 `json:"expr,omitempty"                  toml:"expr,omitempty"`
	Interval            string                 `json:"interval,omitempty"              toml:"interval,omitempty"`
	Time                string                 `json:"time,omitempty"                  toml:"time,omitempty"`
	CatchUpPolicy       SchedulerCatchUpPolicy `json:"catch_up_policy,omitempty"       toml:"catch_up_policy,omitempty"`
	MisfireGraceSeconds int                    `json:"misfire_grace_seconds,omitempty" toml:"misfire_grace_seconds,omitempty"`
}

// Trigger is the canonical event-driven automation definition used by runtime and storage layers.
type Trigger struct {
	DisabledReason      string            `json:"-"`
	FilterRules         []FilterRule      `json:"filter_rules,omitempty"`
	TemplateID          string            `json:"template_id,omitempty"`
	TemplateConfig      jsontext.Value    `json:"template_config,omitempty"`
	ActionID            string            `json:"action_id,omitempty"`
	DeliveryMode        string            `json:"delivery_mode,omitempty"`
	TargetInstanceScope string            `json:"target_instance_scope,omitempty"`
	GrantCeiling        string            `json:"grant_ceiling"`
	ID                  string            `json:"id"`
	ProfileID           string            `json:"profile_id"`
	Scope               Scope             `json:"scope"`
	Name                string            `json:"name"`
	TargetKind          TargetKind        `json:"target_kind"`
	AgentName           string            `json:"agent_name"`
	WorkspaceID         string            `json:"workspace_id,omitempty"`
	Prompt              string            `json:"prompt"`
	Event               string            `json:"event"`
	Filter              map[string]string `json:"filter,omitempty"`
	LoopTarget          *LoopTarget       `json:"loop_target,omitzero"`
	Enabled             bool              `json:"enabled"`
	Retry               RetryConfig       `json:"retry"`
	FireLimit           FireLimitConfig   `json:"fire_limit"`
	Source              JobSource         `json:"source"`
	WebhookID           string            `json:"webhook_id,omitempty"`
	EndpointSlug        string            `json:"endpoint_slug,omitempty"`
	WebhookSecretRef    string            `json:"webhook_secret_ref,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
	UpdatedAt           time.Time         `json:"updated_at"`
}

// RetryConfig defines retry behavior for a failed automation run.
type RetryConfig struct {
	Strategy   RetryStrategy `json:"strategy"    toml:"strategy"`
	MaxRetries int           `json:"max_retries" toml:"max_retries"`
	BaseDelay  string        `json:"base_delay"  toml:"base_delay"`
}

// FireLimitConfig caps how often a job or trigger may fire within a rolling window.
type FireLimitConfig struct {
	Max    int    `json:"max"    toml:"max"`
	Window string `json:"window" toml:"window"`
}

// Run records the execution state of a single automation fire.
type Run struct {
	QuietCount      int            `json:"quiet_count,omitzero"`
	QuietSince      time.Time      `json:"quiet_since,omitzero"`
	PrecheckResult  string         `json:"precheck_result,omitempty"`
	ChangeCount     int            `json:"change_count,omitzero"`
	QueueSessionID  string         `json:"-"`
	QueueMessageID  string         `json:"-"`
	TurnID          string         `json:"-"`
	WorkspaceID     *string        `json:"workspace_id,omitempty"`
	Attribution     string         `json:"attribution"`
	ID              string         `json:"id"`
	ProfileID       string         `json:"profile_id,omitempty"`
	JobID           string         `json:"job_id,omitempty"`
	TriggerID       string         `json:"trigger_id,omitempty"`
	SessionID       string         `json:"session_id,omitempty"`
	TaskID          string         `json:"task_id,omitempty"`
	TaskRunID       string         `json:"task_run_id,omitempty"`
	LoopRunID       string         `json:"loop_run_id,omitempty"`
	FireID          string         `json:"fire_id,omitempty"`
	Status          RunStatus      `json:"status"`
	Attempt         int            `json:"attempt"`
	ScheduledAt     *time.Time     `json:"scheduled_at,omitempty"`
	StartedAt       *time.Time     `json:"started_at,omitempty"`
	EndedAt         *time.Time     `json:"ended_at,omitempty"`
	Error           string         `json:"error,omitempty"`
	DeliveryError   string         `json:"delivery_error,omitempty"`
	DeliveryErrorAt *time.Time     `json:"delivery_error_at,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
}

// ActivationEnvelope is the normalized trigger input regardless of source.
type ActivationEnvelope struct {
	// InitiatingAutomationID comes from the session owner. A public event cannot supply it.
	InitiatingAutomationID string           `json:"-"`
	Kind                   string           `json:"kind"`
	Scope                  Scope            `json:"scope"`
	WorkspaceID            string           `json:"workspace_id,omitempty"`
	Source                 ActivationSource `json:"source"`
	Data                   map[string]any   `json:"data"`
}

// SchedulerState stores the durable scheduling cursor for one automation job.
type SchedulerState struct {
	HeldForSignIn             bool                   `json:"-"`
	DeferredUntil             *time.Time             `json:"deferred_until,omitempty"`
	JobID                     string                 `json:"job_id"`
	NextRunAt                 *time.Time             `json:"next_run_at,omitempty"`
	LastRunAt                 *time.Time             `json:"last_run_at,omitempty"`
	LastScheduledAt           *time.Time             `json:"last_scheduled_at,omitempty"`
	LastFireID                string                 `json:"last_fire_id,omitempty"`
	ScheduleHash              string                 `json:"schedule_hash,omitempty"`
	CatchUpPolicy             SchedulerCatchUpPolicy `json:"catch_up_policy"`
	MisfireGraceSeconds       int                    `json:"misfire_grace_seconds"`
	ConsecutiveResumeFailures int                    `json:"consecutive_resume_failures"`
	LastMisfireAt             *time.Time             `json:"last_misfire_at,omitempty"`
	MisfireCount              int                    `json:"misfire_count"`
	UpdatedAt                 time.Time              `json:"updated_at"`
}

// SchedulerClaim reserves one scheduled fire after the durable cursor has
// been advanced.
type SchedulerClaim struct {
	ActionID, ActionRevision string
	ActRevision              string
	WorkspaceID              string
	ProfileID                string
	JobID                    string
	RunID                    string
	FireID                   string
	ScheduledAt              time.Time
	NextRunAt                *time.Time
	ClaimedAt                time.Time
	ScheduleHash             string
	CatchUpPolicy            SchedulerCatchUpPolicy
	MisfireGraceSeconds      int
	CatchUp                  bool
	Misfire                  bool
	SkipReason               SchedulerSkipReason
}

// SchedulerClaimResult reports the state and pre-created run for one claimed
// scheduled fire.
type SchedulerClaimResult struct {
	State      SchedulerState
	Run        Run
	Skipped    bool
	SkipReason SchedulerSkipReason
}
