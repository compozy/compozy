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
	GrantJson         string
	RequestJson       string
	BundleJson        string
	AttemptsJson      string
	StartSentAt       string
	Revision          int64
	CancelRequestedAt string
	CancelReason      string
	LastContactAt     string
	ReturnJson        string
	CreatedAt         string
	UpdatedAt         string
}

type TargetDelegation struct {
	SourceComputerID  string
	DelegationID      string
	RequestDigest     string
	Phase             string
	RequestJson       string
	ProgressJson      string
	SessionID         string
	WorkspaceID       string
	WorktreeID        string
	ManifestJson      string
	PartsJson         string
	PreparedJson      string
	ReservedUntil     string
	CancelRequestedAt string
	Revision          int64
	StateJson         string
	ResultJson        string
	LastSeenAt        string
	SourceUnlinkedAt  string
	CreatedAt         string
	UpdatedAt         string
}
