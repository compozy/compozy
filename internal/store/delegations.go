package store

import "errors"

var (
	ErrDelegationNotFound = errors.New("store: no delegation for this computer")
	ErrDelegationConflict = errors.New("store: the delegation changed")
)

type SourceDelegation struct {
	DelegationID      string
	SubagentID        string
	Attached          int64
	ComputerID        string
	Attempt           int64
	Phase             string
	GrantJSON         string
	RequestJSON       string
	BundleJSON        string
	AttemptsJSON      string
	StartSentAt       string
	Revision          int64
	CancelRequestedAt string
	CancelReason      string
	LastContactAt     string
	ReturnJSON        string
	CreatedAt         string
	UpdatedAt         string
}

type TargetDelegation struct {
	SourceComputerID  string
	DelegationID      string
	RequestDigest     string
	Phase             string
	RequestJSON       string
	ProgressJSON      string
	SessionID         string
	WorkspaceID       string
	WorktreeID        string
	ManifestJSON      string
	PartsJSON         string
	PreparedJSON      string
	ReservedUntil     string
	CancelRequestedAt string
	Revision          int64
	StateJSON         string
	ResultJSON        string
	LastSeenAt        string
	SourceUnlinkedAt  string
	CreatedAt         string
	UpdatedAt         string
}
