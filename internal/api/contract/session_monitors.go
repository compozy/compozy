package contract

import (
	"time"

	monitorpkg "github.com/compozy/compozy/internal/monitor"
)

// SessionMonitorSummaryPayload reports the session's monitors still waiting to
// wake it. A session whose turn ended but still has active monitors is not done.
type SessionMonitorSummaryPayload struct {
	Active int `json:"active"`
}

// SessionMonitorPayload is one daemon-owned monitor registered by a session.
type SessionMonitorPayload struct {
	ComputerID  string     `json:"computer_id,omitempty"`
	MonitorID   string     `json:"monitor_id"`
	SessionID   string     `json:"session_id"`
	Kind        string     `json:"kind"`
	Description string     `json:"description"`
	Run         int        `json:"run,omitzero"`
	TerminalID  string     `json:"terminal_id,omitempty"`
	Until       string     `json:"until,omitempty"`
	Pattern     string     `json:"pattern,omitempty"`
	Branch      string     `json:"branch,omitempty"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	DeadlineAt  time.Time  `json:"deadline_at"`
	FiredAt     *time.Time `json:"fired_at,omitempty"`
	// Reason includes daemon_restarted for local terminal and browser watches that ended during a restart.
	Reason      string     `json:"reason,omitempty"`
	ExitCode    *int       `json:"exit_code,omitempty"`
	FireCount   int        `json:"fire_count,omitempty"`
	LastFiredAt *time.Time `json:"last_fired_at,omitempty"`
	// TargetSessionIDs and States define a session monitor.
	TargetSessionIDs []string `json:"target_session_ids,omitempty"`
	States           []string `json:"states,omitempty"`
	// Targets is each target's state when a session monitor fired.
	Targets []SessionMonitorTargetPayload `json:"targets,omitempty"`
}

// SessionMonitorTargetPayload is one watched session's state when its monitor fired.
type SessionMonitorTargetPayload struct {
	SessionID string `json:"session_id"`
	Name      string `json:"name,omitempty"`
	State     string `json:"state"`
	Matched   bool   `json:"matched"`
}

// SessionMonitorsResponse lists a session's monitors, active first, newest first.
type SessionMonitorsResponse struct {
	Monitors []SessionMonitorPayload `json:"monitors"`
}

// SessionMonitorResponse returns one monitor after a mutation.
type SessionMonitorResponse struct {
	Monitor SessionMonitorPayload `json:"monitor"`
}

// SessionMonitorSummaryFromCount omits the summary for a session with no active monitors.
func SessionMonitorSummaryFromCount(active int) *SessionMonitorSummaryPayload {
	if active <= 0 {
		return nil
	}
	return &SessionMonitorSummaryPayload{Active: active}
}

// SessionMonitorFromDomain maps one monitor to its wire payload.
func SessionMonitorFromDomain(item monitorpkg.Monitor) SessionMonitorPayload {
	payload := SessionMonitorPayload{
		MonitorID:        item.ID,
		SessionID:        item.SessionID,
		Kind:             string(item.Kind),
		Description:      item.Description,
		ComputerID:       item.ComputerID,
		Run:              int(item.Run),
		TerminalID:       item.TerminalID,
		Until:            item.Until,
		Pattern:          item.Pattern,
		Branch:           item.Branch,
		Status:           string(item.Status),
		CreatedAt:        item.CreatedAt,
		DeadlineAt:       item.DeadlineAt,
		Reason:           item.Reason,
		ExitCode:         item.ExitCode,
		FireCount:        item.FireCount,
		TargetSessionIDs: item.TargetSessionIDs,
		States:           item.States,
	}
	for _, target := range item.Targets {
		payload.Targets = append(payload.Targets, SessionMonitorTargetPayload{
			SessionID: target.SessionID, Name: target.Name, State: target.State, Matched: target.Matched,
		})
	}
	if !item.FiredAt.IsZero() {
		payload.FiredAt = new(item.FiredAt)
	}
	if item.LastFiredAt != nil && !item.LastFiredAt.IsZero() {
		payload.LastFiredAt = new(*item.LastFiredAt)
	}
	return payload
}

// SessionMonitorsFromDomain maps a monitor list, never returning nil.
func SessionMonitorsFromDomain(items []monitorpkg.Monitor) []SessionMonitorPayload {
	payloads := make([]SessionMonitorPayload, 0, len(items))
	for _, item := range items {
		payloads = append(payloads, SessionMonitorFromDomain(item))
	}
	return payloads
}
