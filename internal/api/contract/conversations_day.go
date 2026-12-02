package contract

import "time"

const (
	// ConversationsDayDefaultLimit is the default maximum number of sessions returned by conversations/day.
	ConversationsDayDefaultLimit = 50
	// ConversationsDayMaxLimit is the hard upper bound for conversations/day session count; larger requests are clamped.
	ConversationsDayMaxLimit = 200
	// ConversationsDayDefaultMaxBytes is the default serialized byte budget (64 KiB) for conversations/day.
	ConversationsDayDefaultMaxBytes = 64 * 1024
	// ConversationsDayMaxBytes is the hard upper bound (256 KiB) for conversations/day; larger requests are clamped.
	ConversationsDayMaxBytes = 256 * 1024
)

// ConversationsDayParams filters a bounded, redacted daily session digest.
type ConversationsDayParams struct {
	ProfileID   string    `json:"profile_id,omitempty"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	// Limit bounds the number of sessions returned (default 50, max 200).
	// Values exceeding 200 are clamped to 200 rather than rejected.
	Limit int `json:"limit,omitempty"`
	// MaxBytes bounds the serialized digest budget in bytes (default 64 KiB, max 256 KiB).
	// Values exceeding 256 KiB are clamped to 256 KiB rather than rejected.
	MaxBytes int `json:"max_bytes,omitempty"`
}

// ConversationDaySession is one bounded, redacted session entry in a daily digest.
type ConversationDaySession struct {
	SessionID    string     `json:"session_id"`
	Title        string     `json:"title,omitempty"`
	Agent        string     `json:"agent,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	MessageCount int        `json:"message_count"`
	UserMessages []string   `json:"user_messages"`
	AgentSummary []string   `json:"agent_summary"`
	Decisions    []string   `json:"decisions,omitempty"`
	Artifacts    []string   `json:"artifacts,omitempty"`
	Truncated    bool       `json:"truncated"`
}

// ConversationsDayResult is the bounded, redacted daily session digest response.
type ConversationsDayResult struct {
	From       time.Time                `json:"from"`
	To         time.Time                `json:"to"`
	Sessions   []ConversationDaySession `json:"sessions"`
	Total      int                      `json:"total"`
	Truncated  bool                     `json:"truncated"`
	Redactions int                      `json:"redactions"`
}
