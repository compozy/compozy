package model

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/retired"
)

// ErrCodeAutomationTargetRetired is returned when a caller attempts to create or mutate
// an automation job targeting the retired job.task surface.
const ErrCodeAutomationTargetRetired = "automation_target_retired"

// ErrAutomationTargetRetired is the sentinel wrapped by RetiredAutomationTargetError.
var ErrAutomationTargetRetired = errors.New(ErrCodeAutomationTargetRetired)

// Phase 4 flip: set to true when internal/automation/dispatch_task* and task-backed
// automation tests are removed so Job.Validate rejects job.task on every write path.
const enforceRetiredTaskTargetOnValidate = false

var warnedRetiredAutomationJobs sync.Map

// RetiredAutomationTargetError reports a rejected write targeting a retired automation surface.
type RetiredAutomationTargetError struct {
	Target      string
	Replacement string
}

// Error returns a clear operator-facing message naming the removal release and replacement.
func (e *RetiredAutomationTargetError) Error() string {
	if e == nil {
		return ErrCodeAutomationTargetRetired
	}
	if strings.TrimSpace(e.Replacement) != "" {
		return fmt.Sprintf(
			"automation target %q was retired in %s; use an agent or %q target",
			e.Target,
			retired.RemovalVersion,
			e.Replacement,
		)
	}
	return fmt.Sprintf("automation target %q was retired in %s", e.Target, retired.RemovalVersion)
}

// Unwrap allows errors.Is(err, ErrAutomationTargetRetired).
func (e *RetiredAutomationTargetError) Unwrap() error {
	return ErrAutomationTargetRetired
}

// Code returns the structured public error code.
func (e *RetiredAutomationTargetError) Code() string {
	return ErrCodeAutomationTargetRetired
}

func newRetiredTaskTargetError() error {
	replacement, _ := retired.Lookup(retired.AutomationTarget, "task")
	return &RetiredAutomationTargetError{
		Target:      "task",
		Replacement: replacement,
	}
}

// IsRetiredTaskTarget reports whether a job references the permanently retired job.task target.
func (j Job) IsRetiredTaskTarget() bool {
	return j.Task != nil || j.RetiredTarget || j.TargetKind.Normalize() == TargetKindRetired
}

// MarkRetiredTaskTarget preserves a persisted job.task definition as an inert retired_target
// and emits one structured warning per owner per process.
func (j *Job) MarkRetiredTaskTarget(owner string) bool {
	if j == nil || !j.IsRetiredTaskTarget() {
		return false
	}
	j.RetiredTarget = true
	j.TargetKind = TargetKindRetired
	j.Enabled = false
	warnRetiredAutomationTargetOnce(owner)
	return true
}

// ApplyRetiredTaskTargetOnLoad marks a saved job.task definition as retired_target once
// task-backed automation dispatch is cut over.
func (j *Job) ApplyRetiredTaskTargetOnLoad(owner string) bool {
	if !enforceRetiredTaskTargetOnValidate {
		return false
	}
	return j.MarkRetiredTaskTarget(owner)
}

// ValidateForWrite enforces write-time rejection of retired job.task definitions across
// native tools, HTTP, and UDS even before Phase 4 flips Job.Validate.
func (j Job) ValidateForWrite(path string) error {
	if j.IsRetiredTaskTarget() {
		return newRetiredTaskTargetError()
	}
	return j.Validate(path)
}

// ValidateLoaded validates a persisted job definition while preserving saved job.task entries
// as inert retired_target records without failing load.
func (j Job) ValidateLoaded(path string) error {
	if !j.IsRetiredTaskTarget() {
		return j.Validate(path)
	}
	if strings.TrimSpace(j.Name) == "" {
		return errors.New(nestedPath(path, "name") + " is required")
	}
	if err := ValidateScopeBinding(j.Scope, j.WorkspaceID, path, "workspace_id"); err != nil {
		return err
	}
	if err := j.Source.Validate(nestedPath(path, "source")); err != nil {
		return err
	}
	if j.Schedule == nil {
		return errors.New(nestedPath(path, "schedule") + " is required")
	}
	if err := j.Schedule.Validate(nestedPath(path, "schedule")); err != nil {
		return err
	}
	if err := j.Retry.Validate(nestedPath(path, "retry")); err != nil {
		return err
	}
	return j.FireLimit.Validate(nestedPath(path, "fire_limit"))
}

func warnRetiredAutomationTargetOnce(owner string) {
	key := strings.TrimSpace(owner)
	if _, loaded := warnedRetiredAutomationJobs.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	replacement, _ := retired.Lookup(retired.AutomationTarget, "task")
	slog.Warn(
		"retired.reference_ignored",
		"owner", key,
		"surface", string(retired.AutomationTarget),
		"target", "task",
		"replacement", replacement,
	)
}
