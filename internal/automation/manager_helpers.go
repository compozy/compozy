package automation

import (
	"cmp"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	modelpkg "github.com/compozy/compozy/internal/automation/model"
)

func countEnabledJobs(jobs []Job) int {
	count := 0
	for _, job := range jobs {
		if job.Enabled {
			count++
		}
	}
	return count
}

func countEnabledTriggers(triggers []Trigger) int {
	count := 0
	for _, trigger := range triggers {
		if trigger.Enabled {
			count++
		}
	}
	return count
}

// automationIDPattern matches the job and trigger ids this package generates: dynamic `job-`/`trg-`
// ids (store.NewID) and configuration- or suggestion-derived ids (stableConfigID).
var automationIDPattern = regexp.MustCompile(`^(?:(?:job|trg)-[0-9a-f]{16}|(?:jobcfg|trgcfg|jobsug)_[0-9a-f]{16})$`)

// IsAutomationID reports whether value is a generated job or trigger id. Caller-authored ids are free
// text and do not match.
func IsAutomationID(value string) bool {
	return automationIDPattern.MatchString(value)
}

func configJobID(scope Scope, workspaceID string, name string) string {
	return stableConfigID("jobcfg", string(scope), workspaceID, name)
}

func configTriggerID(scope Scope, workspaceID string, name string) string {
	return stableConfigID("trgcfg", string(scope), workspaceID, name)
}

func configWebhookID(scope Scope, workspaceID string, name string) string {
	return stableConfigID("wbh", string(scope), workspaceID, name)
}

func stableConfigID(prefix string, parts ...string) string {
	return prefix + "_" + modelpkg.ConfigIDDigest(parts...)
}

