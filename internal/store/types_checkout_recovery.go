package store

import (
	"context"
	"time"
)

type CheckoutRecovery struct {
	IdempotencyKey    string
	RequestHash       string
	SessionID         string
	WorkspaceID       string
	Profile           string
	CheckoutRoot      string
	BaselineTreeOID   string
	PreRestoreTreeOID string
	SafetyRef         string
	PlannedPathsJSON  string
	AppliedPathsJSON  string
	PendingPath       string
	Phase             string
	LastError         string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type CheckoutRecoveryRepository interface {
	SaveCheckoutRecovery(context.Context, CheckoutRecovery) error
	CheckoutRecovery(ctx context.Context, key string) (CheckoutRecovery, bool, error)
	PendingCheckoutRecoveries(context.Context) ([]CheckoutRecovery, error)
}

type CheckoutActivity struct {
	SessionID      string
	CheckoutRoot   string
	LastTurnAt     time.Time
	ReadOnlyProven bool
}

type CheckoutHistory interface {
	RecordCheckoutActivity(context.Context, CheckoutActivity) error
	ListCheckoutActivity(ctx context.Context, since time.Time) ([]CheckoutActivity, error)
}
