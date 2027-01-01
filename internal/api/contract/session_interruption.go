package contract

type ContinueInterruptedRequest struct {
	InterruptionID string `json:"interruption_id"`
}

type ContinueInterruptedResponse struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
}

type ContinueInterruptedError struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Reason string `json:"reason,omitempty"`
}
