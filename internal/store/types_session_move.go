package store

import (
	"context"
	"errors"
	"time"
)

var ErrSessionMoveConflict = errors.New("move_conflict")

// SessionMoveReader is the journal view used by session admission and read models.
type SessionMoveReader interface {
	SessionMoveAncestor(context.Context, string) (string, error)
	LatestSessionMove(context.Context, string) (SessionMove, bool, error)
	SessionMoveProjections(context.Context, []string) (map[string]SessionMove, map[string]SessionMoveRequest, error)
}

const (
	MoveRoleSource      = "source"
	MoveRoleTarget      = "target"
	MovePending         = "pending"
	MoveFreezing        = "freezing"
	MoveExporting       = "exporting"
	MoveCommitted       = "committed"
	MoveMoved           = "moved"
	MoveAborted         = "aborted"
	MovePreparing       = "preparing"
	MovePrepared        = "prepared"
	MoveActive          = "active"
	MoveAbortUnverified = "abort_unverified"
	MoveFailed          = "failed"
)

type SessionMove struct {
	MoveID                string
	Role                  string
	SessionID             string
	WorkspaceID           string
	ProfileID             string
	Protocol              string
	Phase                 string
	PendingReason         string
	PhaseEnteredAt        time.Time
	DeadlineAt            time.Time
	SetupAllowanceMS      int64
	SetupStartedAt        time.Time
	Attempt               int64
	PrepareStep           string
	WritersRevision       int64
	AdmittedJSON          string
	GrantJSON             string
	RuntimeResume         string
	ControllerComputerID  string
	ControllerSeenAt      time.Time
	Generation            int64
	ChainRootComputerID   string
	ChainRootSessionID    string
	SourceComputerID      string
	SourceComputerName    string
	SourceSessionID       string
	TargetComputerID      string
	TargetComputerName    string
	TargetSessionID       string
	RequestFingerprint    string
	PayloadDigest         string
	SourceSigningKID      string
	SourceSigningJWK      string
	DecisionToken         string
	SnapshotJSON          string
	WritersJSON           string
	MonitorsJSON          string
	OwnedResourcesJSON    string
	PreparedReceiptJSON   string
	ActivationReceiptJSON string
	WorktreeDisposition   string
	WorktreeReason        string
	BundlePath            string
	RetainedUntil         time.Time
	ErrorCode             string
	ErrorMessage          string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

type SessionMoveRoute struct {
	MoveID             string
	Protocol           string
	SourceComputerID   string
	TargetComputerID   string
	SourceSessionID    string
	RequestFingerprint string
	IdempotencyKey     *string
	Adopted            int64
	Phase              string
	Attempt            int64
	NextAttemptAt      time.Time
	Attempts           int64
	LastError          string
	CheckpointJSON     string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type SessionMoveRequest struct {
	RequestID          string
	SessionID          string
	ComputerID         string
	ComputerName       string
	ComputerStatus     string
	ContinuationPrompt string
	Reason             string
	Status             string
	SupersededBy       string
	MoveID             string
	ErrorCode          string
	CreatedAt          time.Time
	ResolvedAt         time.Time
}

// SessionArchiveMoveBlock protects family archive transactions when a member is moving.
type SessionArchiveMoveBlock struct {
	MoveID             string
	Role               string
	Phase              string
	TargetComputerID   string
	TargetComputerName string
}

func (e *SessionArchiveMoveBlock) Error() string {
	return "store: session archive is blocked by move " + e.MoveID
}
