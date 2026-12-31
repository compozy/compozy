package contract

// SessionPromptCancelResponse reports the idempotent prompt cancellation result.
type SessionPromptCancelResponse struct {
	SessionID string `json:"session_id"`
	Outcome   string `json:"outcome"`
	TurnID    string `json:"turn_id,omitempty"`
}

// SessionQuotaWaitCancelResponse reports the result of canceling a pending provider quota wait.
type SessionQuotaWaitCancelResponse struct {
	SessionID      string `json:"session_id"`
	Canceled       bool   `json:"canceled"`
	CanceledReplay bool   `json:"canceled_replay"`
	CanceledCount  int    `json:"canceled_count"`
}
