package execution

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/hooks"
)

// ClaimRequest identifies work already reserved by the Loop planner.
type ClaimRequest struct {
	Key
	CellEpoch     int64
	LeaseDuration time.Duration
	At            time.Time
}

// QueuedCoordinator identifies one queued coordinator execution eligible for claim,
// including coordinators belonging to watching Loops so durable wakes can be consumed.
type QueuedCoordinator struct {
	Key
	CellEpoch      int64
	IdempotencyKey string
}

// Claim returns the committed lease together with its one-time raw bearer token.
type Claim struct {
	Lease      Lease
	ClaimToken string `json:"-"`
	ClaimedAt  time.Time
}

// ClaimMutation carries the verified claim inputs passed into the single SQLite writer transaction.
// Store implementations enforce:
// - profile lifecycle eligibility (archived profiles stay unclaimable with no per-row pause);
// - watching Loops stay eligible for coordinator claims while workers stay parked;
// - one coordinator per run and a bounded number across the daemon;
// - workspaceActiveRunCap shared across profiles for project workspaces and exempt for User scope ("");
// - the cap limits the actions that work: coordinators and Goals in a verified wait do not use a place.
type ClaimMutation struct {
	previous               Lease
	principal              actor.Context
	criteria               hooks.LoopExecutionClaimCriteria
	claimToken             string
	claimTokenHash         string
	at                     time.Time
	leaseUntil             time.Time
	workspaceActiveRunCap  int
	coordinatorConcurrency int
}

func (m *ClaimMutation) Previous() Lease                            { return m.previous }
func (m *ClaimMutation) Principal() actor.Context                   { return m.principal }
func (m *ClaimMutation) Criteria() hooks.LoopExecutionClaimCriteria { return m.criteria }
func (m *ClaimMutation) ClaimToken() string                         { return m.claimToken }
func (m *ClaimMutation) ClaimTokenHash() string                     { return m.claimTokenHash }
func (m *ClaimMutation) At() time.Time                              { return m.at }
func (m *ClaimMutation) LeaseUntil() time.Time                      { return m.leaseUntil }
func (m *ClaimMutation) CoordinatorConcurrency() int                { return m.coordinatorConcurrency }
func (m *ClaimMutation) WorkspaceActiveRunCap() int                 { return m.workspaceActiveRunCap }

// Claim runs loop.execution.pre_claim outside the SQLite writer, rechecks lease and cell epoch
// inside the mutation transaction, commits the claim, and dispatches loop.execution.claimed post-commit.
func (s *Service) Claim(ctx context.Context, request ClaimRequest, principal actor.Context) (*Claim, error) {
	key, err := request.Normalize()
	if err != nil {
		return nil, err
	}
	if key.ReadScope.AllProfiles || request.CellEpoch < 0 {
		return nil, fmt.Errorf("%w: claim requires one profile and a nonnegative cell epoch", ErrValidation)
	}
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	if request.LeaseDuration == 0 {
		request.LeaseDuration = DefaultLeaseDuration
	}
	if request.LeaseDuration < 0 || request.LeaseDuration > MaxLeaseDuration {
		return nil, fmt.Errorf("%w: claim lease must be positive and at most 24 hours", ErrValidation)
	}
	defer admission.Track(s.workAdmission)()
	if s.workAdmission != nil {
		if err := s.workAdmission.Check(ctx); err != nil {
			return nil, err
		}
	}
	if request.At.IsZero() {
		request.At = s.now()
	}
	request.At = request.At.UTC()
	previous, err := s.store.ReadExecutionLease(ctx, key)
	if err != nil {
		return nil, err
	}
	if err := requireQueuedClaim(previous, request.CellEpoch); err != nil {
		return nil, err
	}
	criteria, err := s.preClaim(ctx, previous, principal, request.At)
	if err != nil {
		return nil, err
	}
	token, err := actor.NewClaimToken()
	if err != nil {
		return nil, err
	}
	hash, err := actor.ClaimTokenHash(token)
	if err != nil {
		return nil, err
	}
	mutation := &ClaimMutation{
		principal:              principal,
		criteria:               criteria,
		claimToken:             token,
		claimTokenHash:         hash,
		at:                     request.At,
		leaseUntil:             request.At.Add(request.LeaseDuration),
		workspaceActiveRunCap:  s.workspaceActiveRunCap,
		coordinatorConcurrency: s.coordinatorConcurrency,
	}
	err = s.store.WithExecutionMutation(ctx, "claim execution", func(store mutationStore) error {
		current, readErr := store.ReadExecutionLease(ctx, key)
		if readErr != nil {
			return readErr
		}
		if err := requireQueuedClaim(current, request.CellEpoch); err != nil {
			return err
		}
		mutation.previous = current
		return store.ClaimExecution(ctx, mutation)
	})
	if err != nil {
		return nil, err
	}
	claimed := mutation.previous
	claimed.Status, claimed.SessionID = StatusClaimed, ""
	claimed.ClaimedBy = actor.Ref{Kind: principal.Actor.Kind, Ref: principal.Actor.Ref}
	claimed.ClaimTokenHash = hash
	claimed.ClaimedAt = request.At
	claimed.HeartbeatAt = request.At
	claimed.LeaseUntil = mutation.leaseUntil
	claimed.Metadata = actor.RedactClaimTokenJSON(claimed.Metadata)
	result := &Claim{Lease: claimed, ClaimToken: token, ClaimedAt: request.At}
	s.publishClaimed(ctx, result, principal)
	return result, nil
}

func requireQueuedClaim(lease Lease, epoch int64) error {
	if lease.Status != StatusQueued {
		return ErrNoClaimableExecution
	}
	if lease.CellEpoch != epoch {
		return ErrConflict
	}
	if !lease.Kind.Valid() {
		return fmt.Errorf("%w: unsupported execution kind", ErrValidation)
	}
	return nil
}
