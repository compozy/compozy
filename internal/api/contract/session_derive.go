package contract

// ContinueSessionRequest continues a user session with another agent, runtime, or
// declared route. Runtime and Route are mutually exclusive; the three fences are
// optional and must be sent together.
type ContinueSessionRequest struct {
	AgentName      string                         `json:"agent_name"`
	Runtime        *PromptRuntimeSelectionPayload `json:"runtime,omitzero"`
	Route          int                            `json:"route,omitzero"`
	Name           string                         `json:"name,omitempty"`
	Message        string                         `json:"message,omitempty"`
	IdempotencyKey string                         `json:"idempotency_key"`
	// ReplaceSource stops and hides the source after the child takes its place.
	ReplaceSource       bool   `json:"replace_source,omitempty"`
	ExpectedEpoch       *int64 `json:"expected_epoch,omitzero"`
	ExpectedGeneration  *int64 `json:"expected_generation,omitzero"`
	ExpectedMaxSequence *int64 `json:"expected_max_sequence,omitzero"`
}

// ForkSessionRequest forks a user session with the same agent, runtime, and account.
// MessageID cuts through that durable user message and its turn; absent forks the whole
// session. The three fences are optional and must be sent together.
type ForkSessionRequest struct {
	MessageID           string `json:"message_id,omitempty"`
	Name                string `json:"name,omitempty"`
	IdempotencyKey      string `json:"idempotency_key"`
	ExpectedEpoch       *int64 `json:"expected_epoch,omitzero"`
	ExpectedGeneration  *int64 `json:"expected_generation,omitzero"`
	ExpectedMaxSequence *int64 `json:"expected_max_sequence,omitzero"`
}

// SessionDerivedPayload is the recorded outcome of one continue or fork.
type SessionDerivedPayload struct {
	Branch                 string `json:"branch,omitempty"`
	CodeSource             string `json:"code_source,omitempty"`
	ForkedFromMoved        bool   `json:"forked_from_moved,omitzero"`
	UncommittedUnavailable *bool  `json:"uncommitted_unavailable,omitzero"`
	Kind                   string `json:"kind"`
	SourceSessionID        string `json:"source_session_id"`
	OriginAgentName        string `json:"origin_agent_name"`
	OriginMessageID        string `json:"origin_message_id,omitempty"`
	ThroughTurnID          string `json:"through_turn_id"`
	Seed                   string `json:"seed"`
	NativeState            string `json:"native_state,omitempty"`
	ACPSessionID           string `json:"acp_session_id,omitempty"`
	NativeForkError        string `json:"native_fork_error,omitempty"`
	ReplayMessageCount     *int   `json:"replay_message_count,omitzero"`
	ReplayBytes            *int   `json:"replay_bytes,omitzero"`
	Truncated              bool   `json:"truncated"`
	OmittedCount           int    `json:"omitted_count"`
	SourceTurnInProgress   bool   `json:"source_turn_in_progress"`
	FirstPrompt            string `json:"first_prompt"`
	Replayed               bool   `json:"replayed"`
	ChildDeleted           bool   `json:"child_deleted,omitzero"`
	// ChildSessionID names the derived session; it stays set after the child was deleted.
	ChildSessionID string `json:"child_session_id"`
}

// SessionDeriveResponse returns the derived session and the derive outcome. Session
// is omitted when the child was deleted since the recorded derivation.
type SessionDeriveResponse struct {
	Session *SessionPayload       `json:"session,omitzero"`
	Derived SessionDerivedPayload `json:"derived"`
}

// SessionTranscriptFences are the transcript coordinates a derive snapshot was taken at.
type SessionTranscriptFences struct {
	Epoch       int64 `json:"epoch"`
	Generation  int64 `json:"generation"`
	MaxSequence int64 `json:"max_sequence"`
}

// SessionDeriveCutPayload is the turn-resolved cut of a fork anchor.
type SessionDeriveCutPayload struct {
	MessageID   string `json:"message_id"`
	TurnID      string `json:"turn_id"`
	TurnSettled bool   `json:"turn_settled"`
}

// SessionDerivePreviewResponse reports what a continue or fork would carry right now.
type SessionDerivePreviewResponse struct {
	Branch                 string `json:"branch,omitempty"`
	CodeSource             string `json:"code_source,omitempty"`
	ForkedFromMoved        bool   `json:"forked_from_moved,omitzero"`
	UncommittedUnavailable *bool  `json:"uncommitted_unavailable,omitzero"`
	MoveNote               string `json:"move_note,omitempty"`
	MessageCount           int    `json:"message_count"`
	// SourceMessageCount is the whole source transcript's message count, so a fork cut
	// or a truncated carry reads "k of n".
	SourceMessageCount      int                      `json:"source_message_count"`
	ReplayBytes             int                      `json:"replay_bytes"`
	Truncated               bool                     `json:"truncated"`
	OmittedCount            int                      `json:"omitted_count"`
	SourceTurnInProgress    bool                     `json:"source_turn_in_progress"`
	NativeForkPossible      bool                     `json:"native_fork_possible"`
	NativeForkRefusalReason string                   `json:"native_fork_refusal_reason,omitempty"`
	Cut                     *SessionDeriveCutPayload `json:"cut,omitzero"`
	Transcript              SessionTranscriptFences  `json:"transcript"`
}

// SessionDeriveErrorPayload is a continue/fork error. ChildSessionID is set when the
// failure happened after the new session was committed (for example its first message
// could not be admitted): the child exists and can be opened, and a retry with the
// same idempotency_key returns it instead of creating another.
type SessionDeriveErrorPayload struct {
	ErrorPayload
	ChildSessionID string `json:"child_session_id,omitempty"`
}
