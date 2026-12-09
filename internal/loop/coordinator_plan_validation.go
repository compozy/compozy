package loop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	maxCoordinatorDetailsBytes = 16 * 1024
	maxCoordinatorMessageBytes = 4 * 1024
)

// Validate reports whether a coordinator completion plan is internally consistent.
func (p CoordinatorCompletionPlan) Validate(path string) error {
	if err := p.validateShape(path); err != nil {
		return err
	}
	if err := validateCoordinatorReferenceSize(p.Snapshot.LoopRunID, path+".snapshot.loop_run_id"); err != nil {
		return err
	}
	if p.PostReserveSnapshot != nil {
		if err := validateCoordinatorReferenceSize(
			p.PostReserveSnapshot.LoopRunID,
			path+".post_reserve_snapshot.loop_run_id",
		); err != nil {
			return err
		}
	}
	for idx, spec := range p.NodeCells {
		if err := spec.Validate(fmt.Sprintf("%s.node_cells[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.NodeExecutions {
		if err := spec.Validate(fmt.Sprintf("%s.node_executions[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.RunStops {
		if err := spec.Validate(fmt.Sprintf("%s.run_stops[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.ParentCloses {
		if err := spec.Validate(fmt.Sprintf("%s.parent_closes[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.LaneCancels {
		if err := spec.Validate(fmt.Sprintf("%s.lane_cancels[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.PostCommitWakes {
		if err := spec.Validate(fmt.Sprintf("%s.post_commit_wakes[%d]", path, idx)); err != nil {
			return err
		}
	}
	for idx, spec := range p.PostCommitTimers {
		if err := spec.Validate(fmt.Sprintf("%s.post_commit_timers[%d]", path, idx)); err != nil {
			return err
		}
	}
	if p.NextCoordinator != nil {
		if err := p.NextCoordinator.Validate(path + ".next_coordinator"); err != nil {
			return err
		}
	}
	if p.Terminal != nil {
		if err := p.Terminal.Validate(path + ".terminal"); err != nil {
			return err
		}
	}
	return nil
}

func (p CoordinatorCompletionPlan) validateShape(path string) error {
	if len(p.NodeExecutions) == 0 &&
		len(p.RunStops) == 0 &&
		p.NextCoordinator == nil &&
		p.Terminal == nil &&
		!p.Yield {
		return fmt.Errorf(
			"%w: %s must enqueue work, terminalize, or schedule a next coordinator",
			ErrValidation,
			path,
		)
	}
	if p.Yield && (len(p.NodeExecutions) > 0 ||
		len(p.RunStops) > 0 ||
		len(p.ParentCloses) > 0 ||
		len(p.LaneCancels) > 0 ||
		p.NextCoordinator != nil ||
		p.Terminal != nil) {
		return fmt.Errorf("%w: %s yield must not enqueue work or terminalize", ErrValidation, path)
	}
	return nil
}

func (s CoordinatorCellSpec) Validate(path string) error {
	if strings.TrimSpace(string(s.NodeID)) == "" || s.Generation < 1 || s.ItemIndex < 0 {
		return fmt.Errorf("%w: %s requires positive generation, node_id, and nonnegative item_index", ErrValidation, path)
	}
	if strings.TrimSpace(s.Label) == "" {
		return fmt.Errorf("%w: %s.label is required", ErrValidation, path)
	}
	if err := validateCoordinatorReferenceSize(s.CellID, path+".cell_id"); err != nil {
		return err
	}
	return validateCoordinatorMetadataJSON(s.Metadata, path+".metadata")
}

func (s CoordinatorEnqueueSpec) Validate(path string) error {
	kind := s.Kind.Normalize()
	if kind == "" {
		kind = execution.KindWorker
	}
	if !kind.Valid() {
		return fmt.Errorf("%w: %s.kind %q is invalid", ErrValidation, path, s.Kind)
	}
	if err := validateCoordinatorReferenceSize(s.ExecutionID, path+".execution_id"); err != nil {
		return err
	}
	if err := validateCoordinatorReferenceSize(s.LoopRunID, path+".loop_run_id"); err != nil {
		return err
	}
	if err := validateCoordinatorReferenceSize(s.IdempotencyKey, path+".idempotency_key"); err != nil {
		return err
	}
	if err := validateCoordinatorReferenceSize(s.DesignationGroupID, path+".designation_group_id"); err != nil {
		return err
	}
	if kind == execution.KindCoordinator {
		if strings.TrimSpace(s.LoopRunID) == "" {
			return fmt.Errorf("%w: %s.loop_run_id is required for coordinator executions", ErrValidation, path)
		}
		if s.Generation != nil || strings.TrimSpace(s.NodeID) != "" || s.ItemIndex != nil ||
			s.CellEpoch != 0 || s.GoalControlEpoch != nil {
			return fmt.Errorf("%w: %s coordinator execution must not carry cell identity", ErrValidation, path)
		}
	} else {
		if strings.TrimSpace(s.NodeID) == "" {
			return fmt.Errorf("%w: %s.node_id is required for action executions", ErrValidation, path)
		}
		if s.Generation == nil || *s.Generation < 1 {
			return fmt.Errorf("%w: %s.generation must be positive", ErrValidation, path)
		}
		if s.ItemIndex == nil || *s.ItemIndex < 0 {
			return fmt.Errorf("%w: %s.item_index must be nonnegative", ErrValidation, path)
		}
		if s.Attempt < 0 || s.CellEpoch < 0 {
			return fmt.Errorf("%w: %s attempt and cell_epoch must be nonnegative", ErrValidation, path)
		}
		if kind == execution.KindWorker && s.GoalControlEpoch != nil {
			return fmt.Errorf("%w: %s worker execution must not carry goal_control_epoch", ErrValidation, path)
		}
		if kind == execution.KindGoalSegment && (s.GoalControlEpoch == nil || *s.GoalControlEpoch < 1) {
			return fmt.Errorf("%w: %s.goal_control_epoch is required for goal segments", ErrValidation, path)
		}
	}
	return validateCoordinatorMetadataJSON(s.Metadata, path+".metadata")
}

func (s CoordinatorStopSpec) Validate(path string) error {
	if strings.TrimSpace(s.LoopRunID) == "" {
		return fmt.Errorf("%w: %s.loop_run_id is required", ErrValidation, path)
	}
	if err := validateCoordinatorReferenceSize(s.LoopRunID, path+".loop_run_id"); err != nil {
		return err
	}
	return nil
}

func (s CoordinatorParentCloseSpec) Validate(path string) error {
	if strings.TrimSpace(s.ParentLoopRunID) == "" || strings.TrimSpace(s.ChildLoopRunID) == "" ||
		strings.TrimSpace(s.Policy) == "" || strings.TrimSpace(s.ParentStatus) == "" {
		return fmt.Errorf("%w: %s has incomplete parent-close fields", ErrValidation, path)
	}
	return nil
}

func (s CoordinatorLaneCancelSpec) Validate(path string) error {
	if strings.TrimSpace(s.LoopRunID) == "" || strings.TrimSpace(s.NodeID) == "" || s.ItemIndex < 0 ||
		strings.TrimSpace(s.ReasonCode) == "" {
		return fmt.Errorf("%w: %s has incomplete lane-cancel fields", ErrValidation, path)
	}
	return nil
}

func (s CoordinatorWakeSpec) Validate(path string) error {
	if strings.TrimSpace(s.LoopRunID) == "" || strings.TrimSpace(s.IdempotencyKey) == "" {
		return fmt.Errorf("%w: %s requires loop_run_id and idempotency_key", ErrValidation, path)
	}
	return nil
}

func (s CoordinatorTimerSpec) Validate(path string) error {
	s = s.Normalize()
	if s.LoopRunID == "" || s.NodeID == "" || s.Generation < 1 || s.ItemIndex < 0 ||
		s.Attempt < 1 || s.IssuedEpoch < 1 || s.FireAt.IsZero() || s.IdempotencyKey == "" {
		return fmt.Errorf("%w: %s has incomplete retry timer identity", ErrValidation, path)
	}
	return nil
}

func (t CoordinatorTerminal) Validate(path string) error {
	if strings.TrimSpace(t.Status) == "" {
		return fmt.Errorf("%w: %s.status is required", ErrValidation, path)
	}
	if len(t.Message) > maxCoordinatorMessageBytes {
		return fmt.Errorf("%w: %s.message exceeds %d bytes", ErrValidation, path, maxCoordinatorMessageBytes)
	}
	if len(t.Details) > 0 {
		if len(t.Details) > maxCoordinatorDetailsBytes {
			return fmt.Errorf("%w: %s.details exceeds %d bytes", ErrValidation, path, maxCoordinatorDetailsBytes)
		}
		if !json.Valid(t.Details) {
			return fmt.Errorf("%w: %s.details must be valid JSON", ErrValidation, path)
		}
	}
	return nil
}

func validateCoordinatorMetadataJSON(raw json.RawMessage, path string) error {
	if len(raw) == 0 {
		return nil
	}
	if len(raw) > execution.MaxReservationMetadataBytes {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrValidation, path, execution.MaxReservationMetadataBytes)
	}
	if !json.Valid(raw) {
		return fmt.Errorf("%w: %s must contain valid JSON", ErrValidation, path)
	}
	if actor.HasRawClaimTokenField(raw) {
		return fmt.Errorf("%w: %s must not contain raw lease credentials", ErrValidation, path)
	}
	return nil
}

func validateCoordinatorReferenceSize(value string, path string) error {
	if len(value) > actor.MaxReferenceBytes {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrValidation, path, actor.MaxReferenceBytes)
	}
	return nil
}
