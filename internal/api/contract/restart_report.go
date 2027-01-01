package contract

import "time"

const DaemonRestartsPath = "/api/daemon/restarts"

type RestartKind string
type RestartItemKind string
type RestartOutcome string
type RestartContinueStatus string

type RestartCounts struct {
	Continued  int64 `json:"continued"`
	Relaunched int64 `json:"relaunched"`
	Reopened   int64 `json:"reopened"`
	Ended      int64 `json:"ended"`
	NeedsYou   int64 `json:"needs_you"`
	Pending    int64 `json:"pending"`
}

type RestartSummary struct {
	ID          string        `json:"id"`
	Kind        RestartKind   `json:"kind"`
	Cause       string        `json:"cause"`
	FromVersion string        `json:"from_version,omitempty"`
	ToVersion   string        `json:"to_version,omitempty"`
	StoppedAt   *time.Time    `json:"stopped_at"`
	ReadyAt     *time.Time    `json:"ready_at"`
	SettledAt   *time.Time    `json:"settled_at"`
	Counts      RestartCounts `json:"counts"`
	Hidden      RestartHidden `json:"hidden"`
}

type RestartHistory struct {
	Restarts []RestartSummary `json:"restarts"`
}

type EarlierInterruptions struct {
	NeedsYou int64 `json:"needs_you"`
}

type RestartReport struct {
	RestartSummary
	Earlier    EarlierInterruptions `json:"earlier"`
	Items      []RestartReportItem  `json:"items"`
	NextCursor string               `json:"next_cursor,omitempty"`
}

type RestartReportItem struct {
	RestartID      string          `json:"restart_id"`
	Kind           RestartItemKind `json:"kind"`
	ID             string          `json:"id"`
	InterruptionID string          `json:"interruption_id,omitempty"`
	SessionID      string          `json:"session_id,omitempty"`
	WorkspaceID    string          `json:"workspace_id,omitempty"`
	ProfileID      string          `json:"profile_id"`
	InterruptedAt  string          `json:"interrupted_at,omitempty"`
	Label          string          `json:"label"`
	Outcome        RestartOutcome  `json:"outcome"`
	Reason         string          `json:"reason,omitempty"`
	SessionName    string          `json:"session_name,omitempty"`
	WorkspaceName  string          `json:"workspace_name,omitempty"`
	Run            int             `json:"run,omitempty"`
	CanRunAgain    *bool           `json:"can_run_again,omitempty"`
	CanContinue    bool            `json:"can_continue"`
}

type RestartContinueResult struct {
	SessionID      string                `json:"session_id"`
	InterruptionID string                `json:"interruption_id"`
	Status         RestartContinueStatus `json:"status"`
	Reason         string                `json:"reason,omitempty"`
}

type RestartContinueResponse struct {
	Results []RestartContinueResult `json:"results"`
}
