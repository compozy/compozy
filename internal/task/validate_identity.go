package task

import (
	"encoding/json"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

// Validate reports whether the ownership value contains a supported kind and non-empty reference.
func (o Ownership) Validate(path string) error {
	if err := o.Kind.Validate(nestedPath(path, "kind")); err != nil {
		return err
	}
	if strings.TrimSpace(o.Ref) == "" {
		return fmt.Errorf("%w: %s is required", ErrValidation, nestedPath(path, "ref"))
	}
	return ValidateReferenceSize(o.Ref, nestedPath(path, "ref"))
}

// IsZero reports whether the ownership value is empty.
func (o Ownership) IsZero() bool {
	return o.Kind.Normalize() == "" && strings.TrimSpace(o.Ref) == ""
}

// Validate reports whether the task record contains the canonical persisted shape.
func (t Task) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return fmt.Errorf("%w: task.id is required", ErrValidation)
	}
	if strings.TrimSpace(t.ProfileID) == "" {
		return fmt.Errorf("%w: task.profile_id is required", ErrValidation)
	}
	if err := ValidateScopeBinding(t.Scope, t.WorkspaceID, "task", "workspace_id"); err != nil {
		return err
	}
	if strings.TrimSpace(t.ParentTaskID) != "" &&
		strings.TrimSpace(t.ParentTaskID) == strings.TrimSpace(t.ID) {
		return fmt.Errorf("%w: task.parent_task_id cannot equal task.id", ErrValidation)
	}
	if strings.TrimSpace(t.Title) == "" {
		return fmt.Errorf("%w: task.title is required", ErrValidation)
	}
	if err := t.Status.Validate("task.status"); err != nil {
		return err
	}
	if t.Status.Normalize() == TaskStatusDraft && !t.ClosedAt.IsZero() {
		return fmt.Errorf(
			"%w: task.closed_at must be empty while task.status is %q",
			ErrValidation,
			TaskStatusDraft,
		)
	}
	if err := normalizePriorityOrDefault(t.Priority).Validate("task.priority"); err != nil {
		return err
	}
	if err := validateTaskMaxAttempts(t.MaxAttempts, "task.max_attempts", true); err != nil {
		return err
	}
	if err := validateTaskApproval(t); err != nil {
		return err
	}
	if err := t.CreatedBy.Validate("task.created_by"); err != nil {
		return err
	}
	if err := validateNeedsAttention(t.NeedsAttention); err != nil {
		return err
	}
	if err := t.Origin.Validate("task.origin"); err != nil {
		return err
	}
	if t.Owner != nil {
		if err := t.Owner.Validate("task.owner"); err != nil {
			return err
		}
	}
	if err := ValidateMetadataSize(t.Metadata, "task.metadata"); err != nil {
		return err
	}
	return nil
}

func validateTaskApproval(task Task) error {
	policy := normalizeApprovalPolicyOrDefault(task.ApprovalPolicy)
	if err := policy.Validate("task.approval_policy"); err != nil {
		return err
	}
	state := normalizeApprovalStateOrDefault(policy, task.ApprovalState)
	if err := state.Validate("task.approval_state"); err != nil {
		return err
	}
	return ValidateApprovalSemantics(policy, state, "task")
}

func validateNeedsAttention(attention *NeedsAttention) error {
	if attention == nil {
		return nil
	}
	if strings.TrimSpace(attention.Reason) == "" {
		return fmt.Errorf("%w: task.needs_attention.reason is required", ErrValidation)
	}
	if attention.At.IsZero() {
		return fmt.Errorf("%w: task.needs_attention.at is required", ErrValidation)
	}
	if err := attention.By.Validate("task.needs_attention.by"); err != nil {
		return err
	}
	return nil
}

// Validate reports whether the dependency edge contains the canonical persisted shape.
func (d Dependency) Validate() error {
	if strings.TrimSpace(d.TaskID) == "" {
		return fmt.Errorf("%w: task_dependency.task_id is required", ErrValidation)
	}
	if err := ValidateReferenceSize(d.TaskID, "task_dependency.task_id"); err != nil {
		return err
	}
	if strings.TrimSpace(d.DependsOnTaskID) == "" {
		return fmt.Errorf("%w: task_dependency.depends_on_task_id is required", ErrValidation)
	}
	if err := ValidateReferenceSize(d.DependsOnTaskID, "task_dependency.depends_on_task_id"); err != nil {
		return err
	}
	if strings.TrimSpace(d.TaskID) == strings.TrimSpace(d.DependsOnTaskID) {
		return fmt.Errorf("%w: task_dependency cannot depend on itself", ErrValidation)
	}
	if err := d.Kind.Validate("task_dependency.kind"); err != nil {
		return err
	}
	return nil
}

// ValidateCapabilityIDs reports whether every capability identifier is safe for exact matching.
func ValidateCapabilityIDs(values []string, path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: capability path is required", ErrValidation)
	}
	seen := make(map[string]struct{}, len(values))
	for idx, raw := range values {
		value := strings.TrimSpace(raw)
		field := fmt.Sprintf("%s[%d]", path, idx)
		if value == "" {
			return fmt.Errorf("%w: %s is required", ErrValidation, field)
		}
		if len(value) > maxCapabilityIDLength {
			return fmt.Errorf(
				"%w: %s exceeds %d bytes",
				ErrValidation,
				field,
				maxCapabilityIDLength,
			)
		}
		if containsCapabilitySeparator(value) {
			return fmt.Errorf("%w: %s must not contain whitespace or commas", ErrValidation, field)
		}
		if _, ok := seen[value]; ok {
			return fmt.Errorf("%w: %s duplicates capability %q", ErrValidation, field, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func containsCapabilitySeparator(value string) bool {
	return strings.ContainsAny(value, " \t\r\n,")
}

// Phase 1-2 bridge: deleted with internal/task in Phase 3.
func hasRawClaimTokenField(raw json.RawMessage) bool {
	return actorpkg.HasRawClaimTokenField(raw)
}
