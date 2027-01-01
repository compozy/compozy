package session

type RestartState string

const (
	RestartStateIdle        RestartState = "idle"
	RestartStateContinuing  RestartState = "continuing"
	RestartStateInterrupted RestartState = "interrupted"
)

type RestartStatus struct {
	State          RestartState `json:"state"`
	Reason         string       `json:"reason,omitempty"`
	InterruptionID string       `json:"interruption_id,omitempty"`
	RestartID      string       `json:"restart_id,omitempty"`
	TurnID         string       `json:"turn_id,omitempty"`
	CanContinue    bool         `json:"can_continue"`
}

type InterruptionClaim struct {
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
		return "This session cannot continue: " + e.Reason + "."
	}
}
