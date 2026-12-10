package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

// Fence proves ownership of an active execution lease without logging raw bearer tokens.
type Fence struct {
	Key
	ClaimToken string `json:"-"`
	CellEpoch  int64
}

func (f Fence) Normalize() (Fence, error) {
	key, err := f.Key.Normalize()
	if err != nil {
		return Fence{}, err
	}
	if key.ReadScope.AllProfiles || f.CellEpoch < 0 {
		return Fence{}, fmt.Errorf("%w: mutations require one profile and a nonnegative cell epoch", ErrValidation)
	}
	f.Key, f.ClaimToken = key, strings.TrimSpace(f.ClaimToken)
	if f.ClaimToken == "" {
		return Fence{}, fmt.Errorf("%w: claim token is required", ErrValidation)
	}
	return f, nil
}

// Lease is the compact ownership snapshot checked inside fenced execution transactions.
type Lease struct {
	Key
	Status         Status
	Kind           Kind
	LoopName       string
	AgentName      string
	NodeID         string
	Attempt        int64
	TokensUsed     int64
	SessionID      string
	ClaimTokenHash string
	ClaimedBy      actor.Ref
	Metadata       json.RawMessage
	ClaimedAt      time.Time
	HeartbeatAt    time.Time
	LeaseUntil     time.Time
	CellEpoch      int64
	RecoveryCount  int64
	MaxAttempts    int64
}

func (l Lease) requireFence(f Fence, now time.Time) error {
	if l.Key != f.Key || l.CellEpoch != f.CellEpoch {
		return ErrConflict
	}
	if !actor.VerifyClaimToken(f.ClaimToken, l.ClaimTokenHash) {
		return ErrInvalidClaimToken
	}
	switch l.Status {
	case StatusClaimed, StatusStarting, StatusRunning:
	default:
		return ErrInvalidStatusTransition
	}
	if !l.LeaseUntil.After(now) {
		return ErrLeaseExpired
	}
	return nil
}

// SessionBindingMutation binds one runtime session ID to an already-fenced execution lease.
type SessionBindingMutation struct {
	previous  Lease
	sessionID string
}

func (m SessionBindingMutation) Previous() Lease   { return m.previous }
func (m SessionBindingMutation) SessionID() string { return m.sessionID }

type mutationStore interface {
	ReadExecutionLease(context.Context, Key) (Lease, error)
	ReserveExecution(context.Context, Reservation) (Reserved, error)
	BindExecutionSession(context.Context, SessionBindingMutation) error
	HeartbeatExecution(context.Context, HeartbeatMutation) error
	SettleExecution(context.Context, *TerminalMutation) error
	ClaimExecution(context.Context, *ClaimMutation) error
	StartExecution(context.Context, StartMutation) error
	ListSessionExecutionLeases(context.Context, SessionRelease) ([]Lease, error)
	ReleaseExecution(context.Context, ReleaseMutation) error
	RecoverExecutionOnBoot(context.Context, BootRecoveryMutation) (Execution, error)
}

// Mutation keeps lifecycle transactions constructible only by the execution owner.
type Mutation func(mutationStore) error

// MutationStore is the transactional execution persistence seam implemented by globaldb.
type MutationStore interface {
	ReadExecutionLease(context.Context, Key) (Lease, error)
	GetExecution(context.Context, string) (Execution, error)
	WithExecutionMutation(context.Context, string, Mutation) error
	ReserveExecutionSettlement(context.Context, SettlementAdmission) (func(), error)
	RecoverExpiredExecutions(context.Context, ExpiredLeaseRecovery) ([]ExpiredLeaseRecoveryResult, error)
}

// Store is the complete Loop execution persistence contract combining reads, mutations, and terminal intents.
type Store interface {
	Reader
	MutationStore
	TerminalCommandStore
}
