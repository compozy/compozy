package session

import "github.com/compozy/compozy/internal/store"

type RestartState string

const (
	RestartStateIdle        RestartState = "idle"
	RestartStateContinuing  RestartState = "continuing"
	RestartStateInterrupted RestartState = "interrupted"
)

type RestartStatus struct {
	phase          string
	State          RestartState `json:"state"`
	Reason         string       `json:"reason,omitempty"`
	MissingPath    string       `json:"missing_path,omitempty"`
	InterruptionID string       `json:"interruption_id,omitempty"`
	RestartID      string       `json:"restart_id,omitempty"`
	TurnID         string       `json:"turn_id,omitempty"`
	CanContinue    bool         `json:"can_continue"`
}

type InterruptionClaim struct {
	Question       *store.PendingInteractionTransition
	Message        string
	SessionID      string
	InterruptionID string
	Actor          string
}

type ClaimResult struct {
	Status  string
	InputID string
}

type InterruptionError struct {
	Code   string
	Reason string
}

func (e *InterruptionError) Error() string {
	switch e.Code {
	case "nothing_interrupted":
		return "This session has no interrupted work."
	case "stale_interruption":
		return "This work already has a result. Read the session again."
	default:
		return "This session cannot continue: " + restartReasonText(e.Reason) + "."
	}
}

func restartForInfo(info *Info) *RestartStatus {
	if info == nil {
		return nil
	}
	if info.State == StateStopped && !isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return nil
	}
	if info.Restart != nil {
		return info.Restart
	}
	return restartProjection(info, nil)
}

func restartProjection(info *Info, row *store.SessionInterruption) *RestartStatus {
	if info.State == StateStopped && !isDaemonShutdownStop(info.StopReason, info.StopActor, info.StopDetail) {
		return nil
	}
	if row == nil {
		if info.State != StateStopped {
			return nil
		}
		return &RestartStatus{State: RestartStateIdle}
	}
	if row.State == "unchecked" {
		return &RestartStatus{State: RestartStateIdle, phase: row.State}
	}
	status := &RestartStatus{
		State:          RestartStateContinuing,
		phase:          row.State,
		InterruptionID: row.ID,
		RestartID:      row.RestartID,
		TurnID:         row.TurnID,
		Reason:         row.Reason,
	}
	if row.State == "needs_you" {
		status.State = RestartStateInterrupted
		status.CanContinue = restartOverride("operator", row.Reason)
	}
	return status
}

func (info *Info) RestartPending() bool {
	return info.Restart != nil && (info.Restart.State == RestartStateContinuing || info.Restart.phase == "unchecked")
}

var restartReasons = map[string]struct{ text, override string }{
	"interruption_too_old": {"the interruption is at least 24 hours old", "both"},
	"operator_stop":        {"the operator stopped the daemon", "operator"},
	"crash_loop":           {"the daemon stopped repeatedly", "operator"},
	"attempt_limit":        {"the session reached the attempt limit", "both"},
	"disabled":             {"automatic continuation is off", "operator"},
	"question_expired":     {"the question expired", "operator"},
	"archived":             {"the session is archived", ""},
	"permissions_changed":  {"the permissions changed", ""},
	"directory_missing":    {"the project directory is missing", ""},
	"worktree_missing":     {"the worktree is missing", ""},
	"provider_unavailable": {"the provider is unavailable", ""},
	"pending_interaction":  {"a question needs an answer", ""},
	"":                     {"the turn is ineligible", ""},
}

func restartReasonText(reason string) string {
	if r, ok := restartReasons[publicRestartReason(reason)]; ok {
		return r.text
	}
	return restartReasons[""].text
}

func publicRestartReason(reason string) string {
	switch reason {
	case "daemon_stopped_by_user":
		return "operator_stop"
	case "interruption_expired":
		return "interruption_too_old"
	case "restart_limit":
		return "attempt_limit"
	case "runtime_unavailable", "route_changed":
		return "provider_unavailable"
	case "workspace_unavailable":
		return "directory_missing"
	case "worktree_changed":
		return "worktree_missing"
	default:
		return reason
	}
}

func restartOverride(actor, reason string) bool {
	scope := restartReasons[publicRestartReason(reason)].override
	return actor == "operator" && scope != "" || actor == "agent" && scope == "both"
}

// WithoutPath keeps compact and extension views that omit workspace_path free of local paths.
func (s *RestartStatus) WithoutPath() *RestartStatus {
	if s == nil || s.MissingPath == "" {
		return s
	}
	copy := *s
	copy.MissingPath = ""
	return &copy
}
