package store

import "time"

// CredentialPush excludes the subject, the proof and the decision details.
type CredentialPush struct {
	RequestID, ProfileID, WorkspaceID, SessionID string
	DecidedAt                                    time.Time
	Withdrawal                                   bool
}
