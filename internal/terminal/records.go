package terminal

import (
	"context"
	"time"
)

const (
	approvalOnce      = "approved_once"
	sequenceExhausted = "sequence_exhausted"
	sessionOwnerKind  = "session"
	remoteOwnerKind   = "remote"
)

const (
	SequenceBlock uint64 = 1 << 40
	SequenceLimit        = 8192 * SequenceBlock
)

func processToken(proc Proc) string {
	if p, ok := proc.(interface{ KernelToken() string }); ok {
		return p.KernelToken()
	}
	return ""
}

type Ended struct {
	Reason            string    `json:"reason"`
	At                time.Time `json:"at"`
	Command           string    `json:"command"`
	Output            string    `json:"output"`
	CanRunAgain       bool      `json:"can_run_again"`
	NotRunnableReason string    `json:"not_runnable_reason,omitempty"`
	Clipped           bool      `json:"clipped,omitzero"`
}

type RunRef struct {
	ID                     ID
	WorkspaceID, ProfileID string
	Run                    int
}

type RunState string
type EndReason string

const (
	Launching       RunState  = "launching"
	Live            RunState  = "live"
	EndedState      RunState  = "ended"
	DaemonRestarted EndReason = "daemon_restarted"
	SystemStopped   EndReason = "system_stopped"
	DaemonCrashed   EndReason = "daemon_crashed"
	DidNotStart     EndReason = "did_not_start"
)

const (
	RelaunchNone        = "none"
	RelaunchPending     = "pending"
	RelaunchStarting    = "starting"
	RelaunchReady       = "ready"
	RelaunchUnconfirmed = "unconfirmed"
	RelaunchStopped     = "stopped"
)

type RelaunchWindow struct {
	Attempts             int
	FirstAttempt, LostAt time.Time
}
type Record struct {
	ApprovedDigest string
	Window         *RelaunchWindow
	RunRef
	SessionID, HomeSessionID, WorktreeID       string
	Mode                                       Mode
	Title, Shell, Cwd, Command                 string
	Cols, Rows                                 uint16
	LaunchJSON, NotRunnableReason              string
	OwnerKind, OwnerRef                        string
	InstanceID                                 string
	State                                      RunState
	EndReason                                  EndReason
	PID                                        int
	ProcessStartedAt, StartedAt, EndedAt       time.Time
	KernelToken                                string
	SeqBase, SeqLimit, LastSeq                 uint64
	OutputState                                string
	OutputRun                                  int
	Ready                                      *ReadyCheck
	Relaunch                                   *RelaunchInfo
	OutputClipped, Restartable, RestartableSet bool
}

type RunChange struct {
	// A process can exist before the launcher returns its identity.
	ProcessStarted   bool
	PID              int
	ProcessStartedAt time.Time
	KernelToken      string
	SeqLimit         uint64
	Reason           EndReason
	At               time.Time
}

type OutputTail struct {
	Off     bool
	Bytes   []byte
	Clipped bool
	Seq     uint64
	Cwd     string
}

type RecordScope struct {
	// IncludeActive lets a control request see the next run before it enters the live registry.
	IncludeActive              bool
	ID                         ID
	WorkspaceID, ProfileID     string
	AllWorkspaces, AllProfiles bool
}

type RecordStore interface {
	SettleInactiveTerminalRestarts(context.Context, string) error
	UpdateTerminalRelaunch(context.Context, RunRef, RelaunchInfo) error
	MarkTerminalRestartable(context.Context, RunRef, bool) error
	ReserveTerminalRun(context.Context, Record) error
	AdvanceTerminalRun(context.Context, RunRef, RunState, RunState, RunChange) (bool, error)
	EndTerminalRuns(context.Context, string, EndReason, time.Time) ([]RunRef, error)
	SaveTerminalOutputTail(context.Context, RunRef, OutputTail) error
	ListEndedTerminalRecords(context.Context, RecordScope) ([]Record, error)
	DeleteTerminalRecord(context.Context, RunRef) error
	GetTerminalLaunch(context.Context, RunRef) (string, error)
	ReadTerminalOutput(context.Context, RunRef) (OutputTail, error)
	PruneTerminalRecords(context.Context, time.Time) ([]RunRef, error)
}

type RunManager interface {
	SetRestartable(context.Context, RunRef, Actor, bool) (Info, error)
	Relaunch(context.Context, RunRef, Actor) (Info, error)
	Dismiss(context.Context, RunRef, Actor) error
}

// A client that omits the run can only know the original process.
func (i Info) CheckRun(run int) error {
	if run == 0 {
		run = 1
	}
	if run != max(1, i.Run) {
		return &Error{
			Code:    ErrorCodeRunChanged,
			Run:     max(1, i.Run),
			Message: "This terminal started again. Read it, then try again.",
		}
	}
	return nil
}

type ReadyCheck struct {
	Port    int    `json:"port,omitzero"`
	Pattern string `json:"pattern,omitempty"`
}

type RelaunchInfo struct {
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Port    int    `json:"port,omitzero"`
	Process string `json:"process,omitempty"`
}