func isPathLikeWorkspaceRef(ref string) bool {
	trimmedRef := strings.TrimSpace(ref)
	return filepath.IsAbs(trimmedRef) ||
		strings.HasPrefix(trimmedRef, ".") ||
		strings.HasPrefix(trimmedRef, "~") ||
		strings.ContainsAny(trimmedRef, `/\`)
}

func sameJobDefinition(left Job, right Job) bool {
	leftKind := targetKindOrDefault(left.TargetKind, left.LoopTarget)
	rightKind := targetKindOrDefault(right.TargetKind, right.LoopTarget)
	return left.ID == right.ID &&
		left.Scope == right.Scope &&
		left.Name == right.Name &&
		leftKind == rightKind &&
		left.AgentName == right.AgentName &&
		left.WorkspaceID == right.WorkspaceID &&
		left.Prompt == right.Prompt &&
		sameSchedule(left.Schedule, right.Schedule) &&
		samePrecheck(left.Precheck, right.Precheck) &&
		sameJobDelivery(&left, &right) &&
		sameJobTaskConfig(left.Task, right.Task) &&
		left.RetiredTarget == right.RetiredTarget &&
		sameLoopTarget(left.LoopTarget, right.LoopTarget) &&
		left.Enabled == right.Enabled &&
		sameJobLimits(left, right) &&
		left.Source == right.Source
}

func sameJobDelivery(left, right *Job) bool {
	return left.TargetInstanceScope == right.TargetInstanceScope &&
		left.ActionID == right.ActionID && left.ActionLinkedBy == right.ActionLinkedBy &&
		left.EffectiveDeliveryMode() == right.EffectiveDeliveryMode() &&
		left.AuthorInstanceID() == right.AuthorInstanceID() &&
		left.AuthoredBy == right.AuthoredBy &&
		left.AuthorLevel == right.AuthorLevel &&
		left.AuthorWordsJSON() == right.AuthorWordsJSON() && left.GrantCeiling == right.GrantCeiling &&
		left.RespectsQuietWindow() == right.RespectsQuietWindow() && left.SameExpiry(*right) &&
		slices.EqualFunc(left.RequiredReads, right.RequiredReads, sameRequiredRead)
}

func sameJobLimits(left Job, right Job) bool {
	return left.Retry == right.Retry &&
		left.FireLimit == right.FireLimit &&
		left.FailureLimit == right.FailureLimit
}

func sameRequiredRead(a, b RequiredReadSpec) bool {
	if a.ID != b.ID || a.Tool != b.Tool || !maps.Equal(a.ExpectedArgs, b.ExpectedArgs) {
		return false
	}
	if a.RequireComplete == nil || b.RequireComplete == nil {
		return a.RequireComplete == b.RequireComplete
	}
	return *a.RequireComplete == *b.RequireComplete
}

func sameTriggerDefinition(left Trigger, right Trigger) bool {
	leftKind := targetKindOrDefault(left.TargetKind, left.LoopTarget)
	rightKind := targetKindOrDefault(right.TargetKind, right.LoopTarget)
	return left.ID == right.ID &&
		left.Scope == right.Scope &&
		left.Name == right.Name &&
		leftKind == rightKind &&
		left.AgentName == right.AgentName &&
		left.WorkspaceID == right.WorkspaceID &&
		left.Prompt == right.Prompt &&
		left.Event == right.Event &&
		sameStringMap(left.Filter, right.Filter) &&
		sameRules(left.FilterRules, right.FilterRules) && left.TemplateID == right.TemplateID &&
		slices.Equal(left.TemplateConfig, right.TemplateConfig) &&
		sameLoopTarget(left.LoopTarget, right.LoopTarget) &&
		left.Enabled == right.Enabled &&
		left.Retry == right.Retry &&
		left.FireLimit == right.FireLimit &&
		left.Source == right.Source &&
		left.WebhookID == right.WebhookID &&
		left.EndpointSlug == right.EndpointSlug &&
		left.WebhookSecretRef == right.WebhookSecretRef
}

func sameSchedule(left *ScheduleSpec, right *ScheduleSpec) bool {
	switch {
	case left == nil && right == nil:
		return true
	case left == nil || right == nil:
		return false
	default:
		return *left == *right
	}
}

func sameStringMap(left map[string]string, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func scheduledJobStatesFromDurable(states []SchedulerState) []ScheduledJobState {
	scheduled := make([]ScheduledJobState, 0, len(states))
	for _, state := range states {
		scheduled = append(scheduled, stateFromDurableState(state, false))
	}
	slices.SortFunc(scheduled, func(a, b ScheduledJobState) int {
		return cmp.Compare(a.JobID, b.JobID)
	})
	return scheduled
}

func sortJobs(jobs []Job) {
	modelpkg.SortJobsForList(jobs)
}

func sortTriggers(triggers []Trigger) {
	modelpkg.SortTriggersForList(triggers)
}

// CloneJob returns a deep copy of a canonical automation job.
func CloneJob(job Job) Job {
	cloned := job
	if job.Precheck != nil {
		cloned.Precheck = new(*job.Precheck)
		cloned.Precheck.With = slices.Clone(job.Precheck.With)
		cloned.Precheck.Filter = cloneRules(job.Precheck.Filter)
	}
	cloned.RequiredReads = slices.Clone(job.RequiredReads)
	for i, rule := range cloned.RequiredReads {
		cloned.RequiredReads[i].ExpectedArgs = maps.Clone(rule.ExpectedArgs)
		if rule.RequireComplete != nil {
			cloned.RequiredReads[i].RequireComplete = new(*rule.RequireComplete)
		}
	}
	if job.ExpiresAt != nil {
		cloned.ExpiresAt = new(*job.ExpiresAt)
	}
	if job.RespectQuietWindow != nil {
		cloned.RespectQuietWindow = new(*job.RespectQuietWindow)
	}
	if job.Schedule != nil {
		cloned.Schedule = new(*job.Schedule)
	}
	cloned.Task = cloneJobTaskConfig(job.Task)
	cloned.LoopTarget = cloneLoopTarget(job.LoopTarget)
	return cloned
}

func cloneJob(job Job) Job {
	return CloneJob(job)
}

func cloneJobTaskConfig(config *JobTaskConfig) *JobTaskConfig {
	if config == nil {
		return nil
	}
	cloned := *config
	if config.Owner != nil {
		cloned.Owner = new(*config.Owner)
	}
	return &cloned
}

func sameJobTaskConfig(left *JobTaskConfig, right *JobTaskConfig) bool {
	switch {
	case left == nil && right == nil:
		return true
	case left == nil || right == nil:
		return false
	default:
		sameOwner := (left.Owner == nil && right.Owner == nil) ||
			(left.Owner != nil && right.Owner != nil && *left.Owner == *right.Owner)
		return left.Title == right.Title &&
			left.Description == right.Description &&
			sameOwner
	}
}

// CloneTrigger returns a deep copy of a canonical automation trigger.
func CloneTrigger(trigger Trigger) Trigger {
	cloned := trigger
	cloned.FilterRules = cloneRules(trigger.FilterRules)
	cloned.TemplateConfig = slices.Clone(trigger.TemplateConfig)
	cloned.Filter = cloneFilter(trigger.Filter)
	cloned.LoopTarget = cloneLoopTarget(trigger.LoopTarget)
	return cloned
}

func cloneTrigger(trigger Trigger) Trigger {
	return CloneTrigger(trigger)
}

func cloneFilter(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(source))
	maps.Copy(cloned, source)
	return cloned
}
