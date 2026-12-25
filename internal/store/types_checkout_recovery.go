package store

import (
	"context"
	"time"
)

type CheckoutRecovery struct {
	IdempotencyKey         string
	RequestHash            string
	SessionID              string
	WorkspaceID            string
	Profile                string
	CheckoutRoot           string
	CheckoutIdentity       string
	SourceMessageID        string
	CreatedDirectoriesJSON string
	BaselineTreeOID        string
	PreRestoreTreeOID      string
	SafetyRef              string
	PlannedPathsJSON       string
	AppliedPathsJSON       string
	PendingPath            string
	Phase                  string
	LastError              string
	ReleasePending         bool
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// CheckoutRecoveryDecodeError identifies the rows omitted from a recovery list.
// Only boot recovery can use the decoded rows after it excludes all affected roots.
type CheckoutRecoveryDecodeError struct {
	Roots []string
	Err   error
}

func (e *CheckoutRecoveryDecodeError) Error() string {
	return "store: cannot decode checkout recovery records: " + e.Err.Error()
}

func (e *CheckoutRecoveryDecodeError) Unwrap() error { return e.Err }

type CheckoutRecoveryRepository interface {
	SaveCheckoutRecovery(context.Context, CheckoutRecovery) error
	CheckoutRecovery(ctx context.Context, sessionID, key string) (CheckoutRecovery, bool, error)
	PendingCheckoutRecoveries(context.Context) ([]CheckoutRecovery, error)
	PendingCheckoutRefReleases(context.Context) ([]CheckoutRecovery, error)
}

type CheckoutWriter struct {
	ID           string
	SessionID    string
	CheckoutRoot string
}

type CheckoutActivity struct {
	WriterID       string
	SessionID      string
	CheckoutRoot   string
	LastTurnAt     time.Time
	ReadOnlyProven bool
	WriterOpen     bool
}

type CheckoutHistory interface {
	RecordCheckoutActivity(context.Context, CheckoutActivity) error
	OpenCheckoutWriters(context.Context) ([]CheckoutWriter, error)
	CloseCheckoutWriter(ctx context.Context, writer CheckoutWriter, finishedAt time.Time) error
	ListCheckoutActivity(ctx context.Context, since time.Time) ([]CheckoutActivity, error)
}
