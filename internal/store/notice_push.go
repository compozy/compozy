package store

import "time"

// NoticePushSummary is the kind of a push that replaces several old notices of one session.
const NoticePushSummary = "summary"

// NoticePush identifies one decision or a summary with a fixed count per phone.
type NoticePush struct {
	ID, CollapseID, InstanceID, ProfileID, WorkspaceID, SessionID string
	Kind, Title, Body, EventID                                    string
	Urgent, Muted                                                 bool
	Recipients                                                    map[string]int
	CreatedAt, ClaimedAt                                          time.Time
}
