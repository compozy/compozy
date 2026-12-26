package execution

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

const (
	MaxReservationMetadataBytes = 16 * 1024
	DefaultMaxAttempts          = 3
)

// Reservation describes immutable Loop execution ownership queued into loop_executions.
type Reservation struct {
	Key
	Kind                  Kind
	Generation            *int64
	NodeID                string
	ItemIndex             *int64
	Attempt               int64
	CellEpoch             int64
	GoalControlEpoch      *int64
	MaxAttempts           int64
	Priority              Priority
	Origin                actor.Origin
	IdempotencyKey        string
	Metadata              jsontext.Value
	QueuedAt              time.Time
	PreviousExecutionID   string
	WorktreeID            string
	ResolvedWorktreeMode  string
	ResolvedWorktreeRef   string
	DesignationGroupID    string
	RequiredCapabilities  []string
	PreferredCapabilities []string
	LoopName              string
	AgentName             string
}

// Reserved reports the committed execution identity and whether it matched an existing idempotency row.
type Reserved struct {
	Key
	Existing bool
}

func (r Reservation) Normalize() (Reservation, error) {
	key, err := r.Key.Normalize()
	if err != nil {
		return Reservation{}, err
	}
	if key.ReadScope.AllProfiles || !r.Kind.Valid() || r.QueuedAt.IsZero() {
		return Reservation{}, fmt.Errorf("%w: reservation requires one profile, a kind and queued time", ErrValidation)
	}
	r.Key = key
	r.NodeID = strings.TrimSpace(r.NodeID)
	r.LoopName = strings.TrimSpace(r.LoopName)
	r.AgentName = strings.TrimSpace(r.AgentName)
	if err := r.normalizeAttemptAndPriority(); err != nil {
		return Reservation{}, err
	}
	if err := r.validateKindCellIdentity(); err != nil {
		return Reservation{}, err
	}
	if err := r.normalizeOriginAndWorktree(); err != nil {
		return Reservation{}, err
	}
	r.QueuedAt = r.QueuedAt.UTC()
	r.RequiredCapabilities, err = normalizeReservationCapabilities(r.RequiredCapabilities)
	if err != nil {
		return Reservation{}, err
	}
	r.PreferredCapabilities, err = normalizeReservationCapabilities(r.PreferredCapabilities)
	if err != nil {
		return Reservation{}, err
	}
	return r, nil
}

func (r *Reservation) normalizeAttemptAndPriority() error {
	if r.Attempt == 0 {
		r.Attempt = 1
	}
	if r.Attempt < 1 || r.CellEpoch < 0 {
		return fmt.Errorf("%w: reservation attempt must be positive and epoch nonnegative", ErrValidation)
	}
	if r.MaxAttempts == 0 {
		r.MaxAttempts = DefaultMaxAttempts
	}
	if r.MaxAttempts < 1 || r.MaxAttempts > 10 {
		return fmt.Errorf("%w: reservation max_attempts must be between 1 and 10", ErrValidation)
	}
	if r.Priority == "" {
		r.Priority = DefaultPriority
	} else {
		r.Priority = r.Priority.Normalize()
	}
	if !r.Priority.Valid() {
		return fmt.Errorf("%w: invalid execution priority %q", ErrValidation, r.Priority)
	}
	return nil
}

func (r *Reservation) validateKindCellIdentity() error {
	if r.Kind == KindCoordinator {
		if r.Generation != nil || r.NodeID != "" || r.ItemIndex != nil || r.CellEpoch != 0 ||
			r.GoalControlEpoch != nil {
			return fmt.Errorf("%w: coordinator reservation must not carry cell identity", ErrValidation)
		}
		return nil
	}
	if r.Generation == nil || *r.Generation < 1 || r.NodeID == "" || r.ItemIndex == nil || *r.ItemIndex < 0 {
		return fmt.Errorf("%w: action reservation requires generation, node_id and item_index", ErrValidation)
	}
	if r.Kind == KindGoalSegment && (r.GoalControlEpoch == nil || *r.GoalControlEpoch < 1) {
		return fmt.Errorf("%w: goal segment reservation requires goal_control_epoch", ErrValidation)
	}
	if r.Kind == KindWorker && r.GoalControlEpoch != nil {
		return fmt.Errorf("%w: worker reservation must not carry goal_control_epoch", ErrValidation)
	}
	return nil
}

