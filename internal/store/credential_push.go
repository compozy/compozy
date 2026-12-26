package store

import "time"

// Stop retries before the relay can forget a reminder that it accepted without an acknowledgement.
const CredentialReminderRetryWindow = 23 * time.Hour

// CredentialPush excludes the subject, the proof and the decision details.
type CredentialPush struct {
	RequestID, ProfileID, WorkspaceID, SessionID string
	SessionName, AgentName                       string
	CreatedAt, ExpiresAt, DecidedAt              time.Time
	// The source schedules the first reminder only while AwaitingReminder is true.
	// ReminderAt identifies a due send and stays zero after acknowledgement.
	Withdrawal       bool
	AwaitingReminder bool
	ReminderAt       time.Time
}

type CredentialPushWindow struct {
	Now, Since, FirstCutoff, RetryCutoff time.Time
}
