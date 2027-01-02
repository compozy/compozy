package contract

import (
	"time"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

type TerminalRunAgainRequest struct {
	Run int `json:"run"`
}

type TerminalEndedPayload terminalpkg.Ended

type TerminalRunPayload struct {
	SessionID  string `json:"session_id"`
	RunID      string `json:"run_id"`
	Generation int64  `json:"generation"`
}

type TerminalExitPayload struct {
	BackgroundCleanupFailed    bool              `json:"background_cleanup_failed,omitzero"`
	BackgroundProcessesStopped bool              `json:"background_processes_stopped,omitzero"`
	Cause                      TerminalExitCause `json:"cause"`
	Code                       *int              `json:"code,omitzero"`
	Signal                     *TerminalSignal   `json:"signal,omitzero"`
	At                         time.Time         `json:"at"`
}

type TerminalInfoPayload struct {
	Run          int                         `json:"run,omitzero"`
	Relaunch     *TerminalRelaunchInfo       `json:"relaunch,omitzero"`
	Restartable  *bool                       `json:"restartable,omitzero"`
	Ended        *TerminalEndedPayload       `json:"ended,omitzero"`
	ID           TerminalID                  `json:"id"`
	WorkspaceID  string                      `json:"workspace_id"`
	ProfileID    string                      `json:"profile_id"`
	ProfileName  string                      `json:"profile_name"`
	Title        string                      `json:"title"`
	Shell        string                      `json:"shell"`
	Cwd          string                      `json:"cwd"`
	Mode         TerminalMode                `json:"mode"`
	State        TerminalState               `json:"state"`
	Viewers      int                         `json:"viewers"`
	BoundRun     *TerminalRunPayload         `json:"bound_run"`
	Owner        *TerminalOwnerPayload       `json:"owner,omitzero"`
	Foreground   *TerminalForegroundPayload  `json:"foreground,omitzero"`
	Capabilities TerminalCapabilitiesPayload `json:"capabilities"`
	CreatedAt    time.Time                   `json:"created_at"`
	Exit         *TerminalExitPayload        `json:"exit,omitzero"`
}

func TerminalInfoPayloadFromDomain(info terminalpkg.Info, profileName string) TerminalInfoPayload {
	payload := TerminalInfoPayload{
		Relaunch: (*TerminalRelaunchInfo)(info.Relaunch),
		Run:      max(1, info.Run), Ended: (*TerminalEndedPayload)(info.Ended),
		ID:          TerminalID(info.ID),
		WorkspaceID: info.WS,
		ProfileID:   info.ProfileID,
		ProfileName: profileName,
		Title:       info.Title,
		Shell:       info.Shell,
		Cwd:         info.Cwd,
		Mode:        TerminalMode(info.Mode),
		State:       TerminalState(info.State),
		Viewers:     info.Viewers,
		Capabilities: TerminalCapabilitiesPayload{
			Interactive: info.Capabilities.Interactive,
		},
		CreatedAt: info.CreatedAt,
	}
	if info.Restartable || info.RestartableSet {
		payload.Restartable = new(info.Restartable)
	}
	if info.BoundRun != nil {
		payload.BoundRun = &TerminalRunPayload{
			SessionID: info.BoundRun.SessionID, RunID: info.BoundRun.RunID,
			Generation: info.BoundRun.Generation,
		}
	}
	payload.Owner, payload.Foreground = terminalContextFromDomain(info)
	payload.Exit = TerminalExitPayloadFromDomain(info.Exit)
	return payload
}

func TerminalExitPayloadFromDomain(exit *terminalpkg.Exit) *TerminalExitPayload {
	if exit == nil {
		return nil
	}
	return &TerminalExitPayload{
		BackgroundCleanupFailed:    exit.BackgroundCleanupFailed,
		BackgroundProcessesStopped: exit.BackgroundProcessesStopped,
		Cause:                      TerminalExitCause(exit.Cause), Code: exit.Code,
		Signal: terminalSignalFromString(exit.Signal), At: exit.At,
	}
}

type TerminalReadyCheck terminalpkg.ReadyCheck
type TerminalRelaunchInfo terminalpkg.RelaunchInfo

type TerminalRestartableRequest struct {
	Run         int  `json:"run"`
	Restartable bool `json:"restartable"`
}