func (r *Reservation) normalizeOriginAndWorktree() error {
	r.Origin.Kind, r.Origin.Ref = r.Origin.Kind.Normalize(), strings.TrimSpace(r.Origin.Ref)
	if err := r.Origin.Validate("execution.origin"); err != nil {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	r.IdempotencyKey = strings.TrimSpace(r.IdempotencyKey)
	r.PreviousExecutionID = strings.TrimSpace(r.PreviousExecutionID)
	if r.PreviousExecutionID == r.ExecutionID {
		return fmt.Errorf("%w: execution cannot be its own predecessor", ErrValidation)
	}
	r.WorktreeID, r.ResolvedWorktreeRef = strings.TrimSpace(r.WorktreeID), strings.TrimSpace(r.ResolvedWorktreeRef)
	r.DesignationGroupID = strings.TrimSpace(r.DesignationGroupID)
	r.ResolvedWorktreeMode = strings.ToLower(strings.TrimSpace(r.ResolvedWorktreeMode))
	if r.ResolvedWorktreeMode == "" {
		r.ResolvedWorktreeMode = "none"
	}
	if r.ResolvedWorktreeMode != "none" && r.ResolvedWorktreeMode != "ref" && r.ResolvedWorktreeMode != "per_run" ||
		(r.ResolvedWorktreeMode == "ref") != (r.ResolvedWorktreeRef != "") ||
		len(r.ResolvedWorktreeRef) > 128 || strings.ContainsAny(r.ResolvedWorktreeRef, "\t\r\n") {
		return fmt.Errorf("%w: invalid resolved worktree policy", ErrValidation)
	}
	r.Metadata = bytes.TrimSpace(r.Metadata)
	if len(r.Metadata) > MaxReservationMetadataBytes {
		return ErrPayloadTooLarge
	}
	if len(r.Metadata) != 0 && !r.Metadata.IsValid() {
		return fmt.Errorf("%w: reservation metadata must contain valid JSON", ErrValidation)
	}
	if actor.HasRawClaimTokenField([]byte(r.Metadata)) ||
		actor.ContainsRawClaimToken(r.IdempotencyKey) ||
		actor.ContainsRawClaimToken(r.ExecutionID) {
		return fmt.Errorf("%w: reservation must not contain raw lease credentials", ErrValidation)
	}
	r.Metadata = bytes.Clone(r.Metadata)
	return nil
}

func normalizeReservationCapabilities(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 128 || strings.ContainsAny(value, " \t\r\n,") {
			return nil, fmt.Errorf("%w: invalid execution capability", ErrValidation)
		}
		if !seen[value] {
			result = append(result, value)
			seen[value] = true
		}
	}
	slices.Sort(result)
	return result, nil
}

// Reserve persists one new Loop execution row and dispatches loop.execution.enqueued post-commit
// when a fresh row was inserted.
func (s *Service) Reserve(
	ctx context.Context,
	reservation Reservation,
	principal actor.Context,
) (Reserved, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return Reserved{}, err
	}
	if reservation.QueuedAt.IsZero() {
		reservation.QueuedAt = s.now().UTC()
	}
	normalized, err := reservation.Normalize()
	if err != nil {
		return Reserved{}, err
	}
	var reserved Reserved
	err = s.store.WithExecutionMutation(ctx, "reserve execution", func(store mutationStore) error {
		var reserveErr error
		reserved, reserveErr = store.ReserveExecution(ctx, normalized)
		return reserveErr
	})
	if err != nil {
		return Reserved{}, err
	}
	if !reserved.Existing {
		s.publishEnqueued(ctx, normalized, principal, true)
	}
	return reserved, nil
}

// NotifyEnqueued dispatches loop.execution.enqueued post-commit for an execution reserved inside
// an atomic Loop advancement or recovery transaction.
func (s *Service) NotifyEnqueued(ctx context.Context, exec *Execution, principal actor.Context) {
	if s == nil || s.hooks == nil || exec == nil {
		return
	}
	nodeID := ""
	if exec.NodeID != nil {
		nodeID = strings.TrimSpace(*exec.NodeID)
	}
	queuedAt := exec.QueuedAt
	if queuedAt.IsZero() {
		queuedAt = s.now().UTC()
	}
	s.publishEnqueued(ctx, Reservation{
		Key:            exec.Key(),
		Kind:           exec.Kind,
		NodeID:         nodeID,
		Attempt:        exec.Attempt,
		Origin:         exec.Origin,
		IdempotencyKey: exec.IdempotencyKey,
		QueuedAt:       queuedAt.UTC(),
		LoopName:       exec.LoopName,
		AgentName:      exec.AgentName,
	}, principal, false)
}

type reservationObserver interface {
	ObserveLoopExecutionEnqueued(
		context.Context,
		hooks.LoopExecutionEnqueuedPayload,
	) (hooks.LoopExecutionEnqueuedPayload, error)
}

func (s *Service) publishEnqueued(
	ctx context.Context,
	reservation Reservation,
	principal actor.Context,
	activate bool,
) {
	if s.hooks == nil {
		return
	}
	payload := hooks.LoopExecutionEnqueuedPayload{
		Event:          hooks.HookLoopExecutionEnqueued,
		Timestamp:      reservation.QueuedAt,
		ProfileID:      reservation.ReadScope.ProfileID,
		WorkspaceID:    reservation.WorkspaceID,
		ExecutionID:    reservation.ExecutionID,
		LoopRunID:      reservation.RunID,
		LoopName:       reservation.LoopName,
		NodeID:         reservation.NodeID,
		Kind:           string(reservation.Kind),
		Attempt:        reservation.Attempt,
		AgentName:      reservation.AgentName,
		ActorKind:      string(principal.Actor.Kind),
		ActorID:        principal.Actor.Ref,
		OriginKind:     string(principal.Origin.Kind),
		OriginRef:      principal.Origin.Ref,
		QueuedAt:       reservation.QueuedAt,
		IdempotencyKey: reservation.IdempotencyKey,
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	dispatch := s.hooks.DispatchLoopExecutionEnqueued
	if observer, ok := s.hooks.(reservationObserver); ok && !activate {
		dispatch = observer.ObserveLoopExecutionEnqueued
	}
	if _, err := dispatch(hookCtx, payload); err != nil {
		s.logger.WarnContext(hookCtx, "execution: enqueued hook failed", "hook_event", payload.Event,
			"execution_id", reservation.ExecutionID, "loop_run_id", reservation.RunID,
			"workspace_id", reservation.WorkspaceID, "profile_id", reservation.ReadScope.ProfileID, "error", err)
	}
}
