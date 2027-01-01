package contract

import "time"

const (
	RestartImpactPath     = "/api/daemon/restart-impact"
	ScheduledRestartsPath = "/api/daemon/scheduled-restarts"
)

type RestartWait struct {
	Reason        RestartWaitReason `json:"reason"`
	SessionID     string            `json:"session_id,omitempty"`
	WorkspaceID   string            `json:"workspace_id,omitempty"`
	SessionName   string            `json:"session_name,omitempty"`
	WorkspaceName string            `json:"workspace_name,omitempty"`
	Label         string            `json:"label"`
}
type RestartImpactItem struct {
	Kind          string              `json:"kind"`
	ID            string              `json:"id"`
	SessionID     string              `json:"session_id,omitempty"`
	WorkspaceID   string              `json:"workspace_id,omitempty"`
	SessionName   string              `json:"session_name,omitempty"`
	WorkspaceName string              `json:"workspace_name,omitempty"`
	Label         string              `json:"label"`
	Effect        RestartImpactEffect `json:"effect"`
}
type RestartImpactCounts struct {
	Continues int `json:"continues"`
	Reopens   int `json:"reopens"`
	ComesBack int `json:"comes_back"`
	Ends      int `json:"ends"`
}
type RestartHidden struct {
	Items int `json:"items"`
}
type RestartImpact struct {
	Counts    RestartImpactCounts `json:"counts"`
	WaitsFor  []RestartWait       `json:"waits_for"`
	Items     []RestartImpactItem `json:"items"`
	Hidden    RestartHidden       `json:"hidden"`
	Truncated bool                `json:"truncated"`
}
type ScheduleRestartRequest struct {
	Action  ScheduledRestartAction `json:"action"`
	Targets []SettingsUpdateTarget `json:"targets,omitempty"`
}
type ScheduledRestartAnswer struct {
	Answer   RestartAnswer `json:"answer"`
	Revision int64         `json:"revision"`
}
type ScheduledRestart struct {
	Immediate   bool                   `json:"immediate"`
	Hidden      RestartHidden          `json:"hidden"`
	ID          string                 `json:"id"`
	Revision    int64                  `json:"revision"`
	Action      ScheduledRestartAction `json:"action"`
	Targets     []SettingsUpdateTarget `json:"targets,omitempty"`
	State       ScheduledRestartState  `json:"state"`
	RequestedAt time.Time              `json:"requested_at"`
	AskAt       time.Time              `json:"ask_at"`
	WaitsFor    []RestartWait          `json:"waits_for"`
	OperationID string                 `json:"operation_id,omitempty"`
	Failure     string                 `json:"failure,omitempty"`
}
type ScheduledRestartResponse struct {
	ScheduledRestart *ScheduledRestart `json:"scheduled_restart"`
}

type ScheduledRestartAction string
type RestartAnswer string
type RestartWaitReason string
type RestartImpactEffect string
type ScheduledRestartState string
