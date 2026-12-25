package contract

// ErrorPayload is the shared error response payload.
type ErrorPayload struct {
	Retryable       bool                      `json:"retryable,omitzero"`
	ClientMessageID string                    `json:"client_message_id,omitempty"`
	ProviderError   string                    `json:"provider_error,omitempty"`
	Blockers        []WorkspaceArchiveBlocker `json:"blockers,omitempty"`
	Error           string                    `json:"error"`
	Code            string                    `json:"code,omitempty"`
	// Field names the refused request field, such as for field_not_allowed_for_device_kind.
	Field           string            `json:"field,omitempty"`
	CurrentTurnID   string            `json:"current_turn_id,omitempty"`
	CurrentRevision string            `json:"current_revision,omitempty"`
	Details         map[string]string `json:"details,omitempty"`
	Diagnostic      *DiagnosticItem   `json:"diagnostic,omitzero"`
	ConfigPath      string            `json:"config_path,omitempty"`
	UnknownKeys     []string          `json:"unknown_keys,omitempty"`
}
