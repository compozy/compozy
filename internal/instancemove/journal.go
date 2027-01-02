package instancemove

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	preflightPhase    = "preflight"
	requiresPro       = "move_requires_pro"
	alreadyCommitted  = "move_committed"
	abortedByOperator = "move_aborted"
	invalidSourceKey  = "move_source_key_invalid"

	Source     = "source"
	Target     = "target"
	Freeze     = "freeze"
	Export     = "export"
	Prepare    = "prepare"
	Reserve    = "reserve"
	Confirm    = "confirm"
	Archive    = "archive"
	Activate   = "activate"
	Complete   = "complete"
	Completed  = "completed"
	Arriving   = "arriving"
	Prepared   = "prepared"
	Restoring  = "restoring"
	Canceling  = "canceling"
	Canceled   = "canceled"
	Failed     = "failed"
	Superseded = "superseded"

	Blocked     = "move_blocked"
	Unavailable = "move_target_unavailable"
	Invalid     = "move_decision_invalid"
	Unsupported = "move_unsupported_version"
	InProgress  = remoteproto.AgentMoveInProgress
	Lost        = remoteproto.AgentMoveSuperseded
)

var ErrMissing = errors.New("move_not_found")

// Journal is private to the coordinator and its store. The snapshot and token
// have independent columns so that a phase write cannot replace a freeze.
type Journal struct {
	Transfer
	Plan
	Role           string
	Phase          string
	AccountID      string
	Digest         string
	Preparation    string
	Confirmation   string
	Timeout        time.Duration `json:"Timeout,format:nano"`
	Attempt        int64
	Deadline       time.Time
	Code           string
	Snapshot       Snapshot `json:"-"`
	Token          string   `json:"-"`
	Reserved       bool
	Restored       bool
	CleanupPending bool
	RestoreFrom    string
	OwnerID        string
	OwnerName      string
	Stopping       bool
}

func (j *Journal) Local() Endpoint {
	if j.Role == Target {
		return j.Target
	}
	return j.Source
}

func (j *Journal) ref() remoteproto.AgentMoveRef {
	return remoteproto.AgentMoveRef{MoveID: j.MoveID, OriginID: j.InstanceID, AccountID: j.AccountID, Token: j.Token}
}

func (j *Journal) CanCancel() bool {
	if j.Role != Source {
		return false
	}
	switch j.Phase {
	case Freeze, Export, Prepare, Reserve, Confirm:
		return true
	}
	return false
}

func (j *Journal) CanRetry() bool {
	return j.Role == Source && j.Phase == Activate && j.Code == Unavailable
}

type Store interface {
	InsertMove(context.Context, *Journal) error
	SaveMove(context.Context, *Journal) error
	ReadMove(context.Context, string) (*Journal, error)
	OpenMoves(context.Context) ([]string, error)
	OwnedMoves(context.Context) ([]string, error)
	OwnedMove(context.Context, string) (*Journal, error)
	PendingMove(context.Context, string) (*Journal, error)
}

// Refusal carries only an allowlisted code and the linked owner's public identity.
type Refusal struct {
	Code         string
	ComputerID   string
	ComputerName string
}

func (e *Refusal) Error() string { return e.Code }
func refuse(code string) error   { return &Refusal{Code: code} }
func Code(err error) string {
	if err == nil {
		return ""
	}
	if r, ok := errors.AsType[*Refusal](err); ok {
		return r.Code
	}
	if errors.Is(err, ErrMissing) {
		return ErrMissing.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "move_timeout"
	}
	return Unavailable
}
