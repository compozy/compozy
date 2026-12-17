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
	ReleasePending    bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type CheckoutRecoveryRepository interface {
	SaveCheckoutRecovery(context.Context, CheckoutRecovery) error
	CheckoutRecovery(ctx context.Context, key string) (CheckoutRecovery, bool, error)
	PendingCheckoutRecoveries(context.Context) ([]CheckoutRecovery, error)
	PendingCheckoutRefReleases(context.Context) ([]CheckoutRecovery, error)
}

type CheckoutActivity struct {
	SessionID      string
	CheckoutRoot   string
	LastTurnAt     time.Time
	ReadOnlyProven bool
	WriterOpen     bool
}

type CheckoutHistory interface {
	RecordCheckoutActivity(context.Context, CheckoutActivity) error
	CloseCheckoutWriter(ctx context.Context, sessionID, root string, finishedAt time.Time) error
	ListCheckoutActivity(ctx context.Context, since time.Time) ([]CheckoutActivity, error)
}
