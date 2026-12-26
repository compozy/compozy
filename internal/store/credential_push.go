package store

import "time"

// CredentialPush excludes the subject, the proof and the decision details.
type CredentialPush struct {
	RequestID, ProfileID, WorkspaceID, SessionID string
	SessionName, AgentName                       string
	CreatedAt, ReminderAt, DecidedAt             time.Time
	ReminderState                                string
}

type CredentialPushWindow struct {
	Now, Since, FirstCutoff, RetryCutoff time.Time
}
